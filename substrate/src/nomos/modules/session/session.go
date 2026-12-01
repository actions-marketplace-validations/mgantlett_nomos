// Package session implements Tier 1 agent transcript discovery, Sentinel PRM scoring, and trajectory export.
package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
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
	Status        string    `json:"status"` // ACTIVE, IDLE, COMPLETED
	RecentSummary string    `json:"recent_summary,omitempty"`
}

// SessionVisualGraph represents the topological view of active agent sessions (#SessionVisualGraph).
type SessionVisualGraph struct {
	Mermaid  string         `json:"mermaid"`
	Sessions []AgentSession `json:"sessions"`
}

type transcriptMetrics struct {
	turns     int
	toolCalls int
	taskKey   string
	worktree  string
	summary   string
}

var (
	taskKeyRegex  = regexp.MustCompile(`\b(INT|SUB)-\d+\b`)
	worktreeRegex = regexp.MustCompile(`worktrees/([a-zA-Z0-9_\-\.]+)`)
	uuidRegex     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// DiscoverSessions inspects all registered Tier 1 agent providers and repo worktrees to discover active sessions.
func DiscoverSessions(rootOverride, repoRoot string) ([]AgentSession, error) {
	activeWorktrees := discoverActiveWorktrees(repoRoot)
	providers := DefaultProviders(rootOverride)

	var allSessions []AgentSession
	for _, p := range providers {
		sessions, err := p.Discover(repoRoot, activeWorktrees)
		if err != nil {
			continue
		}
		allSessions = append(allSessions, sessions...)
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

var repoRegex = regexp.MustCompile(`(?:workstations|gsi)/([a-zA-Z0-9_\-]+)`)

func detectSessionRepo(worktreePath, transcriptHead, repoRoot string) string {
	if worktreePath != "" {
		if m := repoRegex.FindStringSubmatch(worktreePath); len(m) > 1 {
			return normalizeRepoName(m[1])
		}
		parts := strings.Split(filepath.Clean(worktreePath), string(filepath.Separator))
		for i := len(parts) - 1; i >= 0; i-- {
			if parts[i] == "worktrees" && i > 0 {
				return normalizeRepoName(parts[i-1])
			}
		}
	}
	if transcriptHead != "" {
		if m := repoRegex.FindStringSubmatch(transcriptHead); len(m) > 1 {
			return normalizeRepoName(m[1])
		}
	}
	if repoRoot != "" {
		return normalizeRepoName(filepath.Base(repoRoot))
	}
	return "nomos"
}

func normalizeRepoName(r string) string {
	return strings.TrimSpace(r)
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

// discoverActiveWorktrees parses worktrees in the target repository.
func discoverActiveWorktrees(repoRoot string) map[string]string {
	result := make(map[string]string)
	if repoRoot == "" {
		repoRoot = "."
	}
	cmd := workspace.SafeGitCommand(repoRoot, "worktree", "list", "--porcelain")
	out, err := cmd.Output()
	if err != nil {
		return result
	}
	parseWorktreePorcelain(string(out), result)
	return result
}

func parseWorktreePorcelain(output string, result map[string]string) {
	var currentPath string
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "worktree ") {
			currentPath = strings.TrimPrefix(line, "worktree ")
		} else if strings.HasPrefix(line, "branch refs/heads/") {
			branch := strings.TrimPrefix(line, "branch refs/heads/")
			if matches := taskKeyRegex.FindString(branch); matches != "" {
				result[matches] = currentPath
			}
		}
	}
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

// readSessionCustomName reads session_meta.json from the session directory if present.
func readSessionCustomName(sessDir string) string {
	metaPath := filepath.Join(sessDir, SessionMetaFileName)
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return ""
	}
	var meta SessionMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return ""
	}
	return strings.TrimSpace(meta.Name)
}

// SaveSessionName persists a custom name to metadata inside the session store of the matching provider.
func SaveSessionName(rootOverride, sessionID, name string) (*SessionMetadata, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return nil, fmt.Errorf("session title/name is required")
	}
	providers := DefaultProviders(rootOverride)
	for _, p := range providers {
		meta, err := p.SaveName(sessionID, trimmedName)
		if err == nil && meta != nil {
			return meta, nil
		}
	}
	return nil, fmt.Errorf("session %q not found across supported Tier 1 agent providers", sessionID)
}
