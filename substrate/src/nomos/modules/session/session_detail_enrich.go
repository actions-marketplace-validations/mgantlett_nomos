// @intent software_physics_engine_spec.md
package session

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	maxEventBodyChars   = 2400
	maxPatchPreviewLine = 320
	eventTypeToolCall   = "TOOL_CALL"
)

var subagentConvIDRe = regexp.MustCompile(`"conversationId"\s*:\s*"([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})"`)

func isDialogueEventType(eventType string) bool {
	return eventType == "USER_REQUEST" || eventType == "THINKING" || eventType == "MODEL_REPLY"
}

func boundEventText(raw string, maxLen int) string {
	clean := strings.TrimSpace(raw)
	if maxLen <= 3 || len(clean) <= maxLen {
		return clean
	}
	return clean[:maxLen-3] + "..."
}

func populateDetailFromLinesEnriched(detail *SessionDetail, lines []string, eventLimit int) {
	var pendingToolIndices []int
	for _, raw := range lines {
		var item transcriptLine
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			continue
		}
		pendingToolIndices = processEnrichedDetailItem(detail, &item, pendingToolIndices)
	}
	detail.Deliberation = ComputeDeliberationFromEvents(detail.Events)
	applyDetailEventLimit(detail, eventLimit)
}

func processEnrichedDetailItem(detail *SessionDetail, item *transcriptLine, pendingTools []int) []int {
	if item.Type == "USER_INPUT" {
		appendUserRequestEvent(detail, item.CreatedAt, item.Content)
		return nil
	}
	if item.Type == "GENERIC" && item.Source == "MODEL" {
		return attachGenericOutputToPending(detail, item.Content, pendingTools)
	}
	if item.Type == "SYSTEM_MESSAGE" || item.Type == "CHECKPOINT" {
		return pendingTools
	}
	if item.Thinking != "" {
		detail.Events = append(detail.Events, SessionEvent{
			Type:      "THINKING",
			Timestamp: item.CreatedAt,
			Title:     "Agent Deliberation",
			Detail:    boundEventText(item.Thinking, maxEventBodyChars),
		})
	}
	nextPending := appendEnrichedToolCalls(detail, item)
	if reply := strings.TrimSpace(item.Content); reply != "" && !strings.HasPrefix(reply, "<") {
		detail.Events = append(detail.Events, SessionEvent{
			Type:      "MODEL_REPLY",
			Timestamp: item.CreatedAt,
			Title:     cleanSummary(reply),
			Detail:    boundEventText(reply, maxEventBodyChars),
		})
	}
	return nextPending
}

func appendEnrichedToolCalls(detail *SessionDetail, item *transcriptLine) []int {
	var pending []int
	for i := range item.ToolCalls {
		tc := &item.ToolCalls[i]
		if tc.Name == "" {
			continue
		}
		detail.ToolsSummary[tc.Name]++
		if !isSignificantTool(tc.Name) {
			continue
		}
		ev := SessionEvent{
			Type:      eventTypeToolCall,
			Timestamp: item.CreatedAt,
			Title:     extractEnrichedToolTitle(tc),
			Detail:    extractToolDetail(tc),
			Output:    extractToolPatchPreview(tc),
			Tool:      tc.Name,
			IsError:   item.Status == "ERROR",
		}
		detail.Events = append(detail.Events, ev)
		pending = append(pending, len(detail.Events)-1)
	}
	return pending
}

func attachGenericOutputToPending(detail *SessionDetail, content string, pending []int) []int {
	if len(pending) == 0 {
		return nil
	}
	idx := pending[0]
	rest := pending[1:]
	if idx < 0 || idx >= len(detail.Events) {
		return rest
	}
	ev := &detail.Events[idx]
	if ev.Tool == "invoke_subagent" {
		if cid := extractSubagentIDFromOutput(content); cid != "" {
			ev.SubagentID = cid
		}
	}
	cleaned := cleanToolOutputSnippet(content)
	if cleaned != "" && ev.Output == "" {
		ev.Output = boundEventText(cleaned, maxEventBodyChars)
	} else if cleaned != "" && ev.Tool == "invoke_subagent" {
		ev.Output = boundEventText(cleaned, maxEventBodyChars)
	}
	return rest
}

func extractEnrichedToolTitle(tc *rawToolCallItem) string {
	if tc.Name == "invoke_subagent" && tc.Args != nil {
		if role, ok := tc.Args["Role"]; ok && role != nil {
			r := strings.Trim(fmt.Sprintf("%v", role), "\" ")
			if r != "" {
				return "Invoke subagent: " + r
			}
		}
	}
	return extractToolTitle(tc)
}

