package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/customgate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

var regexTaskKey = regexp.MustCompile(`^(INT|SUB)-[0-9]+(-[a-z0-9-]+)?$`)

func init() {
	RegisterGate("anti_shim", func() vscope.Gate { return &AntiShimGate{} })
	RegisterGate("cognitive_debt", func() vscope.Gate { return &CognitiveDebtGate{} })
	RegisterGate("max_file_loc", func() vscope.Gate { return &MaxFileLOCGate{} })
	RegisterGate("complexity", func() vscope.Gate { return &ComplexityGate{} })
	RegisterGate("hermetic_worktree", func() vscope.Gate { return &HermeticWorktreeGate{} })
	RegisterGate("phase_discipline", func() vscope.Gate { return &PhaseDisciplineGate{} })
	RegisterGate("canonical_singularity", func() vscope.Gate { return &CanonicalSingularityGate{} })
	RegisterGate("unchecked_errors", func() vscope.Gate { return &UncheckedErrorsGate{} })
	RegisterGate("go_toolchain", func() vscope.Gate { return &GoToolchainGate{} })
	RegisterGate("staged_boundaries", func() vscope.Gate { return &vscope.StagedBoundariesGate{} })
	RegisterGate("git_hygiene", func() vscope.Gate { return &vscope.GitSubprocessHygieneGate{} })
	RegisterGate("commit_schema", func() vscope.Gate { return &CommitSchemaGate{} })
}

// CognitiveDebtGate verifies workspace cognitive debt scores.
type CognitiveDebtGate struct{}

// Name returns the canonical display name.
func (g *CognitiveDebtGate) Name() string { return "Cognitive Debt Score Invariant" }

// Evaluate scans modified or repository files for cognitive debt and clone bounds.
func (g *CognitiveDebtGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := vscope.ResolveTargetRoot(ctx)
	thresh := polygate.ResolveThresholds(ctx)
	var metrics []astdebt.FileMetric
	sources := make(map[string][]byte)
	packingSources := make(map[string][]byte)
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		isCSS := strings.EqualFold(filepath.Ext(path), ".css") && !vscope.IsExcludedPolyglotDir(filepath.ToSlash(path))
		isTarget := polygate.IsPolyglotTargetFile(path)
		if !isTarget && !isCSS {
			return nil
		}
		content, rErr := os.ReadFile(path)
		if rErr != nil {
			return nil
		}
		rel := polygate.RelativeOrFullPath(root, path)
		packingSources[rel] = content
		if isTarget {
			if rep, dErr := astdebt.AnalyzeFileDebt(path, content, thresh.MaxComplexity, thresh.MaxFuncLOC); dErr == nil && rep != nil {
				metrics = append(metrics, astdebt.FileMetric{Name: rel, LOC: rep.TotalLOC, CDS: rep.DebtScore})
				sources[rel] = content
			}
		}
		return nil
	})
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "cognitive debt walk failed: %v", err)
	}
	violations := customgate.EvaluateCDSWithOverrides(ctx, root, metrics, sources, thresh, polygate.EvaluateRatchetedCDSViolations)
	violations = append(violations, sensorsummary.EvaluateNetNewHorizontalPackingCorpus(ctx, root, packingSources)...)
	if targetDir := polygate.FindSubstrateSrc(root); targetDir != "" {
		if shadowViolations, sErr := sensorsummary.EvaluateCorePrimitiveShadowingGate(ctx, root, targetDir); sErr == nil {
			violations = append(violations, shadowViolations...)
		}
	}
	return vscope.NewGateOutcome(vscope.GateIdentity{
		Name:    g.Name(),
		ProbeID: "cognitive_debt",
		Law:     1,
		Ring:    RingSyntactic,
	}, violations, "all files within cognitive debt bounds", "cognitive debt violation(s)", "apply the prescribed AST extraction seams to reduce file cognitive debt"), nil
}

// MaxFileLOCGate verifies that no file exceeds the line length limit.
type MaxFileLOCGate struct{}

// Name returns the canonical display name.
func (g *MaxFileLOCGate) Name() string { return "Max File LOC Invariant" }

// Evaluate verifies single-file LOC bounds.
func (g *MaxFileLOCGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := vscope.ResolveTargetRoot(ctx)
	thresh := polygate.ResolveThresholds(ctx)
	metrics, err := polygate.CollectFileLOCMetrics(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "file loc walk failed: %v", err)
	}
	violations := astdebt.EnrichFileLOCViolations(root, customgate.FilterFileLOCWithOverrides(ctx, root, metrics, thresh, polygate.FilterRatchetedFileLOC), thresh)
	return vscope.NewGateOutcome(vscope.GateIdentity{
		Name:    g.Name(),
		ProbeID: "max_file_loc",
		Law:     1,
		Ring:    RingSyntactic,
	}, violations, "all files within LOC bounds", "", "extract the top candidate functions listed above into modular sibling units"), nil
}

