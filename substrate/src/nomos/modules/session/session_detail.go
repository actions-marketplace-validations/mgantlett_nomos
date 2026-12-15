package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultDetailEventLimit bounds the default Turn Stream window when no explicit limit is passed.
const DefaultDetailEventLimit = 150

// SessionEvent captures a discrete causal milestone or action within a session (#SessionEvent).
type SessionEvent struct {
	Type       string `json:"type"` // USER_REQUEST, THINKING, MODEL_REPLY, TOOL_CALL, PLAN, RECEIPT
	Timestamp  string `json:"timestamp,omitempty"`
	Title      string `json:"title"`
	Detail     string `json:"detail,omitempty"`
	Output     string `json:"output,omitempty"`
	Tool       string `json:"tool,omitempty"`
	SubagentID string `json:"subagent_id,omitempty"`
	IsError    bool   `json:"is_error,omitempty"`
}

// SessionDetail captures the deep causal inspection telemetry of an agent session (#SessionDetail).
type SessionDetail struct {
	AgentSession
	ToolsSummary    map[string]int       `json:"tools_summary"`
	FilesTouched    []SessionFileTouch   `json:"files_touched,omitempty"`
	Events          []SessionEvent       `json:"events"`
	TotalEvents     int                  `json:"total_events"`
	EventsTruncated bool                 `json:"events_truncated,omitempty"`
	RecentPrompts   []string             `json:"recent_prompts,omitempty"`
	Sentinel        *SentinelScorecard   `json:"sentinel,omitempty"`
	Trajectory      *SessionTrajectory   `json:"trajectory,omitempty"`
	Deliberation    *DeliberationMetrics `json:"deliberation,omitempty"`
	Persona         string               `json:"persona,omitempty"`
}

type transcriptLine struct {
	Source    string            `json:"source"`
	Type      string            `json:"type"`
	CreatedAt string            `json:"created_at"`
	Status    string            `json:"status"`
	Content   string            `json:"content"`
	Thinking  string            `json:"thinking,omitempty"`
	ToolCalls []rawToolCallItem `json:"tool_calls"`
}

type rawToolCallItem struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

// GetSessionDetail discovers and deeply parses an individual agent session by ID across ledger and providers.
func GetSessionDetail(rootOverride, repoRoot, sessionID string) (*SessionDetail, error) {
	return GetSessionDetailWithOptions(rootOverride, repoRoot, sessionID, DefaultDetailEventLimit)
}

// GetSessionDetailWithOptions discovers and parses an agent session using eventLimit (0 returns all events).
func GetSessionDetailWithOptions(rootOverride, repoRoot, sessionID string, eventLimit int) (*SessionDetail, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, fmt.Errorf("session ID cannot be empty")
	}
	if eventLimit < 0 {
		eventLimit = DefaultDetailEventLimit
	}
	activeWorktrees := discoverActiveWorktrees(repoRoot)
	return buildSessionDetailWithLedger(rootOverride, repoRoot, sessionID, activeWorktrees, eventLimit)
}

func newSessionDetail(baseSess *AgentSession, repoRoot string) *SessionDetail {
	return &SessionDetail{
		AgentSession: *baseSess,
		ToolsSummary: make(map[string]int),
		Events:       make([]SessionEvent, 0),
		Persona:      detectPersona(baseSess, repoRoot),
	}
}

func finalizeSessionDetail(detail *SessionDetail, sentinelLines []string, repoRoot string) {
	detail.Deliberation = ComputeDeliberationFromEvents(detail.Events)
	trimDetailHistory(detail)
	detail.Sentinel = EvaluateSentinel(detail, sentinelLines, repoRoot)
	detail.Trajectory = InferTrajectory(detail, sentinelLines)
}

func appendUserRequestEvent(detail *SessionDetail, ts, content string) {
	title := cleanSummary(content)
	if title == "" {
		return
	}
	detail.RecentPrompts = append(detail.RecentPrompts, title)
	detail.Events = append(detail.Events, SessionEvent{
		Type: "USER_REQUEST", Timestamp: ts, Title: title, Detail: cleanFullPrompt(content),
	})
}

