package astdebt

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// MaxFunctionNesting defines the statutory upper bound on control-flow nesting depth (#Thresholds).
const MaxFunctionNesting = 5

var (
	polyglotControlLineRe  = regexp.MustCompile(`^(?:if|else\s+if|elif|for|while|switch|select|match|try|with|foreach)\b`)
	pyRbDefLineRe          = regexp.MustCompile(`^(?:async\s+)?def\s+[A-Za-z_]`)
	jsFuncDeclStartRe      = regexp.MustCompile(`(?m)(?:\bfunction\s+([A-Za-z_$][\w$]*)\s*(?:<[^>]*>)?\s*\(|\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(?:<[^>]*>)?\s*\()`)
	cLikeMethodStartRe     = regexp.MustCompile(`(?m)^\s*(?:(?:public|private|protected|internal|static|final|virtual|override|async|inline|constexpr|suspend|fun)\s+)*(?:[A-Za-z_][\w:<>,.?\[\]\s*&]*\s+)?([A-Za-z_]\w*)\s*\(`)
	nonFuncControlKeywords = makeWordSet("if for while switch catch return sizeof alignof decltype synchronized lock using when match")
	extParamHeaderMap      = map[string]*regexp.Regexp{
		ExtPy:   regexp.MustCompile(`(?m)^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(`),
		ExtRB:   regexp.MustCompile(`(?m)^\s*def\s+(?:self\.)?([A-Za-z_]\w*[?!]?)\s*\(`),
		ExtRake: regexp.MustCompile(`(?m)^\s*def\s+(?:self\.)?([A-Za-z_]\w*[?!]?)\s*\(`),
		ExtRS:   regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?(?:const\s+)?fn\s+([A-Za-z_]\w*)\s*(?:<[^>]*>)?\s*\(`),
	}
)

// SummarizeFileArityAndNesting computes per-file maximum parameter arity, maximum control-flow nesting depth,
// and counts of functions breaching maxParams or maxNesting (@intent polyglot_ast_gate_spec.md #XrayReport).
func SummarizeFileArityAndNesting(relPath string, src []byte, maxParams, maxNesting int) (int, int, int, int) {
	if len(src) == 0 {
		return 0, 0, 0, 0
	}
	if maxParams <= 0 {
		maxParams = MaxFunctionParams
	}
	if maxNesting <= 0 {
		maxNesting = MaxFunctionNesting
	}
	if strings.HasSuffix(relPath, ExtGo) {
		return summarizeGoArityAndNesting(relPath, src, maxParams, maxNesting)
	}
	ext, text := strings.ToLower(filepath.Ext(relPath)), string(src)
	obsParams, highArity := 0, 0
	forEachPolyglotFuncArity(ext, text, func(_ string, _, _, count int) {
		obsParams, highArity = recordMetricBound(count, maxParams, obsParams, highArity)
	})
	obsNest, deepNest := measureBraceControlNesting(text, maxNesting)
	if ext == ExtPy || ext == ExtRB || ext == ExtRake {
		obsNest, deepNest = measureIndentControlNesting(text, maxNesting)
	}
	return obsParams, obsNest, highArity, deepNest
}

// summarizeGoArityAndNesting computes max parameter count and max control-flow depth across Go declarations.
func summarizeGoArityAndNesting(relPath string, src []byte, maxParams, maxNesting int) (int, int, int, int) {
	node, err := parser.ParseFile(token.NewFileSet(), relPath, src, 0)
	if err != nil || node == nil {
		return 0, 0, 0, 0
	}
	obsParams, obsNesting, highArity, deepNest := 0, 0, 0, 0
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			obsParams, highArity = recordMetricBound(countGoFuncParams(fn), maxParams, obsParams, highArity)
			obsNesting, deepNest = recordMetricBound(measureGoStmtSliceNesting(fn.Body.List, 0), maxNesting, obsNesting, deepNest)
		}
	}
	return obsParams, obsNesting, highArity, deepNest
}

// recordMetricBound updates observed maximum and threshold breach counts.
func recordMetricBound(val, limit, curMax, curBreaches int) (int, int) {
	if val > limit {
		curBreaches++
	}
	return max(curMax, val), curBreaches
}

// measureGoStmtSliceNesting computes maximum control-flow nesting depth across a statement list.
func measureGoStmtSliceNesting(stmts []ast.Stmt, depth int) int {
	maxDepth := depth
	for _, s := range stmts {
		maxDepth = max(maxDepth, measureGoStmtNesting(s, depth))
	}
	return maxDepth
}

// measureGoStmtNesting computes control-flow nesting depth for a single Go AST statement.
func measureGoStmtNesting(stmt ast.Stmt, depth int) int {
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		return measureGoStmtSliceNesting(s.List, depth)
	case *ast.IfStmt:
		return measureGoIfNesting(s, depth)
	case *ast.ForStmt:
		return measureGoStmtSliceNesting(s.Body.List, depth+1)
	case *ast.RangeStmt:
		return measureGoStmtSliceNesting(s.Body.List, depth+1)
	case *ast.SwitchStmt:
		return measureGoClauseBlockNesting(s.Body, depth+1)
	case *ast.TypeSwitchStmt:
		return measureGoClauseBlockNesting(s.Body, depth+1)
	case *ast.SelectStmt:
		return measureGoClauseBlockNesting(s.Body, depth+1)
	case *ast.LabeledStmt:
		return measureGoStmtNesting(s.Stmt, depth)
	default:
		return depth
	}
}

// measureGoIfNesting measures nesting across an if/else-if/else chain without penalizing else-if.
func measureGoIfNesting(s *ast.IfStmt, depth int) int {
	maxDepth := depth + 1
	if s.Body != nil {
		maxDepth = measureGoStmtSliceNesting(s.Body.List, depth+1)
	}
	if s.Else == nil {
		return maxDepth
	}
	elseDepth := depth + 1
	if _, isElseIf := s.Else.(*ast.IfStmt); isElseIf {
		elseDepth = depth
	}
	return max(maxDepth, measureGoStmtNesting(s.Else, elseDepth))
}

// measureGoClauseBlockNesting measures nesting across switch/select case clauses.
func measureGoClauseBlockNesting(b *ast.BlockStmt, nextDepth int) int {
	if b == nil {
		return nextDepth
	}
	maxDepth := nextDepth
	for _, item := range b.List {
		switch cl := item.(type) {
		case *ast.CaseClause:
			maxDepth = max(maxDepth, measureGoStmtSliceNesting(cl.Body, nextDepth))
		case *ast.CommClause:
			maxDepth = max(maxDepth, measureGoStmtSliceNesting(cl.Body, nextDepth))
		}
	}
	return maxDepth
}

// trimIndentStack pops indentation columns >= indent from stack.
func trimIndentStack(stack []int, indent int) []int {
	for len(stack) > 0 && indent <= stack[len(stack)-1] {
		stack = stack[:len(stack)-1]
	}
	return stack
}

// measureIndentControlNesting measures control-flow nesting across Python/Ruby functions.
func measureIndentControlNesting(text string, maxNesting int) (int, int) {
	obsMax, breaches, curMax, baseIndent := 0, 0, 0, -1
	var stack []int
	flush := func() {
		if baseIndent >= 0 {
			obsMax, breaches = recordMetricBound(curMax, maxNesting, obsMax, breaches)
			curMax, stack = 0, stack[:0]
		}
	}
	for _, rawLine := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
		if pyRbDefLineRe.MatchString(trimmed) && (baseIndent < 0 || indent <= baseIndent) {
			flush()
			baseIndent = indent
		} else if baseIndent >= 0 {
			stack = trimIndentStack(stack, indent)
			if polyglotControlLineRe.MatchString(trimmed) && !strings.HasPrefix(trimmed, "elif") {
				stack = append(stack, indent)
				curMax = max(curMax, len(stack))
			}
		}
	}
	flush()
	return obsMax, breaches
}

// trimControlBraces pops control-flow brace depths exceeding depth.
func trimControlBraces(braces []int, depth int) []int {
	for len(braces) > 0 && depth < braces[len(braces)-1] {
		braces = braces[:len(braces)-1]
	}
	return braces
}

// measureBraceControlNesting measures control-flow nesting across brace-delimited functions.
func measureBraceControlNesting(text string, maxNesting int) (int, int) {
	obsMax, breaches, braceDepth, curMax := 0, 0, 0, 0
	var controlBraces []int
	for _, rawLine := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		opens, closes := strings.Count(trimmed, "{"), strings.Count(trimmed, "}")
		if polyglotControlLineRe.MatchString(trimmed) && !strings.HasPrefix(trimmed, "else if") && opens > closes {
			controlBraces = append(controlBraces, braceDepth+1)
			curMax = max(curMax, len(controlBraces))
		}
		braceDepth += opens - closes
		if braceDepth <= 0 {
			obsMax, breaches = recordMetricBound(curMax, maxNesting, obsMax, breaches)
			braceDepth, curMax, controlBraces = 0, 0, controlBraces[:0]
			continue
		}
		controlBraces = trimControlBraces(controlBraces, braceDepth)
	}
	return obsMax, breaches
}

// EvaluateParameterArityViolations enforces the maximum parameter count per function to prevent low-cohesion splits.
// @intent software_physics_engine_spec.md polyglot_ast_gate_spec.md #FunctionMetric
func EvaluateParameterArityViolations(relPath string, src []byte, maxParams int) []string {
	if maxParams <= 0 || len(src) == 0 {
		return nil
	}
	if strings.HasSuffix(relPath, ExtGo) {
		return scanGoParamViolations(relPath, src, maxParams)
	}
	var violations []string
	forEachPolyglotFuncArity(strings.ToLower(filepath.Ext(relPath)), string(src), func(name string, startLine, endLine, count int) {
		if count > maxParams {
			span := formatFileSpan(relPath, startLine, endLine)
			violations = append(violations, fmt.Sprintf("%s (%s) parameter count %d exceeds max %d -> [1-TURN RECIPE: group >=%d parameters into a %sOptions object/dataclass (%s)]",
				span, name, count, maxParams, (count-maxParams)+1, name, span))
		}
	})
	return violations
}

// scanGoParamViolations flags Go functions whose declared parameter count exceeds maxParams.
func scanGoParamViolations(relPath string, src []byte, maxParams int) []string {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, relPath, src, 0)
	if err != nil {
		return nil
	}
	var violations []string
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			if count := countGoFuncParams(fn); count > maxParams {
				span := formatFileSpan(relPath, fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line)
				violations = append(violations, fmt.Sprintf("%s (%s) parameter count %d exceeds max %d -> [1-TURN RECIPE: group >=%d parameters into a %sOptions struct (%s)]",
					span, fn.Name.Name, count, maxParams, (count-maxParams)+1, fn.Name.Name, span))
			}
		}
	}
	return violations
}

// forEachPolyglotFuncArity invokes visit for each matched polyglot function signature and parameter count.
func forEachPolyglotFuncArity(ext, text string, visit func(name string, startLine, endLine, count int)) {
	re := selectParamHeaderRegex(ext)
	if re == nil {
		return
	}
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		name, openParen := extractFirstCapturedGroup(text, m), m[1]-1
		if name == "" || nonFuncControlKeywords[name] || openParen < 0 || text[openParen] != '(' {
			continue
		}
		if IsJSFamilyExt(ext) && !isFollowedByFuncBodyOrArrow(text, openParen) {
			continue
		}
		if paramRaw, closeIdx, ok := polyast.ExtractBalancedParenSpan(text, openParen); ok {
			startLine, endLine := strings.Count(text[:m[0]], "\n")+1, strings.Count(text[:closeIdx], "\n")+1
			visit(name, startLine, max(endLine, startLine+1), countTopLevelParams(ext, paramRaw))
		}
	}
}

// countSignatureParamsAtLine counts parameters for the signature beginning near lines[startIdx].
func countSignatureParamsAtLine(ext, fullText string, lines []string, startIdx int) int {
	offset := 0
	for i := 0; i < startIdx && i < len(lines); i++ {
		offset += len(lines[i]) + 1
	}
	if offset >= len(fullText) {
		return 0
	}
	if openIdx := strings.IndexByte(fullText[offset:], '('); openIdx >= 0 && openIdx <= 240 {
		if paramRaw, _, ok := polyast.ExtractBalancedParenSpan(fullText, offset+openIdx); ok {
			return countTopLevelParams(ext, paramRaw)
		}
	}
	return 0
}

// selectParamHeaderRegex maps source extension to its function signature header regex.
func selectParamHeaderRegex(ext string) *regexp.Regexp {
	if IsJSFamilyExt(ext) {
		return jsFuncDeclStartRe
	}
	if re := extParamHeaderMap[ext]; re != nil {
		return re
	}
	switch ext {
	case ExtC, ExtH, ExtCPP, ExtCC, ExtCXX, ExtHPP, ExtJava, ExtKT, ExtKTS, ExtCS, ExtPHP, ExtPHTML:
		return cLikeMethodStartRe
	default:
		return nil
	}
}

// extractFirstCapturedGroup returns the first matched subexpression slice in match indices.
func extractFirstCapturedGroup(text string, m []int) string {
	for i := 2; i+1 < len(m); i += 2 {
		if m[i] >= 0 && m[i+1] >= 0 {
			return text[m[i]:m[i+1]]
		}
	}
	return ""
}

// isFollowedByFuncBodyOrArrow checks whether a JS/TS parameter list precedes '{' or '=>'.
func isFollowedByFuncBodyOrArrow(text string, openParen int) bool {
	_, closeIdx, ok := polyast.ExtractBalancedParenSpan(text, openParen)
	if !ok || closeIdx+1 >= len(text) {
		return false
	}
	rest := strings.TrimSpace(text[closeIdx+1:])
	if strings.HasPrefix(rest, "{") || strings.HasPrefix(rest, "=>") {
		return true
	}
	if strings.HasPrefix(rest, ":") {
		brace, arrow := strings.Index(rest, "{"), strings.Index(rest, "=>")
		return (brace >= 0 && brace < 120) || (arrow >= 0 && arrow < 120)
	}
	return false
}

// countTopLevelParams splits a signature parameter list and excludes language implicit receivers.
func countTopLevelParams(ext, paramRaw string) int {
	trimmed := strings.TrimSpace(paramRaw)
	if trimmed == "" || ((ext == ExtC || ext == ExtH || ext == ExtCPP) && trimmed == "void") {
		return 0
	}
	count := 0
	for _, p := range polyast.SplitTopLevelComma(trimmed) {
		if tok := cleanParamToken(p); tok != "" && !isImplicitReceiverOrMarkerParam(ext, tok) {
			count++
		}
	}
	return count
}

// cleanParamToken strips single-line comments and joins multiline parameter declarations.
func cleanParamToken(raw string) string {
	var kept []string
	for _, l := range strings.Split(raw, "\n") {
		t := strings.TrimSpace(l)
		for _, sep := range []string{"//", "#"} {
			if idx := strings.Index(t, sep); idx >= 0 {
				t = strings.TrimSpace(t[:idx])
			}
		}
		if t != "" {
			kept = append(kept, t)
		}
	}
	return strings.TrimSpace(strings.Join(kept, " "))
}

// isImplicitReceiverOrMarkerParam excludes Python self/cls/*/ markers and Rust self receivers.
func isImplicitReceiverOrMarkerParam(ext, tok string) bool {
	if ext == ExtPy {
		name := strings.TrimSpace(strings.SplitN(strings.SplitN(tok, ":", 2)[0], "=", 2)[0])
		return name == "self" || name == "cls" || name == "*" || name == "/"
	}
	return ext == ExtRS && (tok == "self" || tok == "mut self" || tok == "&self" || (strings.HasPrefix(tok, "&") && strings.HasSuffix(tok, " self")))
}