// ComplexityGate verifies cyclomatic complexity and function LOC bounds.
type ComplexityGate struct{}

// Name returns the canonical display name.
func (g *ComplexityGate) Name() string { return "Cognitive Complexity Invariant" }

// Evaluate verifies function cyclomatic complexity, LOC, and arity bounds.
func (g *ComplexityGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := vscope.ResolveTargetRoot(ctx)
	thresh := polygate.ResolveThresholds(ctx)
	var funcMetrics []astdebt.FunctionMetric
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || !polygate.IsPolyglotTargetFile(path) {
			return nil
		}
		rel := polygate.RelativeOrFullPath(root, path)
		if !strings.HasSuffix(path, ".go") {
			polygate.CollectPolyglotComplexity(path, rel, &funcMetrics)
			return nil
		}
		if fset, node, pErr := vscope.MemoizedParseGoFile(ctx, path, 0); pErr == nil && node != nil {
			polygate.CollectFunctionMetrics(node, fset, rel, &funcMetrics)
		}
		return nil
	})
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "complexity walk failed: %v", err)
	}
	ratchetedFuncs, checkArity := customgate.FilterComplexityWithOverrides(ctx, root, funcMetrics, thresh, polygate.FilterRatchetedComplexity)
	violations := astdebt.EnrichComplexityViolations(root, ratchetedFuncs, thresh, checkArity)
	violations = append(violations, polygate.EvaluateBrownfieldArityRatchet(ctx, root, funcMetrics, thresh)...)
	violations = append(violations, polygate.EvaluateGoSwitchIdiomViolations(ctx, root)...)
	violations = append(violations, polygate.EvaluateTestComplexityViolations(ctx, root)...)
	return vscope.NewGateOutcome(vscope.GateIdentity{Name: g.Name()}, violations, "all functions within complexity bounds", "complexity/arity violation(s)", "decompose complex functions along the prescribed AST seams and encapsulate >8 parameters into structs"), nil
}

// HermeticWorktreeGate verifies worktree boundaries.
type HermeticWorktreeGate struct{}

// Name returns the canonical display name.
func (g *HermeticWorktreeGate) Name() string { return "Hermetic Worktree Invariant" }

// Evaluate verifies isolated worktree task boundary invariants.
func (g *HermeticWorktreeGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	if ctx.WorktreePath == "" {
		return spec.Pass("no worktree path specified"), nil
	}
	repo := ctx.RepoRoot
	branch := ctx.Phase
	if repo == "" {
		repo = "."
	}
	if branch == "" {
		branch = "main"
	}
	if err := workspace.ValidateWorktreeTaskBoundary(repo, branch, ctx.WorktreePath, ctx.TaskID); err != nil {
		return spec.Fail(err.Error(), "execute mutations strictly within transient worktrees"), nil
	}
	return spec.Pass("worktree boundaries intact"), nil
}

// PhaseDisciplineGate verifies lifecycle phase state.
type PhaseDisciplineGate struct{}

// Name returns the canonical display name.
func (g *PhaseDisciplineGate) Name() string { return "Phase Discipline Invariant" }

// Evaluate verifies active lifecycle phase state validity.
func (g *PhaseDisciplineGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	if ctx == nil || ctx.Phase == "" {
		return spec.Pass("no active phase enforced"), nil
	}
	if !types.IsValidPhase(types.Phase(ctx.Phase)) {
		return spec.Fail(fmt.Sprintf("invalid workspace phase %q: must be IDLE, PLAN, EDIT, REVIEW, SYNC, or LEARN", ctx.Phase), "restore valid phase state via 'nomos handshake' or 'nomos task abort'"), nil
	}
	return spec.Pass(fmt.Sprintf("phase %s valid", ctx.Phase)), nil
}

// CanonicalSingularityGate verifies task key formatting.
type CanonicalSingularityGate struct{}

// Name returns the canonical display name.
func (g *CanonicalSingularityGate) Name() string { return "Canonical Singularity Invariant" }

// Evaluate verifies task key prefixes match canonical INT-<N> or SUB-<N> format.
func (g *CanonicalSingularityGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	if ctx.TaskID == "" {
		return spec.Pass("no task id specified"), nil
	}
	if !regexTaskKey.MatchString(ctx.TaskID) {
		return spec.Fail(fmt.Sprintf("invalid task key %q: must adhere to INT-<N> or SUB-<N>", ctx.TaskID), "use canonical task key prefixes INT- or SUB-"), nil
	}
	return spec.Pass("canonical task key valid"), nil
}
