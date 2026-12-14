// @intent task_lifecycle_cli_spec.md
package cli

import (
	"bytes"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/muesli/termenv"
	"github.com/spf13/cobra"
)

var helpFlagStyle = lipgloss.NewStyle().
	Foreground(lipgloss.AdaptiveColor{Light: "#15803d", Dark: "#4ade80"})

func renderCobraHelpStyled(cmd *cobra.Command, args []string, defaultHelp func(*cobra.Command, []string)) {
	origOut := cmd.OutOrStdout()
	if !shouldStyleHelpWriter(origOut) {
		defaultHelp(cmd, args)
		return
	}
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	defer cmd.SetOut(origOut)
	defaultHelp(cmd, args)
	_, _ = io.WriteString(origOut, styleHelpText(buf.String()))
}

func styleHelpText(plain string) string {
	if lipgloss.ColorProfile() == termenv.Ascii {
		return plain
	}
	lines := strings.Split(plain, "\n")
	sec := ""
	for i, line := range lines {
		lines[i], sec = styleHelpLine(line, sec)
	}
	return strings.Join(lines, "\n")
}

func shouldStyleHelpWriter(w io.Writer) bool {
	if lipgloss.ColorProfile() == termenv.Ascii {
		return false
	}
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	if force := strings.TrimSpace(os.Getenv("CLICOLOR_FORCE")); force != "" && force != "0" {
		return true
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func styleHelpLine(line, sec string) (string, string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return line, ""
	}
	if !strings.HasPrefix(line, " ") && strings.HasSuffix(trimmed, ":") {
		return tui.UiHeaderStyle.Render(line), classifyHelpSection(trimmed)
	}
	if !strings.HasPrefix(line, "  ") {
		return line, sec
	}
	switch sec {
	case "usage":
		return styleHelpUsageLine(line), sec
	case "commands":
		return styleHelpCommandLine(line), sec
	case "flags":
		return styleHelpFlagLine(line), sec
	default:
		return line, sec
	}
}

func classifyHelpSection(header string) string {
	switch {
	case header == "Usage:" || header == "Examples:":
		return "usage"
	case strings.HasSuffix(header, "Flags:"):
		return "flags"
	case strings.HasSuffix(header, "Commands:") || header == "External Plugins:":
		return "commands"
	default:
		return ""
	}
}

func styleHelpUsageLine(line string) string {
	leadLen := len(line) - len(strings.TrimLeft(line, " "))
	lead := line[:leadLen]
	parts := strings.Split(line[leadLen:], " ")
	for i, tok := range parts {
		switch {
		case tok == "":
			continue
		case strings.HasPrefix(tok, "-"):
			parts[i] = helpFlagStyle.Render(tok)
		case strings.HasPrefix(tok, "[") || strings.HasPrefix(tok, "<"):
			parts[i] = tui.UiMutedStyle.Render(tok)
		default:
			parts[i] = tui.UiCommandStyle.Render(tok)
		}
	}
	return lead + strings.Join(parts, " ")
}

func styleHelpCommandLine(line string) string {
	lead := line[:2]
	rest := line[2:]
	sep := strings.IndexByte(rest, ' ')
	if sep <= 0 {
		return lead + tui.UiCommandStyle.Render(rest)
	}
	cmdName := rest[:sep]
	tail := rest[sep:]
	padLen := len(tail) - len(strings.TrimLeft(tail, " "))
	return lead + tui.UiCommandStyle.Render(cmdName) + tail[:padLen] + tui.UiValueStyle.Render(tail[padLen:])
}

func styleHelpFlagLine(line string) string {
	leadLen := len(line) - len(strings.TrimLeft(line, " "))
	lead := line[:leadLen]
	rest := line[leadLen:]
	split := strings.Index(rest, "   ")
	if split < 0 {
		split = strings.Index(rest, "  ")
	}
	if split <= 0 {
		return lead + styleFlagSpec(rest)
	}
	spec := rest[:split]
	tail := rest[split:]
	padLen := len(tail) - len(strings.TrimLeft(tail, " "))
	return lead + styleFlagSpec(spec) + tail[:padLen] + tui.UiValueStyle.Render(tail[padLen:])
}

func styleFlagSpec(spec string) string {
	parts := strings.Split(spec, " ")
	for i, tok := range parts {
		if tok == "" {
			continue
		}
		if strings.HasPrefix(tok, "-") {
			parts[i] = helpFlagStyle.Render(tok)
			continue
		}
		parts[i] = tui.UiMutedStyle.Render(tok)
	}
	return strings.Join(parts, " ")
}

func isCommandSuppressedByBoundary(sub string) bool {
	norm := strings.ToLower(strings.TrimSpace(sub))
	if norm == "" {
		return false
	}
	prohibited, allowed := resolveActivePluginBoundaries()
	for _, p := range prohibited {
		if strings.ToLower(strings.TrimSpace(p)) == norm {
			return true
		}
	}
	if len(allowed) == 0 {
		return false
	}
	for _, a := range allowed {
		if strings.ToLower(strings.TrimSpace(a)) == norm {
			return false
		}
	}
	return true
}
