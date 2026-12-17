package cli_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

func TestNewRootCmd_Registration(t *testing.T) {
	root := cli.NewRootCmd()
	if root == nil {
		t.Fatalf("expected non-nil root command")
	}

	expectedSubcommands := []string{"init", "status", "task", "verify", "handshake", "directive", "capabilities", "mem", "session", "mcp", "issue", "update", "version"}
	for _, sub := range expectedSubcommands {
		cmd, _, err := root.Find([]string{sub})
		if err != nil || cmd == nil || cmd.Name() != sub {
			t.Errorf("missing or unresolvable subcommand %q: %v", sub, err)
		}
	}
}

func TestRootCmd_VersionExecution(t *testing.T) {
	root := cli.NewRootCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"version"})

	if err := root.Execute(); err != nil {
		t.Fatalf("version command failed: %v", err)
	}
	if !strings.Contains(buf.String(), cli.RootCmdVersion) {
		t.Errorf("expected version output to contain %s, got %s", cli.RootCmdVersion, buf.String())
	}

	rootFlag := cli.NewRootCmd()
	flagBuf := new(bytes.Buffer)
	rootFlag.SetOut(flagBuf)
	rootFlag.SetArgs([]string{"--version"})
	if err := rootFlag.Execute(); err != nil {
		t.Fatalf("--version flag failed: %v", err)
	}
	if !strings.Contains(flagBuf.String(), cli.RootCmdVersion) {
		t.Errorf("expected --version output to contain %s, got %s", cli.RootCmdVersion, flagBuf.String())
	}
}

func TestRootCmd_StatusExecutionAndRemovedTaskStatusAlias(t *testing.T) {
	root := cli.NewRootCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"status"})

	if err := root.Execute(); err != nil {
		t.Fatalf("status command failed: %v", err)
	}

	removed := cli.NewRootCmd()
	removed.SilenceErrors = true
	removed.SilenceUsage = true
	removed.SetArgs([]string{"task", "status"})
	if err := removed.Execute(); err == nil {
		t.Fatal("expected removed 'nomos task status' duplicate command to fail closed under Law 6")
	}

	missingPlugin := cli.NewRootCmd()
	missingPlugin.SetArgs([]string{"uninstalled-ext"})
	enriched := cli.EnrichMissingPluginError(missingPlugin.Execute())
	if enriched == nil || !strings.Contains(enriched.Error(), "nomos-plugin-uninstalled-ext") {
		t.Fatalf("expected missing external plugin remedy, got %v", enriched)
	}
}

func TestEnrichMissingPluginError_SuppressedByBoundary(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	cfgYAML := "project: demo\ngovernance:\n  boundary:\n    enforce: true\n    prohibited_commands:\n      - code\n"
	if err := os.WriteFile(filepath.Join(tmp, "nomos.yaml"), []byte(cfgYAML), 0o600); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	t.Chdir(tmp)

	rawErr := errors.New(`unknown command "code" for "nomos"`)
	enriched := cli.EnrichMissingPluginError(rawErr)
	var nErr *types.NomosError
	if !errors.As(enriched, &nErr) {
		t.Fatalf("expected NomosError, got %T (%v)", enriched, enriched)
	}
	if !strings.Contains(nErr.Description, "suppressed in this repository by nomos.yaml boundary policy") {
		t.Fatalf("expected boundary suppression message, got %q", nErr.Description)
	}
	if !strings.Contains(nErr.Remedy, "nomos-plugin-code") || strings.Contains(nErr.Remedy, "install external plugin") {
		t.Fatalf("expected boundary suppression remedy, got %q", nErr.Remedy)
	}
}

func TestRootCmd_HelpOutput(t *testing.T) {
	root := cli.NewRootCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"--help"})

	if err := root.Execute(); err != nil {
		t.Fatalf("help command failed: %v", err)
	}
	output := buf.String()
	if !strings.Contains(output, "Nomos") {
		t.Errorf("help output missing Nomos banner: %s", output)
	}

	expectedGroups := []string{
		"Scan & Verify Commands:",
		"Branch & Agent Guard Commands:",
		"Memory & MCP Plug-In Commands:",
		"Optional Multi-Agent Worktrees (--worktrees):",
		"Diagnostics & System Commands:",
	}
	for _, grp := range expectedGroups {
		if !strings.Contains(output, grp) {
			t.Errorf("help output missing expected command group %q", grp)
		}
	}
}

