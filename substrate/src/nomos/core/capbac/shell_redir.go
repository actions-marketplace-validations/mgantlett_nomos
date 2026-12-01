// Package capbac provides POSIX shell clause/pipe splitting, output redirection target extraction,
// and heredoc header tag parsing.
package capbac

import "strings"

// SplitUnquotedChainClauses splits cmdLine on unquoted ';', '\n', '&&', and '||' while keeping single '|' pipelines intact.
func SplitUnquotedChainClauses(cmdLine string) []string {
	var clauses []string
	var cur strings.Builder
	var qs shellQuoteState
	for i := 0; i < len(cmdLine); i++ {
		ch := cmdLine[i]
		toggled, wasEsc := qs.step(ch)
		if !wasEsc && !toggled && !qs.inSingle && !qs.inDouble && !qs.escaped {
			if w := chainClauseSepWidth(cmdLine, i); w > 0 {
				clauses = append(clauses, cur.String())
				cur.Reset()
				i += w - 1
				continue
			}
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		clauses = append(clauses, cur.String())
	}
	return clauses
}

func chainClauseSepWidth(src string, i int) int {
	ch := src[i]
	if ch == ';' || ch == '\n' {
		return 1
	}
	if (ch == '&' || ch == '|') && i+1 < len(src) && src[i+1] == ch {
		return 2
	}
	return 0
}

// SplitUnquotedPipes splits a shell clause on unquoted single '|' pipe operators.
func SplitUnquotedPipes(clause string) []string {
	var parts []string
	var cur strings.Builder
	var qs shellQuoteState
	for i := 0; i < len(clause); i++ {
		ch := clause[i]
		toggled, wasEsc := qs.step(ch)
		if !wasEsc && !toggled && !qs.inSingle && !qs.inDouble && !qs.escaped && ch == '|' {
			parts = append(parts, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

// ExtractUnquotedRedirectTargets extracts all unquoted output redirection target paths ('>', '>>', '>|', '2>', '&>').
func ExtractUnquotedRedirectTargets(seg string) []string {
	var targets []string
	var qs shellQuoteState
	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		toggled, wasEsc := qs.step(ch)
		if wasEsc || toggled || qs.inSingle || qs.inDouble || qs.escaped || ch != '>' {
			continue
		}
		target, nextIdx := consumeRedirectTargetAt(seg, i)
		if target != "" {
			targets = append(targets, target)
		}
		i = nextIdx
	}
	return targets
}

func consumeRedirectTargetAt(seg string, idx int) (string, int) {
	if isNonRedirectPrefixByte(seg, idx) {
		return "", idx
	}
	j := skipRedirectOpAndSpaces(seg, idx+1)
	if j < 0 {
		return "", idx + 1
	}
	return readQuotedOrBareRedirectWord(seg, j)
}

func isNonRedirectPrefixByte(seg string, idx int) bool {
	if idx <= 0 {
		return false
	}
	prev := seg[idx-1]
	return prev == '=' || prev == '-' || prev == '<'
}

func skipRedirectOpAndSpaces(seg string, j int) int {
	if j < len(seg) && (seg[j] == '>' || seg[j] == '|') {
		j++
	}
	if j < len(seg) && (seg[j] == '&' || seg[j] == '=' || seg[j] == '(') {
		return -1
	}
	for j < len(seg) && (seg[j] == ' ' || seg[j] == '\t') {
		j++
	}
	return j
}

func readQuotedOrBareRedirectWord(seg string, start int) (string, int) {
	if start >= len(seg) {
		return "", start - 1
	}
	if seg[start] == '\'' || seg[start] == '"' {
		q := seg[start]
		var b strings.Builder
		for j := start + 1; j < len(seg); j++ {
			if seg[j] == '\\' && q == '"' && j+1 < len(seg) {
				j++
				b.WriteByte(seg[j])
				continue
			}
			if seg[j] == q {
				return b.String(), j
			}
			b.WriteByte(seg[j])
		}
		return b.String(), len(seg) - 1
	}
	j := start
	for j < len(seg) && !strings.ContainsRune(" \t;|<>()&", rune(seg[j])) {
		j++
	}
	return strings.Trim(seg[start:j], "\"'`"), j - 1
}

// FindUnquotedHeredocTag extracts the heredoc delimiter identifier after an unquoted '<<' or '<<-' operator.
func FindUnquotedHeredocTag(line string) string {
	idx := findUnquotedHeredocOp(line)
	if idx < 0 {
		return ""
	}
	afterOp := line[idx+2:]
	if strings.HasPrefix(afterOp, "<") {
		return ""
	}
	trimmed := strings.TrimLeft(strings.TrimPrefix(afterOp, "-"), " \t")
	cleaned := strings.TrimLeft(trimmed, "\\'\"")
	end := 0
	for end < len(cleaned) {
		c := cleaned[end]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			end++
			continue
		}
		break
	}
	return cleaned[:end]
}

func findUnquotedHeredocOp(line string) int {
	var qs shellQuoteState
	for i := 0; i+1 < len(line); i++ {
		ch := line[i]
		toggled, wasEsc := qs.step(ch)
		if wasEsc || toggled || qs.inSingle || qs.inDouble || qs.escaped {
			continue
		}
		if ch == '<' && line[i+1] == '<' {
			return i
		}
	}
	return -1
}
