package verify

import (
	"fmt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

func init() {
	RegisterGate("forbidden_literals", func() vscope.Gate { return &ForbiddenLiteralsGate{} })
	RegisterGate("dead_code", func() vscope.Gate { return &DeadCodeGate{} })
	RegisterGate("review_receipt", func() vscope.Gate { return &ReviewReceiptGate{} })
}

// ForbiddenLiteralsGate verifies that no hardcoded paths exist in source files.
type ForbiddenLiteralsGate struct{}

// Name returns the canonical display name of the forbidden literals gate.
func (g *ForbiddenLiteralsGate) Name() string { return "Forbidden Literals Invariant" }

// Evaluate scans source files against forbidden path and IP literal patterns.
func (g *ForbiddenLiteralsGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	root := vscope.ResolveTargetRoot(ctx)
	cfg := vscope.ResolveVerifyConfig(ctx)
	patterns := cfg.Governance.QualityGates.ForbiddenLiterals
	if len(patterns) == 0 && !cfg.Governance.QualityGates.HasForbiddenLiteralsOverride {
		patterns = defaultForbiddenLiterals()
	}
	if len(patterns) == 0 {
		return spec.Pass("forbidden literal scanning disabled via empty configuration"), nil
	}
	cleanPatterns := make([]string, 0, len(patterns))
	for _, p := range patterns {
		if cleaned := strings.Trim(p, "\"'"); len(cleaned) > 0 {
			cleanPatterns = append(cleanPatterns, cleaned)
		}
	}
	var violations []string
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() || !isScannableSourceFile(path) {
			return nil
		}
		cur := sensorsummary.ScanFileForLiterals(root, path, cleanPatterns)
		cur = polygate.FilterRatchetedForbiddenLiterals(ctx, root, path, cleanPatterns, cur, sensorsummary.ScanFileForLiterals)
		violations = append(violations, cur...)
		return nil
	})
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "forbidden literals walk failed: %v", err)
	}
	return vscope.NewGateOutcome(
		spec,
		violations,
		"zero forbidden literals detected",
		"forbidden literal violation(s)",
		"remove hardcoded filesystem paths; resolve dynamically via config.LoadConfig() (Law 5)",
	), nil
}

func defaultForbiddenLiterals() []string {
	return []string{
		"/home/", "/Users/", "/var/home/",
	}
}

func isScannableSourceFile(path string) bool {
	return polygate.IsPolyglotTargetFile(path) && !strings.HasSuffix(path, "gates_governance.go")
}

const probeIDDeadCode = "dead_code"

// DeadCodeGate verifies reachable CLI commands, canonical gate registration, and package imports (Cell 2.1, Law 2).
type DeadCodeGate struct{}

// Name returns the canonical display name.
func (g *DeadCodeGate) Name() string { return "Dead-Code Reachability Gate (Law 2)" }

// Evaluate inspects CLI command registrations, gate registry parity, and internal package imports.
func (g *DeadCodeGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: probeIDDeadCode, Law: 2, Ring: RingSyntactic}
	if unexecuted := findUnexecutedRegisteredGates(); len(unexecuted) > 0 {
		return spec.Fail(fmt.Sprintf("detected %d registered gate(s) excluded from CanonicalGateOrder: %s", len(unexecuted), strings.Join(unexecuted, ", ")), "wire gate IDs into CanonicalGateOrder or remove phantom gate registrations"), nil
	}
	root := vscope.ResolveTargetRootOrDot(ctx)
	if orphanPkgs := findUnimportedInternalPackages(root); len(orphanPkgs) > 0 {
		return spec.Fail(fmt.Sprintf("detected %d unimported internal Go package(s): %s", len(orphanPkgs), strings.Join(orphanPkgs, ", ")), "remove orphan Go packages or import them into active substrate modules"), nil
	}
	if orphanMods := polygate.FindUnimportedPolyglotModules(ctx, root); len(orphanMods) > 0 {
		return spec.Fail(fmt.Sprintf("detected %d unimported internal polyglot module(s): %s", len(orphanMods), strings.Join(orphanMods, ", ")), "remove orphan polyglot modules or import them into active modules"), nil
	}
	cliDir := polygate.ResolveNomosInternalCLIDir(ctx, root)
	if cliDir == "" {
		return spec.Pass("no CLI directory detected; skipping reachability check"), nil
	}
	if unreachable := findUnreachableCommands(cliDir); len(unreachable) > 0 {
		return spec.Fail(fmt.Sprintf("detected %d unreachable command constructors: %s", len(unreachable), strings.Join(unreachable, ", ")), "wire command constructors into root command tree in root.go"), nil
	}
	return spec.Pass("all CLI command constructors, registered gates, and internal packages are reachable"), nil
}

