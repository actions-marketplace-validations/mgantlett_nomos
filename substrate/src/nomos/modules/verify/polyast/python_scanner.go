package polyast

import (
	"regexp"
	"strings"
)

// PyFuncBlock captures a parsed Python def header, indentation, body lines, and decorator/fossil metadata.
type PyFuncBlock struct {
	Name          string
	Indent        int
	StartLine     int
	SigEndIdx     int
	BodyLines     []string
	Decorated     bool
	HasFossilNote bool
}

var (
	pyFuncRegex        = regexp.MustCompile(`^([ \t]*)(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	pyBranchWordRe     = regexp.MustCompile(`\b(?:if|elif|for|while|except|case|and|or)\b`)
	pyFossilNoteRe     = regexp.MustCompile(`(?i)\b(?:compatibility|backwards?[- ]compatible|legacy|deprecated|checkpoint)\b`)
	pyExemptDecorators = []string{
		"@property", "@abstractmethod", "@abc.abstractmethod", "@overload", "@typing.overload", "@override",
		"@cached_property", "@functools.cached_property", "@app.", "@router.", "@bp.", "@click.", "@pytest.", "@fixture",
	}
)

// CountIndent computes visual indentation column width using 4-space tab stops.
func CountIndent(line string) int {
	indent := 0
	for _, ch := range line {
		if ch == ' ' {
			indent++
		} else if ch == '\t' {
			indent += 4
		} else {
			break
		}
	}
	return indent
}

// FindPythonBlockEnd returns the first line index dedented back to or past headerIndent.
func FindPythonBlockEnd(lines []string, startIdx, headerIndent int) int {
	for j := startIdx; j < len(lines); j++ {
		if t := strings.TrimSpace(lines[j]); t != "" && !strings.HasPrefix(t, "#") && CountIndent(lines[j]) <= headerIndent {
			return j
		}
	}
	return len(lines)
}

// AdvancePySignatureEnd locates the closing signature line containing the trailing suite colon.
func AdvancePySignatureEnd(lines []string, startIdx int) int {
	depth := 0
	for i := startIdx; i < len(lines); i++ {
		for _, ch := range lines[i] {
			if ch == '(' {
				depth++
			} else if ch == ')' && depth > 0 {
				depth--
			}
		}
		if depth <= 0 && strings.Contains(lines[i], ":") {
			return i
		}
	}
	return startIdx
}

// StepPyDocDelim tracks triple-quote docstring spans and # comments on trimmed lines.
func StepPyDocDelim(trimmed, inDoc string, onText func(string)) (bool, string) {
	notify := func() {
		if onText != nil {
			onText(trimmed)
		}
	}
	if inDoc != "" {
		notify()
		if strings.Contains(trimmed, inDoc) {
			return true, ""
		}
		return true, inDoc
	}
	if strings.HasPrefix(trimmed, "#") {
		notify()
		return true, ""
	}
	if strings.HasPrefix(trimmed, `"""`) || strings.HasPrefix(trimmed, `'''`) {
		notify()
		if delim := trimmed[:3]; strings.Count(trimmed, delim) < 2 {
			return true, delim
		}
		return true, ""
	}
	return false, ""
}

// ExtractPythonExecBody strips docstrings and comments while reporting compatibility fossil notes.
func ExtractPythonExecBody(bodyLines []string) ([]string, bool) {
	var exec []string
	inDoc, hasFossil := "", false
	markFossil := func(t string) { hasFossil = hasFossil || pyFossilNoteRe.MatchString(t) }
	for _, raw := range bodyLines {
		if t := strings.TrimSpace(raw); t != "" {
			if skip, nextDoc := StepPyDocDelim(t, inDoc, markFossil); skip {
				inDoc = nextDoc
			} else {
				exec = append(exec, t)
			}
		}
	}
	return exec, hasFossil
}

// ExtractPythonExecLines returns uncommented executable statements inside a Python suite.
func ExtractPythonExecLines(bodyLines []string) []string {
	execLines, hasFossil := ExtractPythonExecBody(bodyLines)
	if hasFossil && len(execLines) == 0 {
		return nil
	}
	return execLines
}

// ParsePythonFuncBlocks extracts Python def blocks along with signature span and leading metadata.
func ParsePythonFuncBlocks(text string) []PyFuncBlock {
	lines := strings.Split(text, "\n")
	var blocks []PyFuncBlock
	for i, line := range lines {
		m := pyFuncRegex.FindStringSubmatchIndex(line)
		if len(m) != 6 {
			continue
		}
		indent, name, openParen := CountIndent(line[m[2]:m[3]]), line[m[4]:m[5]], m[1]-1
		sigEnd := AdvancePySignatureEnd(lines, i)
		decorated, leadFossil := inspectPrecedingPyDefMeta(lines, i)
		if tail := extractPyInlineTail(lines[sigEnd], openParen); sigEnd == i && tail != "" {
			blocks = append(blocks, PyFuncBlock{Name: name, Indent: indent, StartLine: i + 1, SigEndIdx: i, BodyLines: []string{tail}, Decorated: decorated, HasFossilNote: leadFossil})
		} else {
			blocks = append(blocks, PyFuncBlock{Name: name, Indent: indent, StartLine: i + 1, SigEndIdx: sigEnd, BodyLines: lines[sigEnd+1 : FindPythonBlockEnd(lines, sigEnd+1, indent)], Decorated: decorated, HasFossilNote: leadFossil})
		}
	}
	return blocks
}

// inspectPrecedingPyDefMeta scans comments and decorators immediately above a Python def.
func inspectPrecedingPyDefMeta(lines []string, idx int) (bool, bool) {
	decorated, leadFossil := false, false
	for j := idx - 1; j >= 0; j-- {
		t := strings.TrimSpace(lines[j])
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "#") {
			leadFossil = leadFossil || pyFossilNoteRe.MatchString(t)
			continue
		}
		if !strings.HasPrefix(t, "@") {
			break
		}
		lower := strings.ToLower(t)
		for _, pfx := range pyExemptDecorators {
			decorated = decorated || strings.HasPrefix(lower, pfx)
		}
	}
	return decorated, leadFossil
}

// extractPyInlineTail extracts single-line def suite text after the signature colon.
func extractPyInlineTail(line string, openParen int) string {
	if _, closeIdx, ok := ExtractBalancedParenSpan(line, openParen); ok {
		if colon := strings.IndexByte(line[closeIdx:], ':'); colon >= 0 {
			if tail := strings.TrimSpace(line[closeIdx+colon+1:]); tail != "" && !strings.HasPrefix(tail, "#") {
				return tail
			}
		}
	}
	return ""
}

// scanPython extracts per-function complexity, LOC, docstring, and stub metrics from Python source.
func scanPython(filePath string, content []byte) ([]FunctionMetric, error) {
	if err := ValidatePythonSyntax(filePath, content); err != nil {
		return nil, err
	}
	origLines := strings.Split(string(content), "\n")
	cleanLines := strings.Split(StripPythonLiterals(string(content)), "\n")
	spans := collectPyFuncSpans(origLines, cleanLines)
	metrics := make([]FunctionMetric, 0, len(spans))
	for _, sp := range spans {
		maskedBody := maskNestedLines(cleanLines, sp.headerEnd+1, sp.endIdx, spans)
		origBody := origLines[sp.headerEnd+1 : sp.endIdx+1]
		cleanBody := cleanLines[sp.headerEnd+1 : sp.endIdx+1]
		loc := sp.endIdx - sp.startIdx + 1
		deep := computePolyglotDeepMetrics("python", sp.name, cleanLines[sp.startIdx], maskedBody, loc)
		metrics = append(metrics, FunctionMetric{
			File: filePath, Line: sp.startIdx + 1, Name: sp.name,
			Complexity: calculatePyComplexity(maskedBody), Cognitive: deep.Cognitive,
			MaxNesting: deep.MaxNesting, NPath: deep.NPath, Exits: deep.Exits,
			TrivialWrapper: deep.TrivialWrapper, LOC: loc,
			Documented: checkPyDoc(origLines, sp.startIdx, sp.headerEnd),
			EmptyBlock: isPyEmptyCleanBody(origBody, cleanBody),
		})
	}
	return metrics, nil
}

// collectPyFuncSpans extracts function spans across stripped Python lines.
func collectPyFuncSpans(origLines, cleanLines []string) []funcSpan {
	var spans []funcSpan
	for i, cleanLine := range cleanLines {
		match := pyFuncRegex.FindStringSubmatch(cleanLine)
		if len(match) < 3 {
			continue
		}
		baseIndent := CountIndent(cleanLine)
		sigEndIdx := AdvancePySignatureEnd(cleanLines, i)
		spans = append(spans, funcSpan{name: match[2], startIdx: i, headerEnd: sigEndIdx, endIdx: findPyBodyEnd(origLines, cleanLines, sigEndIdx, baseIndent)})
	}
	return spans
}

// findPyBodyEnd locates the final indented line of a Python function body.
func findPyBodyEnd(origLines, cleanLines []string, sigEndIdx, baseIndent int) int {
	endIdx := sigEndIdx
	for i := sigEndIdx + 1; i < len(cleanLines); i++ {
		if strings.TrimSpace(cleanLines[i]) == "" {
			if i < len(origLines) {
				if to := strings.TrimSpace(origLines[i]); to != "" && (!strings.HasPrefix(to, "#") || CountIndent(origLines[i]) > baseIndent) {
					endIdx = i
				}
			}
			continue
		}
		if CountIndent(cleanLines[i]) <= baseIndent {
			break
		}
		endIdx = i
	}
	return endIdx
}

// checkPyDoc reports whether a Python function has a preceding # comment or leading docstring.
func checkPyDoc(lines []string, startIdx, sigEndIdx int) bool {
	for idx := startIdx - 1; idx >= 0 && startIdx-idx <= 3; idx-- {
		trimmed := strings.TrimSpace(lines[idx])
		if strings.HasPrefix(trimmed, "#") {
			return true
		}
		if trimmed == "" || !strings.HasPrefix(trimmed, "@") {
			break
		}
	}
	if sigEndIdx+1 < len(lines) {
		next := strings.TrimSpace(lines[sigEndIdx+1])
		return strings.HasPrefix(next, `"""`) || strings.HasPrefix(next, `'''`) || strings.HasPrefix(next, `r"""`)
	}
	return false
}

// calculatePyComplexity computes McCabe complexity across masked Python body lines.
func calculatePyComplexity(cleanBodyLines []string) int {
	if len(cleanBodyLines) == 0 {
		return 1
	}
	return 1 + len(pyBranchWordRe.FindAllStringIndex(strings.Join(cleanBodyLines, "\n"), -1))
}

// isPyEmptyCleanBody reports whether a Python body contains only pass, ellipsis, or NotImplementedError.
func isPyEmptyCleanBody(origBody, cleanBody []string) bool {
	if len(cleanBody) == 0 {
		return len(origBody) == 0
	}
	for _, line := range cleanBody {
		if t := strings.TrimSpace(line); t != "" {
			return t == "pass" || t == "..." || strings.HasPrefix(t, "raise NotImplementedError")
		}
	}
	return true
}
