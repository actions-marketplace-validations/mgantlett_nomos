// @intent task_lifecycle_cli_spec.md
// @verifies TC-SYNC-027
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
)

func setupCoupledPairFixture(t *testing.T) (string, task.TaskStore, string, string) {
	t.Helper()
	t.Setenv(constants.EnvNomosHome, t.TempDir())
	t.Setenv("NOMOS_IN_TOOLCHAIN_GATE", "")
	t.Setenv(envDisableVerifyReceiptCache, "")

	repoDir := filepath.Join(t.TempDir(), "pair-fixture")
	seedZeroSourceBrownfieldRepo(t, repoDir)
	if err := executeInit(repoDir); err != nil {
		t.Fatalf("executeInit: %v", err)
	}
	t.Chdir(repoDir)

	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil {
		t.Fatalf("NewDefaultSQLiteTaskStore: %v", err)
	}
	t.Cleanup(func() {
		if cErr := store.Close(); cErr != nil {
			t.Logf("close store: %v", cErr)
		}
	})

	intKey := "INT-1"
	subKey := "SUB-1"
	if err := store.CreateTask(task.TaskRecord{Key: intKey, Plane: "intent", Title: "Add intent spec", TwinKey: subKey, Status: task.StatusEdit}); err != nil {
		t.Fatalf("CreateTask INT-1: %v", err)
	}
	if err := store.CreateTask(task.TaskRecord{Key: subKey, Plane: "substrate", Title: "Implement calc module", TwinKey: intKey, Status: task.StatusEdit}); err != nil {
		t.Fatalf("CreateTask SUB-1: %v", err)
	}
	if err := store.CreateTask(task.TaskRecord{Key: "SUB-2", Plane: "substrate", Title: "Unlinked task", Status: task.StatusEdit}); err != nil {
		t.Fatalf("CreateTask SUB-2: %v", err)
	}
	mgr, err := workspace.NewManager(repoDir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	intWT, err := mgr.CreateWorktree(intKey)
	if err != nil {
		t.Fatalf("CreateWorktree INT-1: %v", err)
	}
	subWT, err := mgr.CreateWorktree(subKey)
	if err != nil {
		t.Fatalf("CreateWorktree SUB-1: %v", err)
	}
	db, err := storage.OpenDB("")
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	defer func() {
		if cErr := db.Close(); cErr != nil {
			t.Logf("close db: %v", cErr)
		}
	}()
	for _, k := range []string{intKey, subKey} {
		if err := storage.SaveLease(db, "lease-"+k, k, "EDIT", 100, 0); err != nil {
			t.Fatalf("SaveLease(%s): %v", k, err)
		}
	}
	return repoDir, store, intWT, subWT
}

// @verifies TC-SYNC-027
func TestPairSync_RejectsInvalidPairsAndCrossPlaneLeaks(t *testing.T) {
	useCompiledNomosInPath(t)
	repoDir, _, intWT, _ := setupCoupledPairFixture(t)
	preHead := mustRunGit(t, repoDir, "rev-parse", "HEAD")

	badArgCmd := newTaskSyncCmd()
	badArgCmd.SetArgs([]string{"--pair", "INT-1", "-m", "missing second key"})
	if err := badArgCmd.Execute(); err == nil || !strings.Contains(err.Error(), "requires exactly 2 keys") {
		t.Fatalf("expected 2-key validation error, got: %v", err)
	}

	unlinkedCmd := newTaskSyncCmd()
	unlinkedCmd.SetArgs([]string{"--pair", "INT-1", "SUB-2", "-m", "unlinked pair"})
	if err := unlinkedCmd.Execute(); err == nil || !strings.Contains(err.Error(), "not bilaterally twinned") {
		t.Fatalf("expected non-twinned pair rejection, got: %v", err)
	}

	writeRawFile(t, filepath.Join(intWT, "substrate", "src", "leak.py"), "\"\"\"Illegal code edit inside INT worktree.\"\"\"\nVAL = 1\n")
	leakCmd := newTaskSyncCmd()
	leakCmd.SetArgs([]string{"--pair", "INT-1", "SUB-1", "-m", "cross plane leak"})
	if err := leakCmd.Execute(); err == nil || !strings.Contains(err.Error(), "PlaneSeparation") && !strings.Contains(strings.ToLower(err.Error()), "plane") {
		t.Fatalf("expected PlaneSeparation failure on INT cross-plane edit, got: %v", err)
	}
	if curHead := mustRunGit(t, repoDir, "rev-parse", "HEAD"); curHead != preHead {
		t.Fatalf("expected trunk HEAD unchanged (%s), got %s", preHead, curHead)
	}
}

// @verifies TC-SYNC-027
func TestPairSync_AtomicUnionSyncAndRollback(t *testing.T) {
	useCompiledNomosInPath(t)
	repoDir, store, intWT, subWT := setupCoupledPairFixture(t)
	preHead := mustRunGit(t, repoDir, "rev-parse", "HEAD")

	specDoc := "# Paired Feature Specification\n\n* **Total Price**: Total calculation clamps negative item cents.\n"
	writeRawFile(t, filepath.Join(intWT, "intent", "architecture", "specs", "paired_spec.md"), specDoc)
	pyImpl := "\"\"\"Checkout totals.\"\"\"\n\n\ndef total_cents(items: list[int]) -> int:\n    \"\"\"Sum non-negative item cents.\"\"\"\n    return sum(v for v in items if v > 0)\n"
	pyTest := "\"\"\"Tests for checkout totals.\"\"\"\nfrom substrate.src.checkout import total_cents\n\n\ndef test_total_cents_clamps_negatives() -> None:\n    \"\"\"Ignore negative adjustments.\"\"\"\n    assert total_cents([150, -25, 50]) == 200\n"
	writeRawFile(t, filepath.Join(subWT, "substrate", "src", "checkout.py"), pyImpl)
	writeRawFile(t, filepath.Join(subWT, "substrate", "src", "test_checkout.py"), pyTest)

	pairLandHookForTest = func(stage, _ string) error {
		if stage == "after_int_merge" {
			return fmt.Errorf("injected rollback failure")
		}
		return nil
	}
	t.Cleanup(func() { pairLandHookForTest = nil })

	failCmd := newTaskSyncCmd()
	failCmd.SetArgs([]string{"--pair", "INT-1", "SUB-1", "-m", "Coupled spec and implementation"})
	if err := failCmd.Execute(); err == nil || !strings.Contains(err.Error(), "injected rollback failure") {
		t.Fatalf("expected injected rollback error, got: %v", err)
	}
	if curHead := mustRunGit(t, repoDir, "rev-parse", "HEAD"); curHead != preHead {
		t.Fatalf("expected rollback to preMergeSHA %s, got %s", preHead, curHead)
	}

	pairLandHookForTest = nil
	okCmd := newTaskSyncCmd()
	okCmd.SetArgs([]string{"--pair", "SUB-1", "INT-1", "-m", "Coupled spec and implementation"})
	if err := okCmd.Execute(); err != nil {
		t.Fatalf("coupled pair sync failed: %v", err)
	}

	for _, wt := range []string{intWT, subWT} {
		if _, err := os.Stat(wt); !os.IsNotExist(err) {
			t.Fatalf("expected worktree %s pruned after pair sync", wt)
		}
	}
	for _, k := range []string{"INT-1", "SUB-1"} {
		rec, err := store.GetTask(k)
		if err != nil || rec.Status != task.StatusDone {
			t.Fatalf("expected task %s DONE, got rec=%+v err=%v", k, rec, err)
		}
	}
	subSHA := mustRunGit(t, repoDir, "rev-parse", "HEAD")
	intSHA := mustRunGit(t, repoDir, "rev-parse", "HEAD~1")
	for _, sha := range []string{intSHA, subSHA} {
		noteOut := mustRunGit(t, repoDir, "notes", "--ref", "refs/notes/nomos/releases", "show", sha)
		if !strings.Contains(noteOut, "sha256_receipt") {
			t.Fatalf("expected Git Note receipt on %s, got %q", sha, noteOut)
		}
	}
}
