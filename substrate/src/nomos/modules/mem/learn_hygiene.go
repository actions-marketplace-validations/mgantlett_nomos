package mem

import (
	"bytes"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	ephemeralTestAssertionTTL  = 24 * time.Hour
	cooledOncePitfallMinAccess = 8
)

// PitfallHygieneReport summarizes automated pitfall and pattern scope pruning and cross-scope promotion (#PitfallHygieneReport).
type PitfallHygieneReport struct {
	DeadScopesTombstoned    int `json:"dead_scopes_tombstoned"`
	DeadPatternsTombstoned  int `json:"dead_patterns_tombstoned"`
	ExpiredTestsTombstoned  int `json:"expired_tests_tombstoned"`
	CrossScopeHabitsUpdated int `json:"cross_scope_habits_updated"`
}

// SweepRepoPitfallHygiene tombstones pitfalls and patterns pointing at deleted repo directories or files,
// expires stale one-off unit test failure traces, and synthesizes repo-wide habit
// patterns when a single gate trips across >= 3 directories (@intent: #Memory).
func SweepRepoPitfallHygiene(store *Store, repoRoot, repoID string, now time.Time) PitfallHygieneReport {
	_, rep := SweepStaleRepoMemories(store, repoRoot, repoID, now)
	return rep
}

// isAuthoritativeRepoRoot returns true when repoRoot is a real repository checkout on disk.
func isAuthoritativeRepoRoot(repoRoot string) bool {
	clean := strings.TrimSpace(repoRoot)
	if clean == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(clean, ".git")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(clean, "nomos.yaml")); err == nil {
		return true
	}
	return false
}

// isEphemeralTestAssertionContent delegates to isPolyglotEphemeralTestContent for polyglot single-test assertion traps.
func isEphemeralTestAssertionContent(content string) bool {
	return isPolyglotEphemeralTestContent(content)
}

// sweepStalePitfallsWithReceipts tombstones dead-directory pitfalls, bare legacy traps, expired test assertions, and cooled 1x guardrails.
func sweepStalePitfallsWithReceipts(
	store *Store,
	all []*Memory,
	repoRoot, normRepo string,
	checkDiskPaths bool,
	now time.Time,
	rep *PitfallHygieneReport,
) []*Memory {
	topicDepths := countPitfallTopicChain(all, normRepo)
	var dismissed []*Memory
	for _, m := range all {
		if !isActiveRepoPitfall(m, normRepo) {
			continue
		}
		if rec := tryDismissStaleOrNoisePitfall(store, m, repoRoot, checkDiskPaths, now, rep); rec != nil {
			dismissed = append(dismissed, rec)
			continue
		}
		if isCooledOnceGuardrail(m, topicDepths[strings.ToLower(m.Topic)], now) {
			store.retireCooledPitfall(m.ID)
		}
	}
	return dismissed
}

func tryDismissStaleOrNoisePitfall(
	store *Store,
	m *Memory,
	repoRoot string,
	checkDiskPaths bool,
	now time.Time,
	rep *PitfallHygieneReport,
) *Memory {
	if checkDiskPaths && isStaleRepoPitfallScope(repoRoot, m) {
		if rec, err := store.Dismiss(m.ID); err == nil && rec != nil {
			rep.DeadScopesTombstoned++
			return rec
		}
	}
	if isLegacyBarePitfallContent(m.Content) || isExpiredEphemeralTestPitfall(m, now) {
		if rec, err := store.Dismiss(m.ID); err == nil && rec != nil {
			rep.ExpiredTestsTombstoned++
			return rec
		}
	}
	return nil
}

func isCooledOnceGuardrail(m *Memory, topicDepth int, now time.Time) bool {
	if m == nil || m.AccessCount < cooledOncePitfallMinAccess || m.CreatedAt.IsZero() {
		return false
	}
	if m.Kind == KindDeadEnd {
		return now.Sub(m.CreatedAt) > 7*24*time.Hour
	}
	if m.Kind != KindPitfall || topicDepth > 1 {
		return false
	}
	return now.Sub(m.CreatedAt) > defaultUnscopedPitfallCoolWindow
}

