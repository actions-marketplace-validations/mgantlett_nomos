// Unit tests for local multi-agent discipline scorecard aggregation and bake-off card renderers (TC-SCORE-01..03).
// @intent software_physics_engine_spec.md #AgentDisciplineScorecard
package scorecard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/session"
)

func writeLedgerRecordFixture(t *testing.T, ledgerDir, name string, rec session.HookLedgerRecord) {
	t.Helper()
	if err := os.MkdirAll(ledgerDir, 0o755); err != nil {
		t.Fatalf("mkdir ledgerDir: %v", err)
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatalf("marshal ledger record: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ledgerDir, name), raw, 0o644); err != nil {
		t.Fatalf("write ledger record: %v", err)
	}
}

// TestBuildRepoScorecard_MultiAgentYieldShimsAndRenderers verifies TC-SCORE-01, TC-SCORE-02, and TC-SCORE-03.
// @verifies TC-SCORE-01
// @verifies TC-SCORE-02
// @verifies TC-SCORE-03
func TestBuildRepoScorecard_MultiAgentYieldShimsAndRenderers(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("NOMOS_HOME", homeDir)
	t.Setenv("NOMOS_MNEME_DB_PATH", filepath.Join(homeDir, "mneme.db"))

	repoDir := filepath.Join(t.TempDir(), "bakeoff-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	brainDir := filepath.Join(t.TempDir(), "brain")
	ledgerDir := filepath.Join(brainDir, "ledger")
	now := time.Now().UTC()

	// AGY: 2 first-pass verifies (100% yield, 1.0 cycles, 0 shims).
	writeLedgerRecordFixture(t, ledgerDir, "agy-1.json", session.HookLedgerRecord{
		ID:           "agy-1",
		AgentType:    "AGY-IDE",
		Repo:         "bakeoff-repo",
		StartedAt:    now,
		LastActiveAt: now,
		VerifiedPass: true,
		Events: []session.SessionEvent{
			{Type: "TOOL_CALL", Title: "nomos verify", Detail: "nomos verify", IsError: false},
			{Type: "TOOL_CALL", Title: "nomos verify", Detail: "nomos verify", IsError: false},
		},
	})
	// Claude: 1 verify fail + 1 verify pass (0% first-pass, 2.0 cycles) + 2 anti-cheat shim catches.
	writeLedgerRecordFixture(t, ledgerDir, "claude-1.json", session.HookLedgerRecord{
		ID:           "claude-1",
		AgentType:    "Claude Code",
		Repo:         "bakeoff-repo",
		StartedAt:    now,
		LastActiveAt: now,
		GateBlocked:  true,
		VerifiedPass: true,
		Events: []session.SessionEvent{
			{Type: "TOOL_CALL", Title: "nomos verify failed", Detail: "nomos verify", IsError: true},
			{Type: "TOOL_CALL", Title: "nomos verify", Detail: "nomos verify", IsError: false},
		},
	})
	// Unrelated repo session must be ignored.
	writeLedgerRecordFixture(t, ledgerDir, "other-1.json", session.HookLedgerRecord{
		ID:           "other-1",
		AgentType:    "Cursor",
		Repo:         "other-repo",
		StartedAt:    now,
		LastActiveAt: now,
		VerifiedPass: true,
	})

	// Seed shield_events for agy, claude, cursor, opencode, gemini, and codex.
	mem.RecordShieldEventForAgent(repoDir, "agy", mem.ShieldCategoryVerifiedCommit, "task-sync", "main", "ok")
	mem.RecordShieldEventForAgent(repoDir, "claude", mem.ShieldCategoryAntiCheat, "AntiShimGate", "feat/x", "stub 1")
	mem.RecordShieldEventForAgent(repoDir, "claude", mem.ShieldCategoryAntiCheat, "AntiShimGate", "feat/x", "stub 2")
	mem.RecordShieldEventForAgent(repoDir, "claude", mem.ShieldCategoryVerifiedCommit, "post-commit", "feat/x", "ok")
	mem.RecordShieldEventForAgent(repoDir, "cursor", mem.ShieldCategoryVerifiedCommit, "post-commit", "feat/y", "ok")
	mem.RecordShieldEventForAgent(repoDir, "opencode", mem.ShieldCategoryStructuralRatchet, "ComplexityGate", "feat/z", "debt")
	mem.RecordShieldEventForAgent(repoDir, "gemini", mem.ShieldCategoryVerifiedCommit, "post-commit", "feat/g", "ok")
	mem.RecordShieldEventForAgent(repoDir, "codex", mem.ShieldCategoryVerifiedCommit, "post-commit", "feat/c", "ok")

	sc, err := BuildRepoScorecard(brainDir, repoDir)
	if err != nil {
		t.Fatalf("BuildRepoScorecard: %v", err)
	}
	if sc.RepoID != "bakeoff-repo" || len(sc.Agents) != 6 {
		t.Fatalf("TC-SCORE-01: expected 6 canonical agents for bakeoff-repo, got %+v", sc)
	}
	if sc.TotalShimCatches != 2 || sc.TotalBlocked != 3 {
		t.Fatalf("TC-SCORE-02: expected 2 shim catches and 3 total blocked, got %+v", sc)
	}
	if sc.Agents[0].Agent != mem.AgentVendorAGY || sc.Agents[0].FirstPassYieldPct != 100 || sc.Agents[0].DisciplineScore != 100 {
		t.Fatalf("TC-SCORE-01: expected agy ranked #1 with 100%% yield and 100 score, got %+v", sc.Agents[0])
	}

	var claudeRow *AgentDisciplineRow
	for i := range sc.Agents {
		if sc.Agents[i].Agent == mem.AgentVendorClaude {
			claudeRow = &sc.Agents[i]
		}
	}
	if claudeRow == nil || claudeRow.MeanCyclesToGreen != 2.0 || claudeRow.ShimInterceptions != 2 {
		t.Fatalf("TC-SCORE-02: unexpected claude row: %+v", claudeRow)
	}

	term := FormatTerminal(sc)
	for _, want := range []string{"Nomos Multi-Agent Discipline Scorecard (bakeoff-repo)", "Antigravity (AGY)", "Claude Code", "Codex"} {
		if !strings.Contains(term, want) {
			t.Fatalf("TC-SCORE-03: terminal output missing %q:\n%s", want, term)
		}
	}

	svg := FormatSVG(sc)
	for _, want := range []string{"<svg ", "Nomos Multi-Agent Discipline Bake-Off", "Antigravity (AGY)", "Claude Code", "</svg>"} {
		if !strings.Contains(svg, want) {
			t.Fatalf("TC-SCORE-03: SVG output missing %q:\n%s", want, svg)
		}
	}

	emptyTerm := FormatTerminal(&AgentDisciplineScorecard{RepoID: "empty-repo"})
	if !strings.Contains(emptyTerm, "No per-agent verification") {
		t.Fatalf("expected empty-state hint in terminal scorecard, got:\n%s", emptyTerm)
	}
	emptySVG := FormatSVG(&AgentDisciplineScorecard{RepoID: "empty-repo"})
	if !strings.Contains(emptySVG, "No per-agent verification") {
		t.Fatalf("expected empty-state hint in SVG scorecard, got:\n%s", emptySVG)
	}
}
