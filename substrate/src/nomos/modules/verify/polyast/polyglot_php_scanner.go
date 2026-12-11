package polyast

import (
	"regexp"
	"strings"
)

var (
	phpFuncRegex    = regexp.MustCompile(`(?m)^\s*(?:(?:public|protected|private|static|abstract|final)\s+)*function\s+&?\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*\(`)
	phpHeredocOpen  = regexp.MustCompile(`<<<[ \t]*['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?[ \t]*\r?$`)
	phpBranchTokens = extendBranchTokens("elseif (", "elseif(", "foreach (", "foreach(")
	phpDocPrefixes  = []string{"/**", "/*", "//", "#"}
	phpShimMarkers  = []string{"throw new \\BadMethodCallException", "throw new BadMethodCallException", "throw new \\LogicException(\"not implemented"}
)

type phpLineScanState struct {
	inBlock bool
	quote   byte
}

// scanPHP parses pure or mixed-template PHP source into FunctionMetric records without CGo.
func scanPHP(filePath string, content []byte) ([]FunctionMetric, error) {
	cleaned := stripPHPSource(string(content))
	origLines := strings.Split(string(content), "\n")
	cleanLines := strings.Split(cleaned, "\n")
	spans := collectPHPFuncSpans(cleanLines)
	metrics := make([]FunctionMetric, 0, len(spans))
	spec := braceScanSpec{
		langName:    langPHP,
		funcRegex:   phpFuncRegex,
		docPrefixes: phpDocPrefixes,
		branchToks:  phpBranchTokens,
		shimMarkers: phpShimMarkers,
	}
	for _, sp := range spans {
		metrics = append(metrics, buildPHPFuncMetric(spec, filePath, origLines, cleanLines, spans, sp))
	}
	return metrics, nil
}

func buildPHPFuncMetric(spec braceScanSpec, filePath string, origLines, cleanLines []string, spans []funcSpan, sp funcSpan) FunctionMetric {
	masked := maskNestedLines(cleanLines, sp.startIdx, sp.endIdx, spans)
	origBody := origLines[sp.startIdx : sp.endIdx+1]
	header := strings.Join(cleanLines[sp.startIdx:sp.headerEnd+1], " ")
	loc := effectiveFuncLOC(sp, spans)
	deep := computePolyglotDeepMetrics(langPHP, sp.name, header, masked, loc)
	return FunctionMetric{
		File:           filePath,
		Line:           sp.startIdx + 1,
		Name:           sp.name,
		Complexity:     calculateBranchCount(masked, spec.branchToks),
		Cognitive:      deep.Cognitive,
		MaxNesting:     deep.MaxNesting,
		NPath:          deep.NPath,
		Exits:          deep.Exits,
		TrivialWrapper: deep.TrivialWrapper,
		LOC:            loc,
		Documented:     checkPrecedingDoc(origLines, sp.startIdx, spec.docPrefixes...),
		EmptyBlock:     isBraceEmpty(origBody, spec.shimMarkers...),
	}
}

func collectPHPFuncSpans(cleanLines []string) []funcSpan {
	var spans []funcSpan
	skipUntilHeader := -1
	for i := 0; i < len(cleanLines); i++ {
		if i <= skipUntilHeader || strings.TrimSpace(cleanLines[i]) == "" {
			continue
		}
		header, headerEnd := collapseHeaderLines(cleanLines, i)
		m := phpFuncRegex.FindStringSubmatch(header)
		if len(m) < 2 || tsControlKeywords[m[1]] || !phpHeaderHasBodyBrace(header, headerEnd, cleanLines) {
			continue
		}
		_, endIdx := extractBraceBody(cleanLines, i)
		skipUntilHeader = headerEnd
		spans = append(spans, funcSpan{name: m[1], startIdx: i, headerEnd: headerEnd, endIdx: endIdx})
	}
	return spans
}

func phpHeaderHasBodyBrace(header string, headerEnd int, cleanLines []string) bool {
	openBrace := strings.IndexByte(header, '{')
	semi := strings.IndexByte(header, ';')
	if semi >= 0 && (openBrace < 0 || semi < openBrace) {
		return false
	}
	if openBrace >= 0 {
		return true
	}
	return headerEnd+1 < len(cleanLines) && strings.HasPrefix(strings.TrimSpace(cleanLines[headerEnd+1]), "{")
}

