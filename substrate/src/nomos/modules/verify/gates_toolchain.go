package verify

import (
	"fmt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

// UncheckedErrorsGate verifies that error return values are checked.
type UncheckedErrorsGate struct{}

// Name returns the canonical display name.
func (g *UncheckedErrorsGate) Name() string { return "Unchecked Error Hygiene Invariant" }

// Evaluate checks target source files for discarded error return values.
func (g *UncheckedErrorsGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	root := vscope.ResolveTargetRoot(ctx)
	var violations []string

	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() || !polygate.IsPolyglotTargetFile(path) {
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			violations = append(violations, evaluatePolyglotUncheckedFile(ctx, root, path)...)
			return nil
		}
		fset, node, pErr := vscope.MemoizedParseGoFile(ctx, path, parser.ParseComments)
		if pErr != nil || node == nil {
			return nil
		}
		rel, rErr := filepath.Rel(root, path)
		if rErr != nil {
			rel = path
		}
		var fileViolations []string
		sensorsummary.CheckGoUncheckedErrorsInFile(node, fset, rel, &fileViolations)
		violations = append(violations, polygate.FilterNetNewLineViolations(ctx, root, path, fileViolations, func(baseBytes []byte) []string {
			baseFset := token.NewFileSet()
			baseNode, bErr := parser.ParseFile(baseFset, path, baseBytes, parser.ParseComments)
			if bErr != nil {
				return nil
			}
			var baseV []string
			sensorsummary.CheckGoUncheckedErrorsInFile(baseNode, baseFset, rel, &baseV)
			return baseV
		})...)
		return nil
	})
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "unchecked error walk failed: %v", err)
	}
	return vscope.NewGateOutcome(
		vscope.GateIdentity{Name: g.Name()},
		violations,
		"zero unchecked error suppressions detected",
		"unchecked error discard(s)",
		"handle errors explicitly instead of discarding with blank identifier `_` (Law 7)",
	), nil
}

func evaluatePolyglotUncheckedFile(ctx *vscope.VerifyContext, root, path string) []string {
	ext := polyast.ResolveTargetExt(path)
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	rel, rErr := filepath.Rel(root, path)
	if rErr != nil {
		rel = path
	}
	rel = filepath.ToSlash(rel)
	cur := astdebt.CheckPolyglotUncheckedErrors(ext, rel, raw)
	return polygate.FilterNetNewLineViolations(ctx, root, path, cur, func(baseBytes []byte) []string {
		return astdebt.CheckPolyglotUncheckedErrors(ext, rel, baseBytes)
	})
}

// GoToolchainGate asserts clean compilation under the standard Go toolchain.
type GoToolchainGate struct{}

// Name returns the canonical display name.
func (g *GoToolchainGate) Name() string { return "Go Toolchain Gate" }

// Evaluate executes Go and polyglot syntax and test toolchains.
func (g *GoToolchainGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	if os.Getenv(polygate.EnvInToolchainGate) == "1" {
		return spec.Pass("re-entrant toolchain execution bypassed"), nil
	}
	root := vscope.ResolveTargetRoot(ctx)
	targetDir := resolveGoTargetDir(root)
	var stacks []string
	var rec *polygate.ToolchainSuiteReceipt
	if targetDir != "" {
		rec = polygate.EvaluateSharedGoSuite(ctx, root, targetDir)
		if !rec.GoPassed {
			return spec.Fail(fmt.Sprintf("Go compilation/test failed: %s", polygate.TruncateToolchainOutput(rec.GoOutput)), "resolve Go compiler and test errors (GOWORK=off go test ./...)"), nil
		}
		stacks = append(stacks, formatGoToolchainStackLabel(rec))
	}
	polyStacks, polyFail := evaluateOrReusePolyglotToolchains(ctx, root, rec)
	if polyFail != nil {
		return polyFail, nil
	}
	stacks = append(stacks, polyStacks...)
	if corpusLabel, corpusFail := polygate.EvaluateCorpusOracle(g.Name(), ctx, root); corpusFail != nil {
		return corpusFail, nil
	} else if corpusLabel != "" {
		stacks = append(stacks, corpusLabel)
	}
	if benchLabel, benchFail := polygate.EvaluateBenchmarkRatchet(g.Name(), ctx, root); benchFail != nil {
		return benchFail, nil
	} else if benchLabel != "" {
		stacks = append(stacks, benchLabel)
	}
	if len(stacks) == 0 {
		return spec.Pass("no Go or polyglot toolchain module detected in scope"), nil
	}
	return spec.Pass(fmt.Sprintf("verified toolchains: %s", strings.Join(stacks, ", "))), nil
}

func evaluateOrReusePolyglotToolchains(ctx *vscope.VerifyContext, root string, rec *polygate.ToolchainSuiteReceipt) ([]string, *vscope.GateResult) {
	if rec != nil && rec.CacheHit && rec.PolyglotVerified && polygate.CanUseToolchainReceiptCache(ctx) {
		return rec.PolyglotStacks, nil
	}
	polyStacks, polyFail := polygate.EvaluatePolyglotToolchains(ctx, root)
	if polyFail != nil {
		return nil, polyFail
	}
	if rec != nil && rec.GoPassed && !rec.GoSkippedNonGo && rec.SnapshotSHA256 != "" {
		rec.PolyglotVerified = true
		rec.PolyglotStacks = polyStacks
		polygate.TrySaveDiskReceipt(ctx, rec.SnapshotSHA256, rec)
	}
	return polyStacks, nil
}

