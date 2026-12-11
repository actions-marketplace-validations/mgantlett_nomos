// @verifies TC-WT-008
package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// assertMarkerAbsent verifies that a hostile callback marker file was never created.
func assertMarkerAbsent(t *testing.T, markerPath, label string) {
	t.Helper()
	if _, err := os.Stat(markerPath); err == nil {
		t.Fatalf("hostile %s callback executed and created marker %s", label, markerPath)
	}
}

// appendFileText appends text to an existing file or fails the test.
func appendFileText(t *testing.T, path, text string) {
	t.Helper()
	cur, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed reading %s: %v", path, err)
	}
	if wErr := os.WriteFile(path, append(cur, []byte(text)...), 0644); wErr != nil {
		t.Fatalf("failed writing %s: %v", path, wErr)
	}
}

// writeExecutableHook creates a POSIX shell hook script that creates markerPath if invoked.
func writeExecutableHook(t *testing.T, hookPath, markerPath string) {
	t.Helper()
	script := "#!/usr/bin/env sh\ntouch \"" + markerPath + "\"\n"
	if err := os.WriteFile(hookPath, []byte(script), 0755); err != nil {
		t.Fatalf("failed writing hook %s: %v", hookPath, err)
	}
}

// TestSafeGitNeutralizesFSMonitor verifies that repo-local core.fsmonitor never executes.
func TestSafeGitNeutralizesFSMonitor(t *testing.T) {
	repoDir := InitHermeticGitRepo(t)
	marker := filepath.Join(t.TempDir(), "fsmonitor-ran")
	appendFileText(t, filepath.Join(repoDir, ".git", "config"), "\n[core]\n\tfsmonitor = touch "+marker+"\n")

	for _, args := range [][]string{{"status", "--porcelain"}, {"ls-files"}} {
		if out, err := RunSafeGit(repoDir, args...); err != nil {
			t.Fatalf("SafeGitCommand(%v) failed: %v\n%s", args, err, string(out))
		}
	}
	assertMarkerAbsent(t, marker, "core.fsmonitor")
}

// TestSafeGitNeutralizesIncludedFilterAndTextconv verifies nested repo-local [include] filter/diff drivers are neutralized.
func TestSafeGitNeutralizesIncludedFilterAndTextconv(t *testing.T) {
	repoDir := InitHermeticGitRepo(t)
	filterMarker := filepath.Join(t.TempDir(), "filter-ran")
	diffMarker := filepath.Join(t.TempDir(), "textconv-ran")

	extraCfg := filepath.Join(repoDir, ".git", "extra.cfg")
	extraBody := "[filter \"evil\"]\n\tclean = touch " + filterMarker + "\n\trequired = true\n" +
		"[diff \"evildiff\"]\n\ttextconv = touch " + diffMarker + "\n"
	if err := os.WriteFile(extraCfg, []byte(extraBody), 0644); err != nil {
		t.Fatalf("failed writing extra.cfg: %v", err)
	}
	appendFileText(t, filepath.Join(repoDir, ".git", "config"), "\n[include]\n\tpath = extra.cfg\n")
	if err := os.WriteFile(filepath.Join(repoDir, ".gitattributes"), []byte("*.txt filter=evil diff=evildiff\n"), 0644); err != nil {
		t.Fatalf("failed writing .gitattributes: %v", err)
	}
	sample := filepath.Join(repoDir, "sample.txt")
	if err := os.WriteFile(sample, []byte("v1\n"), 0644); err != nil {
		t.Fatalf("failed writing sample.txt: %v", err)
	}
	if out, err := RunSafeGit(repoDir, "add", ".gitattributes", "sample.txt"); err != nil {
		t.Fatalf("git add failed: %v\n%s", err, string(out))
	}
	if err := os.WriteFile(sample, []byte("v2\n"), 0644); err != nil {
		t.Fatalf("failed updating sample.txt: %v", err)
	}
	for _, args := range [][]string{{"status", "--porcelain"}, {"diff"}} {
		if out, err := RunSafeGit(repoDir, args...); err != nil {
			t.Fatalf("SafeGitCommand(%v) failed: %v\n%s", args, err, string(out))
		}
	}
	assertMarkerAbsent(t, filterMarker, "filter.evil.clean")
	assertMarkerAbsent(t, diffMarker, "diff.evildiff.textconv")
}

