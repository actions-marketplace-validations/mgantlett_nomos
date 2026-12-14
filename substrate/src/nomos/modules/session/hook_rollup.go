// @intent software_physics_engine_spec.md
package session

import (
	"sort"
	"time"
)

func mergeAndRollupSessions(rootOverride, repoRoot string, providerSessions []AgentSession, activeWorktrees map[string]string) []AgentSession {
	ledgerDir := resolveSessionLedgerDir(rootOverride)
	metaDir := resolveSessionMetaDir(rootOverride)
	records := loadAllLedgerRecords(ledgerDir)

	overlayByID := indexProviderOverlays(providerSessions)
	recByID := make(map[string]*HookLedgerRecord, len(records))
	sessByID := make(map[string]*AgentSession, len(records)+len(overlayByID))
	for i := range records {
		rec := &records[i]
		recByID[rec.ID] = rec
		built := buildSessionFromLedger(rec, overlayByID[rec.ID], repoRoot, activeWorktrees)
		applyMetadataOverlay(&built, readSessionMetadataFromDir(metaDir, built.ID))
		sessByID[built.ID] = &built
	}
	for id, ps := range overlayByID {
		if _, exists := sessByID[id]; !exists {
			copied := ps
			applyMetadataOverlay(&copied, readSessionMetadataFromDir(metaDir, copied.ID))
			sessByID[id] = &copied
		}
	}

	bindExplicitTranscriptSubagents(rootOverride, sessByID)
	inferSubagentParentLinks(sessByID, recByID)
	out := rollupAndCollapseHierarchy(sessByID, recByID)
	sortSessionsByActive(out)
	return out
}

func indexProviderOverlays(providerSessions []AgentSession) map[string]AgentSession {
	overlayByID := make(map[string]AgentSession, len(providerSessions))
	for _, ps := range providerSessions {
		if prev, exists := overlayByID[ps.ID]; !exists || ps.LastActiveAt.After(prev.LastActiveAt) {
			overlayByID[ps.ID] = ps
		}
	}
	return overlayByID
}

func buildSessionFromLedger(rec *HookLedgerRecord, overlay AgentSession, repoRoot string, activeWorktrees map[string]string) AgentSession {
	primaryTask := firstLedgerOrOverlayTask(rec.TaskKeys, overlay.TaskKey)
	wtCand := firstNonEmptyString(rec.WorktreePath, overlay.WorktreePath)
	wtPath, resolvedKey, basePhase := resolveLedgerWorktreePhase(primaryTask, wtCand, rec, activeWorktrees)
	taskKeys := rec.TaskKeys
	if resolvedKey != "" {
		taskKeys = prependUniqueTaskKey(resolvedKey, taskKeys)
	}
	s := AgentSession{
		ID:               rec.ID,
		Name:             overlay.Name,
		AgentType:        chooseAgentType(rec.AgentType, overlay.AgentType),
		TaskKey:          resolvedKey,
		TaskKeys:         taskKeys,
		WorktreePath:     wtPath,
		Repo:             chooseSessionRepo(rec.Repo, overlay.Repo, wtPath, repoRoot),
		Phase:            basePhase,
		TurnCount:        maxInt(rec.TurnCount, overlay.TurnCount),
		ToolCallCount:    maxInt(rec.ToolCallCount, overlay.ToolCallCount),
		LastActiveAt:     newerTime(rec.LastActiveAt, overlay.LastActiveAt),
		RecentSummary:    overlay.RecentSummary,
		ParentSessionID:  rec.ParentSessionID,
		SubagentCount:    rec.SpawnedSubagents,
		FilesEditedCount: len(rec.EditedFiles),
		GateBlocked:      rec.GateBlocked,
		UnboundReads:     computeLedgerUnboundReads(rec, wtPath, resolvedKey),
	}
	applyTurnLifecycleFields(&s, rec, 0)
	return s
}

func firstLedgerOrOverlayTask(keys []string, fallback string) string {
	if len(keys) > 0 {
		return keys[0]
	}
	return fallback
}

func firstNonEmptyString(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if b > a {
		return b
	}
	return a
}

func newerTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func resolveLedgerWorktreePhase(taskKey, wtCand string, rec *HookLedgerRecord, activeWorktrees map[string]string) (string, string, string) {
	wtPath, resolvedKey, phase := resolveSessionWorktree(taskKey, wtCand, activeWorktrees)
	if wtPath == "" && wtCand != "" && !rec.Synced && isDirPath(wtCand) {
		wtPath = wtCand
		if resolvedKey == "" {
			resolvedKey = taskKeyRegex.FindString(wtCand)
		}
		phase = "EDIT"
	}
	if wtPath != "" && rec.VerifiedPass {
		phase = "REVIEW"
	} else if wtPath == "" && rec.Synced {
		phase = "SYNCED"
	}
	return wtPath, resolvedKey, phase
}

