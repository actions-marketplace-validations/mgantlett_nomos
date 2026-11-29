// Package cli implements Tier 1 agent adapters, software physics telemetry,
// release readiness, upgrades, and CLI command dispatch contracts.
package cli

import (
	"fmt"
	"github.com/mgantlett/nomos/substrate/cli/commitmsg"
	"github.com/mgantlett/nomos/substrate/cli/diag"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"github.com/spf13/cobra"
)

func newTaskCommitCmd() *cobra.Command {
	opts := &commitmsg.CommitCmdOptions{}

	cmd := &cobra.Command{
		Use:     "commit [TASK_KEY]",
		Short:   "Record a Golden Conventional Commit with hydrated rationale and Task trailer",
		Long:    tui.HelpTaskCommitLong,
		Example: tui.HelpTaskCommitExample,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTaskCommitCmd(args, opts)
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

func runTaskCommitCmd(args []string, opts *commitmsg.CommitCmdOptions) error {
	taskKey, err := resolveTaskKeyForCommit(args, opts)
	if err != nil {
		return err
	}

	dir, err := resolveCommitWorkingDir(taskKey, opts)
	if err != nil {
		return err
	}

	if opts.AutoStage {
		stageCmd := workspace.SafeGitCommand(dir, "add", "-A")
		if out, sErr := stageCmd.CombinedOutput(); sErr != nil {
			return types.NewNomosError(types.ErrCodeSubstrate, "failed staging files: %s", string(out))
		}
	}

	ctx := commitmsg.BuildCommitHydrationContext(taskKey, dir, opts)
	msg := commitmsg.HydrateCommitMessage(ctx, opts)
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

	fmt.Printf("✅ %s %s\n",
		tui.UiSuccessStyle.Render("Golden Commit recorded for"),
		tui.StyleTaskKey(taskKey))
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
	if violation := verify.ValidateWorktreeIntentTwin(dir, commitMsg, mode); violation != "" {
		return types.NewNomosError(
			types.ErrCodeBoundary,
			"%s\n  Remedy: %s",
			violation,
			verify.IntentTwinModeRemedy(taskKey),
		)
	}
	return nil
}

func resolveCommitWorkingDir(taskKey string, opts *commitmsg.CommitCmdOptions) (string, error) {
	if opts != nil && opts.Dir != "" {
		return opts.Dir, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	if !strings.Contains(filepath.ToSlash(dir), "/worktrees/") && taskKey != "" {
		if mgr, mErr := workspace.NewManager(dir); mErr == nil {
			wt := mgr.WorktreePath(taskKey)
			if fi, sErr := os.Stat(wt); sErr == nil && fi.IsDir() {
				dir = wt
			}
		}
	}
	return dir, nil
}

func resolveTaskKeyForCommit(args []string, opts *commitmsg.CommitCmdOptions) (string, error) {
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

	branchCmd := workspace.SafeGitCommand(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if out, err := branchCmd.Output(); err == nil {
		branch := strings.TrimSpace(string(out))
		if strings.HasPrefix(branch, "feature/") {
			candKey := strings.TrimPrefix(branch, "feature/")
			if err := task.ValidateTaskKey(candKey); err == nil {
				return candKey, nil
			}
		}
	}

	return "", types.NewNomosError(types.ErrCodeValidationFailed, "cannot resolve active task key; pass TASK_KEY explicitly or run inside a task worktree")
}

func formatCommitMessage(taskKey string, opts *commitmsg.CommitCmdOptions) string {
	var dir string
	if opts != nil {
		dir = opts.Dir
	}
	ctx := commitmsg.BuildCommitHydrationContext(taskKey, dir, opts)
	return commitmsg.HydrateCommitMessage(ctx, opts)
}

func executeGateCheckForTask(taskKey string) (*verify.PipelineReport, error) {
	repoRoot, worktreePath := resolveTaskGateTargets(taskKey)
	if cached := loadValidWorktreeVerifyReceipt(repoRoot, worktreePath, taskKey, time.Now()); cached != nil {
		fmt.Printf("🔍 %s %s %s\n",
			tui.UiSuccessStyle.Render("DoD Verification Succeeded:"),
			tui.UiBoldValueStyle.Render(fmt.Sprintf("%d/%d gates passed", cached.GatesPassed, cached.GatesTotal)),
			tui.UiMutedStyle.Render("(clean-tree receipt cache)"))
		return cached, nil
	}

	ctx := &vscope.VerifyContext{
		RepoRoot:     repoRoot,
		WorktreePath: worktreePath,
		TaskID:       taskKey,
		Phase:        "REVIEW",
	}
	pipeline := verify.NewPipeline(verify.DefaultBaselineGates())
	report, err := pipeline.Execute(ctx)
	diag.RecordVerificationAnomalies(repoRoot, taskKey, "task-review", report, err)
	if err != nil {
		invalidateWorktreeVerifyReceipt(repoRoot, worktreePath)
		return nil, err
	}
	if !report.Passed {
		invalidateWorktreeVerifyReceipt(repoRoot, worktreePath)
		recordFailedReportTraps(repoRoot, worktreePath, taskKey, report)
		return nil, formatFailedTaskGateReport(report)
	}
	saveWorktreeVerifyReceipt(repoRoot, worktreePath, taskKey, report)
	fmt.Printf("🔍 %s %s\n",
		tui.UiSuccessStyle.Render("DoD Verification Succeeded:"),
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%d/%d gates passed", report.GatesPassed, report.GatesTotal)))
	return report, nil
}

func formatFailedTaskGateReport(report *verify.PipelineReport) error {
	var failedMsgs []string
	for _, res := range report.GateResults {
		if !res.Passed {
			if res.GateName == "Plane Separation Invariant" {
				nErr := types.NewNomosError(types.ErrCodeCrossPlaneMutation, "%s", res.Message)
				nErr.Remedy = res.Remedy
				return nErr
			}
			failedMsgs = append(failedMsgs, fmt.Sprintf("%s: %s", res.GateName, res.Message))
		}
	}
	return types.NewNomosError(types.ErrCodeInvariant, "DoD verification failed: %d/%d gates passed\n  - %s",
		report.GatesPassed, report.GatesTotal, strings.Join(failedMsgs, "\n  - "))
}

var (
	squashLeadingKeyPat      = regexp.MustCompile(`^(?i)\[(?:task\s+)?(?:int|sub|arc)-[0-9]+[a-z]?(?:-[a-z0-9-]+)?\]\s*`)
	squashConventionalSubjRe = regexp.MustCompile(`^([a-zA-Z]+)(\([a-zA-Z0-9_,/-]+\))?!?:\s+(.+)$`)
	squashTwinTrailerRe      = regexp.MustCompile(`(?i)^\s*Twin:\s*([A-Z]+-\d+)\s*$`)
)

type taskBranchSquashParams struct {
	repoRoot        string
	wtPath          string
	taskKey         string
	taskRecord      *task.TaskRecord
	walkthroughPath string
	rawWalkthrough  string
}

func squashTaskBranchIfNeeded(p taskBranchSquashParams) (bool, error) {
	if fi, err := os.Stat(p.wtPath); err != nil || !fi.IsDir() {
		return false, nil
	}
	trunkSHA, headSHA, ok := resolveSquashRangeSHAs(p.repoRoot, p.wtPath, detectDefaultBranch(p.repoRoot))
	if !ok || trunkSHA == headSHA {
		return false, nil
	}
	revRange := fmt.Sprintf("%s..%s", trunkSHA, headSHA)
	needed, nErr := rangeRequiresAtomicSquash(p.wtPath, revRange)
	if nErr != nil || !needed {
		return false, nErr
	}
	primarySubj := extractPrimaryNonMergeSubject(p.wtPath, revRange)
	extraTwins := collectUniqueRangeTwins(p.wtPath, revRange)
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
		cleaned := strings.TrimSpace(squashLeadingKeyPat.ReplaceAllString(strings.TrimSpace(raw), ""))
		if cleaned == "" {
			continue
		}
		if fallback == "" {
			fallback = cleaned
		}
		if squashConventionalSubjRe.MatchString(cleaned) {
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
			key := strings.ToUpper(strings.TrimSpace(m[1]))
			if key != "" && !seen[key] {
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
		key := strings.ToUpper(strings.TrimSpace(raw))
		if key != "" && !existing[key] {
			existing[key] = true
			out += "\nTwin: " + key
		}
	}
	return out + "\n"
}

func performAtomicSoftSquash(p taskBranchSquashParams, trunkSHA, headSHA, primarySubj string, extraTwins []string) error {
	if out, err := workspace.SafeGitCommand(p.wtPath, "reset", "--soft", trunkSHA).CombinedOutput(); err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed soft-resetting task branch for squash: %s", strings.TrimSpace(string(out)))
	}
	if workspace.SafeGitCommand(p.wtPath, "diff", "--cached", "--quiet").Run() == nil {
		restoreBranchSoftHead(p.wtPath, headSHA)
		return types.NewNomosError(types.ErrCodeValidationFailed, "squashed task branch %s has an empty diff against trunk", p.taskKey)
	}
	opts := &commitmsg.CommitCmdOptions{
		Summary:         primarySubj,
		Rationale:       strings.TrimSpace(p.rawWalkthrough),
		WalkthroughFile: p.walkthroughPath,
		Dir:             p.wtPath,
		TaskRecord:      p.taskRecord,
	}
	msg := appendMissingTwinTrailers(commitmsg.HydrateCommitMessage(commitmsg.BuildCommitHydrationContext(p.taskKey, p.wtPath, opts), opts), extraTwins)
	cmd := workspace.SafeGitCommand(p.wtPath, "commit", "-m", msg)
	cmd.Env = append(cmd.Env, "NOMOS_COMMIT_IN_PROGRESS=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		restoreBranchSoftHead(p.wtPath, headSHA)
		return types.NewNomosError(types.ErrCodeBoundary, "failed recording squashed atomic commit for %s: %s", p.taskKey, strings.TrimSpace(string(out)))
	}
	return nil
}

func restoreBranchSoftHead(wtPath, headSHA string) {
	if err := workspace.SafeGitCommand(wtPath, "reset", "--soft", headSHA).Run(); err != nil {
		// best-effort rollback to preserve pre-squash commit graph
	}
}
