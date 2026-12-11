// @intent task_lifecycle_cli_spec.md
// @intent nomos_hermetic_worktree_spec.md
package shellguard

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	// DecisionBlock instructs Stop or AfterAgent hooks to block premature turn completion.
	DecisionBlock = "block"
	// DecisionContinue instructs Antigravity Stop hooks to continue execution with a reason.
	DecisionContinue   = "continue"
	cursorMaxStopLoops = 3
)

var (
	cursorExclusiveEvents = map[string]bool{
		"beforeshellexecution": true, "afterfileedit": true, "beforereadfile": true,
		"beforemcpexecution": true, "aftershellexecution": true, "aftermcpexecution": true,
		"beforesubmitprompt": true,
	}
	cursorCamelEvents = map[string]bool{
		"sessionStart": true, "preToolUse": true, "postToolUse": true,
	}
	windsurfActionNames = map[string]bool{
		"pre_read_code": true, "post_read_code": true, "pre_write_code": true,
		"post_write_code": true, "pre_run_command": true, "post_run_command": true,
		"pre_mcp_tool_use": true, "post_mcp_tool_use": true, "pre_user_prompt": true,
		"post_cascade_response": true,
	}
	windsurfActionToolMap = map[string]string{
		"pre_write_code": "Edit", "post_write_code": "Edit",
		"pre_run_command": "bash", "post_run_command": "bash",
		"pre_read_code": "read", "post_read_code": "read",
	}
)

// SessionStartWireMode identifies the JSON envelope schema for SessionStart orientation output.
type SessionStartWireMode uint8

const (
	// SessionStartInjectSteps emits the injectSteps systemMessage envelope.
	SessionStartInjectSteps SessionStartWireMode = iota
	// SessionStartClaudeContext emits Claude/VS Code hookSpecificOutput SessionStart context.
	SessionStartClaudeContext
	// SessionStartCursorContext emits Cursor additional_context JSON.
	SessionStartCursorContext
)

// PreToolWireMode identifies the response wire protocol for PreToolUse decisions.
type PreToolWireMode uint8

const (
	// PreToolDecisionJSON emits standard {"decision","reason"} JSON.
	PreToolDecisionJSON PreToolWireMode = iota
	// PreToolClaudePermission emits Claude/VS Code hookSpecificOutput permissionDecision JSON.
	PreToolClaudePermission
	// PreToolCursorPermission emits Cursor permission/user_message/agent_message JSON.
	PreToolCursorPermission
	// PreToolWindsurfExit2 emits "{}" on allow and returns exit-code-2 HookExitError on deny/ask.
	PreToolWindsurfExit2
)

// PostToolWireMode identifies the response wire protocol for PostToolUse advisories.
type PostToolWireMode uint8

const (
	// PostToolInjectSteps emits the injectSteps systemMessage envelope.
	PostToolInjectSteps PostToolWireMode = iota
	// PostToolClaudeContext emits Claude/VS Code/Codex hookSpecificOutput PostToolUse context.
	PostToolClaudeContext
	// PostToolGeminiContext emits Gemini hookSpecificOutput additionalContext without hookEventName.
	PostToolGeminiContext
	// PostToolCursorContext emits Cursor additional_context JSON.
	PostToolCursorContext
	// PostToolWindsurfPlain emits raw plain-text advisory lines for Windsurf Cascade show_output.
	PostToolWindsurfPlain
)

// StopWireMode identifies the response wire protocol for Stop / AfterAgent gates.
type StopWireMode uint8

const (
	// StopDecisionJSON emits standard {"decision":"block","reason":...} JSON.
	StopDecisionJSON StopWireMode = iota
	// StopCursorFollowup emits Cursor {"followup_message":...} JSON.
	StopCursorFollowup
	// StopAntigravityContinue emits Antigravity {"decision":"continue","reason":...} JSON.
	StopAntigravityContinue
)

// HookProtocolCodec declaratively binds the 4 lifecycle response wire formats for a parsed hook event
// across Claude, Gemini, Cursor, Antigravity, VS Code, Codex, Windsurf, and OpenCode.
type HookProtocolCodec struct {
	SessionStart SessionStartWireMode
	PreTool      PreToolWireMode
	PostTool     PostToolWireMode
	Stop         StopWireMode
}

// CodecForPayload resolves the declarative HookProtocolCodec for p across all 8 supported agent harnesses.
func CodecForPayload(p *HookPayload) HookProtocolCodec {
	var c HookProtocolCodec
	if p == nil {
		return c
	}
	if p.IsAntigravityEvent {
		c.Stop = StopAntigravityContinue
	}
	if p.IsWindsurfEvent {
		c.PreTool = PreToolWindsurfExit2
		c.PostTool = PostToolWindsurfPlain
		return c
	}
	if p.IsCursorEvent {
		return HookProtocolCodec{
			SessionStart: SessionStartCursorContext,
			PreTool:      PreToolCursorPermission,
			PostTool:     PostToolCursorContext,
			Stop:         StopCursorFollowup,
		}
	}
	if p.IsClaudeEvent && !p.IsAntigravityEvent {
		c.SessionStart = SessionStartClaudeContext
	}
	if p.IsClaudeEvent {
		c.PreTool = PreToolClaudePermission
	}
	if p.IsGeminiEvent {
		c.PostTool = PostToolGeminiContext
	} else if p.HasToolInput {
		c.PostTool = PostToolClaudeContext
	}
	return c
}

