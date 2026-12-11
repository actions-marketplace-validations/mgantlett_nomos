package mem

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

type axiomScrubMutation struct {
	rec                   *Memory
	normTopic, newContent string
}
type axiomSupersedePair struct {
	ID      int `json:"id"`
	CanonID int `json:"canon_id"`
}
type conventionPromotionPlan struct {
	axKey            string
	fam              *conventionFamilyBucket
	existing, newRec *Memory
}

func (s *Store) withWriteTx(fn func(tx *sql.Tx) bool) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false
	}
	if !fn(tx) || tx.Commit() != nil {
		_ = tx.Rollback() // best-effort rollback on failed write tx
		return false
	}
	return true
}

func (s *Store) execIDBatch(ids []int, query string, prefixArgs ...any) bool {
	payload, err := json.Marshal(ids)
	if s == nil || len(ids) == 0 || err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, execErr := s.db.Exec(query, append(prefixArgs, string(payload))...)
	return execErr == nil
}

func (s *Store) dismissPitfallBatchTx(candidates []*Memory) []*Memory {
	ids, valid := make([]int, 0, len(candidates)), make([]*Memory, 0, len(candidates))
	for _, m := range candidates {
		if m != nil && m.ID > 0 {
			ids, valid = append(ids, m.ID), append(valid, m)
		}
	}
	const q = `UPDATE memories SET status = ? WHERE status IN (?, ?) AND id IN (SELECT value FROM json_each(?))`
	if !s.execIDBatch(ids, q, string(StatusTombstoned), string(StatusActive), string(StatusSuperseded)) {
		return nil
	}
	out := make([]*Memory, 0, len(valid))
	for _, m := range valid {
		cp := *m
		cp.Status = StatusTombstoned
		out = append(out, &cp)
	}
	return out
}

func (s *Store) retireCooledPitfallsBatchTx(ids []int) {
	filtered := make([]int, 0, len(ids))
	for _, id := range ids {
		if id > 0 {
			filtered = append(filtered, id)
		}
	}
	s.execIDBatch(filtered, `UPDATE memories SET status = 'superseded' WHERE status = 'active' AND id IN (SELECT value FROM json_each(?))`)
}

func (s *Store) applyAxiomDedupeBatchTx(scrubs []axiomScrubMutation, dups []axiomSupersedePair) int {
	if len(scrubs) == 0 && len(dups) == 0 {
		return 0
	}
	superseded := 0
	if !s.withWriteTx(func(tx *sql.Tx) bool {
		applyAxiomScrubBatchSQL(tx, scrubs)
		superseded = applySupersedeBatchSQL(tx, dups)
		return true
	}) {
		return 0
	}
	return superseded
}

func applyAxiomScrubBatchSQL(tx *sql.Tx, scrubs []axiomScrubMutation) {
	rows := make([]map[string]any, 0, len(scrubs))
	for _, sc := range scrubs {
		rows = append(rows, map[string]any{"id": sc.rec.ID, "topic": sc.normTopic, "content": sc.newContent})
	}
	payload, err := json.Marshal(rows)
	if len(rows) == 0 || err != nil {
		return
	}
	raw := string(payload)
	const q = `UPDATE memories SET topic = (SELECT json_extract(value, '$.topic') FROM json_each(?) WHERE json_extract(value, '$.id') = memories.id), content = (SELECT json_extract(value, '$.content') FROM json_each(?) WHERE json_extract(value, '$.id') = memories.id) WHERE id IN (SELECT json_extract(value, '$.id') FROM json_each(?))`
	if _, execErr := tx.Exec(q, raw, raw, raw); execErr == nil {
		for _, sc := range scrubs {
			sc.rec.Topic, sc.rec.Content = sc.normTopic, sc.newContent
		}
	}
}

func applySupersedeBatchSQL(tx *sql.Tx, pairs []axiomSupersedePair) int {
	valid := make([]axiomSupersedePair, 0, len(pairs))
	for _, p := range pairs {
		if p.ID > 0 {
			valid = append(valid, p)
		}
	}
	payload, err := json.Marshal(valid)
	if len(valid) == 0 || err != nil {
		return 0
	}
	raw := string(payload)
	const q = `UPDATE memories SET status = 'superseded', superseded_by = (SELECT json_extract(value, '$.canon_id') FROM json_each(?) WHERE json_extract(value, '$.id') = memories.id) WHERE status = 'active' AND id IN (SELECT json_extract(value, '$.id') FROM json_each(?))`
	if res, execErr := tx.Exec(q, raw, raw); execErr == nil {
		if n, rErr := res.RowsAffected(); rErr == nil {
			return int(n)
		}
	}
	return 0
}

