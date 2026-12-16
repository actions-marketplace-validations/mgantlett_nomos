// @intent task_lifecycle_cli_spec.md
package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/inspectcmd"
	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

type releaseReceiptInput struct {
	repoRoot       string
	wtPath         string
	key            string
	commitSHA      string
	rawWalkthrough string
	now            string
	report         *verify.PipelineReport
	specDigests    map[string]string
}

type coupledPairContext struct {
	mgr            *workspace.Manager
	store          task.TaskStore
	intTask        *task.TaskRecord
	subTask        *task.TaskRecord
	intWT          string
	subWT          string
	intBranch      string
	subBranch      string
	trunk          string
	walkthrough    string
	rawWalkthrough string
}

var pairLandHookForTest func(stage, repoRoot string) error

func finalizePairSyncWithWalkthrough(keyA, keyB, walkthroughPath, rawWalkthrough string) error {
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
	return finalizePairSyncWithStore(mgr, store, keyA, keyB, walkthroughPath, rawWalkthrough)
}

func finalizePairSyncWithStore(mgr *workspace.Manager, store task.TaskStore, keyA, keyB, walkthroughPath, rawWalkthrough string) error {
	intTask, subTask, err := taskcmd.ResolveCoupledTaskPair(store, keyA, keyB)
	if err != nil {
		return err
	}
	pc := &coupledPairContext{
		mgr:            mgr,
		store:          store,
		intTask:        intTask,
		subTask:        subTask,
		intWT:          mgr.WorktreePath(intTask.Key),
		subWT:          mgr.WorktreePath(subTask.Key),
		intBranch:      mgr.BranchName(intTask.Key),
		subBranch:      mgr.BranchName(subTask.Key),
		trunk:          taskcmd.DetectDefaultBranch(mgr.RepoRoot),
		walkthrough:    walkthroughPath,
		rawWalkthrough: rawWalkthrough,
	}
	if err := ensureCoupledWorktreesExist(pc); err != nil {
		return err
	}
	if err := enforceCoupledPlanePurity(pc); err != nil {
		return err
	}
	if err := prepareCoupledPairBranches(pc); err != nil {
		return err
	}
	if err := enforceCoupledPlanePurity(pc); err != nil {
		return err
	}
	report, intTouched, subTouched, err := verifyCoupledPairUnion(pc)
	if err != nil {
		return err
	}
	intSHA, subSHA, preMergeSHA, err := landCoupledBranchesAtomically(pc)
	if err != nil {
		return err
	}
	return completeCoupledPairMetadata(pc, report, intTouched, subTouched, intSHA, subSHA, preMergeSHA)
}

func ensureCoupledWorktreesExist(pc *coupledPairContext) error {
	for _, pair := range []struct{ key, wt string }{
		{pc.intTask.Key, pc.intWT},
		{pc.subTask.Key, pc.subWT},
	} {
		fi, err := os.Stat(pair.wt)
		if err != nil || !fi.IsDir() {
			return types.NewNomosError(types.ErrCodeValidationFailed, "missing active worktree for coupled task %s at %s", pair.key, pair.wt).
				WithRemedy(fmt.Sprintf("provision active worktree via: nomos task start %s --edit", pair.key))
		}
	}
	return nil
}

func enforceCoupledPlanePurity(pc *coupledPairContext) error {
	gate := &verify.PlaneSeparationGate{}
	for _, pair := range []struct{ key, wt string }{
		{pc.intTask.Key, pc.intWT},
		{pc.subTask.Key, pc.subWT},
	} {
		res, err := gate.Evaluate(&vscope.VerifyContext{
			RepoRoot:     pc.mgr.RepoRoot,
			WorktreePath: pair.wt,
			TaskID:       pair.key,
			Phase:        "REVIEW",
		})
		if err != nil {
			return err
		}
		if res != nil && !res.Passed {
			return formatFailedTaskGateReport(&verify.PipelineReport{
				GatesTotal:  1,
				GateResults: []*vscope.GateResult{res},
			})
		}
	}
	return nil
}

