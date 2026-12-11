package hookcmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBedrockMassPacing_TriggersAt15StepsAndResetsOnVerify verifies single-seat CapBAC high-FanIn bedrock verification pacing (@verifies TC-PHYS-07).
func TestBedrockMassPacing_TriggersAt15StepsAndResetsOnVerify(t *testing.T) {
	ws := t.TempDir()
	mustWriteHookFixture(t, filepath.Join(ws, "go.mod"), "module example.com/bedrock\n\ngo 1.24\n")
	mustWriteHookFixture(t, filepath.Join(ws, "core/core.go"), "package core\nfunc Base() int { return 1 }\n")
	for _, c := range []string{"a", "b", "c", "d", "e"} {
		mustWriteHookFixture(t, filepath.Join(ws, c, c+".go"), "package "+c+"\nimport \"example.com/bedrock/core\"\nfunc Call() int { return core.Base() }\n")
	}
	mustWriteHookFixture(t, filepath.Join(ws, "leaf/leaf.go"), "package leaf\nfunc Solo() int { return 1 }\n")

	// High-FanIn bedrock package triggers bedrock pacing at 15 unverified steps.
	tr := &HookSessionTrace{WorktreeRoot: ws}
	recordBedrockMutationIfHighFanIn(ws, "core/core.go", tr)
	if tr.LastBedrockFile != "core/core.go" || tr.LastBedrockFanIn < 5 {
		t.Fatalf("expected LastBedrockFile=core/core.go with FanIn>=5, got file=%q fanIn=%d", tr.LastBedrockFile, tr.LastBedrockFanIn)
	}
	var advisory string
	for i := 1; i <= 15; i++ {
		msg := stepWorktreeChurnAndBedrock(tr, advisoryStyleStandard)
		if i < 15 && msg != "" {
			t.Fatalf("unexpected early bedrock advisory at step %d: %s", i, msg)
		}
		if i == 15 {
			advisory = msg
		}
	}
	if !strings.Contains(advisory, "Nomos Bedrock Mass Pacing") || !strings.Contains(advisory, "core/core.go") {
		t.Fatalf("expected Nomos Bedrock Mass Pacing advisory at step 15, got %q", advisory)
	}
	if tr.UnverifiedCalls != 15 || tr.BedrockUnverifiedCalls != 15 {
		t.Fatalf("expected 1 step = 1 step counters == 15, got unverified=%d bedrock=%d", tr.UnverifiedCalls, tr.BedrockUnverifiedCalls)
	}

	// Resetting on nomos verify clears bedrock counters cleanly.
	resetWorktreeChurnCounters(tr)
	if tr.LastBedrockFile != "" || tr.BedrockUnverifiedCalls != 0 || tr.WarnedBedrock15 {
		t.Fatalf("expected resetWorktreeChurnCounters to clear bedrock state, got %+v", tr)
	}

	// Low-FanIn leaf edit does not trigger the 15-step bedrock pacing threshold.
	lowTrace := &HookSessionTrace{WorktreeRoot: ws}
	recordBedrockMutationIfHighFanIn(ws, "leaf/leaf.go", lowTrace)
	if lowTrace.LastBedrockFile != "" {
		t.Fatalf("expected leaf/leaf.go not to set LastBedrockFile, got %q", lowTrace.LastBedrockFile)
	}
	for i := 1; i <= 20; i++ {
		if msg := stepWorktreeChurnAndBedrock(lowTrace, advisoryStyleTerse); msg != "" {
			t.Fatalf("unexpected advisory for low-fan-in file at step %d: %s", i, msg)
		}
	}
}

func mustWriteHookFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
