package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// @verifies TC-SES-11
func TestSessionChronologicalDialogueOutputsAndEventLimit(t *testing.T) {
	root := t.TempDir()
	parentID := "11111111-1111-4111-8111-111111111111"
	writeLargeChronologicalTranscriptFixture(t, root, parentID)

	defDetail, err := GetSessionDetailWithOptions(root, root, parentID, DefaultDetailEventLimit)
	if err != nil {
		t.Fatalf("GetSessionDetailWithOptions default: %v", err)
	}
	if !defDetail.EventsTruncated || len(defDetail.Events) != DefaultDetailEventLimit || defDetail.TotalEvents <= 180 {
		t.Fatalf("expected truncated 150-event window with total > 180, got len=%d total=%d truncated=%v", len(defDetail.Events), defDetail.TotalEvents, defDetail.EventsTruncated)
	}
	assertChronologicalDialogueEvents(t, defDetail.Events)

	fullDetail, err := GetSessionDetailWithOptions(root, root, parentID, 0)
	if err != nil {
		t.Fatalf("GetSessionDetailWithOptions full: %v", err)
	}
	if fullDetail.EventsTruncated || len(fullDetail.Events) != fullDetail.TotalEvents || len(fullDetail.Events) <= 180 {
		t.Fatalf("expected full untrimmed event list, got len=%d total=%d truncated=%v", len(fullDetail.Events), fullDetail.TotalEvents, fullDetail.EventsTruncated)
	}
}