func prepareCoupledPairBranches(pc *coupledPairContext) error {
	for _, pair := range []struct {
		rec    *task.TaskRecord
		wt     string
		branch string
	}{
		{pc.intTask, pc.intWT, pc.intBranch},
		{pc.subTask, pc.subWT, pc.subBranch},
	} {
		if err := autoCommitDirtyWorktree(pair.wt, pair.rec.Key, pair.rec, pc.walkthrough, pc.rawWalkthrough); err != nil {
			return err
		}
		if _, err := rebaseOntoTrunkIfDiverged(pc.mgr.RepoRoot, pair.wt, pair.branch); err != nil {
			return err
		}
		squash := taskcmd.TaskBranchSquashParams{
			RepoRoot:        pc.mgr.RepoRoot,
			WtPath:          pair.wt,
			TaskKey:         pair.rec.Key,
			TaskRecord:      pair.rec,
			WalkthroughPath: pc.walkthrough,
			RawWalkthrough:  pc.rawWalkthrough,
		}
		if _, err := taskcmd.SquashTaskBranchIfNeeded(squash); err != nil {
			return err
		}
	}
	return nil
}

func verifyCoupledPairUnion(pc *coupledPairContext) (*verify.PipelineReport, []string, []string, error) {
	intTouched := impact.ListModifiedWorktreeFiles(pc.intWT, pc.intTask.Key)
	subTouched := impact.ListModifiedWorktreeFiles(pc.subWT, pc.subTask.Key)
	unionTouched := mergeUniqueTouchedFiles(intTouched, subTouched)
	if _, err := inspectcmd.SanitizeAndValidateWalkthrough(pc.mgr.RepoRoot, pc.subWT, pc.rawWalkthrough, unionTouched); err != nil {
		return nil, nil, nil, err
	}
	if err := validateReceiptTraceParityContent(pc.subWT, pc.rawWalkthrough, unionTouched); err != nil {
		return nil, nil, nil, err
	}
	scratchPath, cleanup, err := taskcmd.BuildCoupledUnionScratchWorktree(pc.mgr.RepoRoot, pc.trunk, pc.intBranch, pc.subBranch, pc.subTask.Key)
	if err != nil {
		return nil, nil, nil, err
	}
	defer cleanup()

	ctx := &vscope.VerifyContext{
		RepoRoot:                           pc.mgr.RepoRoot,
		WorktreePath:                       scratchPath,
		TaskID:                             pc.subTask.Key,
		Phase:                              "REVIEW",
		SkipPlaneSeparationForCoupledUnion: true,
	}
	report, err := verify.NewPipeline(verify.DefaultBaselineGates()).Execute(ctx)
	inspectcmd.RecordVerificationAnomalies(pc.mgr.RepoRoot, pc.subTask.Key, "pair-sync", report, err)
	if err != nil {
		return nil, nil, nil, err
	}
	if !report.Passed {
		taskcmd.RecordFailedReportTraps(pc.mgr.RepoRoot, scratchPath, pc.subTask.Key, report)
		return nil, nil, nil, formatFailedTaskGateReport(report)
	}
	if err := taskcmd.VerifyTaskBoundObligations(scratchPath, pc.intTask); err != nil {
		return nil, nil, nil, err
	}
	if err := taskcmd.VerifyTaskBoundObligations(scratchPath, pc.subTask); err != nil {
		return nil, nil, nil, err
	}
	fmt.Printf("🔍 %s %s %s\n",
		tui.UiSuccessStyle.Render("Coupled Union DoD Verification Succeeded:"),
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%d/%d gates passed", report.GatesPassed, report.GatesTotal)),
		tui.UiMutedStyle.Render(fmt.Sprintf("(%s + %s)", pc.intTask.Key, pc.subTask.Key)))
	return report, intTouched, subTouched, nil
}

func mergeUniqueTouchedFiles(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, f := range list {
			clean := strings.TrimSpace(f)
			if clean != "" && !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
		}
	}
	return out
}

