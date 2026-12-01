package polygate

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	minProdLOCForBreadthGate = 100
	minPolyglotTestCases     = 8
	minPolyglotAssertions    = 8
	maxTestComplexity        = 25
)

var (
	rigorTestCaseRe  = regexp.MustCompile(`(?:\bdef\s+test_[A-Za-z0-9_]*|\.subTest\s*\(|\b(?:it|test)\s*\(|^\s*it\s+['"]|#\[test\]|\bfunc\s+Test[A-Za-z0-9_]*|t\.Run\s*\()`)
	rigorAssertRe    = regexp.MustCompile(`(?:\bself\.assert[A-Za-z_]*\s*\(|\bassert\s+|\bpytest\.raises\s*\(|\bassertRaises\s*\(|\bexpect\s*\(|\bassert[._][A-Za-z_]*|\bassert(?:_eq|_ne)?!\s*\(|\btoThrow\b|\brejects\.|\bassert_raises\b)`)
	rigorFixtureDirs = map[string]bool{
		"testdata": true, "fixtures": true, "examples": true, "samples": true, "files": true, "assets": true,
	}
	rigorImplExts = map[string]bool{
		astdebt.ExtPy: true, astdebt.ExtRB: true, astdebt.ExtRake: true, astdebt.ExtRS: true,
		astdebt.ExtTS: true, astdebt.ExtTSX: true, astdebt.ExtJS: true, astdebt.ExtJSX: true,
		astdebt.ExtMJS: true, astdebt.ExtCJS: true,
	}
)

// IsPolyglotTargetFile reports whether path is a non-test supported source file across all 11 languages.
func IsPolyglotTargetFile(path string) bool {
	if !vscope.IsSupportedPolyglotSourceFile(path) || vscope.IsExcludedPolyglotDir(filepath.ToSlash(path)) {
		return false
	}
	if strings.EqualFold(filepath.Ext(path), astdebt.ExtSvelte) {
		return true
	}
	return !workspace.IsTypeDeclarationFile(path) && !workspace.IsTestFileName(path) && !vscope.IsRubyTestFile(path) && !vscope.IsNativeTestFile(path)
}

// ResolveThresholds merges statutory DefaultThresholds with active nomos.yaml overrides.
func ResolveThresholds(ctx *vscope.VerifyContext) astdebt.Thresholds {
	out := astdebt.DefaultThresholds()
	out.MaxMagicStringDuplication = 10
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil {
		return out
	}
	ct := cfg.Governance.QualityGates.Thresholds
	dsts := []*int{&out.MaxFileLOC, &out.MaxFuncLOC, &out.MaxComplexity, &out.MaxCDS, &out.MinCloneLines, &out.MaxFuncParams, &out.MaxMagicStringDuplication, &out.MaxPackageFiles, &out.MaxPackageLOC}
	vals := []int{ct.MaxFileLOC, ct.MaxFuncLOC, ct.MaxCyclomaticComplexity, ct.MaxCognitiveDebtScore, ct.MinCloneLines, ct.MaxFuncParams, ct.MaxMagicStringDuplication, ct.MaxPackageFiles, ct.MaxPackageLOC}
	for i, v := range vals {
		if v > 0 {
			*dsts[i] = v
		}
	}
	if ct.MinCommentDensityPct >= 0 {
		out.MinDocstringDensity = ct.MinCommentDensityPct
	}
	if ct.MinTestCoveragePct >= 0 {
		out.MinCoverage = float64(ct.MinTestCoveragePct)
	}
	return out
}

// CollectFunctionMetrics extracts Go function LOC and cyclomatic complexity from a parsed AST file.
func CollectFunctionMetrics(node *ast.File, fset *token.FileSet, relPath string, out *[]astdebt.FunctionMetric) {
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			start, end := fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line
			*out = append(*out, astdebt.FunctionMetric{
				File: relPath, Line: start, Name: fn.Name.Name,
				Complexity: astdebt.CalculateCyclomaticComplexity(fn), LOC: end - start + 1,
			})
		}
	}
}

