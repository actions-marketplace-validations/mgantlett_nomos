// Package verify implements the deterministic Definition of Done (DoD) quality gate pipeline.
package verify

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyrun"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/ratchet"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func init() {
	RegisterGate("boundary", func() vscope.Gate { return &BoundaryGate{} })
	RegisterGate("ecosystem_drift", func() vscope.Gate { return &EcosystemDriftGate{} })
	RegisterGate("zero_alias", func() vscope.Gate { return &ZeroAliasGate{} })
	RegisterGate("magic_strings", func() vscope.Gate { return &MagicStringsGate{} })
	RegisterGate("magic_string_duplication", func() vscope.Gate { return &MagicStringDuplicationGate{} })
}

// BoundaryGate enforces open-core edition boundaries (Cell 1.1, Law 1).
type BoundaryGate struct{}

// Name returns the canonical display name.
func (g *BoundaryGate) Name() string { return "Open-Core Boundary Invariant (Charter §4)" }

// Evaluate checks whether boundary policies are enforced and audits prohibited capabilities.
func (g *BoundaryGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := resolveArchRoot(ctx)
	cfg := vscope.ResolveVerifyConfig(ctx)
	if !cfg.Governance.Boundary.Enforce {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "boundary", Law: 1, Ring: RingSyntactic,
			Passed: true, Message: "boundary not enforced for this repository (no policy opt-in)",
		}, nil
	}

	violations := scanBoundaryLeaks(root, cfg.Governance.Boundary.ProhibitedPackages)
	violations = append(violations, scanProhibitedCommands(root, cfg.Governance.Boundary.ProhibitedCommands)...)
	violations = append(violations, impact.ScanLockedDependencyMutations(ctx, root, cfg.Governance.Boundary.LockDependencies)...)
	if len(violations) > 0 {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "boundary", Law: 1, Ring: RingSyntactic,
			Passed:  false,
			Message: fmt.Sprintf("detected %d boundary policy violation(s):\n    - %s", len(violations), strings.Join(violations, "\n    - ")),
			Remedy:  "revert prohibited package, command, or locked dependency manifest mutations",
		}, nil
	}

	return &vscope.GateResult{
		GateName: g.Name(), ProbeID: "boundary", Law: 1, Ring: RingSyntactic,
		Passed: true, Message: "zero prohibited packages or commands detected",
	}, nil
}

func scanBoundaryLeaks(root string, prohibited []string) []string {
	if len(prohibited) == 0 {
		return nil
	}
	fset := token.NewFileSet()
	var violations []string
	if wErr := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		node, pErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if pErr != nil {
			return nil
		}
		for _, imp := range node.Imports {
			val := strings.Trim(imp.Path.Value, "\"")
			for _, p := range prohibited {
				if val == p || strings.HasPrefix(val, p+"/") {
					violations = append(violations, fmt.Sprintf("%s: imports %s", path, val))
				}
			}
		}
		return nil
	}); wErr != nil {
		return violations
	}
	return append(violations, polygate.ScanPolyglotBoundaryLeaks(root, prohibited)...)
}

// EcosystemDriftGate asserts zero uncommitted trunk mutations (Cell 3.2, Law 3).
type EcosystemDriftGate struct{}

// Name returns the canonical display name.
func (g *EcosystemDriftGate) Name() string {
	return "Ecosystem Cross-Repo Drift Invariant (Law 3 & Law 7)"
}

// Evaluate verifies there are no uncommitted changes on trunk.
func (g *EcosystemDriftGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := resolveArchRoot(ctx)
	if isWorktreePath(root) {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "ecosystem_drift", Law: 3, Ring: RingDynamic,
			Passed: true, Message: "transient worktree detected; skipping trunk drift check",
		}, nil
	}
	if vscope.IsBranchGuardFeatureWorkDir(ctx, root) {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "ecosystem_drift", Law: 3, Ring: RingDynamic,
			Passed: true, Message: "feature branch in Branch Guard mode; skipping trunk drift check",
		}, nil
	}

	cmd := workspace.SafeGitCommand(root, "status", "--porcelain")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, err
	}

	var dirty []string
	for _, l := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(l)
		if len(trimmed) < 3 {
			continue
		}
		clean := filepath.Clean(strings.TrimSpace(trimmed[2:]))
		if !strings.HasPrefix(clean, "worktrees") && !strings.HasPrefix(clean, ".tmp") {
			dirty = append(dirty, clean)
		}
	}

	if len(dirty) > 0 {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "ecosystem_drift", Law: 3, Ring: RingDynamic,
			Passed:  false,
			Message: fmt.Sprintf("uncommitted trunk drift detected (%d files): %s", len(dirty), strings.Join(dirty, ", ")),
			Remedy:  "discard unwanted trunk edits via 'git restore <file>' or isolate mutations via 'nomos task chore'",
		}, nil
	}

	return &vscope.GateResult{
		GateName: g.Name(), ProbeID: "ecosystem_drift", Law: 3, Ring: RingDynamic,
		Passed: true, Message: "zero uncommitted trunk drift detected",
	}, nil
}