func marshalSyntheticAssistantLine(ts string, calls []rawToolCallItem) string {
	if len(calls) == 0 {
		return ""
	}
	raw, err := json.Marshal(map[string]any{"type": "assistant", "created_at": ts, "tool_calls": calls})
	if err != nil {
		return ""
	}
	return string(raw)
}

// detectPersona classifies the active session persona from workspace boundaries and prompt keywords.
func detectPersona(sess *AgentSession, repoRoot string) string {
	lower := strings.ToLower(repoRoot + " " + sess.WorktreePath + " " + sess.RecentSummary)
	if isDownstreamConsumerContext(repoRoot, sess.WorktreePath) {
		return "CONSUMER_MODE"
	}
	if strings.Contains(lower, "audit") || strings.Contains(lower, "open-core") {
		return "AUDITOR_MODE"
	}
	return "SUBSTRATE_ARCHITECT"
}

// isDownstreamConsumerContext reports whether repoRoot and worktreePath belong to an external
// downstream consumer workspace rather than an authorized Nomos Substrate or plugin workspace
// (@intent nomos_hermetic_worktree_spec.md).
func isDownstreamConsumerContext(repoRoot, worktreePath string) bool {
	if hasAuthorizedNomosEntrypoint(repoRoot, worktreePath) {
		return false
	}
	if repoRoot != "" && filepath.Base(repoRoot) != "nomos" {
		return true
	}
	if worktreePath != "" && !strings.Contains(filepath.ToSlash(worktreePath), "/nomos-") {
		return true
	}
	return false
}

// hasAuthorizedNomosEntrypoint inspects candidate workspace roots for canonical Nomos
// CLI or plugin command directories (substrate/cmd/nomos or substrate/cmd/nomos-plugin-*).
func hasAuthorizedNomosEntrypoint(repoRoot, worktreePath string) bool {
	for _, root := range candidateWorkspaceRoots(repoRoot, worktreePath) {
		if isAuthorizedNomosCommandRoot(root) {
			return true
		}
	}
	return false
}

// candidateWorkspaceRoots returns ordered candidate filesystem roots for worktreePath and repoRoot.
func candidateWorkspaceRoots(repoRoot, worktreePath string) []string {
	var roots []string
	if worktreePath != "" {
		if !filepath.IsAbs(worktreePath) && repoRoot != "" {
			roots = append(roots, filepath.Join(repoRoot, worktreePath))
		}
		roots = append(roots, worktreePath)
	}
	if repoRoot != "" {
		roots = append(roots, repoRoot)
	}
	return roots
}

// isAuthorizedNomosCommandRoot reports whether root contains substrate/cmd/nomos
// or at least one substrate/cmd/nomos-plugin-* command directory.
func isAuthorizedNomosCommandRoot(root string) bool {
	if root == "" {
		return false
	}
	cmdDir := filepath.Join(root, "substrate", "cmd", "nomos")
	if _, err := os.Stat(cmdDir); err == nil {
		return true
	}
	matches, err := filepath.Glob(filepath.Join(root, "substrate", "cmd", "nomos-plugin-*"))
	return err == nil && len(matches) > 0
}

// populateDetailFromLines unmarshals JSONL transcript lines into structured session events and deliberation telemetry.
func populateDetailFromLines(detail *SessionDetail, lines []string) {
	populateDetailFromLinesEnriched(detail, lines, DefaultDetailEventLimit)
}

// processDetailItem routes a single parsed transcript line into user, thinking, or tool-call events.
func processDetailItem(detail *SessionDetail, item *transcriptLine) {
	if item.Type == "USER_INPUT" {
		recordUserEvent(detail, item)
		return
	}
	if item.Thinking != "" {
		detail.Events = append(detail.Events, SessionEvent{
			Type:      "THINKING",
			Timestamp: item.CreatedAt,
			Title:     "Agent Deliberation",
			Detail:    item.Thinking,
		})
	}
	for _, tc := range item.ToolCalls {
		recordToolCall(detail, item, &tc)
	}
}

// recordUserEvent appends a normalized user prompt summary and full request event.
func recordUserEvent(detail *SessionDetail, item *transcriptLine) {
	appendUserRequestEvent(detail, item.CreatedAt, item.Content)
}

