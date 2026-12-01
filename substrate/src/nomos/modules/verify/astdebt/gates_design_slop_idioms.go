package astdebt

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

const (
	minGoErrTupleReturns = 2
	minEmptyExceptions   = 3
)

type lineIdiomRule struct {
	re         *regexp.Regexp
	guardRe    *regexp.Regexp
	sameGroups int
	minCount   int
	format     string
}

var (
	pyForInLineRe       = regexp.MustCompile(`^\s*for\s+([A-Za-z_][A-Za-z0-9_]*)\s+in\s+(.+):\s*$`)
	pyDictCopyForRe     = regexp.MustCompile(`^\s*for\s+([A-Za-z_][A-Za-z0-9_]*)\s*,\s*([A-Za-z_][A-Za-z0-9_]*)\s+in\s+[A-Za-z_][A-Za-z0-9_\.]*\.items\(\)\s*:\s*$`)
	pyNotInDictIfRe     = regexp.MustCompile(`^(\s*)if\s+([A-Za-z_][A-Za-z0-9_]*)\s+not\s+in\s+([A-Za-z_][A-Za-z0-9_\.]*)\s*:\s*$`)
	pyEmptyListAssignRe = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*\[\s*\]\s*$`)
	pyExceptionClassRe  = regexp.MustCompile(`^(\s*)class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(([^)]+)\)\s*:`)
	pyIfBoolHeaderRe    = regexp.MustCompile(`^if\s+(.+?)\s*:\s*(.*)$`)
	pyBoolRetExprRe     = regexp.MustCompile(`^(?:bool|isinstance|issubclass|any|all|hasattr|callable)\(|^not\s+|,\s*(?:True|False)\)$|(?:==|!=|<=|>=| and | or | is | in | not in )`)
	sentinelNullTokens  = makeWordSet("None null nil")
	sentinelFalseTokens = makeWordSet("False false")
	sentinelTrueTokens  = makeWordSet("True true")

	pyDeclarativeRules = []lineIdiomRule{
		{re: regexp.MustCompile(`\btype\s*\([^)]+\)\s*(?:==|!=|is\s+not|is)\s*(?:int|float|str|list|dict|tuple|set|bytes|[A-Z][A-Za-z0-9_]*)\b`), format: "%s:%d: avoid 'type(x) ==/is Cls'; use isinstance(x, ...) (with explicit bool check only if ints exclude bool)"},
		{re: regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s+if\s+([A-Za-z_][A-Za-z0-9_]*)\s+is\s+not\s+None\s+else\s+None\b`), sameGroups: 2, format: "%s:%d: redundant '<x> if <x> is not None else None' ternary simplifies directly to <x>"},
		{re: regexp.MustCompile(`\bisinstance\s*\([^)]+\)\s+and\s+not\s+isinstance\s*\([^,]+,\s*bool\s*\)`), minCount: 2, format: "%s:1: repeats 'isinstance(...) and not isinstance(..., bool)' %d times; centralize scalar/bool check once or use type(x) in (int, float)"},
		{re: regexp.MustCompile(`\.get\s*\([^,\n]+,\s*(?:\{\}|\[\])\s*\)`), minCount: 2, format: "%s:1: repeats empty mutable default .get(k, [])/{} %d times; use k in d, .get(k) or (), or collections.defaultdict"},
	}
)

// evaluateDeclarativeIdiomRules runs per-line and module-threshold regex rules over pre-cleaned lines.
func evaluateDeclarativeIdiomRules(relPath string, lines []string, rules []lineIdiomRule) []string {
	var out []string
	counts := make([]int, len(rules))
	for idx, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		for rIdx, r := range rules {
			if matchesIdiomRuleLine(line, r) {
				if r.minCount > 0 {
					counts[rIdx]++
				} else {
					out = append(out, fmt.Sprintf(r.format, relPath, idx+1))
				}
			}
		}
	}
	for rIdx, r := range rules {
		if r.minCount > 0 && counts[rIdx] >= r.minCount {
			out = append(out, fmt.Sprintf(r.format, relPath, counts[rIdx]))
		}
	}
	return out
}

// matchesIdiomRuleLine evaluates one declarative regex rule and backreference group equality on line.
func matchesIdiomRuleLine(line string, r lineIdiomRule) bool {
	if r.guardRe != nil && !r.guardRe.MatchString(line) {
		return false
	}
	if r.sameGroups <= 0 {
		return r.re.MatchString(line)
	}
	sm := r.re.FindStringSubmatch(line)
	if len(sm) < r.sameGroups+1 {
		return false
	}
	for g := 2; g <= r.sameGroups; g++ {
		if sm[g] != sm[1] {
			return false
		}
	}
	return true
}

