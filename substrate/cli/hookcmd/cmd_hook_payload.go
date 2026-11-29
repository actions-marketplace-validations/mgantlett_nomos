// Package hookcmd implements Tier 1 agent adapters, software physics telemetry,
// release readiness, upgrades, and CLI command dispatch contracts.
package hookcmd

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
)

var (
	readOnlyTools       = shellguard.ReadOnlyTools
	geminiSpecificTools = map[string]bool{
		"run_shell_command": true, "write_file": true, "replace": true,
		"list_directory": true, "search_file_content": true, "google_web_search": true,
	}
	claudeHookEvents = map[string]bool{
		"pretooluse": true, "posttooluse": true, "sessionstart": true,
		"stop": true, "subagentstop": true,
	}
	geminiHookEvents = map[string]bool{
		"beforetool": true, "aftertool": true, "afteragent": true,
	}
	systemRootPrefixes = []string{"/etc", "/usr", "/bin", "/sbin", "/var", "/proc", "/sys", "/dev", "/boot"}
)

// ParseHookPayload decodes an incoming JSON hook payload from stdin bytes.
// @intent task_lifecycle_cli_spec.md
func ParseHookPayload(raw []byte) *shellguard.HookPayload {
	return parseHookPayload(raw)
}

func parseHookPayload(raw []byte) *shellguard.HookPayload {
	p := &shellguard.HookPayload{}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return p
	}
	var m map[string]any
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return p
	}
	normalizeToolArgsMap(m)
	_, hasToolInput := m["tool_input"]
	_, hasToolArgs := m[hookFieldToolArgs]
	p.HasToolInput = hasToolInput || hasToolArgs
	_, hasSessionID := m["session_id"]
	p.SessionID = firstNonEmpty(extractStringField(m, "session_id"), extractStringField(m, "sessionId"), extractStringField(m, "sessionID"), extractStringField(m, "conversationId"), extractStringField(m, "conversation_id"))
	p.IsAntigravityEvent = isAntigravityHookEnvelope(m)
	p.IsWindsurfEvent = shellguard.IsWindsurfHookEnvelope(m)
	p.IsCursorEvent = !p.IsWindsurfEvent && isCursorHookEnvelope(m)
	_, p.IsPostInvoke = m["invocationNum"]
	p.TerminationReason = extractStringField(m, "terminationReason")
	p.Cwd = extractEffectiveCwd(m)
	p.WorkspacePaths = extractStringSlice(m, "workspacePaths")
	p.ToolName = firstNonEmpty(extractNestedString(m, "toolCall", "name"), extractStringField(m, "tool_name"), extractStringField(m, "toolName"), extractStringField(m, "tool"))
	eventName := extractStringField(m, "hook_event_name")
	p.IsClaudeEvent, p.IsGeminiEvent = classifyHookEventFamily(eventName, p.ToolName, p.HasToolInput, hasSessionID)
	if p.IsAntigravityEvent {
		p.IsGeminiEvent = false
	}
	p.StopHookActive = extractBoolField(m, "stop_hook_active") || extractBoolField(m, "stopHookActive")
	p.TargetFile = extractTargetFileField(m)
	p.TargetFiles = extractAllTargetFiles(m, p.TargetFile)
	p.TargetURL = extractTargetURLField(m)
	p.WrittenContent = extractWrittenContentField(m)
	p.CommandLine = extractCommandField(m)
	if strings.EqualFold(strings.TrimSpace(p.ToolName), "apply_patch") && isApplyPatchEnvelope(p.CommandLine) {
		p.CommandLine = ""
	}
	p.ArgsDigest = extractArgsDigestField(m)
	p.ToolResponseText = extractToolResponseText(m)
	normalizeCursorPayload(p, m, eventName)
	shellguard.NormalizeWindsurfPayload(p, m)
	return p
}