// WriteEmptyJSON writes an empty JSON object line ("{}") to w.
func WriteEmptyJSON(w io.Writer) error {
	_, err := fmt.Fprintln(w, "{}")
	return err
}

// EncodeSessionStart writes the vendor-appropriate SessionStart or PostInvocation banner payload to w.
func EncodeSessionStart(w io.Writer, p *HookPayload, banner string) error {
	if banner == "" {
		return WriteEmptyJSON(w)
	}
	switch CodecForPayload(p).SessionStart {
	case SessionStartCursorContext:
		return writeJSONObject(w, map[string]any{"additional_context": banner})
	case SessionStartClaudeContext:
		return writeJSONObject(w, map[string]any{
			"hookSpecificOutput": map[string]string{"hookEventName": "SessionStart", "additionalContext": banner},
		})
	default:
		return writeInjectStepsJSON(w, banner)
	}
}

// EncodePreToolDecision writes the vendor-appropriate PreToolUse permission response to w.
func EncodePreToolDecision(w io.Writer, p *HookPayload, dec HookDecision) error {
	blocking := dec.Decision == DecisionDeny || dec.Decision == DecisionAsk
	switch CodecForPayload(p).PreTool {
	case PreToolWindsurfExit2:
		if !blocking {
			return WriteEmptyJSON(w)
		}
		return &HookExitError{Code: 2, Reason: dec.Reason}
	case PreToolCursorPermission:
		if !blocking {
			return writeJSONObject(w, map[string]any{"permission": DecisionAllow})
		}
		return writeJSONObject(w, map[string]any{"permission": dec.Decision, "user_message": dec.Reason, "agent_message": dec.Reason})
	case PreToolClaudePermission:
		if !blocking {
			return WriteEmptyJSON(w)
		}
		return writeJSONObject(w, map[string]any{
			"hookSpecificOutput": map[string]string{
				"hookEventName": "PreToolUse", "permissionDecision": dec.Decision, "permissionDecisionReason": dec.Reason,
			},
		})
	default:
		return writeDecisionJSON(w, dec)
	}
}

// EncodePostToolAdvisory writes the vendor-appropriate PostToolUse advisory message to w.
func EncodePostToolAdvisory(w io.Writer, p *HookPayload, msg string) error {
	if msg == "" {
		return WriteEmptyJSON(w)
	}
	switch CodecForPayload(p).PostTool {
	case PostToolWindsurfPlain:
		_, err := fmt.Fprintln(w, msg)
		return err
	case PostToolCursorContext:
		return writeJSONObject(w, map[string]any{"additional_context": msg})
	case PostToolGeminiContext:
		return writeJSONObject(w, map[string]any{"hookSpecificOutput": map[string]string{"additionalContext": msg}})
	case PostToolClaudeContext:
		return writeJSONObject(w, map[string]any{
			"hookSpecificOutput": map[string]string{"hookEventName": "PostToolUse", "additionalContext": msg},
		})
	default:
		return writeInjectStepsJSON(w, msg)
	}
}

// EncodeStopDecision writes the vendor-appropriate Stop / AfterAgent gate response to w.
func EncodeStopDecision(w io.Writer, p *HookPayload, dec HookDecision) error {
	if dec.Decision != DecisionBlock {
		return WriteEmptyJSON(w)
	}
	switch CodecForPayload(p).Stop {
	case StopAntigravityContinue:
		return writeDecisionJSON(w, HookDecision{Decision: DecisionContinue, Reason: dec.Reason})
	case StopCursorFollowup:
		return writeJSONObject(w, map[string]any{"followup_message": dec.Reason})
	default:
		return writeDecisionJSON(w, dec)
	}
}

func writeJSONObject(w io.Writer, out map[string]any) error {
	data, err := json.Marshal(out)
	if err != nil {
		return WriteEmptyJSON(w)
	}
	_, wErr := fmt.Fprintln(w, string(data))
	return wErr
}

func writeDecisionJSON(w io.Writer, dec HookDecision) error {
	data, err := json.Marshal(dec)
	if err != nil {
		_, wErr := fmt.Fprintln(w, `{"decision":"allow"}`)
		return wErr
	}
	_, wErr := fmt.Fprintln(w, string(data))
	return wErr
}