// cleanFullPrompt extracts bounded user prompt text and strips wrapper tags.
func cleanFullPrompt(content string) string {
	clean := strings.TrimSpace(content)
	if strings.Contains(clean, "<USER_REQUEST>") {
		start := strings.Index(clean, "<USER_REQUEST>") + len("<USER_REQUEST>")
		end := strings.Index(clean, "</USER_REQUEST>")
		if end > start {
			clean = clean[start:end]
		}
	}
	clean = strings.TrimSpace(clean)
	if len(clean) > 800 {
		return clean[:797] + "..."
	}
	return clean
}

// cleanSummary produces a single-line headline from raw prompt content.
func cleanSummary(content string) string {
	clean := cleanFullPrompt(content)
	lines := strings.Split(clean, "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "<") {
			if len(l) > 80 {
				return l[:77] + "..."
			}
			return l
		}
	}
	if len(clean) > 80 {
		return clean[:77] + "..."
	}
	return clean
}

// recordToolCall increments tool usage counters and records significant tool events.
func recordToolCall(detail *SessionDetail, item *transcriptLine, tc *rawToolCallItem) {
	toolName := tc.Name
	if toolName == "" {
		return
	}
	detail.ToolsSummary[toolName]++

	if isSignificantTool(toolName) {
		title := extractToolTitle(tc)
		toolDetail := extractToolDetail(tc)
		detail.Events = append(detail.Events, SessionEvent{
			Type:      eventTypeToolCall,
			Timestamp: item.CreatedAt,
			Title:     title,
			Detail:    toolDetail,
			Tool:      toolName,
			IsError:   item.Status == "ERROR",
		})
	}
}

// significantToolNames enumerates canonical tool names surfaced in causal event timelines.
var significantToolNames = map[string]bool{
	"run_command": true, "write_to_file": true, "replace_file_content": true, "multi_replace_file_content": true,
	"edit_file": true, "write_file": true, "read_file": true, "find_by_name": true, "list_dir": true,
	"search_web": true, "invoke_subagent": true, "apply_patch": true,
	"browser_subagent": true, "generate_image": true, "grep_search": true, "view_file": true, "read_url_content": true, "ask_question": true,
	"Bash": true, "Read": true, "Write": true, "Edit": true, "MultiEdit": true, "Grep": true, "Glob": true, "WebFetch": true, "WebSearch": true,
	"bash": true, "read": true, "write": true, "edit": true, "grep": true, "glob": true,
}

// extractToolDetail extracts the primary command, path, or query parameter from tool arguments.
func extractToolDetail(tc *rawToolCallItem) string {
	if tc.Args == nil {
		return ""
	}
	priorityKeys := []string{
		"CommandLine", "command", "Path", "TargetFile", "AbsolutePath",
		"file_path", "filePath", "path", "Query", "query", "pattern", "Url", "url", "Prompt",
	}
	for _, k := range priorityKeys {
		if val, ok := tc.Args[k]; ok && val != nil {
			s := strings.Trim(fmt.Sprintf("%v", val), "\"")
			if len(s) > 160 {
				return s[:157] + "..."
			}
			return s
		}
	}
	return ""
}

// extractToolTitle extracts a human-readable summary label for a tool call.
func extractToolTitle(tc *rawToolCallItem) string {
	if tc.Args != nil {
		valToString := func(v any) string {
			if s, ok := v.(string); ok {
				return strings.Trim(s, "\"")
			}
			return fmt.Sprintf("%v", v)
		}
		if summary, ok := tc.Args["toolSummary"]; ok && summary != nil {
			return valToString(summary)
		}
		if action, ok := tc.Args["toolAction"]; ok && action != nil {
			return valToString(action)
		}
	}
	return tc.Name
}

// isSignificantTool reports whether name belongs to the causal timeline allowlist.
func isSignificantTool(name string) bool {
	return significantToolNames[name]
}

// trimDetailHistory bounds stored events and recent prompts for compact JSON payloads.
func trimDetailHistory(detail *SessionDetail) {
	applyDetailEventLimit(detail, DefaultDetailEventLimit)
}