func findUnexecutedRegisteredGates() []string {
	canonical := make(map[string]bool, len(CanonicalGateOrder))
	for _, id := range CanonicalGateOrder {
		canonical[id] = true
	}
	registryMu.RLock()
	defer registryMu.RUnlock()
	var unexecuted []string
	for id := range gateRegistry {
		if !canonical[id] {
			unexecuted = append(unexecuted, id)
		}
	}
	return unexecuted
}

func findUnimportedInternalPackages(root string) []string {
	subDir := filepath.Join(root, "substrate")
	srcDir := filepath.Join(subDir, "src")
	if _, err := os.Stat(srcDir); os.IsNotExist(err) {
		return nil
	}

	imported := collectAllImports(subDir)
	var orphans []string
	if wErr := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || !info.IsDir() {
			return nil
		}
		hasGo, hasTest := polygate.InspectPackageFiles(path)
		if !hasGo && !hasTest {
			return nil
		}
		rel, rErr := filepath.Rel(subDir, path)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if !imported[relSlash] {
			orphans = append(orphans, relSlash)
		}
		return nil
	}); wErr != nil {
		return orphans
	}
	return orphans
}

func collectAllImports(subDir string) map[string]bool {
	imported := make(map[string]bool)
	fset := token.NewFileSet()
	if wErr := filepath.Walk(subDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		node, pErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if pErr != nil {
			return nil
		}
		for _, imp := range node.Imports {
			val := strings.Trim(imp.Path.Value, `"`)
			if idx := strings.Index(val, "/substrate/"); idx >= 0 {
				imported[val[idx+len("/substrate/"):]] = true
			}
		}
		return nil
	}); wErr != nil {
		return imported
	}
	return imported
}

func findUnreachableCommands(cliDir string) []string {
	fset := token.NewFileSet()
	registered := collectRootRegisteredCommands(filepath.Join(cliDir, "root.go"), fset)
	if registered == nil {
		return nil
	}

	entries, rErr := os.ReadDir(cliDir)
	if rErr != nil {
		return nil
	}

	var unreachable []string
	for _, e := range entries {
		unreachable = append(unreachable, checkEntryUnreachable(cliDir, e, fset, registered)...)
	}
	return unreachable
}

func collectRootRegisteredCommands(rootFile string, fset *token.FileSet) map[string]bool {
	rootNode, err := parser.ParseFile(fset, rootFile, nil, 0)
	if err != nil {
		return nil
	}
	registered := make(map[string]bool)
	ast.Inspect(rootNode, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if ident, ok := call.Fun.(*ast.Ident); ok {
				registered[ident.Name] = true
			}
		}
		return true
	})
	return registered
}

func checkEntryUnreachable(cliDir string, e os.DirEntry, fset *token.FileSet, registered map[string]bool) []string {
	if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") || e.Name() == "root.go" {
		return nil
	}
	node, pErr := parser.ParseFile(fset, filepath.Join(cliDir, e.Name()), nil, 0)
	if pErr != nil {
		return nil
	}
	var unreachable []string
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && strings.HasPrefix(fn.Name.Name, "New") && strings.HasSuffix(fn.Name.Name, "Cmd") {
			if !registered[fn.Name.Name] {
				unreachable = append(unreachable, fn.Name.Name)
			}
		}
	}
	return unreachable
}

// ReviewReceiptGate verifies cryptographic proof or task review metadata before merge.
type ReviewReceiptGate struct{}

// Name returns the canonical display name of the review receipt gate.
func (g *ReviewReceiptGate) Name() string { return "Review Receipt Gate" }

// Evaluate asserts review readiness across lifecycle phases.
func (g *ReviewReceiptGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	phase := types.Phase(ctx.Phase)
	if phase == types.PhaseEdit || phase == types.PhasePlan || phase == types.PhaseIdle || ctx.Phase == "" {
		return spec.Pass(fmt.Sprintf("phase %s does not require pre-commit review receipts", ctx.Phase)), nil
	}
	if ctx.TaskID != "" && ctx.WorktreePath != "" && phase == types.PhaseSync {
		const dirScratchTmp = ".tmp"
		_, errRoot := os.Stat(filepath.Join(ctx.RepoRoot, dirScratchTmp, "walkthrough.md"))
		_, errTask := os.Stat(filepath.Join(ctx.WorktreePath, dirScratchTmp, "walkthrough.md"))
		if os.IsNotExist(errRoot) && os.IsNotExist(errTask) {
			return spec.Fail("missing required walkthrough receipt in .tmp/walkthrough.md for 2PC sync release", "generate release walkthrough before sync: nomos task sync -F <walkthrough-file>"), nil
		}
	}
	return spec.Pass(fmt.Sprintf("review receipts satisfied for phase %s", ctx.Phase)), nil
}
