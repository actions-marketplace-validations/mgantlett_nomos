// Per-agent shield attribution, vendor normalization, and SQLite migration helpers.
// @intent mneme_memory_spec.md #ShieldSummary
package mem

import (
	"database/sql"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	// AgentVendorClaude identifies Claude Code sessions and hook events.
	AgentVendorClaude = "claude"
	// AgentVendorAGY identifies Antigravity (AGY-IDE / AGY-CLI) sessions and hook events.
	AgentVendorAGY = "agy"
	// AgentVendorCursor identifies Cursor agent sessions and hook events.
	AgentVendorCursor = "cursor"
	// AgentVendorOpenCode identifies OpenCode agent sessions and hook events.
	AgentVendorOpenCode = "opencode"
	// AgentVendorGemini identifies Gemini CLI agent sessions and hook events.
	AgentVendorGemini = "gemini"
	// AgentVendorCodex identifies OpenAI Codex CLI agent sessions and hook events.
	AgentVendorCodex = "codex"
)

// AgentShieldStats aggregates repo-scoped shield catches and verified commits for a single coding agent (#ShieldSummary).
type AgentShieldStats struct {
	Agent             string `json:"agent"`
	ShortcutsBlocked  int    `json:"shortcuts_blocked"`
	ShimInterceptions int    `json:"shim_interceptions"`
	SecurityBlocks    int    `json:"security_blocks"`
	RatchetCatches    int    `json:"ratchet_catches"`
	StopBlocks        int    `json:"stop_blocks"`
	TrunkBlocks       int    `json:"trunk_blocks"`
	VerifiedCommits   int    `json:"verified_commits"`
	MnemeDeflections  int    `json:"mneme_deflections"`
}

func ensureShieldAgentTypeColumn(db *sql.DB) error {
	_, err := db.Exec(`ALTER TABLE shield_events ADD COLUMN agent_type TEXT NOT NULL DEFAULT ''`)
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column name") {
		return err
	}
	return nil
}

// NormalizeAgentVendor maps raw agent provider identifiers into one of the six canonical bake-off keys.
func NormalizeAgentVendor(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	switch {
	case strings.Contains(lower, "claude"):
		return AgentVendorClaude
	case strings.Contains(lower, "agy") || strings.Contains(lower, "antigravity"):
		return AgentVendorAGY
	case strings.Contains(lower, "cursor"):
		return AgentVendorCursor
	case strings.Contains(lower, "opencode") || strings.Contains(lower, "open_code"):
		return AgentVendorOpenCode
	case strings.Contains(lower, "gemini"):
		return AgentVendorGemini
	case strings.Contains(lower, "codex"):
		return AgentVendorCodex
	default:
		return ""
	}
}

// AgentDisplayName returns the human-readable display name for a canonical agent vendor key.
func AgentDisplayName(vendor string) string {
	switch NormalizeAgentVendor(vendor) {
	case AgentVendorClaude:
		return "Claude Code"
	case AgentVendorAGY:
		return "Antigravity (AGY)"
	case AgentVendorCursor:
		return "Cursor"
	case AgentVendorOpenCode:
		return "OpenCode"
	case AgentVendorGemini:
		return "Gemini CLI"
	case AgentVendorCodex:
		return "Codex"
	default:
		return strings.TrimSpace(vendor)
	}
}

// ResolveAmbientAgentVendor detects the active coding agent vendor from environment variables.
func ResolveAmbientAgentVendor() string {
	if explicit := NormalizeAgentVendor(os.Getenv("NOMOS_AGENT_VENDOR")); explicit != "" {
		return explicit
	}
	envChecks := []struct {
		key    string
		vendor string
	}{
		{"CLAUDECODE", AgentVendorClaude},
		{"CLAUDE_CODE", AgentVendorClaude},
		{"ANTIGRAVITY_AGENT", AgentVendorAGY},
		{"AGY_SESSION_ID", AgentVendorAGY},
		{"CURSOR_TRACE_ID", AgentVendorCursor},
		{"CURSOR_AGENT", AgentVendorCursor},
		{"OPENCODE", AgentVendorOpenCode},
		{"OPENCODE_SESSION_ID", AgentVendorOpenCode},
		{"GEMINI_CLI", AgentVendorGemini},
		{"CODEX_SANDBOX", AgentVendorCodex},
		{"OPENAI_CODEX", AgentVendorCodex},
	}
	for _, check := range envChecks {
		if strings.TrimSpace(os.Getenv(check.key)) != "" {
			return check.vendor
		}
	}
	return ""
}

