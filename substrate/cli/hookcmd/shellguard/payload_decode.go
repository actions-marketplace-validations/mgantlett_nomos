// @intent task_lifecycle_cli_spec.md
// @intent nomos_hermetic_worktree_spec.md
package shellguard

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

var (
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
)

// ParseHookPayload decodes and normalizes an incoming JSON hook payload across all 8 Tier 1 agent harnesses.
// @intent task_lifecycle_cli_spec.md
func ParseHookPayload(raw []byte) *HookPayload {
	p := &HookPayload{}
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
	_, hasToolArgs := m["toolArgs"]
	p.HasToolInput = hasToolInput || hasToolArgs
	_, hasSessionID := m["session_id"]
	p.SessionID = FirstNonEmpty(
		strField(m, "session_id"), strField(m, "sessionId"), strField(m, "sessionID"),
		strField(m, "conversationId"), strField(m, "conversation_id"),
		strField(m, "trajectory_id"), strField(m, "execution_id"),
	)
	p.ParentSessionID = FirstNonEmpty(
		strField(m, "parent_session_id"), strField(m, "parentSessionId"),
		strField(m, "parentConversationId"), strField(m, "parent_conversation_id"),
		strings.TrimSpace(os.Getenv("NOMOS_PARENT_SESSION_ID")),
	)
	p.IsAntigravityEvent = hasAnyKey(m, "toolCall", "invocationNum", "terminationReason", "conversationId", "stepIdx")
	if p.IsAntigravityEvent && p.SessionID == "" {
		p.SessionID = strings.TrimSpace(os.Getenv("ANTIGRAVITY_CONVERSATION_ID"))
	}
	p.IsWindsurfEvent = isWindsurfEnvelope(m)
	p.IsCursorEvent = !p.IsWindsurfEvent && isCursorEnvelope(m, p.IsAntigravityEvent)
	_, p.IsPostInvoke = m["invocationNum"]
	p.TerminationReason = strField(m, "terminationReason")
	containers := argContainers(m)
	p.Cwd = FirstNonEmpty(lookupInMaps(containers, "cwd", "Cwd", "workdir", "working_directory"), strField(m, "cwd"))
	p.WorkspacePaths = strSlice(m, "workspacePaths")
	p.ToolName = FirstNonEmpty(nestedStr(m, "toolCall", "name"), strField(m, "tool_name"), strField(m, "toolName"), strField(m, "tool"))
	eventName := strField(m, "hook_event_name")
	p.IsClaudeEvent, p.IsGeminiEvent = classifyEventFamily(eventName, p.ToolName, p.HasToolInput, hasSessionID)
	if p.IsAntigravityEvent {
		p.IsGeminiEvent = false
	}
	p.StopHookActive = boolField(m, "stop_hook_active") || boolField(m, "stopHookActive")
	populateToolTargetFields(p, m, containers)
	normalizeCursorPayload(p, m, eventName)
	normalizeWindsurfPayload(p, m)
	p.AgentVendor = classifyAgentVendor(p, m, eventName)
	return p
}

func populateToolTargetFields(p *HookPayload, m map[string]any, containers []map[string]any) {
	cmdField := FirstNonEmpty(lookupInMaps(containers, "CommandLine", "command"), strField(m, "command"))
	patchBody := extractPatchBody(containers, cmdField)
	p.TargetFile = FirstNonEmpty(
		lookupInMaps(containers, "TargetFile", "Path", "file_path", "filePath", "dir_path", "path", "notebook_path"),
		strField(m, "file_path"),
		strField(m, "filePath"),
		firstPatchHeaderTarget(patchBody),
	)
	p.TargetFiles = collectAllTargetFiles(containers, patchBody, p.TargetFile)
	p.TargetURL = lookupInMaps(containers, "url", "URL", "uri")
	p.WrittenContent = FirstNonEmpty(
		lookupInMaps(containers, "Content", "Replacement", "content", "new_string", "new_str", "file_text", "patchText"),
		patchBody,
		extractEditsSliceContent(m),
	)
	p.CommandLine = cmdField
	if strings.EqualFold(strings.TrimSpace(p.ToolName), "apply_patch") && isApplyPatchEnvelope(p.CommandLine) {
		p.CommandLine = ""
	}
	p.ArgsDigest = extractArgsDigest(m)
	p.ToolResponseText = extractToolResponseText(m)
}

// ResolveWorkspaceDir selects hermeticDir, Cursor Cwd, WorkspacePaths[0], Cwd, or os.Getwd().
// Ignores bare filesystem root paths (such as OpenCode's default worktree="/") in favor of os.Getwd().
func ResolveWorkspaceDir(p *HookPayload, hermeticDir string) string {
	if hermeticDir != "" {
		return hermeticDir
	}
	if p != nil {
		if p.IsCursorEvent && isUsableWorkspacePath(p.Cwd) {
			return p.Cwd
		}
		if len(p.WorkspacePaths) > 0 && isUsableWorkspacePath(p.WorkspacePaths[0]) {
			return p.WorkspacePaths[0]
		}
		if isUsableWorkspacePath(p.Cwd) {
			return p.Cwd
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func isUsableWorkspacePath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	clean := filepath.Clean(trimmed)
	return clean != filepath.Dir(clean)
}

// FirstNonEmpty returns the first non-empty string not equal to literal "null".
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" && v != "null" {
			return v
		}
	}
	return ""
}

