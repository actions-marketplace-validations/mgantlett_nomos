package polyast

import "strings"

func skipRegexLiteralSpan(src string, i int, prevCleaned string) (int, bool) {
	if !isRegexSlashStart(src, i) || !canPrecedeRegexLiteral(prevCleaned) {
		return i, false
	}
	closeIdx := findRegexLiteralClose(src, i+1)
	if closeIdx < 0 {
		return i, false
	}
	end := closeIdx + 1
	for end < len(src) && isRegexFlagByte(src[end]) {
		end++
	}
	return end - 1, true
}

func isRegexSlashStart(src string, i int) bool {
	if i+1 >= len(src) || src[i] != '/' {
		return false
	}
	next := src[i+1]
	return next != '/' && next != '*'
}

func findRegexLiteralClose(src string, start int) int {
	inCharClass := false
	for j := start; j < len(src); j++ {
		ch := src[j]
		if ch == '\n' || ch == '\r' {
			return -1
		}
		if ch == '\\' {
			j++
			continue
		}
		if ch == '/' && !inCharClass {
			return j
		}
		inCharClass = stepRegexCharClass(ch, inCharClass)
	}
	return -1
}

func stepRegexCharClass(ch byte, cur bool) bool {
	if ch == '[' {
		return true
	}
	if ch == ']' {
		return false
	}
	return cur
}

func canPrecedeRegexLiteral(prev string) bool {
	trimmed := strings.TrimRight(prev, " \t\r\n")
	if len(trimmed) == 0 {
		return true
	}
	last := trimmed[len(trimmed)-1]
	if strings.IndexByte("(,=:[!&|?{};+-*%~^<>", last) >= 0 {
		return true
	}
	return endsWithRegexPrefixKeyword(trimmed)
}

func endsWithRegexPrefixKeyword(trimmed string) bool {
	for _, kw := range []string{"return", "case", "typeof", "void", "delete", "throw"} {
		if strings.HasSuffix(trimmed, kw) && (len(trimmed) == len(kw) || !isIdentContByte(trimmed[len(trimmed)-len(kw)-1])) {
			return true
		}
	}
	return false
}

func isRegexFlagByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isIdentContByte(b byte) bool {
	return isRegexFlagByte(b) || (b >= '0' && b <= '9') || b == '_' || b == '$'
}