func chooseAgentType(ledgerType, overlayType string) string {
	if overlayType != "" && (ledgerType == "" || ledgerType == "Tier 1 Agent") {
		return overlayType
	}
	if ledgerType != "" {
		return ledgerType
	}
	return "Tier 1 Agent"
}

func chooseSessionRepo(ledgerRepo, overlayRepo, wtPath, repoRoot string) string {
	if ledgerRepo != "" {
		return ledgerRepo
	}
	if overlayRepo != "" {
		return overlayRepo
	}
	return detectSessionRepo(wtPath, "", repoRoot)
}

func computeLedgerUnboundReads(rec *HookLedgerRecord, wtPath, taskKey string) int {
	if wtPath != "" || taskKey != "" || rec.Synced {
		return 0
	}
	return rec.UnboundReads
}

func applyTurnLifecycleFields(s *AgentSession, rec *HookLedgerRecord, activeChildren int) {
	s.ActiveSubagents = activeChildren
	if activeChildren > 0 {
		s.Status = "ACTIVE"
		s.TurnState = TurnStateRunningSubagents
		s.AwaitingOperator = false
		s.AwaitingQuestion = false
		if s.Phase == "IDLE" {
			s.Phase = "REVIEW"
		}
		return
	}
	status, finalPhase := calculateSessionStatus(s.LastActiveAt, s.Phase)
	s.Status = status
	s.Phase = finalPhase
	if rec == nil || status == "COMPLETED" {
		s.TurnState = status
		return
	}
	if rec.AwaitingQuestion {
		s.TurnState = TurnStateAwaitingQuestion
		s.AwaitingQuestion = true
		s.AwaitingOperator = true
		return
	}
	if rec.SelfStopped {
		s.TurnState = TurnStateAwaitingOperator
		s.AwaitingOperator = true
		s.AwaitingQuestion = false
		return
	}
	s.TurnState = status
	s.AwaitingOperator = false
	s.AwaitingQuestion = false
}

func inferSubagentParentLinks(sessByID map[string]*AgentSession, recByID map[string]*HookLedgerRecord) {
	bindExplicitSpawnedChildren(sessByID, recByID)
	bindSharedWorktreeChildren(sessByID, recByID)
	bindDelegationWindowChildren(sessByID, recByID)
}

func bindExplicitSpawnedChildren(sessByID map[string]*AgentSession, recByID map[string]*HookLedgerRecord) {
	for parentID, rec := range recByID {
		for _, childID := range rec.SpawnedChildIDs {
			if child, ok := sessByID[childID]; ok && childID != parentID && child.ParentSessionID == "" {
				child.ParentSessionID = parentID
			}
		}
	}
}

func bindSharedWorktreeChildren(sessByID map[string]*AgentSession, recByID map[string]*HookLedgerRecord) {
	byGroup := make(map[string][]*AgentSession)
	for _, s := range sessByID {
		groupKey := s.WorktreePath
		if groupKey == "" && s.TaskKey != "" {
			groupKey = s.Repo + ":" + s.TaskKey
		}
		if groupKey != "" {
			byGroup[groupKey] = append(byGroup[groupKey], s)
		}
	}
	for _, members := range byGroup {
		if len(members) >= 2 {
			linkWorktreeMemberGroup(members, recByID)
		}
	}
}

func linkWorktreeMemberGroup(members []*AgentSession, recByID map[string]*HookLedgerRecord) {
	root := pickPrimaryWorktreeParent(members, recByID)
	for _, cand := range members {
		if cand.ID != root.ID && cand.ParentSessionID == "" && isLikelyChildCandidate(cand, root, recByID) {
			cand.ParentSessionID = root.ID
		}
	}
}

func pickPrimaryWorktreeParent(members []*AgentSession, recByID map[string]*HookLedgerRecord) *AgentSession {
	sorted := append([]*AgentSession(nil), members...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if (a.ParentSessionID == "") != (b.ParentSessionID == "") {
			return a.ParentSessionID == ""
		}
		aDel, bDel := hasDelegationSignal(a, recByID[a.ID]), hasDelegationSignal(b, recByID[b.ID])
		if aDel != bDel {
			return aDel
		}
		if (a.RecentSummary != "") != (b.RecentSummary != "") {
			return a.RecentSummary != ""
		}
		return sessionStartTime(a, recByID[a.ID]).Before(sessionStartTime(b, recByID[b.ID]))
	})
	return sorted[0]
}

func hasDelegationSignal(s *AgentSession, rec *HookLedgerRecord) bool {
	return s.SubagentCount > 0 || (rec != nil && rec.SpawnedSubagents > 0)
}

