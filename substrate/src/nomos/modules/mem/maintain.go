package mem

import (
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

const (
	defaultInactiveRetentionDays = 30
	defaultTrapMaxAge            = 7 * 24 * time.Hour
	defaultMinMemVacuumBytes     = 2 * 1024 * 1024
	defaultGlobalRepoTag         = "global"
	trapFilePrefix               = "active_traps_"
)

// MaintainOptions configures deterministic SQLite maintenance thresholds for Nomos Mneme.
type MaintainOptions struct {
	InactiveRetentionDays int
	MinVacuumBytes        int64
	RepoRoot              string
}

// MaintainReport summarizes rows compacted and checkpointed during Mneme maintenance.
type MaintainReport struct {
	DuplicatesSuperseded int  `json:"duplicates_superseded"`
	InactivePurged       int  `json:"inactive_purged"`
	StaleAxiomsPruned    int  `json:"stale_axioms_pruned,omitempty"`
	Vacuumed             bool `json:"vacuumed"`
	WALCheckpointed      bool `json:"wal_checkpointed"`
}

// NormalizeMemorySignature builds a canonical deduplication key from repository, kind, and whitespace-normalized content.
func NormalizeMemorySignature(repoID string, kind MemoryKind, content string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(content)))
	if len(fields) == 0 {
		return ""
	}
	repo := strings.ToLower(strings.TrimSpace(repoID))
	if repo == "" {
		repo = defaultGlobalRepoTag
	}
	k := strings.ToLower(strings.TrimSpace(string(kind)))
	if k == "" {
		k = string(KindReflection)
	}
	return repo + "|" + k + "|" + strings.Join(fields, " ")
}

func (s *Store) findActiveDuplicateIDLocked(repoID string, kind MemoryKind, content string) int {
	targetSig := NormalizeMemorySignature(repoID, kind, content)
	if targetSig == "" || s.db == nil {
		return 0
	}
	rows, err := s.db.Query(
		`SELECT id, repo_id, kind, content FROM memories WHERE (status = ? OR status = '') AND LOWER(kind) = LOWER(?) ORDER BY id DESC`,
		string(StatusActive), string(kind),
	)
	if err != nil {
		return 0
	}
	defer rows.Close()

	for rows.Next() {
		var id int
		var rRepo, rKind, rContent string
		if rows.Scan(&id, &rRepo, &rKind, &rContent) == nil {
			if NormalizeMemorySignature(rRepo, MemoryKind(rKind), rContent) == targetSig {
				return id
			}
		}
	}
	return 0
}

func (s *Store) reinforceExistingLocked(id int) {
	if s.db == nil || id <= 0 {
		return
	}
	if _, err := s.db.Exec(`UPDATE memories SET access_count = access_count + 1 WHERE id = ?`, id); err != nil {
		return
	}
}

// Maintain compacts active duplicate clones, purges expired inactive memories, and checkpoints the SQLite WAL.
func (s *Store) Maintain(opts MaintainOptions) (*MaintainReport, error) {
	retentionDays := opts.InactiveRetentionDays
	if retentionDays <= 0 {
		retentionDays = defaultInactiveRetentionDays
	}

	all, err := s.ListAll()
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rep := &MaintainReport{}
	rep.DuplicatesSuperseded = s.deduplicateActiveClonesLocked(all)
	rep.InactivePurged = s.purgeExpiredInactiveLocked(all, retentionDays)
	if strings.TrimSpace(opts.RepoRoot) != "" {
		rep.StaleAxiomsPruned = s.pruneStalePathMemoriesLocked(all, opts.RepoRoot)
	}
	minVac := opts.MinVacuumBytes
	if minVac <= 0 {
		minVac = defaultMinMemVacuumBytes
	}
	rep.Vacuumed = storage.VacuumIfFragmented(s.db, minVac)
	rep.WALCheckpointed = s.checkpointAndOptimizeLocked()
	return rep, nil
}

