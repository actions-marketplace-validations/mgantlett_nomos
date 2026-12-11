package verify

import (
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/dynphys"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func init() {
	RegisterGate("cwe_sinks", func() vscope.Gate { return &CWESinksGate{} })
	RegisterGate("package_mass", func() vscope.Gate { return &PackageMassGate{} })
	RegisterGate("structural_clones", func() vscope.Gate { return &StructuralClonesGate{} })
	RegisterGate("design_slop", func() vscope.Gate { return &DesignSlopGate{} })
	RegisterGate("loop_amplification", func() vscope.Gate { return &dynphys.LoopAmplificationGate{} })
	RegisterGate("state_entropy", func() vscope.Gate { return &dynphys.StateEntropyGate{} })
	RegisterGate("flow_causality", func() vscope.Gate { return &dynphys.FlowCausalityGate{} })
	RegisterGate("error_conservation", func() vscope.Gate { return &dynphys.ErrorConservationGate{} })
	RegisterGate("stability_gradient", func() vscope.Gate { return &dynphys.StabilityGradientGate{} })
	RegisterGate("temporal_compat", func() vscope.Gate { return &dynphys.TemporalCompatGate{} })
	RegisterGate("call_effect_causality", func() vscope.Gate { return &dynphys.CallEffectCausalityGate{} })
	RegisterGate("resource_lifecycle", func() vscope.Gate { return &dynphys.ResourceLifecycleGate{} })
	RegisterGate("retry_idempotency", func() vscope.Gate { return &dynphys.RetryIdempotencyGate{} })
	RegisterGate("wire_conservation", func() vscope.Gate { return &dynphys.WireConservationGate{} })
	RegisterGate("closure_race_safety", func() vscope.Gate { return &dynphys.ClosureRaceSafetyGate{} })
	RegisterGate("test_oracle_signal", func() vscope.Gate { return &dynphys.TestOracleSignalGate{} })
}

// CWESinksGate detects unsafe polyglot CWE code sinks (Cell 7.1, Law 7).
type CWESinksGate struct{}

// Name returns the canonical display name of the CWE sinks gate.
func (g *CWESinksGate) Name() string { return "Polyglot CWE Code-Sink Security Invariant" }

// Evaluate scans workspace source files for ratcheted CWE security sinks.
// @intent nomos_intent_traceability_spec.md
func (g *CWESinksGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return dynphys.EvaluateCWESinks(ctx, g.Name(), collectSecurityWalkFiles)
}

// PackageMassGate verifies package LOC, file-count fan-out, surgical diff hygiene, and cohesion (Cell 1.1, Law 1).
type PackageMassGate struct{}

// Name returns the canonical display name of the package mass gate.
func (g *PackageMassGate) Name() string { return "Package Mass & Cohesion Invariant" }

// Evaluate verifies package-level file count, total LOC, upstream surgical bounds, and cohesion.
// @intent nomos_intent_traceability_spec.md
func (g *PackageMassGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return dynphys.EvaluatePackageMass(ctx, g.Name())
}

// StructuralClonesGate detects duplicated Type-2 and Type-3 AST code blocks (Cell 1.1, Law 1).
type StructuralClonesGate struct{}

// Name returns the canonical display name of the structural clones gate.
func (g *StructuralClonesGate) Name() string { return "Structural Clone Singularity Invariant" }

// Evaluate verifies target files introduce zero net-new Type-2/Type-3 structural clones.
// @intent nomos_intent_traceability_spec.md
func (g *StructuralClonesGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return dynphys.EvaluateStructuralClones(ctx, g.Name())
}

// DesignSlopGate detects dead pass-through wrappers, 1-line fragmentation, and control-flow slop (Cell 1.1, Law 1).
type DesignSlopGate struct{}

// Name returns the canonical display name of the design slop gate.
func (g *DesignSlopGate) Name() string { return "Polyglot Design-Slop & Wrapper Invariant" }

// Evaluate verifies target files introduce zero net-new polyglot design slop or wrapper fragmentation.
// @intent nomos_intent_traceability_spec.md
func (g *DesignSlopGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return dynphys.EvaluateDesignSlop(ctx, g.Name())
}