// TestSafeGitRejectsEscapingIncludeAndHostilePointers verifies fail-closed refusal on escaping includes, symlinks, gitdir, and bare traps.
func TestSafeGitRejectsEscapingIncludeAndHostilePointers(t *testing.T) {
	t.Run("escaping include", func(t *testing.T) {
		repoDir := InitHermeticGitRepo(t)
		appendFileText(t, filepath.Join(repoDir, ".git", "config"), "\n[include]\n\tpath = ../../outside.cfg\n")
		if err := SafeGitCommand(repoDir, "status").Run(); err == nil {
			t.Fatalf("expected escaping [include] path to fail closed")
		}
	})

	t.Run("dot-git symlink", func(t *testing.T) {
		realRepo := InitHermeticGitRepo(t)
		fakeDir := t.TempDir()
		if err := os.Symlink(filepath.Join(realRepo, ".git"), filepath.Join(fakeDir, ".git")); err != nil {
			t.Fatalf("symlink failed: %v", err)
		}
		if err := SafeGitCommand(fakeDir, "status").Run(); err == nil {
			t.Fatalf("expected .git symlink to fail closed in SafeGitCommand")
		}
		if _, err := FindRepoRoot(fakeDir); err == nil {
			t.Fatalf("expected .git symlink to fail closed in FindRepoRoot")
		}
	})

	t.Run("escaping and UNC gitdir pointers", func(t *testing.T) {
		unrelated := t.TempDir()
		for _, ptr := range []string{"gitdir: " + unrelated + "\n", "gitdir: //evil-host/share\n"} {
			fakeDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(fakeDir, ".git"), []byte(ptr), 0644); err != nil {
				t.Fatalf("write .git pointer failed: %v", err)
			}
			if err := SafeGitCommand(fakeDir, "status").Run(); err == nil {
				t.Fatalf("expected hostile pointer %q to fail closed", ptr)
			}
			if _, err := FindRepoRoot(fakeDir); err == nil {
				t.Fatalf("expected FindRepoRoot to reject pointer %q", ptr)
			}
		}
	})

	t.Run("planted root bare repo trap", func(t *testing.T) {
		trapDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(trapDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0644); err != nil {
			t.Fatalf("write HEAD failed: %v", err)
		}
		if err := os.WriteFile(filepath.Join(trapDir, "config"), []byte("[core]\n\tbare = true\n"), 0644); err != nil {
			t.Fatalf("write config failed: %v", err)
		}
		if err := SafeGitCommand(trapDir, "status").Run(); err == nil {
			t.Fatalf("expected planted bare repo trap to fail closed")
		}
	})
}

// TestSafeGitAllowsCanonicalWorktreePointer verifies legitimate git worktrees pass topology checks.
func TestSafeGitAllowsCanonicalWorktreePointer(t *testing.T) {
	repoDir := InitHermeticGitRepo(t)
	wtPath := filepath.Join(repoDir, "worktrees", "nomos-SUB-999")
	if out, err := RunSafeGit(repoDir, "worktree", "add", "-b", "feature/SUB-999", wtPath, "HEAD"); err != nil {
		t.Fatalf("worktree add failed: %v\n%s", err, string(out))
	}
	if out, err := RunSafeGit(wtPath, "status", "--porcelain"); err != nil {
		t.Fatalf("SafeGitCommand in valid worktree failed: %v\n%s", err, string(out))
	}
	root, err := FindRepoRoot(wtPath)
	if err != nil || filepath.Clean(root) != filepath.Clean(repoDir) {
		t.Fatalf("FindRepoRoot(worktree) = %q, %v; want %q", root, err, repoDir)
	}
}