func (s *Store) applyConventionPromotionsBatchTx(plans []conventionPromotionPlan, canonAxioms map[string]*Memory) (int, int) {
	if len(plans) == 0 {
		return 0, 0
	}
	toInsert, familiesUpdated, superseded := prepareNewAxiomRecords(plans), 0, 0
	if !s.withWriteTx(func(tx *sql.Tx) bool {
		if !insertAxiomsMultiRowTx(tx, toInsert) {
			return false
		}
		var pairs []axiomSupersedePair
		familiesUpdated, pairs = bindPromotedAxioms(plans, canonAxioms)
		superseded = applySupersedeBatchSQL(tx, pairs)
		return true
	}) {
		return 0, 0
	}
	return familiesUpdated, superseded
}

func prepareNewAxiomRecords(plans []conventionPromotionPlan) []*Memory {
	var out []*Memory
	now := time.Now().UTC()
	for i := range plans {
		m := plans[i].newRec
		if (plans[i].existing != nil && plans[i].existing.ID > 0) || m == nil || strings.TrimSpace(m.Content) == "" {
			continue
		}
		m.Kind, m.Status = NormalizeMemoryKind(m.Kind), StatusActive
		if m.CreatedAt.IsZero() {
			m.CreatedAt = now
		}
		if len(m.Embedding) == 0 {
			m.Embedding = GenerateDeterministicLocalVector(m.Content, DefaultEmbeddingDimension)
		}
		out = append(out, m)
	}
	return out
}

func insertAxiomsMultiRowTx(tx *sql.Tx, records []*Memory) bool {
	if len(records) == 0 {
		return true
	}
	rowsData := make([]map[string]any, 0, len(records))
	for _, m := range records {
		rowsData = append(rowsData, map[string]any{
			"r": strings.TrimSpace(m.RepoID), "k": string(m.Kind), "t": strings.TrimSpace(m.Topic),
			"c": strings.TrimSpace(m.Content), "ti": strings.ToUpper(strings.TrimSpace(m.TaskID)),
			"e": hex.EncodeToString(EncodeVector(m.Embedding)), "ca": m.CreatedAt.Format(time.RFC3339),
			"s": string(m.Status), "sb": m.SupersededBy, "ac": m.AccessCount,
		})
	}
	payload, err := json.Marshal(rowsData)
	if err != nil {
		return false
	}
	const q = `INSERT INTO memories (repo_id, kind, topic, content, task_id, embedding, created_at, status, superseded_by, access_count) SELECT json_extract(value, '$.r'), json_extract(value, '$.k'), json_extract(value, '$.t'), json_extract(value, '$.c'), json_extract(value, '$.ti'), unhex(json_extract(value, '$.e')), json_extract(value, '$.ca'), json_extract(value, '$.s'), json_extract(value, '$.sb'), json_extract(value, '$.ac') FROM json_each(?) RETURNING id`
	rows, qErr := tx.Query(q, string(payload))
	if qErr != nil {
		return false
	}
	defer func() { _ = rows.Close() }() // close SQLite RETURNING rows cursor
	for idx := 0; rows.Next() && idx < len(records); idx++ {
		var id int
		if sErr := rows.Scan(&id); sErr == nil {
			records[idx].ID = id
		}
	}
	return true
}

func bindPromotedAxioms(plans []conventionPromotionPlan, canonAxioms map[string]*Memory) (int, []axiomSupersedePair) {
	familiesUpdated, pairs := 0, []axiomSupersedePair(nil)
	for _, p := range plans {
		canonRec := p.existing
		if canonRec == nil || canonRec.ID <= 0 {
			canonRec = p.newRec
		}
		if canonRec != nil && canonRec.ID > 0 {
			canonAxioms[p.axKey], familiesUpdated = canonRec, familiesUpdated+1
			pairs = appendFamilySupersedePairs(pairs, p.fam.activeCards, canonRec.ID)
		}
	}
	return familiesUpdated, pairs
}

func appendFamilySupersedePairs(pairs []axiomSupersedePair, cards []*Memory, canonID int) []axiomSupersedePair {
	for _, c := range cards {
		if c != nil && c.ID > 0 {
			pairs = append(pairs, axiomSupersedePair{ID: c.ID, CanonID: canonID})
		}
	}
	return pairs
}
