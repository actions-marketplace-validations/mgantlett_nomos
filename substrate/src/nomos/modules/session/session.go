// Package session implements Tier 1 agent transcript discovery, Sentinel PRM scoring, and trajectory export.
package session

import (
	"bufio"
	"encoding/json"
	"fmt"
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
	ID            string    `json:"id"`
	Name          string    `json:"name,omitempty"`
	AgentType     string    `json:"agent_type"`
	TaskKey       string    `json:"task_key,omitempty"`
	TaskTitle     string    `json:"task_title,omitempty"`
	WorktreePath  string    `json:"worktree_path,omitempty"`
	Repo          string    `json:"repo,omitempty"`
	Phase         string    `json:"phase"`
	TurnCount     int       `json:"turn_count"`
	ToolCallCount int       `json:"tool_call_count"`
	LastActiveAt  time.Time `json:"last_active_at"`
	Status        string    `json:"status"`
	RecentSummary string    `json:"recent_summary,omitempty"`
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

// DiscoverSessions inspects all registered Tier 1 agent providers and repo worktrees to discover active sessions.
func DiscoverSessions(rootOverride, repoRoot string) ([]AgentSession, error) {
	activeWorktrees := discoverActiveWorktrees(repoRoot)
	var allSessions []AgentSession
	for _, p := range DefaultProviders(rootOverride) {
		if sessions, err := p.Discover(repoRoot, activeWorktrees); err == nil {
			allSessions = append(allSessions, sessions...)
		}
	}
	sortSessionsByActive(allSessions)
	return allSessions, nil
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
	if worktreePath != "" {
		if m := repoRegex.FindStringSubmatch(worktreePath); len(m) > 1 {
			return strings.TrimSpace(m[1])
		}
		parts := strings.Split(filepath.Clean(worktreePath), string(filepath.Separator))
		for i := len(parts) - 1; i >= 0; i-- {
			if parts[i] == "worktrees" && i > 0 {
				return strings.TrimSpace(parts[i-1])
			}
		}
	}
	if transcriptHead != "" {
		if m := repoRegex.FindStringSubmatch(transcriptHead); len(m) > 1 {
			return strings.TrimSpace(m[1])
		}
	}
	if repoRoot != "" {
		return strings.TrimSpace(filepath.Base(repoRoot))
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

// SessionMetadata represents persistent, operator-assigned metadata for an agent session.
type SessionMetadata struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TaskKey   string    `json:"task_key,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SessionMetaFileName defines the canonical filename for local session metadata.
const SessionMetaFileName = "session_meta.json"

func readMetadataFileName(metaPath string) string {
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
	return readMetadataFileName(filepath.Join(sessDir, SessionMetaFileName))
}

func writeSessionMetadataFile(metaPath, id, name string) (*SessionMetadata, error) {
	var meta SessionMetadata
	if data, err := os.ReadFile(metaPath); err == nil {
		if json.Unmarshal(data, &meta) != nil {
			meta = SessionMetadata{}
		}
	}
	meta.ID = id
	meta.Name = name
	meta.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed marshaling session metadata: %w", err)
	}
	if wErr := os.WriteFile(metaPath, data, 0644); wErr != nil {
		return nil, fmt.Errorf("failed writing session metadata: %w", wErr)
	}
	return &meta, nil
}

// SaveSessionName persists a custom name to metadata inside the session store of the matching provider.
func SaveSessionName(rootOverride, sessionID, name string) (*SessionMetadata, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return nil, fmt.Errorf("session title/name is required")
	}
	for _, p := range DefaultProviders(rootOverride) {
		if meta, err := p.SaveName(sessionID, trimmedName); err == nil && meta != nil {
			return meta, nil
		}
	}
	return nil, fmt.Errorf("session %q not found across supported Tier 1 agent providers", sessionID)
}
