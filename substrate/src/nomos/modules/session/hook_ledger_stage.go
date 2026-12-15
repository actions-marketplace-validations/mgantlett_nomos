// @intent software_physics_engine_spec.md
package session

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func applyWorkspaceAndParentContext(rec *HookLedgerRecord, in HookLifecycleInput, ledgerDir string, now time.Time) {
	rec.LastActiveAt = now
	if pID := strings.TrimSpace(in.ParentSessionID); pID != "" && pID != rec.ID {
		rec.ParentSessionID = pID
		registerChildOnParent(ledgerDir, pID, rec.ID, now)
	}
	for _, candidate := range append([]string{in.WorkspaceDir, in.TargetFile, in.CommandLine}, in.TargetFiles...) {
		observePathAndTaskTokens(rec, in.WorkspaceDir, candidate)
	}
	if rec.Repo == "" && in.WorkspaceDir != "" {
		rec.Repo = detectSessionRepo(rec.WorktreePath, in.WorkspaceDir, in.WorkspaceDir)
	}
}

func observePathAndTaskTokens(rec *HookLedgerRecord, baseDir, sample string) {
	trimmed := strings.TrimSpace(sample)
	if trimmed == "" {
		return
	}
	slash := filepath.ToSlash(trimmed)
	if strings.HasPrefix(slash, "worktrees/") && strings.TrimSpace(baseDir) != "" {
		slash = filepath.ToSlash(filepath.Join(strings.TrimSpace(baseDir), trimmed))
	}
	if strings.TrimSpace(os.Getenv("NOMOS_HOME")) == "" && isInsideTempDir(slash) {
		return
	}
	idx := strings.Index(slash, "/worktrees/")
	if idx < 0 {
		if strings.HasPrefix(slash, "worktrees/") {
			recordObservedWorktreeSegment(rec, "", slash[len("worktrees/"):])
		}
		return
	}
	recordObservedWorktreeSegment(rec, slash[:idx+len("/worktrees/")], slash[idx+len("/worktrees/"):])
}

func recordObservedWorktreeSegment(rec *HookLedgerRecord, prefix, rest string) {
	seg := rest
	if end := strings.IndexAny(seg, "/ \"';&\n\t)"); end >= 0 {
		seg = seg[:end]
	}
	if seg == "" {
		return
	}
	wt := prefix + seg
	if prefix == "" {
		wt = "worktrees/" + seg
	}
	rec.WorktreePath = wt
	rec.Repo = detectSessionRepo(wt, wt, "")
	rec.UnboundReads = 0
	if tk := taskKeyRegex.FindString(seg); tk != "" {
		rec.TaskKeys = appendRecentTaskKey(rec.TaskKeys, tk)
	}
}

func appendRecentTaskKey(keys []string, key string) []string {
	if key == "" {
		return keys
	}
	var filtered []string
	for _, k := range keys {
		if k != key {
			filtered = append(filtered, k)
		}
	}
	return append([]string{key}, filtered...)
}

func dispatchStageMutation(rec *HookLedgerRecord, in HookLifecycleInput, ledgerDir string, now time.Time) {
	ts := now.UTC().Format(time.RFC3339)
	switch in.Stage {
	case HookStageSessionStart:
		if rec.TurnCount == 0 || rec.SelfStopped {
			rec.TurnCount++
		}
		rec.SelfStopped = false
		rec.AwaitingQuestion = false
		appendBoundedLedgerEvent(rec, SessionEvent{Type: "PLAN", Timestamp: ts, Title: "Session Handshake", Detail: rec.Repo})
	case HookStagePreTool:
		applyPreToolMutation(rec, in, ts, now)
	case HookStagePostTool:
		applyPostToolMutation(rec, in, ledgerDir, now)
	case HookStageStop:
		applyStopMutation(rec, in, ts)
	}
}

