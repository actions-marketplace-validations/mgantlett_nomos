package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/cli/initcmd"
)

func TestParseSelectedAgents_ValidationAndAllExpansion(t *testing.T) {
	all, err := initcmd.ParseSelectedAgents("all")
	if err != nil {
		t.Fatalf("ParseSelectedAgents(all) failed: %v", err)
	}
	if !reflect.DeepEqual(all, initcmd.CanonicalInitAgents()) {
		t.Fatalf("expected all canonical agents %v, got %v", initcmd.CanonicalInitAgents(), all)
	}

	sub, sErr := initcmd.ParseSelectedAgents("Claude, cursor, claude")
	if sErr != nil {
		t.Fatalf("ParseSelectedAgents(claude,cursor) failed: %v", sErr)
	}
	if !reflect.DeepEqual(sub, []string{initcmd.AgentClaude, initcmd.AgentCursor}) {
		t.Fatalf("expected deduplicated [claude cursor], got %v", sub)
	}

	if _, bErr := initcmd.ParseSelectedAgents("claude,bogus"); bErr == nil {
		t.Fatalf("expected unknown agent token to fail closed")
	}
	if _, eErr := initcmd.ParseSelectedAgents(" , "); eErr == nil {
		t.Fatalf("expected empty comma list to fail closed")
	}
}

// @verifies TC-INIT-09
func TestDetectInstalledAgents_RepoSignalsHomeAndZeroDumpFallback(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	emptyHome := t.TempDir()
	t.Setenv("HOME", emptyHome)
	t.Setenv("USERPROFILE", emptyHome)

	emptyDir := t.TempDir()
	fallback, fErr := initcmd.ResolveInitAgents(emptyDir, "")
	if fErr != nil || len(fallback) != 0 {
		t.Fatalf("TC-INIT-09: expected empty agent slice when no repo/PATH/HOME signals exist, got %v (err=%v)", fallback, fErr)
	}

	homeWithCursor := t.TempDir()
	if err := os.MkdirAll(filepath.Join(homeWithCursor, hookcmd.CursorDirToken), 0755); err != nil {
		t.Fatalf("mkdir ~/.cursor: %v", err)
	}
	t.Setenv("HOME", homeWithCursor)
	t.Setenv("USERPROFILE", homeWithCursor)
	homeDetected, hErr := initcmd.ResolveInitAgents(emptyDir, "")
	if hErr != nil || !reflect.DeepEqual(homeDetected, []string{initcmd.AgentCursor}) {
		t.Fatalf("TC-INIT-09: expected [cursor] from $HOME/.cursor, got %v (err=%v)", homeDetected, hErr)
	}

	cleanHome := t.TempDir()
	t.Setenv("HOME", cleanHome)
	t.Setenv("USERPROFILE", cleanHome)
	claudeDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(claudeDir, initcmd.ClaudeDirToken), 0755); err != nil {
		t.Fatalf("mkdir .claude: %v", err)
	}
	detected, dErr := initcmd.ResolveInitAgents(claudeDir, "")
	if dErr != nil {
		t.Fatalf("ResolveInitAgents failed: %v", dErr)
	}
	if !reflect.DeepEqual(detected, []string{initcmd.AgentClaude}) {
		t.Fatalf("expected detected [claude] only, got %v", detected)
	}

	if err := initcmd.ScaffoldAmbientHooksForSelection(claudeDir, []string{initcmd.AgentClaude}); err != nil {
		t.Fatalf("ScaffoldAmbientHooksForSelection failed: %v", err)
	}
	if !initcmd.FileExists(filepath.Join(claudeDir, initcmd.ClaudeDirToken, initcmd.SettingsFileName)) {
		t.Fatalf("expected claude settings manifest scaffolded")
	}
	if initcmd.FileExists(filepath.Join(claudeDir, hookcmd.CursorDirToken, hookcmd.HooksFileName)) {
		t.Fatalf("did not expect cursor hooks scaffolded when only claude selected")
	}
	if !reflect.DeepEqual(initcmd.DetectExistingHookAgents(claudeDir), []string{initcmd.AgentClaude}) {
		t.Fatalf("expected DetectExistingHookAgents=[claude], got %v", initcmd.DetectExistingHookAgents(claudeDir))
	}
}

