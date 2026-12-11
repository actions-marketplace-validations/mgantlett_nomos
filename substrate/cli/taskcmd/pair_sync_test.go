// @intent task_lifecycle_cli_spec.md
// @verifies TC-SYNC-027
package taskcmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
)

func initPairUnitTestStore(t *testing.T) task.TaskStore {
	t.Helper()
	t.Setenv(constants.EnvNomosHome, t.TempDir())
	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil {
		t.Fatalf("NewDefaultSQLiteTaskStore: %v", err)
	}
	t.Cleanup(func() {
		if cErr := store.Close(); cErr != nil {
			t.Logf("close store: %v", cErr)
		}
	})
	return store
}

// @verifies TC-SYNC-027
func TestResolveCoupledTaskPair_ValidationAndOrdering(t *testing.T) {
	store := initPairUnitTestStore(t)
	if err := store.CreateTask(task.TaskRecord{Key: "INT-10", Plane: "intent", Title: "Spec update", TwinKey: "SUB-10", Status: task.StatusTodo}); err != nil {
		t.Fatalf("CreateTask INT-10: %v", err)
	}
	if err := store.CreateTask(task.TaskRecord{Key: "SUB-10", Plane: "substrate", Title: "Code update", TwinKey: "INT-10", Status: task.StatusTodo}); err != nil {
		t.Fatalf("CreateTask SUB-10: %v", err)
	}
	if err := store.CreateTask(task.TaskRecord{Key: "SUB-11", Plane: "substrate", Title: "Unlinked", TwinKey: "", Status: task.StatusTodo}); err != nil {
		t.Fatalf("CreateTask SUB-11: %v", err)
	}

	intRec, subRec, err := ResolveCoupledTaskPair(store, "SUB-10", "INT-10")
	if err != nil {
		t.Fatalf("expected reversed bilateral pair to succeed, got: %v", err)
	}
	if intRec.Key != "INT-10" || subRec.Key != "SUB-10" {
		t.Fatalf("unexpected resolved keys: int=%s sub=%s", intRec.Key, subRec.Key)
	}
	if _, _, err := ResolveCoupledTaskPair(store, "INT-10", "INT-10"); err == nil {
		t.Fatal("expected same-plane pair rejection")
	}
	if _, _, err := ResolveCoupledTaskPair(store, "INT-10", "SUB-11"); err == nil {
		t.Fatal("expected unlinked pair rejection")
	}
}

// @verifies TC-SYNC-027
func TestBuildCoupledUnionScratchWorktree_CombinesAndCleansConflict(t *testing.T) {
	repoDir := t.TempDir()
	runPairGit(t, repoDir, "init", "-b", constants.ValMain)
	runPairGit(t, repoDir, "config", "user.email", "test@nomos.local")
	runPairGit(t, repoDir, "config", "user.name", "Nomos Test")
	writePairFile(t, filepath.Join(repoDir, ".gitignore"), ".tmp/\nworktrees/\n")
	writePairFile(t, filepath.Join(repoDir, "intent", "spec.md"), "# Baseline\n")
	writePairFile(t, filepath.Join(repoDir, "substrate", "app.go"), "package app\n")
	runPairGit(t, repoDir, "add", "-A")
	runPairGit(t, repoDir, "commit", "-m", "chore: baseline")

	mgr, err := workspace.NewManager(repoDir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	intWT, err := mgr.CreateWorktree("INT-20")
	if err != nil {
		t.Fatalf("CreateWorktree INT-20: %v", err)
	}
	writePairFile(t, filepath.Join(intWT, "intent", "spec.md"), "# Updated Spec\n")
	runPairGit(t, intWT, "add", "-A")
	runPairGit(t, intWT, "commit", "--no-verify", "-m", "[INT-20] docs: update spec\n\nTask: INT-20\nTwin: SUB-20")

	subWT, err := mgr.CreateWorktree("SUB-20")
	if err != nil {
		t.Fatalf("CreateWorktree SUB-20: %v", err)
	}
	writePairFile(t, filepath.Join(subWT, "substrate", "app.go"), "package app\n\nconst Version = 2\n")
	runPairGit(t, subWT, "add", "-A")
	runPairGit(t, subWT, "commit", "--no-verify", "-m", "[SUB-20] feat: bump version\n\nTask: SUB-20\nTwin: INT-20")

	scratchPath, cleanup, err := BuildCoupledUnionScratchWorktree(repoDir, constants.ValMain, "feature/INT-20", "feature/SUB-20", "SUB-20")
	if err != nil {
		t.Fatalf("BuildCoupledUnionScratchWorktree: %v", err)
	}
	specRaw, err := os.ReadFile(filepath.Join(scratchPath, "intent", "spec.md"))
	if err != nil || !strings.Contains(string(specRaw), "Updated Spec") {
		t.Fatalf("expected intent spec update in union scratch, got err=%v content=%q", err, string(specRaw))
	}
	appRaw, err := os.ReadFile(filepath.Join(scratchPath, "substrate", "app.go"))
	if err != nil || !strings.Contains(string(appRaw), "Version = 2") {
		t.Fatalf("expected substrate change in union scratch, got err=%v content=%q", err, string(appRaw))
	}
	cleanup()
	if _, statErr := os.Stat(scratchPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected cleanup to remove %s", scratchPath)
	}
}

func runPairGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := workspace.RunSafeGit(dir, args...); err != nil {
		t.Fatalf("git %v in %s failed: %v (%s)", args, dir, err, string(out))
	}
}

func writePairFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