func (s *Store) deduplicateActiveClonesLocked(all []*Memory) int {
	groups := make(map[string][]*Memory)
	for _, rec := range all {
		if rec == nil || (rec.Status != StatusActive && rec.Status != "") {
			continue
		}
		if sig := NormalizeMemorySignature(rec.RepoID, rec.Kind, rec.Content); sig != "" {
			groups[sig] = append(groups[sig], rec)
		}
	}

	superseded := 0
	for _, list := range groups {
		if len(list) < 2 {
			continue
		}
		sort.Slice(list, func(i, j int) bool { return list[i].ID > list[j].ID })
		canonicalID := list[0].ID
		for _, dup := range list[1:] {
			if s.markCloneSupersededLocked(dup.ID, canonicalID) {
				superseded++
			}
		}
	}
	return superseded
}

// PruneStalePathMemories tombstones active repo memories whose cited repo-anchored paths are all absent on disk (@intent mneme_memory_spec.md #MaintainReport).
func (s *Store) PruneStalePathMemories(repoRoot string) (int, error) {
	if !isAuthoritativeRepoRoot(repoRoot) {
		return 0, nil
	}
	all, err := s.ListAll()
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pruneStalePathMemoriesLocked(all, repoRoot), nil
}

// PruneRepoStalePathMemories opens the default Mneme store and prunes dead-path memories for repoRoot.
func PruneRepoStalePathMemories(repoRoot string) int {
	if !isAuthoritativeRepoRoot(repoRoot) {
		return 0
	}
	store, err := NewStore(config.ResolveMnemeDBPath())
	if err != nil {
		return 0
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			// closed
		}
	}()
	pruned, pErr := store.PruneStalePathMemories(repoRoot)
	if pErr != nil {
		return 0
	}
	return pruned
}

func (s *Store) pruneStalePathMemoriesLocked(all []*Memory, repoRoot string) int {
	if !isAuthoritativeRepoRoot(repoRoot) || s.db == nil {
		return 0
	}
	cleanRoot := filepath.Clean(repoRoot)
	pruned := 0
	for _, rec := range all {
		if rec == nil || (rec.Status != StatusActive && rec.Status != "") || !memoryMatchesRepoRoot(rec, cleanRoot) {
			continue
		}
		absent, existing := classifyCitedRepoPaths(cleanRoot, rec.Content)
		if len(absent) > 0 && len(existing) == 0 {
			if _, err := s.db.Exec(`UPDATE memories SET status = ? WHERE id = ?`, string(StatusTombstoned), rec.ID); err == nil {
				pruned++
			}
		}
	}
	return pruned
}

func (s *Store) markCloneSupersededLocked(dupID, canonicalID int) bool {
	res, err := s.db.Exec(
		`UPDATE memories SET status = ?, superseded_by = ? WHERE id = ? AND (status = ? OR status = '')`,
		string(StatusSuperseded), canonicalID, dupID, string(StatusActive),
	)
	if err != nil {
		return false
	}
	n, rErr := res.RowsAffected()
	return rErr == nil && n > 0
}

func (s *Store) purgeExpiredInactiveLocked(all []*Memory, retentionDays int) int {
	cutoffTime := time.Now().UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour)
	protected := isProtectedEvolvedLineageIDSet(all)
	purged := 0
	for _, rec := range all {
		if rec == nil || rec.CreatedAt.IsZero() || !rec.CreatedAt.Before(cutoffTime) {
			continue
		}
		if rec.Status == StatusTombstoned || (rec.Status == StatusSuperseded && !protected[rec.ID]) {
			if s.deleteMemoryRowLocked(rec.ID) {
				purged++
			}
		}
	}
	return purged
}

func (s *Store) deleteMemoryRowLocked(id int) bool {
	res, err := s.db.Exec(`DELETE FROM memories WHERE id = ?`, id)
	if err != nil {
		return false
	}
	n, rErr := res.RowsAffected()
	return rErr == nil && n > 0
}