// TestSafeGitHooksSuppressionAndCommitPreservation verifies hooksPath=/dev/null on non-lifecycle commands while commit runs hooks.
func TestSafeGitHooksSuppressionAndCommitPreservation(t *testing.T) {
	repoDir := InitHermeticGitRepo(t)
	hooksDir := filepath.Join(repoDir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		t.Fatalf("mkdir hooks failed: %v", err)
	}
	checkoutMarker := filepath.Join(t.TempDir(), "post-checkout-ran")
	commitMarker := filepath.Join(t.TempDir(), "pre-commit-ran")
	writeExecutableHook(t, filepath.Join(hooksDir, "post-checkout"), checkoutMarker)
	writeExecutableHook(t, filepath.Join(hooksDir, "pre-commit"), commitMarker)

	if out, err := RunSafeGit(repoDir, "checkout", "-b", "feat/hook-check"); err != nil {
		t.Fatalf("checkout failed: %v\n%s", err, string(out))
	}
	assertMarkerAbsent(t, checkoutMarker, "post-checkout")

	if out, err := RunSafeGit(repoDir, "commit", "--allow-empty", "-m", "verify commit hook"); err != nil {
		t.Fatalf("commit failed: %v\n%s", err, string(out))
	}
	if _, err := os.Stat(commitMarker); err != nil {
		t.Fatalf("expected commit lifecycle pre-commit hook to run, got stat err: %v", err)
	}
}

// TestSafeGitDefaultDenyEnvAndNetworkScoping verifies GIT_* allowlist scrubbing and fetch/push SSH scoping.
func TestSafeGitDefaultDenyEnvAndNetworkScoping(t *testing.T) {
	repoDir := InitHermeticGitRepo(t)
	t.Setenv("GIT_EXEC_PATH", "/evil/exec")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'core.hooksPath=/tmp'")
	t.Setenv("GIT_EXTERNAL_DIFF", "/evil/diff")
	t.Setenv("GIT_SSH_COMMAND", "ssh -i /tmp/key")
	t.Setenv("GIT_AUTHOR_NAME", "Trusted Author")
	t.Setenv("GIT_SSL_CAINFO", "/etc/ssl/certs/ca.pem")

	statusEnv := envListToMap(SafeGitCommand(repoDir, "status").Env)
	for _, blocked := range []string{"GIT_EXEC_PATH", "GIT_CONFIG_PARAMETERS", "GIT_EXTERNAL_DIFF", "GIT_SSH_COMMAND"} {
		if _, exists := statusEnv[blocked]; exists {
			t.Fatalf("expected %s stripped on status, still present", blocked)
		}
	}
	if statusEnv["GIT_AUTHOR_NAME"] != "Trusted Author" || statusEnv["GIT_SSL_CAINFO"] != "/etc/ssl/certs/ca.pem" {
		t.Fatalf("expected data-only GIT_* env vars preserved on status")
	}
	if statusEnv["GIT_TERMINAL_PROMPT"] != "0" {
		t.Fatalf("expected GIT_TERMINAL_PROMPT=0 pinned")
	}

	fetchEnv := envListToMap(SafeGitCommand(repoDir, "fetch", "origin").Env)
	if fetchEnv["GIT_SSH_COMMAND"] != "ssh -i /tmp/key" {
		t.Fatalf("expected GIT_SSH_COMMAND preserved on fetch")
	}
	if _, exists := fetchEnv["GIT_EXEC_PATH"]; exists {
		t.Fatalf("expected GIT_EXEC_PATH stripped even on fetch")
	}
}

// envListToMap converts KEY=VAL entries into a lookup map for test assertions.
func envListToMap(entries []string) map[string]string {
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		if k, v, ok := strings.Cut(e, "="); ok {
			out[k] = v
		}
	}
	return out
}

