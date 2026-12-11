// @intent mneme_memory_spec.md #RecallGuardrail
package mem

import (
	"path/filepath"
	"sort"
	"strings"
)

const (
	relationSupersededLineage = "superseded_lineage"
	relationTopicDeadEnd      = "topic_dead_end"
	maxGuardrailsPerResult    = 3
	maxLineageWalkHops        = 2
	maxRetentionChainHops     = 8
	guardrailSnippetMaxLen    = 110
	defaultGeneralTopicLower  = "general"
)

// RecallGuardrail summarizes a superseded ancestor or topic dead-end warning attached during recall (#RecallGuardrail).
type RecallGuardrail struct {
	MemoryID int        `json:"memory_id"`
	Kind     MemoryKind `json:"kind"`
	Relation string     `json:"relation"`
	Summary  string     `json:"summary"`
}

// guardrailIndex caches reverse SupersededBy edges and active topic-scoped dead-end/pitfall records.
type guardrailIndex struct {
	bySuccessor map[int][]*Memory
	byTopicWarn map[string][]*Memory
}

// attachRecallGuardrails enriches ranked SearchResult entries with superseded lineage and topic dead-end warnings.
// @intent mneme_memory_spec.md #SearchResult
func attachRecallGuardrails(results []*SearchResult, all []*Memory) {
	if len(results) == 0 || len(all) == 0 {
		return
	}
	idx := buildGuardrailIndex(all)
	for _, res := range results {
		if res == nil || res.Memory == nil {
			continue
		}
		res.Guardrails = collectResultGuardrails(res.Memory, idx)
	}
}

// buildGuardrailIndex indexes superseded ancestors by successor ID and active warnings by normalized topic.
func buildGuardrailIndex(all []*Memory) *guardrailIndex {
	idx := &guardrailIndex{
		bySuccessor: make(map[int][]*Memory),
		byTopicWarn: make(map[string][]*Memory),
	}
	for _, rec := range all {
		if rec == nil {
			continue
		}
		if rec.Status == StatusSuperseded && rec.SupersededBy > 0 {
			idx.bySuccessor[rec.SupersededBy] = append(idx.bySuccessor[rec.SupersededBy], rec)
			continue
		}
		if (rec.Status == StatusActive || rec.Status == "") && isWarningMemoryKind(rec.Kind) {
			if key := normalizeTopicKey(rec.Topic); key != "" {
				idx.byTopicWarn[key] = append(idx.byTopicWarn[key], rec)
			}
		}
	}
	for succID := range idx.bySuccessor {
		list := idx.bySuccessor[succID]
		sort.Slice(list, func(i, j int) bool { return list[i].ID > list[j].ID })
	}
	for tKey := range idx.byTopicWarn {
		list := idx.byTopicWarn[tKey]
		sort.Slice(list, func(i, j int) bool { return list[i].ID > list[j].ID })
	}
	return idx
}

// collectResultGuardrails gathers up to maxGuardrailsPerResult lineage and dead-end warnings for target.
func collectResultGuardrails(target *Memory, idx *guardrailIndex) []RecallGuardrail {
	seen := map[int]bool{target.ID: true}
	var out []RecallGuardrail
	targetSig := NormalizeMemorySignature(target.RepoID, target.Kind, target.Content)

	appendLineageGuardrails(target.ID, targetSig, idx, seen, &out)
	if len(out) < maxGuardrailsPerResult && isGuardrailEligibleKind(target.Kind) {
		appendTopicDeadEndGuardrails(target, idx, seen, &out)
	}
	return out
}

// appendLineageGuardrails walks up to maxLineageWalkHops backward along SupersededBy while skipping duplicate clones.
func appendLineageGuardrails(startID int, targetSig string, idx *guardrailIndex, seen map[int]bool, out *[]RecallGuardrail) {
	frontier := []int{startID}
	for hop := 0; hop < maxLineageWalkHops && len(frontier) > 0 && len(*out) < maxGuardrailsPerResult; hop++ {
		var next []int
		for _, curID := range frontier {
			for _, anc := range idx.bySuccessor[curID] {
				if seen[anc.ID] {
					continue
				}
				seen[anc.ID] = true
				next = append(next, anc.ID)
				if NormalizeMemorySignature(anc.RepoID, anc.Kind, anc.Content) == targetSig {
					continue
				}
				*out = append(*out, RecallGuardrail{
					MemoryID: anc.ID,
					Kind:     anc.Kind,
					Relation: relationSupersededLineage,
					Summary:  formatSnippet(anc.Content, guardrailSnippetMaxLen),
				})
				if len(*out) >= maxGuardrailsPerResult {
					return
				}
			}
		}
		frontier = next
	}
}

