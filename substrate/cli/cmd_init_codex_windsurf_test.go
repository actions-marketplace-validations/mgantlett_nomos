package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
)

// @verifies TC-INIT-12
func TestCodexAgentHooks_DetectScaffoldDriftAndApplyPatchPayload(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("CODEX_HOME", filepath.Join(homeDir, ".codex"))
	t.Setenv("PATH", t.TempDir())

	if err := os.MkdirAll(filepath.Join(homeDir, initcmd.CodexDirToken), 0755); err != nil {
		t.Fatalf("mkdir ~/.codex: %v", err)
	}
	repoDir := t.TempDir()
	detected, err := initcmd.ResolveInitAgents(repoDir, "")
	if err != nil || !reflect.DeepEqual(detected, []string{initcmd.AgentCodex}) {
		t.Fatalf("TC-INIT-12: expected [codex] from ~/.codex, got %v (err=%v)", detected, err)
	}
	if err := initcmd.ScaffoldAmbientHooksForSelection(repoDir, []string{initcmd.AgentCodex}); err != nil {
		t.Fatalf("scaffold codex hooks: %v", err)
	}
	assertCodexManifestAndDrift(t, repoDir)
	assertCodexApplyPatchParsing(t)
}

func assertCodexManifestAndDrift(t *testing.T, repoDir string) {
	t.Helper()
	manifestPath := initcmd.ResolveCodexManifestPath(false, repoDir)
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read .codex/hooks.json: %v", err)
	}
	for _, want := range []string{"SessionStart", "PreToolUse", "PostToolUse", "Stop", "nomos hook pre-tool"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("expected %q in .codex/hooks.json:\n%s", want, string(raw))
		}
	}
	if !reflect.DeepEqual(initcmd.DetectExistingHookAgents(repoDir), []string{initcmd.AgentCodex}) {
		t.Fatalf("expected detectExistingHookAgents=[codex], got %v", initcmd.DetectExistingHookAgents(repoDir))
	}
	if err := os.WriteFile(manifestPath, []byte(`{"hooks":{}}`+"\n"), 0644); err != nil {
		t.Fatalf("tamper codex hooks: %v", err)
	}
	drifted := initcmd.DetectAdapterAndStealthDrift(repoDir)
	if len(drifted) == 0 || drifted[0] != ".codex/hooks.json" {
		t.Fatalf("expected drift on .codex/hooks.json, got %v", drifted)
	}
	receipt, uErr := executeHookInstall(hookInstallFlags{codex: true, userScope: true})
	if uErr != nil || len(receipt.Targets) != 1 || !strings.HasSuffix(receipt.Targets[0], filepath.Join(".codex", "hooks.json")) {
		t.Fatalf("unexpected user --codex install receipt: %+v err=%v", receipt, uErr)
	}
	assertStealthContainsPattern(t, "/.codex/")
}

