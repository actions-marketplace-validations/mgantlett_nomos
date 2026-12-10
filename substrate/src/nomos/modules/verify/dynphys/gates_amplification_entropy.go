package dynphys

import (
	"path/filepath"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// LoopAmplificationGate detects direct/transitive loop I/O sinks and quadratic nested scans across 12 languages (Cell 1.1, Law 1).
type LoopAmplificationGate struct{}

// Name returns the canonical display name of the loop amplification gate.
func (g *LoopAmplificationGate) Name() string {
	return "Transitive Loop-Amplification Physics Invariant"
}

// Evaluate verifies scoped 12-language sources introduce zero direct or transitive loop amplification defects.
// @intent polyglot_ast_gate_spec.md #LoopAmplificationFinding
func (g *LoopAmplificationGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "loop_amplification", Law: 1, Ring: ringSyntactic}
	if shouldSkipPhysicsGate(ctx) {
		return spec.Pass("zero net-new loop amplification defects detected"), nil
	}
	root := vscope.ResolveTargetRoot(ctx)
	corpus, scopeFiles, skip, err := loadPhysicsCorpusAndScope(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "loop amplification scan failed: %v", err)
	}
	if skip || len(corpus) == 0 {
		return spec.Pass("no target files in scope for loop amplification scan"), nil
	}
	findings := filterScopedLoopFindings(polyast.ScanCorpusLoopAmplifications(corpus), scopeFiles)
	if shouldRatchetNetNewPhysics(ctx, scopeFiles) && len(findings) > 0 {
		findings = filterNetNewLoopFindings(ctx, root, corpus, findings)
	}
	violations := make([]string, 0, len(findings))
	for _, f := range findings {
		violations = append(violations, polyast.FormatLoopAmplificationFinding(f))
	}
	return vscope.NewGateOutcome(
		spec, violations,
		"zero direct or transitive loop amplification defects detected",
		"loop amplification violation(s)",
		"hoist invariant regex/config work out of loops, batch SQL/HTTP requests into bulk queries, or index inner lookup collections into an O(1) map/set (Law 1)",
	), nil
}

// StateEntropyGate detects mutually-exclusive lifecycle boolean clusters and parallel nullable outcome soup (Cell 4.1, Law 4).
type StateEntropyGate struct{}

// Name returns the canonical display name of the state-space entropy gate.
func (g *StateEntropyGate) Name() string {
	return "State-Space Entropy & Algebraic Sum Invariant"
}

// Evaluate verifies scoped 12-language records introduce zero illegal boolean clusters or un-discriminated nullable outcome soup.
// @intent polyglot_ast_gate_spec.md #StateEntropyFinding
func (g *StateEntropyGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "state_entropy", Law: 4, Ring: ringSyntactic}
	if shouldSkipPhysicsGate(ctx) {
		return spec.Pass("zero illegal state-space entropy records detected"), nil
	}
	root := vscope.ResolveTargetRoot(ctx)
	corpus, scopeFiles, skip, err := loadPhysicsCorpusAndScope(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "state entropy scan failed: %v", err)
	}
	if skip || len(corpus) == 0 {
		return spec.Pass("no target files in scope for state entropy scan"), nil
	}
	findings := filterScopedStateFindings(polyast.ScanCorpusStateEntropy(corpus), scopeFiles)
	if shouldRatchetNetNewPhysics(ctx, scopeFiles) && len(findings) > 0 {
		findings = filterNetNewStateFindings(ctx, root, findings)
	}
	violations := make([]string, 0, len(findings))
	for _, f := range findings {
		violations = append(violations, polyast.FormatStateEntropyFinding(f))
	}
	return vscope.NewGateOutcome(
		spec, violations,
		"zero illegal state-space entropy records detected",
		"state-space entropy violation(s)",
		"replace mutually-exclusive lifecycle boolean clusters and parallel nullable result/error fields with an explicit discriminated state enum or tagged union (Law 4)",
	), nil
}

