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
		if r == 0x1F3F4 {
			if skip := matchFlagTagSequence(data[offset+size:]); skip > 0 {
				prev = r
				offset += size + skip
				continue
			}
		}
		nextRune, nextSize := utf8.DecodeRune(data[offset+size:])
		if nextSize == 0 {
			nextRune = 0
		}
		if kind, detail := classifyStealthRune(r, prev, nextRune, offset); kind != "" && !seenKind[kind] {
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

// matchFlagTagSequence returns the byte length of a valid UTR #51 sub-regional flag tag sequence
// following U+1F3F4 (1..7 lowercase/digit tag runes terminated by U+E007F), or 0 otherwise.
func matchFlagTagSequence(tail []byte) int {
	pos := 0
	tagCount := 0
	for pos < len(tail) && tagCount <= 7 {
		r, sz := utf8.DecodeRune(tail[pos:])
		if r == 0xE007F {
			if tagCount >= 1 {
				return pos + sz
			}
			return 0
		}
		if !isFlagTagPayloadRune(r) {
			return 0
		}
		tagCount++
		pos += sz
	}
	return 0
}

func isFlagTagPayloadRune(r rune) bool {
	return (r >= 0xE0030 && r <= 0xE0039) || (r >= 0xE0061 && r <= 0xE007A)
}

func classifyStealthRune(r, prev, next rune, offset int) (string, string) {
	if r >= 0xE0000 && r <= 0xE007F {
		return "unicode_tag", fmt.Sprintf("hidden Unicode Tag character U+%04X detected (Rules File Backdoor)", r)
	}
	if isBiDiOverrideRune(r) {
		return "bidi_override", fmt.Sprintf("Trojan Source BiDi override rune U+%04X detected", r)
	}
	if isSuspiciousZeroWidthRune(r, prev, offset) {
		return "zero_width", fmt.Sprintf("invisible zero-width rune U+%04X detected", r)
	}
	if isSuspiciousVariationSelector(r, prev, next) {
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

func isSuspiciousVariationSelector(r, prev, next rune) bool {
	if !isVariationSelectorRune(r) {
		return false
	}
	if r != 0xFE0E && r != 0xFE0F {
		return true
	}
	if isVariationSelectorRune(prev) {
		return true
	}
	if isKeycapBaseASCII(prev) && next == 0x20E3 {
		return false
	}
	return !isEmojiBaseRune(prev)
}

func isKeycapBaseASCII(r rune) bool {
	return r == '#' || r == '*' || (r >= '0' && r <= '9')
}

var emojiBaseSingletons = map[rune]bool{
	0x00A9: true, 0x00AE: true, 0x203C: true, 0x2049: true,
	0x2122: true, 0x2139: true, 0x24C2: true, 0x2934: true,
	0x2935: true, 0x3030: true, 0x303D: true, 0x3297: true, 0x3299: true,
}

func isEmojiBaseRune(r rune) bool {
	if emojiBaseSingletons[r] {
		return true
	}
	return (r >= 0x2194 && r <= 0x21AA) ||
		(r >= 0x2300 && r <= 0x27BF) ||
		(r >= 0x2B05 && r <= 0x2B55) ||
		(r >= 0x1F000 && r <= 0x1FAFF)
}
