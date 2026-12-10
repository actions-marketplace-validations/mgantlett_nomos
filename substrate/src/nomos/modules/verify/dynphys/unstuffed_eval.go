// Package dynphys implements dynamical software-physics and unstuffed structural DoD quality gates.
// @intent nomos_intent_traceability_spec.md
// @intent polyglot_ast_gate_spec.md
package dynphys

import (
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const ringSyntactic = "Syntactic"

// EvaluatePackageMass verifies package LOC, file-count fan-out, surgical diff bounds, and cohesion (@intent nomos_intent_traceability_spec.md).
func EvaluatePackageMass(ctx *vscope.VerifyContext, gateName string) (*vscope.GateResult, error) {
	root := vscope.ResolveTargetRoot(ctx)
	metrics, err := polygate.CollectFileLOCMetrics(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "package mass walk failed: %v", err)
	}
	violations := polygate.EvaluatePackageFanOutViolations(ctx, root, metrics, polygate.ResolveThresholds(ctx))
	violations = append(violations, polygate.EvaluateUpstreamSurgicalViolations(ctx, root, metrics)...)
	if targetDir := polygate.FindSubstrateSrc(root); targetDir != "" {
		if cohViolations, cErr := sensorsummary.EvaluatePackageCohesionGate(ctx, root, targetDir); cErr == nil {
			violations = append(violations, cohViolations...)
		}
	}
	return vscope.NewGateOutcome(
		vscope.GateIdentity{Name: gateName, ProbeID: "package_mass", Law: 1, Ring: ringSyntactic},
		violations,
		"all packages within mass, fan-out, and cohesion bounds",
		"package mass/cohesion violation(s)",
		"split oversized or low-cohesion packages into focused sub-packages below package LOC and file-count ceilings (Law 1)",
	), nil
}

// EvaluateStructuralClones verifies target files introduce zero net-new Type-2/Type-3 AST clones (@intent nomos_intent_traceability_spec.md).
func EvaluateStructuralClones(ctx *vscope.VerifyContext, gateName string) (*vscope.GateResult, error) {
	root := vscope.ResolveTargetRoot(ctx)
	thresh := polygate.ResolveThresholds(ctx)
	sources, err := polygate.CollectPolyglotTargetSources(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "structural clone walk failed: %v", err)
	}
	violations := polygate.EvaluateRatchetedCloneViolations(ctx, root, sources, thresh)
	violations = append(violations, polygate.EvaluateCrossCorpusCloneViolations(ctx, root, sources, thresh)...)
	return vscope.NewGateOutcome(
		vscope.GateIdentity{Name: gateName, ProbeID: "structural_clones", Law: 1, Ring: ringSyntactic},
		violations,
		"zero net-new structural AST clones detected",
		"structural clone violation(s)",
		"consolidate duplicated Type-2/Type-3 AST blocks into a single shared helper or table-driven unit (Law 1/6)",
	), nil
}

// EvaluateDesignSlop verifies target files introduce zero net-new polyglot wrapper or control-flow slop (@intent nomos_intent_traceability_spec.md).
func EvaluateDesignSlop(ctx *vscope.VerifyContext, gateName string) (*vscope.GateResult, error) {
	root := vscope.ResolveTargetRoot(ctx)
	sources, err := polygate.CollectPolyglotTargetSources(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "design slop walk failed: %v", err)
	}
	return vscope.NewGateOutcome(
		vscope.GateIdentity{Name: gateName, ProbeID: "design_slop", Law: 1, Ring: ringSyntactic},
		polygate.EvaluateRatchetedDesignSlopViolations(ctx, root, sources),
		"zero polyglot design-slop or pass-through wrapper violations detected",
		"design-slop violation(s)",
		"inline pass-through 1-line wrappers, collapse redundant type-guard ladders, and simplify control-flow slop (Law 1/6)",
	), nil
}
