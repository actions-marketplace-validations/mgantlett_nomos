package intentlint

import (
	"fmt"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	probeIDIntentTraceability = "intent_traceability"
	ringSyntactic             = "syntactic"
	ringCryptographic         = "cryptographic"
)

// EvaluateConfiguredObligations evaluates architecture boundaries and specification contracts
// declared in nomos.yaml for the active repository or task worktree.
// @intent nomos_intent_traceability_spec.md #ContractsConfig
func EvaluateConfiguredObligations(gateName string, ctx *vscope.VerifyContext, root, targetDir string) *vscope.GateResult {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil {
		return nil
	}
	if len(cfg.Governance.QualityGates.ArchitectureBoundaries) > 0 {
		if boundaryFailure := evaluateConfiguredArchitectureBoundaries(gateName, ctx, root, cfg.Governance.QualityGates.ArchitectureBoundaries); boundaryFailure != nil {
			return boundaryFailure
		}
	}
	if contractRes := evaluateContractObligationChecks(gateName, ctx, cfg, root, targetDir); contractRes != nil {
		return contractRes
	}
	return evaluateWorktreeZeroDustGate(gateName, ctx, root)
}

func evaluateWorktreeZeroDustGate(gateName string, ctx *vscope.VerifyContext, root string) *vscope.GateResult {
	scanRoot := root
	if wt := vscope.ResolveTargetRoot(ctx); wt != "" {
		scanRoot = wt
	}
	unreached := impact.EvaluateWorktreeUnreachedFiles(ctx, scanRoot)
	if len(unreached) == 0 {
		return nil
	}
	spec := vscope.GateIdentity{Name: gateName, ProbeID: probeIDIntentTraceability, Law: 7, Ring: ringSyntactic}
	return spec.Fail(
		fmt.Sprintf("unreached worktree file(s): %s", strings.Join(unreached, "; ")),
		"wire newly added source files into an entrypoint/caller, add a paired unit test, or prune dead AI dust (Law 6 & Law 7)",
	)
}

func evaluateContractObligationChecks(gateName string, ctx *vscope.VerifyContext, cfg *config.EcosystemConfig, root, targetDir string) *vscope.GateResult {
	contracts := cfg.Governance.QualityGates.GetContractsBoundary().Contracts
	if !contracts.Enabled || isIntentPlaneTask(ctx) {
		return nil
	}
	activeTaskID, scanRoot := resolveContractScanScope(ctx, root)
	siblingDelta := CollectActiveSiblingTwinDeltas(scanRoot, activeTaskID)
	deferredSpecs := CollectActiveSiblingTwinSpecs(scanRoot, activeTaskID)
	scopedSpecRoots := ResolveTaskContractSpecRoots(scanRoot, activeTaskID, contracts.SpecRoots)
	if contracts.StrictTypes {
		if sigRes := checkContractTypeParityWithDelta(gateName, scanRoot, targetDir, scopedSpecRoots, siblingDelta); sigRes != nil {
			return sigRes
		}
		if strings.EqualFold(strings.TrimSpace(cfg.Project), "nomos") {
			if surjRes := checkNormativeRegistrySurjection(gateName, scanRoot, contracts.SpecRoots); surjRes != nil {
				return surjRes
			}
		}
	}
	if contracts.VerifyObligations {
		if oblRes := checkExecutableObligationsWithDelta(gateName, scanRoot, scopedSpecRoots, siblingDelta); oblRes != nil {
			return oblRes
		}
		if orphanRes := checkNoOrphanedTestObligations(gateName, scanRoot, contracts.SpecRoots); orphanRes != nil {
			return orphanRes
		}
	}
	if contracts.FailOnStaleObligations {
		return checkStaleSpecObligations(gateName, ctx, root, cfg.Governance.QualityGates.IntentSourceRoots, deferredSpecs)
	}
	return nil
}

func resolveContractScanScope(ctx *vscope.VerifyContext, root string) (string, string) {
	if ctx == nil {
		return ExtractWorktreeSubTaskKey(root), root
	}
	scanRoot := root
	if ctx.WorktreePath != "" {
		scanRoot = ctx.WorktreePath
	}
	taskID := strings.TrimSpace(ctx.TaskID)
	if taskID == "" {
		taskID = ExtractWorktreeSubTaskKey(scanRoot)
	}
	return taskID, scanRoot
}

func obligationSyntacticSpec(gateName string) vscope.GateIdentity {
	return vscope.GateIdentity{Name: gateName, ProbeID: probeIDIntentTraceability, Law: 4, Ring: ringSyntactic}
}

func checkContractTypeParityWithDelta(gateName, root, targetDir string, specRoots []string, delta *impact.SiblingDelta) *vscope.GateResult {
	sigIssues := VerifySpecTypeSignaturesWithDelta(root, targetDir, specRoots, delta)
	if len(sigIssues) == 0 {
		return nil
	}
	return obligationSyntacticSpec(gateName).Fail(
		fmt.Sprintf("specification contract signature drift: %s", strings.Join(sigIssues, "; ")),
		"align source struct/interface/class fields and types bijectively with specification contract blocks (Law 4)",
	)
}

