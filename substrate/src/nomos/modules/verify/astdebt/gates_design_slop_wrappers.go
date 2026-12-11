package astdebt

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

const (
	minInlineIsinstanceGuardsFunc   = 3
	minInlineIsinstanceGuardsModule = 5
	minInlineRaiseGuardsFunc        = 4
)

type pyScopedFunc struct {
	name         string
	indent       int
	startLine    int
	bodyBaseLine int
	bodyLines    []string
}

type ifChainRun struct {
	indent, startLine, length int
	chainKey, label           string
	allJump                   bool
}

var (
	pyAnyDefRe           = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	pyIfEqVarRe          = regexp.MustCompile(`^(\s*)if\s+([A-Za-z_][A-Za-z0-9_\.]*)\s*==\s*`)
	pyIfInVarRe          = regexp.MustCompile(`^(\s*)if\s+([A-Za-z_][A-Za-z0-9_\.]*)\s+in\s+`)
	pyIfIsinstanceVarRe  = regexp.MustCompile(`^(\s*)if\s+isinstance\s*\(\s*([A-Za-z_][A-Za-z0-9_\.]*)\s*,`)
	pyElseOrElifPrefixRe = regexp.MustCompile(`^(?:elif|else)\b`)
	pyErrorHelperCallRe  = regexp.MustCompile(`^(?:[A-Za-z_][A-Za-z0-9_]*\.)?(?:fail|abort|reject|panic|bail|error_out|err|raise_error|validation_error)\s*\(`)
)

// extractPolyglotSingleReturn extracts a single-expression body from short Ruby or brace functions.
func extractPolyglotSingleReturn(lang string, fn polyast.FunctionMetric, lines []string) (string, []string, bool) {
	startIdx, endIdx := fn.Line-1, fn.Line+fn.LOC-2
	if startIdx < 0 || endIdx >= len(lines) || fn.LOC > 5 || hasPrecedingAttributeOrGetter(lines, startIdx) {
		return "", nil, false
	}
	span := lines[startIdx : endIdx+1]
	if lang == "ruby" {
		return extractRubySingleReturn(span)
	}
	return extractBraceSingleReturn(span)
}

// extractBraceSingleReturn isolates one statement from an arrow expression or single-statement block.
func extractBraceSingleReturn(span []string) (string, []string, bool) {
	joined := strings.Join(span, "\n")
	if strings.Contains(joined, "=>") && !strings.Contains(joined, "{") {
		expr := strings.TrimSpace(joined[strings.Index(joined, "=>")+2:])
		return expr, span, expr != "" && !strings.Contains(expr, "<")
	}
	openIdx, closeIdx := strings.IndexByte(joined, '{'), strings.LastIndexByte(joined, '}')
	if openIdx < 0 || closeIdx <= openIdx {
		return "", nil, false
	}
	var stmts []string
	for _, raw := range strings.Split(joined[openIdx+1:closeIdx], "\n") {
		if t := strings.TrimSpace(polyast.StripSlashLineComment(raw)); t != "" {
			stmts = append(stmts, t)
		}
	}
	if len(stmts) == 1 && !strings.Contains(stmts[0], "<") && (strings.HasPrefix(stmts[0], "return ") || !strings.HasSuffix(stmts[0], ";")) {
		return stmts[0], span, true
	}
	return "", nil, false
}

// splitAndCollectDirectPythonFuncs parses Python functions with nested def bodies zeroed out.
func splitAndCollectDirectPythonFuncs(text string) ([]string, []pyScopedFunc) {
	lines, rawFuncs := strings.Split(text, "\n"), polyast.ParsePythonFuncBlocks(text)
	out := make([]pyScopedFunc, 0, len(rawFuncs))
	for _, fn := range rawFuncs {
		out = append(out, pyScopedFunc{name: fn.Name, indent: fn.Indent, startLine: fn.StartLine, bodyBaseLine: fn.SigEndIdx + 1, bodyLines: sliceDirectFuncBody(fn.BodyLines, fn.Indent)})
	}
	return lines, out
}

// sliceDirectFuncBody masks nested def suites so outer function scanners ignore inner helpers.
func sliceDirectFuncBody(body []string, funcIndent int) []string {
	out := make([]string, len(body))
	for i := 0; i < len(body); i++ {
		if m := pyAnyDefRe.FindStringSubmatch(strings.TrimSpace(body[i])); len(m) == 3 {
			if subIndent := polyast.CountIndent(body[i]); subIndent > funcIndent {
				i = polyast.FindPythonBlockEnd(body, i+1, subIndent) - 1
				continue
			}
		}
		out[i] = body[i]
	}
	return out
}