func writeLargeChronologicalTranscriptFixture(t *testing.T, root, parentID string) {
	t.Helper()
	parentLogDir := filepath.Join(root, "antigravity", "brain", parentID, ".system_generated", "logs")
	if err := os.MkdirAll(parentLogDir, 0o755); err != nil {
		t.Fatalf("mkdir parent logs: %v", err)
	}
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	var lines []string
	appendLine := func(m map[string]any) {
		raw, _ := json.Marshal(m)
		lines = append(lines, string(raw))
	}
	for i := 0; i < 180; i++ {
		appendLine(map[string]any{
			"source":     "MODEL",
			"type":       "PLANNER_RESPONSE",
			"created_at": t0.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
			"tool_calls": []map[string]any{{"name": "read_file", "args": map[string]any{"Path": fmt.Sprintf("/repo/file_%d.go", i)}}},
		})
	}
	recentBase := t0.Add(200 * time.Second)
	appendLine(map[string]any{
		"source":     "USER_EXPLICIT",
		"type":       "USER_INPUT",
		"created_at": recentBase.Format(time.RFC3339),
		"content":    "<USER_REQUEST>Add chronological session timeline</USER_REQUEST>",
	})
	appendLine(map[string]any{
		"source":     "MODEL",
		"type":       "PLANNER_RESPONSE",
		"created_at": recentBase.Add(2 * time.Second).Format(time.RFC3339),
		"thinking":   "Sorting all overlay events chronologically before slicing the tail window.",
		"tool_calls": []map[string]any{
			{"name": "edit_file", "args": map[string]any{"Path": "/repo/hook_detail.go", "Target": "oldLine()", "Replacement": "newLine()"}},
			{"name": "run_command", "args": map[string]any{"CommandLine": "go test ./...", "toolSummary": "Run unit tests"}},
		},
	})
	appendLine(map[string]any{
		"source":     "MODEL",
		"type":       "GENERIC",
		"created_at": recentBase.Add(3 * time.Second).Format(time.RFC3339),
		"content":    "Made 1 replacement in /repo/hook_detail.go (+1/-1 lines).",
	})
	appendLine(map[string]any{
		"source":     "MODEL",
		"type":       "GENERIC",
		"created_at": recentBase.Add(4 * time.Second).Format(time.RFC3339),
		"content":    "Command exited with code 0.\nPASS\nok session 0.01s",
	})
	appendLine(map[string]any{
		"source":     "MODEL",
		"type":       "PLANNER_RESPONSE",
		"created_at": recentBase.Add(5 * time.Second).Format(time.RFC3339),
		"content":    "Chronological timeline and tool outputs are now wired and verified.",
	})
	transcriptPath := filepath.Join(parentLogDir, "transcript.jsonl")
	if err := os.WriteFile(transcriptPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
}

func assertChronologicalDialogueEvents(t *testing.T, events []SessionEvent) {
	t.Helper()
	var hasPrompt, hasThink, hasReply, hasPatch, hasCmdOut bool
	for _, ev := range events {
		switch ev.Type {
		case "USER_REQUEST":
			hasPrompt = true
		case "THINKING":
			hasThink = true
		case "MODEL_REPLY":
			hasReply = strings.Contains(ev.Detail, "Chronological timeline")
		case "TOOL_CALL":
			hasPatch = hasPatch || (ev.Tool == "edit_file" && strings.Contains(ev.Output, "- oldLine()") && strings.Contains(ev.Output, "+ newLine()"))
			hasCmdOut = hasCmdOut || (ev.Tool == "run_command" && strings.Contains(ev.Output, "Command exited with code 0."))
		}
	}
	if !hasPrompt || !hasThink || !hasReply || !hasPatch || !hasCmdOut {
		t.Fatalf("missing expected chronological dialogue/output events: prompt=%v think=%v reply=%v patch=%v cmdOut=%v",
			hasPrompt, hasThink, hasReply, hasPatch, hasCmdOut)
	}
}

// @verifies TC-SES-11
func TestExplicitInvokeSubagentLinkingAndRoleCollapse(t *testing.T) {
	root := t.TempDir()
	brainDir := filepath.Join(root, "antigravity", "brain")
	parentID := "22222222-2222-4222-8222-222222222222"
	childID := "33333333-3333-4333-8333-333333333333"

	parentDir := filepath.Join(brainDir, parentID, ".system_generated", "logs")
	childDir := filepath.Join(brainDir, childID, ".system_generated", "logs")
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		t.Fatalf("mkdir parent: %v", err)
	}
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatalf("mkdir child: %v", err)
	}

	ts := time.Now().UTC().Format(time.RFC3339)
	parentTranscript := strings.Join([]string{
		fmt.Sprintf(`{"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":%q,"content":"<USER_REQUEST>Build 4 labs in parallel</USER_REQUEST>"}`, ts),
		fmt.Sprintf(`{"source":"MODEL","type":"PLANNER_RESPONSE","created_at":%q,"tool_calls":[{"name":"invoke_subagent","args":{"Role":"Airlock Sim Lab Engineer","TypeName":"self","Prompt":"Build lab 1"}}]}`, ts),
		fmt.Sprintf(`{"source":"MODEL","type":"GENERIC","created_at":%q,"content":"Created the following subagent:\n{\"conversationId\": \"%s\"}"}`, ts, childID),
	}, "\n") + "\n"
	childTranscript := fmt.Sprintf(`{"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":%q,"content":"<USER_REQUEST>You are building Lab 1 inside worktree</USER_REQUEST>"}`+"\n", ts)

	if err := os.WriteFile(filepath.Join(parentDir, "transcript.jsonl"), []byte(parentTranscript), 0o644); err != nil {
		t.Fatalf("write parent transcript: %v", err)
	}
	if err := os.WriteFile(filepath.Join(childDir, "transcript.jsonl"), []byte(childTranscript), 0o644); err != nil {
		t.Fatalf("write child transcript: %v", err)
	}

	sessions, err := DiscoverSessions(root, root)
	if err != nil {
		t.Fatalf("DiscoverSessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != parentID {
		t.Fatalf("expected child subagent collapsed under parent, got %d sessions: %+v", len(sessions), sessions)
	}
	if len(sessions[0].ChildSessions) != 1 || sessions[0].ChildSessions[0].ID != childID {
		t.Fatalf("expected child %s in ChildSessions, got %+v", childID, sessions[0].ChildSessions)
	}
	if sessions[0].ChildSessions[0].SubagentRole != "Airlock Sim Lab Engineer" {
		t.Fatalf("expected SubagentRole 'Airlock Sim Lab Engineer', got %q", sessions[0].ChildSessions[0].SubagentRole)
	}

	detail, err := GetSessionDetailWithOptions(root, root, parentID, DefaultDetailEventLimit)
	if err != nil {
		t.Fatalf("GetSessionDetailWithOptions parent: %v", err)
	}
	if detail.TurnCount != sessions[0].TurnCount {
		t.Fatalf("expected consistent TurnCount between list (%d) and detail (%d)", sessions[0].TurnCount, detail.TurnCount)
	}
}
