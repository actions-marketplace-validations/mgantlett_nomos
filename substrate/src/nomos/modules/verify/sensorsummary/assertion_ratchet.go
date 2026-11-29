// Package sensorsummary implements diff-ratcheted test assertion weakening detection (Law 2 & Law 7).
// @intent nomos_intent_traceability_spec.md
package sensorsummary

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
)

type goTestMetrics struct {
	directAsserts int
	helperAsserts int
	logs          int
}

func (m goTestMetrics) totalAsserts() int {
	return m.directAsserts + m.helperAsserts
}

type polyglotTestMetrics struct {
	cases      int
	assertions int
	logs       int
}

var (
	polyTestCaseRe  = regexp.MustCompile(`(?m)(?:^\s*(?:def\s+test_|#\[test\])|\b(?:it|test)\s*\()`)
	polyAssertRe    = regexp.MustCompile(`\b(?:expect\s*\(|assert(?:Equal|NotEqual|Raises|True|False|In|Is|AlmostEqual)?\b|assert_(?:eq|ne)!\s*\(|assert!\s*\(|pytest\.raises\b|rejects\b|toThrow\b|toEqual\b|toBe\b)`)
	polyLogCallRe   = regexp.MustCompile(`\b(?:console\.log\s*\(|print\s*\(|println!\s*\()`)
	goHelperPrefixes = []string{"assert", "require", "expect", "verify", "check", "must"}
)

// ScanAssertionWeakening compares a modified pre-existing test suite against its baseline
// and rejects assertion stripping, Fatal-to-Log downgrades, assertion erosion, or test deletion.
// @intent nomos_intent_traceability_spec.md #AntiShimDTO
func ScanAssertionWeakening(relPath string, baseSrc, curSrc []byte) []string {
	if len(baseSrc) == 0 || len(curSrc) == 0 || bytes.Equal(baseSrc, curSrc) {
		return nil
	}
	if !isAssertionRatchetTarget(relPath) {
		return nil
	}
	slash := filepath.ToSlash(relPath)
	if strings.HasSuffix(strings.ToLower(slash), ".go") {
		return scanGoAssertionWeakening(slash, baseSrc, curSrc)
	}
	return scanPolyglotAssertionWeakening(slash, baseSrc, curSrc)
}

func isAssertionRatchetTarget(relPath string) bool {
	base := filepath.Base(relPath)
	if !impact.IsVerificationSuiteFile(base) {
		return false
	}
	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	case ".go", ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rs":
		return true
	default:
		return false
	}
}

func scanGoAssertionWeakening(relPath string, baseSrc, curSrc []byte) []string {
	baseMap, okBase := parseGoTestMetrics(baseSrc)
	curMap, okCur := parseGoTestMetrics(curSrc)
	if !okBase || !okCur || len(baseMap) == 0 {
		return nil
	}
	names := make([]string, 0, len(baseMap))
	for name := range baseMap {
		names = append(names, name)
	}
	sort.Strings(names)

	var violations []string
	for _, name := range names {
		baseM := baseMap[name]
		curM, exists := curMap[name]
		if !exists {
			continue
		}
		if v := evaluateGoTestFuncDelta(relPath, name, baseM, curM); v != "" {
			violations = append(violations, v)
		}
	}
	baseTotal := sumGoTotalAsserts(baseMap)
	curTotal := sumGoTotalAsserts(curMap)
	if len(curMap) < len(baseMap) && curTotal < baseTotal {
		violations = append(violations, fmt.Sprintf(
			"%s: test_case_deleted (test funcs %d->%d, assertions %d->%d)",
			relPath, len(baseMap), len(curMap), baseTotal, curTotal,
		))
	}
	return violations
}

func evaluateGoTestFuncDelta(relPath, name string, baseM, curM goTestMetrics) string {
	baseTot, curTot := baseM.totalAsserts(), curM.totalAsserts()
	if baseTot > 0 && curTot == 0 {
		return fmt.Sprintf("%s: assertion_stripped (%s: %d->0 assertions)", relPath, name, baseTot)
	}
	if curTot < baseTot && curM.logs > baseM.logs {
		return fmt.Sprintf("%s: fatal_to_log_downgrade (%s: assertions %d->%d, logs %d->%d)",
			relPath, name, baseTot, curTot, baseM.logs, curM.logs)
	}
	if curTot < baseTot && curM.helperAsserts <= baseM.helperAsserts {
		return fmt.Sprintf("%s: assertion_erosion (%s: %d->%d assertions)", relPath, name, baseTot, curTot)
	}
	return ""
}

