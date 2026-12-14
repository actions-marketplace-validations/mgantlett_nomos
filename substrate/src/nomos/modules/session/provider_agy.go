package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const brainTranscriptRelPath = ".system_generated/logs/transcript.jsonl"

// SessionProvider encapsulates discovery, inspection, and metadata mutations
// for a specific Tier 1 coding agent family (AGY-IDE, AGY-CLI, Claude Code, OpenCode).
type SessionProvider interface {
	AgentType() string
	Discover(repoRoot string, activeWorktrees map[string]string) ([]AgentSession, error)
	GetDetail(sessionID, repoRoot string, activeWorktrees map[string]string) (*SessionDetail, error)
	SaveName(sessionID, name string) (*SessionMetadata, error)
	Matches(sessionID string) bool
}

// DefaultProviders returns the canonical set of Tier 1 agent session providers.
func DefaultProviders(rootOverride string) []SessionProvider {
	return []SessionProvider{
		NewProviderAGYIDE(rootOverride),
		NewProviderAGYCLI(rootOverride),
		NewProviderClaudeCode(rootOverride),
		NewProviderOpenCode(rootOverride),
	}
}

func parseBrainSessionDirWithRepo(sessDir, id, agentType, repoRoot string, activeWorktrees map[string]string) (*AgentSession, error) {
	transcriptPath := filepath.Join(sessDir, filepath.FromSlash(brainTranscriptRelPath))
	info, err := os.Stat(transcriptPath)
	if err != nil {
		return nil, err
	}
	tailLines, err := readTailLines(transcriptPath, 256*1024)
	if err != nil {
		return nil, err
	}
	metrics := inspectTranscriptTail(tailLines)
	var transcriptHead string
	if headLines, errHead := readHeadLines(transcriptPath, 128*1024); errHead == nil && len(headLines) > 0 {
		transcriptHead = headLines[0]
		if metrics.turns == 0 || metrics.summary == "" {
			supplementHeadMetrics(headLines, &metrics)
		}
	}
	applyFullScanMetrics(transcriptPath, &metrics)

	worktreePath, taskKey, phase := resolveSessionWorktree(metrics.taskKey, metrics.worktree, activeWorktrees)
	status, finalPhase := calculateSessionStatus(info.ModTime(), phase)
	return &AgentSession{
		ID:            id,
		Name:          readSessionCustomName(sessDir),
		AgentType:     agentType,
		TaskKey:       taskKey,
		WorktreePath:  worktreePath,
		Repo:          detectSessionRepo(worktreePath, transcriptHead, repoRoot),
		Phase:         finalPhase,
		TurnCount:     metrics.turns,
		ToolCallCount: metrics.toolCalls,
		LastActiveAt:  info.ModTime(),
		Status:        status,
		RecentSummary: metrics.summary,
	}, nil
}

func resolveBrainSessionDir(brainRoot, sessionID string) (string, string, error) {
	if brainRoot == "" {
		return "", "", fmt.Errorf("brain root is empty")
	}
	target := strings.ToLower(strings.TrimSpace(sessionID))
	exactPath := filepath.Join(brainRoot, target)
	if info, err := os.Stat(exactPath); err == nil && info.IsDir() {
		return exactPath, target, nil
	}
	entries, err := os.ReadDir(brainRoot)
	if err != nil {
		return "", "", err
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), target) {
			return filepath.Join(brainRoot, e.Name()), e.Name(), nil
		}
	}
	return "", "", fmt.Errorf("session %q not found in brain root %s", sessionID, brainRoot)
}

func resolveBrainSessionAcrossRoots(roots []string, sessionID string) (string, string, error) {
	if len(roots) == 0 {
		return "", "", os.ErrNotExist
	}
	var bestDir, bestID string
	var bestMod time.Time
	for _, root := range roots {
		dir, fullID, err := resolveBrainSessionDir(root, sessionID)
		if err != nil {
			continue
		}
		var mod time.Time
		if info, sErr := os.Stat(filepath.Join(dir, filepath.FromSlash(brainTranscriptRelPath))); sErr == nil {
			mod = info.ModTime()
		}
		if bestDir == "" || mod.After(bestMod) {
			bestDir, bestID, bestMod = dir, fullID, mod
		}
	}
	if bestDir == "" {
		return "", "", fmt.Errorf("session %q not found across brain roots", sessionID)
	}
	return bestDir, bestID, nil
}

