package cli

import (
	"fmt"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/inspectcmd"
	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/session"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/intentlint"
	"github.com/spf13/cobra"
)

func newTaskSyncCmd() *cobra.Command {
	var walkthroughPath, inlineSummary string
	var coupledPair bool

	cmd := &cobra.Command{
		Use:     "sync <key>",
		Short:   "2PC release: evaluate DoD gates, merge to trunk, and prune worktree",
		Long:    tui.HelpTaskSyncLong,
		Example: tui.HelpTaskSyncExample,
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeTaskSyncCommand(coupledPair, args, walkthroughPath, inlineSummary)
		},
	}
	cmd.Flags().StringVarP(&walkthroughPath, "file", "F", "", "Path to walkthrough markdown file")
	cmd.Flags().StringVarP(&inlineSummary, "message", "m", "", "Inline walkthrough summary for 1-turn atomic sync (mutually exclusive with -F)")
	cmd.Flags().BoolVar(&coupledPair, "pair", false, "Atomically verify union tree and sync one twinned INT-* and SUB-* pair")
	return cmd
}

func executeTaskSyncCommand(coupledPair bool, args []string, walkthroughPath, inlineSummary string) error {
	if coupledPair {
		if len(args) != 2 {
			return types.NewNomosError(types.ErrCodeValidationFailed, "nomos task sync --pair requires exactly 2 keys (<INT-KEY> <SUB-KEY>), got %d", len(args)).
				WithRemedy("invoke: nomos task sync --pair INT-<N> SUB-<N> -m \"<summary>\"")
		}
		keyA := strings.ToUpper(strings.TrimSpace(args[0]))
		keyB := strings.ToUpper(strings.TrimSpace(args[1]))
		rawWalkthrough, err := resolveSyncWalkthroughInput(keyB, walkthroughPath, inlineSummary)
		if err != nil {
			return err
		}
		return finalizePairSyncWithWalkthrough(keyA, keyB, walkthroughPath, rawWalkthrough)
	}
	if len(args) != 1 {
		return types.NewNomosError(types.ErrCodeValidationFailed, "nomos task sync requires 1 task key (or 2 keys with --pair), got %d", len(args)).
			WithRemedy("invoke: nomos task sync <KEY> -m \"<summary>\" (or pass --pair INT-<N> SUB-<N>)")
	}
	key := strings.ToUpper(strings.TrimSpace(args[0]))
	rawWalkthrough, err := resolveSyncWalkthroughInput(key, walkthroughPath, inlineSummary)
	if err != nil {
		return err
	}
	return finalizeSyncWithWalkthrough(key, walkthroughPath, rawWalkthrough)
}

func resolveSyncWalkthroughInput(key, walkthroughPath, inlineSummary string) (string, error) {
	if err := inspectcmd.ValidateSyncWalkthroughFlags(key, walkthroughPath, inlineSummary); err != nil {
		return "", err
	}
	if trimmed := strings.TrimSpace(inlineSummary); trimmed != "" {
		return trimmed, nil
	}
	fi, err := os.Stat(walkthroughPath)
	if err != nil || fi.Size() == 0 {
		return "", types.NewNomosError(types.ErrCodeValidationFailed, "walkthrough file %s missing or empty", walkthroughPath).
			WithRemedy(fmt.Sprintf("write non-empty release notes to %s and re-run: nomos task sync %s -F %s", walkthroughPath, key, walkthroughPath))
	}
	return readWalkthroughContent(walkthroughPath), nil
}

