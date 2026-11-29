// Package shellguard provides normalized PreToolUse hook payload types, POSIX shell
// invocation scanners, headless hang/binary guards, and Windsurf Cascade hook adapters.
// @intent task_lifecycle_cli_spec.md
package shellguard

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

var windsurfActionNames = map[string]bool{
	"pre_read_code":         true,
	"post_read_code":        true,
	"pre_write_code":        true,
	"post_write_code":       true,
	"pre_run_command":       true,
	"post_run_command":      true,
	"pre_mcp_tool_use":      true,
	"post_mcp_tool_use":     true,
	"pre_user_prompt":       true,
	"post_cascade_response": true,
}

// IsWindsurfHookEnvelope reports whether raw hook JSON carries Windsurf Cascade coordinates.
func IsWindsurfHookEnvelope(m map[string]any) bool {
	if action := strings.ToLower(strField(m, "agent_action_name")); windsurfActionNames[action] {
		return true
	}
	_, hasToolInfo := m["tool_info"]
	_, hasTrajID := m["trajectory_id"]
	return hasToolInfo && hasTrajID
}

// NormalizeWindsurfPayload maps Windsurf Cascade trajectory_id, agent_action_name, and tool_info onto HookPayload.
func NormalizeWindsurfPayload(p *HookPayload, m map[string]any) {
	if p == nil || !p.IsWindsurfEvent {
		return
	}
	p.IsClaudeEvent, p.IsGeminiEvent, p.IsCursorEvent = false, false, false
	if p.SessionID == "" {
		p.SessionID = firstStr(strField(m, "trajectory_id"), strField(m, "execution_id"))
	}
	action := strings.ToLower(strField(m, "agent_action_name"))
	info, _ := m["tool_info"].(map[string]any)
	applyWindsurfToolInfo(p, info, action)
}

func applyWindsurfToolInfo(p *HookPayload, info map[string]any, action string) {
	if info != nil {
		if p.TargetFile == "" {
			p.TargetFile = firstStr(strField(info, "file_path"), strField(info, "path"))
		}
		if p.TargetFile != "" && len(p.TargetFiles) == 0 {
			p.TargetFiles = []string{p.TargetFile}
		}
		if p.CommandLine == "" {
			p.CommandLine = firstStr(strField(info, "command_line"), strField(info, "command"))
		}
		if p.Cwd == "" {
			p.Cwd = firstStr(strField(info, "cwd"), strField(info, "working_directory"))
		}
		if p.WrittenContent == "" {
			p.WrittenContent = extractWindsurfEdits(info)
		}
		if p.TargetURL == "" {
			p.TargetURL = firstStr(nestedStr(info, "mcp_tool_arguments", "url"), nestedStr(info, "mcp_tool_arguments", "uri"))
		}
		if p.ArgsDigest == "" {
			p.ArgsDigest = marshalWindsurfArgs(info)
		}
	}
	if p.ToolName == "" {
		p.ToolName = resolveWindsurfToolName(action, info)
	}
}

func resolveWindsurfToolName(action string, info map[string]any) string {
	switch action {
	case "pre_write_code", "post_write_code":
		return "Edit"
	case "pre_run_command", "post_run_command":
		return "bash"
	case "pre_read_code", "post_read_code":
		return "read"
	case "pre_mcp_tool_use", "post_mcp_tool_use":
		if info == nil {
			return "mcp__windsurf__tool"
		}
		srv := strField(info, "mcp_server_name")
		tool := strField(info, "mcp_tool_name")
		if srv != "" && tool != "" {
			return "mcp__" + srv + "__" + tool
		}
		return firstStr(tool, srv, "mcp__windsurf__tool")
	default:
		return ""
	}
}

func extractWindsurfEdits(info map[string]any) string {
	if rawEdits, ok := info["edits"].([]any); ok && len(rawEdits) > 0 {
		var parts []string
		for _, item := range rawEdits {
			if entry, isMap := item.(map[string]any); isMap {
				if s := strField(entry, "new_string"); s != "" {
					parts = append(parts, s)
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	return firstStr(strField(info, "content"), strField(info, "new_string"))
}

func marshalWindsurfArgs(info map[string]any) string {
	if args, ok := info["mcp_tool_arguments"]; ok && args != nil {
		if raw, err := json.Marshal(args); err == nil {
			return string(raw)
		}
	}
	if raw, err := json.Marshal(info); err == nil {
		return string(raw)
	}
	return ""
}

// WriteWindsurfPreToolResponse emits '{}' on allow or returns exit-code-2 HookExitError on deny or ask.
func WriteWindsurfPreToolResponse(w io.Writer, dec HookDecision) error {
	if dec.Decision != DecisionDeny && dec.Decision != DecisionAsk {
		_, err := fmt.Fprintln(w, "{}")
		return err
	}
	return &HookExitError{Code: 2, Reason: dec.Reason}
}

// WriteWindsurfPostToolResponse prints plain advisory text for Windsurf Cascade show_output display.
func WriteWindsurfPostToolResponse(w io.Writer, msg string) error {
	_, err := fmt.Fprintln(w, msg)
	return err
}

func strField(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func nestedStr(m map[string]any, k1, k2 string) string {
	if sub, ok := m[k1].(map[string]any); ok {
		return strField(sub, k2)
	}
	return ""
}

func firstStr(vals ...string) string {
	for _, v := range vals {
		if v != "" && v != "null" {
			return v
		}
	}
	return ""
}