func formatGoToolchainStackLabel(rec *polygate.ToolchainSuiteReceipt) string {
	if rec != nil && rec.GoSkippedNonGo {
		return "Go(diff-scoped skip)"
	}
	if rec != nil && rec.CacheHit {
		return "Go(receipt cache)"
	}
	return "Go(go test -cover)"
}

func resolveGoTargetDir(root string) string {
	subDir := filepath.Join(root, "substrate")
	if fi, err := os.Stat(filepath.Join(subDir, "go.mod")); err == nil && !fi.IsDir() {
		return subDir
	}
	if fi, err := os.Stat(filepath.Join(root, "go.mod")); err == nil && !fi.IsDir() {
		return root
	}
	return ""
}

// DefaultXrayMagicStringThreshold matches MagicStringDuplicationGate's statutory ceiling (Cell 5.1, Law 5).
const DefaultXrayMagicStringThreshold = 10

// CountFileUncheckedErrors counts swallowed or discarded error results in a single non-test source file (@intent polyglot_ast_gate_spec.md #XrayReport).
func CountFileUncheckedErrors(relSlash string, data []byte) int {
	if len(data) == 0 {
		return 0
	}
	if strings.HasSuffix(relSlash, astdebt.ExtGo) {
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, relSlash, data, parser.ParseComments)
		if err != nil || node == nil {
			return 0
		}
		var violations []string
		sensorsummary.CheckGoUncheckedErrorsInFile(node, fset, relSlash, &violations)
		return len(violations)
	}
	return len(astdebt.CheckPolyglotUncheckedErrors(strings.ToLower(filepath.Ext(relSlash)), relSlash, data))
}

// SplitFileSecretAndPathLeaks returns separate counts of credential secret tokens and hardcoded host-path literals in a single source file (@intent polyglot_ast_gate_spec.md #XrayReport).
func SplitFileSecretAndPathLeaks(relSlash string, data []byte) (int, int) {
	if len(data) == 0 {
		return 0, 0
	}
	secretTokens := 0
	if !sensorsummary.IsIgnoredSecretFile(relSlash) && impact.MatchSecretTokenLabel(string(data)) != "" {
		secretTokens = 1
	}
	pathLeaks := 0
	if !strings.HasSuffix(relSlash, "gates_governance.go") {
		pathLeaks = len(sensorsummary.ScanBytesForLiterals(relSlash, data, defaultForbiddenLiterals()))
	}
	return secretTokens, pathLeaks
}

// CountFileSecretAndPathLeaks counts hardcoded secret tokens and workstation path literals in a single source file (@intent polyglot_ast_gate_spec.md #XrayReport).
func CountFileSecretAndPathLeaks(relSlash string, data []byte) int {
	secretTokens, pathLeaks := SplitFileSecretAndPathLeaks(relSlash, data)
	return secretTokens + pathLeaks
}

// CountCorpusMagicStringGroups counts package-scoped repeated string literal clusters exceeding maxDup (@intent polyglot_ast_gate_spec.md #XrayReport).
func CountCorpusMagicStringGroups(sources map[string][]byte, maxDup int) int {
	if len(sources) == 0 {
		return 0
	}
	if maxDup <= 0 {
		maxDup = DefaultXrayMagicStringThreshold
	}
	dirFiles, dirs := groupCorpusFilesByDir(sources)
	workers := min(max(runtime.GOMAXPROCS(0), 1), max(len(dirs), 1))
	var total atomic.Int64
	var cursor atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			fset := token.NewFileSet()
			for {
				i := int(cursor.Add(1) - 1)
				if i >= len(dirs) {
					return
				}
				total.Add(int64(countSingleDirMagicClusters(fset, dirFiles[dirs[i]], sources, maxDup)))
			}
		}()
	}
	wg.Wait()
	return int(total.Load())
}

func groupCorpusFilesByDir(sources map[string][]byte) (map[string][]string, []string) {
	byDir := make(map[string][]string)
	for rel := range sources {
		dirKey := filepath.ToSlash(filepath.Dir(rel))
		byDir[dirKey] = append(byDir[dirKey], rel)
	}
	dirs := make([]string, 0, len(byDir))
	for dirKey, list := range byDir {
		sort.Strings(list)
		byDir[dirKey] = list
		dirs = append(dirs, dirKey)
	}
	sort.Strings(dirs)
	return byDir, dirs
}

func countSingleDirMagicClusters(fset *token.FileSet, files []string, sources map[string][]byte, maxDup int) int {
	pkgMaps := make(map[string]map[string]int)
	for _, rel := range files {
		if strings.HasSuffix(rel, astdebt.ExtGo) {
			collectGoStringLiteralsFromSrc(fset, rel, sources[rel], pkgMaps)
		} else {
			collectPolyglotStringLiteralsFromBytes(rel, sources[rel], pkgMaps)
		}
	}
	groups := 0
	for _, pkgMap := range pkgMaps {
		for _, cnt := range pkgMap {
			if cnt > maxDup {
				groups++
			}
		}
	}
	return groups
}
