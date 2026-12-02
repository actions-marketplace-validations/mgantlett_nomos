package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// @verifies TC-SES-08
func TestHookLedger_EightAgentsLifecycleAndVerifyOutcome(t *testing.T) {
	isolateSessionTestEnv(t)
	wtDir := filepath.Join(t.TempDir(), "workstations", "nomos", "worktrees", "nomos-SUB-4180")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatalf("mkdir wtDir: %v", err)
	}
	vendors := []string{
		"AGY-IDE (Tier 1)", "Claude Code (Tier 1)", "Codex CLI (Tier 1)", "Gemini CLI (Tier 1)",
		"OpenCode (Tier 1)", "Cursor (Tier 1)", "Windsurf (Tier 1)", "VS Code (Tier 1)",
	}
	now := time.Now().UTC()
	for i, vendor := range vendors {
		seedVendorHookTurn(vendor, i, wtDir, now)
	}
	assertEightVendorsDiscovered(t, len(vendors))
	assertGateVerifyToggle(t, wtDir)
}

func seedVendorHookTurn(vendor string, idx int, wtDir string, now time.Time) {
	id := "sess-vendor-" + string(rune('a'+idx)) + "-123456"
	ws := wtDir
	if idx > 0 {
		ws = filepath.Join(filepath.Dir(wtDir), "nomos-SUB-419"+string(rune('0'+idx)))
	}
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStageSessionStart, SessionID: id, AgentType: vendor, WorkspaceDir: ws, ObservedAt: now,
	})
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStagePreTool, SessionID: id, AgentType: vendor, WorkspaceDir: ws,
		ToolName: "Edit", TargetFile: filepath.Join(ws, "main.go"), ObservedAt: now.Add(time.Second),
	})
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStageStop, SessionID: id, AgentType: vendor, WorkspaceDir: ws, ObservedAt: now.Add(2 * time.Second),
	})
}

func assertEightVendorsDiscovered(t *testing.T, want int) {
	t.Helper()
	sessions, err := DiscoverSessions("", "")
	if err != nil {
		t.Fatalf("DiscoverSessions: %v", err)
	}
	if len(sessions) != want {
		t.Fatalf("expected %d vendor sessions, got %d", want, len(sessions))
	}
	for _, s := range sessions {
		if !s.AwaitingOperator || s.TurnState != TurnStateAwaitingOperator {
			t.Fatalf("expected stopped session %s to be AWAITING_OPERATOR, got %+v", s.ID, s)
		}
	}
}

func assertGateVerifyToggle(t *testing.T, wtDir string) {
	t.Helper()
	RecordWorktreeVerifyOutcome(wtDir, false)
	detailFail, err := GetSessionDetail("", "", "sess-vendor-a-123456")
	if err != nil || !detailFail.GateBlocked {
		t.Fatalf("expected GateBlocked=true after failed verify, got err=%v detail=%+v", err, detailFail)
	}
	RecordWorktreeVerifyOutcome(wtDir, true)
	detailPass, err := GetSessionDetail("", "", "sess-vendor-a-123456")
	if err != nil || detailPass.GateBlocked || detailPass.Phase != "REVIEW" {
		t.Fatalf("expected GateBlocked=false and REVIEW after passing verify, got err=%v detail=%+v", err, detailPass)
	}
}

// @verifies TC-SES-09
func TestHookLedger_SubagentAndWorktreeHeartbeatRollup(t *testing.T) {
	isolateSessionTestEnv(t)
	wtDir := filepath.Join(t.TempDir(), "workstations", "nomos", "worktrees", "nomos-SUB-4102")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatalf("mkdir wtDir: %v", err)
	}
	parentID := "db0d632b-f863-4472-9ef6-3463867ff57e"
	childID := "e6ec6332-c181-4f48-96b9-fa01038a640f"
	stale := time.Now().UTC().Add(-75 * time.Minute)
	fresh := time.Now().UTC().Add(-1 * time.Minute)

	seedStaleParentAndActiveChild(parentID, childID, wtDir, stale, fresh)
	assertActiveSubagentRollup(t, parentID, childID, fresh)

	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStageStop, SessionID: childID, AgentType: "AGY-IDE (Tier 1)", WorkspaceDir: wtDir, ObservedAt: fresh.Add(10 * time.Second),
	})
	assertStoppedSubagentYieldsToOperator(t, parentID)
}

