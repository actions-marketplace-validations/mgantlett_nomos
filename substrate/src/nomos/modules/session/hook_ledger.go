// @intent software_physics_engine_spec.md
package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Lifecycle stage and turn-state constants recorded by nomos hook commands.
const (
	HookStageSessionStart = "session-start"
	HookStagePreTool      = "pre-tool"
	HookStagePostTool     = "post-tool"
	HookStageStop         = "stop"

	TurnStateActive           = "ACTIVE"
	TurnStateRunningSubagents = "RUNNING_SUBAGENTS"
	TurnStateAwaitingOperator = "AWAITING_OPERATOR"
	TurnStateAwaitingQuestion = "AWAITING_QUESTION"
	TurnStateIdle             = "IDLE"
	TurnStateCompleted        = "COMPLETED"

	maxHookLedgerEvents = 150
	maxLedgerFiles      = 128
)

var (
	subagentRespUUIDRe = regexp.MustCompile(`(?i)(?:conversationId|conversation_id|session_id|sessionId)["'\s:=]+([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|ses_[a-zA-Z0-9_-]+)`)
	nomosVerifyCmdRe   = regexp.MustCompile(`(?:^|[;&|\n(])\s*(?:[A-Z0-9_]+=\S+\s+)*nomos\s+verify\b`)
	nomosSyncCmdRe     = regexp.MustCompile(`(?:^|[;&|\n(])\s*(?:[A-Z0-9_]+=\S+\s+)*nomos\s+task\s+sync\b`)
	nomosAllocCmdRe    = regexp.MustCompile(`(?:^|[;&|\n(])\s*(?:[A-Z0-9_]+=\S+\s+)*nomos\s+task\s+(?:start|chore)\b`)
)

// HookLifecycleInput carries normalized hook execution telemetry into the session ledger.
type HookLifecycleInput struct {
	Stage           string
	SessionID       string
	ParentSessionID string
	AgentType       string
	WorkspaceDir    string
	ToolName        string
	TargetFile      string
	TargetFiles     []string
	CommandLine     string
	ToolResponse    string
	DenyReason      string
	Denied          bool
	StopBlocked     bool
	ObservedAt      time.Time
}

// HookLedgerRecord stores the durable Nomos-owned state of a single agent conversation session.
type HookLedgerRecord struct {
	ID               string                      `json:"id"`
	ParentSessionID  string                      `json:"parent_session_id,omitempty"`
	SpawnedChildIDs  []string                    `json:"spawned_child_ids,omitempty"`
	AgentType        string                      `json:"agent_type"`
	Repo             string                      `json:"repo,omitempty"`
	WorktreePath     string                      `json:"worktree_path,omitempty"`
	TaskKeys         []string                    `json:"task_keys,omitempty"`
	StartedAt        time.Time                   `json:"started_at"`
	LastActiveAt     time.Time                   `json:"last_active_at"`
	LastDelegationAt time.Time                   `json:"last_delegation_at,omitempty"`
	TurnCount        int                         `json:"turn_count"`
	ToolCallCount    int                         `json:"tool_call_count"`
	SpawnedSubagents int                         `json:"spawned_subagents,omitempty"`
	UnboundReads     int                         `json:"unbound_reads,omitempty"`
	SelfStopped      bool                        `json:"self_stopped,omitempty"`
	AwaitingQuestion bool                        `json:"awaiting_question,omitempty"`
	GateBlocked      bool                        `json:"gate_blocked,omitempty"`
	VerifiedPass     bool                        `json:"verified_pass,omitempty"`
	Synced           bool                        `json:"synced,omitempty"`
	ToolsSummary     map[string]int              `json:"tools_summary,omitempty"`
	FileTouches      map[string]SessionFileTouch `json:"file_touches,omitempty"`
	EditedFiles      []string                    `json:"edited_files,omitempty"`
	Events           []SessionEvent              `json:"events,omitempty"`
}

