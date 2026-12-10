package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/dynphys"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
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
}

// CWESinksGate detects unsafe polyglot CWE code sinks (Cell 7.1, Law 7).
type CWESinksGate struct{}

// Name returns the canonical display name of the CWE sinks gate.
func (g *CWESinksGate) Name() string { return "Polyglot CWE Code-Sink Security Invariant" }

// Evaluate scans workspace source files for ratcheted CWE security sinks.
// @intent nomos_intent_traceability_spec.md
func (g *CWESinksGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "cwe_sinks", Law: 7, Ring: RingSyntactic}
	sinks, err := scanCWESinks(ctx, vscope.ResolveTargetRootOrDot(ctx))
	if err != nil {
		return nil, err
	}
	if len(sinks) > 0 {
		return spec.Fail(
			fmt.Sprintf("detected %d unsafe CWE code sink(s): %s", len(sinks), strings.Join(sinks, "; ")),
			"eliminate unsafe CWE code sinks using parameterized queries, canonical path confinement, and strict TLS verification (Law 7)",
		), nil
	}
	return spec.Pass("zero unsafe CWE code sinks detected"), nil
}

func scanCWESinks(ctx *vscope.VerifyContext, root string) ([]string, error) {
	absRoot, absErr := filepath.Abs(root)
	if absErr != nil {
		absRoot = root
	}
	excludes := vscope.ResolveScopeExcludes(ctx, absRoot, absRoot)
	var sinks []string
	if !vscope.IsBrownfieldRatchetActive(ctx) || (ctx != nil && ctx.AllFiles) || !vscope.HasGitMetadata(root) {
		files, err := collectSecurityWalkFiles(ctx, root)
		if err != nil {
			return nil, err
		}
		for _, path := range files {
			sinks = appendFileCWESinks(ctx, root, absRoot, path, excludes, sinks)
		}
		return sinks, nil
	}
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr == nil && info != nil && !info.IsDir() {
			sinks = appendFileCWESinks(ctx, root, absRoot, path, excludes, sinks)
		}
		return nil
	})
	return sinks, err
}

func appendFileCWESinks(ctx *vscope.VerifyContext, root, absRoot, path string, excludes, sinks []string) []string {
	if sensorsummary.IsIgnoredSecretFile(path) {
		return sinks
	}
	relPath := polygate.RelativeOrFullPath(root, path)
	if shouldSkipCWESinkCheck(filepath.Join(absRoot, relPath), relPath, excludes) {
		return sinks
	}
	data, rErr := vscope.MemoizedReadFile(ctx, path)
	if rErr != nil {
		return sinks
	}
	for _, cwe := range sensorsummary.ScanRatchetedCWELeaks(ctx, root, path, relPath, data) {
		sinks = append(sinks, relPath+" ("+cwe+")")
	}
	return sinks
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
