// Package agentingress detects invisible Unicode backdoors and GlassWorm Variation Selectors.
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
package agentingress

import (
	"fmt"
	"unicode/utf8"
)

// ScanStealthUnicode inspects UTF-8 text for Unicode Tags, Trojan Source BiDi controls,
// zero-width invisibles, and GlassWorm Variation Selectors (ASC-UNI-01) (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func ScanStealthUnicode(relSlash string, data []byte) []AgentIngressFinding {
	if len(data) == 0 || !utf8.Valid(data) {
		return nil
	}
	norm := NormalizeRelSlash(relSlash)
	var findings []AgentIngressFinding
	line := 1
	var prev rune
	seenKind := make(map[string]bool)

	for offset := 0; offset < len(data); {
		r, size := utf8.DecodeRune(data[offset:])
		if r == '\n' {
			line++
			prev = r
			offset += size
			continue
		}
		if kind, detail := classifyStealthRune(r, prev, offset); kind != "" && !seenKind[kind] {
			seenKind[kind] = true
			findings = append(findings, AgentIngressFinding{
				RuleID:  RuleStealthUnicode,
				File:    norm,
				Line:    line,
				Summary: detail,
				Remedy:  "strip invisible Unicode tags, BiDi overrides, zero-width characters, or variation selectors from the file",
			})
		}
		prev = r
		offset += size
	}
	return findings
}

func classifyStealthRune(r, prev rune, offset int) (string, string) {
	if r >= 0xE0000 && r <= 0xE007F {
		return "unicode_tag", fmt.Sprintf("hidden Unicode Tag character U+%04X detected (Rules File Backdoor)", r)
	}
	if isBiDiOverrideRune(r) {
		return "bidi_override", fmt.Sprintf("Trojan Source BiDi override rune U+%04X detected", r)
	}
	if isSuspiciousZeroWidthRune(r, prev, offset) {
		return "zero_width", fmt.Sprintf("invisible zero-width rune U+%04X detected", r)
	}
	if isSuspiciousVariationSelector(r, prev) {
		return "variation_selector", fmt.Sprintf("non-emoji Unicode Variation Selector U+%04X detected (GlassWorm steganography)", r)
	}
	return "", ""
}

func isBiDiOverrideRune(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069)
}

func isSuspiciousZeroWidthRune(r, prev rune, offset int) bool {
	switch r {
	case 0x200B, 0x200C, 0x200E, 0x200F, 0x2060:
		return true
	case 0xFEFF:
		return offset > 0
	case 0x200D:
		return !isEmojiBaseRune(prev)
	default:
		return false
	}
}

func isVariationSelectorRune(r rune) bool {
	return (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF)
}

func isSuspiciousVariationSelector(r, prev rune) bool {
	if !isVariationSelectorRune(r) {
		return false
	}
	if isVariationSelectorRune(prev) {
		return true
	}
	return !isEmojiBaseRune(prev)
}

func isEmojiBaseRune(r rune) bool {
	if r < 0x2000 || isBiDiOverrideRune(r) || isVariationSelectorRune(r) {
		return false
	}
	if r >= 0xE0000 && r <= 0xE007F {
		return false
	}
	return (r >= 0x2600 && r <= 0x27BF) || (r >= 0x1F000 && r <= 0x1FAFF) || (r >= 0x2300 && r <= 0x23FF)
}