// appendTopicDeadEndGuardrails attaches same-repo active dead_end and pitfall warnings matching target.Topic.
func appendTopicDeadEndGuardrails(target *Memory, idx *guardrailIndex, seen map[int]bool, out *[]RecallGuardrail) {
	tKey := normalizeTopicKey(target.Topic)
	if tKey == "" {
		return
	}
	for _, cand := range idx.byTopicWarn[tKey] {
		if seen[cand.ID] || !sameOrGlobalRepo(target.RepoID, cand.RepoID) {
			continue
		}
		seen[cand.ID] = true
		*out = append(*out, RecallGuardrail{
			MemoryID: cand.ID,
			Kind:     cand.Kind,
			Relation: relationTopicDeadEnd,
			Summary:  formatSnippet(cand.Content, guardrailSnippetMaxLen),
		})
		if len(*out) >= maxGuardrailsPerResult {
			return
		}
	}
}

// isProtectedEvolvedLineageIDSet identifies superseded ancestors whose SupersededBy chain reaches a distinct active record.
// @intent mneme_memory_spec.md #MaintainReport
func isProtectedEvolvedLineageIDSet(all []*Memory) map[int]bool {
	byID := make(map[int]*Memory, len(all))
	for _, rec := range all {
		if rec != nil {
			byID[rec.ID] = rec
		}
	}
	protected := make(map[int]bool)
	for _, rec := range all {
		if rec == nil || rec.Status != StatusSuperseded || rec.SupersededBy <= 0 {
			continue
		}
		if term := resolveActiveLineageTerminal(rec, byID); term != nil {
			if NormalizeMemorySignature(rec.RepoID, rec.Kind, rec.Content) != NormalizeMemorySignature(term.RepoID, term.Kind, term.Content) {
				protected[rec.ID] = true
			}
		}
	}
	return protected
}

// resolveActiveLineageTerminal follows SupersededBy pointers up to maxRetentionChainHops to locate an active successor.
func resolveActiveLineageTerminal(start *Memory, byID map[int]*Memory) *Memory {
	cur := start
	visited := map[int]bool{start.ID: true}
	for hop := 0; hop < maxRetentionChainHops && cur.SupersededBy > 0; hop++ {
		next := byID[cur.SupersededBy]
		if next == nil || visited[next.ID] {
			return nil
		}
		if next.Status == StatusActive || next.Status == "" {
			return next
		}
		if next.Status != StatusSuperseded {
			return nil
		}
		visited[next.ID] = true
		cur = next
	}
	return nil
}

// isWarningMemoryKind reports whether k represents a dead_end or statutory pitfall warning.
func isWarningMemoryKind(k MemoryKind) bool {
	norm := NormalizeMemoryKind(k)
	return norm == KindDeadEnd || norm == KindPitfall
}

// isGuardrailEligibleKind reports whether recalled kind k should receive same-topic dead_end guardrails.
func isGuardrailEligibleKind(k MemoryKind) bool {
	switch NormalizeMemoryKind(k) {
	case KindDecision, KindAxiom, KindArchitecture, KindPattern, KindReflection:
		return true
	default:
		return false
	}
}

// normalizeTopicKey canonicalizes non-generic memory topics for guardrail matching.
func normalizeTopicKey(topic string) string {
	norm := strings.ToLower(strings.TrimSpace(topic))
	if norm == "" || norm == defaultGeneralTopicLower {
		return ""
	}
	return norm
}

// sameOrGlobalRepo reports whether candidateRepo applies to targetRepo during repository-scoped recall.
func sameOrGlobalRepo(targetRepo, candidateRepo string) bool {
	t := strings.ToLower(strings.TrimSpace(targetRepo))
	c := strings.ToLower(strings.TrimSpace(candidateRepo))
	if t == "" || c == "" || c == defaultGlobalRepoTag {
		return true
	}
	return t == c
}

