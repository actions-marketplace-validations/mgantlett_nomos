// @intent mneme_memory_spec.md #RecallGuardrail
package mem

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	relationStaleReference      = "stale_reference"
	relationDriftedReference    = "drifted_reference"
	staleAllAbsentScoreFactor   = 0.5
	driftedFileGraceWindow      = 5 * time.Minute
	maxCitedPathsPerMemory      = 8
	maxReportedPathsInGuardrail = 3
	recallDateFormat            = "2006-01-02"
)

var citedRecallFileRe = regexp.MustCompile(`(?:^|[\s` + "`" + `"'(\[,:])([A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+\.(?:go|ts|tsx|js|jsx|mjs|cjs|svelte|py|rs|rb|java|kt|cs|cpp|cc|c|h|hpp|sql|cue|md|json|yaml|yml|toml|sh))`)

func demoteStaleReferenceResults(results []*SearchResult, repoRoot string) {
	if !isAuthoritativeRepoRoot(repoRoot) {
		return
	}
	cleanRoot := filepath.Clean(repoRoot)
	for _, res := range results {
		if res == nil || !memoryMatchesRepoRoot(res.Memory, cleanRoot) {
			continue
		}
		if absent, existing := classifyCitedRepoPaths(cleanRoot, res.Memory.Content); len(absent) > 0 && len(existing) == 0 {
			res.Score *= staleAllAbsentScoreFactor
		}
	}
}

func attachReferenceGroundingGuardrails(results []*SearchResult, repoRoot string) {
	if len(results) == 0 || !isAuthoritativeRepoRoot(repoRoot) {
		return
	}
	cleanRoot := filepath.Clean(repoRoot)
	hasGit := hasGitRepoMarker(cleanRoot)
	modCache := make(map[string]time.Time)
	for _, res := range results {
		if res != nil && memoryMatchesRepoRoot(res.Memory, cleanRoot) {
			res.Guardrails = append(res.Guardrails, collectReferenceGuardrails(cleanRoot, hasGit, res.Memory, modCache)...)
		}
	}
}

func annotateStaleAxiomContent(repoRoot string, rec *Memory) string {
	if rec == nil {
		return ""
	}
	if !isAuthoritativeRepoRoot(repoRoot) {
		return rec.Content
	}
	absent, existing := classifyCitedRepoPaths(filepath.Clean(repoRoot), rec.Content)
	if len(absent) == 0 || len(existing) > 0 {
		return rec.Content
	}
	return fmt.Sprintf("[stale_ref: cited path(s) absent on disk: %s] %s", formatReportedPathList(absent), rec.Content)
}

func collectReferenceGuardrails(repoRoot string, hasGit bool, rec *Memory, modCache map[string]time.Time) []RecallGuardrail {
	absent, existing := classifyCitedRepoPaths(repoRoot, rec.Content)
	var out []RecallGuardrail
	if len(absent) > 0 {
		out = append(out, RecallGuardrail{
			MemoryID: rec.ID,
			Kind:     rec.Kind,
			Relation: relationStaleReference,
			Summary:  fmt.Sprintf("Cited path(s) absent on disk: %s (verify against HEAD or run nomos mem dismiss %d)", formatReportedPathList(absent), rec.ID),
		})
	}
	if drifted, latestMod := findDriftedRepoPaths(repoRoot, hasGit, rec.CreatedAt, existing, modCache); len(drifted) > 0 {
		out = append(out, RecallGuardrail{
			MemoryID: rec.ID,
			Kind:     rec.Kind,
			Relation: relationDriftedReference,
			Summary: fmt.Sprintf("Cited file(s) modified after record date (%s): %s (updated %s; re-verify before acting)",
				rec.CreatedAt.UTC().Format(recallDateFormat), formatReportedPathList(drifted), latestMod.UTC().Format(recallDateFormat)),
		})
	}
	return out
}

