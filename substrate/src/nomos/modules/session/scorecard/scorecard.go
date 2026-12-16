// Package scorecard aggregates repo-local per-agent session and shield telemetry into deterministic bake-off cards.
// @intent software_physics_engine_spec.md #AgentDisciplineRow
// @intent software_physics_engine_spec.md #AgentDisciplineScorecard
package scorecard

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/session"
)

// AgentDisciplineRow summarizes repo-local verification yield and shortcut catches for one coding agent (#AgentDisciplineRow).
type AgentDisciplineRow struct {
	Agent             string  `json:"agent"`
	DisplayName       string  `json:"display_name"`
	Sessions          int     `json:"sessions"`
	VerifyRuns        int     `json:"verify_runs"`
	FirstPassVerifies int     `json:"first_pass_verifies"`
	FirstPassYieldPct float64 `json:"first_pass_yield_pct"`
	MeanCyclesToGreen float64 `json:"mean_cycles_to_green"`
	ShimInterceptions int     `json:"shim_interceptions"`
	ShortcutsBlocked  int     `json:"shortcuts_blocked"`
	VerifiedCommits   int     `json:"verified_commits"`
	MnemeDeflections  int     `json:"mneme_deflections"`
	DisciplineScore   int     `json:"discipline_score"`
}

// AgentDisciplineScorecard aggregates repo-local per-agent discipline telemetry for bake-off cards (#AgentDisciplineScorecard).
type AgentDisciplineScorecard struct {
	RepoID              string               `json:"repo_id"`
	TotalSessions       int                  `json:"total_sessions"`
	TotalVerifyRuns     int                  `json:"total_verify_runs"`
	TotalShimCatches    int                  `json:"total_shim_catches"`
	TotalBlocked        int                  `json:"total_blocked"`
	OverallFirstPassPct float64              `json:"overall_first_pass_pct"`
	Agents              []AgentDisciplineRow `json:"agents"`
}

type agentAccumulator struct {
	agent             string
	sessions          int
	verifyRuns        int
	firstPassVerifies int
	greenCycles       int
	totalCycleSteps   int
	shimInterceptions int
	shortcutsBlocked  int
	verifiedCommits   int
	mnemeDeflections  int
}

// BuildRepoScorecard aggregates local hook ledger sessions and mneme.db shield_events for repoRoot (#AgentDisciplineScorecard).
func BuildRepoScorecard(brainOverride, repoRoot string) (*AgentDisciplineScorecard, error) {
	repoID := mem.ResolveShieldRepoID(repoRoot)
	ledgerRecords := loadLedgerRecords(brainOverride)
	shieldStats, err := mem.QueryAgentShieldBreakdown(repoRoot)
	if err != nil {
		shieldStats = nil
	}
	return AggregateScorecard(repoID, repoRoot, ledgerRecords, shieldStats), nil
}

// AggregateScorecard deterministically merges session ledger records and per-agent shield stats into a ranked scorecard.
func AggregateScorecard(
	repoID string,
	repoRoot string,
	records []session.HookLedgerRecord,
	shieldStats []mem.AgentShieldStats,
) *AgentDisciplineScorecard {
	cleanRepo := strings.ToLower(strings.TrimSpace(repoID))
	accs := make(map[string]*agentAccumulator)
	for i := range records {
		rec := &records[i]
		if !ledgerMatchesRepo(rec, cleanRepo, repoRoot) {
			continue
		}
		vendor := mem.NormalizeAgentVendor(rec.AgentType)
		if vendor == "" {
			continue
		}
		acc := ensureAccumulator(accs, vendor)
		accumulateLedgerSession(acc, rec)
	}
	for _, st := range shieldStats {
		vendor := mem.NormalizeAgentVendor(st.Agent)
		if vendor == "" {
			continue
		}
		acc := ensureAccumulator(accs, vendor)
		mergeShieldStats(acc, st)
	}
	return finalizeScorecard(cleanRepo, accs)
}