func isWorktreePath(path string) bool {
	clean := filepath.ToSlash(path)
	if abs, err := filepath.Abs(path); err == nil {
		clean = filepath.ToSlash(abs)
	}
	return strings.Contains(clean, "/worktrees/") || strings.HasPrefix(clean, "worktrees/")
}

// ZeroAliasGate verifies that the CLI command tree contains zero aliases (Cell 6.2, Law 6).
type ZeroAliasGate struct{}

// Name returns the canonical display name.
func (g *ZeroAliasGate) Name() string { return "CLI Zero-Alias & Deprecation Invariant" }

// Evaluate inspects CLI command tree to verify canonical singularity.
func (g *ZeroAliasGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := resolveArchRoot(ctx)
	cliDir := polyrun.ResolveNomosInternalCLIDir(ctx, root)
	if cliDir == "" {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "zero_alias", Law: 6, Ring: RingDynamic,
			Passed: true, Message: "no CLI directory detected; zero-alias gate satisfied",
		}, nil
	}

	aliases, err := astdebt.ScanCobraAliasesInDir(cliDir)
	if err != nil {
		return nil, err
	}
	if len(aliases) > 0 {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "zero_alias", Law: 6, Ring: RingDynamic,
			Passed:  false,
			Message: fmt.Sprintf("detected %d prohibited command alias(es): %s", len(aliases), strings.Join(aliases, ", ")),
			Remedy:  "remove Aliases from cobra.Command declarations under Law 6 (Canonical Singularity)",
		}, nil
	}

	surfaceViolations, sErr := astdebt.ScanCobraSurfaceCompletenessInDir(cliDir)
	if sErr != nil {
		return nil, sErr
	}
	if len(surfaceViolations) > 0 {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "zero_alias", Law: 6, Ring: RingDynamic,
			Passed:  false,
			Message: fmt.Sprintf("detected %d incomplete CLI command surface contract(s): %s", len(surfaceViolations), strings.Join(surfaceViolations, "; ")),
			Remedy:  "equip every static cobra.Command with non-empty Use, Short, Long, and Example fields",
		}, nil
	}

	if typeAliases := scanGoTypeAliases(root); len(typeAliases) > 0 {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "zero_alias", Law: 6, Ring: RingDynamic,
			Passed:  false,
			Message: fmt.Sprintf("detected %d prohibited Go type alias(es) (type X = Y): %s", len(typeAliases), strings.Join(typeAliases, ", ")),
			Remedy:  "replace Go type aliases (type X = Y) with canonical single types under Law 6",
		}, nil
	}

	return &vscope.GateResult{
		GateName: g.Name(), ProbeID: "zero_alias", Law: 6, Ring: RingDynamic,
		Passed: true, Message: "zero aliases and 100% Cobra help/example surface completeness verified (Law 6)",
	}, nil
}

// MagicStringsGate scans polyglot source code for hardcoded ports and URLs (Cell 5.1, Law 5).
type MagicStringsGate struct{}

// Name returns the canonical display name.
func (g *MagicStringsGate) Name() string {
	return "Magic Strings & Topology Hardcoding Gate (Law 5)"
}

