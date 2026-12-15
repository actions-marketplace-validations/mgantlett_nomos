// @intent software_physics_engine_spec.md
package session

import (
	"fmt"
	"time"
)

func buildSessionDetailWithLedger(rootOverride, repoRoot, sessionID string, activeWorktrees map[string]string, eventLimit int) (*SessionDetail, error) {
	ledgerDir := resolveSessionLedgerDir(rootOverride)
	matchedLedgerID := matchLedgerSessionID(ledgerDir, sessionID)
	var overlayDetail *SessionDetail
	for _, p := range DefaultProviders(rootOverride) {
		if d, err := p.GetDetail(sessionID, repoRoot, activeWorktrees); err == nil && d != nil {
			overlayDetail = d
			break
		}
	}
	if matchedLedgerID == "" && overlayDetail == nil {
		return nil, fmt.Errorf("session %q not found across supported Tier 1 agent providers", sessionID)
	}
	if matchedLedgerID == "" {
		allSessions := discoverRawProviderSessions(rootOverride, repoRoot, activeWorktrees)
		rolled := mergeAndRollupSessions(rootOverride, repoRoot, allSessions, activeWorktrees)
		if rolledMatch := findSessionOrChildByID(rolled, overlayDetail.ID); rolledMatch.ID != "" {
			overlayDetail.ParentSessionID = rolledMatch.ParentSessionID
			overlayDetail.SubagentRole = rolledMatch.SubagentRole
			overlayDetail.SubagentCount = rolledMatch.SubagentCount
			overlayDetail.ActiveSubagents = rolledMatch.ActiveSubagents
			overlayDetail.ChildSessions = rolledMatch.ChildSessions
		}
		applyMetadataOverlay(&overlayDetail.AgentSession, readSessionMetadataFromDir(resolveSessionMetaDir(rootOverride), overlayDetail.ID))
		applyDetailEventLimit(overlayDetail, eventLimit)
		return overlayDetail, nil
	}
	return synthesizeLedgerBackedDetail(rootOverride, repoRoot, matchedLedgerID, overlayDetail, activeWorktrees, eventLimit), nil
}

func synthesizeLedgerBackedDetail(rootOverride, repoRoot, targetID string, overlay *SessionDetail, activeWorktrees map[string]string, eventLimit int) *SessionDetail {
	allSessions := discoverRawProviderSessions(rootOverride, repoRoot, activeWorktrees)
	rolled := mergeAndRollupSessions(rootOverride, repoRoot, allSessions, activeWorktrees)
	baseSess := findSessionOrChildByID(rolled, targetID)
	ledgerDir := resolveSessionLedgerDir(rootOverride)
	rec := loadOrInitLedgerRecord(ledgerDir, targetID, baseSess.AgentType, time.Now().UTC())
	if baseSess.ID == "" {
		var ov AgentSession
		if overlay != nil {
			ov = overlay.AgentSession
		}
		baseSess = buildSessionFromLedger(&rec, ov, repoRoot, activeWorktrees)
		applyMetadataOverlay(&baseSess, readSessionMetadataFromDir(resolveSessionMetaDir(rootOverride), baseSess.ID))
	}
	if overlay != nil && overlay.TurnCount > baseSess.TurnCount {
		baseSess.TurnCount = overlay.TurnCount
	}
	detail := newSessionDetail(&baseSess, repoRoot)
	mergeLedgerAndOverlayDetail(detail, &rec, overlay, ledgerDir, repoRoot, eventLimit)
	return detail
}

func findSessionOrChildByID(sessions []AgentSession, id string) AgentSession {
	for _, s := range sessions {
		if s.ID == id {
			return s
		}
		for _, c := range s.ChildSessions {
			if c.ID == id {
				return c
			}
		}
	}
	return AgentSession{}
}