func TestRootCmd_CommandGroups(t *testing.T) {
	root := cli.NewRootCmd()
	expectedCommandGroups := map[string]string{
		"xray":         "quality",
		"verify":       "quality",
		"init":         "lifecycle",
		"status":       "lifecycle",
		"handshake":    "agent",
		"directive":    "agent",
		"capabilities": "agent",
		"mem":          "agent",
		"session":      "agent",
		"mcp":          "agent",
		"task":         "worktrees",
		"issue":        "diagnostics",
		"update":       "diagnostics",
		"version":      "diagnostics",
	}

	for cmdName, expectedGroup := range expectedCommandGroups {
		cmd, _, err := root.Find([]string{cmdName})
		if err != nil || cmd == nil {
			t.Fatalf("subcommand %q not found: %v", cmdName, err)
		}
		if cmd.GroupID != expectedGroup {
			t.Errorf("command %q has GroupID %q, expected %q", cmdName, cmd.GroupID, expectedGroup)
		}
	}
}

func TestRootCmd_StatusExecution(t *testing.T) {
	root := cli.NewRootCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"status"})

	if err := root.Execute(); err != nil {
		t.Fatalf("status command failed: %v", err)
	}
	output := buf.String()
	if !strings.Contains(output, "Nomos Operational Status") {
		t.Errorf("status output missing Nomos banner: %s", output)
	}
	if !strings.Contains(output, "Remote Sync") {
		t.Errorf("status output missing Remote Sync: %s", output)
	}
}

func TestRootCmd_ZeroFootprintForVersionAndHook(t *testing.T) {
	tmpHome := t.TempDir()
	tmpXDG := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("XDG_CACHE_HOME", tmpXDG)

	verCmd := cli.NewRootCmd()
	verCmd.SetOut(new(bytes.Buffer))
	verCmd.SetArgs([]string{"version"})
	if err := verCmd.Execute(); err != nil {
		t.Fatalf("version failed: %v", err)
	}

	hookCmd := cli.NewRootCmd()
	hookCmd.SetIn(strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"ls -la"}}`))
	hookCmd.SetOut(new(bytes.Buffer))
	hookCmd.SetArgs([]string{"hook", "pre-tool", "--container-sandbox"})
	if err := hookCmd.Execute(); err != nil {
		t.Fatalf("hook pre-tool failed: %v", err)
	}

	homeEntries, err := os.ReadDir(tmpHome)
	if err != nil {
		t.Fatalf("ReadDir(tmpHome) failed: %v", err)
	}
	if len(homeEntries) != 0 {
		t.Fatalf("expected zero HOME files for version and hook commands, found %d", len(homeEntries))
	}
}

// TestRootCmd_PolishLocalizationAndLangFlag verifies --lang pl and NOMOS_LANG=pl render Polish help while keeping CLI verbs English.
// @verifies TC-I18N-04
func TestRootCmd_PolishLocalizationAndLangFlag(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEN) })

	rootFlag := cli.NewRootCmd()
	bufFlag := new(bytes.Buffer)
	rootFlag.SetOut(bufFlag)
	rootFlag.SetArgs([]string{"--lang", "pl", "--help"})
	if err := rootFlag.Execute(); err != nil {
		t.Fatalf("help with --lang pl failed: %v", err)
	}
	outFlag := bufFlag.String()
	for _, want := range []string{"5 Komponowalnych Modułów Między Agentami a Git", "Polecenia skanowania i weryfikacji:", "verify", "init", "xray", "--lang"} {
		if !strings.Contains(outFlag, want) {
			t.Fatalf("expected Polish help output to contain %q, got:\n%s", want, outFlag)
		}
	}

	i18n.SetLocale(i18n.LocaleEN)
	t.Setenv(i18n.EnvNomosLang, "pl")
	rootEnv := cli.NewRootCmd()
	bufEnv := new(bytes.Buffer)
	rootEnv.SetOut(bufEnv)
	rootEnv.SetArgs([]string{"--help"})
	if err := rootEnv.Execute(); err != nil {
		t.Fatalf("help with NOMOS_LANG=pl failed: %v", err)
	}
	if !strings.Contains(bufEnv.String(), "Polecenia diagnostyczne i systemowe:") {
		t.Fatalf("expected NOMOS_LANG=pl help output in Polish, got:\n%s", bufEnv.String())
	}
}
