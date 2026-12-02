// @intent nomos_hermetic_worktree_spec.md
// @verifies TC-WT-007
package handshake

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReconcileGhostWorktrees_PrunesEmptyAndPreservesNonEmpty(t *testing.T) {
	root := t.TempDir()
	wtRoot := filepath.Join(root, "worktrees")

	emptyGhost := filepath.Join(wtRoot, "nomos-SUB-901")
	hiddenGhost := filepath.Join(wtRoot, "nomos-SUB-902", ".DS_Store")
	dirtyGhost := filepath.Join(wtRoot, "nomos-SUB-903", "scratch.txt")
	validWT := filepath.Join(wtRoot, "nomos-SUB-904", ".git")

	for _, d := range []string{emptyGhost, filepath.Dir(hiddenGhost), filepath.Dir(dirtyGhost), filepath.Dir(validWT)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{hiddenGhost, dirtyGhost, validWT} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	remaining, pruned := ReconcileGhostWorktrees(root)
	if !reflect.DeepEqual(pruned, []string{"nomos-SUB-901", "nomos-SUB-902"}) {
		t.Fatalf("expected empty/hidden ghosts pruned, got %v", pruned)
	}
	if !reflect.DeepEqual(remaining, []string{"nomos-SUB-903"}) {
		t.Fatalf("expected non-empty ghost warned only, got %v", remaining)
	}
	if _, err := os.Stat(dirtyGhost); err != nil {
		t.Fatalf("expected non-empty ghost user file preserved: %v", err)
	}
	if _, err := os.Stat(validWT); err != nil {
		t.Fatalf("expected linked worktree with .git preserved: %v", err)
	}
}