func discoverBrainSessionsAcrossRoots(roots []string, agentType, repoRoot string, activeWorktrees map[string]string, strictSingleRootErr bool) ([]AgentSession, error) {
	if len(roots) == 0 {
		return nil, nil
	}
	byID := make(map[string]AgentSession)
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			if strictSingleRootErr && len(roots) == 1 {
				return nil, err
			}
			continue
		}
		for _, entry := range entries {
			collectBrainRootEntry(root, entry, agentType, repoRoot, activeWorktrees, byID)
		}
	}
	sessions := make([]AgentSession, 0, len(byID))
	for _, s := range byID {
		sessions = append(sessions, s)
	}
	return sessions, nil
}

func collectBrainRootEntry(root string, entry os.DirEntry, agentType, repoRoot string, activeWorktrees map[string]string, byID map[string]AgentSession) {
	if !entry.IsDir() || !uuidRegex.MatchString(entry.Name()) {
		return
	}
	sess, err := parseBrainSessionDirWithRepo(filepath.Join(root, entry.Name()), entry.Name(), agentType, repoRoot, activeWorktrees)
	if err == nil && sess != nil {
		if prev, exists := byID[sess.ID]; !exists || sess.LastActiveAt.After(prev.LastActiveAt) {
			byID[sess.ID] = *sess
		}
	}
}

func getBrainSessionDetailAcrossRoots(roots []string, agentType, sessionID, repoRoot string, activeWorktrees map[string]string) (*SessionDetail, error) {
	targetDir, fullID, err := resolveBrainSessionAcrossRoots(roots, sessionID)
	if err != nil {
		return nil, err
	}
	baseSess, err := parseBrainSessionDirWithRepo(targetDir, fullID, agentType, repoRoot, activeWorktrees)
	if err != nil {
		return nil, err
	}
	detail := newSessionDetail(baseSess, repoRoot)
	transcriptPath := filepath.Join(targetDir, filepath.FromSlash(brainTranscriptRelPath))
	lines, errRead := readTailLines(transcriptPath, 4*1024*1024)
	if errRead != nil {
		return nil, errRead
	}
	populateDetailFromLinesEnriched(detail, lines, 0)
	enrichBrainDeliberationFromFullTranscript(transcriptPath, lines, detail.Deliberation)
	detail.Sentinel = EvaluateSentinel(detail, lines, repoRoot)
	detail.Trajectory = InferTrajectory(detail, lines)
	return detail, nil
}

func saveBrainSessionNameAcrossRoots(roots []string, sessionID, name string) (*SessionMetadata, error) {
	for _, root := range roots {
		if _, fullID, err := resolveBrainSessionDir(root, sessionID); err == nil {
			trimmed := strings.TrimSpace(name)
			return writeNomosSessionMetadata(resolveSessionMetaDir(""), fullID, SessionMetadataPatch{Name: &trimmed})
		}
	}
	return nil, os.ErrNotExist
}

func matchesBrainSessionID(sessionID string) bool {
	clean := strings.TrimSpace(sessionID)
	return uuidRegex.MatchString(clean) || len(clean) >= 6
}

func appendExistingDir(out []string, candidate string) []string {
	if candidate == "" {
		return out
	}
	if info, err := os.Stat(candidate); err != nil || !info.IsDir() {
		return out
	}
	for _, existing := range out {
		if existing == candidate {
			return out
		}
	}
	return append(out, candidate)
}

// ProviderAGYIDE implements SessionProvider for Google Antigravity 2.0 and Antigravity IDE.
type ProviderAGYIDE struct {
	rootOverride string
}

// NewProviderAGYIDE instantiates a provider for AGY-IDE.
func NewProviderAGYIDE(rootOverride string) *ProviderAGYIDE {
	return &ProviderAGYIDE{rootOverride: rootOverride}
}

// AgentType returns the canonical identity for AGY-IDE.
func (p *ProviderAGYIDE) AgentType() string { return "AGY-IDE (Tier 1)" }

// ResolveRoot returns the primary directory where AGY-IDE conversation sessions reside.
func (p *ProviderAGYIDE) ResolveRoot() string {
	if roots := p.ResolveRoots(); len(roots) > 0 {
		return roots[0]
	}
	return ""
}

