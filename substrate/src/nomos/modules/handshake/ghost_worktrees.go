// @intent nomos_hermetic_worktree_spec.md
package handshake

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ReconcileGhostWorktrees scans <primaryRoot>/worktrees/* for directories lacking a .git link,
// removing empty or hidden-only ghost directories and returning remaining non-empty ghosts for warning.
func ReconcileGhostWorktrees(primaryRoot string) ([]string, []string) {
	if strings.TrimSpace(primaryRoot) == "" {
		return nil, nil
	}
	wtRoot := filepath.Join(primaryRoot, "worktrees")
	entries, err := os.ReadDir(wtRoot)
	if err != nil {
		return nil, nil
	}
	var remaining, pruned []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		fullDir := filepath.Join(wtRoot, entry.Name())
		if _, gErr := os.Stat(filepath.Join(fullDir, ".git")); gErr == nil {
			continue
		}
		if isGhostDirEmptyOrHiddenOnly(fullDir) {
			if rmErr := os.RemoveAll(fullDir); rmErr == nil {
				pruned = append(pruned, entry.Name())
				continue
			}
		}
		remaining = append(remaining, entry.Name())
	}
	sort.Strings(remaining)
	sort.Strings(pruned)
	return remaining, pruned
}

func isGhostDirEmptyOrHiddenOnly(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), ".") {
			return false
		}
	}
	return true
}