func findDriftedRepoPaths(repoRoot string, hasGit bool, createdAt time.Time, existing []string, modCache map[string]time.Time) ([]string, time.Time) {
	if createdAt.IsZero() || len(existing) == 0 {
		return nil, time.Time{}
	}
	cutoff := createdAt.UTC().Add(driftedFileGraceWindow)
	var drifted []string
	var latest time.Time
	for _, rel := range existing {
		modTime := lookupCitedFileModifiedTime(repoRoot, hasGit, rel, modCache)
		if modTime.IsZero() || !modTime.After(cutoff) {
			continue
		}
		drifted = append(drifted, rel)
		if modTime.After(latest) {
			latest = modTime
		}
	}
	return drifted, latest
}

func lookupCitedFileModifiedTime(repoRoot string, hasGit bool, rel string, modCache map[string]time.Time) time.Time {
	if cached, ok := modCache[rel]; ok {
		return cached
	}
	var modTime time.Time
	if hasGit {
		modTime = gitLastCommitTime(repoRoot, rel)
	}
	if modTime.IsZero() {
		if info, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(rel))); err == nil {
			modTime = info.ModTime().UTC()
		}
	}
	modCache[rel] = modTime
	return modTime
}

func gitLastCommitTime(repoRoot, rel string) time.Time {
	out, err := workspace.SafeGitCommand(repoRoot, "log", "-1", "--format=%ct", "--", rel).Output()
	if err != nil {
		return time.Time{}
	}
	sec, pErr := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if pErr != nil || sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).UTC()
}

func classifyCitedRepoPaths(repoRoot, content string) (absent []string, existing []string) {
	for _, rel := range extractAnchoredRepoFilePaths(repoRoot, content) {
		info, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err == nil && !info.IsDir() {
			existing = append(existing, rel)
			continue
		}
		if os.IsNotExist(err) {
			absent = append(absent, rel)
		}
	}
	return absent, existing
}

func extractAnchoredRepoFilePaths(repoRoot, content string) []string {
	indices := citedRecallFileRe.FindAllStringSubmatchIndex(content, maxCitedPathsPerMemory)
	if len(indices) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(indices))
	out := []string(nil)
	for _, loc := range indices {
		if len(loc) < 4 || loc[2] < 0 || loc[3] <= loc[2] || isInsideURLToken(content, loc[2]) {
			continue
		}
		rel := normalizeCitedRelPath(content[loc[2]:loc[3]])
		if rel == "" || seen[rel] || !hasExistingTopLevelDir(repoRoot, rel) {
			continue
		}
		seen[rel] = true
		out = append(out, rel)
	}
	return out
}

func isInsideURLToken(content string, start int) bool {
	i := start
	for i > 0 && !strings.ContainsRune(" \t\n\r\"'([`", rune(content[i-1])) {
		i--
	}
	return strings.Contains(content[i:start], "://")
}

func normalizeCitedRelPath(raw string) string {
	clean := strings.TrimPrefix(strings.Trim(strings.TrimSpace(raw), "`.,:;)'\""), "./")
	if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") {
		return ""
	}
	if strings.Contains(clean, "*") || strings.HasPrefix(clean, "worktrees/") {
		return ""
	}
	return clean
}

func hasExistingTopLevelDir(repoRoot, rel string) bool {
	topSeg, _, _ := strings.Cut(rel, "/")
	if topSeg == "" || topSeg == "." {
		return false
	}
	info, err := os.Stat(filepath.Join(repoRoot, topSeg))
	return err == nil && info.IsDir()
}

func hasGitRepoMarker(repoRoot string) bool {
	_, err := os.Stat(filepath.Join(repoRoot, ".git"))
	return err == nil
}

func memoryMatchesRepoRoot(rec *Memory, repoRoot string) bool {
	if rec == nil {
		return false
	}
	memRepo := strings.ToLower(strings.TrimSpace(rec.RepoID))
	return memRepo == "" || memRepo == strings.ToLower(filepath.Base(filepath.Clean(repoRoot)))
}

func formatReportedPathList(paths []string) string {
	if len(paths) <= maxReportedPathsInGuardrail {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s (+%d more)", strings.Join(paths[:maxReportedPathsInGuardrail], ", "), len(paths)-maxReportedPathsInGuardrail)
}
