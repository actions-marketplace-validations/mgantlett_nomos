// @intent task_lifecycle_cli_spec.md
package taskcmd

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/intentlint"
	"github.com/spf13/cobra"
)

var squashTwinTrailerRe = regexp.MustCompile(`(?i)^\s*Twin:\s*([A-Z]+-\d+)\s*$`)

// TaskBranchSquashParams configures atomic soft-squash prior to 2PC trunk fast-forward merge.
type TaskBranchSquashParams struct {
	RepoRoot        string
	WtPath          string
	TaskKey         string
	TaskRecord      *task.TaskRecord
	WalkthroughPath string
	RawWalkthrough  string
}

// NewTaskCommitCmd constructs the canonical 'nomos task commit' subcommand.
func NewTaskCommitCmd() *cobra.Command {
	opts := &CommitCmdOptions{}

	cmd := &cobra.Command{
		Use:     "commit [TASK_KEY]",
		Short:   "Record a Golden Conventional Commit with hydrated rationale and Task trailer",
		Long:    tui.HelpTaskCommitLong,
		Example: tui.HelpTaskCommitExample,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return RunTaskCommitCmd(args, opts)
		},
	}

	cmd.Flags().StringVarP(&opts.Summary, "message", "m", "", "Commit summary line (normalized to <=72-rune Conventional Commit subject)")
	cmd.Flags().StringVar(&opts.Rationale, "rationale", "", "Problem context and architectural rationale (defaults to Living Ledger Scope & Context)")
	cmd.Flags().StringVar(&opts.Mechanics, "mechanics", "", "Optional key design mechanics (defaults to deduplicated walkthrough or Acceptance Criteria)")
	cmd.Flags().StringVarP(&opts.WalkthroughFile, "file", "F", "", "Optional walkthrough markdown file to hydrate commit prose")
	cmd.Flags().StringVarP(&opts.Dir, "dir", "d", "", "Working directory")
	cmd.Flags().BoolVarP(&opts.AutoStage, "all", "a", true, "Automatically stage all modified files")
	return cmd
}

// RunTaskCommitCmd stages changes (when enabled), hydrates the Golden Commit message, and executes git commit.
func RunTaskCommitCmd(args []string, opts *CommitCmdOptions) error {
	taskKey, err := ResolveTaskKeyForCommit(args, opts)
	if err != nil {
		return err
	}
	dir, err := resolveCommitWorkingDir(taskKey, opts)
	if err != nil {
		return err
	}
	if opts.AutoStage {
		if out, sErr := workspace.SafeGitCommand(dir, "add", "-A").CombinedOutput(); sErr != nil {
			return types.NewNomosError(types.ErrCodeSubstrate, "failed staging files: %s", string(out))
		}
	}

	msg := HydrateCommitMessage(BuildCommitHydrationContext(taskKey, dir, opts), opts)
	if twinErr := enforcePreCommitIntentTwinMode(dir, taskKey, msg); twinErr != nil {
		return twinErr
	}

	commitCmd := workspace.SafeGitCommand(dir, "commit", "-m", msg)
	commitCmd.Env = append(commitCmd.Env, "NOMOS_COMMIT_IN_PROGRESS=1")
	out, err := commitCmd.CombinedOutput()
	if err != nil {
		outStr := string(out)
		if strings.Contains(outStr, "Plane Separation Invariant") || strings.Contains(outStr, "Law 7 violation") {
			return types.NewNomosError(types.ErrCodeCrossPlaneMutation, "cross-plane mutation prohibited (Law 7):\n%s", strings.TrimSpace(outStr))
		}
		return types.NewNomosError(types.ErrCodeBoundary, "commit failed: %s", outStr)
	}
	if repoRoot, rErr := workspace.FindRepoRoot(dir); rErr == nil {
		AutoRenewDistributedClaim(repoRoot, taskKey, nil)
	}

	fmt.Printf("✅ %s %s\n", tui.UiSuccessStyle.Render("Golden Commit recorded for"), tui.StyleTaskKey(taskKey))
	fmt.Println(tui.UiMutedStyle.Render(strings.TrimSpace(string(out))))
	tui.RenderPhaseTransitionNextActions(os.Stdout, types.PhaseReview, taskKey, dir, "")
	return nil
}

