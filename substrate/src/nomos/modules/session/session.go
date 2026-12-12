// Package session implements universal hook-backed Tier 1 session discovery, Sentinel PRM scoring, and trajectory export.
// @intent software_physics_engine_spec.md
package session

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// AgentSession captures the live state, telemetry, and coordinates of an agent conversation arc (#AgentSession).
type AgentSession struct {
	ID               string         `json:"id"`
	Name             string         `json:"name,omitempty"`
	AgentType        string         `json:"agent_type"`
	TaskKey          string         `json:"task_key,omitempty"`
	TaskKeys         []string       `json:"task_keys,omitempty"`
	TaskTitle        string         `json:"task_title,omitempty"`
	WorktreePath     string         `json:"worktree_path,omitempty"`
	Repo             string         `json:"repo,omitempty"`
	Phase            string         `json:"phase"`
	TurnCount        int            `json:"turn_count"`
	ToolCallCount    int            `json:"tool_call_count"`
	LastActiveAt     time.Time      `json:"last_active_at"`
	Status           string         `json:"status"`
	TurnState        string         `json:"turn_state,omitempty"`
	RecentSummary    string         `json:"recent_summary,omitempty"`
	Pinned           bool           `json:"pinned,omitempty"`
	Archived         bool           `json:"archived,omitempty"`
	ParentSessionID  string         `json:"parent_session_id,omitempty"`
	SubagentRole     string         `json:"subagent_role,omitempty"`
	SubagentCount    int            `json:"subagent_count,omitempty"`
	ActiveSubagents  int            `json:"active_subagents,omitempty"`
	FilesEditedCount int            `json:"files_edited_count,omitempty"`
	AwaitingOperator bool           `json:"awaiting_operator,omitempty"`
	AwaitingQuestion bool           `json:"awaiting_question,omitempty"`
	GateBlocked      bool           `json:"gate_blocked,omitempty"`
	UnboundReads     int            `json:"unbound_reads,omitempty"`
	ChildSessions    []AgentSession `json:"child_sessions,omitempty"`
}

// Canonical file touch action labels.
const (
	TouchActionRead    = "read"
	TouchActionEdited  = "edited"
	TouchActionWritten = "written"
)

// SessionFileTouch summarizes read, edit, or write counts per workspace file (#SessionFileTouch).
type SessionFileTouch struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	Count  int    `json:"count"`
}

// SessionVisualGraph represents the topological view of active agent sessions (#SessionVisualGraph).
type SessionVisualGraph struct {
	Mermaid  string         `json:"mermaid"`
	Sessions []AgentSession `json:"sessions"`
}

type transcriptMetrics struct {
	turns, toolCalls           int
	taskKey, worktree, summary string
}

var (
	taskKeyRegex  = regexp.MustCompile(`\b(INT|SUB)-\d+\b`)
	worktreeRegex = regexp.MustCompile(`worktrees/([a-zA-Z0-9_\-\.]+)`)
	uuidRegex     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	repoRegex     = regexp.MustCompile(`(?:workstations|gsi)/([a-zA-Z0-9_\-]+)`)
)

// DiscoverSessions merges the universal hook ledger with read-only Tier 1 provider overlays and subagent rollup.
func DiscoverSessions(rootOverride, repoRoot string) ([]AgentSession, error) {
	activeWorktrees := discoverActiveWorktrees(repoRoot)
	rawProviders := discoverRawProviderSessions(rootOverride, repoRoot, activeWorktrees)
	return mergeAndRollupSessions(rootOverride, repoRoot, rawProviders, activeWorktrees), nil
}

func discoverRawProviderSessions(rootOverride, repoRoot string, activeWorktrees map[string]string) []AgentSession {
	var allSessions []AgentSession
	for _, p := range DefaultProviders(rootOverride) {
		if sessions, err := p.Discover(repoRoot, activeWorktrees); err == nil {
			allSessions = append(allSessions, sessions...)
		}
	}
	return allSessions
}

func sortSessionsByActive(sessions []AgentSession) {
	sort.SliceStable(sessions, func(i, j int) bool {
		if !sessions[i].LastActiveAt.Equal(sessions[j].LastActiveAt) {
			return sessions[i].LastActiveAt.After(sessions[j].LastActiveAt)
		}
		return sessions[i].ID < sessions[j].ID
	})
}

func detectSessionRepo(worktreePath, transcriptHead, repoRoot string) string {
	for _, sample := range []string{worktreePath, transcriptHead} {
		if m := repoRegex.FindStringSubmatch(sample); len(m) > 1 && m[1] != "workstations" {
			return strings.TrimSpace(m[1])
		}
	}
	if worktreePath != "" {
		parts := strings.Split(filepath.Clean(worktreePath), string(filepath.Separator))
		for i := len(parts) - 1; i >= 0; i-- {
			if parts[i] == "worktrees" && i > 0 {
				return strings.TrimSpace(parts[i-1])
			}
		}
	}
	if repoRoot != "" {
		base := strings.TrimSpace(filepath.Base(repoRoot))
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return "nomos"
}

func resolveSessionWorktree(taskKey, worktree string, activeWorktrees map[string]string) (string, string, string) {
	if taskKey != "" && activeWorktrees[taskKey] != "" {
		return activeWorktrees[taskKey], taskKey, "EDIT"
	}
	if worktree != "" {
		for k, wt := range activeWorktrees {
			if strings.Contains(wt, worktree) {
				return wt, k, "EDIT"
			}
		}
	}
	return "", taskKey, "IDLE"
}

func calculateSessionStatus(modTime time.Time, phase string) (string, string) {
	age := time.Since(modTime)
	if age < 15*time.Minute {
		if phase == "IDLE" {
			return "ACTIVE", "REVIEW"
		}
		return "ACTIVE", phase
	}
	if age < 2*time.Hour {
		return "IDLE", phase
	}
	return "COMPLETED", phase
}

func discoverActiveWorktrees(repoRoot string) map[string]string {
	result := make(map[string]string)
	if repoRoot == "" {
		repoRoot = "."
	}
	out, err := workspace.SafeGitCommand(repoRoot, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return result
	}
	var currentPath string
	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "worktree ") {
			currentPath = strings.TrimPrefix(line, "worktree ")
		} else if strings.HasPrefix(line, "branch refs/heads/") {
			if m := taskKeyRegex.FindString(strings.TrimPrefix(line, "branch refs/heads/")); m != "" {
				result[m] = currentPath
			}
		}
	}
	return result
}

func readLegacyMetadataFileName(metaPath string) string {
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return ""
	}
	var meta SessionMetadata
	if json.Unmarshal(data, &meta) != nil {
		return ""
	}
	return strings.TrimSpace(meta.Name)
}

func readSessionCustomName(sessDir string) string {
	id := filepath.Base(filepath.Clean(sessDir))
	if meta := ReadSessionMetadata(id); strings.TrimSpace(meta.Name) != "" {
		return strings.TrimSpace(meta.Name)
	}
	return readLegacyMetadataFileName(filepath.Join(sessDir, SessionMetaFileName))
}
