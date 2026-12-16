// @intent intent.md task_lifecycle_cli_spec.md nomos_intent_traceability_spec.md polyglot_ast_gate_spec.md
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/inspectcmd"
	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/prproof"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"github.com/spf13/cobra"
)

type verifyPRFlags struct {
	prMode              bool
	intentBrief         bool
	updateBenchBaseline bool
	mutateDiff          bool
	sarifMode           bool
	fixesMode           bool
	fixMode             bool
	prOutput            string
	baseRef             string
}

func bindVerifyPRFlags(cmd *cobra.Command, prFlags *verifyPRFlags) {
	cmd.Flags().BoolVar(&prFlags.sarifMode, "sarif", false, "Emit OASIS SARIF 2.1.0 JSON report for GitHub Code Scanning")
	cmd.Flags().BoolVar(&prFlags.fixesMode, "fixes", false, "Emit deterministic machine-actionable repair recipes for failed gates (terminal or --json)")
	cmd.Flags().BoolVar(&prFlags.fixMode, "fix", false, "Apply lossless mechanical auto-fixes (gofmt, nomos.schema.json sync) inside worktrees and re-verify")
	cmd.Flags().BoolVar(&prFlags.prMode, "pr", false, "Emit tamper-evident Pull Request proof receipt (Markdown or --json)")
	cmd.Flags().BoolVar(&prFlags.intentBrief, "intent-brief", false, "Emit compact 15-second Architectural Intent Brief decision card (Markdown or --json)")
	cmd.Flags().BoolVar(&prFlags.updateBenchBaseline, "update-bench-baseline", false, "Execute benchmark_ratchet command and refresh baseline metric file")
	cmd.Flags().StringVar(&prFlags.prOutput, "pr-output", "", "Optional file path to write rendered Pull Request proof receipt")
	cmd.Flags().BoolVar(&prFlags.mutateDiff, "mutate-diff", false, "Probe modified Go, TypeScript/JS, and Python functions with zero-token AST micro-mutants")
	cmd.Flags().StringVar(&prFlags.baseRef, "base-ref", "", "Git base reference for PR receipt and diff micro-mutation comparison")
}

func (f verifyPRFlags) hasCustomProbe() bool {
	return f.prMode || f.intentBrief || f.mutateDiff || f.sarifMode || f.fixesMode || f.fixMode || strings.TrimSpace(f.prOutput) != ""
}

// NewVerifyCmd constructs the canonical 'nomos verify' command.
func NewVerifyCmd() *cobra.Command {
	var baseline, allFiles, strict, impactOnly, jsonOutput bool
	var worktreeDir, fastFile, commitRange string
	var prFlags verifyPRFlags
	var labFlags inspectcmd.VerifyLabFlags

	cmd := &cobra.Command{
		Use:   "verify [path]",
		Short: "Run deterministic AST, security, and test gates or verify PR proof receipts",
		Long: `Evaluate deterministic AST, security, and test-hygiene quality gates across feature branches or isolated worktrees.
Zero trust in conversational claims; non-verbal proof via AST and compilation exit code 0.`,
		Example: tui.HelpVerifyExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			targetDir, err := resolveVerifyTargetDir(worktreeDir, args)
			if err != nil {
				return err
			}
			if handled, lErr := inspectcmd.MaybeRunEmpiricalLabVerify(cmd, targetDir, labFlags, jsonOutput); handled {
				return lErr
			}
			if fastFile != "" {
				return runFastFileRadar(targetDir, fastFile, strict)
			}
			if impactOnly {
				return runImpactMap(cmd.OutOrStdout(), targetDir, jsonOutput)
			}
			if prFlags.updateBenchBaseline {
				return prproof.ExecuteUpdateBenchBaseline(cmd.OutOrStdout(), targetDir, jsonOutput)
			}
			if prFlags.sarifMode && (jsonOutput || prFlags.prMode) {
				return types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine --sarif with --json or --pr on nomos verify").
					WithRemedy("specify at most one machine output format (--json, --pr, or --sarif)")
			}
			return runVerificationWithPR(cmd.OutOrStdout(), verifyRunSpec{
				targetDir: targetDir, commitRange: commitRange,
				baseline: baseline, allFiles: allFiles, strict: strict, jsonOutput: jsonOutput,
			}, prFlags)
		},
	}

	cmd.Flags().BoolVar(&baseline, "baseline", false, "Execute baseline verification directly on repository trunk")
	cmd.Flags().BoolVarP(&allFiles, "all", "A", false, "Scan full repository instead of git diff only")
	cmd.Flags().BoolVar(&strict, "strict", false, "Fail closed on cognitive debt or minor warnings")
	cmd.Flags().BoolVar(&impactOnly, "impact", false, "Display deterministic 1-hop AST blast-radius & impact map")
	cmd.Flags().BoolVar(&jsonOutput, tui.FlagNameJSON, false, "Emit verification report as structured JSON")
	cmd.Flags().StringVarP(&worktreeDir, "worktree", "w", "", "Target worktree path to evaluate")
	cmd.Flags().StringVar(&fastFile, "fast-file", "", "Evaluate sub-15ms single-file AST & security early-warning radar")
	cmd.Flags().StringVar(&commitRange, "range", "", "Evaluate unattested commits in range (e.g. origin/main..HEAD) for pre-push verification")
	bindVerifyPRFlags(cmd, &prFlags)
	inspectcmd.BindVerifyLabFlags(cmd, &labFlags)
	cmd.AddCommand(newVerifyProofCmd())
	return cmd
}