// scanPythonFuncLadders detects inline isinstance/raise guard ladders and consecutive branch chains.
func scanPythonFuncLadders(relPath string, funcs []pyScopedFunc) []string {
	var out []string
	modIsGuards := 0
	for _, fn := range funcs {
		isGuards, raiseGuards := countInlineIsinstanceAndRaiseGuards(fn.bodyLines)
		modIsGuards += isGuards
		if isGuards >= minInlineIsinstanceGuardsFunc {
			out = append(out, fmt.Sprintf("%s:%d: function %s contains %d inline 'isinstance(...): raise' guards; validate input schema once at boundary instead of repeating inline type-guard ladders", relPath, fn.startLine, fn.name, isGuards))
		} else if raiseGuards >= minInlineRaiseGuardsFunc {
			out = append(out, fmt.Sprintf("%s:%d: function %s contains %d inline 'if ...: raise' guards; consolidate validation into a shared helper or lookup table", relPath, fn.startLine, fn.name, raiseGuards))
		}
		for _, chain := range findConsecutiveBranchChains(fn.bodyLines, fn.bodyBaseLine+1) {
			out = append(out, fmt.Sprintf("%s:%d: %d %s at same indent; consolidate into a lookup dict or match/case", relPath, chain.startLine, chain.length, chain.label))
		}
	}
	if modIsGuards >= minInlineIsinstanceGuardsModule {
		out = append(out, fmt.Sprintf("%s:1: module scatters %d inline 'isinstance(...): raise' guards across functions; centralize boundary validation into 1-2 shared validator helpers or a schema table", relPath, modIsGuards))
	}
	return out
}

// countInlineIsinstanceAndRaiseGuards counts immediate raise/error guards in a Python body.
func countInlineIsinstanceAndRaiseGuards(body []string) (int, int) {
	isGuards, raiseGuards := 0, 0
	isRaise := func(s string) bool {
		t := strings.TrimSpace(s)
		return strings.HasPrefix(t, "raise ") || t == "raise" || strings.HasPrefix(t, "raise(") || pyErrorHelperCallRe.MatchString(t)
	}
	for i, raw := range body {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "if ") || strings.HasPrefix(trimmed, "if(") {
			cleaned := strings.TrimSpace(polyast.StripPythonLiterals(trimmed))
			if pyIfSuiteSatisfies(body, i, cleaned, isRaise) {
				raiseGuards++
				if strings.Contains(cleaned, "isinstance(") || strings.Contains(cleaned, "type(") {
					isGuards++
				}
			}
		}
	}
	return isGuards, raiseGuards
}

// pyIfSuiteSatisfies checks whether a Python if header's inline or first indented suite line satisfies pred.
func pyIfSuiteSatisfies(body []string, idx int, cleaned string, pred func(string) bool) bool {
	suite, hasColon := splitPyTopLevelColonTail(cleaned)
	if !hasColon {
		return false
	}
	if suite != "" {
		return pred(suite)
	}
	ifIndent := polyast.CountIndent(body[idx])
	for j := idx + 1; j < len(body); j++ {
		if t := strings.TrimSpace(polyast.StripPythonLiterals(body[j])); t != "" {
			return polyast.CountIndent(body[j]) > ifIndent && pred(t)
		}
	}
	return false
}

// splitPyTopLevelColonTail locates the top-level suite colon outside nested brackets.
func splitPyTopLevelColonTail(line string) (string, bool) {
	depth := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth = max(depth-1, 0)
		case ':':
			if depth == 0 {
				return strings.TrimSpace(line[i+1:]), true
			}
		}
	}
	return "", false
}