func classifyHookEventFamily(eventName, toolName string, hasToolInput, hasSessionID bool) (bool, bool) {
	lowerEvent := strings.ToLower(strings.TrimSpace(eventName))
	lowerTool := strings.ToLower(strings.TrimSpace(toolName))
	if lowerEvent == "tool.execute.before" || lowerEvent == "tool.execute.after" {
		return false, false
	}
	if geminiHookEvents[lowerEvent] || (lowerEvent == "" && geminiSpecificTools[lowerTool]) {
		return false, true
	}
	if claudeHookEvents[lowerEvent] || (lowerEvent == "" && hasToolInput && hasSessionID) {
		return true, false
	}
	return false, false
}

const (
	hookFieldToolCall      = "toolCall"
	hookFieldToolInput     = "tool_input"
	hookFieldToolArgs      = "toolArgs"
	hookFieldArgs          = "args"
	hookFieldCommand       = "command"
	hookFieldFilePath      = "file_path"
	hookFieldFilePathCamel = "filePath"
	hookFieldDirPath       = "dir_path"
	hookFieldPath          = "path"
	hookFieldPatchText     = "patchText"
)

func normalizeToolArgsMap(m map[string]any) {
	raw, ok := m[hookFieldToolArgs].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err == nil && decoded != nil {
		m[hookFieldToolArgs] = decoded
	}
}

func extractArgsDigestField(m map[string]any) string {
	for _, key := range []string{hookFieldToolInput, hookFieldToolArgs, hookFieldArgs} {
		if sub, ok := m[key]; ok {
			if raw, err := json.Marshal(sub); err == nil {
				return string(raw)
			}
		}
	}
	if tc, ok := m[hookFieldToolCall].(map[string]any); ok {
		if sub, ok := tc[hookFieldArgs]; ok {
			if raw, err := json.Marshal(sub); err == nil {
				return string(raw)
			}
		}
	}
	return ""
}

func extractTargetFileField(m map[string]any) string {
	return firstNonEmpty(
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "TargetFile"),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "Path"),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, hookFieldFilePath),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, hookFieldFilePathCamel),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, hookFieldPath),
		extractNestedString(m, hookFieldToolInput, hookFieldFilePath),
		extractNestedString(m, hookFieldToolInput, hookFieldFilePathCamel),
		extractNestedString(m, hookFieldToolInput, hookFieldDirPath),
		extractNestedString(m, hookFieldToolInput, hookFieldPath),
		extractNestedString(m, hookFieldToolInput, "notebook_path"),
		extractNestedString(m, hookFieldToolArgs, hookFieldFilePath),
		extractNestedString(m, hookFieldToolArgs, hookFieldFilePathCamel),
		extractNestedString(m, hookFieldToolArgs, hookFieldDirPath),
		extractNestedString(m, hookFieldToolArgs, hookFieldPath),
		extractNestedString(m, hookFieldArgs, hookFieldFilePath),
		extractNestedString(m, hookFieldArgs, hookFieldFilePathCamel),
		extractNestedString(m, hookFieldArgs, hookFieldDirPath),
		extractNestedString(m, hookFieldArgs, hookFieldPath),
		extractStringField(m, hookFieldFilePath),
		extractStringField(m, hookFieldFilePathCamel),
		extractPatchTargetFile(m),
	)
}

func extractPatchBody(m map[string]any) string {
	for _, field := range []string{hookFieldPatchText, "patch", "input"} {
		if body := firstNonEmpty(
			extractNestedString(m, hookFieldToolInput, field),
			extractNestedString(m, hookFieldToolArgs, field),
			extractNestedString(m, hookFieldArgs, field),
			extractDeepString(m, hookFieldToolCall, hookFieldArgs, field),
		); body != "" {
			return body
		}
	}
	if cmdBody := extractCommandField(m); isApplyPatchEnvelope(cmdBody) {
		return cmdBody
	}
	return ""
}

func isApplyPatchEnvelope(s string) bool {
	return strings.Contains(s, "*** Begin Patch") ||
		strings.Contains(s, "*** Update File:") ||
		strings.Contains(s, "*** Add File:") ||
		strings.Contains(s, "*** Delete File:")
}

func extractPatchTargetFile(m map[string]any) string {
	patch := extractPatchBody(m)
	if patch == "" {
		return ""
	}
	for _, line := range strings.Split(patch, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, prefix := range []string{"*** Update File:", "*** Add File:", "*** Delete File:"} {
			if strings.HasPrefix(trimmed, prefix) {
				candidate := strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
				if candidate != "" {
					return candidate
				}
			}
		}
	}
	return ""
}