func sessionStartTime(s *AgentSession, rec *HookLedgerRecord) time.Time {
	if rec != nil && !rec.StartedAt.IsZero() {
		return rec.StartedAt
	}
	return s.LastActiveAt
}

func isLikelyChildCandidate(cand, root *AgentSession, recByID map[string]*HookLedgerRecord) bool {
	if hasDelegationSignal(root, recByID[root.ID]) {
		return true
	}
	return cand.RecentSummary == "" && recByID[cand.ID] != nil
}

func bindDelegationWindowChildren(sessByID map[string]*AgentSession, recByID map[string]*HookLedgerRecord) {
	for parentID, pRec := range recByID {
		parentSess := sessByID[parentID]
		if !isEligibleDelegationParent(parentSess, pRec) {
			continue
		}
		attachWindowCandidates(parentSess, pRec, sessByID, recByID)
	}
}

func isEligibleDelegationParent(parentSess *AgentSession, pRec *HookLedgerRecord) bool {
	return parentSess != nil && parentSess.ParentSessionID == "" && pRec.SpawnedSubagents > 0 && !pRec.LastDelegationAt.IsZero()
}

func attachWindowCandidates(parentSess *AgentSession, pRec *HookLedgerRecord, sessByID map[string]*AgentSession, recByID map[string]*HookLedgerRecord) {
	for candID, cRec := range recByID {
		cand := sessByID[candID]
		if cand == nil || candID == parentSess.ID || cand.ParentSessionID != "" || cand.RecentSummary != "" {
			continue
		}
		delta := cRec.StartedAt.Sub(pRec.LastDelegationAt)
		if cand.Repo == parentSess.Repo && delta >= -5*time.Second && delta <= 2*time.Minute {
			cand.ParentSessionID = parentSess.ID
		}
	}
}

func rollupAndCollapseHierarchy(sessByID map[string]*AgentSession, recByID map[string]*HookLedgerRecord) []AgentSession {
	childrenByParent := make(map[string][]AgentSession)
	collapsedChild := make(map[string]bool)
	for _, s := range sessByID {
		pID := s.ParentSessionID
		if pID != "" && pID != s.ID && sessByID[pID] != nil && sessByID[pID].ParentSessionID != s.ID {
			childrenByParent[pID] = append(childrenByParent[pID], *s)
			collapsedChild[s.ID] = true
		}
	}
	var out []AgentSession
	for id, s := range sessByID {
		if collapsedChild[id] {
			continue
		}
		parent := *s
		if kids := childrenByParent[id]; len(kids) > 0 {
			applyChildrenRollup(&parent, kids, recByID)
		}
		out = append(out, parent)
	}
	return out
}

func applyChildrenRollup(parent *AgentSession, kids []AgentSession, recByID map[string]*HookLedgerRecord) {
	sortSessionsByActive(kids)
	editedSet := collectEditedFilesSet(recByID[parent.ID])
	activeKids := 0
	for _, k := range kids {
		mergeSingleChildIntoParent(parent, k, recByID[k.ID], editedSet)
		if isActivelyRunningChild(k, recByID[k.ID]) {
			activeKids++
		}
	}
	parent.FilesEditedCount = maxInt(parent.FilesEditedCount, len(editedSet))
	parent.SubagentCount = maxInt(parent.SubagentCount, len(kids))
	parent.ChildSessions = kids
	applyTurnLifecycleFields(parent, recByID[parent.ID], activeKids)
}

func mergeSingleChildIntoParent(parent *AgentSession, k AgentSession, kRec *HookLedgerRecord, editedSet map[string]bool) {
	parent.LastActiveAt = newerTime(parent.LastActiveAt, k.LastActiveAt)
	parent.ToolCallCount += k.ToolCallCount
	parent.WorktreePath = firstNonEmptyString(parent.WorktreePath, k.WorktreePath)
	parent.TaskKey = firstNonEmptyString(parent.TaskKey, k.TaskKey)
	for _, tk := range k.TaskKeys {
		parent.TaskKeys = appendBoundedString(parent.TaskKeys, tk, 16)
	}
	for f := range collectEditedFilesSet(kRec) {
		editedSet[f] = true
	}
	if k.GateBlocked {
		parent.GateBlocked = true
	}
}

func collectEditedFilesSet(rec *HookLedgerRecord) map[string]bool {
	out := make(map[string]bool)
	if rec == nil {
		return out
	}
	for _, f := range rec.EditedFiles {
		out[f] = true
	}
	return out
}

func isActivelyRunningChild(child AgentSession, rec *HookLedgerRecord) bool {
	if time.Since(child.LastActiveAt) >= 15*time.Minute {
		return false
	}
	return rec == nil || !rec.SelfStopped
}
