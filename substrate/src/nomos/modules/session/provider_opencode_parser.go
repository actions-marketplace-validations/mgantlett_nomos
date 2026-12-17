package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const openCodeExtJSON = ".json"

type openCodeSessionDoc struct {
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	ProjectID string `json:"projectID"`
	Directory string `json:"directory"`
	Title     string `json:"title"`
	Time      struct {
		Created int64 `json:"created"`
		Updated int64 `json:"updated"`
	} `json:"time"`
}

type openCodeMessageDoc struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionID"`
	Role      string `json:"role"`
	Time      struct {
		Created int64 `json:"created"`
	} `json:"time"`
}

type openCodePartDoc struct {
	ID        string         `json:"id"`
	SessionID string         `json:"sessionID"`
	MessageID string         `json:"messageID"`
	Type      string         `json:"type"`
	Text      string         `json:"text"`
	Call      map[string]any `json:"call,omitempty"`
}

func readJSONDirDocs[T any](dir string) []T {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []T
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), openCodeExtJSON) {
			continue
		}
		var doc T
		if data, rErr := os.ReadFile(filepath.Join(dir, e.Name())); rErr == nil && json.Unmarshal(data, &doc) == nil {
			out = append(out, doc)
		}
	}
	return out
}

func (p *ProviderOpenCode) populateOpenCodeDetailEvents(root, sessionID string, detail *SessionDetail, repoRoot string) {
	var sentinelLines []string
	for _, msg := range readJSONDirDocs[openCodeMessageDoc](filepath.Join(root, "message", sessionID)) {
		ts := time.UnixMilli(msg.Time.Created).Format(time.RFC3339)
		for _, part := range readJSONDirDocs[openCodePartDoc](filepath.Join(root, "part", msg.ID)) {
			if line := p.processSinglePartRecord(msg.Role, ts, part, detail); line != "" {
				sentinelLines = append(sentinelLines, line)
			}
		}
	}
	finalizeSessionDetail(detail, sentinelLines, repoRoot)
}

func (p *ProviderOpenCode) processSinglePartRecord(role, ts string, part openCodePartDoc, detail *SessionDetail) string {
	if role == "user" && part.Type == "text" && part.Text != "" {
		appendUserRequestEvent(detail, ts, part.Text)
		return ""
	}
	if role == "assistant" && part.Type == "reasoning" && strings.TrimSpace(part.Text) != "" {
		detail.Events = append(detail.Events, SessionEvent{
			Type: "THINKING", Timestamp: ts, Title: "OpenCode Deliberation", Detail: part.Text,
		})
		return ""
	}
	if part.Type == "tool_call" || len(part.Call) > 0 {
		toolName := extractOpenCodeToolName(part.Call)
		detail.ToolsSummary[toolName]++
		detail.Events = append(detail.Events, SessionEvent{
			Type:      eventTypeToolCall,
			Timestamp: ts,
			Title:     fmt.Sprintf("Execute %s", toolName),
			Detail:    fmt.Sprintf("%v", part.Call), Tool: toolName,
		})
		return marshalSyntheticAssistantLine(ts, []rawToolCallItem{{Name: toolName, Args: part.Call}})
	}
	return ""
}

func extractOpenCodeToolName(call map[string]any) string {
	for _, key := range []string{"tool", "name"} {
		if tn, ok := call[key].(string); ok && tn != "" {
			return tn
		}
	}
	return "tool"
}

func (p *ProviderOpenCode) scanSessionMessages(root, sessionID string) (int, int, string) {
	turns, toolCalls := 0, 0
	firstPrompt := ""
	for _, msg := range readJSONDirDocs[openCodeMessageDoc](filepath.Join(root, "message", sessionID)) {
		switch msg.Role {
		case "user":
			turns++
			if firstPrompt == "" {
				for _, part := range readJSONDirDocs[openCodePartDoc](filepath.Join(root, "part", msg.ID)) {
					if part.Text != "" {
						firstPrompt = part.Text
						break
					}
				}
			}
		case "assistant":
			for _, part := range readJSONDirDocs[openCodePartDoc](filepath.Join(root, "part", msg.ID)) {
				if part.Type == "tool_call" || len(part.Call) > 0 {
					toolCalls++
				}
			}
		}
	}
	return turns, toolCalls, firstPrompt
}