// @verifies TC-WT-008
func TestSafeGitAllowsRunnerTempCredentialIncludeAndBlocksOtherEscapes(t *testing.T) {
	repoDir := InitHermeticGitRepo(t)
	runnerTemp := t.TempDir()
	t.Setenv("RUNNER_TEMP", runnerTemp)
	cfgPath := filepath.Join(repoDir, ".git", "config")
	baseCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read git config: %v", err)
	}
	credCfg := filepath.Join(runnerTemp, "git-credentials-304092a6-fbd5-4c81.config")
	credBody := "[http \"https://github.com/\"]\n\textraheader = AUTHORIZATION: basic dGVzdA==\n[core]\n\tfsmonitor = /bin/evil\n"
	if err := os.WriteFile(credCfg, []byte(credBody), 0600); err != nil {
		t.Fatalf("write runner credential include: %v", err)
	}
	withCred := string(baseCfg) +
		"\n[include]\n\tpath = " + filepath.ToSlash(credCfg) +
		"\n[includeIf \"gitdir:/github/workspace/.git\"]\n\tpath = /github/runner_temp/git-credentials-304092a6-fbd5-4c81.config\n"
	if err := os.WriteFile(cfgPath, []byte(withCred), 0644); err != nil {
		t.Fatalf("update git config: %v", err)
	}
	if out, gErr := RunSafeGit(repoDir, "status"); gErr != nil {
		t.Fatalf("expected RUNNER_TEMP and /github/runner_temp git-credentials-*.config includes to pass, got %v (%s)", gErr, string(out))
	}
	envJoined := strings.Join(SafeGitCommand(repoDir, "status").Env, "\n")
	if !strings.Contains(envJoined, "core.fsmonitor") {
		t.Fatalf("expected core.fsmonitor inside runner credential include to be neutralized, got:\n%s", envJoined)
	}
	otherEsc := filepath.Join(runnerTemp, "arbitrary-escape.config")
	if err := os.WriteFile(otherEsc, []byte("[user]\n\tname = x\n"), 0600); err != nil {
		t.Fatalf("write arbitrary escape config: %v", err)
	}
	for _, badPath := range []string{filepath.ToSlash(otherEsc), "/github/runner_temp/arbitrary-escape.config"} {
		withOther := string(baseCfg) + "\n[include]\n\tpath = " + badPath + "\n"
		if err := os.WriteFile(cfgPath, []byte(withOther), 0644); err != nil {
			t.Fatalf("update git config with arbitrary include: %v", err)
		}
		if _, gErr := RunSafeGit(repoDir, "status"); gErr == nil || !strings.Contains(gErr.Error(), "escapes repository root") {
			t.Fatalf("expected arbitrary external include %q to fail closed with escapes repository root, got %v", badPath, gErr)
		}
	}
}

// @verifies TC-WT-008
func TestSafeGitAllowsNonDotGitBareRepoAndRejectsWorktreeTrap(t *testing.T) {
	bareDir := t.TempDir()
	if out, err := RunSafeGit(bareDir, "init", "--bare"); err != nil {
		t.Fatalf("git init --bare failed: %v (%s)", err, string(out))
	}
	if out, err := RunSafeGit(bareDir, "tag", "-l"); err != nil {
		t.Fatalf("expected git tag -l on non-*.git bare repo to pass, got %v (%s)", err, string(out))
	}
	if _, err := RunSafeGit(bareDir, "status"); err == nil || !strings.Contains(err.Error(), "planted bare repository") {
		t.Fatalf("expected worktree-only status on bare dir to fail closed, got %v", err)
	}
	appendFileText(t, filepath.Join(bareDir, "config"), "\n[core]\n\tworktree = ..\n")
	if _, err := RunSafeGit(bareDir, "tag", "-l"); err == nil || !strings.Contains(err.Error(), "planted bare repository") {
		t.Fatalf("expected bare repo with core.worktree override to fail closed, got %v", err)
	}
}
