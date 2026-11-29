package cli

import (
	"encoding/json"
	"github.com/mgantlett/nomos/substrate/cli/commitmsg"
	"github.com/mgantlett/nomos/substrate/cli/diag"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadWalkthroughContentAndScrubPipeline(t *testing.T) {
	dir := t.TempDir()
	wtFile := filepath.Join(dir, "walkthrough.md")
	if err := os.WriteFile(wtFile, []byte("Updated file://"+filepath.ToSlash(dir)+"/README.md"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got := diag.NormalizeAndScrubWalkthrough(dir, dir, readWalkthroughContent(wtFile))
	if strings.Contains(got, "file://") || !strings.Contains(got, "README.md") {
		t.Fatalf("unexpected scrubbed walkthrough: %s", got)
	}
}

// @verifies TC-SYNC-025
func TestTaskSync_InlineMessageOneTurnChoreLifecycle(t *testing.T) {
	useCompiledNomosInPath(t)
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_IN_TOOLCHAIN_GATE", "")

	repoDir := filepath.Join(t.TempDir(), "aurora-microchore")
	seedZeroSourceBrownfieldRepo(t, repoDir)
	if err := executeInit(repoDir); err != nil {
		t.Fatalf("executeInit: %v", err)
	}

	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origDir); chErr != nil {
			t.Logf("restore dir: %v", chErr)
		}
	}()
	if err := os.Chdir(repoDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}

	if err := runTaskChoreWithPlane("Clamp negative item amounts in checkout", "substrate"); err != nil {
		t.Fatalf("runTaskChoreWithPlane: %v", err)
	}
	assertSyncRejectsConflictingFlags(t, repoDir)
	executeInlineFastSyncAndVerifyReceipt(t, repoDir)
}

func assertSyncRejectsConflictingFlags(t *testing.T, repoDir string) {
	t.Helper()
	walkFile := filepath.Join(repoDir, ".tmp", "conflict.md")
	writeRawFile(t, walkFile, "file summary")
	bothCmd := newTaskSyncCmd()
	bothCmd.SetArgs([]string{"SUB-1", "-F", walkFile, "-m", "inline summary"})
	if err := bothCmd.Execute(); err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("expected simultaneous -F and -m to fail closed, got: %v", err)
	}
}

func executeInlineFastSyncAndVerifyReceipt(t *testing.T, repoDir string) {
	t.Helper()
	wtDir := filepath.Join(repoDir, "worktrees", "aurora-microchore-SUB-1")
	pyImpl := "\"\"\"Checkout totals.\"\"\"\n\n\ndef total_cents(items: list[int]) -> int:\n    \"\"\"Sum non-negative item cents.\"\"\"\n    return sum(v for v in items if v > 0)\n"
	pyTest := "\"\"\"Tests for checkout totals.\"\"\"\nfrom substrate.src.checkout import total_cents\n\n\ndef test_total_cents_clamps_negatives() -> None:\n    \"\"\"Ignore negative adjustments.\"\"\"\n    assert total_cents([150, -25, 50]) == 200\n"
	writeRawFile(t, filepath.Join(wtDir, "substrate", "src", "checkout.py"), pyImpl)
	writeRawFile(t, filepath.Join(wtDir, "substrate", "src", "test_checkout.py"), pyTest)

	inlineMsg := "Clamp negative item amounts in total_cents and add regression test"
	syncCmd := newTaskSyncCmd()
	syncCmd.SetArgs([]string{"SUB-1", "-m", inlineMsg})
	if err := syncCmd.Execute(); err != nil {
		t.Fatalf("1-turn sync -m failed: %v", err)
	}

	if _, stErr := os.Stat(wtDir); !os.IsNotExist(stErr) {
		t.Fatalf("expected worktree %s pruned after 1-turn sync", wtDir)
	}
	noteRaw, nErr := workspace.SafeGitCommand(repoDir, "notes", "--ref", "refs/notes/nomos/releases", "show", "HEAD").Output()
	if nErr != nil {
		t.Fatalf("expected Git Note release receipt on main, got err=%v", nErr)
	}
	var note task.ReleaseNotePayload
	if uErr := json.Unmarshal(noteRaw, &note); uErr != nil {
		t.Fatalf("unmarshal release note: %v", uErr)
	}
	if !strings.Contains(note.WalkthroughContent, inlineMsg) || note.DoDGatesPassed < 42 {
		t.Fatalf("unexpected release receipt payload: %+v", note)
	}
}

