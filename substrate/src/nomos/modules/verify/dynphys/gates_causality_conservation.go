package dynphys

import (
	"path/filepath"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/physast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const ringDynamic = "Dynamic"

// FlowCausalityGate enforces bounded external streams/timeouts, lock-order safety, and async spawn panic containment (Cell 7.2, Law 7).
type FlowCausalityGate struct{}

// Name returns the canonical display name of the flow causality gate.
func (g *FlowCausalityGate) Name() string {
	return "Flow Causality & Lock-Order Physics Invariant"
}

// Evaluate verifies scoped 12-language sources introduce zero unbounded stream reads, lock hazards, or unguarded async panics.
// @intent polyglot_ast_gate_spec.md #FlowCausalityFinding
func (g *FlowCausalityGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "flow_causality", Law: 7, Ring: ringDynamic}
	if shouldSkipPhysicsGate(ctx) {
		return spec.Pass("zero flow causality or lock-order defects detected"), nil
	}
	root := vscope.ResolveTargetRoot(ctx)
	corpus, scopeFiles, skip, err := loadPhysicsCorpusAndScope(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "flow causality scan failed: %v", err)
	}
	if skip || len(corpus) == 0 {
		return spec.Pass("no target files in scope for flow causality scan"), nil
	}
	findings := filterScopedFlowFindings(physast.ScanCorpusFlowCausality(corpus), scopeFiles)
	if shouldRatchetNetNewPhysics(ctx, scopeFiles) && len(findings) > 0 {
		findings = filterNetNewFlowFindings(ctx, root, corpus, findings)
	}
	violations := make([]string, 0, len(findings))
	for _, f := range findings {
		violations = append(violations, physast.FormatFlowCausalityFinding(f))
	}
	return vscope.NewGateOutcome(
		spec, violations,
		"zero flow causality or lock-order defects detected",
		"flow causality violation(s)",
		"attach explicit context deadlines and io.LimitReader caps to external streams, move blocking I/O outside mutex locks, break AB/BA lock cycles, and wrap async spawns in panic/error recovery (Law 7)",
	), nil
}

// ErrorConservationGate enforces causal error preservation and Crown-to-Leaf fault bulkheads (Cell 7.2, Law 7).
type ErrorConservationGate struct{}

// Name returns the canonical display name of the error conservation gate.
func (g *ErrorConservationGate) Name() string {
	return "Error-Entropy Conservation & Bulkhead Invariant"
}

// Evaluate verifies scoped 12-language sources preserve causal error context and isolate auxiliary bulkhead leaves.
// @intent polyglot_ast_gate_spec.md #ErrorConservationFinding
func (g *ErrorConservationGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "error_conservation", Law: 7, Ring: ringDynamic}
	if shouldSkipPhysicsGate(ctx) {
		return spec.Pass("zero error-conservation or bulkhead violations detected"), nil
	}
	root := vscope.ResolveTargetRoot(ctx)
	corpus, scopeFiles, skip, err := loadPhysicsCorpusAndScope(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "error conservation scan failed: %v", err)
	}
	if skip || len(corpus) == 0 {
		return spec.Pass("no target files in scope for error conservation scan"), nil
	}
	rules := resolveBulkheadRules(ctx)
	findings := filterScopedErrorFindings(physast.ScanCorpusErrorConservation(corpus, rules), scopeFiles)
	if shouldRatchetNetNewPhysics(ctx, scopeFiles) && len(findings) > 0 {
		findings = filterNetNewErrorFindings(ctx, root, findings, rules)
	}
	violations := make([]string, 0, len(findings))
	for _, f := range findings {
		violations = append(violations, physast.FormatErrorConservationFinding(f))
	}
	return vscope.NewGateOutcome(
		spec, violations,
		"zero error-conservation or bulkhead violations detected",
		"error-conservation/bulkhead violation(s)",
		"preserve causal error context (%w, cause, from err) instead of collapsing errors to bare booleans or static strings, and remove process-exit/panic calls from auxiliary bulkhead leaves (Law 7)",
	), nil
}

func resolveBulkheadRules(ctx *vscope.VerifyContext) []config.ArchitectureBoundaryRule {
	if cfg := vscope.ResolveVerifyConfig(ctx); cfg != nil {
		return cfg.Governance.QualityGates.ArchitectureBoundaries
	}
	return nil
}

func filterScopedFlowFindings(all []physast.FlowCausalityFinding, scope map[string]bool) []physast.FlowCausalityFinding {
	if len(scope) == 0 {
		return all
	}
	var out []physast.FlowCausalityFinding
	for _, f := range all {
		if scope[filepath.ToSlash(filepath.Clean(f.File))] {
			out = append(out, f)
		}
	}
	return out
}

func filterScopedErrorFindings(all []physast.ErrorConservationFinding, scope map[string]bool) []physast.ErrorConservationFinding {
	if len(scope) == 0 {
		return all
	}
	var out []physast.ErrorConservationFinding
	for _, f := range all {
		if scope[filepath.ToSlash(filepath.Clean(f.File))] {
			out = append(out, f)
		}
	}
	return out
}

func filterNetNewFlowFindings(ctx *vscope.VerifyContext, root string, corpus map[string][]byte, cur []physast.FlowCausalityFinding) []physast.FlowCausalityFinding {
	baseCorpus := make(map[string][]byte, len(corpus))
	for rel, raw := range corpus {
		if baseBytes, ok := polygate.LoadBaselineFileBytes(ctx, root, filepath.Join(root, filepath.FromSlash(rel))); ok {
			baseCorpus[rel] = baseBytes
		} else {
			baseCorpus[rel] = raw
		}
	}
	baseKeys := make(map[string]bool)
	for _, bf := range physast.ScanCorpusFlowCausality(baseCorpus) {
		baseKeys[bf.File+"|"+bf.Function+"|"+bf.Kind] = true
	}
	var netNew []physast.FlowCausalityFinding
	for _, f := range cur {
		if !baseKeys[f.File+"|"+f.Function+"|"+f.Kind] {
			netNew = append(netNew, f)
		}
	}
	return netNew
}

func filterNetNewErrorFindings(ctx *vscope.VerifyContext, root string, cur []physast.ErrorConservationFinding, rules []config.ArchitectureBoundaryRule) []physast.ErrorConservationFinding {
	baseKeys := make(map[string]bool)
	checked := make(map[string]bool)
	for _, f := range cur {
		if checked[f.File] {
			continue
		}
		checked[f.File] = true
		baseBytes, ok := polygate.LoadBaselineFileBytes(ctx, root, filepath.Join(root, filepath.FromSlash(f.File)))
		if !ok {
			continue
		}
		for _, bf := range physast.ScanCorpusErrorConservation(map[string][]byte{f.File: baseBytes}, rules) {
			baseKeys[bf.File+"|"+bf.Function+"|"+bf.Kind] = true
		}
	}
	var netNew []physast.ErrorConservationFinding
	for _, f := range cur {
		if !baseKeys[f.File+"|"+f.Function+"|"+f.Kind] {
			netNew = append(netNew, f)
		}
	}
	return netNew
}
