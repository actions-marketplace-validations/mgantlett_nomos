package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/intentlint"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func initLatchTestRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Nomos Test"},
		{"config", "user.email", "test@sophialabs.ca"},
	} {
		if out, err := workspace.SafeGitCommand(repo, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	writeLatchTestFile(t, filepath.Join(repo, "substrate", "cli", "cmd_demo.go"), "package cli\n")
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "[INT-42] docs(specs): seed demo baseline\n\nSeed baseline.\n\n___\n\nTask: INT-42"}} {
		if out, err := workspace.SafeGitCommand(repo, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	return repo
}

func runLatchGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := workspace.SafeGitCommand(dir, args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, string(out))
	}
}

func writeLatchTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// TestTC_CMT_010_PolyglotWebSurfaceAndIntraDirSplit verifies TS/Svelte surface enforcement and intra-directory split cancellation.
// @verifies TC-CMT-010
func TestTC_CMT_010_PolyglotWebSurfaceAndIntraDirSplit(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	repo := initLatchTestRepo(t)
	tsA := filepath.Join(repo, "ui", "src", "lib", "triage.ts")
	writeLatchTestFile(t, tsA, "export function existingHelper(): boolean { return true; }\n")
	runLatchGit(t, repo, "add", "-A")
	runLatchGit(t, repo, "commit", "-m", "[INT-42] feat(ui): seed web baseline\n\nSeed baseline.\n\n___\n\nTask: INT-42")
	runLatchGit(t, repo, "checkout", "-b", "feature/SUB-910")

	// Intra-directory TS split cancels balanced exports cleanly.
	tsB := filepath.Join(repo, "ui", "src", "lib", "triageSplit.ts")
	writeLatchTestFile(t, tsA, "function internalOnly(): void {}\n")
	writeLatchTestFile(t, tsB, "export function existingHelper(): boolean { return true; }\n")
	if delta := intentlint.InspectWorktreeNormativeSurface(repo); delta.HasChanges() {
		t.Fatalf("expected intra-directory TS split to cancel out, got %+v", delta)
	}

	// Net-new Svelte component and TS export require Twin: INT-<N>.
	svPath := filepath.Join(repo, "ui", "src", "lib", "GovernorBanner.svelte")
	writeLatchTestFile(t, svPath, "<div>Governor</div>\n")
	writeLatchTestFile(t, tsB, "export function existingHelper(): boolean { return true; }\nexport const NEW_SCOPE = 'core';\n")
	fixMsg := "[SUB-910] fix(ui): add banner and scope constant\n\nAdd UI banner.\n\n___\n\nTask: SUB-910"
	v := intentlint.ValidateWorktreeIntentTwin(repo, fixMsg, config.IntentTwinModeFeat)
	if !strings.Contains(v, "svelte_component:ui/src/lib:GovernorBanner") || !strings.Contains(v, "export_ts:ui/src/lib.NEW_SCOPE") {
		t.Fatalf("expected untwinned TS/Svelte expansion rejected, got: %s", v)
	}
}