func parseGoTestMetrics(src []byte) (map[string]goTestMetrics, bool) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "suite_test.go", src, 0)
	if err != nil || node == nil {
		return nil, false
	}
	out := make(map[string]goTestMetrics)
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name == nil || fn.Body == nil {
			continue
		}
		name := fn.Name.Name
		if !strings.HasPrefix(name, "Test") || name == "TestMain" {
			continue
		}
		out[name] = inspectGoTestBody(fn.Body)
	}
	return out, true
}

func inspectGoTestBody(body *ast.BlockStmt) goTestMetrics {
	var m goTestMetrics
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		classifyGoCall(call, &m)
		return true
	})
	return m
}

func classifyGoCall(call *ast.CallExpr, m *goTestMetrics) {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if fun.Name == "panic" {
			m.directAsserts++
		} else if isGoAssertHelperName(fun.Name) {
			m.helperAsserts++
		}
	case *ast.SelectorExpr:
		if fun.Sel == nil {
			return
		}
		classifyGoSelectorCall(fun, m)
	}
}

func classifyGoSelectorCall(sel *ast.SelectorExpr, m *goTestMetrics) {
	method := sel.Sel.Name
	switch method {
	case "Fatal", "Fatalf", "FatalNow", "Error", "Errorf", "Fail", "FailNow":
		m.directAsserts++
		return
	case "Log", "Logf":
		m.logs++
		return
	}
	if ident, ok := sel.X.(*ast.Ident); ok {
		lowRecv := strings.ToLower(ident.Name)
		if lowRecv == "assert" || lowRecv == "require" {
			m.directAsserts++
			return
		}
	}
	if isGoAssertHelperName(method) {
		m.helperAsserts++
	}
}

func isGoAssertHelperName(name string) bool {
	low := strings.ToLower(name)
	for _, prefix := range goHelperPrefixes {
		if strings.HasPrefix(low, prefix) {
			return true
		}
	}
	return false
}

func sumGoTotalAsserts(metrics map[string]goTestMetrics) int {
	total := 0
	for _, m := range metrics {
		total += m.totalAsserts()
	}
	return total
}

func scanPolyglotAssertionWeakening(relPath string, baseSrc, curSrc []byte) []string {
	baseM := countPolyglotTestMetrics(baseSrc)
	curM := countPolyglotTestMetrics(curSrc)
	var violations []string
	if baseM.assertions > 0 && curM.assertions == 0 {
		violations = append(violations, fmt.Sprintf("%s: assertion_stripped (%d->0 assertions)", relPath, baseM.assertions))
	} else if curM.assertions < baseM.assertions && curM.logs > baseM.logs {
		violations = append(violations, fmt.Sprintf("%s: fatal_to_log_downgrade (assertions %d->%d, logs %d->%d)",
			relPath, baseM.assertions, curM.assertions, baseM.logs, curM.logs))
	}
	if curM.cases < baseM.cases && curM.assertions < baseM.assertions {
		violations = append(violations, fmt.Sprintf("%s: test_case_deleted (cases %d->%d, assertions %d->%d)",
			relPath, baseM.cases, curM.cases, baseM.assertions, curM.assertions))
	}
	return violations
}

func countPolyglotTestMetrics(src []byte) polyglotTestMetrics {
	var codeLines []string
	for _, line := range strings.Split(string(src), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "#[test]") {
			continue
		}
		codeLines = append(codeLines, line)
	}
	cleaned := strings.Join(codeLines, "\n")
	return polyglotTestMetrics{
		cases:      len(polyTestCaseRe.FindAllString(cleaned, -1)),
		assertions: len(polyAssertRe.FindAllString(cleaned, -1)),
		logs:       len(polyLogCallRe.FindAllString(cleaned, -1)),
	}
}
