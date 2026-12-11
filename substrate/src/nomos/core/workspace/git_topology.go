// @intent nomos_hermetic_worktree_spec.md
// Package workspace provides workspace isolation, git hook management, and hermetic subprocess execution.
package workspace

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

// validateSafeDotGitTopology inspects enclosing .git entries to reject symlinks, bare traps, and escaping gitdir pointers.
func validateSafeDotGitTopology(startDir, subcmd string, args []string) (dotGitTopology, error) {
	curr := startDir
	if curr == "" {
		wd, err := os.Getwd()
		if err != nil {
			return dotGitTopology{}, nil
		}
		curr = wd
	}
	absStart, err := filepath.Abs(filepath.Clean(curr))
	if err != nil {
		return dotGitTopology{}, nil
	}
	for depth, dir := 0, absStart; depth < gitMaxParentWalkDepth; depth++ {
		dotPath := filepath.Join(dir, gitDirName)
		fi, statErr := os.Lstat(dotPath)
		if statErr == nil {
			return validateDotGitEntry(dir, dotPath, fi)
		}
		if !os.IsNotExist(statErr) {
			return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "unreadable .git metadata at %s: %v", dotPath, statErr)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if isCanonicalBareGitRepoDir(absStart, subcmd) {
		return dotGitTopology{found: true, repoRoot: absStart, commonGitDir: absStart}, nil
	}
	if !isBareBootstrapSubcmd(subcmd, args) && isPlantedBareRepoDir(absStart) {
		return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "hostile planted bare repository layout rejected at %s", absStart)
	}
	return dotGitTopology{}, nil
}

// isCanonicalBareGitRepoDir reports whether dir is a genuine bare Git repository with core.bare=true and no worktree override.
func isCanonicalBareGitRepoDir(dir, subcmd string) bool {
	if isWorktreeOnlyBareTrapSubcmd(subcmd) || !isPlantedBareRepoDir(dir) {
		return false
	}
	for _, sub := range []string{filepath.Join("objects", "pack"), filepath.Join("refs", "heads"), filepath.Join("refs", "tags")} {
		fi, err := os.Lstat(filepath.Join(dir, sub))
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return false
		}
	}
	return verifyNonEscapingConfigLink(dir) == nil && hasExplicitBareCoreConfig(dir)
}

// isWorktreeOnlyBareTrapSubcmd reports whether subcmd requires a working tree and is never valid on a bare repository.
func isWorktreeOnlyBareTrapSubcmd(subcmd string) bool {
	switch subcmd {
	case "status", "checkout", "switch", "restore", "add", "clean", "stash":
		return true
	default:
		return false
	}
}

// hasExplicitBareCoreConfig reports whether dir/config declares core.bare=true without any core.worktree override.
func hasExplicitBareCoreConfig(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, gitConfigFileName))
	if err != nil || len(raw) > 64*1024 {
		return false
	}
	inCore, sawBareTrue := false, false
	for _, rawLine := range joinContinuedConfigLines(string(raw)) {
		line := strings.TrimSpace(stripConfigComment(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			sec, sub, ok := parseGitConfigSectionHeader(line)
			inCore = ok && sec == "core" && sub == ""
			continue
		}
		if inCore && !applyCoreBareConfigEntry(line, &sawBareTrue) {
			return false
		}
	}
	return sawBareTrue
}

// applyCoreBareConfigEntry updates sawBareTrue for [core] entries and returns false if core.worktree is present.
func applyCoreBareConfigEntry(line string, sawBareTrue *bool) bool {
	k, v, ok := strings.Cut(line, "=")
	if !ok {
		return true
	}
	normKey := strings.ToLower(strings.TrimSpace(k))
	normVal := strings.ToLower(unquoteGitConfigValue(strings.TrimSpace(v)))
	if normKey == "worktree" {
		return false
	}
	if normKey == "bare" {
		*sawBareTrue = normVal == "true"
	}
	return true
}

// isPlantedBareRepoDir reports whether dir holds root HEAD and config files without a .git directory.
func isPlantedBareRepoDir(dir string) bool {
	headFi, hErr := os.Lstat(filepath.Join(dir, gitHeadFileName))
	cfgFi, cErr := os.Lstat(filepath.Join(dir, gitConfigFileName))
	return hErr == nil && cErr == nil && headFi.Mode().IsRegular() && cfgFi.Mode().IsRegular()
}