func writeInjectStepsJSON(w io.Writer, msg string) error {
	return writeJSONObject(w, map[string]any{
		"injectSteps": []map[string]any{{"systemMessage": map[string]string{"systemMessage": msg}}},
	})
}

func isCursorEnvelope(m map[string]any, isAgy bool) bool {
	if isAgy {
		return false
	}
	eventName := strings.TrimSpace(strField(m, "hook_event_name"))
	if cursorExclusiveEvents[strings.ToLower(eventName)] || cursorCamelEvents[eventName] ||
		hasAnyKey(m, "workspace_roots", "generation_id", "cursor_version", "edits") {
		return true
	}
	return eventName == "stop" && hasAnyKey(m, "conversation_id") && !hasAnyKey(m, "session_id")
}

func normalizeCursorPayload(p *HookPayload, m map[string]any, eventName string) {
	if len(p.WorkspacePaths) == 0 {
		p.WorkspacePaths = strSlice(m, "workspace_roots")
	}
	if !p.IsCursorEvent {
		return
	}
	p.IsClaudeEvent, p.IsGeminiEvent = false, false
	if p.Cwd == "" && len(p.WorkspacePaths) > 0 {
		p.Cwd = p.WorkspacePaths[0]
	}
	applyCursorEventDefaults(p, m, eventName)
}

func applyCursorEventDefaults(p *HookPayload, m map[string]any, eventName string) {
	if p.ToolName == "" {
		switch strings.ToLower(strings.TrimSpace(eventName)) {
		case "beforeshellexecution":
			p.ToolName = "bash"
		case "afterfileedit":
			p.ToolName = "Edit"
		}
	}
	if p.ArgsDigest == "" {
		p.ArgsDigest = buildSubKeyDigest(m, "command", "file_path", "edits")
	}
	if status := strings.ToLower(strField(m, "status")); status == "aborted" || status == "error" {
		p.TerminationReason = strings.ToUpper(status)
	}
	if count, ok := m["loop_count"].(float64); ok && int(count) >= cursorMaxStopLoops {
		p.StopHookActive = true
	}
}

func isWindsurfEnvelope(m map[string]any) bool {
	if windsurfActionNames[strings.ToLower(strField(m, "agent_action_name"))] {
		return true
	}
	_, hasToolInfo := m["tool_info"]
	_, hasTrajID := m["trajectory_id"]
	return hasToolInfo && hasTrajID
}

func normalizeWindsurfPayload(p *HookPayload, m map[string]any) {
	if p == nil || !p.IsWindsurfEvent {
		return
	}
	p.IsClaudeEvent, p.IsGeminiEvent, p.IsCursorEvent = false, false, false
	p.SessionID = FirstNonEmpty(p.SessionID, strField(m, "trajectory_id"), strField(m, "execution_id"))
	action := strings.ToLower(strField(m, "agent_action_name"))
	info, _ := m["tool_info"].(map[string]any)
	applyWindsurfToolInfo(p, info, action)
}

func applyWindsurfToolInfo(p *HookPayload, info map[string]any, action string) {
	if info != nil {
		p.TargetFile = FirstNonEmpty(p.TargetFile, strField(info, "file_path"), strField(info, "path"))
		if p.TargetFile != "" && len(p.TargetFiles) == 0 {
			p.TargetFiles = []string{p.TargetFile}
		}
		p.CommandLine = FirstNonEmpty(p.CommandLine, strField(info, "command_line"), strField(info, "command"))
		p.Cwd = FirstNonEmpty(p.Cwd, strField(info, "cwd"), strField(info, "working_directory"))
		p.WrittenContent = FirstNonEmpty(p.WrittenContent, extractEditsSliceContent(info), strField(info, "content"), strField(info, "new_string"))
		p.TargetURL = FirstNonEmpty(p.TargetURL, nestedStr(info, "mcp_tool_arguments", "url"), nestedStr(info, "mcp_tool_arguments", "uri"))
		if p.ArgsDigest == "" {
			p.ArgsDigest = marshalWindsurfArgs(info)
		}
	}
	if p.ToolName == "" {
		p.ToolName = resolveWindsurfToolName(action, info)
	}
}

func resolveWindsurfToolName(action string, info map[string]any) string {
	if mapped, ok := windsurfActionToolMap[action]; ok {
		return mapped
	}
	if action != "pre_mcp_tool_use" && action != "post_mcp_tool_use" {
		return ""
	}
	if info == nil {
		return "mcp__windsurf__tool"
	}
	srv, tool := strField(info, "mcp_server_name"), strField(info, "mcp_tool_name")
	if srv != "" && tool != "" {
		return "mcp__" + srv + "__" + tool
	}
	return FirstNonEmpty(tool, srv, "mcp__windsurf__tool")
}

func marshalWindsurfArgs(info map[string]any) string {
	if args, ok := info["mcp_tool_arguments"]; ok && args != nil {
		if s := marshalJSONString(args); s != "" {
			return s
		}
	}
	return marshalJSONString(info)
}
