package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// RenderBrandTitle renders CLI headers with crisp flat bold typography, stripping any
// leading non-ASCII emoji prefix so headers remain aligned and austere across terminals.
func RenderBrandTitle(title string) string {
	_, body := splitLeadingIconPrefix(title)
	if lipgloss.ColorProfile() == termenv.Ascii {
		return body
	}
	return UiHeaderStyle.Render(body)
}

// UiRule renders a subtle flat slate hairline divider (plain dashes in Ascii mode).
func UiRule(width int) string {
	if width <= 0 {
		width = RuleNarrow
	}
	line := strings.Repeat("─", width)
	if lipgloss.ColorProfile() == termenv.Ascii {
		return line
	}
	return UiRuleStyle.Render(line)
}

func splitLeadingIconPrefix(s string) (string, string) {
	first, size := utf8.DecodeRuneInString(s)
	if size == 0 || first == utf8.RuneError || first <= 127 {
		return "", s
	}
	idx := strings.IndexByte(s, ' ')
	if idx < 0 {
		return "", s
	}
	for idx < len(s) && s[idx] == ' ' {
		idx++
	}
	return s[:idx], s[idx:]
}
