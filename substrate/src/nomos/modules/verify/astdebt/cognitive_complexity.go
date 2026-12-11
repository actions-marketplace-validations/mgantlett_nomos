package astdebt

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

const (
	// MaxFunctionCognitiveComplexity defines the statutory upper bound on Python/Ruby indent-language cognitive complexity (@intent polyglot_ast_gate_spec.md).
	MaxFunctionCognitiveComplexity = 10
	// MaxBraceCognitiveComplexity defines the statutory upper bound on brace-language cognitive complexity (@intent polyglot_ast_gate_spec.md).
	MaxBraceCognitiveComplexity = 15
	// MaxPolyglotCyclomaticComplexity defines the default statutory upper bound on Python/Ruby indent-language cyclomatic complexity (@intent polyglot_ast_gate_spec.md).
	MaxPolyglotCyclomaticComplexity = 10

	ExtGo        = ".go"
	ExtPy        = ".py"
	ExtTS        = ".ts"
	ExtTSX       = ".tsx"
	ExtJS        = ".js"
	ExtJSX       = ".jsx"
	ExtMJS       = ".mjs"
	ExtCJS       = ".cjs"
	ExtSvelte    = ".svelte"
	ExtRB        = ".rb"
	ExtRake      = ".rake"
	ExtRS        = ".rs"
	ExtC         = ".c"
	ExtH         = ".h"
	ExtCPP       = ".cpp"
	ExtCC        = ".cc"
	ExtCXX       = ".cxx"
	ExtHPP       = ".hpp"
	ExtJava      = ".java"
	ExtKT        = ".kt"
	ExtKTS       = ".kts"
	ExtCS        = ".cs"
	ExtPHP       = ".php"
	ExtPHTML     = ".phtml"
	DirTest      = "test"
	DirTests     = "tests"
	DirSpec      = "spec"
	DirCoverage  = "coverage"
	PrefixPyTest = "test_"
	SuffixGoTest = "_test.go"
	SuffixPyTest = "_test.py"
)