func mergeLedgerAndOverlayDetail(detail *SessionDetail, rec *HookLedgerRecord, overlay *SessionDetail, ledgerDir, repoRoot string, eventLimit int) {
	touchMap := copyTouchMap(rec.FileTouches)
	for k, c := range rec.ToolsSummary {
		detail.ToolsSummary[k] += c
	}
	events := append([]SessionEvent(nil), rec.Events...)
	for _, child := range detail.ChildSessions {
		cRec := loadOrInitLedgerRecord(ledgerDir, child.ID, child.AgentType, child.LastActiveAt)
		mergeChildRecordIntoDetail(detail, &cRec, touchMap)
		events = appendChildEvents(events, child.ID, child.SubagentRole, cRec.Events)
	}
	events = applyOverlayToDetail(detail, overlay, events)
	detail.FilesTouched = sortFileTouchMap(touchMap)
	detail.Events = events
	finalizeLedgerDetailMetrics(detail, overlay, repoRoot, eventLimit)
}

func copyTouchMap(src map[string]SessionFileTouch) map[string]SessionFileTouch {
	out := make(map[string]SessionFileTouch, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func mergeChildRecordIntoDetail(detail *SessionDetail, cRec *HookLedgerRecord, touchMap map[string]SessionFileTouch) {
	for k, c := range cRec.ToolsSummary {
		detail.ToolsSummary[k] += c
	}
	for k, v := range cRec.FileTouches {
		mergeTouchEntry(touchMap, k, v)
	}
}

func applyOverlayToDetail(detail *SessionDetail, overlay *SessionDetail, ledgerEvents []SessionEvent) []SessionEvent {
	if overlay == nil {
		return ledgerEvents
	}
	detail.RecentPrompts = overlay.RecentPrompts
	if len(detail.ToolsSummary) == 0 {
		detail.ToolsSummary = overlay.ToolsSummary
	}
	if len(overlay.Events) == 0 {
		return ledgerEvents
	}
	return mergeOverlayPromptsAndThoughts(overlay.Events, ledgerEvents)
}

func mergeTouchEntry(dst map[string]SessionFileTouch, path string, incoming SessionFileTouch) {
	cur, ok := dst[path]
	if !ok {
		dst[path] = incoming
		return
	}
	cur.Count += incoming.Count
	if cur.Action == TouchActionRead && incoming.Action != TouchActionRead {
		cur.Action = incoming.Action
	}
	dst[path] = cur
}

func appendChildEvents(events []SessionEvent, childID, childRole string, childEvents []SessionEvent) []SessionEvent {
	label := childRole
	if label == "" {
		label = childID
		if len(label) > 8 {
			label = label[:8]
		}
	}
	for _, ev := range childEvents {
		ev.Title = fmt.Sprintf("[subagent:%s] %s", label, ev.Title)
		ev.SubagentID = childID
		events = append(events, ev)
	}
	return events
}

func mergeOverlayPromptsAndThoughts(overlayEvents, ledgerEvents []SessionEvent) []SessionEvent {
	enrichedLedger := enrichLedgerToolEvents(ledgerEvents, overlayEvents)
	merged := make([]SessionEvent, 0, len(enrichedLedger)+len(overlayEvents))
	hasFullOverlayTools := countToolEvents(overlayEvents) > countParentToolEvents(enrichedLedger)
	for _, ev := range overlayEvents {
		if isDialogueEventType(ev.Type) || (hasFullOverlayTools && ev.Type == eventTypeToolCall) {
			merged = append(merged, ev)
		}
	}
	if !hasFullOverlayTools {
		merged = append(merged, enrichedLedger...)
	} else {
		for _, ev := range enrichedLedger {
			if ev.SubagentID != "" {
				merged = append(merged, ev)
			}
		}
	}
	sortSessionEventsByTime(merged)
	return merged
}

func finalizeLedgerDetailMetrics(detail *SessionDetail, overlay *SessionDetail, repoRoot string, eventLimit int) {
	detail.Deliberation = ComputeDeliberationFromEvents(detail.Events)
	if overlay != nil && overlay.Deliberation != nil && overlay.Deliberation.ThinkingBytes > detail.Deliberation.ThinkingBytes {
		detail.Deliberation = overlay.Deliberation
	}
	applyDetailEventLimit(detail, eventLimit)
	syntheticLines := make([]string, 0, len(detail.Events))
	for _, ev := range detail.Events {
		syntheticLines = append(syntheticLines, fmt.Sprintf("%s %s %s", ev.Type, ev.Title, ev.Detail))
	}
	detail.Sentinel = EvaluateSentinel(detail, syntheticLines, repoRoot)
	detail.Trajectory = InferTrajectory(detail, syntheticLines)
}