func initGitRepoForSquashTest(t *testing.T) (string, string) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "squash-repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	runGitMust(t, repo, "init", "-b", "main")
	runGitMust(t, repo, "config", "user.name", "Test Agent")
	runGitMust(t, repo, "config", "user.email", "agent@example.com")
	writeRawFile(t, filepath.Join(repo, "README.md"), "# Seed\n")
	runGitMust(t, repo, "add", "-A")
	runGitMust(t, repo, "commit", "-m", "chore: genesis")
	wt := filepath.Join(repo, "worktrees", "squash-repo-SUB-77")
	runGitMust(t, repo, "worktree", "add", "-b", "feature/SUB-77", wt, "main")
	return repo, wt
}

func runGitMust(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := workspace.SafeGitCommand(dir, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestSquashTaskBranchIfNeeded_SingleCommitNoOp(t *testing.T) {
	repo, wt := initGitRepoForSquashTest(t)
	writeRawFile(t, filepath.Join(wt, "a.txt"), "one\n")
	runGitMust(t, wt, "add", "-A")
	runGitMust(t, wt, "commit", "-m", "[SUB-77] fix(core): single commit")
	before := runGitMust(t, wt, "rev-parse", "HEAD")

	squashed, err := squashTaskBranchIfNeeded(taskBranchSquashParams{
		repoRoot: repo, wtPath: wt, taskKey: "SUB-77",
		taskRecord: &task.TaskRecord{Key: "SUB-77", Title: "fix(core): single commit"},
	})
	if err != nil || squashed {
		t.Fatalf("expected single commit no-op, got squashed=%v err=%v", squashed, err)
	}
	if after := runGitMust(t, wt, "rev-parse", "HEAD"); after != before {
		t.Fatalf("expected HEAD unchanged (%s != %s)", after, before)
	}
}

func TestSquashTaskBranchIfNeeded_MultiCommitPreservesSubjectAndUnionsTwins(t *testing.T) {
	repo, wt := initGitRepoForSquashTest(t)
	writeRawFile(t, filepath.Join(wt, "substrate", "a.go"), "package a\n")
	runGitMust(t, wt, "add", "-A")
	runGitMust(t, wt, "commit", "-m", "[SUB-77] feat(core): add checkout clamp\n\nTask: SUB-77\nTwin: INT-10")
	writeRawFile(t, filepath.Join(wt, "substrate", "b.go"), "package a\n")
	runGitMust(t, wt, "add", "-A")
	runGitMust(t, wt, "commit", "-m", "[SUB-77] refactor(core): fix complexity\n\nTask: SUB-77\nTwin: INT-11")

	squashed, err := squashTaskBranchIfNeeded(taskBranchSquashParams{
		repoRoot: repo, wtPath: wt, taskKey: "SUB-77",
		taskRecord:     &task.TaskRecord{Key: "SUB-77", Title: "Add checkout clamp", TwinKey: "INT-10"},
		rawWalkthrough: "Squashed two commits into a single atomic checkout clamp release.",
	})
	if err != nil || !squashed {
		t.Fatalf("expected multi-commit squash, got squashed=%v err=%v", squashed, err)
	}
	if cnt := runGitMust(t, wt, "rev-list", "--count", "main..HEAD"); cnt != "1" {
		t.Fatalf("expected 1 squashed commit ahead of main, got %s", cnt)
	}
	msg := runGitMust(t, wt, "show", "-s", "--format=%B", "HEAD")
	for _, want := range []string{"[SUB-77] feat(core): add checkout clamp", "Task: SUB-77", "Twin: INT-10", "Twin: INT-11"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("squashed commit message missing %q:\n%s", want, msg)
		}
	}
}

func TestSquashTaskBranchIfNeeded_FlattensMergeCommitFromMain(t *testing.T) {
	repo, wt := initGitRepoForSquashTest(t)
	writeRawFile(t, filepath.Join(wt, "feat.txt"), "feature\n")
	runGitMust(t, wt, "add", "-A")
	runGitMust(t, wt, "commit", "-m", "[SUB-77] fix(ui): seasonal theme polish")

	writeRawFile(t, filepath.Join(repo, "trunk.txt"), "trunk\n")
	runGitMust(t, repo, "add", "-A")
	runGitMust(t, repo, "commit", "-m", "chore: concurrent trunk advance")
	runGitMust(t, wt, "merge", "--no-edit", "main")

	squashed, err := squashTaskBranchIfNeeded(taskBranchSquashParams{
		repoRoot: repo, wtPath: wt, taskKey: "SUB-77",
		taskRecord:     &task.TaskRecord{Key: "SUB-77", Title: "fix(ui): seasonal theme polish"},
		rawWalkthrough: "Flattened feature branch with concurrent main merge into 1 linear commit.",
	})
	if err != nil || !squashed {
		t.Fatalf("expected merge-containing branch squash, got squashed=%v err=%v", squashed, err)
	}
	if cnt := runGitMust(t, wt, "rev-list", "--count", "main..HEAD"); cnt != "1" {
		t.Fatalf("expected 1 linear commit ahead of main, got %s", cnt)
	}
	if merges := runGitMust(t, wt, "rev-list", "--merges", "--count", "main..HEAD"); merges != "0" {
		t.Fatalf("expected 0 merge commits after squash, got %s", merges)
	}
}

func TestTaskSync_MultiCommitBranchAutoSquashesTo100PctReceipts(t *testing.T) {
	useCompiledNomosInPath(t)
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_IN_TOOLCHAIN_GATE", "")
	repoDir := filepath.Join(t.TempDir(), "aurora-multisquash")
	seedZeroSourceBrownfieldRepo(t, repoDir)
	if err := executeInit(repoDir); err != nil {
		t.Fatalf("executeInit: %v", err)
	}
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origDir); chErr != nil {
			t.Logf("restore dir: %v", chErr)
		}
	}()
	if err := os.Chdir(repoDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if err := runTaskChoreWithPlane("fix(checkout): clamp negative totals", "substrate"); err != nil {
		t.Fatalf("runTaskChoreWithPlane: %v", err)
	}
	assertMultiCommitSyncSquashesAndAttestsAll(t, repoDir)
}

