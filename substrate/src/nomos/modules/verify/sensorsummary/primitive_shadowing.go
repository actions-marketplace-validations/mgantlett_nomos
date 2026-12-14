// @intent polyglot_ast_gate_spec.md
package sensorsummary

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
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

// EvaluateCorePrimitiveShadowingGate evaluates ScanCorePrimitiveShadowing over MemoizedCorpusSourceMap under vscope.ResolveDiffScope.
func EvaluateCorePrimitiveShadowingGate(ctx *vscope.VerifyContext, repoRoot, targetDir string) ([]string, error) {
	scope, diffScoped := vscope.ResolveDiffScope(ctx, repoRoot, targetDir)
	if diffScoped && !vscope.HasScopedExtension(scope, ".go") {
		return nil, nil
	}
	sources, err := vscope.MemoizedCorpusSourceMap(ctx, targetDir)
	if err != nil {
		return nil, err
	}
	var violations []string
	for _, f := range ScanCorePrimitiveShadowing(sources) {
		if !diffScoped || scope[filepath.ToSlash(f.File)] {
			violations = append(violations, fmt.Sprintf("%s:%d (%s): core_primitive_shadowing (byte-level POSIX shell quote/operator loop outside core/capbac)", f.File, f.Line, f.Symbol))
		}
	}
	return violations, nil
}

func sortedShadowCandidatePaths(nonTestSources map[string][]byte) []string {
	var out []string
	for _, slash := range sortedGoProductionPaths(nonTestSources) {
		if !isExemptCoreOrPureLeafPath(slash) {
			out = append(out, slash)
		}
	}
	return out
}

func isExemptCoreOrPureLeafPath(slash string) bool {
	return strings.HasPrefix(slash, "core/") || strings.Contains(slash, "/core/") || strings.Contains(slash, "/verify/polyast/") || strings.Contains(slash, "/modules/ncte/")
}

func inspectFileShellShadowing(relSlash string, src []byte) (PrimitiveShadowFinding, bool) {
	if text := string(src); strings.Contains(text, `"/*"`) && strings.Contains(text, `"*/"`) {
		return PrimitiveShadowFinding{}, false
	}
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, relSlash, src, 0)
	if err != nil {
		return PrimitiveShadowFinding{}, false
	}
	var m fileShellLexMarkers
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			scanFuncForShellLexMarkers(fn, &m)
		}
	}
	if !hasShadowedShellLexPattern(m) {
		return PrimitiveShadowFinding{}, false
	}
	return PrimitiveShadowFinding{
		File:   relSlash,
		Line:   fset.Position(m.firstQuotePos).Line,
		Symbol: m.firstQuoteFn,
	}, true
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

const (
	minInlineScriptLines     = 20
	minInlineGolfedSemicolon = 3
	minBooleanGolfLineLen    = 140
	minBooleanGolfOps        = 4
)

var booleanGolfExts = map[string]bool{
	".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true,
	".mjs": true, ".cjs": true, ".rs": true, ".java": true,
}

func isBooleanGolfCandidate(norm string) bool {
	if workspace.IsPolyglotTestPath(norm) || strings.HasSuffix(norm, ".d.ts") || strings.Contains(norm, ".min.") {
		return false
	}
	for _, skip := range []string{"vendor/", "/vendor/", "node_modules/", "/node_modules/", ".svelte-kit/", "/.svelte-kit/"} {
		if strings.Contains(norm, skip) {
			return false
		}
	}
	return booleanGolfExts[strings.ToLower(filepath.Ext(norm))]
}

type booleanGolfHit struct {
	trimmed string
	msg     string
}