func classifyEventFamily(eventName, toolName string, hasToolInput, hasSessionID bool) (bool, bool) {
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

func normalizeToolArgsMap(m map[string]any) {
	raw, ok := m["toolArgs"].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err == nil && decoded != nil {
		m["toolArgs"] = decoded
	}
}

func argContainers(m map[string]any) []map[string]any {
	var out []map[string]any
	if tc, ok := m["toolCall"].(map[string]any); ok {
		if sub, subOK := tc["args"].(map[string]any); subOK {
			out = append(out, sub)
		}
	}
	for _, key := range []string{"tool_input", "toolArgs", "args"} {
		if sub, ok := m[key].(map[string]any); ok {
			out = append(out, sub)
		}
	}
	return out
}

func lookupInMaps(containers []map[string]any, keys ...string) string {
	for _, sub := range containers {
		for _, k := range keys {
			if v := strField(sub, k); v != "" && v != "null" {
				return v
			}
		}
	}
	return ""
}

func extractArgsDigest(m map[string]any) string {
	for _, key := range []string{"tool_input", "toolArgs", "args"} {
		if sub, ok := m[key]; ok {
			if s := marshalJSONString(sub); s != "" {
				return s
			}
		}
	}
	if tc, ok := m["toolCall"].(map[string]any); ok {
		if sub, ok := tc["args"]; ok {
			return marshalJSONString(sub)
		}
	}
	return ""
}

func marshalJSONString(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}

func extractPatchBody(containers []map[string]any, cmdField string) string {
	for _, field := range []string{"patchText", "patch", "input"} {
		if body := lookupInMaps(containers, field); body != "" {
			return body
		}
	}
	if isApplyPatchEnvelope(cmdField) {
		return cmdField
	}
	return ""
}

func isApplyPatchEnvelope(s string) bool {
	return strings.Contains(s, "*** Begin Patch") ||
		strings.Contains(s, "*** Update File:") ||
		strings.Contains(s, "*** Add File:") ||
		strings.Contains(s, "*** Delete File:")
}

func firstPatchHeaderTarget(patch string) string {
	for _, line := range strings.Split(patch, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, prefix := range []string{"*** Update File:", "*** Add File:", "*** Delete File:"} {
			if after, ok := strings.CutPrefix(trimmed, prefix); ok {
				if cand := strings.TrimSpace(after); cand != "" {
					return cand
				}
			}
		}
	}
	return ""
}

func collectAllTargetFiles(containers []map[string]any, patch, primary string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(raw string) {
		if trimmed := strings.TrimSpace(raw); trimmed != "" && trimmed != "null" && !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	add(primary)
	for _, sub := range containers {
		for _, sk := range []string{"paths", "Paths", "file_paths", "filePaths", "files", "TargetFiles"} {
			for _, item := range strSlice(sub, sk) {
				add(item)
			}
		}
	}
	for _, line := range strings.Split(patch, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, prefix := range []string{"*** Update File:", "*** Add File:", "*** Delete File:", "*** Move to:"} {
			if after, ok := strings.CutPrefix(trimmed, prefix); ok {
				add(after)
			}
		}
	}
	return out
}

func extractToolResponseText(m map[string]any) string {
	for _, key := range []string{"tool_response", "toolResponse", "toolResult", "tool_result"} {
		raw, ok := m[key]
		if !ok || raw == nil {
			continue
		}
		if s, isStr := raw.(string); isStr && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		if sub, isMap := raw.(map[string]any); isMap {
			if joined := joinResponseSubfields(sub); joined != "" {
				return joined
			}
		}
	}
	return FirstNonEmpty(strField(m, "stderr"), strField(m, "error"))
}

func joinResponseSubfields(sub map[string]any) string {
	var parts []string
	for _, k := range []string{"stderr", "error", "output", "stdout", "llmContent", "returnDisplay", "text_result_for_llm"} {
		if v := strField(sub, k); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "\n")
}

func buildSubKeyDigest(m map[string]any, keys ...string) string {
	digestMap := make(map[string]any)
	for _, key := range keys {
		if val, ok := m[key]; ok {
			digestMap[key] = val
		}
	}
	if len(digestMap) == 0 {
		return ""
	}
	return marshalJSONString(digestMap)
}

func extractEditsSliceContent(m map[string]any) string {
	rawEdits, ok := m["edits"].([]any)
	if !ok {
		if sub, subOK := m["tool_input"].(map[string]any); subOK {
			rawEdits, ok = sub["edits"].([]any)
		}
	}
	var parts []string
	for _, item := range rawEdits {
		if entry, isMap := item.(map[string]any); isMap {
			if s := strField(entry, "new_string"); s != "" {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func hasAnyKey(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if _, exists := m[k]; exists {
			return true
		}
	}
	return false
}

func boolField(m map[string]any, key string) bool {
	b, ok := m[key].(bool)
	return ok && b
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

func strSlice(m map[string]any, key string) []string {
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