func assertMultiCommitSyncSquashesAndAttestsAll(t *testing.T, repoDir string) {
	t.Helper()
	preSyncHead := runGitMust(t, repoDir, "rev-parse", "main")
	wtDir := filepath.Join(repoDir, "worktrees", "aurora-multisquash-SUB-1")
	pyImpl := "\"\"\"Checkout totals.\"\"\"\n\n\ndef total_cents(items: list[int]) -> int:\n    \"\"\"Sum non-negative item cents.\"\"\"\n    return sum(v for v in items if v > 0)\n"
	pyTest := "\"\"\"Tests for checkout totals.\"\"\"\nfrom substrate.src.checkout import total_cents\n\n\ndef test_total_cents_clamps_negatives() -> None:\n    \"\"\"Ignore negative adjustments.\"\"\"\n    assert total_cents([150, -25, 50]) == 200\n"
	writeRawFile(t, filepath.Join(wtDir, "substrate", "src", "checkout.py"), pyImpl)
	writeRawFile(t, filepath.Join(wtDir, "substrate", "src", "test_checkout.py"), pyTest)
	if err := runTaskCommitCmd([]string{"SUB-1"}, &commitmsg.CommitCmdOptions{
		Dir: wtDir, Summary: "fix(checkout): clamp negative totals", AutoStage: true,
	}); err != nil {
		t.Fatalf("first task commit failed: %v", err)
	}
	pyImpl2 := "\"\"\"Checkout totals.\"\"\"\n\n\ndef total_cents(items: list[int]) -> int:\n    \"\"\"Sum strictly positive item cents.\"\"\"\n    return sum(v for v in items if v > 0)\n"
	writeRawFile(t, filepath.Join(wtDir, "substrate", "src", "checkout.py"), pyImpl2)
	if err := runTaskCommitCmd([]string{"SUB-1"}, &commitmsg.CommitCmdOptions{
		Dir: wtDir, Summary: "refactor(checkout): refine docstring clarity", AutoStage: true,
	}); err != nil {
		t.Fatalf("second task commit failed: %v", err)
	}

	syncCmd := newTaskSyncCmd()
	syncCmd.SetArgs([]string{"SUB-1", "-m", "Squash checkout clamp implementation and follow-up polish into 1 atomic receipt."})
	if err := syncCmd.Execute(); err != nil {
		t.Fatalf("multi-commit sync failed: %v", err)
	}
	if cnt := runGitMust(t, repoDir, "rev-list", "--count", preSyncHead+"..main"); cnt != "1" {
		t.Fatalf("expected exactly 1 commit landed on main, got %s", cnt)
	}
	noteRaw := runGitMust(t, repoDir, "notes", "--ref", "refs/notes/nomos/releases", "show", "main")
	if !strings.Contains(noteRaw, `"task_key":"SUB-1"`) {
		t.Fatalf("expected attested 2PC release note on squashed tip commit, got: %s", noteRaw)
	}
}

