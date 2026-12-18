package shellguard

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestHookProtocolCodec_EightVendorsDecodeAndEncode(t *testing.T) {
	t.Run("claude_and_vscode", func(t *testing.T) {
		assertClaudeAndVSCodeRoundTrips(t)
	})
	t.Run("gemini_cursor_and_antigravity", func(t *testing.T) {
		assertGeminiCursorAntigravityRoundTrips(t)
	})
	t.Run("windsurf_codex_and_opencode", func(t *testing.T) {
		assertWindsurfCodexOpenCodeRoundTrips(t)
	})
}

func assertClaudeAndVSCodeRoundTrips(t *testing.T) {
	t.Helper()
	claude := ParseHookPayload([]byte(`{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Edit","tool_input":{"file_path":"a.go","new_string":"x"}}`))
	if !claude.IsClaudeEvent || claude.TargetFile != "a.go" || claude.WrittenContent != "x" {
		t.Fatalf("unexpected claude payload: %+v", claude)
	}
	var b bytes.Buffer
	if err := EncodePreToolDecision(&b, claude, DenyDecision("blocked")); err != nil || !strings.Contains(b.String(), `"permissionDecision":"deny"`) {
		t.Fatalf("unexpected claude pre-tool out: %s (%v)", b.String(), err)
	}
	b.Reset()
	if err := EncodeSessionStart(&b, claude, "banner"); err != nil || !strings.Contains(b.String(), `"hookEventName":"SessionStart"`) {
		t.Fatalf("unexpected claude session-start out: %s (%v)", b.String(), err)
	}
	vscode := ParseHookPayload([]byte(`{"hook_event_name":"PostToolUse","toolName":"editFile","toolArgs":"{\"file_path\":\"b.go\",\"content\":\"y\"}"}`))
	if !vscode.HasToolInput || vscode.TargetFile != "b.go" {
		t.Fatalf("unexpected vscode payload: %+v", vscode)
	}
	b.Reset()
	if err := EncodePostToolAdvisory(&b, vscode, "warn"); err != nil || !strings.Contains(b.String(), `"hookEventName":"PostToolUse"`) {
		t.Fatalf("unexpected vscode post-tool out: %s (%v)", b.String(), err)
	}
	copilot := ParseHookPayload([]byte(`{"hook_event_name":"PostToolUse","session_id":"c1","tool_name":"Write","tool_input":{"path":"app.py","file_text":"print(1)"},"tool_result":{"result_type":"success","text_result_for_llm":"Verification Failed"}}`))
	if !copilot.IsClaudeEvent || copilot.TargetFile != "app.py" || copilot.WrittenContent != "print(1)" || copilot.ToolResponseText != "Verification Failed" {
		t.Fatalf("unexpected copilot cli payload: %+v", copilot)
	}
	copilotEdit := ParseHookPayload([]byte(`{"hook_event_name":"PreToolUse","session_id":"c1","tool_name":"Edit","tool_input":{"path":"app.py","old_str":"1","new_str":"2"}}`))
	if copilotEdit.TargetFile != "app.py" || copilotEdit.WrittenContent != "2" {
		t.Fatalf("unexpected copilot cli edit payload: %+v", copilotEdit)
	}
}

func assertGeminiCursorAntigravityRoundTrips(t *testing.T) {
	t.Helper()
	gemini := ParseHookPayload([]byte(`{"hook_event_name":"AfterTool","tool_name":"write_file","tool_input":{"file_path":"g.py"}}`))
	var b bytes.Buffer
	if err := EncodePostToolAdvisory(&b, gemini, "gem-msg"); err != nil || strings.Contains(b.String(), "hookEventName") || !strings.Contains(b.String(), "gem-msg") {
		t.Fatalf("unexpected gemini post-tool out: %s (%v)", b.String(), err)
	}

	cursor := ParseHookPayload([]byte(`{"hook_event_name":"beforeShellExecution","workspace_roots":["/repo"],"command":"ls","loop_count":3}`))
	if !cursor.IsCursorEvent || !cursor.StopHookActive || cursor.ToolName != "bash" || ResolveWorkspaceDir(cursor, "") != "/repo" {
		t.Fatalf("unexpected cursor payload: %+v", cursor)
	}
	rootFallback := ResolveWorkspaceDir(&HookPayload{Cwd: "/"}, "")
	if rootFallback == "/" || rootFallback == "" {
		t.Fatalf("expected ResolveWorkspaceDir to fall back from filesystem root '/', got %q", rootFallback)
	}
	b.Reset()
	if err := EncodePreToolDecision(&b, cursor, AskDecision("approve")); err != nil || !strings.Contains(b.String(), `"permission":"ask"`) {
		t.Fatalf("unexpected cursor pre-tool out: %s (%v)", b.String(), err)
	}
	b.Reset()
	if err := EncodeStopDecision(&b, cursor, HookDecision{Decision: DecisionBlock, Reason: "verify"}); err != nil || !strings.Contains(b.String(), `"followup_message":"verify"`) {
		t.Fatalf("unexpected cursor stop out: %s (%v)", b.String(), err)
	}

	agy := ParseHookPayload([]byte(`{"conversationId":"c1","invocationNum":2,"toolCall":{"name":"edit_file","args":{"TargetFile":"x.go","Replacement":"ok"}}}`))
	if !agy.IsAntigravityEvent || !agy.IsPostInvoke || agy.TargetFile != "x.go" {
		t.Fatalf("unexpected antigravity payload: %+v", agy)
	}
	b.Reset()
	if err := EncodeStopDecision(&b, agy, HookDecision{Decision: DecisionBlock, Reason: "fix"}); err != nil || !strings.Contains(b.String(), `"decision":"continue"`) {
		t.Fatalf("unexpected antigravity stop out: %s (%v)", b.String(), err)
	}
}

func assertWindsurfCodexOpenCodeRoundTrips(t *testing.T) {
	t.Helper()
	var b bytes.Buffer
	ws := ParseHookPayload([]byte(`{"agent_action_name":"pre_run_command","trajectory_id":"t1","tool_info":{"command_line":"rm -rf /"}}`))
	var exitErr *HookExitError
	if err := EncodePreToolDecision(&b, ws, DenyDecision("no")); !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
		t.Fatalf("expected windsurf exit code 2, got %v", err)
	}
	b.Reset()
	if err := EncodePostToolAdvisory(&b, ws, "plain-line"); err != nil || strings.TrimSpace(b.String()) != "plain-line" {
		t.Fatalf("expected windsurf plain output, got %q (%v)", b.String(), err)
	}

	codexPatch := ParseHookPayload([]byte("{\"tool_name\":\"apply_patch\",\"command\":\"*** Begin Patch\\n*** Update File: p.go\\n*** Add File: q.go\"}"))
	if codexPatch.CommandLine != "" || len(codexPatch.TargetFiles) != 2 {
		t.Fatalf("unexpected apply_patch payload: %+v", codexPatch)
	}
	opencode := ParseHookPayload([]byte(`{"hook_event_name":"tool.execute.before","tool":"bash","args":{"command":"go test"}}`))
	if opencode.IsClaudeEvent || opencode.IsGeminiEvent || opencode.CommandLine != "go test" {
		t.Fatalf("unexpected opencode payload: %+v", opencode)
	}
}