func checkNormativeRegistrySurjection(gateName, root string, specRoots []string) *vscope.GateResult {
	surjIssues := VerifyNormativeRegistrySurjection(root, specRoots)
	if len(surjIssues) == 0 {
		return nil
	}
	return obligationSyntacticSpec(gateName).Fail(
		fmt.Sprintf("undocumented normative substrate surface: %s", strings.Join(surjIssues, "; ")),
		"document every Gate ProbeID, core/config struct, CLI --flag, and ERR_* code in canonical Layer 2 specs (Law 4 & Law 6)",
	)
}

func checkExecutableObligationsWithDelta(gateName, root string, specRoots []string, delta *impact.SiblingDelta) *vscope.GateResult {
	oblIssues := VerifyExecutableObligationsWithDelta(root, specRoots, delta)
	if len(oblIssues) == 0 {
		return nil
	}
	return obligationSyntacticSpec(gateName).Fail(
		fmt.Sprintf("unbound specification obligation vector(s): %s", strings.Join(oblIssues, "; ")),
		"bind each TC-* vector in a unit test via '// @verifies <TC-ID>' (or '# @verifies <TC-ID>') (Law 2 & Law 4)",
	)
}

func checkNoOrphanedTestObligations(gateName, root string, specRoots []string) *vscope.GateResult {
	orphanIssues := VerifyNoOrphanedTestObligations(root, specRoots)
	if len(orphanIssues) == 0 {
		return nil
	}
	return obligationSyntacticSpec(gateName).Fail(
		fmt.Sprintf("orphaned @verifies test obligation vector(s) absent from specs: %s", strings.Join(orphanIssues, "; ")),
		"declare each @verifies TC-* vector in its canonical Layer 2 specification table or remove stale test tags (Law 2 & Law 4)",
	)
}

func isIntentPlaneTask(ctx *vscope.VerifyContext) bool {
	return ctx != nil && strings.HasPrefix(strings.TrimSpace(ctx.TaskID), "INT-")
}

func checkStaleSpecObligations(gateName string, ctx *vscope.VerifyContext, root string, intentRoots []string, deferredSpecs map[string]bool) *vscope.GateResult {
	stale, err := task.ComputeStaleSpecObligations(root, "")
	if err != nil || len(stale) == 0 {
		return nil
	}
	inFlightSpecs := collectInFlightSubSpecDigests(ctx, root, intentRoots)
	var items []string
	for _, s := range stale {
		if !inFlightSpecs[s.SpecPath] && !deferredSpecs[s.SpecPath] {
			items = append(items, fmt.Sprintf("%s (last verified by %s)", s.SpecPath, s.LastVerifiedBy))
		}
	}
	if len(items) == 0 {
		return nil
	}
	spec := vscope.GateIdentity{Name: gateName, ProbeID: probeIDIntentTraceability, Law: 4, Ring: ringCryptographic}
	return spec.Fail(
		fmt.Sprintf("stale specification obligation(s) detected: %s", strings.Join(items, "; ")),
		"execute and sync a downstream SUB-* task referencing the updated specification to refresh spec_digests in refs/notes/nomos/releases (Law 4)",
	)
}

func collectInFlightSubSpecDigests(ctx *vscope.VerifyContext, root string, intentRoots []string) map[string]bool {
	subKey, wt := resolveContractScanScope(ctx, root)
	if !strings.HasPrefix(subKey, subTaskKeyPrefix) {
		return nil
	}
	trunkRoot := resolvePrimaryObligationRoot(wt, root)
	twinKeys := resolveActiveSubTwinKeys(trunkRoot, subKey)
	return CollectInFlightSubSpecDigestsWithTwins(ctx, wt, twinKeys, intentRoots)
}

// CollectInFlightSubSpecDigestsWithTwins collects referenced spec digests across active modified files and bound INT-* twins.
// @intent nomos_intent_traceability_spec.md #ContractsConfig
func CollectInFlightSubSpecDigestsWithTwins(ctx *vscope.VerifyContext, wt string, twinKeys, intentRoots []string) map[string]bool {
	var modified []string
	if ctx != nil {
		modified = vscope.GetModifiedFilesInScope(ctx, wt)
	}
	if len(modified) == 0 && len(twinKeys) == 0 {
		return nil
	}
	active := make(map[string]bool)
	trunkRoot := resolvePrimaryObligationRoot(wt, wt)
	if len(twinKeys) == 0 {
		recordReferencedSpecDigests(active, wt, modified, "", intentRoots)
		return active
	}
	for _, twinKey := range twinKeys {
		recordReferencedSpecDigests(active, wt, modified, twinKey, intentRoots)
		if trunkRoot != "" && trunkRoot != wt {
			recordReferencedSpecDigests(active, trunkRoot, nil, twinKey, intentRoots)
		}
	}
	return active
}