// stripPyHashComment removes any trailing # comment outside quotes via polyast.
func stripPyHashComment(s string) string {
	if cmt := polyast.ExtractHashComments(s)[0]; cmt != "" {
		return strings.TrimSpace(s[:len(s)-len(cmt)])
	}
	return strings.TrimSpace(s)
}

// scanPythonIdiomSlop checks Go-style error tuples, empty Exception sprawl, and bool-return ceremony.
func scanPythonIdiomSlop(relPath string, lines []string, funcs []pyScopedFunc) []string {
	out := append(scanGoStyleErrorTupleReturns(relPath, funcs), scanEmptyExceptionSprawl(relPath, lines)...)
	for _, fn := range funcs {
		out = append(out, scanFuncRedundantBoolReturns(relPath, fn)...)
	}
	return out
}

// scanGoStyleErrorTupleReturns rejects Go-style (val, err) / (ok, val) tuple returns in Python.
func scanGoStyleErrorTupleReturns(relPath string, funcs []pyScopedFunc) []string {
	var out []string
	for _, fn := range funcs {
		total := max(countBalancedPyTuples(fn.bodyLines, true), countBalancedPyTuples(fn.bodyLines, false))
		if total >= minGoErrTupleReturns {
			out = append(out, fmt.Sprintf("%s:%d: function %s uses Go-style (value, err) tuple returns or (ok, value) status pairs (%d branches); raise a typed exception or return value/None directly", relPath, fn.startLine, fn.name, total))
		}
	}
	return out
}

// countBalancedPyTuples tallies balanced Python 2-tuple returns for None or True/False sentinels.
func countBalancedPyTuples(body []string, checkNone bool) int {
	failHits, okHits := 0, 0
	for _, raw := range body {
		trimmed := strings.TrimSpace(raw)
		if !strings.HasPrefix(trimmed, "return ") {
			continue
		}
		expr := stripPyHashComment(strings.TrimPrefix(trimmed, "return"))
		if inner, closeIdx, ok := polyast.ExtractBalancedParenSpan(expr, 0); ok && closeIdx == len(expr)-1 {
			expr = strings.TrimSpace(inner)
		}
		if parts := polyast.SplitTopLevelComma(expr); len(parts) == 2 {
			df, dok := classifySentinelPair(strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), checkNone)
			failHits += df
			okHits += dok
		}
	}
	if failHits > 0 && okHits > 0 {
		return failHits + okHits
	}
	return 0
}

// classifySentinelPair classifies a 2-element return pair into (failDelta, okDelta) for null/None or bools.
func classifySentinelPair(lhs, rhs string, checkNull bool) (int, int) {
	if lhs == "" || rhs == "" {
		return 0, 0
	}
	if checkNull {
		if sentinelNullTokens[lhs] && !sentinelNullTokens[rhs] {
			return 1, 0
		}
		if sentinelNullTokens[rhs] && !sentinelNullTokens[lhs] {
			return 0, 1
		}
		return 0, 0
	}
	if sentinelFalseTokens[lhs] || sentinelFalseTokens[rhs] {
		return 1, 0
	}
	if sentinelTrueTokens[lhs] || sentinelTrueTokens[rhs] {
		return 0, 1
	}
	return 0, 0
}

// scanEmptyExceptionSprawl flags modules declaring 3 or more empty Error/Exception subclasses.
func scanEmptyExceptionSprawl(relPath string, lines []string) []string {
	emptyCount, firstLine := 0, 0
	for i := 0; i < len(lines); i++ {
		m := pyExceptionClassRe.FindStringSubmatch(lines[i])
		if len(m) != 4 || (!strings.Contains(m[3], "Error") && !strings.Contains(m[3], "Exception")) {
			continue
		}
		end := polyast.FindPythonBlockEnd(lines, i+1, polyast.CountIndent(m[1]))
		if isEmptyPythonClassBody(lines[i+1 : end]) {
			emptyCount++
			if firstLine == 0 {
				firstLine = i + 1
			}
		}
		i = end - 1
	}
	if emptyCount < minEmptyExceptions {
		return nil
	}
	return []string{fmt.Sprintf("%s:%d: module declares %d empty Exception subclasses; consolidate into 1-2 domain exceptions with an error code/kind attribute instead of empty class hierarchies", relPath, firstLine, emptyCount)}
}