func finalizeSyncWithWalkthrough(key, walkthroughPath, rawWalkthrough string) error {
	mgr, err := workspace.NewManager("")
	if err != nil {
		return err
	}
	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil {
		return err
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			// non-fatal close
		}
	}()
	t, err := store.GetTask(key)
	if err != nil {
		return err
	}
	wtPath := mgr.WorktreePath(key)
	if cErr := autoCommitDirtyWorktree(wtPath, key, t, walkthroughPath, rawWalkthrough); cErr != nil {
		return cErr
	}
	branch := mgr.BranchName(key)
	squash := taskcmd.TaskBranchSquashParams{
		RepoRoot:        mgr.RepoRoot,
		WtPath:          wtPath,
		TaskKey:         key,
		TaskRecord:      t,
		WalkthroughPath: walkthroughPath,
		RawWalkthrough:  rawWalkthrough,
	}
	report, gErr := rebaseAndVerifySyncedTask(mgr.RepoRoot, wtPath, branch, key, squash)
	if gErr != nil {
		return gErr
	}
	touchedFiles := impact.ListModifiedWorktreeFiles(wtPath, key)
	if _, aErr := inspectcmd.SanitizeAndValidateWalkthrough(mgr.RepoRoot, wtPath, rawWalkthrough, touchedFiles); aErr != nil {
		return aErr
	}
	if pErr := validateReceiptTraceParityContent(wtPath, rawWalkthrough, touchedFiles); pErr != nil {
		return pErr
	}
	if oErr := taskcmd.VerifyTaskBoundObligations(wtPath, t); oErr != nil {
		return oErr
	}
	preMergeSHA, mErr := mergeTrunkWithMTPOGuard(mgr.RepoRoot, branch, key)
	if mErr != nil {
		return mErr
	}
	return completeSyncedTaskMetadata(mgr, store, t, rawWalkthrough, preMergeSHA, touchedFiles, report)
}

func completeSyncedTaskMetadata(mgr *workspace.Manager, store task.TaskStore, t *task.TaskRecord, rawWalkthrough, preMergeSHA string, touchedFiles []string, report *verify.PipelineReport) error {
	wtPath := mgr.WorktreePath(t.Key)
	now := time.Now().UTC().Format(time.RFC3339)
	t.Status = task.StatusDone
	t.CompletedAt = &now
	if err := store.UpdateTask(*t); err != nil {
		rollbackTrunkMergeOnDBError(mgr.RepoRoot, preMergeSHA)
		return err
	}
	if _, pErr := promoteUnblockedTasks(store); pErr != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Warning: failed promoting unblocked tasks: %v\n", pErr)
	}
	completeMTPOSync(mgr.RepoRoot, t.Key)
	specDigests := collectSyncSpecDigests(mgr.RepoRoot, store, t, touchedFiles)
	recordReleaseReceipt(mgr.RepoRoot, wtPath, t.Key, rawWalkthrough, now, report, specDigests)
	taskcmd.RevokeActiveLease(t.Key)
	if cErr := taskcmd.AutoReleaseDistributedClaim(mgr.RepoRoot, t.Key, false); cErr != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Warning: distributed claim release failed for %s: %v\n", t.Key, cErr)
	}
	distillAndMaintainOnSyncContent(mgr.RepoRoot, wtPath, t.Key, rawWalkthrough, touchedFiles)
	hookcmd.ClearHookSessionTrace(wtPath)
	sanitizeVerifiedWorkspaceFlowTaints(mgr.RepoRoot, wtPath)
	cleanupAndAnnounceSyncedTask(mgr, t.Key)
	return nil
}

func cleanupAndAnnounceSyncedTask(mgr *workspace.Manager, key string) {
	cleanupSyncedTaskWorktreeOnly(mgr, key)
	taskcmd.RecompileSubstrateBinary(mgr.RepoRoot)
	tui.RenderPhaseTransitionNextActions(os.Stdout, types.PhaseSync, key, "", mgr.RepoRoot)
}

func cleanupSyncedTaskWorktreeOnly(mgr *workspace.Manager, key string) {
	invalidateWorktreeVerifyReceipt(mgr.RepoRoot, mgr.WorktreePath(key))
	if remErr := mgr.RemoveWorktree(key); remErr != nil {
		// logged or soft failure
	}
	if _, pErr := taskcmd.PruneWorkspaceOrphans(mgr.RepoRoot, false); pErr != nil {
		// best-effort post-sync worktree sweep
	}
	fmt.Printf("🎉 %s %s %s\n",
		tui.UiSuccessStyle.Render("Task"),
		tui.StyleTaskKey(key),
		tui.UiSuccessStyle.Render("synced and released to trunk"))
	inspectcmd.RenderTaskSyncAnomalyAlert(os.Stdout, mgr.RepoRoot, key)
}

