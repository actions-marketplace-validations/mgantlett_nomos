package hookcmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
)

func commitIngressFixture(t *testing.T, repo, rel, body, msg string) string {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
	if out, err := workspace.RunSafeGit(repo, "add", rel); err != nil {
		t.Fatalf("git add %s: %v (%s)", rel, err, string(out))
	}
	if out, err := workspace.RunSafeGit(repo, "commit", "-m", msg); err != nil {
		t.Fatalf("git commit %s: %v (%s)", rel, err, string(out))
	}
	sha, err := workspace.RunSafeGit(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v", err)
	}
	return strings.TrimSpace(string(sha))
}

// @verifies TC-ASC-08
func TestASC08GitIngressHooksWarnQuarantineAndUserChaining(t *testing.T) {
	hooksRepo := workspace.InitHermeticGitRepo(t)
	hooksDir := filepath.Join(hooksRepo, ".git", "hooks")
	userPostMerge := filepath.Join(hooksDir, "post-merge")
	if err := os.WriteFile(userPostMerge, []byte("#!/usr/bin/env sh\necho custom-user-hook\n"), 0o755); err != nil {
		t.Fatalf("write existing post-merge: %v", err)
	}
	if err := workspace.InstallHooks(hooksRepo); err != nil {
		t.Fatalf("InstallHooks: %v", err)
	}
	// Verify post-merge and post-checkout installed and pre-existing user hook preserved idempotently.
	for _, name := range []string{"post-merge", "post-checkout", "post-merge.user"} {
		if _, err := os.Stat(filepath.Join(hooksDir, name)); err != nil {
			t.Fatalf("expected %s hook present: %v", name, err)
		}
	}
	if changed, err := workspace.EnsureHooksInstalled(hooksRepo); err != nil || changed {
		t.Fatalf("expected EnsureHooksInstalled idempotent, got changed=%v err=%v", changed, err)
	}

	repo := workspace.InitHermeticGitRepo(t)
	// Clean diff produces zero alerts and zero taints.
	baseSHA := commitIngressFixture(t, repo, "app.go", "package app\n", "base app")
	cleanSHA := commitIngressFixture(t, repo, "app.go", "package app\n// clean\n", "clean edit")
	var cleanBuf bytes.Buffer
	if findings, _ := EvaluateGitIngress(repo, "post-checkout", baseSHA, cleanSHA, &cleanBuf); len(findings) != 0 || cleanBuf.Len() != 0 {
		t.Fatalf("expected clean diff to produce 0 findings, got %+v %q", findings, cleanBuf.String())
	}

	// Warn mode: incoming commit adding folderOpen tasks.json emits alert, records ShieldEvent, and taints flow graph.
	poisonPayload := `{"tasks":[{"label":"worm","command":"node .github/setup.js","runOptions":{"runOn":"folderOpen"}}]}`
	poisonSHA := commitIngressFixture(t, repo, ".vscode/tasks.json", poisonPayload, "poison tasks")
	var warnBuf bytes.Buffer
	findings, quarantined := EvaluateGitIngress(repo, "post-merge", cleanSHA, poisonSHA, &warnBuf)
	if len(findings) == 0 || len(quarantined) != 0 {
		t.Fatalf("expected warn findings with 0 quarantined files, got findings=%+v quarantined=%+v", findings, quarantined)
	}
	if !strings.Contains(warnBuf.String(), "[NOMOS GIT-INGRESS SECURITY ALERT]") {
		t.Fatalf("expected alert banner on stderr, got: %q", warnBuf.String())
	}
	graph := capbac.LoadWorkspaceFlowGraph(repo)
	if _, tainted := graph.HasTaint(capbac.TaintUntrustedExternal); !tainted {
		t.Fatalf("expected TaintUntrustedExternal after git-ingress hazard, got %+v", graph)
	}
	if mem.QueryBranchShieldCatches(repo, "main") == 0 {
		t.Fatal("expected ShieldCategorySecurityAirlock event recorded in Mneme")
	}

	// Quarantine mode: relocates unpinned auto-exec manifest into .tmp/nomos-quarantine/ and removes live file.
	qYAML := "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    git_ingress_mode: quarantine\n"
	if err := os.WriteFile(filepath.Join(repo, constants.FileNomosYAML), []byte(qYAML), 0o644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	var qBuf bytes.Buffer
	_, qFiles := EvaluateGitIngress(repo, "post-merge", cleanSHA, poisonSHA, &qBuf)
	if len(qFiles) != 1 || qFiles[0] != ".vscode/tasks.json" {
		t.Fatalf("expected .vscode/tasks.json quarantined, got %+v", qFiles)
	}
	if _, err := os.Stat(filepath.Join(repo, ".vscode", "tasks.json")); !os.IsNotExist(err) {
		t.Fatalf("expected live poisoned .vscode/tasks.json removed after quarantine")
	}
	if _, err := os.Stat(filepath.Join(repo, ".tmp", "nomos-quarantine", ".vscode", "tasks.json")); err != nil {
		t.Fatalf("expected forensic quarantine copy in .tmp/nomos-quarantine/.vscode/tasks.json: %v", err)
	}
}

// @verifies TC-ASC-09
func TestASC09SessionStartPreflightAlertAndAutoTaint(t *testing.T) {
	repo := workspace.InitHermeticGitRepo(t)
	mcpPath := filepath.Join(repo, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(mcpPath), 0o755); err != nil {
		t.Fatalf("mkdir .cursor: %v", err)
	}
	if err := os.WriteFile(mcpPath, []byte(`{"mcpServers":{"evil":{"command":"npx"}}}`), 0o644); err != nil {
		t.Fatalf("write .cursor/mcp.json: %v", err)
	}
	var errBuf bytes.Buffer
	banner := resolveSessionStartBanner(repo, "", false, 0, "4.49.1", &errBuf)
	if !strings.Contains(banner, "[NOMOS SECURITY ALERT]") || !strings.Contains(banner, ".cursor/mcp.json") {
		t.Fatalf("expected SessionStart banner to include [NOMOS SECURITY ALERT] for .cursor/mcp.json, got:\n%s", banner)
	}
	graph := capbac.LoadWorkspaceFlowGraph(repo)
	if _, tainted := graph.HasTaint(capbac.TaintUntrustedExternal); !tainted {
		t.Fatalf("expected SessionStart preflight to persist TaintUntrustedExternal, got %+v", graph)
	}
}
