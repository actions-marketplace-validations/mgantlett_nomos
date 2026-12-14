package astdebt

import (
	"slices"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

func scanSvelteHorizontalPacking(relPath, src string) []HorizontalPackingFinding {
	lines := strings.Split(src, "\n")
	var out []HorizontalPackingFinding
	mode, startIdx := "", 0
	for i, line := range lines {
		lower := strings.ToLower(strings.TrimSpace(line))
		if mode == "" && strings.HasPrefix(lower, "<script") && !strings.Contains(lower, "</script>") {
			mode, startIdx = "script", i+1
		} else if mode == "" && strings.HasPrefix(lower, "<style") && !strings.Contains(lower, "</style>") {
			mode, startIdx = "style", i+1
		} else if mode == "script" && strings.Contains(lower, "</script>") {
			out = append(out, scanPolyglotCodePacking(relPath, "typescript", strings.Join(lines[startIdx:i], "\n"), startIdx)...)
			mode = ""
		} else if mode == "style" && strings.Contains(lower, "</style>") {
			out = append(out, scanCSSHorizontalPacking(relPath, strings.Join(lines[startIdx:i], "\n"), startIdx)...)
			mode = ""
		}
	}
	return out
}

func scanCSSHorizontalPacking(relPath, src string, lineOffset int) []HorizontalPackingFinding {
	origLines := strings.Split(src, "\n")
	cleanLines := strings.Split(polyast.StripCLikeLiterals(src, true), "\n")
	var out []HorizontalPackingFinding
	kfDepth := 0
	for i, clean := range cleanLines {
		trimmed := strings.TrimSpace(clean)
		lower := strings.ToLower(trimmed)
		delta := strings.Count(clean, "{") - strings.Count(clean, "}")
		if kfDepth > 0 || strings.HasPrefix(lower, "@keyframes") || strings.HasPrefix(lower, "@-webkit-keyframes") {
			kfDepth = max(0, kfDepth+delta)
			continue
		}
		if hasPackedCSSDeclarations(trimmed) {
			out = append(out, newPackingFinding(relPath, lineOffset+i+1, "single_line_multi_prop_css", origLines[i], "write one CSS property: value declaration per line"))
		}
	}
	return out
}

func hasPackedCSSDeclarations(trimmed string) bool {
	inner, ok := extractLineBraces(trimmed)
	if !ok || strings.ContainsAny(inner, "{}") {
		return false
	}
	return countColonedParts(strings.Split(inner, ";")) >= 2
}

func countColonedParts(parts []string) int {
	n := 0
	for _, p := range parts {
		if t := strings.TrimSpace(p); strings.Contains(t, ":") && !strings.Contains(t, "?") {
			n++
		}
	}
	return n
}

func scanPolyglotCodePacking(relPath, lang, src string, lineOffset int) []HorizontalPackingFinding {
	origLines := strings.Split(src, "\n")
	cleanLines := strings.Split(polyast.StripSourceForPhysics(lang, src), "\n")
	var out []HorizontalPackingFinding
	for i := 0; i < min(len(cleanLines), len(origLines)); i++ {
		trimmed := strings.TrimSpace(cleanLines[i])
		if trimmed == "" {
			continue
		}
		lineNo := lineOffset + i + 1
		cols := visualCols(origLines[i])
		if isPolyglotSingleLineType(trimmed) {
			out = append(out, newPackingFinding(relPath, lineNo, "single_line_type_fields", origLines[i], "put one field or member per line inside type/interface/struct declarations"))
		}
		if isPolyglotWideParamSig(trimmed, cols) {
			out = append(out, newPackingFinding(relPath, lineNo, "wide_param_signature", origLines[i], "wrap multi-parameter signatures vertically onto multiple lines"))
		}
		if isPolyglotPackedFuncBody(trimmed) {
			out = append(out, newPackingFinding(relPath, lineNo, "packed_one_line_func_body", origLines[i], "expand multi-statement or control-flow function body across multiple lines"))
		} else if hasPolyglotMultiStmtLine(trimmed) {
			out = append(out, newPackingFinding(relPath, lineNo, "multi_stmt_line", origLines[i], "split semicolon-packed statements onto separate lines"))
		}
		if isPolyglotWideLiteral(trimmed, cols) {
			out = append(out, newPackingFinding(relPath, lineNo, "wide_single_line_literal", origLines[i], "format keyed object/struct literals with one key: value per line"))
		}
	}
	return out
}

func isPolyglotSingleLineType(trimmed string) bool {
	s := strings.TrimPrefix(strings.TrimPrefix(trimmed, "export "), "pub ")
	isType := strings.HasPrefix(s, "interface ") || strings.HasPrefix(s, "struct ") || (strings.HasPrefix(s, "type ") && strings.Contains(s, "="))
	inner, ok := extractLineBraces(s)
	return isType && ok && len(splitTopLevelNonEmpty(inner, ';', ',')) >= 2
}

func isPolyglotWideParamSig(trimmed string, cols int) bool {
	if cols <= packingWideParamCols {
		return false
	}
	isSig := strings.Contains(trimmed, "function ") || strings.HasPrefix(trimmed, "def ") ||
		strings.Contains(trimmed, "fn ") || strings.Contains(trimmed, "=>") ||
		(strings.HasSuffix(trimmed, "{") && !strings.HasPrefix(trimmed, "if") && !strings.HasPrefix(trimmed, "for"))
	openIdx := strings.IndexByte(trimmed, '(')
	closeIdx := findMatchingParenOnLine(trimmed, openIdx)
	return isSig && openIdx >= 0 && closeIdx > openIdx && len(splitTopLevelNonEmpty(trimmed[openIdx+1:closeIdx], ',', 0)) >= 4
}

func isPolyglotPackedFuncBody(trimmed string) bool {
	if !strings.Contains(trimmed, "function ") && !strings.HasPrefix(trimmed, "def ") && !strings.Contains(trimmed, "fn ") {
		return false
	}
	inner, ok := extractLineBraces(trimmed)
	if !ok {
		return false
	}
	if len(splitTopLevelNonEmpty(inner, ';', 0)) >= 2 {
		return true
	}
	return slices.ContainsFunc([]string{"if (", "if(", "for (", "for(", "while (", "switch ("}, func(kw string) bool {
		return strings.Contains(inner, kw)
	})
}

func isPolyglotWideLiteral(trimmed string, cols int) bool {
	if cols <= packingWideLiteralCols || isPolyglotSingleLineType(trimmed) || strings.HasPrefix(trimmed, "import ") || strings.HasPrefix(trimmed, "export ") {
		return false
	}
	inner, ok := extractLineBraces(trimmed)
	return ok && countColonedParts(splitTopLevelNonEmpty(inner, ',', 0)) >= 3
}

func hasPolyglotMultiStmtLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "for ") || strings.HasPrefix(trimmed, "for(") || strings.Contains(trimmed, " for ") || strings.Contains(trimmed, " for(") {
		return false
	}
	parts := splitTopLevelNonEmpty(trimmed, ';', 0)
	return len(parts) >= 2 && !strings.HasPrefix(parts[1], "}")
}

func extractLineBraces(line string) (string, bool) {
	openIdx, closeIdx := strings.IndexByte(line, '{'), strings.LastIndexByte(line, '}')
	if openIdx < 0 || closeIdx <= openIdx {
		return "", false
	}
	return line[openIdx+1 : closeIdx], true
}

func findMatchingParenOnLine(line string, openIdx int) int {
	for i, depth := openIdx, 0; openIdx >= 0 && i < len(line); i++ {
		if line[i] == '(' {
			depth++
		} else if line[i] == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitTopLevelNonEmpty(s string, sep1, sep2 byte) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if strings.IndexByte("([{<", ch) >= 0 {
			depth++
		} else if strings.IndexByte(")]}>", ch) >= 0 {
			depth = max(0, depth-1)
		} else if depth == 0 && (ch == sep1 || (sep2 != 0 && ch == sep2)) {
			if p := strings.TrimSpace(s[start:i]); p != "" {
				parts = append(parts, p)
			}
			start = i + 1
		}
	}
	if p := strings.TrimSpace(s[start:]); p != "" {
		parts = append(parts, p)
	}
	return parts
}