// CollectPolyglotComplexity reads path and extracts Tree-sitter function metrics.
func CollectPolyglotComplexity(path, rel string, out *[]astdebt.FunctionMetric) {
	if content, err := os.ReadFile(path); err == nil {
		CollectPolyglotComplexityFromBytes(path, rel, content, out)
	}
}

// CollectPolyglotComplexityFromBytes extracts Tree-sitter function metrics from in-memory source bytes.
func CollectPolyglotComplexityFromBytes(path, rel string, content []byte, out *[]astdebt.FunctionMetric) {
	if engine, err := polyast.GetDefaultEngine(); err == nil {
		if rep, pErr := engine.ParseAndEvaluate(context.Background(), path, content); pErr == nil && rep != nil {
			for _, fn := range rep.Functions {
				*out = append(*out, astdebt.FunctionMetric{File: rel, Line: fn.Line, Name: fn.Name, Complexity: fn.Complexity, LOC: fn.LOC})
			}
		}
	}
}

// EvaluateTestComplexityViolations enforces cyclomatic complexity ceilings on test functions.
func EvaluateTestComplexityViolations(ctx *vscope.VerifyContext, root string) []string {
	var testFuncs []astdebt.FunctionMetric
	fset := token.NewFileSet()
	if vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, err error) error {
		collectSingleTestFileMetrics(root, path, info, err, fset, &testFuncs)
		return nil
	}) != nil {
		return nil
	}
	ratchetActive := vscope.IsBrownfieldRatchetActive(ctx)
	baseCache := make(map[string]map[string]astdebt.FunctionMetric)
	var out []string
	for _, fn := range testFuncs {
		if fn.Complexity <= maxTestComplexity {
			continue
		}
		if ratchetActive {
			if adj, keep := adjustFuncAgainstBaseline(ctx, root, fn, maxTestComplexity, fn.LOC+1, baseCache); !keep || adj.Complexity <= maxTestComplexity {
				continue
			}
		}
		out = append(out, fmt.Sprintf("%s:%d test function %s cyclomatic complexity %d exceeds max %d (decompose into modular table-driven subtests)",
			filepath.ToSlash(fn.File), fn.Line, fn.Name, fn.Complexity, maxTestComplexity))
	}
	return out
}

func collectSingleTestFileMetrics(root, path string, info os.FileInfo, err error, fset *token.FileSet, dst *[]astdebt.FunctionMetric) {
	if err != nil || info == nil || info.IsDir() || vscope.IsExcludedPolyglotDir(filepath.ToSlash(path)) {
		return
	}
	rel := RelativeOrFullPath(root, path)
	if !isPolyglotTestFilePath(rel) {
		return
	}
	if strings.HasSuffix(path, astdebt.ExtGo) {
		if node, pErr := parser.ParseFile(fset, path, nil, 0); pErr == nil {
			CollectFunctionMetrics(node, fset, rel, dst)
		}
		return
	}
	CollectPolyglotComplexity(path, rel, dst)
}

func hasZeroBaselineTrackedTests(root string) bool {
	if strings.TrimSpace(root) == "" || !vscope.HasGitMetadata(root) {
		return true
	}
	out, err := workspace.RunSafeGit(root, "ls-files")
	if err != nil {
		return true
	}
	for _, rel := range NonEmptyLines(string(out)) {
		if isPolyglotTestFilePath(rel) {
			return false
		}
	}
	return true
}

// ResolveTDDRemedy returns a context-appropriate TDD remediation guidance message for root.
func ResolveTDDRemedy(root string) string {
	if hasZeroBaselineTrackedTests(root) {
		return "keep deliverables clean by authoring tests under .tmp/tests/ (.tmp/tests/test_<module>.py, .tmp/tests/<module>.test.ts, .tmp/tests/<module>_test.rb, *_test.go, #[cfg(test)])"
	}
	return "author table-driven unit tests (*_test.go, stdlib unittest.TestCase in .tmp/tests/test_*.py or tests/ [or pytest when installed], *.test.ts, *_test.rb, #[cfg(test)], *Test.java, *Tests.cs)"
}