func enforcePreCommitIntentTwinMode(dir, taskKey, commitMsg string) error {
	cfgTarget := dir
	if pr, err := workspace.FindRepoRoot(dir); err == nil && pr != "" {
		cfgTarget = pr
	}
	cfg, err := config.LoadConfig(cfgTarget)
	if err != nil || cfg == nil {
		return nil
	}
	mode := cfg.Governance.QualityGates.EffectiveIntentTwinMode()
	if violation := intentlint.ValidateWorktreeIntentTwin(dir, commitMsg, mode); violation != "" {
		return types.NewNomosError(types.ErrCodeBoundary, "%s\n  Remedy: %s", violation, intentlint.IntentTwinModeRemedy(taskKey))
	}
	return nil
}

func resolveCommitWorkingDir(taskKey string, opts *CommitCmdOptions) (string, error) {
	if opts != nil && opts.Dir != "" {
		return opts.Dir, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if !strings.Contains(filepath.ToSlash(dir), "/worktrees/") && taskKey != "" {
		if mgr, mErr := workspace.NewManager(dir); mErr == nil {
			if wt := mgr.WorktreePath(taskKey); dirExists(wt) {
				return wt, nil
			}
		}
	}
	return dir, nil
}

func dirExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// ResolveTaskKeyForCommit resolves the target task key from explicit CLI args, worktree dir name, or feature/* branch.
func ResolveTaskKeyForCommit(args []string, opts *CommitCmdOptions) (string, error) {
	if len(args) > 0 {
		key := strings.ToUpper(strings.TrimSpace(args[0]))
		if err := task.ValidateTaskKey(key); err != nil {
			return "", err
		}
		return key, nil
	}
	dir := ""
	if opts != nil {
		dir = opts.Dir
	}
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = cwd
	}
	if key := hookcmd.ExtractTaskKeyFromDirName(filepath.Base(dir)); key != "" {
		return key, nil
	}
	if out, err := workspace.SafeGitCommand(dir, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		if branch := strings.TrimSpace(string(out)); strings.HasPrefix(branch, "feature/") {
			candKey := strings.TrimPrefix(branch, "feature/")
			if task.ValidateTaskKey(candKey) == nil {
				return candKey, nil
			}
		}
	}
	return "", types.NewNomosError(types.ErrCodeValidationFailed, "cannot resolve active task key; pass TASK_KEY explicitly or run inside a task worktree")
}

// FormatCommitMessage hydrates the canonical Golden Conventional Commit string for taskKey and opts.
func FormatCommitMessage(taskKey string, opts *CommitCmdOptions) string {
	var dir string
	if opts != nil {
		dir = opts.Dir
	}
	return HydrateCommitMessage(BuildCommitHydrationContext(taskKey, dir, opts), opts)
}

// SquashTaskBranchIfNeeded collapses multi-commit or merge-tainted task branches into one atomic Golden Commit.
func SquashTaskBranchIfNeeded(p TaskBranchSquashParams) (bool, error) {
	if !dirExists(p.WtPath) {
		return false, nil
	}
	trunkSHA, headSHA, ok := resolveSquashRangeSHAs(p.RepoRoot, p.WtPath, DetectDefaultBranch(p.RepoRoot))
	if !ok || trunkSHA == headSHA {
		return false, nil
	}
	revRange := fmt.Sprintf("%s..%s", trunkSHA, headSHA)
	needed, nErr := rangeRequiresAtomicSquash(p.WtPath, revRange)
	if nErr != nil || !needed {
		return false, nErr
	}
	primarySubj := extractPrimaryNonMergeSubject(p.WtPath, revRange)
	extraTwins := collectUniqueRangeTwins(p.WtPath, revRange)
	return true, performAtomicSoftSquash(p, trunkSHA, headSHA, primarySubj, extraTwins)
}

func resolveSquashRangeSHAs(repoRoot, wtPath, trunk string) (string, string, bool) {
	trunkDir := repoRoot
	if strings.TrimSpace(trunkDir) == "" {
		trunkDir = wtPath
	}
	tOut, tErr := workspace.SafeGitCommand(trunkDir, "rev-parse", "--verify", trunk).Output()
	hOut, hErr := workspace.SafeGitCommand(wtPath, "rev-parse", "--verify", "HEAD").Output()
	if tErr != nil || hErr != nil {
		return "", "", false
	}
	tSHA, hSHA := strings.TrimSpace(string(tOut)), strings.TrimSpace(string(hOut))
	return tSHA, hSHA, tSHA != "" && hSHA != ""
}

func rangeRequiresAtomicSquash(wtPath, revRange string) (bool, error) {
	total, err := countRangeCommits(wtPath, revRange, false)
	if err != nil || total > 1 {
		return total > 1, err
	}
	merges, mErr := countRangeCommits(wtPath, revRange, true)
	return merges > 0, mErr
}