// RecordHookLifecycleEvent updates the canonical Nomos session ledger for a hook invocation.
func RecordHookLifecycleEvent(in HookLifecycleInput) {
	if shouldSkipEphemeralLedgerWrite(in) {
		return
	}
	ledgerDir := filepath.Join(GetNomosSessionsDir(), "ledger")
	if err := os.MkdirAll(ledgerDir, 0o755); err != nil {
		return
	}
	now := in.ObservedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	sessionID := resolveEffectiveLedgerID(in.SessionID, in.WorkspaceDir)
	if sessionID == "" {
		return
	}
	rec := loadOrInitLedgerRecord(ledgerDir, sessionID, in.AgentType, now)
	applyWorkspaceAndParentContext(&rec, in, ledgerDir, now)
	dispatchStageMutation(&rec, in, ledgerDir, now)
	saveLedgerRecord(ledgerDir, rec)
}

func resolveEffectiveLedgerID(sessionID, workspaceDir string) string {
	if trimmed := strings.TrimSpace(sessionID); trimmed != "" {
		return trimmed
	}
	ws := strings.TrimSpace(workspaceDir)
	if ws == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(filepath.ToSlash(filepath.Clean(ws))))
	return "ws-" + hex.EncodeToString(sum[:8])
}

func loadOrInitLedgerRecord(ledgerDir, sessionID, agentType string, now time.Time) HookLedgerRecord {
	path := filepath.Join(ledgerDir, sanitizeSessionKey(sessionID)+".json")
	if data, err := os.ReadFile(path); err == nil {
		var rec HookLedgerRecord
		if json.Unmarshal(data, &rec) == nil && rec.ID != "" {
			if (rec.AgentType == "" || rec.AgentType == "Tier 1 Agent") && agentType != "" {
				rec.AgentType = agentType
			}
			return rec
		}
	}
	if agentType == "" {
		agentType = "Tier 1 Agent"
	}
	return HookLedgerRecord{
		ID:           sessionID,
		AgentType:    agentType,
		StartedAt:    now,
		LastActiveAt: now,
		ToolsSummary: make(map[string]int),
		FileTouches:  make(map[string]SessionFileTouch),
	}
}

func saveLedgerRecord(ledgerDir string, rec HookLedgerRecord) {
	if rec.ID == "" {
		return
	}
	path := filepath.Join(ledgerDir, sanitizeSessionKey(rec.ID)+".json")
	data, err := json.Marshal(rec)
	if err != nil {
		return
	}
	tmpPath := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if wErr := os.WriteFile(tmpPath, data, 0o600); wErr != nil {
		return
	}
	if rErr := os.Rename(tmpPath, path); rErr != nil {
		if rmErr := os.Remove(tmpPath); rmErr != nil {
			return
		}
	}
}

func loadAllLedgerRecords(ledgerDir string) []HookLedgerRecord {
	if ledgerDir == "" || !isDirPath(ledgerDir) {
		return nil
	}
	entries, err := os.ReadDir(ledgerDir)
	if err != nil {
		return nil
	}
	var out []HookLedgerRecord
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, rErr := os.ReadFile(filepath.Join(ledgerDir, e.Name()))
		if rErr != nil {
			continue
		}
		var rec HookLedgerRecord
		if json.Unmarshal(data, &rec) == nil && rec.ID != "" {
			out = append(out, rec)
		}
	}
	return out
}

func matchLedgerSessionID(ledgerDir, target string) string {
	lower := strings.ToLower(strings.TrimSpace(target))
	if lower == "" {
		return ""
	}
	records := loadAllLedgerRecords(ledgerDir)
	for _, rec := range records {
		if strings.EqualFold(rec.ID, lower) {
			return rec.ID
		}
	}
	for _, rec := range records {
		if strings.HasPrefix(strings.ToLower(rec.ID), lower) {
			return rec.ID
		}
	}
	return ""
}