func promoteUnblockedTasks(store task.TaskStore) ([]string, error) {
	allList := store.ListTasks()
	byKey := make(map[string]task.TaskRecord, len(allList))
	for _, rec := range allList {
		byKey[rec.Key] = rec
	}
	var promoted []string
	for _, rec := range allList {
		if !isBlockedTaskReadyToPromote(rec, byKey) {
			continue
		}
		rec.Status = task.StatusReady
		if err := store.UpdateTask(rec); err != nil {
			return promoted, err
		}
		promoted = append(promoted, rec.Key)
	}
	sort.Strings(promoted)
	return promoted, nil
}

func isBlockedTaskReadyToPromote(rec task.TaskRecord, byKey map[string]task.TaskRecord) bool {
	if rec.Status != task.StatusBlocked {
		return false
	}
	for _, depKey := range rec.Dependencies {
		if dep, ok := byKey[depKey]; !ok || dep.Status != task.StatusDone {
			return false
		}
	}
	if strings.HasPrefix(rec.TwinKey, "INT-") {
		if twin, ok := byKey[rec.TwinKey]; !ok || twin.Status != task.StatusDone {
			return false
		}
	}
	return true
}

type syncSpecConfig struct {
	intentRoots     []string
	contractRoots   []string
	contractsActive bool
}

func loadSyncSpecConfig(repoRoot string) syncSpecConfig {
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || cfg == nil {
		return syncSpecConfig{}
	}
	c := cfg.Governance.QualityGates.GetContractsBoundary().Contracts
	return syncSpecConfig{
		intentRoots:     cfg.Governance.QualityGates.IntentSourceRoots,
		contractRoots:   c.SpecRoots,
		contractsActive: c.Enabled && (c.StrictTypes || c.VerifyObligations || c.FailOnStaleObligations),
	}
}

func collectSyncSpecDigests(repoRoot string, store task.TaskStore, t *task.TaskRecord, touchedFiles []string) map[string]string {
	if t == nil {
		return nil
	}
	sc := loadSyncSpecConfig(repoRoot)
	if strings.HasPrefix(t.Key, "INT-") {
		return collectAutoSealedIntentSpecDigests(repoRoot, store, t, touchedFiles, sc)
	}
	if !strings.HasPrefix(t.Key, "SUB-") {
		return nil
	}
	digests := task.CollectReferencedSpecDigestsWithRoots(repoRoot, touchedFiles, t.TwinKey, sc.intentRoots)
	if !sc.contractsActive {
		return digests
	}
	if digests == nil {
		digests = make(map[string]string)
	}
	for k, v := range task.CollectContractSpecDigests(repoRoot, intentlint.ResolveTaskContractSpecRoots(repoRoot, t.Key, sc.contractRoots)) {
		digests[k] = v
	}
	if len(digests) == 0 {
		return nil
	}
	return digests
}

func isTwinAlreadySynced(store task.TaskStore, twinKey string) bool {
	trimmed := strings.TrimSpace(twinKey)
	if trimmed == "" {
		return true
	}
	if store == nil {
		return false
	}
	twin, err := store.GetTask(trimmed)
	return err == nil && twin != nil && twin.Status == task.StatusDone
}

func collectAutoSealedIntentSpecDigests(repoRoot string, store task.TaskStore, t *task.TaskRecord, touchedFiles []string, sc syncSpecConfig) map[string]string {
	if !sc.contractsActive || !isTwinAlreadySynced(store, t.TwinKey) {
		return nil
	}
	touchedDigests := task.CollectReferencedSpecDigestsWithRoots(repoRoot, touchedFiles, "", sc.intentRoots)
	if len(touchedDigests) == 0 {
		return nil
	}
	touchedSpecs := make([]string, 0, len(touchedDigests))
	for specPath := range touchedDigests {
		touchedSpecs = append(touchedSpecs, specPath)
	}
	sort.Strings(touchedSpecs)
	srcDir := filepath.Join(repoRoot, "substrate", "src")
	if len(intentlint.VerifySpecTypeSignatures(repoRoot, srcDir, touchedSpecs)) > 0 || len(intentlint.VerifyExecutableObligations(repoRoot, touchedSpecs)) > 0 {
		return nil
	}
	return touchedDigests
}