func collectSingleLineBooleanGolfHits(relPath string, src []byte) []booleanGolfHit {
	norm := filepath.ToSlash(relPath)
	if len(src) == 0 || !isBooleanGolfCandidate(norm) {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(norm))
	rawLines := strings.Split(string(src), "\n")
	strippedLines := strings.Split(polyast.StripCLikeLiterals(string(src), ext != ".go" && ext != ".rs"), "\n")
	limit := min(len(rawLines), len(strippedLines))
	var out []booleanGolfHit
	for i := 0; i < limit; i++ {
		trimmed := strings.TrimSpace(rawLines[i])
		if len(trimmed) <= minBooleanGolfLineLen {
			continue
		}
		if ops := strings.Count(strippedLines[i], "||") + strings.Count(strippedLines[i], "&&"); ops >= minBooleanGolfOps {
			out = append(out, booleanGolfHit{
				trimmed: trimmed,
				msg: fmt.Sprintf(
					"%s:%d: single_line_boolean_golf (%d logical operators packed onto a %d-char line; split multi-clause predicates onto readable lines instead of compressing to evade LOC caps)",
					norm, i+1, ops, len(trimmed),
				),
			})
		}
	}
	return out
}

// ScanSingleLineBooleanGolf flags non-test source lines packing >= 4 logical operators
// onto a single >140-char line to evade LOC ceilings (@intent polyglot_ast_gate_spec.md #AntiShimGate).
func ScanSingleLineBooleanGolf(relPath string, src []byte) []string {
	hits := collectSingleLineBooleanGolfHits(relPath, src)
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.msg)
	}
	return out
}

// ScanSingleLineBooleanGolfDelta rejects only net-new compressed logical lines introduced relative to baseBytes.
func ScanSingleLineBooleanGolfDelta(relPath string, baseBytes, curBytes []byte) []string {
	curHits := collectSingleLineBooleanGolfHits(relPath, curBytes)
	baseHits := collectSingleLineBooleanGolfHits(relPath, baseBytes)
	if len(curHits) <= len(baseHits) {
		return nil
	}
	baseCounts := make(map[string]int, len(baseHits))
	for _, h := range baseHits {
		baseCounts[h.trimmed]++
	}
	var out []string
	for _, h := range curHits {
		if baseCounts[h.trimmed] > 0 {
			baseCounts[h.trimmed]--
			continue
		}
		out = append(out, h.msg)
	}
	return out
}

// ScanInlineScriptGolf inspects raw backtick string literals (>= 20 lines) in non-test Go files
// and flags semicolon-packed inline script golfing (@intent polyglot_ast_gate_spec.md #AntiShimGate).
func ScanInlineScriptGolf(relPath string, src []byte) []string {
	norm := filepath.ToSlash(relPath)
	if len(src) == 0 || !strings.HasSuffix(norm, ".go") || strings.HasSuffix(norm, "_test.go") {
		return nil
	}
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, norm, src, 0)
	if err != nil || node == nil {
		return nil
	}
	var out []string
	ast.Inspect(node, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || len(lit.Value) < 2 || lit.Value[0] != '`' {
			return true
		}
		raw := lit.Value[1 : len(lit.Value)-1]
		lines := strings.Split(raw, "\n")
		if len(lines) < minInlineScriptLines || !isInlineEvalScriptLiteral(raw) {
			return true
		}
		if golfed := countInlineScriptSemicolonGolfLines(lines); golfed >= minInlineGolfedSemicolon {
			out = append(out, fmt.Sprintf("%s:%d: inline_script_semicolon_golf (%d semicolon-packed lines in %d-line raw script literal; expand inline script statements onto readable lines instead of minifying to evade LOC caps)", norm, fset.Position(lit.Pos()).Line, golfed, len(lines)))
		}
		return true
	})
	return out
}

func isInlineEvalScriptLiteral(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), "#!/") || (strings.Contains(raw, "import ") && (strings.Contains(raw, "def ") || strings.Contains(raw, "sys.exit")))
}

func countInlineScriptSemicolonGolfLines(lines []string) int {
	hits := 0
	for _, rawLine := range lines {
		if strings.Contains(strings.ReplaceAll(strings.ReplaceAll(polyast.StripPythonLiterals(rawLine), "; then", ""), "; do", ""), "; ") {
			hits++
		}
	}
	return hits
}
