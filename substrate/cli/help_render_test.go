package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/spf13/cobra"
)

func TestStyleHelpText_AsciiAndTrueColor(t *testing.T) {
	origProfile := lipgloss.ColorProfile()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(origProfile)
	})

	sample := strings.Join([]string{
		"Nomos Open-Core Deterministic Execution Substrate",
		"",
		"Usage:",
		"  nomos [command]",
		"",
		"Workspace & Lifecycle Commands:",
		"  status       Display unified operational status",
		"",
		"Flags:",
		"  -h, --help          help for nomos",
		"      --lang string   Output language",
		"",
	}, "\n")

	lipgloss.SetColorProfile(termenv.Ascii)
	if got := styleHelpText(sample); got != sample {
		t.Fatalf("expected byte-identical plain help in Ascii mode, got %q", got)
	}

	lipgloss.SetColorProfile(termenv.TrueColor)
	styled := styleHelpText(sample)
	if !strings.Contains(styled, "\x1b[") {
		t.Fatalf("expected ANSI styling in TrueColor mode, got %q", styled)
	}
	for _, want := range []string{"Usage:", "nomos", "status", "Display unified operational status", "--help", "--lang", "string"} {
		if !strings.Contains(styled, want) {
			t.Fatalf("expected styled help to preserve %q:\n%s", want, styled)
		}
	}
	if strings.Contains(styled, "\x1b[48;") {
		t.Fatalf("expected zero background fills in styled help:\n%s", styled)
	}
}

func TestRenderCobraHelpStyled_BufferRemainsPlain(t *testing.T) {
	origProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(origProfile)
	})

	var buf bytes.Buffer
	cmd := &cobra.Command{Use: "demo", Short: "demo command"}
	cmd.SetOut(&buf)
	renderCobraHelpStyled(cmd, nil, cmd.HelpFunc())

	if strings.Contains(buf.String(), "\x1b[") {
		t.Fatalf("expected non-TTY bytes.Buffer help output to remain plain, got %q", buf.String())
	}
}