// findConsecutiveBranchChains finds contiguous same-variable if-dispatch chains at identical indentation.
func findConsecutiveBranchChains(body []string, startLineBase int) []ifChainRun {
	var cur *ifChainRun
	var chains []ifChainRun
	isFlagged := func(r *ifChainRun) bool { return r != nil && (r.length >= 3 || (r.length >= 2 && r.allJump)) }
	for i := 0; i < len(body); i++ {
		trimmed := strings.TrimSpace(body[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := polyast.CountIndent(body[i])
		if cur != nil && indent > cur.indent {
			continue
		}
		next, nextIdx, found := stepIfChainLine(body, i, indent, trimmed, startLineBase, cur, isFlagged)
		if found != nil {
			chains = append(chains, *found)
		}
		cur, i = next, nextIdx
	}
	if isFlagged(cur) {
		chains = append(chains, *cur)
	}
	return chains
}

// matchSameVarBranchHeader extracts a normalized chain key and label for a Python same-var if header.
func matchSameVarBranchHeader(line string) (string, string, bool) {
	if m := pyIfEqVarRe.FindStringSubmatch(line); len(m) == 3 {
		return "dispatch:" + m[2], fmt.Sprintf("consecutive 'if %s ==' checks", m[2]), true
	}
	if m := pyIfInVarRe.FindStringSubmatch(line); len(m) == 3 {
		return "dispatch:" + m[2], fmt.Sprintf("consecutive 'if %s == / in' checks", m[2]), true
	}
	if m := pyIfIsinstanceVarRe.FindStringSubmatch(line); len(m) == 3 {
		return "is:" + m[2], fmt.Sprintf("consecutive 'if isinstance(%s, ...)' checks", m[2]), true
	}
	return "", "", false
}

// stepIfChainLine advances contiguous same-variable Python if-chain state across one suite block.
func stepIfChainLine(body []string, i, indent int, trimmed string, startLineBase int, cur *ifChainRun, isFlagged func(*ifChainRun) bool) (*ifChainRun, int, *ifChainRun) {
	if key, label, ok := matchSameVarBranchHeader(body[i]); ok {
		blockEnd := polyast.FindPythonBlockEnd(body, i+1, indent)
		isJump := pythonIfBlockEndsInJump(body[i:blockEnd])
		if cur != nil && cur.indent == indent && cur.chainKey == key {
			cur.length++
			cur.allJump = cur.allJump && isJump
			return cur, blockEnd - 1, nil
		}
		var flagged *ifChainRun
		if isFlagged(cur) {
			flagged = cur
		}
		return &ifChainRun{indent: indent, chainKey: key, label: label, startLine: startLineBase + i, length: 1, allJump: isJump}, blockEnd - 1, flagged
	}
	if cur != nil && indent == cur.indent && pyElseOrElifPrefixRe.MatchString(trimmed) {
		return nil, polyast.FindPythonBlockEnd(body, i+1, indent) - 1, nil
	}
	if isFlagged(cur) {
		return nil, i, cur
	}
	return nil, i, nil
}

// pythonIfBlockEndsInJump reports whether a Python if block ends in return, raise, break, or continue.
func pythonIfBlockEndsInJump(block []string) bool {
	if len(block) == 0 {
		return false
	}
	if colon := strings.IndexByte(block[0], ':'); colon >= 0 {
		if tail := strings.TrimSpace(block[0][colon+1:]); tail != "" {
			return isPythonJumpStmt(tail)
		}
	}
	lastExec := ""
	for _, raw := range block[1:] {
		if t := strings.TrimSpace(raw); t != "" && !strings.HasPrefix(t, "#") {
			lastExec = t
		}
	}
	return isPythonJumpStmt(lastExec)
}

// isPythonJumpStmt checks whether stmt starts with a Python control-transfer keyword.
func isPythonJumpStmt(stmt string) bool {
	for _, kw := range []string{"return", "raise", "break", "continue"} {
		if stmt == kw || strings.HasPrefix(stmt, kw+" ") || strings.HasPrefix(stmt, kw+"(") {
			return true
		}
	}
	return false
}

var (
	braceIfEqJumpHeaderRe = regexp.MustCompile(`^\s*if\s*\(\s*([A-Za-z_][A-Za-z0-9_\.]*)\s*(?:===|==)\s*[^)]+\)\s*\{\s*(?:return|throw)\b.*\}\s*$`)
	braceReturnArrayRe    = regexp.MustCompile(`\breturn\s+\[\s*([^,\]]+)\s*,\s*([^\]]+)\s*\]\s*;?`)
	braceIfFalseRetRe     = regexp.MustCompile(`^\s*if\s*\(.+\)\s*\{\s*return\s+(false|true)\s*;?\s*\}\s*$`)
	braceSimpleBoolRetRe  = regexp.MustCompile(`^\s*return\s+(.+?)\s*;?\s*$`)
	braceBoolInfixOpRe    = regexp.MustCompile(`===|!==|&&|\|\|`)
	polyglotTupleExts     = makeWordSet(".ts .tsx .js .jsx .mjs .cjs .rb .rake")
	polyglotNullishExts   = makeWordSet(".ts .tsx .js .jsx")
	braceDeclarativeRules = []lineIdiomRule{
		{re: regexp.MustCompile(`\b(?:typeof\s+[A-Za-z_][A-Za-z0-9_]*|instanceof\s+[A-Z]|is_a\?\s*\(|kind_of\?\s*\()`), guardRe: regexp.MustCompile(`\b(?:throw\s+new|throw\s+|raise\s+|bail!\s*\(|panic!\s*\(|fail\s*\(|abort\s*\()`), minCount: 5, format: "%s:1: module scatters %d inline runtime type-guard throws; centralize schema validation at the boundary"},
		{re: regexp.MustCompile(`\bif\s*\(\s*typeof\s+[^)]+!==[^)]+\)\s*(?:\{\s*)?return\b`), minCount: 4, format: "%s:1: module repeats 'if (typeof ... !== ...): return ...' across %d checks; consolidate field validation into a declarative schema validator (Law 6)"},
	}
	tsNullishRules = []lineIdiomRule{
		{re: regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_\.]*)\s*!==\s*(?:null|undefined)\s*&&\s*([A-Za-z_][A-Za-z0-9_\.]*)\s*!==\s*(?:undefined|null)\s*\?\s*([A-Za-z_][A-Za-z0-9_\.]*)\s*:`), sameGroups: 3, format: "%s:%d: verbose null+undefined ternary check; replace with nullish coalescing '??'"},
	}
)

// scanPolyglotIdiomAndControlFlowSlop evaluates non-Python, non-Go polyglot sources for control-flow and idiom slop.
func scanPolyglotIdiomAndControlFlowSlop(_, relPath, text string) []string {
	ext := strings.ToLower(filepath.Ext(relPath))
	if ext == ExtGo || ext == ExtSvelte || ext == ExtPy {
		return nil
	}
	rawLines := strings.Split(text, "\n")
	codeLines := make([]string, len(rawLines))
	for i, raw := range rawLines {
		codeLines[i] = polyast.StripSlashLineComment(raw)
	}
	out := append(evaluateDeclarativeIdiomRules(relPath, codeLines, braceDeclarativeRules), scanPolyglotEqChainAndBoolReturn(relPath, codeLines)...)
	if polyglotTupleExts[ext] {
		out = append(out, scanBraceArrayTupleReturns(relPath, codeLines)...)
	}
	if polyglotNullishExts[ext] {
		out = append(out, evaluateDeclarativeIdiomRules(relPath, codeLines, tsNullishRules)...)
	}
	return out
}

// scanBraceArrayTupleReturns rejects Go-style [val, err] and [ok, val] array returns outside Go.
func scanBraceArrayTupleReturns(relPath string, codeLines []string) []string {
	failCnt, okCnt, firstLine := 0, 0, 0
	for i, code := range codeLines {
		if m := braceReturnArrayRe.FindStringSubmatch(polyglotStringLitRe.ReplaceAllString(code, "$STR")); len(m) == 3 {
			lhs, rhs := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
			df1, dok1 := classifySentinelPair(lhs, rhs, true)
			df2, dok2 := classifySentinelPair(lhs, rhs, false)
			df, dok := max(df1, df2), max(dok1, dok2)
			if (df > 0 || dok > 0) && firstLine == 0 {
				firstLine = i + 1
			}
			failCnt += df
			okCnt += dok
		}
	}
	if failCnt > 0 && okCnt > 0 && failCnt+okCnt >= 2 {
		return []string{fmt.Sprintf("%s:%d: uses Go-style [value, err]/[ok, value] array tuple returns; throw/raise an Error or return a typed object instead (Law 6)", relPath, firstLine)}
	}
	return nil
}

// scanPolyglotEqChainAndBoolReturn detects consecutive single-variable jump ifs and redundant bool-return pairs.
func scanPolyglotEqChainAndBoolReturn(relPath string, codeLines []string) []string {
	var out []string
	lastVar, runLen, runStart := "", 0, 0
	flush := func() {
		if runLen >= 2 {
			out = append(out, fmt.Sprintf("%s:%d: %d consecutive 'if (%s === ...)' early-return checks; consolidate into a lookup table or switch", relPath, runStart, runLen, lastVar))
		}
	}
	for i, code := range codeLines {
		trimmed := strings.TrimSpace(code)
		if trimmed == "" {
			continue
		}
		if m := braceIfEqJumpHeaderRe.FindStringSubmatch(trimmed); len(m) == 2 && m[1] == lastVar {
			runLen++
		} else if m := braceIfEqJumpHeaderRe.FindStringSubmatch(trimmed); len(m) == 2 {
			flush()
			lastVar, runLen, runStart = m[1], 1, i+1
		} else {
			flush()
			lastVar, runLen, runStart = "", 0, 0
		}
		if i+1 < len(codeLines) {
			if msg := checkBraceRedundantBoolPair(relPath, i, trimmed, strings.TrimSpace(codeLines[i+1])); msg != "" {
				out = append(out, msg)
			}
		}
	}
	flush()
	return out
}

// checkBraceRedundantBoolPair flags if-return-bool immediately followed by a boolean expression return.
func checkBraceRedundantBoolPair(relPath string, idx int, firstTrimmed, nextTrimmed string) string {
	m, bm := braceIfFalseRetRe.FindStringSubmatch(firstTrimmed), braceSimpleBoolRetRe.FindStringSubmatch(nextTrimmed)
	if len(m) != 2 || len(bm) != 2 {
		return ""
	}
	expr := strings.TrimSpace(bm[1])
	if (m[1] == "true" && expr == "false") || (m[1] == "false" && expr == "true") || braceBoolInfixOpRe.MatchString(expr) {
		return fmt.Sprintf("%s:%d: redundant 'if (...) { return %s; }' before boolean return; combine into a single boolean return expression", relPath, idx+1, m[1])
	}
	return ""
}
