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

func isAuthoritativeRepoRoot(repoRoot string) bool {
	clean := strings.TrimSpace(repoRoot)
	if clean == "" {
		return false
	}
	_, gErr := os.Stat(filepath.Join(clean, ".git"))
	_, yErr := os.Stat(filepath.Join(clean, "nomos.yaml"))
	return gErr == nil || yErr == nil
}

func isEphemeralTestAssertionContent(content string) bool {
	return isPolyglotEphemeralTestContent(content)
}

func sweepStalePitfallsWithReceipts(store *Store, all []*Memory, repoRoot, normRepo string, checkDiskPaths bool, now time.Time, rep *PitfallHygieneReport) []*Memory {
	topicDepths := countPitfallTopicChain(all, normRepo)
	var deadScopeCands, expiredCands []*Memory
	var cooledIDs []int
	for _, m := range all {
		if !isActiveRepoPitfall(m, normRepo) {
			continue
		}
		if dismiss, deadScope := classifyStaleOrNoisePitfall(m, repoRoot, checkDiskPaths, now); dismiss {
			if deadScope {
				deadScopeCands = append(deadScopeCands, m)
			} else {
				expiredCands = append(expiredCands, m)
			}
		} else if isCooledOnceGuardrail(m, topicDepths[strings.ToLower(m.Topic)], now) {
			cooledIDs = append(cooledIDs, m.ID)
		}
	}
	deadDismissed := store.dismissPitfallBatchTx(deadScopeCands)
	expiredDismissed := store.dismissPitfallBatchTx(expiredCands)
	rep.DeadScopesTombstoned += len(deadDismissed)
	rep.ExpiredTestsTombstoned += len(expiredDismissed)
	store.retireCooledPitfallsBatchTx(cooledIDs)
	return append(deadDismissed, expiredDismissed...)
}

func classifyStaleOrNoisePitfall(m *Memory, repoRoot string, checkDiskPaths bool, now time.Time) (bool, bool) {
	if checkDiskPaths && isStaleRepoPitfallScope(repoRoot, m) {
		return true, true
	}
	if isLegacyBarePitfallContent(m.Content) || isExpiredEphemeralTestPitfall(m, now) {
		return true, false
	}
	return false, false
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

func isExpiredEphemeralTestPitfall(m *Memory, now time.Time) bool {
	return isEphemeralTestAssertionContent(m.Content) && !m.CreatedAt.IsZero() && now.Sub(m.CreatedAt) > ephemeralTestAssertionTTL
}

func parsePitfallTopic(topic string) (string, string) {
	trimmed := strings.TrimSpace(topic)
	if !strings.HasPrefix(strings.ToLower(trimmed), "pitfall:") {
		return "", ""
	}
	rest := trimmed[len("pitfall:"):]
	gate, scope, found := strings.Cut(rest, ":")
	if !found {
		return strings.ToLower(rest), ""
	}
	return strings.ToLower(gate), strings.TrimSpace(scope)
}

func extractScopeFromPitfallTopic(topic string) string {
	_, scope := parsePitfallTopic(topic)
	return scope
}

func extractGateSlugFromPitfallTopic(topic string) string {
	gate, scope := parsePitfallTopic(topic)
	if scope == "" {
		return gate
	}
	return gate
}

var (
	openCoreTrapSourceFileRe = regexp.MustCompile(`\b([A-Za-z0-9_-]+/[A-Za-z0-9_./-]+\.(?:go|ts|js|mjs|svelte|py|rs|md|json|yaml|yml))\b`)
	openCoreTrapMaxLocRe     = regexp.MustCompile(`\b([A-Za-z0-9_-]+/[A-Za-z0-9_./-]+)\s+has\s+\d+\s+LOC\s+\(exceeds\s+(?:brownfield\s+ceiling\s+\d+,\s+)?max\s+(\d+)\)`)
	openCoreTrapPkgCountRe   = regexp.MustCompile(`\b([A-Za-z0-9_-]+/[A-Za-z0-9_./-]+)\s+has\s+\d+\s+non-test\s+source\s+files\s+\(exceeds\s+(?:brownfield\s+ceiling\s+\d+,\s+)?max\s+(\d+)\)`)
)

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

func extractObservedTrapOrDeadEndBody(m *Memory) string {
	sep := "-> Verified Fix"
	if m.Kind == KindDeadEnd {
		sep = "-> Winning Fix"
	}
	body, _, _ := strings.Cut(m.Content, sep)
	return strings.TrimSpace(body)
}

func parseTrapTargetCeiling(re *regexp.Regexp, trap string) (string, int, bool) {
	m := re.FindStringSubmatch(trap)
	if len(m) != 3 {
		return "", 0, false
	}
	limit, err := strconv.Atoi(m[2])
	return m[1], limit, err == nil && limit > 0
}

func checkOpenCoreHealedLocTrap(repoRoot, trap string) (bool, bool) {
	rel, maxLOC, ok := parseTrapTargetCeiling(openCoreTrapMaxLocRe, trap)
	if !ok {
		return false, false
	}
	raw, rErr := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
	if rErr != nil {
		return true, os.IsNotExist(rErr)
	}
	lines := bytes.Count(raw, []byte{'\n'})
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		lines++
	}
	return true, lines <= (maxLOC*9)/10
}

func checkOpenCoreHealedPkgCountTrap(repoRoot, trap string) (bool, bool) {
	rel, maxFiles, ok := parseTrapTargetCeiling(openCoreTrapPkgCountRe, trap)
	if !ok {
		return false, false
	}
	entries, dErr := os.ReadDir(filepath.Join(repoRoot, filepath.FromSlash(rel)))
	if dErr != nil {
		return true, os.IsNotExist(dErr)
	}
	nonTest := 0
	for _, e := range entries {
		if !e.IsDir() && !workspace.IsTestFileName(e.Name()) {
			nonTest++
		}
	}
	return true, nonTest < maxFiles
}

func allOpenCoreCitedTrapFilesAbsent(repoRoot, trap string) bool {
	checked := 0
	for _, m := range openCoreTrapSourceFileRe.FindAllStringSubmatch(trap, 8) {
		if len(m) < 2 || !hasExistingTopLevelDir(repoRoot, m[1]) {
			continue
		}
		checked++
		if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(m[1]))); err == nil {
			return false
		}
	}
	return checked > 0
}