func seedStaleParentAndActiveChild(parentID, childID, wtDir string, stale, fresh time.Time) {
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStagePreTool, SessionID: parentID, AgentType: "AGY-IDE (Tier 1)",
		WorkspaceDir: wtDir, ToolName: "invoke_subagent", ObservedAt: stale,
	})
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStagePostTool, SessionID: parentID, AgentType: "AGY-IDE (Tier 1)",
		WorkspaceDir: wtDir, ToolName: "invoke_subagent",
		ToolResponse: `{"conversationId":"` + childID + `"}`, ObservedAt: stale.Add(time.Second),
	})
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStageStop, SessionID: parentID, AgentType: "AGY-IDE (Tier 1)",
		WorkspaceDir: wtDir, ObservedAt: stale.Add(2 * time.Second),
	})
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStagePreTool, SessionID: childID, AgentType: "AGY-IDE (Tier 1)",
		WorkspaceDir: wtDir, ToolName: "edit_file", TargetFile: filepath.Join(wtDir, "verify.go"), ObservedAt: fresh,
	})
}

func assertActiveSubagentRollup(t *testing.T, parentID, childID string, fresh time.Time) {
	t.Helper()
	sessions, err := DiscoverSessions("", "")
	if err != nil {
		t.Fatalf("DiscoverSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected child collapsed into 1 top-level parent session, got %d", len(sessions))
	}
	p := sessions[0]
	if p.ID != parentID || p.Status != "ACTIVE" || p.TurnState != TurnStateRunningSubagents {
		t.Fatalf("expected parent ACTIVE / RUNNING_SUBAGENTS, got %+v", p)
	}
	if p.AwaitingOperator || p.ActiveSubagents != 1 || p.SubagentCount != 1 {
		t.Fatalf("unexpected subagent counters: %+v", p)
	}
	if !p.LastActiveAt.Equal(fresh) || p.FilesEditedCount != 1 {
		t.Fatalf("expected parent LastActiveAt=%v and FilesEditedCount=1, got %+v", fresh, p)
	}
	if len(p.ChildSessions) != 1 || p.ChildSessions[0].ID != childID {
		t.Fatalf("expected collapsed ChildSessions=[%s], got %+v", childID, p.ChildSessions)
	}
}

func assertStoppedSubagentYieldsToOperator(t *testing.T, parentID string) {
	t.Helper()
	detail, err := GetSessionDetail("", "", parentID)
	if err != nil {
		t.Fatalf("GetSessionDetail: %v", err)
	}
	if detail.ActiveSubagents != 0 || detail.TurnState != TurnStateAwaitingOperator || !detail.AwaitingOperator {
		t.Fatalf("expected parent to transition to AWAITING_OPERATOR once child stopped, got %+v", detail.AgentSession)
	}
	if len(detail.FilesTouched) != 1 {
		t.Fatalf("expected child file touch merged into parent detail, got %+v", detail.FilesTouched)
	}
}