func (s *Store) retireCooledPitfall(id int) bool {
	if s == nil || id <= 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE memories SET status = 'superseded' WHERE id = ? AND status = 'active'`, id)
	if err != nil {
		return false
	}
	n, rErr := res.RowsAffected()
	return rErr == nil && n > 0
}

// supersedeSingleRecord marks a single active memory record superseded by canonID in SQLite.
func (s *Store) supersedeSingleRecord(id, canonID int) bool {
	if s == nil || id <= 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE memories SET status = 'superseded', superseded_by = ? WHERE id = ? AND status = 'active'`, canonID, id)
	if err != nil {
		return false
	}
	n, rErr := res.RowsAffected()
	return rErr == nil && n > 0
}

// supersedeRecordsByIDs marks a slice of active Memory records superseded by canonID.
func (s *Store) supersedeRecordsByIDs(cards []*Memory, canonID int) int {
	count := 0
	for _, c := range cards {
		if c != nil && s.supersedeSingleRecord(c.ID, canonID) {
			count++
		}
	}
	return count
}

// normalizeAxiomTopicAndScrubContent persists canonical topic and scrubbed title/path body on an active convention axiom.
func (s *Store) normalizeAxiomTopicAndScrubContent(rec *Memory, normTopic, title string) {
	newContent := rebuildScrubbedAutonomicAxiomContent(rec.Content, title)
	if normTopic == rec.Topic && newContent == rec.Content {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`UPDATE memories SET topic = ?, content = ? WHERE id = ?`, normTopic, newContent, rec.ID); err == nil {
		rec.Topic = normTopic
		rec.Content = newContent
	}
}

// isMissingRepoScopeDir checks whether a relative directory scope has been removed from repoRoot.
func isMissingRepoScopeDir(repoRoot, scope string) bool {
	clean := strings.TrimSpace(scope)
	if clean == "" || clean == workspaceScopeLabel || clean == "root" || clean == "." {
		return false
	}
	info, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(clean)))
	if err != nil {
		return os.IsNotExist(err)
	}
	return !info.IsDir()
}

// isExpiredEphemeralTestPitfall returns true when a unit-test assertion failure has aged past its 72h retry window.
func isExpiredEphemeralTestPitfall(m *Memory, now time.Time) bool {
	if !isEphemeralTestAssertionContent(m.Content) || m.CreatedAt.IsZero() {
		return false
	}
	return now.Sub(m.CreatedAt) > ephemeralTestAssertionTTL
}

// extractScopeFromPitfallTopic parses the trailing <scope> segment from pitfall:<gate>:<scope>.
func extractScopeFromPitfallTopic(topic string) string {
	trimmed := strings.TrimSpace(topic)
	if !strings.HasPrefix(strings.ToLower(trimmed), "pitfall:") {
		return ""
	}
	rest := trimmed[len("pitfall:"):]
	idx := strings.IndexByte(rest, ':')
	if idx < 0 || idx+1 >= len(rest) {
		return ""
	}
	return strings.TrimSpace(rest[idx+1:])
}

// extractGateSlugFromPitfallTopic parses the <gate> slug from pitfall:<gate>:<scope>.
func extractGateSlugFromPitfallTopic(topic string) string {
	trimmed := strings.ToLower(strings.TrimSpace(topic))
	if !strings.HasPrefix(trimmed, "pitfall:") {
		return ""
	}
	rest := trimmed[len("pitfall:"):]
	idx := strings.IndexByte(rest, ':')
	if idx <= 0 {
		return rest
	}
	return rest[:idx]
}

// trapFileAndCeilingPatterns compile Trap diagnostic matchers for source paths and LOC/file-count ceilings.
var (
	openCoreTrapSourceFileRe = regexp.MustCompile(`\b([A-Za-z0-9_-]+/[A-Za-z0-9_./-]+\.(?:go|ts|js|mjs|svelte|py|rs|md|json|yaml|yml))\b`)
	openCoreTrapMaxLocRe     = regexp.MustCompile(`\b([A-Za-z0-9_-]+/[A-Za-z0-9_./-]+)\s+has\s+\d+\s+LOC\s+\(exceeds\s+(?:brownfield\s+ceiling\s+\d+,\s+)?max\s+(\d+)\)`)
	openCoreTrapPkgCountRe   = regexp.MustCompile(`\b([A-Za-z0-9_-]+/[A-Za-z0-9_./-]+)\s+has\s+\d+\s+non-test\s+source\s+files\s+\(exceeds\s+(?:brownfield\s+ceiling\s+\d+,\s+)?max\s+(\d+)\)`)
)