func TestAutoCommitOptions_HonorsExplicitConventionalInlineMessage(t *testing.T) {
	choreRec := &task.TaskRecord{
		Key:         "SUB-4035",
		Title:       "Broaden essays subtitle and clean fixture lint",
		Description: "Atomic 1-turn chore worktree",
	}

	gotFix := formatCommitMessage("SUB-4035", buildAutoCommitOptions("", choreRec, "", "fix(outreach): update essays subtitle and clean fixture"))
	if !strings.HasPrefix(gotFix, "[SUB-4035] fix(outreach): update essays subtitle and clean fixture\n") {
		t.Fatalf("expected explicit inline fix(...) to override chore title, got:\n%s", gotFix)
	}
	gotKeyStripped := formatCommitMessage("SUB-4035", buildAutoCommitOptions("", choreRec, "", "[SUB-4035] chore(outreach): clean legacy fixture"))
	if !strings.HasPrefix(gotKeyStripped, "[SUB-4035] chore(outreach): clean legacy fixture\n") {
		t.Fatalf("expected leading task key stripped from inline conventional prefix, got:\n%s", gotKeyStripped)
	}
	gotProse := formatCommitMessage("SUB-4035", buildAutoCommitOptions("", choreRec, "", "Updated essays subtitle and cleaned 6 fixture entries."))
	if !strings.HasPrefix(gotProse, "[SUB-4035] chore: broaden essays subtitle and clean fixture lint\n") {
		t.Fatalf("expected plain inline prose on untwinned chore to fall back to chore subject from Title, got:\n%s", gotProse)
	}
	gotFile := formatCommitMessage("SUB-4035", buildAutoCommitOptions("", choreRec, ".tmp/walkthrough-SUB-4035.md", "fix(outreach): ignored when -F file is used"))
	if !strings.HasPrefix(gotFile, "[SUB-4035] chore: broaden essays subtitle and clean fixture lint\n") {
		t.Fatalf("expected -F walkthrough file mode to ignore rawWalkthrough prefix and fall back to Title, got:\n%s", gotFile)
	}
}
