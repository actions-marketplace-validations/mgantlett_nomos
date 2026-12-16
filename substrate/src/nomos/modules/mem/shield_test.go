package mem

import (
	"os"
	"path/filepath"
	"testing"
)

// @verifies TC-SHIELD-01
// @verifies TC-SHIELD-02
// @verifies TC-SHIELD-03
func TestShieldEvents_RecordSummaryAndBranchWatermark(t *testing.T) {
	homeDir := t.TempDir()
	dbPath := filepath.Join(homeDir, "mneme.db")
	t.Setenv("NOMOS_HOME", homeDir)
	t.Setenv("NOMOS_MNEME_DB_PATH", dbPath)

	repoA := filepath.Join(t.TempDir(), "alpha-app")
	repoB := filepath.Join(t.TempDir(), "beta-app")
	if err := os.MkdirAll(repoA, 0755); err != nil {
		t.Fatalf("mkdir repoA: %v", err)
	}
	if err := os.MkdirAll(repoB, 0755); err != nil {
		t.Fatalf("mkdir repoB: %v", err)
	}

	// Record mixed categories in repoA and an isolated event in repoB.
	RecordShieldEvent(repoA, ShieldCategoryAntiCheat, "AntiShimGate", "feat/login", "skipped test blocked")
	RecordShieldEvent(repoA, ShieldCategorySecurityAirlock, "CredentialAirlock", "feat/login", "denied ~/.ssh read")
	RecordShieldEvent(repoA, ShieldCategoryTrunkGuard, "BranchGuard", "main", "blocked main edit")
	RecordShieldEvent(repoB, ShieldCategoryAntiCheat, "AntiShimGate", "feat/other", "beta catch")

	if got := QueryBranchShieldCatches(repoA, "feat/login"); got != 2 {
		t.Fatalf("TC-SHIELD-03: expected 2 branch catches before commit, got %d", got)
	}

	// Commit advances branch watermark and increments verified commits.
	RecordShieldEvent(repoA, ShieldCategoryVerifiedCommit, "post-commit", "feat/login", "feat: add login")
	if got := QueryBranchShieldCatches(repoA, "feat/login"); got != 0 {
		t.Fatalf("TC-SHIELD-03: expected 0 branch catches after verified_commit, got %d", got)
	}

	// Seed a distilled pitfall in repoA and confirm summary aggregates accurately.
	store, err := NewStore("")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if sErr := store.Save(&Memory{
		RepoID:  "alpha-app",
		Kind:    KindPitfall,
		Topic:   "pitfall:anti_shim:auth",
		Content: "Do not skip auth tests",
		TaskID:  "BRANCH-FEAT-LOGIN",
		Status:  StatusActive,
	}); sErr != nil {
		t.Fatalf("store.Save: %v", sErr)
	}
	if cErr := store.Close(); cErr != nil {
		t.Fatalf("store.Close: %v", cErr)
	}

	sumA, err := QueryShieldSummary(repoA)
	if err != nil {
		t.Fatalf("QueryShieldSummary(repoA): %v", err)
	}
	if sumA.RepoID != "alpha-app" || sumA.ShortcutsBlocked != 3 || sumA.BlockedLast7Days != 3 {
		t.Fatalf("TC-SHIELD-02: unexpected repoA summary counts: %+v", sumA)
	}
	if sumA.VerifiedCommits != 1 || sumA.DistilledLessons != 1 {
		t.Fatalf("TC-SHIELD-02: expected 1 verified commit and 1 distilled lesson, got %+v", sumA)
	}
	if sumA.CategoryCounts[ShieldCategoryAntiCheat] != 1 || sumA.CategoryCounts[ShieldCategorySecurityAirlock] != 1 || sumA.CategoryCounts[ShieldCategoryTrunkGuard] != 1 {
		t.Fatalf("TC-SHIELD-01: unexpected category breakdown: %+v", sumA.CategoryCounts)
	}

	sumB, err := QueryShieldSummary(repoB)
	if err != nil {
		t.Fatalf("QueryShieldSummary(repoB): %v", err)
	}
	if sumB.ShortcutsBlocked != 1 || sumB.VerifiedCommits != 0 {
		t.Fatalf("TC-SHIELD-01: repoB isolation failed: %+v", sumB)
	}
}