func (s *Store) checkpointAndOptimizeLocked() bool {
	if s.db == nil {
		return false
	}
	_, err := s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE); PRAGMA optimize;`)
	return err == nil
}

// Dismiss transitions an active or superseded memory record to tombstoned status (@intent: #Memory).
func (s *Store) Dismiss(id int) (*Memory, error) {
	if id <= 0 {
		return nil, types.NewNomosError(types.ErrCodeValidationFailed, "memory ID must be a positive integer, got %d", id).
			WithRemedy("run 'nomos mem list' to inspect valid numeric memory IDs")
	}
	rec, err := s.Get(id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, types.NewNomosError(types.ErrCodeValidationFailed, "memory #%d not found", id).
				WithRemedy("run 'nomos mem list' to inspect valid numeric memory IDs")
		}
		return nil, types.NewNomosError(types.ErrCodeSubstrate, "failed reading memory #%d: %v", id, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, uErr := s.db.Exec(`UPDATE memories SET status = ? WHERE id = ?`, string(StatusTombstoned), id); uErr != nil {
		return nil, types.NewNomosError(types.ErrCodeSubstrate, "failed dismissing memory #%d: %v", id, uErr)
	}
	rec.Status = StatusTombstoned
	return rec, nil
}

// RemoveTaskTrapBuffer deletes any transient gate-trap buffer file for an aborted or completed task.
func RemoveTaskTrapBuffer(repoRoot, taskKey string) {
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(taskKey) == "" {
		return
	}
	_ = os.Remove(trapBufferPath(repoRoot, taskKey))
	removeTaskRecallLedger(repoRoot, taskKey)
}

func isTransientTaskMemFile(name string) bool {
	if !strings.HasSuffix(name, ".json") {
		return false
	}
	return strings.HasPrefix(name, trapFilePrefix) || strings.HasPrefix(name, recallLedgerPrefix)
}

// SweepStaleTrapBuffers removes orphaned transient gate-trap JSON files older than maxAge.
func SweepStaleTrapBuffers(repoRoot string, maxAge time.Duration) int {
	if strings.TrimSpace(repoRoot) == "" {
		return 0
	}
	if maxAge <= 0 {
		maxAge = defaultTrapMaxAge
	}
	tmpDir := filepath.Join(repoRoot, ".tmp")
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return 0
	}
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	for _, e := range entries {
		if e.IsDir() || !isTransientTaskMemFile(e.Name()) {
			continue
		}
		if fi, iErr := e.Info(); iErr == nil && fi.ModTime().Before(cutoff) {
			if os.Remove(filepath.Join(tmpDir, e.Name())) == nil {
				removed++
			}
		}
	}
	return removed
}

func withDefaultStore(fn func(*Store) error) error {
	store, err := NewStore("")
	if err != nil {
		return err
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			return
		}
	}()
	return fn(store)
}

const initTopologyTopic = "init-topology"

// SeedRepositoryArchitectureBaseline idempotently persists a Day-0 KindArchitecture memory
// for repoRoot and supersedes stale init-topology entries when topology evolves (@intent task_lifecycle_cli_spec.md #Memory).
func SeedRepositoryArchitectureBaseline(repoRoot, summary string) error {
	cleanRoot := filepath.Clean(strings.TrimSpace(repoRoot))
	cleanSummary := strings.TrimSpace(summary)
	if cleanRoot == "" || cleanSummary == "" {
		return nil
	}
	if shouldSkipEphemeralTempSeed(cleanRoot) {
		return nil
	}
	repoID := strings.ToLower(filepath.Base(cleanRoot))
	if repoID == "" || repoID == "." {
		return nil
	}

	return withDefaultStore(func(store *Store) error {
		rec := &Memory{
			RepoID:  repoID,
			Kind:    KindArchitecture,
			Topic:   initTopologyTopic,
			Content: cleanSummary,
			TaskID:  "INIT",
			Status:  StatusActive,
		}
		if err := store.Save(rec); err != nil {
			return err
		}
		if rec.ID > 0 {
			store.supersedeOlderTopicArchitecture(repoID, initTopologyTopic, rec.ID)
		}
		return nil
	})
}

func shouldSkipEphemeralTempSeed(cleanRoot string) bool {
	if strings.TrimSpace(os.Getenv("NOMOS_HOME")) != "" {
		return false
	}
	tmpDir := filepath.Clean(os.TempDir())
	return tmpDir != "" && strings.HasPrefix(cleanRoot, tmpDir+string(filepath.Separator))
}

func (s *Store) supersedeOlderTopicArchitecture(repoID, topic string, newestID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	query := `UPDATE memories SET status = 'superseded', superseded_by = ?
	          WHERE kind = 'architecture' AND status = 'active' AND lower(repo_id) = lower(?) AND lower(topic) = lower(?) AND id != ?`
	if _, err := s.db.Exec(query, newestID, strings.TrimSpace(repoID), strings.TrimSpace(topic), newestID); err != nil {
		return
	}
}
