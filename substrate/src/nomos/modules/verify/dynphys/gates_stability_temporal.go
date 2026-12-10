package dynphys

import (
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/physast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// StabilityGradientGate enforces directional package instability gravity across 12 languages (Cell 1.1, Law 1).
type StabilityGradientGate struct{}

// Name returns the canonical display name of the stability gradient gate.
func (g *StabilityGradientGate) Name() string {
	return "Package Stability-Gradient Physics Invariant"
}

// Evaluate verifies scoped packages introduce zero bedrock-to-volatile import inversions.
// @intent polyglot_ast_gate_spec.md #StabilityGradientFinding
func (g *StabilityGradientGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "stability_gradient", Law: 1, Ring: ringSyntactic}
	if shouldSkipPhysicsGate(ctx) {
		return spec.Pass("zero inverted stability-gradient imports detected"), nil
	}
	root := vscope.ResolveTargetRoot(ctx)
	corpus, scopeFiles, skip, err := loadPhysicsCorpusAndScope(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "stability gradient scan failed: %v", err)
	}
	if skip || len(corpus) == 0 {
		return spec.Pass("no target files in scope for stability gradient scan"), nil
	}
	findings := filterScopedStabilityFindings(physast.ScanCorpusStabilityGradient(corpus), scopeFiles)
	if shouldRatchetNetNewPhysics(ctx, scopeFiles) && len(findings) > 0 {
		findings = filterNetNewStabilityFindings(ctx, root, corpus, findings)
	}
	violations := make([]string, 0, len(findings))
	for _, f := range findings {
		violations = append(violations, physast.FormatStabilityGradientFinding(f))
	}
	return vscope.NewGateOutcome(
		spec, violations,
		"zero inverted stability-gradient imports detected",
		"stability-gradient violation(s)",
		"invert volatile dependency via an interface defined in the bedrock package so dependencies point strictly toward higher stability (Delta I <= 0, Law 1)",
	), nil
}

// TemporalCompatGate enforces backward compatibility across wire DTOs, JSON Schemas, CLI flags, and SQLite tables (Cell 4.2, Law 4).
type TemporalCompatGate struct{}

// Name returns the canonical display name of the temporal compatibility gate.
func (g *TemporalCompatGate) Name() string {
	return "Temporal Algebraic Subtyping & Wire Compatibility Invariant"
}

// Evaluate verifies active branch/worktree edits preserve backward-compatible contracts unless authorized by an INT-* spec or version bump.
// @intent polyglot_ast_gate_spec.md #TemporalCompatFinding
func (g *TemporalCompatGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "temporal_compat", Law: 4, Ring: ringDynamic}
	if polygate.IsUpstreamSurgicalRatchet(ctx) || (ctx != nil && ctx.IsBaseline && strings.TrimSpace(ctx.CommitRange) == "") {
		return spec.Pass("temporal contract compatibility verified against baseline"), nil
	}
	root := vscope.ResolveTargetRoot(ctx)
	baseRef := resolveGateTemporalBaseRef(ctx)
	if baseRef == "" {
		return spec.Pass("no temporal base ref configured for diff check"), nil
	}
	findings, resolvedRef := physast.ScanTemporalCompatibility(root, baseRef, true)
	if resolvedRef == "" && len(findings) == 0 {
		return spec.Pass("no temporal base ref configured for diff check"), nil
	}
	violations := make([]string, 0, len(findings))
	for _, f := range findings {
		violations = append(violations, physast.FormatTemporalCompatFinding(f))
	}
	return vscope.NewGateOutcome(
		spec, violations,
		"zero unauthorized breaking temporal contract removals detected",
		"temporal compatibility violation(s)",
		"preserve backward-compatible wire fields, JSON schema properties, CLI flags, and SQLite columns, or authorize breaking removals via an INT-* specification update or version bump (Law 4)",
	), nil
}

func resolveGateTemporalBaseRef(ctx *vscope.VerifyContext) string {
	if ctx == nil {
		return "main"
	}
	if r := strings.TrimSpace(ctx.CommitRange); r != "" {
		if idx := strings.Index(r, ".."); idx > 0 {
			return strings.TrimSpace(r[:idx])
		}
		return r
	}
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(ctx.TaskID)), "INT-") {
		return ""
	}
	return "main"
}

func filterScopedStabilityFindings(all []physast.StabilityGradientFinding, scope map[string]bool) []physast.StabilityGradientFinding {
	if len(scope) == 0 {
		return all
	}
	scopeDirs := make(map[string]bool, len(scope))
	for f := range scope {
		scopeDirs[filepath.ToSlash(filepath.Dir(filepath.Clean(f)))] = true
	}
	var out []physast.StabilityGradientFinding
	for _, f := range all {
		if scope[filepath.ToSlash(filepath.Clean(f.File))] || scopeDirs[f.CallerPkg] {
			out = append(out, f)
		}
	}
	return out
}

func filterNetNewStabilityFindings(ctx *vscope.VerifyContext, root string, corpus map[string][]byte, cur []physast.StabilityGradientFinding) []physast.StabilityGradientFinding {
	baseCorpus := make(map[string][]byte, len(corpus))
	for rel, raw := range corpus {
		if baseBytes, ok := polygate.LoadBaselineFileBytes(ctx, root, filepath.Join(root, filepath.FromSlash(rel))); ok {
			baseCorpus[rel] = baseBytes
		} else {
			baseCorpus[rel] = raw
		}
	}
	baseKeys := make(map[string]bool)
	for _, bf := range physast.ScanCorpusStabilityGradient(baseCorpus) {
		baseKeys[bf.CallerPkg+"->"+bf.CalleePkg] = true
	}
	var netNew []physast.StabilityGradientFinding
	for _, f := range cur {
		if !baseKeys[f.CallerPkg+"->"+f.CalleePkg] {
			netNew = append(netNew, f)
		}
	}
	return netNew
}
