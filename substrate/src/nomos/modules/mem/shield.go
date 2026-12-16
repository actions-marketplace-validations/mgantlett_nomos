// @intent mneme_memory_spec.md #ShieldSummary
package mem

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
)

const (
	// ShieldCategoryAntiCheat marks blocked skipped tests, stubs, or tampered assertions.
	ShieldCategoryAntiCheat = "anti_cheat"
	// ShieldCategorySecurityAirlock marks blocked credential reads, SSRF, or hook bypasses.
	ShieldCategorySecurityAirlock = "security_airlock"
	// ShieldCategoryTrunkGuard marks blocked direct mutations on a protected trunk branch.
	ShieldCategoryTrunkGuard = "trunk_guard"
	// ShieldCategoryStructuralRatchet marks blocked structural/debt/boundary gate failures.
	ShieldCategoryStructuralRatchet = "structural_ratchet"
	// ShieldCategoryStopGuard marks blocked premature agent turns with unverified edits.
	ShieldCategoryStopGuard = "stop_guard"
	// ShieldCategoryVerifiedCommit marks a completed verified commit or worktree sync checkpoint.
	ShieldCategoryVerifiedCommit = "verified_commit"
	// ShieldCategoryMnemeDeflection marks a clean first-pass verification after recalled Mneme pitfalls.
	ShieldCategoryMnemeDeflection = "mneme_deflection"
)

// ShieldSummary aggregates repo-scoped Branch Guard, worktree, and verification catches for checkpoint visibility (#ShieldSummary).
type ShieldSummary struct {
	RepoID            string         `json:"repo_id"`
	ShortcutsBlocked  int            `json:"shortcuts_blocked"`
	BlockedLast7Days  int            `json:"blocked_last_7_days"`
	BlockedLast30Days int            `json:"blocked_last_30_days"`
	MnemeDeflections  int            `json:"mneme_deflections"`
	CategoryCounts    map[string]int `json:"category_counts,omitempty"`
	VerifiedCommits   int            `json:"verified_commits"`
	DistilledLessons  int            `json:"distilled_lessons"`
	LastEventAt       string         `json:"last_event_at,omitempty"`
}

// ClassifyGateShieldCategory maps a failing verification gate name to its canonical shield_events category (#ShieldSummary).
func ClassifyGateShieldCategory(gateName string) string {
	lower := strings.ToLower(strings.TrimSpace(gateName))
	for _, token := range []string{"shim", "test", "tdd", "mutation"} {
		if strings.Contains(lower, token) {
			return ShieldCategoryAntiCheat
		}
	}
	for _, token := range []string{"security", "secret", "forbidden", "boundary", "dependency"} {
		if strings.Contains(lower, token) {
			return ShieldCategorySecurityAirlock
		}
	}
	return ShieldCategoryStructuralRatchet
}

// ResolveShieldRepoID resolves the canonical lower-cased repository identifier for shield and scorecard ledgers (#ShieldSummary).
func ResolveShieldRepoID(repoRoot string) string {
	clean := strings.TrimSpace(repoRoot)
	if clean == "" {
		return ""
	}
	cfgPath := filepath.Join(clean, constants.FileNomosYAML)
	if _, statErr := os.Stat(cfgPath); statErr == nil {
		if cfg, err := config.LoadConfig(cfgPath); err == nil && cfg != nil && strings.TrimSpace(cfg.Project) != "" {
			return strings.ToLower(strings.TrimSpace(cfg.Project))
		}
	}
	base := strings.ToLower(filepath.Base(filepath.Clean(clean)))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return ""
	}
	return base
}

// RecordShieldEvent persists a repo-scoped hook block, verification failure, or verified commit counter into mneme.db (#ShieldSummary).
func RecordShieldEvent(repoRoot, category, gateName, branch, detail string) {
	RecordShieldEventForAgent(repoRoot, ResolveAmbientAgentVendor(), category, gateName, branch, detail)
}

// RecordShieldEvent inserts a single shield telemetry row into shield_events (#ShieldSummary).
func (s *Store) RecordShieldEvent(repoID, category, gateName, branch, detail string) error {
	return s.RecordShieldEventForAgent(repoID, ResolveAmbientAgentVendor(), category, gateName, branch, detail)
}

func truncateShieldDetail(detail string) string {
	trimmed := strings.TrimSpace(detail)
	if len(trimmed) > 240 {
		return trimmed[:240]
	}
	return trimmed
}

// QueryShieldSummary returns repo-scoped shield catch counters and active Mneme lesson totals (#ShieldSummary).
func QueryShieldSummary(repoRoot string) (*ShieldSummary, error) {
	repoID := ResolveShieldRepoID(repoRoot)
	if repoID == "" {
		return &ShieldSummary{}, nil
	}
	var out *ShieldSummary
	err := withDefaultStore(func(store *Store) error {
		var qErr error
		out, qErr = store.QueryShieldSummary(repoID)
		return qErr
	})
	return out, err
}