func resolveVerifyTargetDir(worktreeDir string, args []string) (string, error) {
	targetDir, err := os.Getwd()
	if err != nil {
		return "", types.NewNomosError(types.ErrCodeBoundary, "failed resolving current directory: %v", err)
	}
	if worktreeDir != "" {
		targetDir = worktreeDir
	} else if len(args) > 0 {
		targetDir = args[0]
	} else if treeRoot, tErr := workspace.FindWorkingTreeRoot(targetDir); tErr == nil {
		targetDir = treeRoot
	}
	if absDir, aErr := filepath.Abs(targetDir); aErr == nil {
		targetDir = absDir
	}
	return targetDir, nil
}

func runVerification(targetDir, commitRange string, baseline, allFiles, strict bool) error {
	return runVerificationOutput(os.Stdout, targetDir, commitRange, baseline, allFiles, strict, false)
}

type verifyRunSpec struct {
	targetDir   string
	commitRange string
	baseline    bool
	allFiles    bool
	strict      bool
	jsonOutput  bool
}

func runVerificationOutput(out io.Writer, targetDir, commitRange string, baseline, allFiles, strict, jsonOutput bool) error {
	return runVerificationWithPR(out, verifyRunSpec{
		targetDir: targetDir, commitRange: commitRange,
		baseline: baseline, allFiles: allFiles, strict: strict, jsonOutput: jsonOutput,
	}, verifyPRFlags{})
}

func resolveVerifyRunPhase(activeTask string) string {
	if env := strings.ToUpper(strings.TrimSpace(os.Getenv("NOMOS_VERIFY_PHASE"))); env == "EDIT" || env == "REVIEW" || env == "SYNC" {
		return env
	}
	if os.Getenv("NOMOS_IN_GIT_HOOK") == "1" || os.Getenv("NOMOS_COMMIT_IN_PROGRESS") == "1" {
		return "REVIEW"
	}
	if activeTask != "" {
		var status string
		if err := taskcmd.WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
			if t, gErr := store.GetTask(activeTask); gErr == nil && t != nil {
				status = strings.ToUpper(string(t.Status))
			}
			return nil
		}); err == nil && status == "EDIT" {
			return "EDIT"
		}
	}
	return "REVIEW"
}

func runVerificationWithPR(out io.Writer, spec verifyRunSpec, prFlags verifyPRFlags) error {
	repoRoot, targetDir, activeTask, baseline := normalizeVerifyTargetScope(spec.targetDir, spec.baseline)
	ctx := &vscope.VerifyContext{
		RepoRoot: repoRoot, WorktreePath: targetDir, TaskID: activeTask,
		CommitRange: strings.TrimSpace(spec.commitRange), IsBaseline: baseline,
		AllFiles: spec.allFiles, Strict: spec.strict, Phase: resolveVerifyRunPhase(activeTask),
	}
	if !prFlags.hasCustomProbe() && tryRenderCachedVerifyReceipt(out, ctx, spec.jsonOutput) {
		sanitizeVerifiedWorkspaceFlowTaints(ctx.RepoRoot, ctx.WorktreePath)
		return nil
	}
	report, err := verify.NewPipeline(verify.DefaultBaselineGates()).Execute(ctx)
	inspectcmd.RecordVerificationAnomalies(repoRoot, activeTask, "verify", report, err)
	syncVerifyCommandReceipt(repoRoot, targetDir, activeTask, spec.commitRange, baseline, spec.strict, report)
	if err != nil {
		return err
	}
	return finalizeVerificationReport(out, ctx, spec.jsonOutput, report, prFlags)
}