func countRangeCommits(wtPath, revRange string, mergesOnly bool) (int, error) {
	args := []string{"rev-list", "--count"}
	if mergesOnly {
		args = append(args, "--merges")
	}
	out, err := workspace.SafeGitCommand(wtPath, append(args, revRange)...).Output()
	if err != nil {
		return 0, types.NewNomosError(types.ErrCodeBoundary, "failed counting commits in %s: %v", revRange, err)
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(string(out)))
	if convErr != nil {
		return 0, types.NewNomosError(types.ErrCodeBoundary, "invalid commit count %q: %v", strings.TrimSpace(string(out)), convErr)
	}
	return n, nil
}

func extractPrimaryNonMergeSubject(wtPath, revRange string) string {
	out, err := workspace.SafeGitCommand(wtPath, "log", "--reverse", "--no-merges", "--format=%s", revRange).Output()
	if err != nil {
		return ""
	}
	fallback := ""
	for _, raw := range strings.Split(string(out), "\n") {
		cleaned := strings.TrimSpace(leadingTaskKeyRe.ReplaceAllString(strings.TrimSpace(raw), ""))
		if cleaned == "" {
			continue
		}
		if fallback == "" {
			fallback = cleaned
		}
		if conventionalSubjectRe.MatchString(cleaned) {
			return cleaned
		}
	}
	return fallback
}

func collectUniqueRangeTwins(wtPath, revRange string) []string {
	out, err := workspace.SafeGitCommand(wtPath, "log", "--reverse", "--format=%b", revRange).Output()
	if err != nil {
		return nil
	}
	return parseTwinTrailersFromText(string(out))
}

func parseTwinTrailersFromText(text string) []string {
	seen := make(map[string]bool)
	var twins []string
	for _, line := range strings.Split(text, "\n") {
		if m := squashTwinTrailerRe.FindStringSubmatch(line); len(m) == 2 {
			if key := strings.ToUpper(strings.TrimSpace(m[1])); key != "" && !seen[key] {
				seen[key] = true
				twins = append(twins, key)
			}
		}
	}
	return twins
}

func appendMissingTwinTrailers(msg string, twins []string) string {
	if len(twins) == 0 {
		return msg
	}
	existing := make(map[string]bool)
	for _, key := range parseTwinTrailersFromText(msg) {
		existing[key] = true
	}
	out := strings.TrimRight(msg, "\n")
	for _, raw := range twins {
		if key := strings.ToUpper(strings.TrimSpace(raw)); key != "" && !existing[key] {
			existing[key] = true
			out += "\nTwin: " + key
		}
	}
	return out + "\n"
}

func performAtomicSoftSquash(p TaskBranchSquashParams, trunkSHA, headSHA, primarySubj string, extraTwins []string) error {
	if out, err := workspace.SafeGitCommand(p.WtPath, "reset", "--soft", trunkSHA).CombinedOutput(); err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed soft-resetting task branch for squash: %s", strings.TrimSpace(string(out)))
	}
	if workspace.SafeGitCommand(p.WtPath, "diff", "--cached", "--quiet").Run() == nil {
		restoreBranchSoftHead(p.WtPath, headSHA)
		return types.NewNomosError(types.ErrCodeValidationFailed, "squashed task branch %s has an empty diff against trunk", p.TaskKey)
	}
	opts := &CommitCmdOptions{
		Summary: primarySubj, Rationale: strings.TrimSpace(p.RawWalkthrough),
		WalkthroughFile: p.WalkthroughPath, Dir: p.WtPath, TaskRecord: p.TaskRecord,
	}
	msg := appendMissingTwinTrailers(HydrateCommitMessage(BuildCommitHydrationContext(p.TaskKey, p.WtPath, opts), opts), extraTwins)
	cmd := workspace.SafeGitCommand(p.WtPath, "commit", "-m", msg)
	cmd.Env = append(cmd.Env, "NOMOS_COMMIT_IN_PROGRESS=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		restoreBranchSoftHead(p.WtPath, headSHA)
		return types.NewNomosError(types.ErrCodeBoundary, "failed recording squashed atomic commit for %s: %s", p.TaskKey, strings.TrimSpace(string(out)))
	}
	return nil
}

func restoreBranchSoftHead(wtPath, headSHA string) {
	if err := workspace.SafeGitCommand(wtPath, "reset", "--soft", headSHA).Run(); err != nil {
		// best-effort rollback to preserve pre-squash commit graph
	}
}
