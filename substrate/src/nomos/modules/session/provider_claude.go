package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProviderClaudeCode implements SessionProvider for Anthropic's Claude Code CLI.
type ProviderClaudeCode struct {
	rootOverride string
}

// NewProviderClaudeCode instantiates a provider for Claude Code.
func NewProviderClaudeCode(rootOverride string) *ProviderClaudeCode {
	return &ProviderClaudeCode{rootOverride: rootOverride}
}

// AgentType returns the canonical identity for Claude Code.
func (p *ProviderClaudeCode) AgentType() string { return "Claude Code (Tier 1)" }

// ResolveRoot returns the directory where Claude Code configurations and projects reside.
func (p *ProviderClaudeCode) ResolveRoot() string {
	if p.rootOverride != "" {
		for _, c := range []string{filepath.Join(p.rootOverride, ".claude"), filepath.Join(p.rootOverride, "claude")} {
			if info, err := os.Stat(c); err == nil && info.IsDir() {
				return c
			}
		}
		if pInfo, pErr := os.Stat(filepath.Join(p.rootOverride, "projects")); pErr == nil && pInfo.IsDir() {
			return p.rootOverride
		}
		return ""
	}
	if env := os.Getenv("CLAUDE_CONFIG_DIR"); env != "" {
		if info, err := os.Stat(env); err == nil && info.IsDir() {
			return env
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if c := filepath.Join(home, ".claude"); isDirPath(c) {
			return c
		}
	}
	return ""
}

func isDirPath(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Discover scans Claude Code projects for active session JSONL files.
func (p *ProviderClaudeCode) Discover(repoRoot string, activeWorktrees map[string]string) ([]AgentSession, error) {
	root := p.ResolveRoot()
	if root == "" {
		return nil, nil
	}
	var sessions []AgentSession
	for _, f := range p.findSessionFiles(root) {
		if sess, err := p.parseClaudeSessionFile(f, activeWorktrees); err == nil && sess != nil {
			sessions = append(sessions, *sess)
		}
	}
	return sessions, nil
}

func (p *ProviderClaudeCode) findSessionFiles(root string) []string {
	sDir := filepath.Join(root, "projects")
	if !isDirPath(sDir) {
		sDir = root
	}
	if !isDirPath(sDir) {
		return nil
	}
	var files []string
	seen := make(map[string]bool)
	if walkErr := filepath.Walk(sDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(info.Name(), ".jsonl") && info.Name() != "history.jsonl" && !seen[path] {
			seen[path] = true
			files = append(files, path)
		}
		return nil
	}); walkErr != nil {
		return files
	}
	return files
}

func (p *ProviderClaudeCode) parseClaudeSessionFile(path string, activeWorktrees map[string]string) (*AgentSession, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	records, errRead := readClaudeLines(path)
	if errRead != nil {
		return nil, errRead
	}
	id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	turns, toolCalls, cwd, taskKey, summary := scanClaudeSessionMetrics(records)
	worktreePath, resolvedKey, phase := resolveSessionWorktree(taskKey, cwd, activeWorktrees)
	status, finalPhase := calculateSessionStatus(info.ModTime(), phase)
	name := ReadSessionMetadata(id).Name
	if name == "" {
		name = readLegacyMetadataFileName(strings.TrimSuffix(path, ".jsonl") + ".meta.json")
	}
	return &AgentSession{
		ID:            id,
		Name:          name,
		AgentType:     p.AgentType(),
		TaskKey:       resolvedKey,
		WorktreePath:  worktreePath,
		Repo:          detectSessionRepo(worktreePath, cwd, ""),
		Phase:         finalPhase,
		TurnCount:     turns,
		ToolCallCount: toolCalls,
		LastActiveAt:  info.ModTime(),
		Status:        status,
		RecentSummary: summary,
	}, nil
}

func scanClaudeSessionMetrics(records []claudeRecord) (int, int, string, string, string) {
	turns, toolCalls := 0, 0
	cwd, taskKey, summary := "", "", ""
	for _, rec := range records {
		if rec.Cwd != "" {
			cwd = rec.Cwd
		}
		if rec.GitBranch != "" {
			if m := taskKeyRegex.FindString(rec.GitBranch); m != "" {
				taskKey = m
			}
		}
		switch rec.Type {
		case "user":
			tInc, sText := inspectClaudeUserTurn(rec)
			turns += tInc
			if summary == "" && sText != "" {
				summary = cleanSummary(sText)
			}
		case "assistant":
			toolCalls += countClaudeToolUses(rec.Message.Content)
		}
	}
	if taskKey == "" && cwd != "" {
		taskKey = taskKeyRegex.FindString(cwd)
	}
	return turns, toolCalls, cwd, taskKey, summary
}

func countClaudeToolUses(raw json.RawMessage) int {
	items, text := parseClaudeContent(raw)
	if len(items) == 0 && text == "" {
		return 0
	}
	count := 0
	for _, it := range items {
		if it.Type == "tool_use" {
			count++
		}
	}
	return count
}

func inspectClaudeUserTurn(rec claudeRecord) (int, string) {
	items, text := parseClaudeContent(rec.Message.Content)
	for _, it := range items {
		if it.Type == "tool_result" {
			return 0, ""
		}
	}
	return 1, text
}

// GetDetail deeply inspects a Claude Code session JSONL file.
func (p *ProviderClaudeCode) GetDetail(sessionID, repoRoot string, activeWorktrees map[string]string) (*SessionDetail, error) {
	root := p.ResolveRoot()
	if root == "" {
		return nil, os.ErrNotExist
	}
	path, fullID, err := p.resolveSessionFile(root, sessionID)
	if err != nil {
		return nil, err
	}
	baseSess, err := p.parseClaudeSessionFile(path, activeWorktrees)
	if err != nil {
		return nil, err
	}
	baseSess.ID = fullID
	detail := newSessionDetail(baseSess, repoRoot)
	records, errRead := readClaudeLines(path)
	if errRead != nil {
		return nil, errRead
	}
	p.buildDetailEvents(records, detail, repoRoot)
	return detail, nil
}

// SaveName assigns a title to a Claude Code session in NOMOS_HOME without mutating vendor files.
func (p *ProviderClaudeCode) SaveName(sessionID, name string) (*SessionMetadata, error) {
	root := p.ResolveRoot()
	if root == "" {
		return nil, os.ErrNotExist
	}
	_, fullID, err := p.resolveSessionFile(root, sessionID)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(name)
	return writeNomosSessionMetadata(resolveSessionMetaDir(""), fullID, SessionMetadataPatch{Name: &trimmed})
}

// Matches returns true if sessionID could match a Claude Code session.
func (p *ProviderClaudeCode) Matches(sessionID string) bool {
	return matchesBrainSessionID(sessionID)
}

func (p *ProviderClaudeCode) resolveSessionFile(root, sessionID string) (string, string, error) {
	target := strings.ToLower(strings.TrimSpace(sessionID))
	files := p.findSessionFiles(root)
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if strings.EqualFold(base, target) {
			return f, base, nil
		}
	}
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if strings.HasPrefix(strings.ToLower(base), target) {
			return f, base, nil
		}
	}
	return "", "", fmt.Errorf("claude session %q not found in %s", sessionID, root)
}