func finalizeVerificationReport(out io.Writer, ctx *vscope.VerifyContext, jsonOutput bool, report *verify.PipelineReport, prFlags verifyPRFlags) error {
	if handled, err := dispatchCustomVerifyReportMode(out, ctx, jsonOutput, report, prFlags); handled {
		return err
	}
	if prFlags.sarifMode {
		if err := prproof.WriteVerifySarif(out, report, RootCmdVersion); err != nil {
			return err
		}
	} else if err := renderStandardVerifyReport(out, ctx, jsonOutput, report); err != nil {
		return err
	}
	if !report.Passed {
		return handleFailedVerificationReport(ctx.RepoRoot, ctx.WorktreePath, ctx.TaskID, ctx.AllFiles, ctx.IsBaseline, report)
	}
	if prFlags.mutateDiff {
		if err := executeStandaloneMutateDiff(out, ctx.WorktreePath, prFlags.baseRef); err != nil {
			return err
		}
	}
	sanitizeVerifiedWorkspaceFlowTaints(ctx.RepoRoot, ctx.WorktreePath)
	if !ctx.IsBaseline && ctx.TaskID != "" {
		taskcmd.AutoRenewDistributedClaim(ctx.RepoRoot, ctx.TaskID, impact.ListModifiedWorktreeFiles(ctx.WorktreePath, ctx.TaskID))
	}
	return nil
}

func dispatchCustomVerifyReportMode(out io.Writer, ctx *vscope.VerifyContext, jsonOutput bool, report *verify.PipelineReport, prFlags verifyPRFlags) (bool, error) {
	if prFlags.prMode || strings.TrimSpace(prFlags.prOutput) != "" {
		opts := prproof.PRProofOptions{BaseRef: prFlags.baseRef, MutateDiff: prFlags.mutateDiff, OutputPath: prFlags.prOutput}
		return true, prproof.ExecutePRProofOutput(out, ctx.WorktreePath, report, opts, jsonOutput, tui.RenderPRProofTerminal)
	}
	if prFlags.intentBrief {
		return true, prproof.ExecuteIntentBriefOutput(out, ctx.WorktreePath, report, prFlags.baseRef, jsonOutput)
	}
	if !prFlags.fixesMode && !prFlags.fixMode {
		return false, nil
	}
	updated, err := prproof.ExecuteVerifyFixesOutput(out, ctx, report, prFlags.fixMode, jsonOutput)
	if err != nil {
		return true, err
	}
	if updated.Passed {
		sanitizeVerifiedWorkspaceFlowTaints(ctx.RepoRoot, ctx.WorktreePath)
		return true, nil
	}
	return true, handleFailedVerificationReport(ctx.RepoRoot, ctx.WorktreePath, ctx.TaskID, ctx.AllFiles, ctx.IsBaseline, updated)
}

func renderStandardVerifyReport(out io.Writer, ctx *vscope.VerifyContext, jsonOutput bool, report *verify.PipelineReport) error {
	if jsonOutput {
		return prproof.WriteJSONOrText(out, true, report, nil)
	}
	tui.RenderVerificationSummary(report)
	if report.Passed && ctx.TaskID != "" {
		tui.RenderPhaseTransitionNextActions(out, types.PhaseReview, ctx.TaskID, ctx.WorktreePath, ctx.RepoRoot)
	}
	return nil
}

func executeStandaloneMutateDiff(out io.Writer, targetDir, baseRef string) error {
	mutRep, err := prproof.EvaluateDiffMutations(targetDir, baseRef)
	if err != nil {
		return types.NewNomosError(types.ErrCodeCore, "diff micro-mutation probe failed: %v", err)
	}
	fmt.Fprint(out, tui.RenderDiffMutationTerminal(mutRep))
	if !mutRep.Passed {
		return types.NewNomosError(types.ErrCodeInvariant, "diff micro-mutation oracle detected %d surviving mutant(s)", mutRep.MutantsSurvived)
	}
	return nil
}

func sanitizeVerifiedWorkspaceFlowTaints(repoRoot, targetDir string) {
	seen := make(map[string]bool)
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	for _, raw := range []string{repoRoot, targetDir, cwd} {
		clean := filepath.Clean(strings.TrimSpace(raw))
		if raw == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		if sErr := capbac.SanitizeWorkspaceExternalTaints(clean); sErr != nil {
			// best-effort taint clear per scope root
		}
	}
}