// TestTC_CMT_010_StickyAntiEvasionLatchAndVerifyPreflight verifies verify preflight warnings and post-rejection export-hiding blocks.
// @verifies TC-CMT-010
func TestTC_CMT_010_StickyAntiEvasionLatchAndVerifyPreflight(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	repo := initLatchTestRepo(t)
	writeLatchTestFile(t, filepath.Join(repo, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    intent_twin_mode: feat\n")
	goFile := filepath.Join(repo, "substrate", "mem", "classifiers.go")
	writeLatchTestFile(t, goFile, "package mem\n\nfunc baseCheck() bool { return true }\n")
	runLatchGit(t, repo, "add", "-A")
	runLatchGit(t, repo, "commit", "-m", "[INT-42] feat(mem): seed baseline\n\nSeed baseline.\n\n___\n\nTask: INT-42")
	runLatchGit(t, repo, "checkout", "-b", "feature/SUB-911")

	// 1. CommitSchemaGate fails closed during uncommitted nomos verify and arms sticky latch immediately.
	writeLatchTestFile(t, goFile, "package mem\n\nfunc IsBuiltInGate() bool { return true }\n")
	gateRes, gErr := (&CommitSchemaGate{}).Evaluate(&vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo, TaskID: "SUB-911"})
	if gErr != nil || gateRes == nil || gateRes.Passed || !strings.Contains(gateRes.Message, "IsBuiltInGate") || !strings.Contains(gateRes.Remedy, "--twin-of SUB-911") {
		t.Fatalf("expected CommitSchemaGate to fail closed on uncommitted surface delta, got res=%+v err=%v", gateRes, gErr)
	}

	// 2. Lowercasing IsBuiltInGate -> isBuiltInGate right after nomos verify STILL fails closed via armed latch!
	writeLatchTestFile(t, goFile, "package mem\n\nfunc isBuiltInGate() bool { return true }\n")
	evadeRes, evErr := (&CommitSchemaGate{}).Evaluate(&vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo, TaskID: "SUB-911"})
	if evErr != nil || evadeRes == nil || evadeRes.Passed || !strings.Contains(evadeRes.Message, "previously triggered normative surface expansion") {
		t.Fatalf("expected CommitSchemaGate to block post-verify symbol hiding, got %+v", evadeRes)
	}
	fixMsg := "[SUB-911] fix(mem): add gate classifier\n\nAdd classifier.\n\n___\n\nTask: SUB-911"
	vEvade := intentlint.ValidateWorktreeIntentTwin(repo, fixMsg, config.IntentTwinModeFeat)
	if !strings.Contains(vEvade, "previously triggered normative surface expansion") {
		t.Fatalf("expected sticky anti-evasion latch to block symbol hiding on commit, got: %s", vEvade)
	}

	// 3. Binding a valid ledger twin passes CommitSchemaGate, and supplying Twin: INT-42 clears the latch.
	bindLedgerPairForTest(t, "INT-90", "SUB-911")
	afterBindRes, bErr := (&CommitSchemaGate{}).Evaluate(&vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo, TaskID: "SUB-911"})
	if bErr != nil || afterBindRes == nil || !afterBindRes.Passed {
		t.Fatalf("expected CommitSchemaGate to pass after ledger BindTwin, got res=%+v err=%v", afterBindRes, bErr)
	}
	if vPass := intentlint.ValidateWorktreeIntentTwin(repo, fixMsg+"\nTwin: INT-42", config.IntentTwinModeFeat); vPass != "" {
		t.Fatalf("expected valid Twin: INT-42 to pass and clear latch, got: %s", vPass)
	}
	if _, statErr := os.Stat(intentlint.TwinLatchFilePath(repo, "SUB-911")); !os.IsNotExist(statErr) {
		t.Fatalf("expected latch file cleared after valid Twin commit, statErr=%v", statErr)
	}
}

// TestTC_CMT_011_GoConstAndSQLMutationFailClosedAndSplitCancel verifies private const/SQL surface checks and split cancellation.
// @verifies TC-CMT-011
func TestTC_CMT_011_GoConstAndSQLMutationFailClosedAndSplitCancel(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	repo := initLatchTestRepo(t)
	writeLatchTestFile(t, filepath.Join(repo, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    intent_twin_mode: feat\n")
	fileA := filepath.Join(repo, "substrate", "mem", "hygiene_a.go")
	fileB := filepath.Join(repo, "substrate", "mem", "hygiene_b.go")
	writeLatchTestFile(t, fileA, "package mem\nconst testTTLHours = 72\nfunc runSQL() string { return \"UPDATE memories SET status = 'tombstoned'\" }\n")
	writeLatchTestFile(t, fileB, "package mem\n")
	runLatchGit(t, repo, "add", "-A")
	runLatchGit(t, repo, "commit", "-m", "[INT-42] feat(mem): seed const and sql\n\nSeed baseline.\n\n___\n\nTask: INT-42")
	runLatchGit(t, repo, "checkout", "-b", "feature/SUB-912")

	// Intra-package split of private const and SQL string cancels out cleanly.
	writeLatchTestFile(t, fileA, "package mem\n")
	writeLatchTestFile(t, fileB, "package mem\nconst testTTLHours = 72\nfunc runSQL() string { return \"UPDATE memories SET status = 'tombstoned'\" }\n")
	if res, err := (&CommitSchemaGate{}).Evaluate(&vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo, TaskID: "SUB-912"}); err != nil || !res.Passed {
		t.Fatalf("expected intra-package const/SQL split to pass untwinned, got res=%+v err=%v", res, err)
	}

	// Changing unexported TTL const or adding new SQL UPDATE fails CommitSchemaGate closed on Turn 1!
	writeLatchTestFile(t, fileB, "package mem\nconst testTTLHours = 24\nfunc runSQL() string { return \"UPDATE memories SET status = 'superseded'\" }\n")
	resFail, fErr := (&CommitSchemaGate{}).Evaluate(&vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo, TaskID: "SUB-912"})
	if fErr != nil || resFail == nil || resFail.Passed || !strings.Contains(resFail.Message, "gov_const:") || !strings.Contains(resFail.Message, "sql_dml:") {
		t.Fatalf("expected Turn-1 private const + SQL DML mutation to fail CommitSchemaGate closed, got res=%+v err=%v", resFail, fErr)
	}
}