// isEmptyPythonClassBody reports whether a class suite only contains docstrings, pass, or ellipsis.
func isEmptyPythonClassBody(body []string) bool {
	execLines := polyast.ExtractPythonExecLines(body)
	for _, stmt := range execLines {
		if c := stripPyHashComment(stmt); c != "" && c != "pass" && c != "..." {
			return false
		}
	}
	return true
}

// scanFuncRedundantBoolReturns flags 'if cond: return True/False' followed directly by its opposite return.
func scanFuncRedundantBoolReturns(relPath string, fn pyScopedFunc) []string {
	var out []string
	body := fn.bodyLines
	for i, raw := range body {
		m := pyIfBoolHeaderRe.FindStringSubmatch(strings.TrimSpace(raw))
		if len(m) != 3 {
			continue
		}
		ifIndent := polyast.CountIndent(raw)
		firstRet, bodyEnd := extractIfSingleBoolReturn(body, i, ifIndent, strings.TrimSpace(m[2]))
		if firstRet != "" && matchesOppositeFollowingReturn(body, bodyEnd, ifIndent, firstRet) {
			out = append(out, fmt.Sprintf("%s:%d: redundant 'if ...: return %s' before opposite boolean return; return bool(<cond>) or not (<cond>) directly", relPath, fn.bodyBaseLine+i+1, firstRet))
		}
	}
	return out
}

// extractIfSingleBoolReturn extracts 'return True|False' from an inline or 1-statement if suite.
func extractIfSingleBoolReturn(body []string, idx, ifIndent int, inlineTail string) (string, int) {
	if inlineTail != "" && !strings.HasPrefix(inlineTail, "#") {
		return parseReturnBoolLiteral(inlineTail), idx + 1
	}
	end := polyast.FindPythonBlockEnd(body, idx+1, ifIndent)
	execLines := polyast.ExtractPythonExecLines(body[idx+1 : end])
	if len(execLines) != 1 {
		return "", end
	}
	return parseReturnBoolLiteral(execLines[0]), end
}

// matchesOppositeFollowingReturn checks whether the next statement or else suite returns opposite/bool.
func matchesOppositeFollowingReturn(body []string, startIdx, ifIndent int, firstRet string) bool {
	want := "True"
	if firstRet == "True" {
		want = "False"
	}
	j := nextSameIndentPyLine(body, startIdx, ifIndent)
	if j < 0 || strings.HasPrefix(strings.TrimSpace(body[j]), "elif ") {
		return false
	}
	t := strings.TrimSpace(body[j])
	if !strings.HasPrefix(t, "else:") {
		return isBoolOppositeOrExpr(t, want)
	}
	if tail := strings.TrimSpace(strings.TrimPrefix(t, "else:")); tail != "" && !strings.HasPrefix(tail, "#") {
		return isBoolOppositeOrExpr(tail, want)
	}
	execLines := polyast.ExtractPythonExecLines(body[j+1 : polyast.FindPythonBlockEnd(body, j+1, ifIndent)])
	return len(execLines) == 1 && isBoolOppositeOrExpr(execLines[0], want)
}

// isBoolOppositeOrExpr reports whether stmt returns want or a boolean predicate expression.
func isBoolOppositeOrExpr(stmt, want string) bool {
	if parseReturnBoolLiteral(stmt) == want {
		return true
	}
	c := stripPyHashComment(stmt)
	expr := strings.TrimSpace(strings.TrimPrefix(c, "return"))
	return strings.HasPrefix(c, "return ") && expr != "True" && expr != "False" && pyBoolRetExprRe.MatchString(strings.TrimSpace(polyast.StripPythonLiterals(expr)))
}

// parseReturnBoolLiteral parses 'return True' or 'return False' statements.
func parseReturnBoolLiteral(stmt string) string {
	if c := stripPyHashComment(stmt); c == "return True" || c == "return False" {
		return c[7:]
	}
	return ""
}

