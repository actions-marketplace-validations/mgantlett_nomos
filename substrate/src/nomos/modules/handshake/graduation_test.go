package handshake

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func TestDetectAutoArmedSurfaces_RespectsRepoStateAndOptOut(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, ".env.example"), []byte("PORT=8080\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "src", "Panel.svelte"), []byte("<script>export let title = 'x';</script>"), 0o644)

	cfg := config.DefaultNomosConfig()
	got := strings.Join(DetectAutoArmedSurfaces(dir, cfg), ", ")
	if !strings.Contains(got, "infra_ingress (.env.example)") || !strings.Contains(got, "ui_anti_mask (.svelte)") {
		t.Fatalf("expected auto-armed infra_ingress and ui_anti_mask, got %q", got)
	}

	optOutCfg := config.DefaultNomosConfig()
	memCfg := &config.MembraneConfig{}
	memCfg.MarkEnabledExplicit(false)
	optOutCfg.Governance.QualityGates.Contracts = &config.ContractsBoundaryConfig{Membrane: memCfg}
	optOutCfg.Governance.QualityGates.Contracts.Infra.MarkEnabledExplicit(false)
	if res := DetectAutoArmedSurfaces(dir, optOutCfg); len(res) != 0 {
		t.Fatalf("expected explicit enabled:false to suppress auto-armed surfaces, got %v", res)
	}
}

func TestBuildEarnedGraduationAction_StrictAndWorktreeSignals(t *testing.T) {
	t.Run("zero_debt_brownfield_recommends_strict", func(t *testing.T) {
		dir := t.TempDir()
		cfg := config.DefaultNomosConfig()
		cfg.Governance.QualityGates.StrictMode = false
		cfg.Governance.Boundary.IsolationMode = config.IsolationModeBranch
		act := BuildEarnedGraduationAction(dir, cfg, nil, nil)
		if act == nil || act.Command != "nomos init --strict" {
			t.Fatalf("expected nomos init --strict recommendation, got %+v", act)
		}
	})

	t.Run("indebted_repo_with_multiple_branches_recommends_worktrees", func(t *testing.T) {
		dir := t.TempDir()
		runGit := func(args ...string) {
			t.Helper()
			if out, err := workspace.SafeGitCommand(dir, args...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, string(out))
			}
		}
		runGit("init", "-b", "main")
		runGit("config", "user.email", "test@example.com")
		runGit("config", "user.name", "Tester")
		_ = os.WriteFile(filepath.Join(dir, "nomos.baseline.json"), []byte(`{"files":{"legacy.py":3}}`), 0o644)
		runGit("add", ".")
		runGit("commit", "-m", "init")
		runGit("branch", "feat/one")
		runGit("branch", "feat/two")

		cfg := config.DefaultNomosConfig()
		cfg.Governance.QualityGates.StrictMode = false
		cfg.Governance.Boundary.IsolationMode = config.IsolationModeBranch
		act := BuildEarnedGraduationAction(dir, cfg, nil, nil)
		if act == nil || act.Command != "nomos init --worktrees" {
			t.Fatalf("expected nomos init --worktrees recommendation, got %+v", act)
		}
	})

	t.Run("already_strict_worktree_returns_nil", func(t *testing.T) {
		dir := t.TempDir()
		cfg := config.DefaultNomosConfig()
		cfg.Governance.QualityGates.StrictMode = true
		cfg.Governance.Boundary.IsolationMode = config.IsolationModeWorktree
		if act := BuildEarnedGraduationAction(dir, cfg, nil, nil); act != nil {
			t.Fatalf("expected nil graduation action when already strict+worktrees, got %+v", act)
		}
	})
}
