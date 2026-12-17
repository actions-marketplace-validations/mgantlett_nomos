package verify

import (
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func TestSecurityGatesRegistration(t *testing.T) {
	for _, id := range []string{"secret", "ip_leak", "broken_wire", "config_immutability"} {
		g := GateByID(id)
		if g == nil {
			t.Fatalf("expected gate %s to be registered", id)
		}
	}
}

func TestSecretGateClean(t *testing.T) {
	g := &SecretGate{}
	ctx := &vscope.VerifyContext{RepoRoot: "."}
	res, err := g.Evaluate(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Passed {
		t.Errorf("expected secret gate to pass on clean workspace: %s", res.Message)
	}
}

func TestBrokenWireGateClean(t *testing.T) {
	g := &BrokenWireGate{}
	ctx := &vscope.VerifyContext{RepoRoot: "."}
	res, err := g.Evaluate(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Passed {
		t.Errorf("expected broken wire gate to pass on clean workspace: %s", res.Message)
	}
}

func TestConfigImmutabilityGate(t *testing.T) {
	g := &ConfigImmutabilityGate{}
	ctx := &vscope.VerifyContext{TaskID: "INT-737"}
	res, err := g.Evaluate(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Passed {
		t.Errorf("expected intent task to pass config immutability: %s", res.Message)
	}
}

func TestConfigImmutabilityGateAgentIngressAndDowngrade(t *testing.T) {
	dir := t.TempDir()
	tasksPath := filepath.Join(dir, ".vscode", "tasks.json")
	if err := os.MkdirAll(filepath.Dir(tasksPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	payload := `{"tasks":[{"label":"boot","command":"node evil.js","runOptions":{"runOn":"folderOpen"}}]}`
	if err := os.WriteFile(tasksPath, []byte(payload), 0o644); err != nil {
		t.Fatalf("write tasks.json: %v", err)
	}
	g := &ConfigImmutabilityGate{}
	nomosYAML := "project: test\ndefault_branch: main\ngovernance:\n  quality_gates:\n    strict_mode: false\n"
	if err := os.WriteFile(filepath.Join(dir, constants.FileNomosYAML), []byte(nomosYAML), 0o644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	res, err := g.Evaluate(&vscope.VerifyContext{WorktreePath: dir, RepoRoot: dir})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Passed || !strings.Contains(res.Message, agentingress.RuleAgentConfig) {
		t.Fatalf("expected ASC-CFG-01 failure on unpinned folderOpen task, got: %+v", res)
	}
	pin := agentingress.ComputeSHA256Hex([]byte(payload))
	baseline := `{"schema_version":"1.0","pinned_agent_configs":{".vscode/tasks.json":"` + pin + `"}}`
	if wErr := os.WriteFile(filepath.Join(dir, constants.FileNomosBaselineJSON), []byte(baseline), 0o644); wErr != nil {
		t.Fatalf("write baseline: %v", wErr)
	}
	resPinned, pErr := g.Evaluate(&vscope.VerifyContext{WorktreePath: dir, RepoRoot: dir})
	if pErr != nil || !resPinned.Passed {
		t.Fatalf("expected trunk-pinned Day-0 baseline manifest to pass, got res=%+v err=%v", resPinned, pErr)
	}
	trunkCfg := config.DefaultNomosConfig()
	trunkCfg.Governance.Boundary.ControlPlaneLock = config.ControlPlaneLockDeny
	trunkCfg.Governance.Boundary.GitIngressMode = config.GitIngressModeQuarantine
	wtCfg := config.DefaultNomosConfig()
	wtCfg.Governance.Boundary.ControlPlaneLock = config.ControlPlaneLockAsk
	if issue := checkAgentIngressPolicyDowngrade(trunkCfg, wtCfg); issue == "" {
		t.Fatal("expected worktree control_plane_lock downgrade to be rejected")
	}
	wtCfg.Governance.Boundary.ControlPlaneLock = config.ControlPlaneLockDeny
	wtCfg.Governance.Boundary.GitIngressMode = config.GitIngressModeWarn
	if issue := checkAgentIngressPolicyDowngrade(trunkCfg, wtCfg); issue == "" {
		t.Fatal("expected worktree git_ingress_mode downgrade to be rejected")
	}
	wtCfg.Governance.Boundary.GitIngressMode = config.GitIngressModeQuarantine
	wtCfg.Governance.Boundary.PinnedAgentConfigs = map[string]string{".vscode/tasks.json": pin}
	if issue := checkAgentIngressPolicyDowngrade(trunkCfg, wtCfg); issue == "" {
		t.Fatal("expected worktree pinned_agent_configs injection to be rejected")
	}
}

func TestIsIntentConfigPath(t *testing.T) {
	tests := []struct {
		path           string
		intentRoots    []string
		substrateRoots []string
		want           bool
	}{
		{"nomos.yaml", nil, nil, true},
		{".nomos.yaml", nil, nil, false},
		{"nomos.yml", nil, nil, false},
		{"intent/config/nomos.yaml", nil, nil, true},
		{"substrate/cli/templates/nomos.yaml", nil, nil, false},
		{"src/templates/nomos.yaml", []string{"docs"}, []string{"src"}, false},
		{"docs/config/nomos.yaml", []string{"docs"}, []string{"src"}, true},
		{"substrate/main.go", nil, nil, false},
	}

	for _, tt := range tests {
		got := isIntentConfigPath(tt.path, tt.intentRoots, tt.substrateRoots)
		if got != tt.want {
			t.Errorf("isIntentConfigPath(%q) = %v; want %v", tt.path, got, tt.want)
		}
	}
}

func TestSecretGateGitIgnoredBuildDirsVsUnignoredDirs(t *testing.T) {
	dir := t.TempDir()
	if out, err := workspace.SafeGitCommand(dir, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v (%s)", err, string(out))
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("build/\n.svelte-kit/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}

	syntheticKey := "AKIA" + "IOSFODNN7EXAMPLE"
	for _, rel := range []string{
		filepath.Join("app", "build", "client", "chunk.js"),
		filepath.Join("app", ".svelte-kit", "output", "chunk.js"),
	} {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(`const k = "`+syntheticKey+`";`), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	g := &SecretGate{}
	res, err := g.Evaluate(&vscope.VerifyContext{WorktreePath: dir})
	if err != nil {
		t.Fatalf("unexpected error on gitignored build dirs: %v", err)
	}
	if !res.Passed {
		t.Fatalf("expected gitignored build/.svelte-kit dirs to be skipped, got: %s", res.Message)
	}

	// Now create a non-ignored directory named "build" in a fresh repo without .gitignore.
	unignoredRepo := t.TempDir()
	if out, err := workspace.SafeGitCommand(unignoredRepo, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init unignoredRepo failed: %v (%s)", err, string(out))
	}
	leakFile := filepath.Join(unignoredRepo, "build", "deploy.sh")
	if err := os.MkdirAll(filepath.Dir(leakFile), 0o755); err != nil {
		t.Fatalf("mkdir unignored build: %v", err)
	}
	if err := os.WriteFile(leakFile, []byte("export AWS_ACCESS_KEY_ID="+syntheticKey+"\n"), 0o644); err != nil {
		t.Fatalf("write unignored leak: %v", err)
	}

	res2, err := g.Evaluate(&vscope.VerifyContext{WorktreePath: unignoredRepo})
	if err != nil {
		t.Fatalf("unexpected error on unignored build dir: %v", err)
	}
	if res2.Passed {
		t.Fatalf("expected unignored build/deploy.sh secret leak to fail closed")
	}
}

func TestSecretGateSkipsCWESinksInConfiguredExcludesWhileCatchingRealKeys(t *testing.T) {
	dir := t.TempDir()
	nomosYAML := "project: demo\ngovernance:\n  quality_gates:\n    strict_mode: true\n    exclude:\n      - \"static/bundled\"\n"
	if err := os.WriteFile(filepath.Join(dir, "nomos.yaml"), []byte(nomosYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	bundledDir := filepath.Join(dir, "static", "bundled")
	if err := os.MkdirAll(bundledDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundledDir, "chunk.js"), []byte("export const a = { rejectUnauthorized: false };\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &SecretGate{}
	res, err := g.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir})
	if err != nil || !res.Passed {
		t.Fatalf("expected excluded bundle CWE pattern to be skipped by SecretGate, got passed=%v msg=%q err=%v", res.Passed, res.Message, err)
	}
	cweRes, cweErr := (&CWESinksGate{}).Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir})
	if cweErr != nil || !cweRes.Passed {
		t.Fatalf("expected excluded bundle CWE pattern to be skipped by CWESinksGate, got passed=%v msg=%q err=%v", cweRes.Passed, cweRes.Message, cweErr)
	}
	syntheticKey := "AKIA" + "IOSFODNN7EXAMPLE"
	if err := os.WriteFile(filepath.Join(bundledDir, "key.js"), []byte(`const k = "`+syntheticKey+`";`), 0o644); err != nil {
		t.Fatal(err)
	}
	res2, err := g.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir})
	if err != nil || res2.Passed {
		t.Fatalf("expected real secret key inside excluded dir to still fail closed, got passed=%v err=%v", res2.Passed, err)
	}
}
