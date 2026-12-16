package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func TestSyncAndClearLocalStealthExcludes_IdempotentAndFailClosed(t *testing.T) {
	nonGitDir := t.TempDir()
	if err := initcmd.SyncLocalStealthExcludes(nonGitDir, false); err == nil {
		t.Fatalf("expected stealth excludes to fail closed outside a Git repository")
	}

	repoDir := t.TempDir()
	if out, err := workspace.SafeGitCommand(repoDir, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
	excludePath := filepath.Join(repoDir, constants.DirGit, "info", "exclude")
	if err := os.WriteFile(excludePath, []byte("*.log\n"), 0644); err != nil {
		t.Fatalf("seed exclude: %v", err)
	}

	if err := initcmd.SyncLocalStealthExcludes(repoDir, false); err != nil {
		t.Fatalf("first syncLocalStealthExcludes failed: %v", err)
	}
	if err := initcmd.SyncLocalStealthExcludes(repoDir, false); err != nil {
		t.Fatalf("second syncLocalStealthExcludes failed: %v", err)
	}
	raw, rErr := os.ReadFile(excludePath)
	if rErr != nil {
		t.Fatalf("read exclude: %v", rErr)
	}
	content := string(raw)
	if strings.Count(content, initcmd.LocalStealthStartMarker) != 1 || !strings.Contains(content, "*.log") {
		t.Fatalf("expected single idempotent stealth block preserving custom excludes, got:\n%s", content)
	}

	if err := initcmd.ClearLocalStealthExcludes(repoDir); err != nil {
		t.Fatalf("clearLocalStealthExcludes failed: %v", err)
	}
	clearedRaw, cErr := os.ReadFile(excludePath)
	if cErr != nil {
		t.Fatalf("read cleared exclude: %v", cErr)
	}
	cleared := string(clearedRaw)
	if strings.Contains(cleared, initcmd.LocalStealthStartMarker) || !strings.Contains(cleared, "*.log") {
		t.Fatalf("expected stealth block stripped while retaining custom excludes, got:\n%s", cleared)
	}
}

// @verifies TC-SHADOW-01
func TestInitCmd_ShadowModeScaffoldingValidationAndPromotion(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	repoDir := workspace.InitHermeticGitRepo(t)

	for _, badArgs := range [][]string{
		{"--shadow", "--strict", "-d", repoDir},
		{"--shadow", "--worktrees", "-d", repoDir},
	} {
		cmd := NewInitCmd()
		cmd.SetArgs(badArgs)
		if err := cmd.Execute(); err == nil {
			t.Fatalf("TC-SHADOW-01: expected error for incompatible init flags %v", badArgs)
		}
	}

	var out bytes.Buffer
	shadowCmd := NewInitCmd()
	shadowCmd.SetOut(&out)
	shadowCmd.SetErr(&out)
	shadowCmd.SetArgs([]string{"--shadow", "--agents", "claude", "-d", repoDir})
	if err := shadowCmd.Execute(); err != nil {
		t.Fatalf("TC-SHADOW-01: nomos init --shadow failed: %v", err)
	}
	cfg, err := config.LoadConfig(repoDir)
	if err != nil || cfg == nil || !cfg.Governance.Boundary.ShadowMode || cfg.Governance.Boundary.EffectiveIsolationMode() != config.IsolationModeBranch {
		t.Fatalf("TC-SHADOW-01: expected shadow_mode=true in branch mode, got cfg=%+v err=%v", cfg, err)
	}
	if !strings.Contains(out.String(), "Passive Shadow Audit") {
		t.Fatalf("TC-SHADOW-01: expected Passive Shadow Audit summary, got:\n%s", out.String())
	}

	// Running plain 'nomos init' promotes out of shadow mode into active enforcement.
	promoteCmd := NewInitCmd()
	promoteCmd.SetOut(&bytes.Buffer{})
	promoteCmd.SetArgs([]string{"--agents", "claude", "-d", repoDir})
	if err := promoteCmd.Execute(); err != nil {
		t.Fatalf("TC-SHADOW-01: promotion nomos init failed: %v", err)
	}
	promotedCfg, pErr := config.LoadConfig(repoDir)
	if pErr != nil || promotedCfg == nil || promotedCfg.Governance.Boundary.ShadowMode {
		t.Fatalf("TC-SHADOW-01: expected shadow_mode cleared after promotion, got cfg=%+v err=%v", promotedCfg, pErr)
	}
}
