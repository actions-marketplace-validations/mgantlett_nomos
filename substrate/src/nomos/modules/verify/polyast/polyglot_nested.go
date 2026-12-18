package polyast

import "strings"

type funcSpan struct {
	name       string
	startIdx   int
	headerEnd  int
	endIdx     int
	bodyLine   int
	bodyCol    int
	isExprBody bool
}

func maskNestedLines(lines []string, outerStart, outerEnd int, spans []funcSpan) []string {
	if outerStart > outerEnd || outerStart >= len(lines) {
		return nil
	}
	if outerEnd >= len(lines) {
		outerEnd = len(lines) - 1
	}
	out := make([]string, outerEnd-outerStart+1)
	copy(out, lines[outerStart:outerEnd+1])
	for _, sp := range spans {
		if sp.startIdx <= outerStart || sp.startIdx > outerEnd {
			continue
		}
		innerEnd := sp.endIdx
		if innerEnd > outerEnd {
			innerEnd = outerEnd
		}
		for idx := sp.startIdx; idx <= innerEnd; idx++ {
			out[idx-outerStart] = ""
		}
	}
	return out
}

func effectiveFuncLOC(outer funcSpan, spans []funcSpan) int {
	total := outer.endIdx - outer.startIdx + 1
	if total <= 1 {
		return total
	}
	covered := make([]bool, total)
	nested := 0
	for _, sp := range spans {
		if sp.startIdx <= outer.startIdx || sp.startIdx > outer.endIdx {
			continue
		}
		end := sp.endIdx
		if end > outer.endIdx {
			end = outer.endIdx
		}
		for idx := sp.startIdx; idx <= end; idx++ {
			off := idx - outer.startIdx
			if !covered[off] {
				covered[off] = true
				nested++
			}
		}
	}
	eff := total - nested
	if eff < 1 {
		return 1
	}
	return eff
}

func collapseHeaderLines(cleanLines []string, startIdx int) (string, int) {
	if startIdx < 0 || startIdx >= len(cleanLines) {
		return "", startIdx
	}
	first := cleanLines[startIdx]
	if isCommentOrBlankHeaderLine(strings.TrimSpace(first)) || !strings.Contains(first, "(") {
		return first, startIdx
	}
	return collectWrappedHeaderSpan(cleanLines, startIdx, 12)
}

func isCommentOrBlankHeaderLine(trimmed string) bool {
	return trimmed == "" || strings.HasPrefix(trimmed, "//") ||
		strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*")
}

func collectWrappedHeaderSpan(cleanLines []string, startIdx, maxJoin int) (string, int) {
	var b strings.Builder
	parenBalance := 0
	limit := startIdx + maxJoin
	if limit > len(cleanLines) {
		limit = len(cleanLines)
	}
	for i := startIdx; i < limit; i++ {
		if i > startIdx {
			b.WriteByte(' ')
		}
		b.WriteString(cleanLines[i])
		parenBalance += strings.Count(cleanLines[i], "(") - strings.Count(cleanLines[i], ")")
		if parenBalance < 0 {
			return cleanLines[startIdx], startIdx
		}
		if parenBalance == 0 {
			if strings.HasSuffix(strings.TrimSpace(cleanLines[i]), ";") {
				return cleanLines[startIdx], startIdx
			}
			if hasSignatureTerminatorAfterParams(b.String()) ||
				(i+1 < limit && strings.HasPrefix(strings.TrimSpace(cleanLines[i+1]), "{")) {
				return b.String(), i
			}
			if i+1 >= limit || !isLegalPostParamContinuation(cleanLines[i], cleanLines[i+1]) {
				return cleanLines[startIdx], startIdx
			}
		}
	}
	return cleanLines[startIdx], startIdx
}
