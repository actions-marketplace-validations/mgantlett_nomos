package session

import (
	"os"
	"path/filepath"
	"testing"
)

// @verifies TC-SES-10
func TestSaveAndReadSessionName_NomosOwnedZeroVendorWrites(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	tempBrain := t.TempDir()
	sessID := "f9745978-78c4-4ffa-a21a-0375b0ae9998"
	sessDir := filepath.Join(tempBrain, sessID)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("failed to create temp sess dir: %v", err)
	}

	if name := readSessionCustomName(sessDir); name != "" {
		t.Fatalf("expected empty initial name, got %q", name)
	}

	meta, err := SaveSessionName(tempBrain, sessID, "Cache Layer Refactor")
	if err != nil {
		t.Fatalf("SaveSessionName failed: %v", err)
	}
	if meta.Name != "Cache Layer Refactor" || meta.ID != sessID {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	if _, statErr := os.Stat(filepath.Join(sessDir, SessionMetaFileName)); !os.IsNotExist(statErr) {
		t.Fatalf("expected zero writes inside vendor brain directory, found %s", SessionMetaFileName)
	}
	if got := readSessionCustomName(sessDir); got != "Cache Layer Refactor" {
		t.Fatalf("expected readSessionCustomName %q, got %q", "Cache Layer Refactor", got)
	}

	pinned := true
	taskKey := "SUB-4180"
	patched, pErr := SaveSessionMetadata(tempBrain, sessID[:8], SessionMetadataPatch{Pinned: &pinned, TaskKey: &taskKey})
	if pErr != nil {
		t.Fatalf("SaveSessionMetadata prefix patch failed: %v", pErr)
	}
	if !patched.Pinned || patched.TaskKey != "SUB-4180" || patched.Name != "Cache Layer Refactor" {
		t.Fatalf("unexpected patched metadata: %+v", patched)
	}
}
