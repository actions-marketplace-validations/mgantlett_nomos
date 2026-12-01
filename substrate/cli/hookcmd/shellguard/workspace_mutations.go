// @intent nomos_hermetic_worktree_spec.md
package shellguard

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	maxShellDigestBytes  = 512 * 1024
	maxFallbackWalkDepth = 2
)

var (
	shellExtraSkippedDirs = map[string]bool{
		constants.DirNomosHome: true, ".claude": true, ".evaluation_tests": true,
	}
	shellSkippedRelFiles = map[string]bool{
		constants.FileNomosYAML: true, constants.FileNomosBaselineJSON: true,
		"AGENTS.md": true, "CLAUDE.md": true,
	}
)

// ComputeFileContentDigest returns "<size>:<sha256_8>" for regular files up to 512 KiB.
func ComputeFileContentDigest(absPath string) string {
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() || info.Size() > maxShellDigestBytes {
		return ""
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%d:%s", len(raw), hex.EncodeToString(sum[:4]))
}

// ListWorkspaceDirtyCandidateFiles returns modified/untracked relative paths via Git porcelain or shallow walk fallback.
func ListWorkspaceDirtyCandidateFiles(wsRoot string) []string {
	if _, err := os.Stat(filepath.Join(wsRoot, constants.DirGit)); err == nil {
		return ListGitDirtySourceFiles(wsRoot)
	}
	return listShallowWorkspaceFiles(wsRoot)
}

// ListGitDirtySourceFiles enumerates non-deleted dirty or untracked workspace files from git status --porcelain.
func ListGitDirtySourceFiles(wsRoot string) []string {
	out, err := workspace.SafeGitCommand(wsRoot, "status", "--porcelain", "-uall").Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		if rel := ParsePorcelainRelPath(line); rel != "" && !isSkippedShellRelPath(rel) {
			files = append(files, rel)
		}
	}
	sort.Strings(files)
	return files
}

// ParsePorcelainRelPath extracts the slash-normalized target path from a git status --porcelain line, skipping deletions.
func ParsePorcelainRelPath(line string) string {
	if len(line) < 4 || strings.HasPrefix(line, "D ") || strings.HasPrefix(line, " D") {
		return ""
	}
	raw := strings.TrimSpace(line[3:])
	if arrow := strings.Index(raw, " -> "); arrow >= 0 {
		raw = strings.TrimSpace(raw[arrow+4:])
	}
	return filepath.ToSlash(strings.Trim(raw, `"`))
}

func listShallowWorkspaceFiles(wsRoot string) []string {
	var files []string
	cleanRoot := filepath.Clean(wsRoot)
	walkErr := filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || path == cleanRoot {
			return nil
		}
		rel, rErr := filepath.Rel(cleanRoot, path)
		if rErr != nil {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		if d.IsDir() {
			if shellExtraSkippedDirs[d.Name()] || workspace.IsIgnoredScanDir(d.Name()) || strings.Count(slashRel, "/") >= maxFallbackWalkDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSkippedShellRelPath(slashRel) && len(files) < 64 {
			files = append(files, slashRel)
		}
		return nil
	})
	if walkErr != nil {
		return nil
	}
	sort.Strings(files)
	return files
}

func isSkippedShellRelPath(slashRel string) bool {
	if slashRel == "" || shellSkippedRelFiles[slashRel] || workspace.HasIgnoredPathSegment(slashRel) {
		return true
	}
	for dirTok := range shellExtraSkippedDirs {
		if strings.HasPrefix(slashRel, dirTok+"/") || strings.Contains(slashRel, "/"+dirTok+"/") {
			return true
		}
	}
	return strings.HasSuffix(slashRel, "/")
}