// RecordWorktreeVerifyOutcome updates GateBlocked and VerifiedPass for all ledger sessions bound to worktreeDir.
func RecordWorktreeVerifyOutcome(worktreeDir string, passed bool) {
	if strings.TrimSpace(os.Getenv("NOMOS_HOME")) == "" && (isGoTestBinary() || isInsideTempDir(worktreeDir)) {
		return
	}
	cleanWt := filepath.ToSlash(filepath.Clean(strings.TrimSpace(worktreeDir)))
	if cleanWt == "" || cleanWt == "." {
		return
	}
	ledgerDir := filepath.Join(GetNomosSessionsDir(), "ledger")
	entries, err := os.ReadDir(ledgerDir)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			updateRecordVerifyOutcome(ledgerDir, filepath.Join(ledgerDir, e.Name()), cleanWt, passed, now)
		}
	}
}

func updateRecordVerifyOutcome(ledgerDir, filePath, cleanWt string, passed bool, now time.Time) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return
	}
	var rec HookLedgerRecord
	if json.Unmarshal(data, &rec) != nil || rec.ID == "" {
		return
	}
	if filepath.ToSlash(filepath.Clean(rec.WorktreePath)) != cleanWt {
		return
	}
	rec.GateBlocked = !passed
	rec.VerifiedPass = passed
	rec.LastActiveAt = now
	if passed {
		appendBoundedLedgerEvent(&rec, SessionEvent{
			Type: "RECEIPT", Timestamp: now.Format(time.RFC3339), Title: "DoD Gates Satisfied", Detail: cleanWt,
		})
	}
	saveLedgerRecord(ledgerDir, rec)
}

func registerChildOnParent(ledgerDir, parentID, childID string, now time.Time) {
	parent := loadOrInitLedgerRecord(ledgerDir, parentID, "", now)
	parent.SpawnedChildIDs = appendBoundedString(parent.SpawnedChildIDs, childID, 64)
	if now.After(parent.LastActiveAt) {
		parent.LastActiveAt = now
	}
	saveLedgerRecord(ledgerDir, parent)
}

func bindParentOnChild(ledgerDir, parentID, childID, wtPath, repo string, now time.Time) {
	child := loadOrInitLedgerRecord(ledgerDir, childID, "", now)
	child.ParentSessionID = parentID
	if child.WorktreePath == "" && wtPath != "" {
		child.WorktreePath = wtPath
	}
	if child.Repo == "" && repo != "" {
		child.Repo = repo
	}
	saveLedgerRecord(ledgerDir, child)
}

func isInsideTempDir(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false
	}
	tmpRoot := filepath.ToSlash(filepath.Clean(os.TempDir()))
	clean := filepath.ToSlash(filepath.Clean(trimmed))
	if tmpRoot == "" || tmpRoot == "." {
		return false
	}
	return clean == tmpRoot || strings.HasPrefix(clean, tmpRoot+"/")
}

func isGoTestTempPath(path string) bool {
	if !isInsideTempDir(path) {
		return false
	}
	tmpRoot := filepath.ToSlash(filepath.Clean(os.TempDir()))
	clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(path)))
	rest := strings.TrimPrefix(clean, tmpRoot+"/")
	return strings.HasPrefix(rest, "Test")
}

func isGoTestBinary() bool {
	return len(os.Args) > 0 && strings.HasSuffix(filepath.Base(os.Args[0]), ".test")
}

func shouldSkipEphemeralLedgerWrite(in HookLifecycleInput) bool {
	if strings.TrimSpace(os.Getenv("NOMOS_HOME")) != "" {
		return false
	}
	if isGoTestBinary() || isInsideTempDir(in.WorkspaceDir) || isGoTestTempPath(in.TargetFile) {
		return true
	}
	for _, f := range in.TargetFiles {
		if isGoTestTempPath(f) {
			return true
		}
	}
	return false
}