// stripPHPSource preserves exact line counts while blanking non-PHP HTML, strings, heredocs, and comments.
func stripPHPSource(src string) string {
	phpOnly := maskNonPHPTemplateRegions(src)
	lines := strings.Split(phpOnly, "\n")
	out := make([]string, len(lines))
	inBlockComment := false
	heredocEnd := ""
	for i, line := range lines {
		if heredocEnd != "" {
			if strings.HasPrefix(strings.TrimLeft(line, " \t"), heredocEnd) {
				heredocEnd = ""
			}
			continue
		}
		out[i], inBlockComment, heredocEnd = stripPHPLine(line, inBlockComment)
	}
	return strings.Join(out, "\n")
}

func maskNonPHPTemplateRegions(src string) string {
	if !strings.Contains(src, "<?") {
		return src
	}
	var b strings.Builder
	b.Grow(len(src))
	inPHP := false
	for i := 0; i < len(src); i++ {
		if !inPHP {
			if adv := matchPHPOpenTag(src, i); adv > 0 {
				inPHP = true
				b.WriteString(strings.Repeat(" ", adv))
				i += adv - 1
				continue
			}
			writePreservingNewline(&b, src[i])
			continue
		}
		if src[i] == '?' && i+1 < len(src) && src[i+1] == '>' {
			inPHP = false
			b.WriteString("  ")
			i++
			continue
		}
		b.WriteByte(src[i])
	}
	return b.String()
}

func matchPHPOpenTag(src string, i int) int {
	if src[i] != '<' || i+1 >= len(src) || src[i+1] != '?' {
		return 0
	}
	if i+4 < len(src) && strings.EqualFold(src[i+2:i+5], "php") {
		return 5
	}
	return 2
}

func writePreservingNewline(b *strings.Builder, ch byte) {
	if ch == '\n' {
		b.WriteByte('\n')
		return
	}
	b.WriteByte(' ')
}

func stripPHPLine(line string, inBlock bool) (string, bool, string) {
	var b strings.Builder
	b.Grow(len(line))
	st := phpLineScanState{inBlock: inBlock}
	for i := 0; i < len(line); i++ {
		if adv, consumed := consumePHPCommentOrQuote(line, i, &st, &b); consumed {
			i += adv
			continue
		}
		if isPHPLineCommentStart(line, i) {
			break
		}
		if tag := matchPHPHeredocTag(line, i); tag != "" {
			return b.String(), false, tag
		}
		b.WriteByte(line[i])
	}
	return b.String(), st.inBlock, ""
}

func consumePHPCommentOrQuote(line string, i int, st *phpLineScanState, b *strings.Builder) (int, bool) {
	ch := line[i]
	if st.inBlock {
		if ch == '*' && i+1 < len(line) && line[i+1] == '/' {
			st.inBlock = false
			return 1, true
		}
		return 0, true
	}
	if st.quote != 0 {
		if ch == '\\' && i+1 < len(line) {
			return 1, true
		}
		if ch == st.quote {
			st.quote = 0
		}
		return 0, true
	}
	if ch == '/' && i+1 < len(line) && line[i+1] == '*' {
		st.inBlock = true
		return 1, true
	}
	if ch == '\'' || ch == '"' {
		st.quote = ch
		b.WriteString(`""`)
		return 0, true
	}
	return 0, false
}

func isPHPLineCommentStart(line string, i int) bool {
	if line[i] == '/' && i+1 < len(line) && line[i+1] == '/' {
		return true
	}
	return line[i] == '#' && (i+1 >= len(line) || line[i+1] != '[')
}

func matchPHPHeredocTag(line string, i int) string {
	if line[i] != '<' || i+2 >= len(line) || line[i+1] != '<' || line[i+2] != '<' {
		return ""
	}
	if m := phpHeredocOpen.FindStringSubmatch(line[i:]); len(m) == 2 {
		return m[1]
	}
	return ""
}