// @verifies TC-INIT-11
func TestVSCodeAgentHooks_InitStealthInstallAndToolArgs(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("PATH", t.TempDir())

	if err := os.MkdirAll(filepath.Join(homeDir, initcmd.CopilotDirToken), 0755); err != nil {
		t.Fatalf("mkdir ~/.copilot: %v", err)
	}
	repoDir := t.TempDir()
	detected, err := initcmd.ResolveInitAgents(repoDir, "")
	if err != nil || !reflect.DeepEqual(detected, []string{initcmd.AgentVSCode}) {
		t.Fatalf("TC-INIT-11: expected [vscode] from ~/.copilot, got %v (err=%v)", detected, err)
	}
	if err := initcmd.ScaffoldAmbientHooksForSelection(repoDir, []string{initcmd.AgentVSCode}); err != nil {
		t.Fatalf("scaffold vscode hooks: %v", err)
	}
	assertVSCodeHookManifestAndDrift(t, repoDir)
	assertVSCodeStealthAndToolArgsPayload(t)
}

func assertVSCodeHookManifestAndDrift(t *testing.T, repoDir string) {
	t.Helper()
	manifestPath := initcmd.ResolveVSCodeManifestPath(false, repoDir)
	raw, rErr := os.ReadFile(manifestPath)
	if rErr != nil {
		t.Fatalf("read .github/hooks/nomos.json: %v", rErr)
	}
	var parsed map[string]any
	if uErr := json.Unmarshal(raw, &parsed); uErr != nil || parsed["version"] != float64(1) {
		t.Fatalf("expected valid version=1 VS Code hook manifest, err=%v raw=%s", uErr, string(raw))
	}
	for _, want := range []string{"timeoutSec", "PreToolUse", `"powershell"`, "Get-Command nomos", "sophialabs.nomos-cli"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("expected %q in .github/hooks/nomos.json:\n%s", want, string(raw))
		}
	}
	if !reflect.DeepEqual(initcmd.DetectExistingHookAgents(repoDir), []string{initcmd.AgentVSCode}) {
		t.Fatalf("expected DetectExistingHookAgents=[vscode], got %v", initcmd.DetectExistingHookAgents(repoDir))
	}
	if err := os.WriteFile(manifestPath, []byte(`{"version":1,"hooks":{}}`+"\n"), 0644); err != nil {
		t.Fatalf("tamper vscode hooks: %v", err)
	}
	drifted := initcmd.DetectAdapterAndStealthDrift(repoDir)
	if len(drifted) == 0 || drifted[0] != ".github/hooks/nomos.json" {
		t.Fatalf("expected drift on .github/hooks/nomos.json, got %v", drifted)
	}
	userReceipt, uInstErr := executeHookInstall(hookInstallFlags{vscode: true, userScope: true})
	if uInstErr != nil || len(userReceipt.Targets) != 1 || !strings.HasSuffix(userReceipt.Targets[0], filepath.Join(".copilot", "hooks", "nomos.json")) {
		t.Fatalf("unexpected user --vscode install receipt: %+v err=%v", userReceipt, uInstErr)
	}
}

func assertVSCodeStealthAndToolArgsPayload(t *testing.T) {
	t.Helper()
	patterns := initcmd.LocalStealthPatterns(false)
	foundVSCodeExclude := false
	for _, pat := range patterns {
		if pat == "/.github/hooks/nomos.json" {
			foundVSCodeExclude = true
		}
		if pat == "/.github/" {
			t.Fatalf("stealth exclude must not hide entire .github/ directory")
		}
	}
	if !foundVSCodeExclude {
		t.Fatalf("expected /.github/hooks/nomos.json in LocalStealthPatterns: %v", patterns)
	}
	pObj := shellguard.ParseHookPayload([]byte(`{"hook_event_name":"PreToolUse","toolName":"bash","toolArgs":{"command":"git push --force origin main","filePath":"src/app.ts"}}`))
	if !pObj.IsClaudeEvent || !pObj.HasToolInput || pObj.ToolName != "bash" || pObj.CommandLine != "git push --force origin main" || pObj.TargetFile != "src/app.ts" {
		t.Fatalf("unexpected object toolArgs parse result: %+v", pObj)
	}
	pStr := shellguard.ParseHookPayload([]byte(`{"hook_event_name":"PreToolUse","toolName":"editFile","toolArgs":"{\"file_path\":\"pkg/main.go\",\"content\":\"package main\"}"}`))
	if !pStr.HasToolInput || pStr.TargetFile != "pkg/main.go" || pStr.WrittenContent != "package main" {
		t.Fatalf("unexpected string toolArgs parse result: %+v", pStr)
	}
}
