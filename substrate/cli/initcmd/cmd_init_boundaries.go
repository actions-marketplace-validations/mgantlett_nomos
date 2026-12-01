// @intent task_lifecycle_cli_spec.md
package initcmd

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
)

func transientWorkspaceIgnorePatterns() []string {
	return []string{
		"/" + constants.DirNomosHome + "/",
		"/" + constants.DirTmp + "/",
		"/go.work",
		"/go.work.sum",
		"*.tmp",
		"*.bak",
		"*.orig",
		"*.swp",
	}
}

func canonicalBoundaryPatternsForMode(includeWorktrees bool) []string {
	var patterns []string
	if includeWorktrees {
		patterns = append(patterns, "/"+constants.DirWorktrees+"/")
	}
	patterns = append(patterns, "/.vscode/")
	return append(patterns, transientWorkspaceIgnorePatterns()...)
}

// ScaffoldNomosBoundaries applies default worktree-mode operational ignore boundaries.
func ScaffoldNomosBoundaries(dir string) error {
	return ScaffoldNomosBoundariesForMode(dir, true, false)
}

// ScaffoldNomosBoundariesForMode applies ignore boundaries parameterized by worktree creation and stealth mode (@intent task_lifecycle_cli_spec.md).
func ScaffoldNomosBoundariesForMode(dir string, includeWorktrees, localStealth bool) error {
	if localStealth {
		return nil
	}
	boundaries := canonicalBoundaryPatternsForMode(includeWorktrees)
	if err := appendMissingPatterns(filepath.Join(dir, ".gitignore"), "# Nomos Operational Boundaries", boundaries); err != nil {
		return err
	}
	if fi, err := os.Stat(filepath.Join(dir, constants.DirGit)); err == nil && fi.IsDir() {
		infoDir := filepath.Join(dir, constants.DirGit, "info")
		if os.MkdirAll(infoDir, 0755) == nil {
			if aErr := appendMissingPatterns(filepath.Join(infoDir, "exclude"), "# Nomos Operational Boundaries", boundaries); aErr != nil {
				return aErr
			}
		}
	}
	if !includeWorktrees {
		return nil
	}
	return EnsureIDEBoundarySettings(dir)
}

func hasIgnorePattern(existingContent, pattern string) bool {
	trimmedAnchor := strings.TrimPrefix(pattern, "/")
	for _, rawLine := range strings.Split(existingContent, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == pattern || (trimmedAnchor != "" && line == trimmedAnchor) {
			return true
		}
	}
	return false
}

func appendMissingPatterns(filePath, header string, patterns []string) error {
	existingBytes, err := os.ReadFile(filePath)
	existingContent := ""
	if err == nil {
		existingContent = string(existingBytes)
	}
	var toAdd []string
	for _, p := range patterns {
		if !hasIgnorePattern(existingContent, p) {
			toAdd = append(toAdd, p)
		}
	}
	if len(toAdd) == 0 {
		return nil
	}
	prefix := ""
	if len(existingContent) > 0 && !strings.HasSuffix(existingContent, "\n") {
		prefix = "\n"
	}
	payload := prefix + "\n" + header + "\n" + strings.Join(toAdd, "\n") + "\n"
	f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer func() {
		if cErr := f.Close(); cErr != nil {
			// non-fatal close
		}
	}()
	_, err = f.WriteString(payload)
	return err
}