// ResolveRoots returns all existing brain directories across Antigravity 2.0 and legacy AGY-IDE layouts.
func (p *ProviderAGYIDE) ResolveRoots() []string {
	var out []string
	if p.rootOverride != "" {
		out = appendExistingDir(out, filepath.Join(p.rootOverride, "antigravity", "brain"))
		out = appendExistingDir(out, filepath.Join(p.rootOverride, "antigravity-ide", "brain"))
		if len(out) > 0 {
			return out
		}
		lower := strings.ToLower(p.rootOverride)
		if strings.Contains(lower, "cli") || strings.Contains(lower, "claude") || strings.Contains(lower, "opencode") {
			return nil
		}
		return appendExistingDir(out, p.rootOverride)
	}
	if env := os.Getenv("ANTIGRAVITY_APP_DATA_DIR"); env != "" {
		out = appendExistingDir(out, filepath.Join(env, "brain"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = appendExistingDir(out, filepath.Join(home, ".gemini", "antigravity", "brain"))
		out = appendExistingDir(out, filepath.Join(home, ".gemini", "antigravity-ide", "brain"))
	}
	return out
}

// Discover scans all AGY-IDE brain directories and deduplicates sessions by UUID preferring newest activity.
func (p *ProviderAGYIDE) Discover(repoRoot string, activeWorktrees map[string]string) ([]AgentSession, error) {
	return discoverBrainSessionsAcrossRoots(p.ResolveRoots(), p.AgentType(), repoRoot, activeWorktrees, false)
}

// GetDetail inspects an AGY-IDE session directory deeply across configured brain roots.
func (p *ProviderAGYIDE) GetDetail(sessionID, repoRoot string, activeWorktrees map[string]string) (*SessionDetail, error) {
	return getBrainSessionDetailAcrossRoots(p.ResolveRoots(), p.AgentType(), sessionID, repoRoot, activeWorktrees)
}

// SaveName assigns a title to an AGY-IDE session across configured brain roots.
func (p *ProviderAGYIDE) SaveName(sessionID, name string) (*SessionMetadata, error) {
	return saveBrainSessionNameAcrossRoots(p.ResolveRoots(), sessionID, name)
}

// Matches returns true if the session ID matches an AGY-IDE session.
func (p *ProviderAGYIDE) Matches(sessionID string) bool { return matchesBrainSessionID(sessionID) }

// ProviderAGYCLI implements SessionProvider for Antigravity CLI (agy).
type ProviderAGYCLI struct {
	rootOverride string
}

// NewProviderAGYCLI instantiates a provider for AGY-CLI.
func NewProviderAGYCLI(rootOverride string) *ProviderAGYCLI {
	return &ProviderAGYCLI{rootOverride: rootOverride}
}

// AgentType returns the canonical identity for AGY-CLI.
func (p *ProviderAGYCLI) AgentType() string { return "AGY-CLI (Tier 1)" }

// ResolveRoot returns the directory where AGY-CLI conversation sessions reside.
func (p *ProviderAGYCLI) ResolveRoot() string {
	if p.rootOverride != "" {
		if out := appendExistingDir(nil, filepath.Join(p.rootOverride, "antigravity-cli", "brain")); len(out) > 0 {
			return out[0]
		}
		if strings.Contains(strings.ToLower(p.rootOverride), "cli") {
			if out := appendExistingDir(nil, p.rootOverride); len(out) > 0 {
				return out[0]
			}
		}
		return ""
	}
	if env := os.Getenv("ANTIGRAVITY_CLI_APP_DATA_DIR"); env != "" {
		if out := appendExistingDir(nil, filepath.Join(env, "brain")); len(out) > 0 {
			return out[0]
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if out := appendExistingDir(nil, filepath.Join(home, ".gemini", "antigravity-cli", "brain")); len(out) > 0 {
			return out[0]
		}
	}
	return ""
}

func (p *ProviderAGYCLI) roots() []string {
	if r := p.ResolveRoot(); r != "" {
		return []string{r}
	}
	return nil
}

// Discover scans the AGY-CLI brain directory for conversation sessions.
func (p *ProviderAGYCLI) Discover(repoRoot string, activeWorktrees map[string]string) ([]AgentSession, error) {
	return discoverBrainSessionsAcrossRoots(p.roots(), p.AgentType(), repoRoot, activeWorktrees, true)
}

// GetDetail inspects an AGY-CLI session directory deeply.
func (p *ProviderAGYCLI) GetDetail(sessionID, repoRoot string, activeWorktrees map[string]string) (*SessionDetail, error) {
	return getBrainSessionDetailAcrossRoots(p.roots(), p.AgentType(), sessionID, repoRoot, activeWorktrees)
}

// SaveName assigns a title to an AGY-CLI session.
func (p *ProviderAGYCLI) SaveName(sessionID, name string) (*SessionMetadata, error) {
	return saveBrainSessionNameAcrossRoots(p.roots(), sessionID, name)
}

// Matches returns true if the session ID matches an AGY-CLI session.
func (p *ProviderAGYCLI) Matches(sessionID string) bool { return matchesBrainSessionID(sessionID) }
