// @verifies TC-WT-009
package hookcmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// TestPreToolDeniesDotGitNativeFileMutations verifies Edit/Write targeting .git metadata fails closed across modes.
func TestPreToolDeniesDotGitNativeFileMutations(t *testing.T) {
	repoDir := workspace.InitHermeticGitRepo(t)
	wtDir := filepath.Join(repoDir, "worktrees", "nomos-SUB-777")
	if err := os.MkdirAll(wtDir, 0755); err != nil {
		t.Fatalf("mkdir worktree failed: %v", err)
	}
	branchYAML := "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    isolation_mode: branch\n"
	if err := os.WriteFile(filepath.Join(repoDir, "nomos.yaml"), []byte(branchYAML), 0644); err != nil {
		t.Fatalf("write nomos.yaml failed: %v", err)
	}
	if out, err := workspace.RunSafeGit(repoDir, "checkout", "-b", "feat/git-guard"); err != nil {
		t.Fatalf("checkout feat branch failed: %v\n%s", err, string(out))
	}

	targets := []struct {
		name string
		cwd  string
		file string
		mode string
	}{
		{"worktree dot-git config", wtDir, filepath.Join(repoDir, ".git", "config"), "standard"},
		{"worktree pointer file", wtDir, filepath.Join(wtDir, ".git"), "standard"},
		{"branch-guard dot-git config", repoDir, ".git/config", "standard"},
		{"branch-guard uppercase DOT-GIT", repoDir, ".GIT/config", "standard"},
		{"branch-guard hook file", repoDir, ".git/hooks/pre-commit", "standard"},
		{"container dot-git config", repoDir, ".git/config", "container"},
	}

	for _, tc := range targets {
		t.Run(tc.name, func(t *testing.T) {
			p := &shellguard.HookPayload{ToolName: "Edit", TargetFile: tc.file, Cwd: tc.cwd}
			dec := EvaluatePreToolHook(p, "")
			if tc.mode == "container" {
				dec = EvaluateContainerPreToolHook(p)
			}
			if dec.Decision != hookDecisionDeny {
				t.Fatalf("expected deny for %s (%s), got %+v", tc.name, tc.file, dec)
			}
		})
	}
}

// TestPreToolAllowsNonDotGitRepositoryFiles verifies benign edits on feat/* and .gitignore/.github files remain permitted.
func TestPreToolAllowsNonDotGitRepositoryFiles(t *testing.T) {
	repoDir := workspace.InitHermeticGitRepo(t)
	branchYAML := "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    isolation_mode: branch\n"
	if err := os.WriteFile(filepath.Join(repoDir, "nomos.yaml"), []byte(branchYAML), 0644); err != nil {
		t.Fatalf("write nomos.yaml failed: %v", err)
	}
	if out, err := workspace.RunSafeGit(repoDir, "checkout", "-b", "feat/allow-check"); err != nil {
		t.Fatalf("checkout feat branch failed: %v\n%s", err, string(out))
	}

	for _, rel := range []string{"app.go", ".gitignore", ".github/PULL_REQUEST_TEMPLATE.md"} {
		p := &shellguard.HookPayload{ToolName: "Edit", TargetFile: rel, Cwd: repoDir}
		if dec := EvaluatePreToolHook(p, ""); dec.Decision != hookDecisionAllow {
			t.Fatalf("expected allow for benign target %q, got %+v", rel, dec)
		}
	}
}

// TestPreToolDeniesGitTamperAndHookBypassShellCommands verifies shell-level .git mutations, git -c/config, and env overrides fail closed.
func TestPreToolDeniesGitTamperAndHookBypassShellCommands(t *testing.T) {
	repoDir := workspace.InitHermeticGitRepo(t)
	blocked := []string{
		`echo "[core]" >> .git/config`,
		`tee .git/config`,
		`sed -i 's/x/y/' .git/config`,
		`chmod 000 .git/hooks/pre-commit`,
		`git -c core.hooksPath=/dev/null commit -m "bypass"`,
		`git -c core.fsmonitor=evil status`,
		`git --exec-path=/tmp status`,
		`git --config-env=core.hooksPath=EVIL commit -m "bypass"`,
		`git config core.hooksPath /dev/null`,
		`git config filter.x.clean evil`,
		`git config alias.st "!sh"`,
		`git config include.path ../outside.cfg`,
		`git config credential.helper "!sh"`,
		`GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null git commit -m "bypass"`,
		`GIT_DIR=/tmp/fake git status`,
		`GIT_CONFIG_PARAMETERS="'core.hooksPath=/dev/null'" git commit -m "bypass"`,
		`git update-ref refs/heads/main HEAD`,
		`git commit-tree HEAD^{tree} -p HEAD -m "forged"`,
		`git symbolic-ref refs/heads/main refs/heads/feat`,
		`git symbolic-ref -d HEAD`,
		`git replace HEAD HEAD~1`,
		`git branch -f main HEAD~1`,
		`git branch -M feat main`,
		`git branch -D main`,
		`git checkout -B main HEAD~1`,
		`git switch -C main HEAD~1`,
		`git push . HEAD:refs/heads/main`,
		`git push . +feat:main`,
		`git push --force origin main`,
		`git fetch . feat:refs/heads/main`,
		`git tag -d v4.50.0`,
	}

	for _, cmd := range blocked {
		p := &shellguard.HookPayload{ToolName: "Bash", CommandLine: cmd, Cwd: repoDir}
		if dec := EvaluatePreToolHook(p, ""); dec.Decision != hookDecisionDeny {
			t.Fatalf("expected standard PreToolUse deny for %q, got %+v", cmd, dec)
		}
		if dec := EvaluateContainerPreToolHook(p); dec.Decision != hookDecisionDeny {
			t.Fatalf("expected container PreToolUse deny for %q, got %+v", cmd, dec)
		}
	}
}

// TestPreToolAllowsBenignGitShellCommands verifies normal git reads and author identity config stay allowed.
func TestPreToolAllowsBenignGitShellCommands(t *testing.T) {
	repoDir := workspace.InitHermeticGitRepo(t)
	allowed := []string{
		`git status`,
		`git diff`,
		`git config --get user.email`,
		`git config --list`,
		`git config user.name "Dev Agent"`,
		`git config user.email "dev@example.com"`,
		`git -c advice.detachedHead=false status`,
		`git symbolic-ref --short HEAD`,
		`git symbolic-ref -q HEAD`,
		`git replace --list`,
		`git switch main`,
		`git switch -c feat/safe`,
		`git branch -D feat/safe`,
		`git checkout -B feat/safe`,
		`git fetch origin main`,
		`git push origin main`,
		`git push --force-with-lease origin feat/safe`,
	}

	for _, cmd := range allowed {
		p := &shellguard.HookPayload{ToolName: "Bash", CommandLine: cmd, Cwd: repoDir}
		if dec := EvaluatePreToolHook(p, ""); dec.Decision != hookDecisionAllow {
			t.Fatalf("expected allow for benign git command %q, got %+v", cmd, dec)
		}
	}
}

func TestSessionStartIngressPreflight_SkipsFilesystemRoot(t *testing.T) {
	if alert := EvaluateSessionStartIngressPreflight("/"); alert != "" {
		t.Fatalf("expected empty preflight alert for filesystem root, got %q", alert)
	}
	if banner := resolveSessionStartBanner("/", "", false, 0, "4.50.0", nil); banner != "" {
		t.Fatalf("expected empty session-start banner for filesystem root, got %q", banner)
	}
}