func recordReferencedSpecDigests(dst map[string]bool, root string, modified []string, twinKey string, intentRoots []string) {
	for k := range task.CollectReferencedSpecDigestsWithRoots(root, modified, twinKey, intentRoots) {
		dst[k] = true
	}
}

func resolvePrimaryObligationRoot(wt, fallback string) string {
	if pr, err := workspace.FindRepoRoot(wt); err == nil && pr != "" {
		return pr
	}
	return fallback
}

func resolveActiveSubTwinKeys(trunkRoot, subKey string) []string {
	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil || store == nil {
		return nil
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			// best-effort read-only store close
		}
	}()
	project := task.ResolveRepoProject(trunkRoot)
	seen := make(map[string]bool)
	var twins []string
	for _, rec := range task.FilterTasksByProject(store.ListTasks(), project, true) {
		recTwin := strings.TrimSpace(rec.TwinKey)
		if rec.Key == subKey && strings.HasPrefix(recTwin, "INT-") && !seen[recTwin] {
			seen[recTwin] = true
			twins = append(twins, recTwin)
		}
		if strings.HasPrefix(rec.Key, "INT-") && recTwin == subKey && !seen[rec.Key] {
			seen[rec.Key] = true
			twins = append(twins, rec.Key)
		}
	}
	return twins
}

func evaluateConfiguredArchitectureBoundaries(gateName string, ctx *vscope.VerifyContext, root string, rules []config.ArchitectureBoundaryRule) *vscope.GateResult {
	scanRoot := root
	if wt := vscope.ResolveTargetRoot(ctx); wt != "" {
		scanRoot = wt
	}
	violations := impact.EvaluateArchitectureBoundaries(scanRoot, nil, rules)
	if len(violations) == 0 {
		return nil
	}
	spec := vscope.GateIdentity{Name: gateName, ProbeID: probeIDIntentTraceability, Law: 7, Ring: ringSyntactic}
	return spec.Fail(
		fmt.Sprintf("architecture boundary violation(s): %s", strings.Join(violations, "; ")),
		"remove forbidden cross-layer imports or route calls through an allowed interface package per nomos.yaml architecture_boundaries (Law 7)",
	)
}

// EvaluatePlaneViolations checks if a task mutated files across prohibited plane boundaries.
// @intent nomos_hermetic_worktree_spec.md #QualityGatesConfig
func EvaluatePlaneViolations(taskKey string, modifiedFiles []string) []string {
	return EvaluatePlaneViolationsWithRoots(taskKey, modifiedFiles, nil, nil)
}

// EvaluatePlaneViolationsWithRoots evaluates plane boundaries dynamically using declared roots (Law 5).
// @intent nomos_hermetic_worktree_spec.md #QualityGatesConfig
func EvaluatePlaneViolationsWithRoots(taskKey string, modifiedFiles []string, intentRoots, substrateRoots []string) []string {
	if len(intentRoots) == 0 {
		intentRoots = []string{"intent"}
	}
	if len(substrateRoots) == 0 {
		substrateRoots = []string{"substrate"}
	}
	var violations []string
	isSub := strings.HasPrefix(taskKey, subTaskKeyPrefix)
	isInt := strings.HasPrefix(taskKey, "INT-")
	for _, f := range modifiedFiles {
		clean := strings.Trim(strings.ReplaceAll(f, "\\", "/"), "/")
		if isSub && matchesDeclaredPlaneRoot(clean, intentRoots) {
			violations = append(violations, fmt.Sprintf("Law 7 violation: Substrate task %s cannot modify intent plane files (detected: %s)", taskKey, f))
		}
		if isInt && matchesDeclaredPlaneRoot(clean, substrateRoots) {
			violations = append(violations, fmt.Sprintf("Law 7 violation: Intent task %s cannot modify substrate plane files (detected: %s)", taskKey, f))
		}
	}
	return violations
}

func matchesDeclaredPlaneRoot(clean string, roots []string) bool {
	for _, r := range roots {
		rootClean := strings.Trim(strings.ReplaceAll(r, "\\", "/"), "/")
		if rootClean != "" && (clean == rootClean || strings.HasPrefix(clean, rootClean+"/")) {
			return true
		}
	}
	return false
}

// PlaneSeparationRemedy provides deterministic, actionable JIT instructions for Law 7 plane separation recovery.
// @intent nomos_hermetic_worktree_spec.md #QualityGatesConfig
func PlaneSeparationRemedy(taskKey string) string {
	targetPlane, oppPlane := "substrate", "intent"
	if strings.HasPrefix(taskKey, "INT-") {
		targetPlane, oppPlane = "intent", "substrate"
	}
	return fmt.Sprintf("Law 7 strictly forbids cross-plane mutations. Protocol Recovery Steps:\n"+
		"  1. Revert cross-plane edits in active %s worktree: git checkout -- <file>\n"+
		"  2. Provision a twin task in the %s plane: nomos task create \"<title>\" --plane %s\n"+
		"  3. Execute and sync the twin task in its isolated worktree: nomos task start <KEY>",
		targetPlane, oppPlane, oppPlane)
}