func resolvePolyglotCoverageRemedy(root string, threshold float64) string {
	loc := ""
	if hasZeroBaselineTrackedTests(root) {
		loc = " in .tmp/tests/"
	}
	return fmt.Sprintf("author additional unit tests%s to raise statement coverage to >= %.1f%%", loc, threshold)
}

func evaluatePolyglotTestRigor(ctx *vscope.VerifyContext, root, source string) *vscope.GateResult {
	if source == "" || source == "Python(diff-scoped skip)" || source == "LCOV" || source == "SimpleCov" {
		return nil
	}
	if !hasZeroBaselineTrackedTests(root) && (ctx == nil || !ctx.Strict) {
		return nil
	}
	_, prodLOC := collectRigorImplFilesAndLOC(ctx, root)
	if prodLOC < minProdLOCForBreadthGate {
		return nil
	}
	cases, asserts := countPolyglotTestsAndAssertions(collectWorkspaceAndScratchTests(root))
	if cases < minPolyglotTestCases || asserts < minPolyglotAssertions {
		return coverageGateResult("Statement Coverage Invariant (Law 2)", false,
			fmt.Sprintf("shallow polyglot test breadth for %d production LOC (%d test case(s), %d assertion(s)); minimum %d test cases and %d assertions required", prodLOC, cases, asserts, minPolyglotTestCases, minPolyglotAssertions),
			"add >= 8 distinct test cases in .tmp/tests/ covering exact boundary inclusivity (<= vs <), multi-item/multi-trigger sequences, wildcard globs, and invalid inputs")
	}
	return nil
}

func isSkippedRigorDir(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(name, ".") || workspace.IsIgnoredScanDir(name) || workspace.IsDefaultIntermediateDir(name) ||
		workspace.IsTestDirName(lower) || rigorFixtureDirs[lower]
}

func isRigorImplRel(slash string) bool {
	if !rigorImplExts[strings.ToLower(filepath.Ext(slash))] || isPolyglotTestFilePath(slash) {
		return false
	}
	for _, part := range strings.Split(slash, "/") {
		if part != "" && part != "." && isSkippedRigorDir(part) {
			return false
		}
	}
	return true
}

func collectRigorImplFilesAndLOC(ctx *vscope.VerifyContext, root string) ([]string, int) {
	if scoped := collectScopedRigorImplFiles(ctx, root); len(scoped) > 0 {
		return scoped, sumNonEmptyCodeLOC(scoped)
	}
	var files []string
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d == nil {
			return nil
		}
		if d.IsDir() && path != root && isSkippedRigorDir(d.Name()) {
			return filepath.SkipDir
		}
		if !d.IsDir() && len(files) < 64 && isRigorImplRel(d.Name()) {
			files = append(files, path)
		}
		return nil
	})
	if walkErr != nil && len(files) == 0 {
		return nil, 0
	}
	sort.Strings(files)
	return files, sumNonEmptyCodeLOC(files)
}

func collectScopedRigorImplFiles(ctx *vscope.VerifyContext, root string) []string {
	if !vscope.HasGitMetadata(root) {
		return nil
	}
	var scoped []string
	for _, rel := range vscope.GetModifiedFilesInScope(ctx, root) {
		if slash := filepath.ToSlash(filepath.Clean(rel)); isRigorImplRel(slash) {
			if abs := filepath.Join(root, filepath.FromSlash(slash)); vscope.FileExists(abs) {
				scoped = append(scoped, abs)
			}
		}
	}
	sort.Strings(scoped)
	return scoped
}

func sumNonEmptyCodeLOC(absFiles []string) int {
	total := 0
	for _, abs := range absFiles {
		if data, err := os.ReadFile(abs); err == nil {
			for _, t := range NonEmptyLines(string(data)) {
				if !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "//") {
					total++
				}
			}
		}
	}
	return total
}