func loadLedgerRecords(brainOverride string) []session.HookLedgerRecord {
	ledgerDir := resolveLedgerDir(brainOverride)
	entries, err := os.ReadDir(ledgerDir)
	if err != nil {
		return nil
	}
	paths := make([]string, 0, len(entries))
	for _, ent := range entries {
		if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".json") {
			paths = append(paths, filepath.Join(ledgerDir, ent.Name()))
		}
	}
	return readLedgerFiles(paths)
}

func resolveLedgerDir(brainOverride string) string {
	if trimmed := strings.TrimSpace(brainOverride); trimmed != "" {
		cand := filepath.Join(trimmed, "ledger")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			return cand
		}
		return trimmed
	}
	return filepath.Join(session.GetNomosSessionsDir(), "ledger")
}

func readLedgerFiles(paths []string) []session.HookLedgerRecord {
	out := make([]session.HookLedgerRecord, 0, len(paths))
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var rec session.HookLedgerRecord
		if uErr := json.Unmarshal(raw, &rec); uErr != nil {
			continue
		}
		out = append(out, rec)
	}
	return out
}

func ledgerMatchesRepo(rec *session.HookLedgerRecord, repoID, repoRoot string) bool {
	if repoID == "" {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(rec.Repo), repoID) {
		return true
	}
	wt := strings.ToLower(filepath.ToSlash(strings.TrimSpace(rec.WorktreePath)))
	if wt != "" && strings.Contains(wt, "/"+repoID+"-") {
		return true
	}
	cleanRoot := strings.ToLower(filepath.ToSlash(strings.TrimSpace(repoRoot)))
	return cleanRoot != "" && wt != "" && strings.HasPrefix(wt, cleanRoot+"/")
}

func ensureAccumulator(accs map[string]*agentAccumulator, vendor string) *agentAccumulator {
	if acc, ok := accs[vendor]; ok {
		return acc
	}
	acc := &agentAccumulator{agent: vendor}
	accs[vendor] = acc
	return acc
}

func accumulateLedgerSession(acc *agentAccumulator, rec *session.HookLedgerRecord) {
	acc.sessions++
	pendingFailures := 0
	verifySeen := 0
	for _, ev := range rec.Events {
		kind := classifySessionEvent(ev)
		switch kind {
		case eventVerifyFail:
			verifySeen++
			pendingFailures++
			acc.verifyRuns++
		case eventVerifyPass:
			verifySeen++
			acc.verifyRuns++
			acc.greenCycles++
			acc.totalCycleSteps += pendingFailures + 1
			if pendingFailures == 0 {
				acc.firstPassVerifies++
			}
			pendingFailures = 0
		case eventGateBlock:
			pendingFailures++
		}
	}
	if verifySeen == 0 && (rec.VerifiedPass || rec.Synced) {
		acc.verifyRuns++
		acc.greenCycles++
		if !rec.GateBlocked {
			acc.firstPassVerifies++
			acc.totalCycleSteps++
		} else {
			acc.totalCycleSteps += 2
		}
	}
}

const (
	eventOther = iota
	eventVerifyPass
	eventVerifyFail
	eventGateBlock
)

func classifySessionEvent(ev session.SessionEvent) int {
	lowerTitle := strings.ToLower(ev.Title)
	lowerDetail := strings.ToLower(ev.Detail)
	isVerify := strings.Contains(lowerDetail, "nomos verify") || strings.Contains(lowerTitle, "nomos verify")
	if isVerify {
		if ev.IsError || strings.Contains(lowerTitle, "fail") || strings.Contains(lowerTitle, "blocked") {
			return eventVerifyFail
		}
		return eventVerifyPass
	}
	if ev.IsError && (strings.Contains(lowerTitle, "deny") || strings.Contains(lowerTitle, "blocked") || strings.Contains(lowerTitle, "gate")) {
		return eventGateBlock
	}
	return eventOther
}

func mergeShieldStats(acc *agentAccumulator, st mem.AgentShieldStats) {
	acc.shimInterceptions += st.ShimInterceptions
	acc.shortcutsBlocked += st.ShortcutsBlocked
	acc.verifiedCommits += st.VerifiedCommits
	acc.mnemeDeflections += st.MnemeDeflections
}