func resolveCapBACTokenID(key string) string {
	tokenID := "cap-" + key + "-sync"
	db, err := storage.OpenDB("")
	if err == nil {
		if lID, _, _, _, lErr := storage.GetActiveLease(db, key); lErr == nil && lID != "" {
			tokenID = lID
		}
		if cErr := db.Close(); cErr != nil {
			// best-effort db close
		}
	}
	return tokenID
}

func autoCommitDirtyWorktree(wtPath, key string, rec *task.TaskRecord, walkthroughPath, rawWalkthrough string) error {
	fi, err := os.Stat(wtPath)
	if err != nil || !fi.IsDir() {
		return nil
	}
	statusCmd := workspace.SafeGitCommand(wtPath, "status", "--porcelain")
	out, err := statusCmd.Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return nil
	}
	if discardPureWhitespaceAfterTaskCommit(wtPath, key, string(out)) {
		return nil
	}
	return taskcmd.RunTaskCommitCmd([]string{key}, buildAutoCommitOptions(wtPath, rec, walkthroughPath, rawWalkthrough))
}

func buildAutoCommitOptions(wtPath string, rec *task.TaskRecord, walkthroughPath, rawWalkthrough string) *taskcmd.CommitCmdOptions {
	rationale := ""
	if strings.TrimSpace(walkthroughPath) == "" {
		rationale = strings.TrimSpace(rawWalkthrough)
	}
	return &taskcmd.CommitCmdOptions{
		Dir:             wtPath,
		Rationale:       rationale,
		WalkthroughFile: walkthroughPath,
		TaskRecord:      rec,
		AutoStage:       true,
	}
}

func discardPureWhitespaceAfterTaskCommit(wtPath, key, porcelain string) bool {
	for _, line := range strings.Split(porcelain, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "??") || strings.HasPrefix(trimmed, "A") || strings.HasPrefix(trimmed, "D") {
			return false
		}
	}
	subj, sErr := workspace.SafeGitCommand(wtPath, "log", "-n", "1", "--format=%s").Output()
	if sErr != nil || !strings.Contains(string(subj), "["+key+"]") {
		return false
	}
	if qErr := workspace.SafeGitCommand(wtPath, "diff", "--ignore-blank-lines", "--ignore-space-at-eol", "--quiet").Run(); qErr != nil {
		return false
	}
	return workspace.SafeGitCommand(wtPath, "checkout", "--", ".").Run() == nil
}

func resolveTaskSyncSessionID(repoRoot, key string) string {
	if envID := strings.TrimSpace(os.Getenv("NOMOS_SESSION_ID")); envID != "" {
		return envID
	}
	sessions, err := session.DiscoverSessions("", repoRoot)
	if err != nil {
		return ""
	}
	for _, s := range sessions {
		if strings.EqualFold(strings.TrimSpace(s.TaskKey), key) {
			return s.ID
		}
	}
	return ""
}

func buildReleaseHookTraceSnapshot(wtPath string) *task.ReleaseHookTrace {
	tr := hookcmd.LoadHookSessionTrace(wtPath)
	if tr == nil {
		return nil
	}
	if tr.ToolCallsCount == 0 && tr.ShellCommandsCount == 0 && tr.DeniedInterceptions == 0 && len(tr.MutatedFiles) == 0 {
		return nil
	}
	return &task.ReleaseHookTrace{
		ToolCallsCount:      tr.ToolCallsCount,
		ShellCommandsCount:  tr.ShellCommandsCount,
		TestCommandsCount:   tr.TestCommandsCount,
		DeniedInterceptions: tr.DeniedInterceptions,
		MutatedFiles:        tr.MutatedFiles,
	}
}