func isolateSessionTestEnv(t *testing.T) {
	t.Helper()
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("NOMOS_HOME", filepath.Join(fakeHome, ".nomos"))
	t.Setenv("ANTIGRAVITY_APP_DATA_DIR", filepath.Join(fakeHome, "agy"))
	t.Setenv("ANTIGRAVITY_CLI_APP_DATA_DIR", filepath.Join(fakeHome, "agy-cli"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(fakeHome, ".claude"))
	t.Setenv("OPENCODE_STORAGE_DIR", filepath.Join(fakeHome, "opencode"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(fakeHome, ".local", "share"))
}

func TestHookLedger_CodexRelativeWorktreePathAttribution(t *testing.T) {
	isolateSessionTestEnv(t)
	repoDir := filepath.Join(t.TempDir(), "repo")
	wtDir := filepath.Join(repoDir, "worktrees", "repo-SUB-1")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatalf("mkdir wtDir: %v", err)
	}
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStagePreTool, SessionID: "codex-rel-sess-1", AgentType: "Codex CLI (Tier 1)",
		WorkspaceDir: repoDir, ToolName: "apply_patch", TargetFile: "worktrees/repo-SUB-1/broken.go",
		ObservedAt: time.Now().UTC(),
	})
	sessions, err := DiscoverSessions("", repoDir)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected 1 session, err=%v len=%d", err, len(sessions))
	}
	if sessions[0].TaskKey != "SUB-1" || sessions[0].WorktreePath != filepath.ToSlash(wtDir) {
		t.Fatalf("expected relative worktree path resolved to SUB-1 (%s), got %+v", wtDir, sessions[0])
	}
}

// @verifies TC-SES-08
func TestHookLedger_SkipsTempTestPathsWhenNomosHomeUnset(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("NOMOS_HOME", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(home, ".nomos"), 0o755); err != nil {
		t.Fatalf("mkdir .nomos: %v", err)
	}

	tmpWs := filepath.Join(t.TempDir(), "002")
	now := time.Now().UTC()
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStagePreTool, SessionID: "ses_oc_e2e_test", AgentType: "OpenCode (Tier 1)",
		WorkspaceDir: tmpWs, ToolName: "edit", Denied: true, ObservedAt: now,
	})
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStageStop, SessionID: "ses_oc_e2e_test", AgentType: "OpenCode (Tier 1)",
		WorkspaceDir: tmpWs, ObservedAt: now.Add(time.Second),
	})
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStagePreTool, SessionID: "live-sess-1", AgentType: "AGY-IDE (Tier 1)",
		WorkspaceDir: filepath.Join("workstations", "real-repo"), ToolName: "edit_file",
		TargetFile: filepath.Join(t.TempDir(), "001", "worktrees", "repo-SUB-1", "a.go"), ObservedAt: now,
	})
	RecordWorktreeVerifyOutcome(filepath.Join(tmpWs, "worktrees", "repo-SUB-1"), false)

	rec := HookLedgerRecord{ID: "live-sess-1", Repo: "real-repo", WorktreePath: "worktrees/real-repo-SUB-9"}
	observePathAndTaskTokens(&rec, "", filepath.Join(t.TempDir(), "001", "worktrees", "repo-SUB-1", "a.go"))
	if rec.Repo != "real-repo" || rec.WorktreePath != "worktrees/real-repo-SUB-9" {
		t.Fatalf("expected temp path not to overwrite real session repo/worktree, got %+v", rec)
	}

	ledgerDir := filepath.Join(GetNomosSessionsDir(), "ledger")
	if got := loadAllLedgerRecords(ledgerDir); len(got) != 0 {
		t.Fatalf("expected 0 polluted ledger records when NOMOS_HOME is unset, got %d (%+v)", len(got), got)
	}

	t.Setenv("NOMOS_HOME", filepath.Join(t.TempDir(), "explicit-nomos-home"))
	RecordHookLifecycleEvent(HookLifecycleInput{
		Stage: HookStagePreTool, SessionID: "cleanroom-sess-1", AgentType: "OpenCode (Tier 1)",
		WorkspaceDir: tmpWs, ToolName: "edit", ObservedAt: now,
	})
	explicitDir := filepath.Join(GetNomosSessionsDir(), "ledger")
	if got := loadAllLedgerRecords(explicitDir); len(got) != 1 {
		t.Fatalf("expected 1 ledger record when NOMOS_HOME is explicitly set, got %d", len(got))
	}
}
