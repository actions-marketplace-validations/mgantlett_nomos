package cli

import (
	"encoding/json"
	"github.com/mgantlett/nomos/substrate/cli/inspectcmd"
	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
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
	got := inspectcmd.NormalizeAndScrubWalkthrough(dir, dir, readWalkthroughContent(wtFile))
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

	if err := taskcmd.RunTaskChoreWithPlane("Clamp negative item amounts in checkout", "substrate"); err != nil {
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
	if !strings.Contains(note.WalkthroughContent, inlineMsg) || note.DoDGatesPassed < verify.RegisteredGateCount() {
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

	squashed, err := taskcmd.SquashTaskBranchIfNeeded(taskcmd.TaskBranchSquashParams{
		RepoRoot: repo, WtPath: wt, TaskKey: "SUB-77",
		TaskRecord: &task.TaskRecord{Key: "SUB-77", Title: "fix(core): single commit"},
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

	squashed, err := taskcmd.SquashTaskBranchIfNeeded(taskcmd.TaskBranchSquashParams{
		RepoRoot: repo, WtPath: wt, TaskKey: "SUB-77",
		TaskRecord:     &task.TaskRecord{Key: "SUB-77", Title: "Add checkout clamp", TwinKey: "INT-10"},
		RawWalkthrough: "Squashed two commits into a single atomic checkout clamp release.",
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

	squashed, err := taskcmd.SquashTaskBranchIfNeeded(taskcmd.TaskBranchSquashParams{
		RepoRoot: repo, WtPath: wt, TaskKey: "SUB-77",
		TaskRecord:     &task.TaskRecord{Key: "SUB-77", Title: "fix(ui): seasonal theme polish"},
		RawWalkthrough: "Flattened feature branch with concurrent main merge into 1 linear commit.",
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
	if err := taskcmd.RunTaskChoreWithPlane("fix(checkout): clamp negative totals", "substrate"); err != nil {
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
	if err := taskcmd.RunTaskCommitCmd([]string{"SUB-1"}, &taskcmd.CommitCmdOptions{
		Dir: wtDir, Summary: "fix(checkout): clamp negative totals", AutoStage: true,
	}); err != nil {
		t.Fatalf("first task commit failed: %v", err)
	}
	pyImpl2 := "\"\"\"Checkout totals.\"\"\"\n\n\ndef total_cents(items: list[int]) -> int:\n    \"\"\"Sum strictly positive item cents.\"\"\"\n    return sum(v for v in items if v > 0)\n"
	writeRawFile(t, filepath.Join(wtDir, "substrate", "src", "checkout.py"), pyImpl2)
	if err := taskcmd.RunTaskCommitCmd([]string{"SUB-1"}, &taskcmd.CommitCmdOptions{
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

	gotFix := taskcmd.FormatCommitMessage("SUB-4035", buildAutoCommitOptions("", choreRec, "", "fix(outreach): update essays subtitle and clean fixture"))
	if !strings.HasPrefix(gotFix, "[SUB-4035] fix(outreach): update essays subtitle and clean fixture\n") {
		t.Fatalf("expected explicit inline fix(...) to override chore title, got:\n%s", gotFix)
	}
	gotKeyStripped := taskcmd.FormatCommitMessage("SUB-4035", buildAutoCommitOptions("", choreRec, "", "[SUB-4035] chore(outreach): clean legacy fixture"))
	if !strings.HasPrefix(gotKeyStripped, "[SUB-4035] chore(outreach): clean legacy fixture\n") {
		t.Fatalf("expected leading task key stripped from inline conventional prefix, got:\n%s", gotKeyStripped)
	}
	gotProse := taskcmd.FormatCommitMessage("SUB-4035", buildAutoCommitOptions("", choreRec, "", "Updated essays subtitle and cleaned 6 fixture entries."))
	if !strings.HasPrefix(gotProse, "[SUB-4035] chore: broaden essays subtitle and clean fixture lint\n") {
		t.Fatalf("expected plain inline prose on untwinned chore to fall back to chore subject from Title, got:\n%s", gotProse)
	}
	gotFile := taskcmd.FormatCommitMessage("SUB-4035", buildAutoCommitOptions("", choreRec, ".tmp/walkthrough-SUB-4035.md", "fix(outreach): ignored when -F file is used"))
	if !strings.HasPrefix(gotFile, "[SUB-4035] chore: broaden essays subtitle and clean fixture lint\n") {
		t.Fatalf("expected -F walkthrough file mode to ignore rawWalkthrough prefix and fall back to Title, got:\n%s", gotFile)
	}
}

func TestAutoCommitOptions_WalkthroughFileHydratesCleanProseWithoutDuplicateBullets(t *testing.T) {
	tmpDir := t.TempDir()
	walkPath := filepath.Join(tmpDir, "walkthrough-SUB-4167.md")
	rawWalkthrough := strings.Join([]string{
		"# Walkthrough: SUB-4167",
		"",
		"## Summary of Changes",
		"- Implemented first deliverable cleanly in claims package.",
		"- Implemented second deliverable cleanly in taskcmd package.",
		"",
		"## Verification",
		"- go test ./cli/... passed.",
	}, "\n")
	if err := os.WriteFile(walkPath, []byte(rawWalkthrough), 0o644); err != nil {
		t.Fatalf("write walkthrough: %v", err)
	}
	rec := &task.TaskRecord{
		Key:   "SUB-4167",
		Title: "feat(cli): implement fault-tolerant HandoffCapsule",
	}
	got := taskcmd.FormatCommitMessage("SUB-4167", buildAutoCommitOptions(tmpDir, rec, walkPath, rawWalkthrough))
	for _, forbidden := range []string{"# Walkthrough:", "## Summary of Changes", "## Verification"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("expected walkthrough markdown heading %q to be stripped from commit message, got:\n%s", forbidden, got)
		}
	}
	if strings.Count(got, "Implemented first deliverable cleanly in claims package.") != 1 {
		t.Fatalf("expected first summary bullet exactly once in commit body, got:\n%s", got)
	}
	if strings.Count(got, "Implemented second deliverable cleanly in taskcmd package.") != 1 {
		t.Fatalf("expected second summary bullet exactly once in commit body, got:\n%s", got)
	}
}

func seedLateTwinIntentRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	writeFile := func(rel, body string) {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	writeFile("nomos.yaml", "project: test\ndefault_branch: main\ngovernance:\n  quality_gates:\n    intent_source_roots:\n      - intent\n    contracts:\n      contracts:\n        enabled: true\n        spec_roots:\n          - intent/architecture/specs\n        strict_types: true\n        verify_obligations: true\n        fail_on_stale_obligations: true\n")
	writeFile("intent/architecture/specs/portal_spec.md", "## Contracts\n```go\ntype PortalRec struct {\n\tID string `json:\"id\"`\n}\n```\n| Vector ID | Desc | Out |\n| :--- | :--- | :--- |\n| `TC-PRT-01` | Verify | Pass |\n")
	writeFile("intent/architecture/specs/sibling_spec.md", "## Contracts\n| Vector ID | Desc | Out |\n| :--- | :--- | :--- |\n| `TC-SIB-99` | Pending sibling | Pass |\n")
	writeFile("substrate/src/portal/types.go", "package portal\ntype PortalRec struct {\n\tID string `json:\"id\"`\n}\n")
	writeFile("substrate/src/portal/types_test.go", "package portal\n// @verifies TC-PRT-01\nfunc TestPortal() {}\n")
	return repo
}

func TestCollectSyncSpecDigests_AutoSealsLateIntentWhenSubTwinDoneWithoutPoisoningSibling(t *testing.T) {
	repo := seedLateTwinIntentRepo(t)
	store := task.NewMemoryTaskStore()
	doneAt := "2026-11-29T08:08:51Z"
	if err := store.CreateTask(task.TaskRecord{Key: "SUB-4050", Plane: "substrate", Title: "Done twin", Status: task.StatusDone, CompletedAt: &doneAt}); err != nil {
		t.Fatalf("seed SUB-4050: %v", err)
	}
	if err := store.CreateTask(task.TaskRecord{Key: "SUB-4052", Plane: "substrate", Title: "Active twin", Status: task.StatusEdit}); err != nil {
		t.Fatalf("seed SUB-4052: %v", err)
	}

	touched := []string{"intent/architecture/specs/portal_spec.md"}
	// Late-arriving INT twin whose SUB-4050 is already DONE must auto-seal ONLY its touched spec, ignoring sibling_spec.md's pending TC-SIB-99.
	lateInt := &task.TaskRecord{Key: "INT-2399", TwinKey: "SUB-4050"}
	gotLate := collectSyncSpecDigests(repo, store, lateInt, touched)
	if len(gotLate) != 1 || gotLate["intent/architecture/specs/portal_spec.md"] == "" {
		t.Fatalf("expected late INT with DONE twin to auto-seal only portal_spec.md, got: %v", gotLate)
	}
	if _, leaked := gotLate["intent/architecture/specs/sibling_spec.md"]; leaked {
		t.Fatalf("expected unrelated sibling_spec.md to stay unsealed, got: %v", gotLate)
	}

	// Normal-order INT whose SUB-4052 is still EDIT must NOT auto-seal.
	activeInt := &task.TaskRecord{Key: "INT-2400", TwinKey: "SUB-4052"}
	if gotActive := collectSyncSpecDigests(repo, store, activeInt, touched); gotActive != nil {
		t.Fatalf("expected INT with active EDIT twin not to auto-seal, got: %v", gotActive)
	}

	// Late INT touching a spec with an unbound TC vector must fail closed (nil).
	unboundInt := &task.TaskRecord{Key: "INT-2401", TwinKey: "SUB-4050"}
	if gotUnbound := collectSyncSpecDigests(repo, store, unboundInt, []string{"intent/architecture/specs/sibling_spec.md"}); gotUnbound != nil {
		t.Fatalf("expected late INT with unbound TC vector to fail closed, got: %v", gotUnbound)
	}

	// Untwinned pure-docs INT touching a verified spec still auto-seals ONLY its touched spec.
	untwinned := &task.TaskRecord{Key: "INT-2402"}
	gotUntwinned := collectSyncSpecDigests(repo, store, untwinned, touched)
	if len(gotUntwinned) != 1 || gotUntwinned["intent/architecture/specs/portal_spec.md"] == "" {
		t.Fatalf("expected untwinned INT to auto-seal only portal_spec.md, got: %v", gotUntwinned)
	}
}

func TestPromoteUnblockedTasks_PromotesSatisfiedBlockedTasks(t *testing.T) {
	store := task.NewMemoryTaskStore()
	doneAt := "2026-12-15T18:00:00Z"
	seed := []task.TaskRecord{
		{Key: "INT-900", Plane: "intent", Title: "Done intent", Status: task.StatusDone, CompletedAt: &doneAt},
		{Key: "SUB-900", Plane: "substrate", Title: "Done dep", Status: task.StatusDone, CompletedAt: &doneAt},
		{Key: "SUB-901", Plane: "substrate", Title: "Unfinished dep", Status: task.StatusTodo},
		{Key: "SUB-902", Plane: "substrate", Title: "Ready after twin+dep done", Status: task.StatusBlocked, TwinKey: "INT-900", Dependencies: []string{"SUB-900"}},
		{Key: "SUB-903", Plane: "substrate", Title: "Still blocked by todo dep", Status: task.StatusBlocked, TwinKey: "INT-900", Dependencies: []string{"SUB-901"}},
	}
	for _, rec := range seed {
		if err := store.CreateTask(rec); err != nil {
			t.Fatalf("seed %s: %v", rec.Key, err)
		}
	}
	promoted, err := promoteUnblockedTasks(store)
	if err != nil {
		t.Fatalf("promoteUnblockedTasks: %v", err)
	}
	if len(promoted) != 1 || promoted[0] != "SUB-902" {
		t.Fatalf("expected only SUB-902 promoted, got %v", promoted)
	}
	if got, _ := store.GetTask("SUB-902"); got.Status != task.StatusReady {
		t.Fatalf("expected SUB-902 READY, got %s", got.Status)
	}
	if got, _ := store.GetTask("SUB-903"); got.Status != task.StatusBlocked {
		t.Fatalf("expected SUB-903 still BLOCKED, got %s", got.Status)
	}
}