// scanPyExtraIdioms runs else-after-jump, defensive isinstance return sprawl, and Python loop idioms.
func scanPyExtraIdioms(relPath string, lines []string, funcs []pyScopedFunc) []string {
	var out []string
	defensiveReturns := 0
	isRet := func(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "return") }
	for _, fn := range funcs {
		out = append(out, scanSinglePyFuncElseAfterJump(relPath, fn)...)
		for i, raw := range fn.bodyLines {
			c := strings.TrimSpace(polyast.StripPythonLiterals(strings.TrimSpace(raw)))
			if (strings.HasPrefix(c, "if not isinstance(") || strings.HasPrefix(c, "if (not isinstance(")) && pyIfSuiteSatisfies(fn.bodyLines, i, c, isRet) {
				defensiveReturns++
				break
			}
		}
	}
	if defensiveReturns >= 4 {
		out = append(out, fmt.Sprintf("%s:1: module repeats 'if not isinstance(...): return ...' across %d functions; consolidate per-field validation into a declarative schema table or boundary validator (Law 6)", relPath, defensiveReturns))
	}
	cleanLines := make([]string, len(lines))
	for i, raw := range lines {
		cleanLines[i] = strings.TrimSpace(polyast.StripPythonLiterals(strings.TrimSpace(raw)))
	}
	out = append(out, evaluateDeclarativeIdiomRules(relPath, cleanLines, pyDeclarativeRules)...)
	for i, cleaned := range cleanLines {
		if msg := matchPyLoopOrDictIdiomAt(relPath, lines, i, cleaned); cleaned != "" && msg != "" {
			out = append(out, msg)
		}
	}
	return out
}

// scanSinglePyFuncElseAfterJump flags redundant else clauses immediately following a jump suite.
func scanSinglePyFuncElseAfterJump(relPath string, fn pyScopedFunc) []string {
	var out []string
	body := fn.bodyLines
	for i, raw := range body {
		t := strings.TrimSpace(raw)
		if !strings.HasPrefix(t, "if ") && !strings.HasPrefix(t, "elif ") {
			continue
		}
		col := polyast.CountIndent(raw)
		if end := polyast.FindPythonBlockEnd(body, i+1, col); end < len(body) && pythonIfBlockEndsInJump(body[i:end]) {
			if j := nextSameIndentPyLine(body, end, col); j >= 0 && strings.HasPrefix(strings.TrimSpace(body[j]), "else:") {
				out = append(out, fmt.Sprintf("%s:%d: unnecessary 'else' after return/raise/break; flatten following block instead of nesting else", relPath, fn.bodyBaseLine+j+1))
			}
		}
	}
	return out
}

// nextSameIndentPyLine returns the index of the next non-blank line at wantIndent, or -1.
func nextSameIndentPyLine(body []string, start, wantIndent int) int {
	for j := start; j < len(body); j++ {
		if nt := strings.TrimSpace(body[j]); nt != "" && !strings.HasPrefix(nt, "#") {
			if col := polyast.CountIndent(body[j]); col > wantIndent {
				continue
			} else if col == wantIndent {
				return j
			}
			return -1
		}
	}
	return -1
}

// matchPyLoopOrDictIdiomAt detects 3-line setdefault, dict.update, and list-append loops.
func matchPyLoopOrDictIdiomAt(relPath string, lines []string, idx int, cleaned string) string {
	if idx+1 < len(lines) {
		if dm := pyDictCopyForRe.FindStringSubmatch(lines[idx]); len(dm) == 3 && strings.Contains(strings.TrimSpace(lines[idx+1]), "["+dm[1]+"] = "+dm[2]) && !hasDeeperPyLine(lines, idx+2, polyast.CountIndent(lines[idx])) {
			return fmt.Sprintf("%s:%d: verbose dict copy loop; use target.update(src)", relPath, idx+1)
		}
	}
	if idx+2 >= len(lines) {
		return ""
	}
	if nm := pyNotInDictIfRe.FindStringSubmatch(lines[idx]); len(nm) == 4 && strings.HasPrefix(strings.TrimSpace(lines[idx+1]), nm[3]+"["+nm[2]+"] = []") && strings.HasPrefix(strings.TrimSpace(lines[idx+2]), nm[3]+"["+nm[2]+"].append(") {
		return fmt.Sprintf("%s:%d: manual 'if k not in d: d[k] = []; d[k].append(...)'; use d.setdefault(k, []).append(...) or collections.defaultdict(list)", relPath, idx+1)
	}
	if am := pyEmptyListAssignRe.FindStringSubmatch(cleaned); len(am) == 2 && pyForInLineRe.MatchString(lines[idx+1]) && strings.HasPrefix(strings.TrimSpace(lines[idx+2]), am[1]+".append(") && !hasDeeperPyLine(lines, idx+3, polyast.CountIndent(lines[idx+1])) {
		return fmt.Sprintf("%s:%d: verbose list append loop; replace with a list comprehension [%s]", relPath, idx+1, am[1])
	}
	return ""
}

// hasDeeperPyLine reports whether the next non-blank line remains indented deeper than indent.
func hasDeeperPyLine(lines []string, start, indent int) bool {
	for j := start; j < len(lines); j++ {
		if t := strings.TrimSpace(lines[j]); t != "" && !strings.HasPrefix(t, "#") {
			return polyast.CountIndent(lines[j]) > indent
		}
	}
	return false
}