func extractToolPatchPreview(tc *rawToolCallItem) string {
	if tc == nil || tc.Args == nil {
		return ""
	}
	switch tc.Name {
	case "edit_file", "replace_file_content":
		return formatSinglePatchPreview(tc.Args["Target"], tc.Args["Replacement"], tc.Args["TargetContent"], tc.Args["ReplacementContent"])
	case "write_file", "write_to_file":
		if content, ok := tc.Args["Content"]; ok && content != nil {
			return boundEventText(strings.Trim(fmt.Sprintf("%v", content), "\""), 900)
		}
	}
	return ""
}

func formatSinglePatchPreview(target, repl, legacyTarget, legacyRepl any) string {
	oldStr := firstNonEmptyArg(target, legacyTarget)
	newStr := firstNonEmptyArg(repl, legacyRepl)
	if oldStr == "" && newStr == "" {
		return ""
	}
	var b strings.Builder
	if oldStr != "" {
		b.WriteString("- ")
		b.WriteString(boundEventText(oldStr, maxPatchPreviewLine))
		b.WriteByte('\n')
	}
	if newStr != "" {
		b.WriteString("+ ")
		b.WriteString(boundEventText(newStr, maxPatchPreviewLine))
	}
	return strings.TrimSpace(b.String())
}

func firstNonEmptyArg(a, b any) string {
	for _, v := range []any{a, b} {
		if v == nil {
			continue
		}
		s := strings.Trim(fmt.Sprintf("%v", v), "\"")
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func cleanToolOutputSnippet(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "Showing lines ") {
		return ""
	}
	return trimmed
}

func extractSubagentIDFromOutput(content string) string {
	if m := subagentConvIDRe.FindStringSubmatch(content); len(m) > 1 {
		return strings.ToLower(m[1])
	}
	return ""
}

func applyDetailEventLimit(detail *SessionDetail, eventLimit int) {
	detail.TotalEvents = len(detail.Events)
	detail.EventsTruncated = false
	if eventLimit > 0 && len(detail.Events) > eventLimit {
		detail.Events = detail.Events[len(detail.Events)-eventLimit:]
		detail.EventsTruncated = true
	}
	if len(detail.RecentPrompts) > 10 {
		detail.RecentPrompts = detail.RecentPrompts[len(detail.RecentPrompts)-10:]
	}
}

func parseEventTimestamp(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func sortSessionEventsByTime(events []SessionEvent) {
	sort.SliceStable(events, func(i, j int) bool {
		ti, oki := parseEventTimestamp(events[i].Timestamp)
		tj, okj := parseEventTimestamp(events[j].Timestamp)
		if oki && okj {
			if !ti.Equal(tj) {
				return ti.Before(tj)
			}
		}
		return false
	})
}

func countToolEvents(events []SessionEvent) int {
	n := 0
	for _, ev := range events {
		if ev.Type == eventTypeToolCall {
			n++
		}
	}
	return n
}

func countParentToolEvents(events []SessionEvent) int {
	n := 0
	for _, ev := range events {
		if ev.Type == eventTypeToolCall && ev.SubagentID == "" {
			n++
		}
	}
	return n
}

func enrichLedgerToolEvents(ledgerEvents, overlayEvents []SessionEvent) []SessionEvent {
	out := append([]SessionEvent(nil), ledgerEvents...)
	byTool := indexOverlayToolEvents(overlayEvents)
	for i := range out {
		applyOverlayMatchToEvent(&out[i], byTool)
	}
	return out
}

func indexOverlayToolEvents(overlayEvents []SessionEvent) map[string][]SessionEvent {
	byTool := make(map[string][]SessionEvent)
	for _, ev := range overlayEvents {
		if ev.Type == eventTypeToolCall && (ev.Output != "" || ev.SubagentID != "") {
			byTool[ev.Tool] = append(byTool[ev.Tool], ev)
		}
	}
	return byTool
}

func applyOverlayMatchToEvent(ev *SessionEvent, byTool map[string][]SessionEvent) {
	if ev.Type != eventTypeToolCall || ev.Output != "" {
		return
	}
	for _, c := range byTool[ev.Tool] {
		if c.Detail != "" && ev.Detail != "" && strings.Contains(ev.Detail, c.Detail) {
			ev.Output = c.Output
			if ev.SubagentID == "" {
				ev.SubagentID = c.SubagentID
			}
			return
		}
	}
}
