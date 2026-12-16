package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// @verifies TC-INIT-13
func TestInstallHooks_CoreHooksPathAndChainedUserHook(t *testing.T) {
	t.Setenv("NOMOS_INIT_IN_PROGRESS", "")
	t.Setenv("NOMOS_COMMIT_IN_PROGRESS", "")
	repoDir := InitHermeticGitRepo(t)
	cfgYAML := "project: chain\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n    isolation_mode: branch\n"
	if err := os.WriteFile(filepath.Join(repoDir, "nomos.yaml"), []byte(cfgYAML), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}

	customHooksDir := filepath.Join(repoDir, ".githooks")
	if err := os.MkdirAll(customHooksDir, 0755); err != nil {
		t.Fatalf("mkdir .githooks: %v", err)
	}
	markerPath := filepath.Join(repoDir, "chained.ok")
	userHook := "#!/usr/bin/env bash\necho ok > " + markerPath + "\n"
	if err := os.WriteFile(filepath.Join(customHooksDir, "pre-commit"), []byte(userHook), 0755); err != nil {
		t.Fatalf("write user pre-commit: %v", err)
	}
	if out, err := SafeGitCommand(repoDir, "config", "core.hooksPath", ".githooks").CombinedOutput(); err != nil {
		t.Fatalf("set core.hooksPath: %v\n%s", err, string(out))
	}

	resolved, rErr := ResolveGitHooksDir(repoDir)
	if rErr != nil || resolved != customHooksDir {
		t.Fatalf("TC-INIT-13: expected ResolveGitHooksDir=%s, got %s (err=%v)", customHooksDir, resolved, rErr)
	}
	if err := InstallHooks(repoDir); err != nil {
		t.Fatalf("TC-INIT-13: InstallHooks failed: %v", err)
	}
	backupPath := filepath.Join(customHooksDir, "pre-commit.user")
	if raw, bErr := os.ReadFile(backupPath); bErr != nil || !strings.Contains(string(raw), "chained.ok") {
		t.Fatalf("TC-INIT-13: expected preserved pre-commit.user hook, err=%v raw=%q", bErr, string(raw))
	}
	// Re-running InstallHooks must stay idempotent and not overwrite pre-commit.user with Nomos script.
	if err := InstallHooks(repoDir); err != nil {
		t.Fatalf("TC-INIT-13: second InstallHooks failed: %v", err)
	}
	if raw, bErr := os.ReadFile(backupPath); bErr != nil || strings.Contains(string(raw), "NOMOS_IN_GIT_HOOK") {
		t.Fatalf("TC-INIT-13: second InstallHooks clobbered pre-commit.user: err=%v raw=%q", bErr, string(raw))
	}

	if out, err := SafeGitCommand(repoDir, "checkout", "-b", "feat/chain").CombinedOutput(); err != nil {
		t.Fatalf("checkout feat/chain: %v\n%s", err, string(out))
	}
	if err := os.WriteFile(filepath.Join(repoDir, "hello.txt"), []byte("hi\n"), 0644); err != nil {
		t.Fatalf("write hello.txt: %v", err)
	}
	if out, err := SafeGitCommand(repoDir, "add", "hello.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add hello.txt: %v\n%s", err, string(out))
	}
	minBin := buildMinimalHookToolBin(t)
	commitCmd := SafeGitCommand(repoDir, "commit", "-m", "feat: test chained user hook")
	commitCmd.Env = append(SanitizedGitEnv(), "PATH="+minBin, "HOME="+t.TempDir())
	if out, err := commitCmd.CombinedOutput(); err != nil {
		t.Fatalf("TC-INIT-13: feature commit with chained hook failed: %v\n%s", err, string(out))
	}
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("TC-INIT-13: expected chained pre-commit.user hook to create %s: %v", markerPath, err)
	}
}

// @verifies TC-INIT-13
func TestPreCommitHook_DayZeroBootstrapCommitAllowedOnceAndBlocksMixedOrSubsequent(t *testing.T) {
	t.Setenv("NOMOS_INIT_IN_PROGRESS", "")
	t.Setenv("NOMOS_COMMIT_IN_PROGRESS", "")
	repoDir := InitHermeticGitRepo(t)
	cfgYAML := "project: boot\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n    isolation_mode: branch\n"
	if err := os.WriteFile(filepath.Join(repoDir, "nomos.yaml"), []byte(cfgYAML), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "AGENTS.md"), []byte("# Branch Guard\n"), 0644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "app.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatalf("write app.go: %v", err)
	}
	if err := InstallHooks(repoDir); err != nil {
		t.Fatalf("InstallHooks failed: %v", err)
	}
	minBin := buildMinimalHookToolBin(t)
	hookEnv := append(SanitizedGitEnv(), "PATH="+minBin, "HOME="+t.TempDir())

	// Mixing application code with nomos.yaml on trunk must fail closed.
	if out, err := SafeGitCommand(repoDir, "add", "nomos.yaml", "app.go").CombinedOutput(); err != nil {
		t.Fatalf("git add mixed: %v\n%s", err, string(out))
	}
	mixedCmd := SafeGitCommand(repoDir, "commit", "-m", "chore: mixed bootstrap")
	mixedCmd.Env = hookEnv
	if out, err := mixedCmd.CombinedOutput(); err == nil {
		t.Fatalf("TC-INIT-13: expected mixed bootstrap commit on main to fail closed, got:\n%s", string(out))
	}

	// Staging strictly canonical Day-0 governance files succeeds once when HEAD lacks nomos.yaml.
	if out, err := SafeGitCommand(repoDir, "reset", "HEAD", "app.go").CombinedOutput(); err != nil {
		t.Fatalf("git reset app.go: %v\n%s", err, string(out))
	}
	if out, err := SafeGitCommand(repoDir, "add", "AGENTS.md").CombinedOutput(); err != nil {
		t.Fatalf("git add AGENTS.md: %v\n%s", err, string(out))
	}
	bootCmd := SafeGitCommand(repoDir, "commit", "-m", "chore: init nomos")
	bootCmd.Env = hookEnv
	if out, err := bootCmd.CombinedOutput(); err != nil {
		t.Fatalf("TC-INIT-13: expected one-time Day-0 governance bootstrap commit to succeed: %v\n%s", err, string(out))
	}

	// Once HEAD tracks nomos.yaml, any subsequent direct commit to main must fail closed.
	if err := os.WriteFile(filepath.Join(repoDir, "AGENTS.md"), []byte("# Updated\n"), 0644); err != nil {
		t.Fatalf("update AGENTS.md: %v", err)
	}
	if out, err := SafeGitCommand(repoDir, "add", "AGENTS.md").CombinedOutput(); err != nil {
		t.Fatalf("git add AGENTS.md second: %v\n%s", err, string(out))
	}
	secondCmd := SafeGitCommand(repoDir, "commit", "-m", "chore: second trunk edit")
	secondCmd.Env = hookEnv
	if out, err := secondCmd.CombinedOutput(); err == nil {
		t.Fatalf("TC-INIT-13: expected second direct commit on main after bootstrap to fail closed, got:\n%s", string(out))
	}
}