var (
	cogPyFuncHeaderRe    = regexp.MustCompile(`^(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	cogBraceFuncHeaderRe = regexp.MustCompile(`^(?:(?:pub(?:\([^)]*\))?\s+|export\s+|public\s+|private\s+|protected\s+|internal\s+|static\s+|async\s+|virtual\s+|override\s+|final\s+)*)(?:(?:function|fn)\s+([A-Za-z_][A-Za-z0-9_]*)|([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^>]*>)?)\s*\(`)
	cogIndentBranchRe    = regexp.MustCompile(`^(if|elif|elsif|else|for|while|except|rescue|match)\b`)
	cogBraceBranchRe     = regexp.MustCompile(`^(else\s+if|if|else|for|foreach|while|catch|switch|match)\b`)
	cogPyBoolTokenRe     = regexp.MustCompile(`\b(and|or)\b`)
	cogBraceBoolTokenRe  = regexp.MustCompile(`(&&|\|\|)`)
	cogPyWordIfRe        = regexp.MustCompile(`\bif\b`)
	cogPyWordElseRe      = regexp.MustCompile(`\belse\b`)
	cogPyCompForRe       = regexp.MustCompile(`\bfor\b[^\n:]*\bin\b`)
)

// MinInt returns the smaller of two integer values.
func MinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// IsJSFamilyExt reports whether ext belongs to JavaScript, TypeScript, or Svelte sources.
func IsJSFamilyExt(ext string) bool {
	switch ext {
	case ExtTS, ExtTSX, ExtJS, ExtJSX, ExtMJS, ExtCJS, ExtSvelte:
		return true
	default:
		return false
	}
}

// makeWordSet builds a fast string lookup set from whitespace-delimited tokens.
func makeWordSet(words string) map[string]bool {
	fields := strings.Fields(words)
	set := make(map[string]bool, len(fields))
	for _, w := range fields {
		set[w] = true
	}
	return set
}

// isIndentComplexityExt reports whether filePath uses Python or Ruby indentation-delimited blocks.
func isIndentComplexityExt(filePath string) bool {
	ext := strings.ToLower(filepath.Ext(filePath))
	return ext == ExtPy || ext == ExtRB || ext == ExtRake
}

// DefaultMaxCognitiveComplexity returns 10 for Python/Ruby indent languages and 15 for brace languages (@intent polyglot_ast_gate_spec.md).
func DefaultMaxCognitiveComplexity(filePath string) int {
	if isIndentComplexityExt(filePath) {
		return MaxFunctionCognitiveComplexity
	}
	return MaxBraceCognitiveComplexity
}

// EffectiveMaxComplexity returns MaxPolyglotCyclomaticComplexity (10) for Python/Ruby indent files when configured equals Go default (15) (@intent polyglot_ast_gate_spec.md).
func EffectiveMaxComplexity(filePath string, configured int) int {
	def := DefaultThresholds().MaxComplexity
	if configured <= 0 {
		configured = def
	}
	if !isIndentComplexityExt(filePath) || configured != def {
		return configured
	}
	return MaxPolyglotCyclomaticComplexity
}

// EvaluatePolyglotCognitiveViolations flags non-test polyglot functions whose nesting-weighted cognitive complexity exceeds maxCog (@intent polyglot_ast_gate_spec.md).
func EvaluatePolyglotCognitiveViolations(relPath string, src []byte, maxCog int) []string {
	if len(src) == 0 || !isCognitiveCheckableFile(relPath) {
		return nil
	}
	if maxCog <= 0 {
		maxCog = DefaultMaxCognitiveComplexity(relPath)
	}
	var out []string
	for _, fn := range analyzePolyglotCognitiveScores(relPath, string(src)) {
		if fn.score > maxCog {
			out = append(out, fmt.Sprintf(
				"%s:%d: function %s cognitive complexity %d exceeds max %d; flatten nested control flow or extract a focused helper",
				relPath, fn.startLine, fn.name, fn.score, maxCog,
			))
		}
	}
	return out
}

// MaxFileCognitiveComplexity returns the highest per-function cognitive complexity in a polyglot source file (@intent polyglot_ast_gate_spec.md).
func MaxFileCognitiveComplexity(relPath string, src []byte) int {
	if len(src) == 0 || !isCognitiveCheckableFile(relPath) {
		return 0
	}
	best := 0
	for _, fn := range analyzePolyglotCognitiveScores(relPath, string(src)) {
		if fn.score > best {
			best = fn.score
		}
	}
	return best
}

// isCognitiveCheckableFile reports whether relPath is a non-Go, non-test polyglot source file.
func isCognitiveCheckableFile(relPath string) bool {
	ext := strings.ToLower(filepath.Ext(relPath))
	if ext == ExtGo || !isPolyglotNestingExt(ext) {
		return false
	}
	lower := strings.ToLower(filepath.ToSlash(relPath))
	base := filepath.Base(lower)
	return !isPythonTestRelPath(lower) && !strings.HasSuffix(lower, "_test"+ext) &&
		!strings.Contains(base, ".test.") && !strings.Contains(base, ".spec.")
}

type cogFuncScore struct {
	name      string
	startLine int
	score     int
}

// analyzePolyglotCognitiveScores dispatches indentation or brace cognitive complexity scoring.
func analyzePolyglotCognitiveScores(relPath, text string) []cogFuncScore {
	if isIndentComplexityExt(relPath) {
		return scoreIndentCognitiveFuncs(text)
	}
	return scoreBraceCognitiveFuncs(text)
}

type braceCogState struct {
	results       []cogFuncScore
	curName       string
	curStart      int
	curScore      int
	funcDepth     int
	braceDepth    int
	controlBraces []int
}

// scoreBraceCognitiveFuncs computes cognitive complexity scores across brace-language functions.
func scoreBraceCognitiveFuncs(text string) []cogFuncScore {
	st := &braceCogState{funcDepth: -1}
	cleaned := polyast.StripCLikeLiterals(text, true)
	for idx, line := range strings.Split(cleaned, "\n") {
		st.step(idx+1, strings.TrimSpace(line))
	}
	st.flush()
	return st.results
}

// flush appends any active brace function score and resets tracking state.
func (s *braceCogState) flush() {
	if s.funcDepth < 0 {
		return
	}
	s.results = append(s.results, cogFuncScore{name: s.curName, startLine: s.curStart, score: s.curScore})
	s.curName, s.curStart, s.curScore, s.funcDepth = "", 0, 0, -1
	s.controlBraces = s.controlBraces[:0]
}

// step updates brace depth and branch weights for one stripped source line.
func (s *braceCogState) step(lineNum int, trimmed string) {
	opens, closes := strings.Count(trimmed, "{"), strings.Count(trimmed, "}")
	if s.funcDepth < 0 && opens > closes {
		if name := extractBraceFuncName(trimmed); name != "" {
			s.curName, s.curStart, s.curScore, s.funcDepth = name, lineNum, 0, s.braceDepth+1
		}
	} else if s.funcDepth >= 0 && trimmed != "" {
		s.scoreLineInsideFunc(trimmed, opens > closes)
	}
	s.braceDepth = max(s.braceDepth+opens-closes, 0)
	if s.funcDepth >= 0 && s.braceDepth < s.funcDepth {
		s.flush()
		return
	}
	s.controlBraces = trimControlBraces(s.controlBraces, s.braceDepth)
}

// scoreLineInsideFunc increments cognitive complexity for branches and boolean operator runs.
func (s *braceCogState) scoreLineInsideFunc(trimmed string, opensBlock bool) {
	if bm := cogBraceBranchRe.FindStringSubmatch(trimmed); len(bm) == 2 {
		if strings.HasPrefix(bm[1], "else") {
			s.curScore++
		} else {
			s.curScore += 1 + len(s.controlBraces)
		}
		if opensBlock {
			s.controlBraces = append(s.controlBraces, s.braceDepth+1)
		}
	}
	s.curScore += countCogBooleanRuns(cogBraceBoolTokenRe, trimmed)
}

// extractBraceFuncName extracts a function or method name from a brace header line.
func extractBraceFuncName(trimmed string) string {
	m := cogBraceFuncHeaderRe.FindStringSubmatch(trimmed)
	if len(m) != 3 {
		return ""
	}
	name := m[1]
	if name == "" {
		name = m[2]
	}
	if name == "" || nonFuncControlKeywords[name] {
		return ""
	}
	return name
}

// countCogBooleanRuns counts alternating boolean operator sequences on a stripped line.
func countCogBooleanRuns(re *regexp.Regexp, line string) int {
	matches := re.FindAllString(line, -1)
	runs, prev := 0, ""
	for _, op := range matches {
		if op != prev {
			runs++
			prev = op
		}
	}
	return runs
}

type indentCogState struct {
	results    []cogFuncScore
	curName    string
	curStart   int
	curScore   int
	baseIndent int
	stack      []int
	inDocDelim string
}

// flush appends any active indentation-delimited function score and resets state.
func (s *indentCogState) flush() {
	if s.baseIndent < 0 {
		return
	}
	s.results = append(s.results, cogFuncScore{name: s.curName, startLine: s.curStart, score: s.curScore})
	s.curName, s.curStart, s.curScore, s.baseIndent = "", 0, 0, -1
	s.stack = s.stack[:0]
}

// scoreIndentCognitiveFuncs computes cognitive complexity scores across Python/Ruby functions.
func scoreIndentCognitiveFuncs(text string) []cogFuncScore {
	st := &indentCogState{baseIndent: -1}
	for idx, rawLine := range strings.Split(text, "\n") {
		st.step(idx+1, rawLine)
	}
	st.flush()
	return st.results
}

// step updates indentation stack and branch weights for one Python/Ruby source line.
func (s *indentCogState) step(lineNum int, rawLine string) {
	trimmed := strings.TrimSpace(rawLine)
	if trimmed != "" {
		skip, nextDelim := polyast.StepPyDocDelim(trimmed, s.inDocDelim, nil)
		s.inDocDelim = nextDelim
		if skip {
			return
		}
	}
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return
	}
	indent := polyast.CountIndent(rawLine)
	if indent <= s.baseIndent && s.baseIndent >= 0 {
		s.flush()
	}
	if m := cogPyFuncHeaderRe.FindStringSubmatch(trimmed); len(m) == 2 {
		if s.baseIndent < 0 {
			s.curName, s.curStart, s.curScore, s.baseIndent = m[1], lineNum, 0, indent
		} else {
			s.curScore += 1 + len(s.stack)
			s.stack = append(s.stack, indent)
		}
		return
	}
	if s.baseIndent < 0 {
		return
	}
	s.stack = trimIndentStack(s.stack, indent)
	cleaned := strings.TrimSpace(polyast.StripPythonLiterals(trimmed))
	if bm := cogIndentBranchRe.FindStringSubmatch(cleaned); len(bm) == 2 {
		s.applyIndentBranch(bm[1], indent, cleaned)
		return
	}
	s.curScore += countCogBooleanRuns(cogPyBoolTokenRe, cleaned) + scoreInlinePyConstructs(cleaned, len(s.stack))
}

// applyIndentBranch weights indent-delimited control statements and inline ternaries/comprehensions.
func (s *indentCogState) applyIndentBranch(kw string, indent int, cleaned string) {
	if (kw == "elif" || kw == "elsif" || kw == "else") && len(s.stack) == 0 {
		s.curScore++
	} else if kw == "elif" || kw == "elsif" || kw == "else" {
		s.curScore += 2 + len(s.stack)
	} else {
		s.curScore += 1 + len(s.stack)
	}
	s.stack = append(s.stack, indent)
	inlineTail := strings.TrimSpace(strings.TrimPrefix(cleaned, kw))
	s.curScore += countCogBooleanRuns(cogPyBoolTokenRe, cleaned) + scoreInlinePyConstructs(inlineTail, len(s.stack))
}

// scoreInlinePyConstructs weights Python conditional expressions and comprehension filters.
func scoreInlinePyConstructs(tail string, depth int) int {
	if tail == "" {
		return 0
	}
	ternaries := len(cogPyWordElseRe.FindAllStringIndex(tail, -1))
	compFilters := 0
	if cogPyCompForRe.MatchString(tail) {
		if totalIfs := len(cogPyWordIfRe.FindAllStringIndex(tail, -1)); totalIfs > ternaries {
			compFilters = totalIfs - ternaries
		}
	}
	return (ternaries + compFilters) * (1 + depth)
}