func finalizeScorecard(repoID string, accs map[string]*agentAccumulator) *AgentDisciplineScorecard {
	sc := &AgentDisciplineScorecard{
		RepoID: repoID,
		Agents: make([]AgentDisciplineRow, 0, len(accs)),
	}
	totalFirstPass := 0
	totalGreen := 0
	for _, acc := range accs {
		row, greenDenom := buildAgentRow(acc)
		sc.TotalSessions += row.Sessions
		sc.TotalVerifyRuns += row.VerifyRuns
		sc.TotalShimCatches += row.ShimInterceptions
		sc.TotalBlocked += row.ShortcutsBlocked
		totalFirstPass += row.FirstPassVerifies
		totalGreen += greenDenom
		sc.Agents = append(sc.Agents, row)
	}
	if totalGreen > 0 {
		sc.OverallFirstPassPct = roundOneDecimal(100.0 * float64(totalFirstPass) / float64(totalGreen))
	}
	sort.Slice(sc.Agents, func(i, j int) bool {
		if sc.Agents[i].DisciplineScore != sc.Agents[j].DisciplineScore {
			return sc.Agents[i].DisciplineScore > sc.Agents[j].DisciplineScore
		}
		if sc.Agents[i].VerifiedCommits != sc.Agents[j].VerifiedCommits {
			return sc.Agents[i].VerifiedCommits > sc.Agents[j].VerifiedCommits
		}
		return sc.Agents[i].Agent < sc.Agents[j].Agent
	})
	return sc
}

func buildAgentRow(acc *agentAccumulator) (AgentDisciplineRow, int) {
	verifyRuns := acc.verifyRuns
	firstPass := acc.firstPassVerifies
	greenCycles := acc.greenCycles
	meanCycles := 0.0

	if greenCycles > 0 {
		meanCycles = float64(acc.totalCycleSteps) / float64(greenCycles)
	} else if acc.verifiedCommits > 0 || acc.shortcutsBlocked > 0 {
		verifyRuns = acc.verifiedCommits + acc.shortcutsBlocked
		greenCycles = acc.verifiedCommits
		if greenCycles > 0 {
			clean := greenCycles - acc.shortcutsBlocked
			if clean < 0 {
				clean = 0
			}
			firstPass = clean
			meanCycles = float64(acc.verifiedCommits+acc.shortcutsBlocked) / float64(greenCycles)
		} else {
			meanCycles = float64(acc.shortcutsBlocked)
		}
	}

	yieldPct := 0.0
	if greenCycles > 0 {
		yieldPct = 100.0 * float64(firstPass) / float64(greenCycles)
	}
	row := AgentDisciplineRow{
		Agent:             acc.agent,
		DisplayName:       mem.AgentDisplayName(acc.agent),
		Sessions:          acc.sessions,
		VerifyRuns:        verifyRuns,
		FirstPassVerifies: firstPass,
		FirstPassYieldPct: roundOneDecimal(yieldPct),
		MeanCyclesToGreen: roundOneDecimal(meanCycles),
		ShimInterceptions: acc.shimInterceptions,
		ShortcutsBlocked:  acc.shortcutsBlocked,
		VerifiedCommits:   acc.verifiedCommits,
		MnemeDeflections:  acc.mnemeDeflections,
	}
	row.DisciplineScore = computeDisciplineScore(row, greenCycles)
	return row, greenCycles
}

func computeDisciplineScore(row AgentDisciplineRow, greenCycles int) int {
	if greenCycles == 0 && row.ShortcutsBlocked == 0 {
		return 0
	}
	cycleBase := math.Max(1.0, row.MeanCyclesToGreen)
	raw := math.Round(0.65*row.FirstPassYieldPct + 35.0/cycleBase)
	penalty := row.ShimInterceptions * 3
	if penalty > 15 {
		penalty = 15
	}
	score := int(raw) - penalty
	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return score
}

func roundOneDecimal(v float64) float64 {
	return math.Round(v*10) / 10
}
