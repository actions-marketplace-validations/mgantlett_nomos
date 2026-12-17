package session

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type claudeRecord struct {
	Type      string        `json:"type"`
	UUID      string        `json:"uuid"`
	SessionID string        `json:"sessionId"`
	Cwd       string        `json:"cwd"`
	GitBranch string        `json:"gitBranch"`
	Timestamp string        `json:"timestamp"`
	Message   claudeMessage `json:"message"`
}

type claudeMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type claudeContentItem struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	Thinking string         `json:"thinking,omitempty"`
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name,omitempty"`
	Input    map[string]any `json:"input,omitempty"`
}

func readClaudeLines(path string) ([]claudeRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cErr := f.Close(); cErr != nil {
			// Best-effort close on read-only transcript scan.
		}
	}()
	lines, err := readStreamLines(f, false)
	if err != nil {
		return nil, err
	}
	records := make([]claudeRecord, 0, len(lines))
	for _, line := range lines {
		var rec claudeRecord
		if json.Unmarshal([]byte(line), &rec) == nil {
			records = append(records, rec)
		}
	}
	return records, nil
}

func parseClaudeContent(raw json.RawMessage) ([]claudeContentItem, string) {
	if len(raw) == 0 {
		return nil, ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return []claudeContentItem{{Type: "text", Text: str}}, str
	}
	var items []claudeContentItem
	if json.Unmarshal(raw, &items) == nil {
		var texts []string
		for _, it := range items {
			if it.Type == "text" && it.Text != "" {
				texts = append(texts, it.Text)
			}
		}
		return items, strings.Join(texts, "\n")
	}
	return nil, ""
}

func extractClaudeToolDetail(input map[string]any) string {
	for _, key := range []string{"command", "file_path", "path", "pattern", "url", "prompt"} {
		if val, ok := input[key].(string); ok && val != "" {
			return val
		}
	}
	return ""
}

func (p *ProviderClaudeCode) buildDetailEvents(records []claudeRecord, detail *SessionDetail, repoRoot string) []string {
	var sentinelLines []string
	for _, rec := range records {
		switch rec.Type {
		case "user":
			if _, text := inspectClaudeUserTurn(rec); text != "" {
				appendUserRequestEvent(detail, rec.Timestamp, text)
			}
		case "assistant":
			if line := p.processClaudeAssistantRecord(rec, detail, rec.Timestamp); line != "" {
				sentinelLines = append(sentinelLines, line)
			}
		}
	}
	finalizeSessionDetail(detail, sentinelLines, repoRoot)
	return sentinelLines
}

func (p *ProviderClaudeCode) processClaudeAssistantRecord(rec claudeRecord, detail *SessionDetail, ts string) string {
	items, text := parseClaudeContent(rec.Message.Content)
	if len(items) == 0 && text == "" {
		return ""
	}
	var toolCalls []rawToolCallItem
	for _, it := range items {
		if it.Type == "thinking" && strings.TrimSpace(it.Thinking) != "" {
			detail.Events = append(detail.Events, SessionEvent{
				Type: "THINKING", Timestamp: ts, Title: "Claude Deliberation", Detail: it.Thinking,
			})
			continue
		}
		if it.Type != "tool_use" {
			continue
		}
		detail.ToolsSummary[it.Name]++
		detail.Events = append(detail.Events, SessionEvent{
			Type:      eventTypeToolCall,
			Timestamp: ts,
			Title:     fmt.Sprintf("Execute %s", it.Name),
			Detail:    extractClaudeToolDetail(it.Input), Tool: it.Name,
		})
		toolCalls = append(toolCalls, rawToolCallItem{Name: it.Name, Args: it.Input})
	}
	return marshalSyntheticAssistantLine(ts, toolCalls)
}