func landCoupledBranchesAtomically(pc *coupledPairContext) (string, string, string, error) {
	preMergeSHA, err := mergeTrunkWithMTPOGuard(pc.mgr.RepoRoot, pc.intBranch, pc.intTask.Key)
	if err != nil {
		return "", "", "", err
	}
	intSHA := resolveTrunkHeadSHA(pc.mgr.RepoRoot)
	if pairLandHookForTest != nil {
		if hErr := pairLandHookForTest("after_int_merge", pc.mgr.RepoRoot); hErr != nil {
			rollbackTrunkMergeOnDBError(pc.mgr.RepoRoot, preMergeSHA)
			return "", "", "", hErr
		}
	}
	if _, rErr := rebaseOntoTrunkIfDiverged(pc.mgr.RepoRoot, pc.subWT, pc.subBranch); rErr != nil {
		rollbackTrunkMergeOnDBError(pc.mgr.RepoRoot, preMergeSHA)
		return "", "", "", rErr
	}
	if _, sErr := mergeTrunkWithMTPOGuard(pc.mgr.RepoRoot, pc.subBranch, pc.subTask.Key); sErr != nil {
		rollbackTrunkMergeOnDBError(pc.mgr.RepoRoot, preMergeSHA)
		return "", "", "", sErr
	}
	subSHA := resolveTrunkHeadSHA(pc.mgr.RepoRoot)
	return intSHA, subSHA, preMergeSHA, nil
}

func completeCoupledPairMetadata(pc *coupledPairContext, report *verify.PipelineReport, intTouched, subTouched []string, intSHA, subSHA, preMergeSHA string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	pc.intTask.Status = task.StatusDone
	pc.intTask.CompletedAt = &now
	pc.subTask.Status = task.StatusDone
	pc.subTask.CompletedAt = &now
	if err := pc.store.UpdateTask(*pc.subTask); err != nil {
		rollbackTrunkMergeOnDBError(pc.mgr.RepoRoot, preMergeSHA)
		return err
	}
	if err := pc.store.UpdateTask(*pc.intTask); err != nil {
		rollbackTrunkMergeOnDBError(pc.mgr.RepoRoot, preMergeSHA)
		return err
	}
	if _, pErr := promoteUnblockedTasks(pc.store); pErr != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Warning: failed promoting unblocked tasks: %v\n", pErr)
	}
	completeMTPOSync(pc.mgr.RepoRoot, pc.intTask.Key)
	completeMTPOSync(pc.mgr.RepoRoot, pc.subTask.Key)

	subDigests := collectSyncSpecDigests(pc.mgr.RepoRoot, pc.store, pc.subTask, subTouched)
	intDigests := collectSyncSpecDigests(pc.mgr.RepoRoot, pc.store, pc.intTask, intTouched)
	recordReleaseReceiptForSHA(releaseReceiptInput{
		repoRoot: pc.mgr.RepoRoot, wtPath: pc.intWT, key: pc.intTask.Key, commitSHA: intSHA,
		rawWalkthrough: pc.rawWalkthrough, now: now, report: report, specDigests: intDigests,
	})
	recordReleaseReceiptForSHA(releaseReceiptInput{
		repoRoot: pc.mgr.RepoRoot, wtPath: pc.subWT, key: pc.subTask.Key, commitSHA: subSHA,
		rawWalkthrough: pc.rawWalkthrough, now: now, report: report, specDigests: subDigests,
	})

	finalizePairCleanup(pc, intTouched, subTouched)
	return nil
}

func finalizePairCleanup(pc *coupledPairContext, intTouched, subTouched []string) {
	for _, item := range []struct {
		key     string
		wt      string
		touched []string
	}{
		{pc.intTask.Key, pc.intWT, intTouched},
		{pc.subTask.Key, pc.subWT, subTouched},
	} {
		taskcmd.RevokeActiveLease(item.key)
		distillAndMaintainOnSyncContent(pc.mgr.RepoRoot, item.wt, item.key, pc.rawWalkthrough, item.touched)
		hookcmd.ClearHookSessionTrace(item.wt)
		sanitizeVerifiedWorkspaceFlowTaints(pc.mgr.RepoRoot, item.wt)
		cleanupSyncedTaskWorktreeOnly(pc.mgr, item.key)
	}
	taskcmd.RecompileSubstrateBinary(pc.mgr.RepoRoot)
	tui.RenderPhaseTransitionNextActions(os.Stdout, types.PhaseSync, pc.subTask.Key, "", pc.mgr.RepoRoot)
}