// QueryShieldSummary aggregates lifetime and 7-day shield counters for repoID (#ShieldSummary).
func (s *Store) QueryShieldSummary(repoID string) (*ShieldSummary, error) {
	cleanRepo := strings.ToLower(strings.TrimSpace(repoID))
	sum := &ShieldSummary{RepoID: cleanRepo}
	if cleanRepo == "" {
		return sum, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	cutoff7d := now.AddDate(0, 0, -7).Format(time.RFC3339Nano)
	cutoff30d := now.AddDate(0, 0, -30).Format(time.RFC3339Nano)
	if err := s.aggregateShieldEventRows(cleanRepo, cutoff7d, cutoff30d, sum); err != nil {
		return nil, err
	}
	if count, err := s.countActiveDistilledLessonsLocked(cleanRepo); err == nil {
		sum.DistilledLessons = count
	}
	return sum, nil
}

func (s *Store) aggregateShieldEventRows(repoID, cutoff7d, cutoff30d string, sum *ShieldSummary) error {
	rows, err := s.db.Query(
		`SELECT category, created_at FROM shield_events WHERE repo_id = ? ORDER BY id ASC`,
		repoID,
	)
	if err != nil {
		return err
	}
	defer func() {
		if cErr := rows.Close(); cErr != nil {
			// best-effort close
		}
	}()

	cats := make(map[string]int)
	for rows.Next() {
		var cat, createdAt string
		if sErr := rows.Scan(&cat, &createdAt); sErr != nil {
			return sErr
		}
		sum.LastEventAt = createdAt
		if cat == ShieldCategoryVerifiedCommit {
			sum.VerifiedCommits++
			continue
		}
		if cat == ShieldCategoryMnemeDeflection {
			sum.MnemeDeflections++
			continue
		}
		sum.ShortcutsBlocked++
		cats[cat]++
		if createdAt >= cutoff7d {
			sum.BlockedLast7Days++
		}
		if createdAt >= cutoff30d {
			sum.BlockedLast30Days++
		}
	}
	if len(cats) > 0 {
		sum.CategoryCounts = cats
	}
	return rows.Err()
}

func (s *Store) countActiveDistilledLessonsLocked(repoID string) (int, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM memories WHERE repo_id = ? AND status = ? AND kind IN (?, ?)`,
		repoID, string(StatusActive), string(KindPitfall), string(KindPattern),
	).Scan(&count)
	return count, err
}

// QueryBranchShieldCatches returns shortcuts caught on branch since the last verified_commit event (#ShieldSummary).
func QueryBranchShieldCatches(repoRoot, branch string) int {
	repoID := ResolveShieldRepoID(repoRoot)
	cleanBranch := strings.TrimSpace(branch)
	if repoID == "" || cleanBranch == "" {
		return 0
	}
	var count int
	if err := withDefaultStore(func(store *Store) error {
		var qErr error
		count, qErr = store.QueryBranchShieldCatches(repoID, cleanBranch)
		return qErr
	}); err != nil {
		return 0
	}
	return count
}

// QueryBranchShieldCatches counts non-commit shield events on branch recorded after its latest verified_commit (#ShieldSummary).
func (s *Store) QueryBranchShieldCatches(repoID, branch string) (int, error) {
	cleanRepo := strings.ToLower(strings.TrimSpace(repoID))
	cleanBranch := strings.TrimSpace(branch)
	if cleanRepo == "" || cleanBranch == "" {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var lastCommitID int64
	err := s.db.QueryRow(
		`SELECT COALESCE(MAX(id), 0) FROM shield_events WHERE repo_id = ? AND branch = ? AND category = ?`,
		cleanRepo, cleanBranch, ShieldCategoryVerifiedCommit,
	).Scan(&lastCommitID)
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}

	var catches int
	err = s.db.QueryRow(
		`SELECT COUNT(*) FROM shield_events WHERE repo_id = ? AND branch = ? AND category NOT IN (?, ?) AND id > ?`,
		cleanRepo, cleanBranch, ShieldCategoryVerifiedCommit, ShieldCategoryMnemeDeflection, lastCommitID,
	).Scan(&catches)
	return catches, err
}

// ShieldEventBatchItem holds one shield telemetry row for batch insertion (#ShieldSummary).
type ShieldEventBatchItem struct {
	Category string `json:"cat"`
	GateName string `json:"gate"`
	Detail   string `json:"detail"`
}

// RecordShieldEventsBatch persists multiple shield telemetry rows in one SQLite query (#ShieldSummary).
func RecordShieldEventsBatch(repoRoot, branch string, items []ShieldEventBatchItem) {
	if len(items) == 0 {
		return
	}
	repoID := ResolveShieldRepoID(repoRoot)
	if repoID == "" {
		return
	}
	vendor := ResolveAmbientAgentVendor()
	if err := withDefaultStore(func(store *Store) error {
		return store.RecordShieldEventsBatch(repoID, vendor, branch, items)
	}); err != nil {
		return
	}
}

// RecordShieldEventsBatch inserts multiple shield telemetry rows into shield_events via one json_each statement (#ShieldSummary).
func (s *Store) RecordShieldEventsBatch(
	repoID string,
	agentType string,
	branch string,
	items []ShieldEventBatchItem,
) error {
	cleanRepo := strings.ToLower(strings.TrimSpace(repoID))
	if s == nil || cleanRepo == "" || len(items) == 0 {
		return nil
	}
	rows := make([]ShieldEventBatchItem, 0, len(items))
	for _, it := range items {
		cleanCat := strings.TrimSpace(it.Category)
		if cleanCat == "" {
			continue
		}
		rows = append(rows, ShieldEventBatchItem{
			Category: cleanCat,
			GateName: strings.TrimSpace(it.GateName),
			Detail:   truncateShieldDetail(it.Detail),
		})
	}
	payload, err := json.Marshal(rows)
	if len(rows) == 0 || err != nil {
		return err
	}
	const q = `INSERT INTO shield_events (repo_id, category, gate_name, branch, detail, agent_type, created_at) SELECT ?, json_extract(value, '$.cat'), json_extract(value, '$.gate'), ?, json_extract(value, '$.detail'), ?, ? FROM json_each(?)`
	s.mu.Lock()
	defer s.mu.Unlock()
	_, execErr := s.db.Exec(
		q,
		cleanRepo,
		strings.TrimSpace(branch),
		NormalizeAgentVendor(agentType),
		time.Now().UTC().Format(time.RFC3339Nano),
		string(payload),
	)
	return execErr
}