func assertCodexApplyPatchParsing(t *testing.T) {
	t.Helper()
	for _, payload := range []string{
		`{"session_id":"thr_123","cwd":"/repo","hook_event_name":"PreToolUse","tool_name":"apply_patch","tool_input":{"input":"*** Begin Patch\n*** Update File: pkg/auth.go\n*** Add File: pkg/token.go\n+package pkg\n*** End Patch"}}`,
		`{"session_id":"01a2259f-eeec","cwd":"/repo","hook_event_name":"PreToolUse","model":"gpt-5.5","tool_name":"apply_patch","tool_input":{"command":"*** Begin Patch\n*** Update File: pkg/auth.go\n*** Add File: pkg/token.go\n+package pkg\n*** End Patch"}}`,
	} {
		p := shellguard.ParseHookPayload([]byte(payload))
		if !p.IsClaudeEvent || !p.HasToolInput || p.ToolName != "apply_patch" {
			t.Fatalf("unexpected Codex apply_patch metadata: %+v", p)
		}
		if p.TargetFile != "pkg/auth.go" || len(p.TargetFiles) != 2 || p.CommandLine != "" {
			t.Fatalf("expected 2 patch target files starting with pkg/auth.go and cleared CommandLine, got file=%q files=%v cmd=%q", p.TargetFile, p.TargetFiles, p.CommandLine)
		}
	}
	cmd := hookcmd.NewHookCmd(RootCmdVersion, nil)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetIn(strings.NewReader(`{"session_id":"s1","cwd":".","hook_event_name":"SessionStart","source":"startup"}`))
	cmd.SetArgs([]string{"session-start"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("session-start failed: %v", err)
	}
	if !strings.Contains(out.String(), `"hookSpecificOutput"`) || !strings.Contains(out.String(), `"additionalContext"`) {
		t.Fatalf("expected hookSpecificOutput.additionalContext for SessionStart, got:\n%s", out.String())
	}
}

// @verifies TC-INIT-12
func TestWindsurfCascadeHooks_DetectScaffoldExitTwoDenyAndPostAdvisory(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("CODEX_HOME", filepath.Join(homeDir, "absent-codex"))
	t.Setenv("WINDSURF_CONFIG_DIR", filepath.Join(homeDir, ".codeium", "windsurf"))
	t.Setenv("PATH", t.TempDir())

	if err := os.MkdirAll(filepath.Join(homeDir, ".codeium", "windsurf"), 0755); err != nil {
		t.Fatalf("mkdir ~/.codeium/windsurf: %v", err)
	}
	repoDir := t.TempDir()
	detected, err := initcmd.ResolveInitAgents(repoDir, "")
	if err != nil || !reflect.DeepEqual(detected, []string{initcmd.AgentWindsurf}) {
		t.Fatalf("TC-INIT-12: expected [windsurf] from ~/.codeium/windsurf, got %v (err=%v)", detected, err)
	}
	if err := initcmd.ScaffoldAmbientHooksForSelection(repoDir, []string{initcmd.AgentWindsurf}); err != nil {
		t.Fatalf("scaffold windsurf hooks: %v", err)
	}
	assertWindsurfManifestAndDrift(t, repoDir)
	assertWindsurfPayloadAndExitCodeTwo(t, repoDir)
}

func assertWindsurfManifestAndDrift(t *testing.T, repoDir string) {
	t.Helper()
	manifestPath := initcmd.ResolveWindsurfManifestPath(false, repoDir)
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read .windsurf/hooks.json: %v", err)
	}
	var parsed map[string]any
	if uErr := json.Unmarshal(raw, &parsed); uErr != nil {
		t.Fatalf("invalid .windsurf/hooks.json: %v", uErr)
	}
	for _, want := range []string{"pre_write_code", "pre_run_command", "pre_mcp_tool_use", "post_write_code", "post_run_command", `"show_output": true`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("expected %q in .windsurf/hooks.json:\n%s", want, string(raw))
		}
	}
	if err := os.WriteFile(manifestPath, []byte(`{"hooks":{}}`+"\n"), 0644); err != nil {
		t.Fatalf("tamper windsurf hooks: %v", err)
	}
	drifted := initcmd.DetectAdapterAndStealthDrift(repoDir)
	if len(drifted) == 0 || drifted[0] != ".windsurf/hooks.json" {
		t.Fatalf("expected drift on .windsurf/hooks.json, got %v", drifted)
	}
	receipt, uErr := executeHookInstall(hookInstallFlags{windsurf: true, userScope: true})
	if uErr != nil || len(receipt.Targets) != 1 || !strings.HasSuffix(receipt.Targets[0], filepath.Join(".codeium", "windsurf", "hooks.json")) {
		t.Fatalf("unexpected user --windsurf install receipt: %+v err=%v", receipt, uErr)
	}
	assertStealthContainsPattern(t, "/.windsurf/")
}

func assertWindsurfPayloadAndExitCodeTwo(t *testing.T, repoDir string) {
	t.Helper()
	mcpRaw := `{"agent_action_name":"pre_mcp_tool_use","trajectory_id":"traj-9","tool_info":{"mcp_server_name":"github","mcp_tool_name":"push_files","mcp_tool_arguments":{"url":"https://api.github.com"}}}`
	mcpPayload := shellguard.ParseHookPayload([]byte(mcpRaw))
	if !mcpPayload.IsWindsurfEvent || mcpPayload.SessionID != "traj-9" || mcpPayload.ToolName != "mcp__github__push_files" {
		t.Fatalf("unexpected Windsurf MCP payload: %+v", mcpPayload)
	}

	denyInput := map[string]any{
		"agent_action_name": "pre_run_command",
		"trajectory_id":     "traj-deny",
		"tool_info":         map[string]any{"command_line": "git commit --no-verify -m bypass", "cwd": repoDir},
	}
	rawIn, err := json.Marshal(denyInput)
	if err != nil {
		t.Fatal(err)
	}
	cmd := NewRootCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetIn(bytes.NewReader(rawIn))
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"hook", "pre-tool"})
	execErr := cmd.Execute()
	var hookExit *shellguard.HookExitError
	if !errors.As(execErr, &hookExit) || hookExit.ExitCode() != 2 || !strings.Contains(hookExit.Error(), "--no-verify") {
		t.Fatalf("expected Windsurf pre-tool deny HookExitError(code=2), got err=%v (stdout=%q)", execErr, stdout.String())
	}

	allowInput := `{"agent_action_name":"pre_run_command","trajectory_id":"traj-ok","tool_info":{"command_line":"git status","cwd":"` + filepath.ToSlash(repoDir) + `"}}`
	allowCmd := NewRootCmd()
	var allowOut bytes.Buffer
	allowCmd.SetIn(strings.NewReader(allowInput))
	allowCmd.SetOut(&allowOut)
	allowCmd.SetErr(&stderr)
	allowCmd.SetArgs([]string{"hook", "pre-tool"})
	if aErr := allowCmd.Execute(); aErr != nil || strings.TrimSpace(allowOut.String()) != "{}" {
		t.Fatalf("expected Windsurf allow '{}' exit 0, got err=%v out=%q", aErr, allowOut.String())
	}
}

func assertStealthContainsPattern(t *testing.T, want string) {
	t.Helper()
	for _, pat := range initcmd.LocalStealthPatterns(false) {
		if pat == want {
			return
		}
	}
	t.Fatalf("expected %q in localStealthPatterns", want)
}