// isPitfallDeletedOrHealedOnDisk checks whether a KindPitfall or KindDeadEnd cites absent files or healed LOC/file-count ceilings.
func isPitfallDeletedOrHealedOnDisk(repoRoot string, m *Memory) bool {
	if m == nil || (m.Kind != KindPitfall && m.Kind != KindDeadEnd) || strings.TrimSpace(repoRoot) == "" {
		return false
	}
	trap := extractObservedTrapOrDeadEndBody(m)
	if trap == "" {
		return false
	}
	if m.Kind == KindDeadEnd {
		return allOpenCoreCitedTrapFilesAbsent(repoRoot, trap)
	}
	if checked, stale := checkOpenCoreHealedLocTrap(repoRoot, trap); checked {
		return stale
	}
	if checked, stale := checkOpenCoreHealedPkgCountTrap(repoRoot, trap); checked {
		return stale
	}
	return allOpenCoreCitedTrapFilesAbsent(repoRoot, trap)
}

// extractObservedTrapOrDeadEndBody isolates the observed trap or rolled-back file clause ahead of the fix suffix.
func extractObservedTrapOrDeadEndBody(m *Memory) string {
	sep := "-> Verified Fix"
	if m.Kind == KindDeadEnd {
		sep = "-> Winning Fix"
	}
	parts := strings.SplitN(m.Content, sep, 2)
	return strings.TrimSpace(parts[0])
}

// checkOpenCoreHealedLocTrap returns (true, true) when a Max File LOC target is absent or shrunk to <=90% of max LOC.
func checkOpenCoreHealedLocTrap(repoRoot, trap string) (bool, bool) {
	m := openCoreTrapMaxLocRe.FindStringSubmatch(trap)
	if len(m) != 3 {
		return false, false
	}
	maxLOC, err := strconv.Atoi(m[2])
	if err != nil || maxLOC <= 0 {
		return false, false
	}
	raw, rErr := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(m[1])))
	if rErr != nil {
		return true, os.IsNotExist(rErr)
	}
	lines := bytes.Count(raw, []byte{'\n'})
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		lines++
	}
	return true, lines <= (maxLOC*9)/10
}

// checkOpenCoreHealedPkgCountTrap returns (true, true) when a package file-count target sits strictly below max files.
func checkOpenCoreHealedPkgCountTrap(repoRoot, trap string) (bool, bool) {
	m := openCoreTrapPkgCountRe.FindStringSubmatch(trap)
	if len(m) != 3 {
		return false, false
	}
	maxFiles, err := strconv.Atoi(m[2])
	if err != nil || maxFiles <= 0 {
		return false, false
	}
	entries, dErr := os.ReadDir(filepath.Join(repoRoot, filepath.FromSlash(m[1])))
	if dErr != nil {
		return true, os.IsNotExist(dErr)
	}
	nonTest := 0
	for _, e := range entries {
		if !e.IsDir() && !isOpenCoreTestFilename(e.Name()) {
			nonTest++
		}
	}
	return true, nonTest < maxFiles
}

// isOpenCoreTestFilename identifies unit-test filenames excluded from non-test package file counts.
func isOpenCoreTestFilename(name string) bool {
	return workspace.IsTestFileName(name)
}

// allOpenCoreCitedTrapFilesAbsent returns true when >=1 directory-anchored Trap file is cited under an existing top-level dir and none exist.
func allOpenCoreCitedTrapFilesAbsent(repoRoot, trap string) bool {
	matches := openCoreTrapSourceFileRe.FindAllStringSubmatch(trap, 8)
	checked := 0
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		rel := m[1]
		topSeg := strings.SplitN(rel, "/", 2)[0]
		if info, err := os.Stat(filepath.Join(repoRoot, topSeg)); err != nil || !info.IsDir() {
			continue
		}
		checked++
		if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(rel))); err == nil {
			return false
		}
	}
	return checked > 0
}