// validateDotGitEntry validates one discovered .git directory or gitdir pointer file.
func validateDotGitEntry(dir, dotPath string, fi os.FileInfo) (dotGitTopology, error) {
	if fi.Mode()&os.ModeSymlink != 0 {
		return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "hostile .git symlink rejected at %s", dotPath)
	}
	if fi.IsDir() {
		if err := verifyNonEscapingConfigLink(dotPath); err != nil {
			return dotGitTopology{}, err
		}
		return dotGitTopology{found: true, repoRoot: dir, commonGitDir: dotPath}, nil
	}
	if fi.Mode().IsRegular() && fi.Size() <= gitMaxPointerFileBytes {
		return validateGitDirPointerFile(dir, dotPath)
	}
	return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "unsupported .git entry at %s", dotPath)
}

// verifyNonEscapingConfigLink rejects .git/config symlinks pointing outside gitDir.
func verifyNonEscapingConfigLink(gitDir string) error {
	cfgPath := filepath.Join(gitDir, gitConfigFileName)
	fi, err := os.Lstat(cfgPath)
	if err != nil {
		return nil
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return types.NewNomosError(types.ErrCodeBoundary, "hostile symlinked git config rejected at %s", cfgPath)
	}
	return nil
}

// validateGitDirPointerFile parses a .git file and restricts gitdir targets to canonical worktree or submodule layouts.
func validateGitDirPointerFile(dir, dotPath string) (dotGitTopology, error) {
	raw, err := os.ReadFile(dotPath)
	if err != nil {
		return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "failed reading .git pointer %s: %v", dotPath, err)
	}
	line := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(strings.ToLower(line), gitDirPointerPrefix) {
		return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "invalid .git pointer file at %s", dotPath)
	}
	targetRaw := strings.TrimSpace(line[len(gitDirPointerPrefix):])
	if targetRaw == "" || strings.ContainsRune(targetRaw, 0) || strings.HasPrefix(targetRaw, "//") || strings.HasPrefix(targetRaw, `\\`) {
		return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "hostile UNC or malformed gitdir pointer at %s", dotPath)
	}
	target := targetRaw
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	target = filepath.Clean(target)
	return matchCanonicalGitDirTarget(dir, target)
}

// matchCanonicalGitDirTarget accepts only <repo>/.git/worktrees/<name> or ancestor <super>/.git/modules/<subpath>.
func matchCanonicalGitDirTarget(dir, target string) (dotGitTopology, error) {
	tFi, err := os.Lstat(target)
	if err != nil || tFi.Mode()&os.ModeSymlink != 0 || !tFi.IsDir() {
		return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "escaping or missing gitdir target rejected: %s", target)
	}
	if filepath.Base(filepath.Dir(target)) == "worktrees" && filepath.Base(filepath.Dir(filepath.Dir(target))) == gitDirName {
		commonGit := filepath.Dir(filepath.Dir(target))
		if cFi, cErr := os.Lstat(commonGit); cErr == nil && cFi.Mode()&os.ModeSymlink == 0 && cFi.IsDir() {
			if err := verifyNonEscapingConfigLink(commonGit); err != nil {
				return dotGitTopology{}, err
			}
			return dotGitTopology{found: true, repoRoot: filepath.Dir(commonGit), commonGitDir: commonGit, worktreeGitDir: target}, nil
		}
	}
	if topo, ok := matchSubmoduleGitDirTarget(dir, target); ok {
		return topo, nil
	}
	return dotGitTopology{}, types.NewNomosError(types.ErrCodeBoundary, "gitdir target escapes canonical worktree/module layout: %s", target)
}

// matchSubmoduleGitDirTarget validates canonical <super>/.git/modules/<name> targets inside an ancestor repository.
func matchSubmoduleGitDirTarget(dir, target string) (dotGitTopology, bool) {
	slash := filepath.ToSlash(target)
	idx := strings.Index(slash, "/.git/modules/")
	if idx <= 0 {
		return dotGitTopology{}, false
	}
	superRoot := filepath.FromSlash(slash[:idx])
	commonGit := filepath.Join(superRoot, gitDirName)
	cFi, err := os.Lstat(commonGit)
	if err != nil || cFi.Mode()&os.ModeSymlink != 0 || !cFi.IsDir() {
		return dotGitTopology{}, false
	}
	canonDir := canonicalPathOrClean(dir)
	canonSuper := canonicalPathOrClean(superRoot)
	if !strings.HasPrefix(canonDir, canonSuper+"/") {
		return dotGitTopology{}, false
	}
	if verifyNonEscapingConfigLink(target) != nil || verifyNonEscapingConfigLink(commonGit) != nil {
		return dotGitTopology{}, false
	}
	return dotGitTopology{found: true, repoRoot: superRoot, commonGitDir: commonGit, worktreeGitDir: target}, true
}

// canonicalPathOrClean resolves symlinks when available and normalizes path separators to slashes.
func canonicalPathOrClean(p string) string {
	cleaned := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return filepath.ToSlash(filepath.Clean(resolved))
	}
	return filepath.ToSlash(cleaned)
}