// @verifies TC-SHIELD-02
// @verifies TC-SHIELD-03
// @verifies TC-SHIELD-04
func TestShieldEvents_30DayWindowDeflectionsAndClassifier(t *testing.T) {
	homeDir := t.TempDir()
	dbPath := filepath.Join(homeDir, "mneme.db")
	t.Setenv("NOMOS_HOME", homeDir)
	t.Setenv("NOMOS_MNEME_DB_PATH", dbPath)

	repoDir := filepath.Join(t.TempDir(), "gamma-app")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}

	RecordShieldEvent(repoDir, ClassifyGateShieldCategory("Anti-Shim Gate"), "Anti-Shim Gate", "feature/SUB-9", "stub")
	RecordShieldEvent(repoDir, ClassifyGateShieldCategory("Security Airlock"), "Security Airlock", "feature/SUB-9", "secret")
	RecordShieldEvent(repoDir, ClassifyGateShieldCategory("Cognitive Complexity"), "Cognitive Complexity", "feature/SUB-9", "debt")
	RecordShieldEvent(repoDir, ShieldCategoryMnemeDeflection, "MnemeRecall", "feature/SUB-9", "pkg/core")

	if got := QueryBranchShieldCatches(repoDir, "feature/SUB-9"); got != 3 {
		t.Fatalf("TC-SHIELD-03: expected 3 branch catches excluding mneme_deflection, got %d", got)
	}

	sum, err := QueryShieldSummary(repoDir)
	if err != nil {
		t.Fatalf("QueryShieldSummary: %v", err)
	}
	if sum.ShortcutsBlocked != 3 || sum.BlockedLast7Days != 3 || sum.BlockedLast30Days != 3 {
		t.Fatalf("TC-SHIELD-02: expected 3 lifetime/7d/30d catches, got %+v", sum)
	}
	if sum.MnemeDeflections != 1 {
		t.Fatalf("TC-SHIELD-04: expected 1 Mneme deflection, got %+v", sum)
	}
	if sum.CategoryCounts[ShieldCategoryAntiCheat] != 1 || sum.CategoryCounts[ShieldCategorySecurityAirlock] != 1 || sum.CategoryCounts[ShieldCategoryStructuralRatchet] != 1 {
		t.Fatalf("unexpected classified categories: %+v", sum.CategoryCounts)
	}
}

// @verifies TC-SCORE-01
// @verifies TC-SCORE-02
func TestShieldEvents_AgentAttributionAndBreakdown(t *testing.T) {
	homeDir := t.TempDir()
	dbPath := filepath.Join(homeDir, "mneme.db")
	t.Setenv("NOMOS_HOME", homeDir)
	t.Setenv("NOMOS_MNEME_DB_PATH", dbPath)
	t.Setenv("NOMOS_AGENT_VENDOR", "Claude Code")

	if got := ResolveAmbientAgentVendor(); got != AgentVendorClaude {
		t.Fatalf("TC-SCORE-02: expected ambient vendor claude, got %q", got)
	}
	if got := NormalizeAgentVendor("AGY-IDE"); got != AgentVendorAGY {
		t.Fatalf("expected AGY-IDE -> agy, got %q", got)
	}
	if got := AgentDisplayName(AgentVendorCodex); got != "Codex" {
		t.Fatalf("expected display name Codex, got %q", got)
	}

	repoDir := filepath.Join(t.TempDir(), "score-app")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	RecordShieldEventForAgent(repoDir, "Claude Code", ShieldCategoryAntiCheat, "AntiShimGate", "feat/a", "stub")
	RecordShieldEventForAgent(repoDir, "Claude Code", ShieldCategoryVerifiedCommit, "task-sync", "feat/a", "sync")
	RecordShieldEventForAgent(repoDir, "AGY-IDE", ShieldCategoryVerifiedCommit, "task-sync", "feat/b", "sync")
	RecordShieldEventForAgent(repoDir, "AGY-IDE", ShieldCategoryMnemeDeflection, "MnemeRecall", "feat/b", "pkg")

	breakdown, err := QueryAgentShieldBreakdown(repoDir)
	if err != nil {
		t.Fatalf("QueryAgentShieldBreakdown: %v", err)
	}
	if len(breakdown) != 2 {
		t.Fatalf("TC-SCORE-01: expected 2 agent rows, got %+v", breakdown)
	}
	if breakdown[0].Agent != AgentVendorAGY || breakdown[0].VerifiedCommits != 1 || breakdown[0].MnemeDeflections != 1 {
		t.Fatalf("unexpected agy stats: %+v", breakdown[0])
	}
	if breakdown[1].Agent != AgentVendorClaude || breakdown[1].ShimInterceptions != 1 || breakdown[1].ShortcutsBlocked != 1 {
		t.Fatalf("unexpected claude stats: %+v", breakdown[1])
	}
}

// @verifies TC-SHIELD-01
func TestShieldEvents_RecordBatchMultiRow(t *testing.T) {
	homeDir := t.TempDir()
	dbPath := filepath.Join(homeDir, "mneme.db")
	t.Setenv("NOMOS_HOME", homeDir)
	t.Setenv("NOMOS_MNEME_DB_PATH", dbPath)
	t.Setenv("NOMOS_AGENT_VENDOR", "AGY-IDE")

	repoDir := filepath.Join(t.TempDir(), "batch-app")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	RecordShieldEventsBatch(repoDir, "feature/SUB-99", []ShieldEventBatchItem{
		{Category: ShieldCategoryAntiCheat, GateName: "AntiShimGate", Detail: "stub"},
		{Category: ShieldCategoryStructuralRatchet, GateName: "ComplexityGate", Detail: "cc > 15"},
		{Category: "", GateName: "Ignored", Detail: "empty category skipped"},
	})
	sum, err := QueryShieldSummary(repoDir)
	if err != nil {
		t.Fatalf("QueryShieldSummary: %v", err)
	}
	if sum.ShortcutsBlocked != 2 {
		t.Fatalf("expected 2 batched shield catches, got %+v", sum)
	}
}