func collectWorkspaceAndScratchTests(root string) []string {
	var tests []string
	for _, sub := range []string{filepath.Join(".tmp", "tests"), filepath.Join(".tmp", "test"), "tests", "test"} {
		walkWorkspaceMatch(filepath.Join(root, sub), func(path string, d fs.DirEntry) bool {
			if isPolyglotTestFilePath(d.Name()) {
				tests = append(tests, path)
			}
			return len(tests) >= 64
		})
	}
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			if !e.IsDir() && isPolyglotTestFilePath(e.Name()) && len(tests) < 64 {
				tests = append(tests, filepath.Join(root, e.Name()))
			}
		}
	}
	return tests
}

func countPolyglotTestsAndAssertions(absFiles []string) (int, int) {
	cases, asserts := 0, 0
	for _, abs := range absFiles {
		if raw, err := os.ReadFile(abs); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				cases += len(rigorTestCaseRe.FindAllStringIndex(line, -1))
				asserts += len(rigorAssertRe.FindAllStringIndex(line, -1))
			}
		}
	}
	return cases, asserts
}

// EvaluateCoverageViolations checks if test coverage meets minimum threshold.
func EvaluateCoverageViolations(coverage, minCoverage float64) []string {
	if coverage < minCoverage {
		return []string{fmt.Sprintf("coverage %.1f%% failed test execution or is below threshold %.1f%%", coverage, minCoverage)}
	}
	return nil
}

// EvaluateCDSViolations checks if files exceed maximum cognitive debt.
func EvaluateCDSViolations(files []astdebt.FileMetric, maxCDS int) []string {
	var violations []string
	for _, f := range files {
		if f.CDS > maxCDS {
			violations = append(violations, fmt.Sprintf("%s has cognitive debt %d (exceeds max %d)", f.Name, f.CDS, maxCDS))
		}
	}
	return violations
}

// EvaluateDocstringViolations checks docstring density threshold.
func EvaluateDocstringViolations(density, minDensity, documented, total int, missing []string) []string {
	if density >= minDensity {
		return nil
	}
	if len(missing) > 0 {
		return []string{fmt.Sprintf("docstring density is %d%% (%d/%d), minimum required is %d%%\nMissing:\n    - %s", density, documented, total, minDensity, strings.Join(missing, "\n    - "))}
	}
	return []string{fmt.Sprintf("docstring density is %d%% (%d/%d), minimum required is %d%%", density, documented, total, minDensity)}
}

// EvaluateComplexityViolations checks cyclomatic complexity and function LOC.
func EvaluateComplexityViolations(funcs []astdebt.FunctionMetric, maxComplexity, maxFuncLOC int) []string {
	var violations []string
	for _, fn := range funcs {
		if fn.Complexity > maxComplexity {
			violations = append(violations, fmt.Sprintf("%s:%d (%s) cyclomatic complexity %d exceeds max %d", fn.File, fn.Line, fn.Name, fn.Complexity, maxComplexity))
		}
		if fn.LOC > maxFuncLOC {
			violations = append(violations, fmt.Sprintf("%s:%d (%s) LOC %d exceeds max %d", fn.File, fn.Line, fn.Name, fn.LOC, maxFuncLOC))
		}
	}
	return violations
}

// EvaluateFileLOCViolations checks file LOC limits.
func EvaluateFileLOCViolations(files []astdebt.FileMetric, maxFileLOC int) []string {
	var violations []string
	for _, f := range files {
		if f.LOC > maxFileLOC {
			violations = append(violations, fmt.Sprintf("%s has %d LOC (exceeds max %d)", f.Name, f.LOC, maxFileLOC))
		}
	}
	return violations
}

// EvaluateZeroFilesystemAliasViolations reports any detected symlink paths.
func EvaluateZeroFilesystemAliasViolations(symlinks []string) []string {
	if len(symlinks) > 0 {
		return []string{fmt.Sprintf("detected %d filesystem symlink(s); symlinks are strictly prohibited under Law 6: %s", len(symlinks), strings.Join(symlinks, "; "))}
	}
	return nil
}
