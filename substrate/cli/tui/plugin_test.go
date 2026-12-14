package tui_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/spf13/cobra"
)

func writePluginTestShim(t *testing.T, dir, baseName, unixScript, winScript string) string {
	t.Helper()
	target := filepath.Join(dir, baseName)
	body := unixScript
	if body == "" {
		body = "#!/bin/sh\nexit 0\n"
	}
	if runtime.GOOS == "windows" {
		target = filepath.Join(dir, baseName+".cmd")
		body = winScript
		if body == "" {
			body = "@echo off\r\nexit /b 0\r\n"
		}
	}
	if err := os.WriteFile(target, []byte(body), 0755); err != nil {
		t.Fatalf("WriteFile %s: %v", target, err)
	}
	return target
}

func TestPluginDiscovery_NeutralBrandingAndNoCoreShadowing(t *testing.T) {
	isolatedRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(isolatedRepo, ".git"), 0755); err != nil {
		t.Fatalf("MkdirAll .git: %v", err)
	}
	nomosYAML := "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n    prohibited_commands:\n      - \"blocked\"\n"
	if err := os.WriteFile(filepath.Join(isolatedRepo, "nomos.yaml"), []byte(nomosYAML), 0644); err != nil {
		t.Fatalf("WriteFile nomos.yaml: %v", err)
	}
	origWD, wdErr := os.Getwd()
	if wdErr != nil {
		t.Fatalf("Getwd: %v", wdErr)
	}
	if err := os.Chdir(isolatedRepo); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	pluginDir := t.TempDir()
	for _, name := range []string{"nomos-plugin-demo", "nomos-plugin-verify", "nomos-plugin-blocked"} {
		writePluginTestShim(t, pluginDir, name, "", "")
	}
	sidecarPath := filepath.Join(pluginDir, "nomos-plugin-sidecar.pdb")
	if err := os.WriteFile(sidecarPath, []byte("debug symbols"), 0644); err != nil {
		t.Fatalf("WriteFile %s: %v", sidecarPath, err)
	}
	t.Setenv("NOMOS_PLUGINS_ROOT", pluginDir)

	root := cli.NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("root --help failed: %v", err)
	}
	helpText := out.String()
	if !strings.Contains(helpText, "External Plugins:") || !strings.Contains(helpText, "External plugin: demo") {
		t.Fatalf("expected neutral External Plugins group in help, got:\n%s", helpText)
	}
	if strings.Contains(helpText, "Sovereign") || strings.Contains(helpText, "ADR-0031") {
		t.Fatalf("expected zero Sovereign/ADR-0031 branding on community plugins, got:\n%s", helpText)
	}
	if strings.Contains(helpText, "External plugin: verify") {
		t.Fatalf("Law 6 violation: plugin must never shadow core 'verify' command")
	}
	if strings.Contains(helpText, "External plugin: blocked") {
		t.Fatalf("expected prohibited_commands plugin 'blocked' to be omitted from help, got:\n%s", helpText)
	}
	if strings.Contains(helpText, "External plugin: sidecar") {
		t.Fatalf("expected non-executable .pdb sidecar to be excluded from plugin discovery, got:\n%s", helpText)
	}

	filteredRoot := &cobra.Command{Use: "nomos"}
	tui.DiscoverPlugins(filteredRoot, []string{"blocked", "demo", "verify"})
	var filteredOut bytes.Buffer
	filteredRoot.SetOut(&filteredOut)
	filteredRoot.SetArgs([]string{"--help"})
	if err := filteredRoot.Execute(); err != nil {
		t.Fatalf("filteredRoot --help failed: %v", err)
	}
	if strings.Contains(filteredOut.String(), "External Plugins:") {
		t.Fatalf("expected all prohibited plugins omitted without empty External Plugins group, got:\n%s", filteredOut.String())
	}
}

// @verifies TC-PLG-01
func TestPluginDiscoveryWithAllowlistAndProtocolEnv(t *testing.T) {
	isolatedRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(isolatedRepo, ".git"), 0755); err != nil {
		t.Fatalf("MkdirAll .git: %v", err)
	}
	nomosYAML := "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n    allowed_plugins:\n      - \"openapi\"\n"
	if err := os.WriteFile(filepath.Join(isolatedRepo, "nomos.yaml"), []byte(nomosYAML), 0644); err != nil {
		t.Fatalf("WriteFile nomos.yaml: %v", err)
	}
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(isolatedRepo); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	pluginDir := t.TempDir()
	envOut := filepath.Join(isolatedRepo, "plugin-env.txt")
	unixScript := "#!/bin/sh\nprintf 'proto=%s|root=%s|cfg=%s' \"$NOMOS_PLUGIN_PROTOCOL\" \"$NOMOS_REPO_ROOT\" \"$NOMOS_CONFIG_PATH\" > \"" + envOut + "\"\n"
	winScript := "@echo off\r\n> \"" + envOut + "\" echo proto=%NOMOS_PLUGIN_PROTOCOL%^|root=%NOMOS_REPO_ROOT%^|cfg=%NOMOS_CONFIG_PATH%\r\n"
	writePluginTestShim(t, pluginDir, "nomos-plugin-openapi", unixScript, winScript)
	writePluginTestShim(t, pluginDir, "nomos-plugin-extra", "", "")
	t.Setenv("NOMOS_PLUGINS_ROOT", pluginDir)

	root := cli.NewRootCmd()
	var helpBuf bytes.Buffer
	root.SetOut(&helpBuf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("root --help failed: %v", err)
	}
	helpText := helpBuf.String()
	if !strings.Contains(helpText, "External plugin: openapi") {
		t.Fatalf("expected allowlisted plugin openapi in help, got:\n%s", helpText)
	}
	if strings.Contains(helpText, "External plugin: extra") {
		t.Fatalf("expected unlisted plugin extra excluded by allowed_plugins, got:\n%s", helpText)
	}

	execRoot := cli.NewRootCmd()
	execRoot.SetArgs([]string{"openapi"})
	if err := execRoot.Execute(); err != nil {
		t.Fatalf("execute allowlisted plugin failed: %v", err)
	}
	data, err := os.ReadFile(envOut)
	if err != nil {
		t.Fatalf("read plugin env output: %v", err)
	}
	got := string(data)
	if !strings.Contains(got, "proto=1|") || !strings.Contains(got, "nomos.yaml") {
		t.Fatalf("expected NOMOS_PLUGIN_PROTOCOL=1 and NOMOS_CONFIG_PATH in plugin env, got %q", got)
	}
}
