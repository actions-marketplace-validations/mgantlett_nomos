// Package workspace provides workspace isolation, git hook management, and hermetic subprocess execution.
package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

// SanitizedGitEnv returns the current operating system environment scrubbed of untrusted GIT_* overrides.
// Only data-only identity and TLS CA variables are retained, and GIT_TERMINAL_PROMPT=0 is pinned.
func SanitizedGitEnv() []string {
	return sanitizeGitEnvForSubcmd("")
}

// SafeGitCommand creates an *exec.Cmd targeting dir with hostile-repo config pins and scrubbed environment.
func SafeGitCommand(dir string, args ...string) *exec.Cmd {
	hardenedArgs, env, err := prepareHardenedGitInvocation(dir, args)
	if err != nil {
		return &exec.Cmd{Path: "git", Args: append([]string{"git"}, args...), Dir: dir, Err: err}
	}
	cmd := exec.Command("git", hardenedArgs...)
	cmd.Dir = dir
	cmd.Env = env
	return cmd
}

// RunSafeGit executes a git command in the target directory with a scrubbed environment and returns the output.
func RunSafeGit(dir string, args ...string) ([]byte, error) {
	cmd := SafeGitCommand(dir, args...)
	return cmd.CombinedOutput()
}

// SafeGitCommandContext creates a context-bounded *exec.Cmd targeting dir with hostile-repo config pins and scrubbed environment.
func SafeGitCommandContext(ctx context.Context, dir string, args ...string) *exec.Cmd {
	hardenedArgs, env, err := prepareHardenedGitInvocation(dir, args)
	if err != nil {
		return &exec.Cmd{Path: "git", Args: append([]string{"git"}, args...), Dir: dir, Err: err}
	}
	cmd := exec.CommandContext(ctx, "git", hardenedArgs...)
	cmd.Dir = dir
	cmd.Env = env
	return cmd
}

// RunSafeGitContext executes a context-bounded git command in dir with a scrubbed environment.
func RunSafeGitContext(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := SafeGitCommandContext(ctx, dir, args...)
	return cmd.CombinedOutput()
}

// FindRepoRoot discovers the root git repository directory containing the primary .git directory,
// rejecting hostile .git symlinks and escaping gitdir pointers before invoking git.
func FindRepoRoot(startDir string) (string, error) {
	if _, topoErr := validateSafeDotGitTopology(startDir, constants.CmdRevParse, nil); topoErr != nil {
		return "", topoErr
	}
	if root, err := findGitCommonDir(startDir); err == nil {
		return root, nil
	}
	return walkUpForGitDir(startDir)
}

// FindWorkingTreeRoot discovers the top-level directory of the current working tree or worktree,
// strictly respecting transient worktree boundaries.
func FindWorkingTreeRoot(startDir string) (string, error) {
	cmd := SafeGitCommand(startDir, constants.CmdRevParse, "--show-toplevel")
	out, err := cmd.Output()
	if err == nil {
		top := strings.TrimSpace(string(out))
		if top != "" {
			return filepath.Clean(top), nil
		}
	}
	return FindRepoRoot(startDir)
}

func findGitCommonDir(startDir string) (string, error) {
	cmd := SafeGitCommand(startDir, constants.CmdRevParse, "--git-common-dir")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	gitCommon := strings.TrimSpace(string(out))
	if !filepath.IsAbs(gitCommon) {
		base := startDir
		if base == "" {
			var err error
			if base, err = os.Getwd(); err != nil {
				return "", err
			}
		} else if absBase, absErr := filepath.Abs(base); absErr == nil {
			base = absBase
		}
		gitCommon = filepath.Join(base, gitCommon)
	}
	repoRoot := filepath.Clean(filepath.Dir(gitCommon))
	if absRoot, absErr := filepath.Abs(repoRoot); absErr == nil {
		repoRoot = absRoot
	}
	if isGitDir(repoRoot) {
		return repoRoot, nil
	}
	return "", types.NewNomosError(types.ErrCodeBoundary, "git common dir invalid")
}

func walkUpForGitDir(startDir string) (string, error) {
	curr := startDir
	if curr == "" {
		var err error
		if curr, err = os.Getwd(); err != nil {
			return "", err
		}
	} else if absCurr, absErr := filepath.Abs(curr); absErr == nil {
		curr = absCurr
	}
	for i := 0; i < 10; i++ {
		if isGitDir(curr) {
			return filepath.Clean(curr), nil
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			break
		}
		curr = parent
	}
	return "", types.NewNomosError(types.ErrCodeBoundary, "unable to determine repository root")
}

// isGitDir reports whether dir contains a real, non-symlink .git directory.
func isGitDir(dir string) bool {
	fi, statErr := os.Lstat(filepath.Join(dir, gitDirName))
	return statErr == nil && fi.Mode()&os.ModeSymlink == 0 && fi.IsDir()
}

// TestingHelper abstracts testing.TB without requiring testing package imports in production code.
type TestingHelper interface {
	Helper()
	TempDir() string
	Fatalf(format string, args ...any)
}

// InitHermeticGitRepo provisions an isolated temporary git repository with sanitized environment for tests.
func InitHermeticGitRepo(t TestingHelper) string {
	t.Helper()
	dir := t.TempDir()

	runCmd := func(args ...string) {
		cmd := SafeGitCommand(dir, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v, out: %s", args, err, out)
		}
	}

	runCmd("init", "-b", constants.ValMain)
	testFile := filepath.Join(dir, "README.md")
	if err := os.WriteFile(testFile, []byte("# Hermetic Test Repo\n"), 0644); err != nil {
		t.Fatalf("failed creating test file: %v", err)
	}
	runCmd(constants.DirConfig, "user.name", "Hermetic Nomos")
	runCmd(constants.DirConfig, "user.email", "hermetic@nomos.local")
	runCmd("add", ".")
	runCmd("commit", "-m", "initial hermetic commit")

	return dir
}