// RecallRepoAxiomsReadOnly retrieves up to limit active repository-scoped axioms without incrementing access_count (@intent: #Memory).
func RecallRepoAxiomsReadOnly(repoRoot, queryHint string, touchedFiles []string, limit int) []string {
	return recallRepoAxiomsWithTask(repoRoot, "", queryHint, touchedFiles, limit, false)
}

// RecallRepoAxiomsForTask retrieves up to limit active repository-scoped axioms and reinforces each at most once per taskKey (@intent: #Memory).
func RecallRepoAxiomsForTask(repoRoot, taskKey, queryHint string, touchedFiles []string, limit int) []string {
	return recallRepoAxiomsWithTask(repoRoot, taskKey, queryHint, touchedFiles, limit, true)
}

// recallRepoAxiomsWithTask ranks active KindAxiom memories partitioned to repoRoot and optionally records task access.
func recallRepoAxiomsWithTask(repoRoot, taskKey, queryHint string, touchedFiles []string, limit int, recordAccess bool) []string {
	if strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	if limit <= 0 {
		limit = 2
	}
	store, err := NewStore("")
	if err != nil {
		return nil
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			// closed
		}
	}()

	all, err := store.ListAll()
	if err != nil {
		return nil
	}
	repoID := strings.ToLower(filepath.Base(filepath.Clean(repoRoot)))
	candidates := filterActiveRepoAxioms(all, repoID)
	if len(candidates) == 0 {
		return nil
	}
	combinedHint := buildAxiomQueryHint(queryHint, touchedFiles)
	rankRepoAxioms(candidates, combinedHint)
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return collectRecalledAxiomContents(store, repoRoot, taskKey, candidates, recordAccess)
}

// filterActiveRepoAxioms returns active KindAxiom records strictly matching repoID.
func filterActiveRepoAxioms(all []*Memory, repoID string) []*Memory {
	var out []*Memory
	for _, m := range all {
		if m == nil || m.Kind != KindAxiom || m.Status != StatusActive {
			continue
		}
		if strings.ToLower(strings.TrimSpace(m.RepoID)) == repoID {
			out = append(out, m)
		}
	}
	return out
}

// buildAxiomQueryHint joins task title and modified path tokens into a lexical/subword ranking query.
func buildAxiomQueryHint(queryHint string, touchedFiles []string) string {
	parts := make([]string, 0, 1+len(touchedFiles))
	if trimmed := strings.TrimSpace(queryHint); trimmed != "" {
		parts = append(parts, trimmed)
	}
	for _, f := range touchedFiles {
		if clean := strings.TrimSpace(filepath.ToSlash(f)); clean != "" {
			parts = append(parts, clean)
		}
	}
	return strings.Join(parts, " ")
}

// rankRepoAxioms orders candidate repo axioms by query similarity, reinforcement, and recency.
func rankRepoAxioms(candidates []*Memory, combinedHint string) {
	var queryEmb []float32
	if combinedHint != "" {
		if emb, err := GenerateEmbedding(combinedHint); err == nil {
			queryEmb = emb
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if len(queryEmb) > 0 {
			iSim := CombinedScore(combinedHint, queryEmb, candidates[i].Topic+" "+candidates[i].Content, candidates[i].Embedding)
			jSim := CombinedScore(combinedHint, queryEmb, candidates[j].Topic+" "+candidates[j].Content, candidates[j].Embedding)
			if iSim != jSim {
				return iSim > jSim
			}
		}
		if candidates[i].AccessCount != candidates[j].AccessCount {
			return candidates[i].AccessCount > candidates[j].AccessCount
		}
		return candidates[i].ID > candidates[j].ID
	})
}

// collectRecalledAxiomContents extracts axiom text and reinforces access_count at most once per (taskKey, axiomID).
func collectRecalledAxiomContents(store *Store, repoRoot, taskKey string, candidates []*Memory, recordAccess bool) []string {
	out := make([]string, 0, len(candidates))
	hasTask := strings.TrimSpace(taskKey) != ""
	for _, c := range candidates {
		if recordAccess && hasTask && shouldRecordTaskAccess(repoRoot, taskKey, c.ID) {
			if aErr := store.RecordAccess(c.ID); aErr != nil {
				// best effort
			}
		}
		out = append(out, annotateStaleAxiomContent(repoRoot, c))
	}
	return out
}