// bindLedgerPairForTest creates and links an INT and SUB task pair in the temporary SQLite ledger.
func bindLedgerPairForTest(t *testing.T, intKey, subKey string) {
	t.Helper()
	db, err := storage.OpenDB(config.ResolveGlobalDBPath())
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	defer func() {
		if cErr := db.Close(); cErr != nil {
			t.Errorf("Close: %v", cErr)
		}
	}()
	store := task.NewSQLiteTaskStore(db)
	desc := "## Scope & Context\nUpdate intent/architecture/specs/nomos_hermetic_worktree_spec.md.\n\n## Acceptance Criteria\n- [ ] Update spec\n\n## Verification\n- nomos verify"
	for _, rec := range []task.TaskRecord{
		{Key: intKey, Title: "Author intent specification", Description: desc, Plane: "intent", SchemaType: task.SchemaIntent, Tier: task.Tier1, Status: task.StatusInProgress, Priority: 50, Burden: 1},
		{Key: subKey, Title: "Implement substrate gate", Description: desc, Plane: "substrate", SchemaType: task.SchemaSubstrate, Tier: task.Tier1, Status: task.StatusInProgress, Priority: 50, Burden: 1},
	} {
		if cErr := store.CreateTask(rec); cErr != nil {
			t.Fatalf("CreateTask %s: %v", rec.Key, cErr)
		}
	}
	if bErr := store.BindTwin(intKey, subKey); bErr != nil {
		t.Fatalf("BindTwin: %v", bErr)
	}
}

// TestTC_CMT_012_PreLatchPreviewWarningAllowsMidEditUnexport verifies non-latching PostToolUse surface radar previews.
// @verifies TC-CMT-012
func TestTC_CMT_012_PreLatchPreviewWarningAllowsMidEditUnexport(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	repo := initLatchTestRepo(t)
	writeLatchTestFile(t, filepath.Join(repo, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    intent_twin_mode: feat\n")
	goFile := filepath.Join(repo, "substrate", "mem", "draft.go")
	writeLatchTestFile(t, goFile, "package mem\n\nfunc seedOnly() bool { return true }\n")
	runLatchGit(t, repo, "add", "-A")
	runLatchGit(t, repo, "commit", "-m", "[INT-42] feat(mem): seed draft\n\nSeed baseline.\n\n___\n\nTask: INT-42")
	runLatchGit(t, repo, "checkout", "-b", "feature/SUB-913")

	writeLatchTestFile(t, goFile, "package mem\n\nfunc IsDraftExport() bool { return true }\n")
	warn := intentlint.PreviewWorktreeTwinSurfaceWarning(repo, "SUB-913")
	if !strings.Contains(warn, "[Nomos Contract Radar]") || !strings.Contains(warn, "IsDraftExport") || !strings.Contains(warn, "--twin-of SUB-913") {
		t.Fatalf("expected non-latching Contract Radar warning with --twin-of SUB-913, got: %s", warn)
	}
	if _, statErr := os.Stat(intentlint.TwinLatchFilePath(repo, "SUB-913")); !os.IsNotExist(statErr) {
		t.Fatalf("expected PreviewWorktreeTwinSurfaceWarning not to create latch file, statErr=%v", statErr)
	}

	// Unexporting during EDIT (before verify/commit) passes CommitSchemaGate cleanly without false anti-evasion latch.
	writeLatchTestFile(t, goFile, "package mem\n\nfunc isDraftExport() bool { return true }\n")
	res, err := (&CommitSchemaGate{}).Evaluate(&vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo, TaskID: "SUB-913"})
	if err != nil || res == nil || !res.Passed {
		t.Fatalf("expected mid-edit unexport before verify/commit to pass CommitSchemaGate, got res=%+v err=%v", res, err)
	}
}
