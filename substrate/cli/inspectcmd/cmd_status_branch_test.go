package inspectcmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
)

func seedBranchStatusRepo(t *testing.T, strict bool, stealth bool, withCI bool) string {
	t.Helper()
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_MNEME_DB_PATH", filepath.Join(t.TempDir(), constants.FileMnemeDB))

	repo := workspace.InitHermeticGitRepo(t)
	strictVal := "false"
	if strict {
		strictVal = "true"
	}
	cfg := "project: bg-status-demo\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n    isolation_mode: \"branch\"\n  quality_gates:\n    strict_mode: " + strictVal + "\n"
	if err := os.WriteFile(filepath.Join(repo, constants.FileNomosYAML), []byte(cfg), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	if err := workspace.InstallHooks(repo); err != nil {
		t.Fatalf("InstallHooks: %v", err)
	}
	if stealth {
		infoDir := filepath.Join(repo, ".git", "info")
		if err := os.MkdirAll(infoDir, 0755); err != nil {
			t.Fatalf("mkdir info: %v", err)
		}
		if err := os.WriteFile(filepath.Join(infoDir, "exclude"), []byte(stealthMarkerToken+"\n/nomos.yaml\n"), 0644); err != nil {
			t.Fatalf("write exclude: %v", err)
		}
	}
	if withCI {
		wfDir := filepath.Join(repo, ".github", "workflows")
		if err := os.MkdirAll(wfDir, 0755); err != nil {
			t.Fatalf("mkdir workflows: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wfDir, "nomos-verify.yml"), []byte("name: nomos\n"), 0644); err != nil {
			t.Fatalf("write workflow: %v", err)
		}
	}
	return repo
}

// @verifies TC-STATUS-BG-01
func TestBranchGuardStatus_ShieldScorecardAndFourRungLadder(t *testing.T) {
	// Rung 1: Stealth Trial
	stealthRepo := seedBranchStatusRepo(t, false, true, false)
	t.Chdir(stealthRepo)
	r1 := CollectStatusReport()
	if r1.GraduationRung != rungStealthTrial || !r1.StealthLocal {
		t.Fatalf("TC-STATUS-BG-01: expected rung 1 Stealth Trial, got rung=%d stealth=%v", r1.GraduationRung, r1.StealthLocal)
	}

	// Rung 2: Branch Guard with 3 verified commits -> nudges --ci
	bgRepo := seedBranchStatusRepo(t, false, false, false)
	if out, err := workspace.SafeGitCommand(bgRepo, "checkout", "-b", "feat/shield").CombinedOutput(); err != nil {
		t.Fatalf("checkout feat/shield: %v (%s)", err, string(out))
	}
	mem.RecordShieldEvent(bgRepo, mem.ShieldCategoryAntiCheat, "AntiShimGate", "feat/shield", "blocked skip")
	for i := 0; i < 3; i++ {
		mem.RecordShieldEvent(bgRepo, mem.ShieldCategoryVerifiedCommit, "post-commit", "feat/shield", "commit")
	}
	t.Chdir(bgRepo)

	cmd := NewStatusCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("nomos status failed: %v", err)
	}
	outStr := buf.String()
	for _, want := range []string{"Nomos Branch Guard Status", "Shield Score", "1 shortcut(s) blocked", "3 verified commit(s)", "[2] Branch Guard*", "nomos init --ci"} {
		if !strings.Contains(outStr, want) {
			t.Fatalf("TC-STATUS-BG-01: expected %q in Branch Guard status output, got:\n%s", want, outStr)
		}
	}
	if strings.Contains(outStr, "Living Ledger") {
		t.Fatalf("TC-STATUS-BG-01: did not expect Living Ledger worktree zeroes in Branch Guard status:\n%s", outStr)
	}

	// Verify JSON serialization contains Shield and Graduation metadata.
	jsonCmd := NewStatusCmd()
	var jBuf bytes.Buffer
	jsonCmd.SetOut(&jBuf)
	jsonCmd.SetErr(&jBuf)
	jsonCmd.SetArgs([]string{"--json"})
	if err := jsonCmd.Execute(); err != nil {
		t.Fatalf("nomos status --json failed: %v", err)
	}
	var parsed StatusReport
	if err := json.Unmarshal(jBuf.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal status JSON: %v", err)
	}
	if parsed.IsolationMode != "branch" || parsed.GraduationRung != rungBranchGuard || parsed.Shield == nil || parsed.Shield.ShortcutsBlocked != 1 {
		t.Fatalf("TC-STATUS-BG-01: unexpected JSON status payload: %+v", parsed)
	}

	// Rung 3: CI PR Proofs (Grade A clean repo -> nudges --strict)
	ciRepo := seedBranchStatusRepo(t, false, false, true)
	t.Chdir(ciRepo)
	r3 := CollectStatusReport()
	if r3.GraduationRung != rungCIPRProofs || len(r3.NextActions) == 0 {
		t.Fatalf("TC-STATUS-BG-01: expected rung 3 CI PR Proofs, got rung=%d actions=%+v", r3.GraduationRung, r3.NextActions)
	}
	foundStrictNudge := false
	for _, a := range r3.NextActions {
		if a.Command == "nomos init --strict" {
			foundStrictNudge = true
		}
	}
	if !foundStrictNudge {
		t.Fatalf("TC-STATUS-BG-01: expected Grade A Rung 3 to nudge 'nomos init --strict', got %+v", r3.NextActions)
	}

	// Rung 4: Strict mode
	strictRepo := seedBranchStatusRepo(t, true, false, true)
	t.Chdir(strictRepo)
	r4 := CollectStatusReport()
	if r4.GraduationRung != rungStrictOrWorktree || !r4.StrictMode {
		t.Fatalf("TC-STATUS-BG-01: expected rung 4 Strict, got rung=%d strict=%v", r4.GraduationRung, r4.StrictMode)
	}
}

func TestWorktreeStatus_PopulatesAndRendersShieldScoreAndDeflections(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_MNEME_DB_PATH", filepath.Join(t.TempDir(), constants.FileMnemeDB))

	wtRepo := workspace.InitHermeticGitRepo(t)
	cfg := "project: wt-status-demo\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n    isolation_mode: \"worktrees\"\n"
	if err := os.WriteFile(filepath.Join(wtRepo, constants.FileNomosYAML), []byte(cfg), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	mem.RecordShieldEvent(wtRepo, mem.ShieldCategoryAntiCheat, "AntiShimGate", "feature/SUB-1", "blocked stub")
	mem.RecordShieldEvent(wtRepo, mem.ShieldCategoryMnemeDeflection, "MnemeRecall", "feature/SUB-2", "substrate/cli")
	mem.RecordShieldEvent(wtRepo, mem.ShieldCategoryVerifiedCommit, "task-sync", "feature/SUB-2", "SUB-2")
	t.Chdir(wtRepo)

	cmd := NewStatusCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("nomos status failed: %v", err)
	}
	outStr := buf.String()
	for _, want := range []string{"Nomos Operational Status", "Shield Score", "1 shortcut(s) blocked", "1 verified commit(s)", "1 deflection(s)"} {
		if !strings.Contains(outStr, want) {
			t.Fatalf("expected %q in worktree status output, got:\n%s", want, outStr)
		}
	}

	r := CollectStatusReport()
	if r.Shield == nil || r.Shield.ShortcutsBlocked != 1 || r.Shield.BlockedLast30Days != 1 || r.Shield.MnemeDeflections != 1 || r.Shield.VerifiedCommits != 1 {
		t.Fatalf("unexpected worktree StatusReport.Shield: %+v", r.Shield)
	}
}

// @verifies TC-STATUS-BG-04
func TestStatusCmd_ShieldBadgeMarkdownSVGAndFlagValidation(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_MNEME_DB_PATH", filepath.Join(t.TempDir(), constants.FileMnemeDB))

	wtRepo := workspace.InitHermeticGitRepo(t)
	cfg := "project: badge-demo\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n    isolation_mode: \"worktrees\"\n"
	if err := os.WriteFile(filepath.Join(wtRepo, constants.FileNomosYAML), []byte(cfg), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	mem.RecordShieldEvent(wtRepo, mem.ShieldCategoryAntiCheat, "AntiShimGate", "feature/SUB-9", "stub")
	mem.RecordShieldEvent(wtRepo, mem.ShieldCategoryTrunkGuard, "BranchGuard", "main", "trunk")
	t.Chdir(wtRepo)

	mdCmd := NewStatusCmd()
	var mdBuf bytes.Buffer
	mdCmd.SetOut(&mdBuf)
	mdCmd.SetArgs([]string{"--badge"})
	if err := mdCmd.Execute(); err != nil {
		t.Fatalf("nomos status --badge failed: %v", err)
	}
	if !strings.Contains(mdBuf.String(), "Nomos_Shield-2%20shortcuts%20blocked") {
		t.Fatalf("TC-STATUS-BG-04: unexpected --badge output: %s", mdBuf.String())
	}

	svgCmd := NewStatusCmd()
	var svgBuf bytes.Buffer
	svgCmd.SetOut(&svgBuf)
	svgCmd.SetArgs([]string{"--badge-svg"})
	if err := svgCmd.Execute(); err != nil {
		t.Fatalf("nomos status --badge-svg failed: %v", err)
	}
	if !strings.Contains(svgBuf.String(), "<svg") || !strings.Contains(svgBuf.String(), "2 shortcuts blocked") {
		t.Fatalf("TC-STATUS-BG-04: unexpected --badge-svg output: %s", svgBuf.String())
	}

	badCmd := NewStatusCmd()
	badCmd.SetArgs([]string{"--json", "--badge"})
	if err := badCmd.Execute(); err == nil {
		t.Fatalf("TC-STATUS-BG-04: expected error when combining --json and --badge")
	}
}

// @verifies TC-SHADOW-03
func TestShadowModeStatus_Renders7DayBleedRateDigestAndGraduationAction(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_MNEME_DB_PATH", filepath.Join(t.TempDir(), constants.FileMnemeDB))

	repo := workspace.InitHermeticGitRepo(t)
	cfg := "project: shadow-status-demo\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n    isolation_mode: \"branch\"\n    shadow_mode: true\n"
	if err := os.WriteFile(filepath.Join(repo, constants.FileNomosYAML), []byte(cfg), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	mem.RecordShieldEvent(repo, mem.ShieldCategoryAntiCheat, "AntiShimGate", "main", "stub")
	mem.RecordShieldEvent(repo, mem.ShieldCategoryTrunkGuard, "ShadowBranchGuard", "main", "trunk edit")
	t.Chdir(repo)

	cmd := NewStatusCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("TC-SHADOW-03: nomos status failed: %v", err)
	}
	outStr := buf.String()
	for _, want := range []string{"Passive Shadow Audit", "7-Day Bleed Rate", "2 unblocked shortcut(s) leaked in 7d", "run 'nomos init' to enforce"} {
		if !strings.Contains(outStr, want) {
			t.Fatalf("TC-SHADOW-03: expected %q in shadow status output, got:\n%s", want, outStr)
		}
	}

	r := CollectStatusReport()
	if !r.ShadowMode || r.GraduationName != "Shadow Audit" || len(r.NextActions) == 0 || r.NextActions[0].Command != "nomos init" {
		t.Fatalf("TC-SHADOW-03: unexpected shadow StatusReport: %+v", r)
	}
}