func normalizeVerifyTargetScope(targetDir string, baseline bool) (string, string, string, bool) {
	if abs, err := filepath.Abs(targetDir); err == nil {
		targetDir = abs
	}
	repoRoot, err := workspace.FindRepoRoot(targetDir)
	if err != nil {
		repoRoot = targetDir
	}
	if !baseline && !strings.Contains(filepath.ToSlash(targetDir), "/worktrees/") {
		_, cfg, branch, isBranch := hookcmd.ResolveBranchGuardContext(targetDir)
		if !isBranch || hookcmd.IsProtectedTrunkForConfig(branch, cfg) {
			baseline = true
		}
	}
	activeTask := ""
	if !baseline {
		activeTask = resolveWorktreeTaskKey(targetDir)
	}
	return repoRoot, targetDir, activeTask, baseline
}

func handleFailedVerificationReport(repoRoot, targetDir, activeTask string, allFiles, baseline bool, report *verify.PipelineReport) error {
	if !allFiles && !baseline {
		hookcmd.MarkWorktreeVerificationFailed(targetDir)
		trapKey, branchName := activeTask, ""
		if _, cfg, branch, isBranch := hookcmd.ResolveBranchGuardContext(targetDir); isBranch && !hookcmd.IsProtectedTrunkForConfig(branch, cfg) {
			branchName = branch
			if trapKey == "" {
				trapKey = "BRANCH-" + hookcmd.SanitizeBranchSlug(branch)
			}
		}
		taskcmd.RecordFailedReportTraps(repoRoot, targetDir, trapKey, report)
		prproof.RecordFailedReportShieldEvents(repoRoot, hookcmd.ResolveTaskShieldBranch(branchName, activeTask), report)
	}
	for _, res := range report.GateResults {
		if !res.Passed && res.GateName == "Plane Separation Invariant" {
			nErr := types.NewNomosError(types.ErrCodeCrossPlaneMutation, "%s", res.Message)
			nErr.Remedy = res.Remedy
			return nErr
		}
	}
	return types.NewNomosError(types.ErrCodeInvariant, "verification failed: %d/%d gates passed", report.GatesPassed, report.GatesTotal)
}

func runFastFileRadar(targetDir, fastFile string, strict bool) error {
	repoRoot, err := workspace.FindRepoRoot(targetDir)
	if err != nil {
		repoRoot = targetDir
	}
	res, err := sensorsummary.EvaluateFastFileRadar(repoRoot, fastFile)
	if err != nil || res == nil {
		return err
	}
	tui.RenderFastFileRadar(res)
	if strict && len(res.Breaches) > 0 {
		return types.NewNomosError(types.ErrCodeInvariant, "fast-file radar detected %d breach(es) in %s", len(res.Breaches), res.File)
	}
	return nil
}

func runImpactMap(out io.Writer, targetDir string, jsonOutput bool) error {
	rep := impact.ComputeWorkspaceImpactReport(targetDir, nil)
	if jsonOutput {
		return prproof.WriteJSONOrText(out, true, rep, nil)
	}
	tui.RenderImpactMap(out, rep)
	return nil
}

func newVerifyProofCmd() *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "proof [path]",
		Short: "Evaluate the Three Gate Integrity Invariant Vectors across local or external codebases",
		Long: `Execute deterministic gate integrity and invariant attestation across local or external repositories:
1. Mutation Testing Sensitivity (MS = 100%): Injects failure mutants directly into codebase ASTs to prove non-vacuity.
2. Metamorphic Reference Invariance (FPR = 0%): Evaluates clean codebase constructs to prove zero false alarms.
3. AST Structural Anti-Vacuity Audit: Audits all gate Evaluate implementations to eliminate constant-return shims.`,
		Example: tui.HelpVerifyProofExample,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := "."
			if len(args) > 0 {
				target = args[0]
			}
			absTarget, err := filepath.Abs(target)
			if err != nil {
				return types.NewNomosError(types.ErrCodeBoundary, "failed resolving target directory: %v", err)
			}
			report, pErr := verify.EvaluateGateIntegrityAttestation(absTarget)
			if pErr != nil {
				return pErr
			}
			if jsonOutput {
				if wErr := prproof.WriteJSONOrText(cmd.OutOrStdout(), true, report, nil); wErr != nil {
					return wErr
				}
			} else {
				tui.RenderGateIntegrityAttestationSummary(report)
			}
			if !report.Passed {
				return types.NewNomosError(types.ErrCodeInvariant, "gate integrity invariant attestation failed")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, tui.FlagNameJSON, false, "Emit gate integrity proof report as structured JSON")
	return cmd
}

func resolveWorktreeTaskKey(worktreeDir string) string {
	out, err := workspace.SafeGitCommand(worktreeDir, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	if key, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "feature/"); ok {
		return key
	}
	return ""
}
