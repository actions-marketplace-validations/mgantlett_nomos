package astdebt

import (
	"fmt"
	"go/ast"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

var (
	polyglotStringLitRe = regexp.MustCompile(`(?:"[^"\\]*(?:\\.[^"\\]*)*"|'[^'\\]*(?:\\.[^'\\]*)*')`)
	polyglotNumberLitRe = regexp.MustCompile(`\b\d+(?:\.\d+)?\b`)
	polyglotSelfCallRe  = regexp.MustCompile(`\b(?:self|this)\.[A-Za-z_][A-Za-z0-9_]*\(`)
	polyglotSpaceRe     = regexp.MustCompile(`\s+`)
	polyglotCloneLangs  = makeWordSet("typescript svelte python ruby rust c cpp java kotlin csharp")
)

// collectGoStmtShapeTokens extracts normalized AST statement-shape tokens across a Go function body.
func collectGoStmtShapeTokens(body *ast.BlockStmt) []string {
	var stmts []string
	ast.Inspect(body, func(n ast.Node) bool {
		if s, ok := n.(ast.Stmt); ok {
			if tok := encodeGoStmtShape(s); tok != "" {
				stmts = append(stmts, tok)
			}
		}
		return true
	})
	return stmts
}

// encodeGoStmtShape normalizes a Go statement kind and expression structure while abstracting identifiers/literals.
func encodeGoStmtShape(s ast.Stmt) string {
	switch x := s.(type) {
	case *ast.IfStmt:
		return "IF:" + encodeGoExprShape(x.Cond)
	case *ast.ForStmt:
		return "FOR:" + encodeGoExprShape(x.Cond)
	case *ast.RangeStmt:
		return "RANGE:" + x.Tok.String()
	case *ast.SwitchStmt, *ast.TypeSwitchStmt:
		return "SWITCH"
	case *ast.CaseClause:
		return fmt.Sprintf("CASE:%d", len(x.List))
	case *ast.ReturnStmt:
		return "RET:" + encodeGoExprSlice(x.Results)
	case *ast.AssignStmt:
		return "ASN:" + x.Tok.String() + ":" + encodeGoExprSlice(x.Rhs)
	case *ast.ExprStmt:
		return "EXPR:" + encodeGoExprShape(x.X)
	case *ast.DeclStmt:
		return "DECL"
	case *ast.IncDecStmt:
		return "INC:" + x.Tok.String()
	case *ast.BranchStmt:
		return "BR:" + x.Tok.String()
	default:
		return ""
	}
}

// encodeGoExprSlice joins normalized expression shapes for argument and result lists.
func encodeGoExprSlice(exprs []ast.Expr) string {
	parts := make([]string, len(exprs))
	for i, e := range exprs {
		parts[i] = encodeGoExprShape(e)
	}
	return strings.Join(parts, ",")
}

// encodeGoExprShape encodes top-level operator/callee shape while abstracting nested operands.
func encodeGoExprShape(e ast.Expr) string {
	switch x := e.(type) {
	case nil:
		return ""
	case *ast.CallExpr:
		return formatGoCallTag(x)
	case *ast.BinaryExpr:
		return "B:" + x.Op.String()
	case *ast.UnaryExpr:
		return "U:" + x.Op.String()
	case *ast.CompositeLit:
		return fmt.Sprintf("C:%d", len(x.Elts))
	case *ast.BasicLit:
		return "L"
	case *ast.Ident:
		if x.Name == "nil" || x.Name == "true" || x.Name == "false" {
			return x.Name
		}
		return "V"
	default:
		return "E"
	}
}

// buildSortedStmtTrigrams builds deduplicated sorted 3-statement sliding shingles.
func buildSortedStmtTrigrams(stmts []string) []string {
	if len(stmts) < 3 {
		return nil
	}
	seen := make(map[string]struct{}, len(stmts)-2)
	for i := 0; i+2 < len(stmts); i++ {
		seen[stmts[i]+"|"+stmts[i+1]+"|"+stmts[i+2]] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// countSortedIntersection counts common elements across two sorted string slices in linear time.
func countSortedIntersection(a, b []string) int {
	i, j, hits := 0, 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			hits++
			i++
			j++
		} else if a[i] < b[j] {
			i++
		} else {
			j++
		}
	}
	return hits
}

// extractPolyglotCloneCandidates hashes normalized cross-file and sibling intra-file polyglot functions.
func extractPolyglotCloneCandidates(lang, relPath string, src []byte, minLines int) []cloneBlockCandidate {
	funcs, err := polyast.ExtractFunctions(lang, relPath, src)
	if err != nil || len(funcs) == 0 {
		return nil
	}
	crossMin, siblingEnabled := minLines, false
	if lang != "svelte" && minLines == DefaultMinCloneLines {
		crossMin, siblingEnabled = 8, true
	}
	lines := strings.Split(string(src), "\n")
	var out []cloneBlockCandidate
	for _, fn := range funcs {
		if cand, ok := buildPolyglotFuncCloneCandidate(lang, relPath, fn, lines, crossMin, siblingEnabled); ok {
			out = append(out, cand)
		}
	}
	return out
}

// buildPolyglotFuncCloneCandidate builds a cross-file or intra-file hash candidate for fn.
func buildPolyglotFuncCloneCandidate(lang, relPath string, fn polyast.FunctionMetric, lines []string, crossMin int, siblingEnabled bool) (cloneBlockCandidate, bool) {
	startIdx, endIdx := fn.Line-1, fn.Line-1+fn.LOC
	if startIdx < 0 || endIdx > len(lines) {
		return cloneBlockCandidate{}, false
	}
	canonRel := filepath.ToSlash(relPath)
	if fn.LOC >= crossMin {
		if skel, count := normalizePolyglotLines(lines[startIdx:endIdx], false); count > 0 && len(skel) >= 36 {
			return cloneBlockCandidate{file: canonRel, startLine: fn.Line, endLine: fn.Line + fn.LOC - 1, loc: fn.LOC, hash: hashSkeleton(lang + ":" + skel)}, true
		}
	}
	if siblingEnabled && fn.LOC >= 5 {
		if skel, count := normalizePolyglotLines(lines[startIdx:endIdx], true); count >= 4 && len(skel) >= 26 {
			return cloneBlockCandidate{file: canonRel, startLine: fn.Line, endLine: fn.Line + fn.LOC - 1, loc: fn.LOC, hash: hashSkeleton("intra:" + lang + ":" + canonRel + ":" + skel)}, true
		}
	}
	return cloneBlockCandidate{}, false
}

// normalizePolyglotLines alpha-normalizes literals and self/this calls across function body lines.
func normalizePolyglotLines(lines []string, normSelf bool) (string, int) {
	if len(lines) <= 1 {
		return "", 0
	}
	var cleaned []string
	inDoc := ""
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == "{" || trimmed == "}" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if skip, nextDoc := polyast.StepPyDocDelim(trimmed, inDoc, nil); skip {
			inDoc = nextDoc
			continue
		}
		norm := polyglotNumberLitRe.ReplaceAllString(polyglotStringLitRe.ReplaceAllString(trimmed, "$STR"), "$NUM")
		if normSelf {
			norm = polyglotSelfCallRe.ReplaceAllString(norm, "$SELF.(")
		}
		cleaned = append(cleaned, polyglotSpaceRe.ReplaceAllString(norm, " "))
	}
	return strings.Join(cleaned, "|"), len(cleaned)
}
