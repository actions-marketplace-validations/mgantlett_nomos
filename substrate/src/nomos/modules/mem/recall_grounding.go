// Package mem implements read-time filesystem and Git drift grounding for recalled Mneme memories.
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

// citedRecallFileRe matches repo-relative source, spec, and config paths containing at least one slash.
var citedRecallFileRe = regexp.MustCompile(`(?:^|[\s` + "`" + `"'(\[,:])([A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+\.(?:go|ts|tsx|js|jsx|mjs|cjs|svelte|py|rs|rb|java|kt|cs|cpp|cc|c|h|hpp|sql|cue|md|json|yaml|yml|toml|sh))`)

// demoteStaleReferenceResults reduces ranking scores for recalled memories whose cited repo-anchored paths are all absent.
func demoteStaleReferenceResults(results []*SearchResult, repoRoot string) {
	if !isAuthoritativeRepoRoot(repoRoot) {
		return
	}
	cleanRoot := filepath.Clean(repoRoot)
	for _, res := range results {
		if res == nil || !memoryMatchesRepoRoot(res.Memory, cleanRoot) {
			continue
		}
		absent, existing := classifyCitedRepoPaths(cleanRoot, res.Memory.Content)
		if len(absent) > 0 && len(existing) == 0 {
			res.Score *= staleAllAbsentScoreFactor
		}
	}
}

// attachReferenceGroundingGuardrails attaches stale_reference and drifted_reference warnings onto ranked recall results.
func attachReferenceGroundingGuardrails(results []*SearchResult, repoRoot string) {
	if len(results) == 0 || !isAuthoritativeRepoRoot(repoRoot) {
		return
	}
	cleanRoot := filepath.Clean(repoRoot)
	hasGit := hasGitRepoMarker(cleanRoot)
	modCache := make(map[string]time.Time)
	for _, res := range results {
		if res == nil || !memoryMatchesRepoRoot(res.Memory, cleanRoot) {
			continue
		}
		guardrails := collectReferenceGuardrails(cleanRoot, hasGit, res.Memory, modCache)
		if len(guardrails) > 0 {
			res.Guardrails = append(res.Guardrails, guardrails...)
		}
	}
}

// annotateStaleAxiomContent prefixes a stale-reference advisory when every cited repo-anchored path in an axiom is absent.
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
	return fmt.Sprintf("[stale_ref: cited path(s) absent on disk: %s] %s",
		formatReportedPathList(absent), rec.Content)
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
				rec.CreatedAt.UTC().Format(recallDateFormat),
				formatReportedPathList(drifted),
				latestMod.UTC().Format(recallDateFormat)),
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
	cmd := workspace.SafeGitCommand(repoRoot, "log", "-1", "--format=%ct", "--", rel)
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}
	}
	raw := strings.TrimSpace(string(out))
	if raw == "" {
		return time.Time{}
	}
	sec, pErr := strconv.ParseInt(raw, 10, 64)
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
	var out []string
	for _, loc := range indices {
		if len(loc) < 4 || loc[2] < 0 || loc[3] <= loc[2] {
			continue
		}
		if isInsideURLToken(content, loc[2]) {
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
	for i > 0 {
		ch := content[i-1]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '"' || ch == '\'' || ch == '(' || ch == '[' || ch == '`' {
			break
		}
		i--
	}
	return strings.Contains(content[i:start], "://")
}

func normalizeCitedRelPath(raw string) string {
	clean := strings.Trim(strings.TrimSpace(raw), "`.,:;)'\"")
	clean = strings.TrimPrefix(clean, "./")
	if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") || strings.Contains(clean, "*") {
		return ""
	}
	if strings.HasPrefix(clean, "worktrees/") {
		return ""
	}
	return clean
}

func hasExistingTopLevelDir(repoRoot, rel string) bool {
	topSeg := strings.SplitN(rel, "/", 2)[0]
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
	rootRepo := strings.ToLower(filepath.Base(filepath.Clean(repoRoot)))
	return memRepo == "" || memRepo == rootRepo
}

func formatReportedPathList(paths []string) string {
	if len(paths) <= maxReportedPathsInGuardrail {
		return strings.Join(paths, ", ")
	}
	extra := len(paths) - maxReportedPathsInGuardrail
	return fmt.Sprintf("%s (+%d more)", strings.Join(paths[:maxReportedPathsInGuardrail], ", "), extra)
}