func applyPreToolMutation(rec *HookLedgerRecord, in HookLifecycleInput, ts string, now time.Time) {
	if rec.TurnCount == 0 || rec.SelfStopped {
		rec.TurnCount++
	}
	rec.SelfStopped = false
	rec.AwaitingQuestion = false
	tool := strings.TrimSpace(in.ToolName)
	if tool == "" {
		tool = "tool"
	}
	if in.Denied {
		rec.GateBlocked = true
		appendBoundedLedgerEvent(rec, SessionEvent{
			Type:      eventTypeToolCall,
			Timestamp: ts,
			Title:     "Blocked: " + tool,
			Detail:    truncateString(in.DenyReason, 240),
			Tool:      tool,
			IsError:   true,
		})
		return
	}
	rec.ToolCallCount++
	if rec.ToolsSummary == nil {
		rec.ToolsSummary = make(map[string]int)
	}
	rec.ToolsSummary[tool]++
	recordLedgerToolEffects(rec, in, tool, ts, now)
}

func recordLedgerToolEffects(rec *HookLedgerRecord, in HookLifecycleInput, tool, ts string, now time.Time) {
	if isDelegationToolName(tool) {
		rec.SpawnedSubagents++
		rec.LastDelegationAt = now
		appendBoundedLedgerEvent(rec, SessionEvent{
			Type:      eventTypeToolCall,
			Timestamp: ts,
			Title:     "Spawned subagent",
			Tool:      tool,
		})
		return
	}
	if isQuestionToolName(tool) {
		rec.AwaitingQuestion = true
	}
	recordLedgerFileTouches(rec, tool, in.TargetFile, in.TargetFiles)
	observeLedgerCommandFlags(rec, in.CommandLine)
	detail := strings.TrimSpace(in.CommandLine)
	if detail == "" {
		detail = strings.TrimSpace(in.TargetFile)
	}
	appendBoundedLedgerEvent(rec, SessionEvent{
		Type:      eventTypeToolCall,
		Timestamp: ts,
		Title:     tool,
		Detail:    truncateString(detail, 240),
		Tool:      tool,
	})
}

func recordLedgerFileTouches(rec *HookLedgerRecord, tool, primary string, targets []string) {
	action := classifyFileTouchAction(tool)
	if action == "" {
		return
	}
	if action == TouchActionRead && rec.WorktreePath == "" && len(rec.TaskKeys) == 0 {
		rec.UnboundReads++
	}
	list := targets
	if len(list) == 0 && primary != "" {
		list = []string{primary}
	}
	if rec.FileTouches == nil {
		rec.FileTouches = make(map[string]SessionFileTouch)
	}
	for _, raw := range list {
		p := strings.TrimSpace(raw)
		if p != "" && !strings.Contains(filepath.ToSlash(p), "/antigravity/brain/") {
			updateSingleFileTouch(rec, p, action)
		}
	}
}

func updateSingleFileTouch(rec *HookLedgerRecord, path, action string) {
	cur, exists := rec.FileTouches[path]
	if !exists {
		if len(rec.FileTouches) >= maxLedgerFiles {
			return
		}
		cur = SessionFileTouch{Path: path, Action: action, Count: 1}
	} else {
		cur.Count++
		if cur.Action == TouchActionRead && action != TouchActionRead {
			cur.Action = action
		}
	}
	rec.FileTouches[path] = cur
	if action != TouchActionRead {
		rec.VerifiedPass = false
		rec.EditedFiles = appendBoundedString(rec.EditedFiles, path, maxLedgerFiles)
	}
}

func observeLedgerCommandFlags(rec *HookLedgerRecord, cmd string) {
	if strings.TrimSpace(cmd) == "" || strings.Contains(cmd, "--help") || strings.Contains(cmd, " -h") {
		return
	}
	if nomosAllocCmdRe.MatchString(cmd) {
		rec.UnboundReads = 0
		if tk := taskKeyRegex.FindString(cmd); tk != "" {
			rec.TaskKeys = appendRecentTaskKey(rec.TaskKeys, tk)
		}
	}
	if nomosSyncCmdRe.MatchString(cmd) {
		if tk := taskKeyRegex.FindString(cmd); tk != "" {
			rec.TaskKeys = appendRecentTaskKey(rec.TaskKeys, tk)
		}
	}
}