// Evaluate checks source files for hardcoded network literals.
func (g *MagicStringsGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := resolveArchRoot(ctx)
	targetDir := ratchet.FindSubstrateSrc(root)
	if targetDir == "" {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "magic_strings", Law: 5, Ring: RingSyntactic,
			Passed: true, Message: "no substrate source directory detected; skipping",
		}, nil
	}

	findings := collectNetNewMagicNetworkFindings(ctx, targetDir)
	if len(findings) > 0 {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "magic_strings", Law: 5, Ring: RingSyntactic,
			Passed:  false,
			Message: fmt.Sprintf("detected hardcoded network literals in %d files: %s", len(findings), strings.Join(findings, ", ")),
			Remedy:  "resolve topology mappings and ports dynamically via configuration",
		}, nil
	}

	return &vscope.GateResult{
		GateName: g.Name(), ProbeID: "magic_strings", Law: 5, Ring: RingSyntactic,
		Passed: true, Message: "zero magic strings or hardcoded topology mappings detected",
	}, nil
}

// MagicStringDuplicationGate detects repeated string literals in code (Cell 5.1, Law 5).
type MagicStringDuplicationGate struct{}

// Name returns the canonical display name.
func (g *MagicStringDuplicationGate) Name() string { return "Magic String Duplication Gate" }

// Evaluate scans AST for string literals repeated > 2 times within packages and cross-file Jaccard taxonomy sets.
func (g *MagicStringDuplicationGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := resolveArchRoot(ctx)
	targetDir := ratchet.FindSubstrateSrc(root)
	if targetDir == "" {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "magic_string_duplication", Law: 5, Ring: RingSyntactic,
			Passed: true, Message: "no substrate source directory detected; skipping",
		}, nil
	}

	duplicates, err := collectMagicStringDuplicates(ctx, root, targetDir)
	if err != nil {
		return nil, err
	}
	if len(duplicates) > 0 {
		return &vscope.GateResult{
			GateName: g.Name(), ProbeID: "magic_string_duplication", Law: 5, Ring: RingSyntactic,
			Passed:  false,
			Message: fmt.Sprintf("detected %d magic string duplications:\n    - %s", len(duplicates), strings.Join(duplicates, "\n    - ")),
			Remedy:  "extract duplicated strings or cross-file taxonomy sets into canonical SSoT helpers",
		}, nil
	}

	return &vscope.GateResult{
		GateName: g.Name(), ProbeID: "magic_string_duplication", Law: 5, Ring: RingSyntactic,
		Passed: true, Message: "zero magic string duplications detected",
	}, nil
}

func collectMagicStringDuplicates(ctx *vscope.VerifyContext, root, targetDir string) ([]string, error) {
	counts := make(map[string]map[string]int)
	baseCounts := make(map[string]map[string]int)
	fset := token.NewFileSet()
	if wErr := vscope.WalkTargetFiles(ctx, targetDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() || !ratchet.IsPolyglotTargetFile(path) {
			return nil
		}
		ratchet.CollectBaselineStringLiterals(ctx, targetDir, path, fset, baseCounts, collectPolyglotStringLiteralsFromBytes, collectGoStringLiteralsFromSrc)
		if !strings.HasSuffix(path, ".go") {
			collectPolyglotStringLiterals(path, counts)
			return nil
		}
		collectGoStringLiterals(fset, path, counts)
		return nil
	}); wErr != nil {
		return nil, wErr
	}
	duplicates := filterPackageMagicStringDuplicates(counts, baseCounts, ratchet.ResolveThresholds(ctx).MaxMagicStringDuplication)
	jaccardViolations, jErr := sensorsummary.EvaluateTaxonomyJaccardGate(ctx, root, targetDir)
	if jErr != nil {
		return nil, jErr
	}
	return append(duplicates, jaccardViolations...), nil
}

func filterPackageMagicStringDuplicates(counts, baseCounts map[string]map[string]int, maxDup int) []string {
	var duplicates []string
	for pkg, m := range counts {
		for str, cnt := range m {
			if cnt > ratchet.MaxInt(maxDup, baseCounts[pkg][str]) {
				duplicates = append(duplicates, fmt.Sprintf("%s: %q repeated %d times", pkg, str, cnt))
			}
		}
	}
	return duplicates
}

func resolveArchRoot(ctx *vscope.VerifyContext) string {
	if ctx != nil && ctx.WorktreePath != "" {
		return ctx.WorktreePath
	}
	if ctx != nil && ctx.RepoRoot != "" {
		return ctx.RepoRoot
	}
	return "."
}