// RecordShieldEventForAgent persists a repo-scoped shield event attributed to agentType into mneme.db (#ShieldSummary).
func RecordShieldEventForAgent(
	repoRoot string,
	agentType string,
	category string,
	gateName string,
	branch string,
	detail string,
) {
	repoID := ResolveShieldRepoID(repoRoot)
	cleanCat := strings.TrimSpace(category)
	if repoID == "" || cleanCat == "" {
		return
	}
	vendor := NormalizeAgentVendor(agentType)
	if vendor == "" {
		vendor = ResolveAmbientAgentVendor()
	}
	if err := withDefaultStore(func(store *Store) error {
		return store.RecordShieldEventForAgent(repoID, vendor, cleanCat, gateName, branch, detail)
	}); err != nil {
		return
	}
}

// RecordShieldEventForAgent inserts a single agent-attributed shield telemetry row into shield_events (#ShieldSummary).
func (s *Store) RecordShieldEventForAgent(
	repoID string,
	agentType string,
	category string,
	gateName string,
	branch string,
	detail string,
) error {
	cleanRepo := strings.ToLower(strings.TrimSpace(repoID))
	cleanCat := strings.TrimSpace(category)
	if cleanRepo == "" || cleanCat == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.Exec(
		`INSERT INTO shield_events (repo_id, category, gate_name, branch, detail, agent_type, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		cleanRepo,
		cleanCat,
		strings.TrimSpace(gateName),
		strings.TrimSpace(branch),
		truncateShieldDetail(detail),
		NormalizeAgentVendor(agentType),
		now,
	)
	return err
}

// QueryAgentShieldBreakdown aggregates repo-scoped shield events grouped by canonical coding agent (#ShieldSummary).
func QueryAgentShieldBreakdown(repoRoot string) ([]AgentShieldStats, error) {
	repoID := ResolveShieldRepoID(repoRoot)
	if repoID == "" {
		return nil, nil
	}
	var out []AgentShieldStats
	err := withDefaultStore(func(store *Store) error {
		var qErr error
		out, qErr = store.QueryAgentShieldBreakdown(repoID)
		return qErr
	})
	return out, err
}

// QueryAgentShieldBreakdown aggregates shield_events rows for repoID grouped by canonical agent_type (#ShieldSummary).
func (s *Store) QueryAgentShieldBreakdown(repoID string) ([]AgentShieldStats, error) {
	cleanRepo := strings.ToLower(strings.TrimSpace(repoID))
	if cleanRepo == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(
		`SELECT agent_type, category FROM shield_events WHERE repo_id = ? AND agent_type != '' ORDER BY id ASC`,
		cleanRepo,
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cErr := rows.Close(); cErr != nil {
			// best-effort close
		}
	}()

	byAgent := make(map[string]*AgentShieldStats)
	for rows.Next() {
		var rawAgent, cat string
		if sErr := rows.Scan(&rawAgent, &cat); sErr != nil {
			return nil, sErr
		}
		vendor := NormalizeAgentVendor(rawAgent)
		if vendor == "" {
			continue
		}
		st := byAgent[vendor]
		if st == nil {
			st = &AgentShieldStats{Agent: vendor}
			byAgent[vendor] = st
		}
		accumulateAgentShieldCategory(st, cat)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return sortedAgentShieldStats(byAgent), nil
}

func accumulateAgentShieldCategory(st *AgentShieldStats, cat string) {
	switch cat {
	case ShieldCategoryVerifiedCommit:
		st.VerifiedCommits++
	case ShieldCategoryMnemeDeflection:
		st.MnemeDeflections++
	case ShieldCategoryAntiCheat:
		st.ShortcutsBlocked++
		st.ShimInterceptions++
	case ShieldCategorySecurityAirlock:
		st.ShortcutsBlocked++
		st.SecurityBlocks++
	case ShieldCategoryStructuralRatchet:
		st.ShortcutsBlocked++
		st.RatchetCatches++
	case ShieldCategoryStopGuard:
		st.ShortcutsBlocked++
		st.StopBlocks++
	case ShieldCategoryTrunkGuard:
		st.ShortcutsBlocked++
		st.TrunkBlocks++
	default:
		st.ShortcutsBlocked++
	}
}

func sortedAgentShieldStats(byAgent map[string]*AgentShieldStats) []AgentShieldStats {
	out := make([]AgentShieldStats, 0, len(byAgent))
	for _, st := range byAgent {
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Agent < out[j].Agent
	})
	return out
}
