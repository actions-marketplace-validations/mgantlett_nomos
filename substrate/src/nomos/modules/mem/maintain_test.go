package mem

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStore_SaveIdempotentDeduplicationAndMaintain(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "mneme_maint.db")
	store, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	// 1. Write-time idempotent deduplication on identical (repo_id, kind, normalized content)
	first := &Memory{RepoID: "nomos", Kind: KindReflection, Topic: "Hygiene", Content: "Always checkpoint SQLite WAL on sync."}
	second := &Memory{RepoID: "nomos", Kind: KindReflection, Topic: "Hygiene", Content: "  always checkpoint   sqlite wal on sync. "}
	if err := store.Save(first); err != nil {
		t.Fatalf("save first: %v", err)
	}
	if err := store.Save(second); err != nil {
		t.Fatalf("save second: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("expected second save to reuse canonical ID %d, got %d", first.ID, second.ID)
	}
	got, err := store.Get(first.ID)
	if err != nil || got.AccessCount != 1 {
		t.Fatalf("expected access_count reinforced to 1, got %+v (err=%v)", got, err)
	}

	// 2. Expired superseded record (>30d old) purged by Maintain()
	oldSuperseded := &Memory{
		RepoID:    "nomos",
		Kind:      KindPitfall,
		Topic:     "OldTrap",
		Content:   "Obsolete superseded pitfall from 45 days ago",
		CreatedAt: time.Now().UTC().Add(-45 * 24 * time.Hour),
		Status:    StatusSuperseded,
	}
	if err := store.Save(oldSuperseded); err != nil {
		t.Fatalf("save oldSuperseded: %v", err)
	}

	rep, err := store.Maintain(MaintainOptions{InactiveRetentionDays: 30})
	if err != nil {
		t.Fatalf("Maintain failed: %v", err)
	}
	if rep.InactivePurged != 1 || !rep.WALCheckpointed {
		t.Fatalf("expected 1 inactive purged and WAL checkpointed, got %+v", rep)
	}
}

func TestSweepAndRemoveTaskTrapBuffers(t *testing.T) {
	repoDir := t.TempDir()
	if err := RecordGateTrap(repoDir, "SUB-9", []string{"substrate/a.go"}, []GateTrapEntry{{GateName: "TDD", Message: "missing test"}}); err != nil {
		t.Fatalf("RecordGateTrap SUB-9: %v", err)
	}
	if err := RecordGateTrap(repoDir, "SUB-10", []string{"substrate/b.go"}, []GateTrapEntry{{GateName: "TDD", Message: "missing test"}}); err != nil {
		t.Fatalf("RecordGateTrap SUB-10: %v", err)
	}

	RemoveTaskTrapBuffer(repoDir, "SUB-9")
	if _, err := os.Stat(trapBufferPath(repoDir, "SUB-9")); !os.IsNotExist(err) {
		t.Fatalf("expected SUB-9 trap buffer removed")
	}

	oldTime := time.Now().Add(-10 * 24 * time.Hour)
	_ = os.Chtimes(trapBufferPath(repoDir, "SUB-10"), oldTime, oldTime)
	if swept := SweepStaleTrapBuffers(repoDir, 7*24*time.Hour); swept != 1 {
		t.Fatalf("expected 1 stale trap buffer swept, got %d", swept)
	}
}

// TestStore_MaintainPrunesStalePathMemories verifies open-core Mneme dead-path axiom auto-pruning (@verifies TC-MEM-24).
func TestStore_MaintainPrunesStalePathMemories(t *testing.T) {
	repoDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repoDir, "substrate/cli"), 0755); err != nil {
		t.Fatalf("mkdir substrate/cli: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "substrate/cli/live.go"), []byte("package cli\n"), 0644); err != nil {
		t.Fatalf("write live.go: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "mneme_stale.db")
	store, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	repoID := filepath.Base(repoDir)
	dead := &Memory{RepoID: repoID, Kind: KindAxiom, Topic: "Deleted", Content: "Always maintain substrate/cli/deleted_mode.go carefully."}
	live := &Memory{RepoID: repoID, Kind: KindAxiom, Topic: "Live", Content: "Keep substrate/cli/live.go clean and deterministic."}
	plain := &Memory{RepoID: repoID, Kind: KindAxiom, Topic: "General", Content: "Never skip unit tests."}
	for _, rec := range []*Memory{dead, live, plain} {
		if err := store.Save(rec); err != nil {
			t.Fatalf("Save %s: %v", rec.Topic, err)
		}
	}

	rep, err := store.Maintain(MaintainOptions{RepoRoot: repoDir})
	if err != nil {
		t.Fatalf("Maintain: %v", err)
	}
	if rep.StaleAxiomsPruned != 1 {
		t.Fatalf("expected StaleAxiomsPruned=1, got %+v", rep)
	}
	gotDead, err := store.Get(dead.ID)
	if err != nil || gotDead.Status != StatusTombstoned {
		t.Fatalf("expected dead-path axiom tombstoned, got %+v (err=%v)", gotDead, err)
	}
	gotLive, err := store.Get(live.ID)
	if err != nil || gotLive.Status != StatusActive {
		t.Fatalf("expected live-path axiom active, got %+v (err=%v)", gotLive, err)
	}
	gotPlain, err := store.Get(plain.ID)
	if err != nil || gotPlain.Status != StatusActive {
		t.Fatalf("expected pathless axiom active, got %+v (err=%v)", gotPlain, err)
	}
}
