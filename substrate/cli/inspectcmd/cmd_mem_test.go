package inspectcmd_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/inspectcmd"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
)

func TestMemSaveAndRecallJSON(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mneme_cli.db")
	t.Setenv("NOMOS_MNEME_DB_PATH", dbPath)

	store, err := mem.NewStore(dbPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	active := &mem.Memory{RepoID: "nomos", Kind: mem.KindDecision, Topic: "Boundary", Content: "Validate worktree paths before writes."}
	if err := store.Save(active); err != nil {
		t.Fatalf("Save active: %v", err)
	}
	deadEnd := &mem.Memory{RepoID: "nomos", Kind: mem.KindDeadEnd, Topic: "Boundary", Content: "Relative symlink checks miss parent escapes."}
	if err := store.Save(deadEnd); err != nil {
		t.Fatalf("Save deadEnd: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	cmd := inspectcmd.NewMemCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"recall", "worktree paths", "-p", "nomos"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("mem recall failed: %v", err)
	}
}

// @verifies TC-MEM-23
func TestMemRecallRendersCreationDateAndStaleReferenceGuardrail(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	repo := filepath.Join(t.TempDir(), "demo-repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "pkg", "auth"), 0755); err != nil {
		t.Fatalf("mkdir pkg/auth: %v", err)
	}

	store, err := mem.NewStore("")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	rec := &mem.Memory{
		RepoID:    "demo-repo",
		Kind:      mem.KindReflection,
		Topic:     "Auth",
		Content:   "Always inspect pkg/auth/removed.go before changing token flags.",
		CreatedAt: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC),
	}
	if sErr := store.Save(rec); sErr != nil {
		t.Fatalf("Save: %v", sErr)
	}
	if cErr := store.Close(); cErr != nil {
		t.Fatalf("Close: %v", cErr)
	}

	t.Chdir(repo)
	cmd := inspectcmd.NewMemCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"recall", "token flags"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("mem recall failed: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"2026-11-01", "stale_reference", "pkg/auth/removed.go"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected recall output to contain %q, got:\n%s", want, out)
		}
	}
}