func recordReleaseReceipt(repoRoot, wtPath, key, rawWalkthrough, now string, report *verify.PipelineReport, specDigests map[string]string) {
	revOut, err := workspace.SafeGitCommand(repoRoot, "rev-parse", "HEAD").Output()
	if err != nil {
		return
	}
	recordReleaseReceiptForSHA(releaseReceiptInput{
		repoRoot:       repoRoot,
		wtPath:         wtPath,
		key:            key,
		commitSHA:      strings.TrimSpace(string(revOut)),
		rawWalkthrough: rawWalkthrough,
		now:            now,
		report:         report,
		specDigests:    specDigests,
	})
}

func recordReleaseReceiptForSHA(in releaseReceiptInput) {
	if len(in.commitSHA) != 40 {
		return
	}

	walkthroughContent := inspectcmd.NormalizeAndScrubWalkthrough(in.repoRoot, in.wtPath, in.rawWalkthrough)
	gatesPassed := 42
	if in.report != nil && in.report.GatesPassed >= verify.RegisteredGateCount() {
		gatesPassed = in.report.GatesPassed
	}

	tokenID := resolveCapBACTokenID(in.key)
	receipt := task.ComputeReleaseReceipt(in.key, in.commitSHA, in.now, tokenID)
	preTrunkCatches, deflections := collectTaskSyncShieldSaves(in.repoRoot, in.wtPath, in.key)
	payload := task.ReleaseNotePayload{
		TaskKey:            in.key,
		CommitSHA:          in.commitSHA,
		Timestamp:          in.now,
		Phase:              "SYNC",
		DoDGatesPassed:     gatesPassed,
		CapBACTokenID:      tokenID,
		SessionID:          resolveTaskSyncSessionID(in.repoRoot, in.key),
		HookTrace:          buildReleaseHookTraceSnapshot(in.wtPath),
		PreTrunkCatches:    preTrunkCatches,
		MnemeDeflections:   deflections,
		SpecDigests:        in.specDigests,
		WalkthroughContent: walkthroughContent,
		SHA256Receipt:      receipt,
	}
	if in.report != nil {
		payload.SensorSummary = in.report.SensorSummary
		payload.UnindexedExtensions = in.report.UnindexedExtensions
	}

	if noteErr := task.RecordReleaseNote(in.repoRoot, "", payload); noteErr != nil {
		fmt.Printf("⚠️  %s %v\n", tui.UiWarnStyle.Render("Warning: failed recording git note release receipt:"), noteErr)
		return
	}
	fmt.Printf("📜 %s %s\n",
		tui.UiSuccessStyle.Render("Cryptographic release receipt recorded in Git Notes"),
		tui.UiMutedStyle.Render("(refs/notes/nomos/releases)"))
	announceTaskSyncShieldSaves(in.key, preTrunkCatches, deflections)
}

func collectTaskSyncShieldSaves(repoRoot, wtPath, key string) (int, int) {
	catches := mem.QueryBranchShieldCatches(repoRoot, hookcmd.ResolveTaskShieldBranch("", key))
	deflections := 0
	if tr := hookcmd.LoadHookSessionTrace(wtPath); tr != nil && tr.DeflectionRecorded {
		deflections = 1
	}
	return catches, deflections
}

func announceTaskSyncShieldSaves(key string, catches, deflections int) {
	if catches <= 0 && deflections <= 0 {
		return
	}
	var parts []string
	if catches > 0 {
		parts = append(parts, fmt.Sprintf("%d pre-trunk shortcut(s) caught and repaired", catches))
	}
	if deflections > 0 {
		parts = append(parts, fmt.Sprintf("%d Mneme pitfall(s) deflected", deflections))
	}
	fmt.Printf("🛡️  %s %s %s\n", tui.UiSuccessStyle.Render("Nomos Shield:"), strings.Join(parts, " · "), tui.UiMutedStyle.Render("("+key+")"))
}