func shouldSkipPhysicsGate(ctx *vscope.VerifyContext) bool {
	if polygate.IsUpstreamSurgicalRatchet(ctx) {
		return true
	}
	return vscope.IsBrownfieldRatchetActive(ctx) && ctx != nil && (ctx.IsBaseline || ctx.AllFiles)
}

func shouldRatchetNetNewPhysics(ctx *vscope.VerifyContext, scopeFiles map[string]bool) bool {
	return vscope.IsBrownfieldRatchetActive(ctx) || len(scopeFiles) > 0
}

func loadPhysicsCorpusAndScope(ctx *vscope.VerifyContext, root string) (map[string][]byte, map[string]bool, bool, error) {
	var scopeFiles map[string]bool
	if vscope.ResolveEffectiveVerifyScope(ctx) == config.VerifyScopeDiff && (ctx == nil || !ctx.AllFiles) {
		diffSet, diffScoped := vscope.ResolveDiffScope(ctx, root, root)
		if diffScoped {
			if len(diffSet) == 0 {
				return nil, nil, true, nil
			}
			scopeFiles = diffSet
		}
	}
	corpus, cErr := vscope.MemoizedCorpusSourceMap(ctx, root)
	if cErr != nil || len(corpus) == 0 {
		collected, err := polygate.CollectPolyglotTargetSources(ctx, root)
		if err != nil {
			return nil, nil, false, err
		}
		corpus = make(map[string][]byte, len(collected))
		for k, v := range collected {
			corpus[filepath.ToSlash(filepath.Clean(k))] = v
		}
	}
	return corpus, scopeFiles, false, nil
}

func filterScopedLoopFindings(all []polyast.LoopAmplificationFinding, scope map[string]bool) []polyast.LoopAmplificationFinding {
	if len(scope) == 0 {
		return all
	}
	var out []polyast.LoopAmplificationFinding
	for _, f := range all {
		if scope[filepath.ToSlash(filepath.Clean(f.File))] {
			out = append(out, f)
		}
	}
	return out
}

func filterScopedStateFindings(all []polyast.StateEntropyFinding, scope map[string]bool) []polyast.StateEntropyFinding {
	if len(scope) == 0 {
		return all
	}
	var out []polyast.StateEntropyFinding
	for _, f := range all {
		if scope[filepath.ToSlash(filepath.Clean(f.File))] {
			out = append(out, f)
		}
	}
	return out
}

func filterNetNewLoopFindings(ctx *vscope.VerifyContext, root string, corpus map[string][]byte, cur []polyast.LoopAmplificationFinding) []polyast.LoopAmplificationFinding {
	baseCorpus := make(map[string][]byte, len(corpus))
	for rel, raw := range corpus {
		if baseBytes, ok := polygate.LoadBaselineFileBytes(ctx, root, filepath.Join(root, filepath.FromSlash(rel))); ok {
			baseCorpus[rel] = baseBytes
		} else {
			baseCorpus[rel] = raw
		}
	}
	baseKeys := make(map[string]bool)
	for _, bf := range polyast.ScanCorpusLoopAmplifications(baseCorpus) {
		baseKeys[bf.File+"|"+bf.Function+"|"+bf.Kind] = true
	}
	var netNew []polyast.LoopAmplificationFinding
	for _, f := range cur {
		if !baseKeys[f.File+"|"+f.Function+"|"+f.Kind] {
			netNew = append(netNew, f)
		}
	}
	return netNew
}

func filterNetNewStateFindings(ctx *vscope.VerifyContext, root string, cur []polyast.StateEntropyFinding) []polyast.StateEntropyFinding {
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
		for _, bf := range polyast.ScanCorpusStateEntropy(map[string][]byte{f.File: baseBytes}) {
			baseKeys[bf.File+"|"+bf.TypeName+"|"+bf.Kind] = true
		}
	}
	var netNew []polyast.StateEntropyFinding
	for _, f := range cur {
		if !baseKeys[f.File+"|"+f.TypeName+"|"+f.Kind] {
			netNew = append(netNew, f)
		}
	}
	return netNew
}
