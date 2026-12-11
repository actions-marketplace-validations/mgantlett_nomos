// @intent software_physics_engine_spec.md
package session

import (
	"fmt"
	"time"
)

func buildSessionDetailWithLedger(rootOverride, repoRoot, sessionID string, activeWorktrees map[string]string) (*SessionDetail, error) {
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
		applyMetadataOverlay(&overlayDetail.AgentSession, readSessionMetadataFromDir(resolveSessionMetaDir(rootOverride), overlayDetail.ID))
		return overlayDetail, nil
	}
	return synthesizeLedgerBackedDetail(rootOverride, repoRoot, matchedLedgerID, overlayDetail, activeWorktrees), nil
}

func synthesizeLedgerBackedDetail(rootOverride, repoRoot, targetID string, overlay *SessionDetail, activeWorktrees map[string]string) *SessionDetail {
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
	detail := newSessionDetail(&baseSess, repoRoot)
	mergeLedgerAndOverlayDetail(detail, &rec, overlay, ledgerDir, repoRoot)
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

func mergeLedgerAndOverlayDetail(detail *SessionDetail, rec *HookLedgerRecord, overlay *SessionDetail, ledgerDir, repoRoot string) {
	touchMap := copyTouchMap(rec.FileTouches)
	for k, c := range rec.ToolsSummary {
		detail.ToolsSummary[k] += c
	}
	events := append([]SessionEvent(nil), rec.Events...)
	for _, child := range detail.ChildSessions {
		cRec := loadOrInitLedgerRecord(ledgerDir, child.ID, child.AgentType, child.LastActiveAt)
		mergeChildRecordIntoDetail(detail, &cRec, touchMap)
		events = appendChildEvents(events, child.ID, cRec.Events)
	}
	events = applyOverlayToDetail(detail, overlay, events)
	detail.FilesTouched = sortFileTouchMap(touchMap)
	detail.Events = events
	finalizeLedgerDetailMetrics(detail, overlay, repoRoot)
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

func appendChildEvents(events []SessionEvent, childID string, childEvents []SessionEvent) []SessionEvent {
	short := childID
	if len(short) > 8 {
		short = short[:8]
	}
	for _, ev := range childEvents {
		ev.Title = fmt.Sprintf("[subagent:%s] %s", short, ev.Title)
		events = append(events, ev)
	}
	if len(events) > maxHookLedgerEvents {
		events = events[len(events)-maxHookLedgerEvents:]
	}
	return events
}

func mergeOverlayPromptsAndThoughts(overlayEvents, ledgerEvents []SessionEvent) []SessionEvent {
	var merged []SessionEvent
	for _, ev := range overlayEvents {
		if ev.Type == "USER_REQUEST" || ev.Type == "THINKING" {
			merged = append(merged, ev)
		}
	}
	merged = append(merged, ledgerEvents...)
	if len(merged) > maxHookLedgerEvents {
		merged = merged[len(merged)-maxHookLedgerEvents:]
	}
	return merged
}

func finalizeLedgerDetailMetrics(detail *SessionDetail, overlay *SessionDetail, repoRoot string) {
	detail.Deliberation = ComputeDeliberationFromEvents(detail.Events)
	if overlay != nil && overlay.Deliberation != nil && overlay.Deliberation.ThinkingBytes > detail.Deliberation.ThinkingBytes {
		detail.Deliberation = overlay.Deliberation
	}
	trimDetailHistory(detail)
	syntheticLines := make([]string, 0, len(detail.Events))
	for _, ev := range detail.Events {
		syntheticLines = append(syntheticLines, fmt.Sprintf("%s %s %s", ev.Type, ev.Title, ev.Detail))
	}
	detail.Sentinel = EvaluateSentinel(detail, syntheticLines, repoRoot)
	detail.Trajectory = InferTrajectory(detail, syntheticLines)
}