func extractCommandField(m map[string]any) string {
	return firstNonEmpty(
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "CommandLine"),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, hookFieldCommand),
		extractNestedString(m, hookFieldToolInput, hookFieldCommand),
		extractNestedString(m, hookFieldToolArgs, hookFieldCommand),
		extractNestedString(m, hookFieldToolArgs, "CommandLine"),
		extractNestedString(m, hookFieldArgs, hookFieldCommand),
		extractStringField(m, hookFieldCommand),
	)
}

func extractTargetURLField(m map[string]any) string {
	return firstNonEmpty(
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "url"),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "URL"),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "uri"),
		extractNestedString(m, hookFieldToolInput, "url"),
		extractNestedString(m, hookFieldToolInput, "uri"),
		extractNestedString(m, hookFieldToolArgs, "url"),
		extractNestedString(m, hookFieldToolArgs, "uri"),
		extractNestedString(m, hookFieldArgs, "url"),
		extractNestedString(m, hookFieldArgs, "uri"),
	)
}

func extractWrittenContentField(m map[string]any) string {
	return firstNonEmpty(
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "Content"),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "Replacement"),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, "content"),
		extractDeepString(m, hookFieldToolCall, hookFieldArgs, hookFieldPatchText),
		extractNestedString(m, hookFieldToolInput, "content"),
		extractNestedString(m, hookFieldToolInput, "new_string"),
		extractNestedString(m, hookFieldToolInput, hookFieldPatchText),
		extractNestedString(m, hookFieldToolArgs, "content"),
		extractNestedString(m, hookFieldToolArgs, "new_string"),
		extractNestedString(m, hookFieldToolArgs, hookFieldPatchText),
		extractNestedString(m, hookFieldArgs, "content"),
		extractNestedString(m, hookFieldArgs, "new_string"),
		extractPatchBody(m),
		extractCursorEditsContent(m),
	)
}

func extractBoolField(m map[string]any, key string) bool {
	if b, ok := m[key].(bool); ok {
		return b
	}
	return false
}

func extractStringField(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func extractNestedString(m map[string]any, k1, k2 string) string {
	sub, ok := m[k1].(map[string]any)
	if !ok {
		return ""
	}
	return extractStringField(sub, k2)
}

func extractDeepString(m map[string]any, k1, k2, k3 string) string {
	sub, ok := m[k1].(map[string]any)
	if !ok {
		return ""
	}
	return extractNestedString(sub, k2, k3)
}

func extractStringSlice(m map[string]any, key string) []string {
	arr, ok := m[key].([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, item := range arr {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" && v != "null" {
			return v
		}
	}
	return ""
}

func resolveHookWorkspaceDir(p *shellguard.HookPayload, hermeticDir string) string {
	if hermeticDir != "" {
		return hermeticDir
	}
	if p != nil && p.IsCursorEvent && p.Cwd != "" {
		return p.Cwd
	}
	if len(p.WorkspacePaths) > 0 {
		return p.WorkspacePaths[0]
	}
	if p.Cwd != "" {
		return p.Cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// extractToolResponseText normalizes PostToolUse and AfterTool output/error fields across agent schemas.
func extractToolResponseText(m map[string]any) string {
	for _, key := range []string{"tool_response", "toolResponse", "toolResult"} {
		raw, ok := m[key]
		if !ok || raw == nil {
			continue
		}
		if s, isStr := raw.(string); isStr && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		if sub, isMap := raw.(map[string]any); isMap {
			if joined := collectResponseSubfields(sub); joined != "" {
				return joined
			}
		}
	}
	return firstNonEmpty(extractStringField(m, "stderr"), extractStringField(m, "error"))
}

func collectResponseSubfields(sub map[string]any) string {
	var parts []string
	for _, k := range []string{"stderr", "error", "output", "stdout", "llmContent", "returnDisplay"} {
		if v := extractStringField(sub, k); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "\n")
}