func applyPostToolMutation(rec *HookLedgerRecord, in HookLifecycleInput, ledgerDir string, now time.Time) {
	if isDelegationToolName(in.ToolName) && in.ToolResponse != "" {
		for _, m := range subagentRespUUIDRe.FindAllStringSubmatch(in.ToolResponse, -1) {
			if len(m) > 1 && m[1] != rec.ID {
				childID := strings.TrimSpace(m[1])
				rec.SpawnedChildIDs = appendBoundedString(rec.SpawnedChildIDs, childID, 64)
				bindParentOnChild(ledgerDir, rec.ID, childID, rec.WorktreePath, rec.Repo, now)
			}
		}
	}
	if nomosVerifyCmdRe.MatchString(in.CommandLine) && !strings.Contains(in.CommandLine, "--impact") {
		failed := containsVerifyFailureToken(in.ToolResponse)
		rec.GateBlocked = failed
		rec.VerifiedPass = !failed
	}
	if nomosSyncCmdRe.MatchString(in.CommandLine) && !containsVerifyFailureToken(in.ToolResponse) {
		rec.GateBlocked = false
		rec.VerifiedPass = true
		rec.Synced = true
	}
}

func applyStopMutation(rec *HookLedgerRecord, in HookLifecycleInput, ts string) {
	if in.StopBlocked {
		rec.SelfStopped = false
		rec.GateBlocked = true
		appendBoundedLedgerEvent(rec, SessionEvent{
			Type:      eventTypeToolCall,
			Timestamp: ts,
			Title:     "Stop Gate Blocked",
			Detail:    truncateString(in.DenyReason, 240),
			Tool:      "stop",
			IsError:   true,
		})
		return
	}
	rec.SelfStopped = true
}

func appendBoundedLedgerEvent(rec *HookLedgerRecord, ev SessionEvent) {
	rec.Events = append(rec.Events, ev)
	if len(rec.Events) > maxHookLedgerEvents {
		rec.Events = rec.Events[len(rec.Events)-maxHookLedgerEvents:]
	}
}

func appendBoundedString(items []string, val string, max int) []string {
	for _, existing := range items {
		if existing == val {
			return items
		}
	}
	if len(items) >= max {
		return items
	}
	return append(items, val)
}

func isDelegationToolName(tool string) bool {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "invoke_subagent", "task", "dispatch_agent", "spawn_agent", "delegate_task", "subagent":
		return true
	}
	return false
}

func isQuestionToolName(tool string) bool {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "ask_question", "askuserquestion", "ask_followup_question", "ask_user":
		return true
	}
	return false
}

func classifyFileTouchAction(tool string) string {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "write", "write_file", "write_to_file", "create_file":
		return TouchActionWritten
	case "edit", "multiedit", "notebookedit", "edit_file", "replace", "replace_file_content", "multi_replace_file_content", "apply_patch":
		return TouchActionEdited
	case TouchActionRead, "read_file", "view_file", "glob", "grep", "grep_search", "search_file_content", "list_directory":
		return TouchActionRead
	}
	return ""
}

func containsVerifyFailureToken(resp string) bool {
	lower := strings.ToLower(strings.TrimSpace(resp))
	if lower == "" {
		return false
	}
	for _, tok := range []string{"verification failed", "dod verification failed", "exited with code 1", "exit status 1", "[err_"} {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

func truncateString(s string, max int) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) <= max {
		return trimmed
	}
	return trimmed[:max-3] + "..."
}

func sortFileTouchMap(m map[string]SessionFileTouch) []SessionFileTouch {
	if len(m) == 0 {
		return nil
	}
	out := make([]SessionFileTouch, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Path < out[j].Path
	})
	return out
}
