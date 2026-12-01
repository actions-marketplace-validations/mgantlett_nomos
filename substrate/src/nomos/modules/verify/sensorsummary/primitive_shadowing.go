// Package sensorsummary detects non-core re-implementations of core/capbac POSIX shell lexing primitives.
// @intent polyglot_ast_gate_spec.md
package sensorsummary

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// PrimitiveShadowFinding records a non-core Go file that re-implements core/capbac shell quote/operator lexing.
type PrimitiveShadowFinding struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Symbol string `json:"symbol"`
}

type fileShellLexMarkers struct {
	hasLoop       bool
	hasSingleQ    bool
	hasDoubleQ    bool
	hasBackslash  bool
	hasBracket    bool
	chainOpCount  int
	redirOpCount  int
	firstQuotePos token.Pos
	firstQuoteFn  string
}

// ScanCorePrimitiveShadowing scans non-test Go sources outside core/ and pure-leaf packages
// for byte-level POSIX shell quote and separator state loops (@intent polyglot_ast_gate_spec.md).
func ScanCorePrimitiveShadowing(nonTestSources map[string][]byte) []PrimitiveShadowFinding {
	files := sortedShadowCandidatePaths(nonTestSources)
	var findings []PrimitiveShadowFinding
	for _, rel := range files {
		if f, ok := inspectFileShellShadowing(rel, nonTestSources[rel]); ok {
			findings = append(findings, f)
		}
	}
	return findings
}

// EvaluateCorePrimitiveShadowingGate evaluates ScanCorePrimitiveShadowing over MemoizedCorpusSourceMap with brownfield diff ratcheting.
func EvaluateCorePrimitiveShadowingGate(ctx *vscope.VerifyContext, repoRoot, targetDir string) ([]string, error) {
	sources, err := vscope.MemoizedCorpusSourceMap(ctx, targetDir)
	if err != nil {
		return nil, err
	}
	findings := ScanCorePrimitiveShadowing(sources)
	if len(findings) == 0 {
		return nil, nil
	}
	ratchetScope := resolveTaxonomyRatchetScope(ctx, repoRoot, targetDir)
	var violations []string
	for _, f := range findings {
		if len(ratchetScope) > 0 && !ratchetScope[filepath.ToSlash(f.File)] {
			continue
		}
		violations = append(violations, fmt.Sprintf(
			"%s:%d (%s): core_primitive_shadowing (byte-level POSIX shell quote/operator loop outside core/capbac)",
			f.File, f.Line, f.Symbol,
		))
	}
	return violations, nil
}

func sortedShadowCandidatePaths(nonTestSources map[string][]byte) []string {
	out := make([]string, 0, len(nonTestSources))
	for rel := range nonTestSources {
		slash := filepath.ToSlash(rel)
		if !strings.HasSuffix(slash, ".go") || workspace.IsPolyglotTestPath(slash) || isExemptCoreOrPureLeafPath(slash) {
			continue
		}
		out = append(out, slash)
	}
	sort.Strings(out)
	return out
}

func isExemptCoreOrPureLeafPath(slash string) bool {
	if strings.HasPrefix(slash, "core/") || strings.Contains(slash, "/core/") {
		return true
	}
	if strings.Contains(slash, "/verify/polyast/") || strings.Contains(slash, "/modules/ncte/") {
		return true
	}
	return strings.Contains(slash, "/testdata/")
}

func inspectFileShellShadowing(relSlash string, src []byte) (PrimitiveShadowFinding, bool) {
	if isSourceCommentScannerFile(src) {
		return PrimitiveShadowFinding{}, false
	}
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, relSlash, src, 0)
	if err != nil {
		return PrimitiveShadowFinding{}, false
	}
	var m fileShellLexMarkers
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		scanFuncForShellLexMarkers(fn, &m)
	}
	if !hasShadowedShellLexPattern(m) {
		return PrimitiveShadowFinding{}, false
	}
	line := fset.Position(m.firstQuotePos).Line
	return PrimitiveShadowFinding{File: relSlash, Line: line, Symbol: m.firstQuoteFn}, true
}

func hasShadowedShellLexPattern(m fileShellLexMarkers) bool {
	if !m.hasLoop || !m.hasSingleQ || !m.hasDoubleQ {
		return false
	}
	if m.chainOpCount > 0 {
		return m.hasBackslash || m.chainOpCount >= 2
	}
	return m.redirOpCount > 0 && m.hasBackslash && !m.hasBracket
}

func isSourceCommentScannerFile(src []byte) bool {
	text := string(src)
	return strings.Contains(text, `"/*"`) && strings.Contains(text, `"*/"`)
}

func scanFuncForShellLexMarkers(fn *ast.FuncDecl, m *fileShellLexMarkers) {
	fnName := fn.Name.Name
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			m.hasLoop = true
		case *ast.BasicLit:
			recordCharLiteralMarker(x, fnName, m)
		}
		return true
	})
}

func recordCharLiteralMarker(lit *ast.BasicLit, fnName string, m *fileShellLexMarkers) {
	if lit.Kind != token.CHAR || len(lit.Value) < 3 {
		return
	}
	ch, _, _, err := strconv.UnquoteChar(lit.Value[1:len(lit.Value)-1], '\'')
	if err != nil {
		return
	}
	switch ch {
	case '\'':
		m.hasSingleQ = true
		if m.firstQuotePos == 0 {
			m.firstQuotePos = lit.Pos()
			m.firstQuoteFn = fnName
		}
	case '"':
		m.hasDoubleQ = true
	case '\\':
		m.hasBackslash = true
	case '[', ']':
		m.hasBracket = true
	case ';', '|', '&':
		m.chainOpCount++
	case '>', '<':
		m.redirOpCount++
	}
}
