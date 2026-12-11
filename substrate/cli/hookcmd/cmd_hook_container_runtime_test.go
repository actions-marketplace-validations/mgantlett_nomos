package hookcmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
)

func execHookCLI(t *testing.T, args []string, payload map[string]any) string {
	t.Helper()
	cmd := NewHookCmd("v4.39.0", nil)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd.SetIn(bytes.NewReader(raw))
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	if rErr := cmd.Execute(); rErr != nil {
		t.Fatalf("hook %v failed: %v\noutput: %s", args, rErr, out.String())
	}
	return out.String()
}

// @verifies TC-BG-14
func TestContainerEnvSessionStartRuntimeBriefAndConfiguredFallback(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_CONTAINER_SANDBOX", "1")
	t.Setenv("NOMOS_BUDGET_SECONDS", "600")

	uninitDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(uninitDir, "input.mp4"), make([]byte, 4096), 0600); err != nil {
		t.Fatal(err)
	}
	out := execHookCLI(t, []string{"session-start"}, map[string]any{
		"hook_event_name": "SessionStart",
		"session_id":      "sess-uninit",
		"cwd":             uninitDir,
	})
	if !strings.Contains(out, "Nomos Container Runtime Handshake") || !strings.Contains(out, "input.mp4 (4.0KB)") || !strings.Contains(out, "600s wall-clock limit") {
		t.Fatalf("expected Container Runtime Handshake on uninitialized dir, got:\n%s", out)
	}
	if strings.Contains(out, "nomos verify") || strings.Contains(out, "test_<module>.py") {
		t.Fatalf("unexpected workstation nomos verify boilerplate on uninitialized container:\n%s", out)
	}

	cfgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfgDir, "nomos.yaml"), []byte("project: demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfgOut := execHookCLI(t, []string{"session-start"}, map[string]any{
		"hook_event_name": "SessionStart",
		"session_id":      "sess-cfg",
		"cwd":             cfgDir,
	})
	if strings.Contains(cfgOut, "Nomos Container Runtime Handshake") {
		t.Fatalf("expected full Nomos banner when nomos.yaml is present, got:\n%s", cfgOut)
	}
}

// @verifies TC-BG-15
func TestContainerSessionTraceTwoStrikeStopAndBudgetSafetyValve(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_CONTAINER_SANDBOX", "1")

	appDir := t.TempDir()
	targetPy := filepath.Join(appDir, "solve.py")
	if err := os.WriteFile(targetPy, []byte("def solve():\n    return 42\n"), 0600); err != nil {
		t.Fatal(err)
	}

	_ = execHookCLI(t, []string{"post-tool"}, map[string]any{
		"hook_event_name": "PostToolUse",
		"session_id":      "sess-stop-2strike",
		"cwd":             appDir,
		"tool_name":       "Write",
		"tool_input":      map[string]any{"file_path": targetPy},
	})

	stop1 := execHookCLI(t, []string{"stop"}, map[string]any{
		"hook_event_name": "Stop",
		"session_id":      "sess-stop-2strike",
		"cwd":             appDir,
	})
	if !strings.Contains(stop1, `"decision":"block"`) || !strings.Contains(stop1, "attempt 1/2") {
		t.Fatalf("expected Stop strike 1/2 block, got: %s", stop1)
	}

	stop2 := execHookCLI(t, []string{"stop"}, map[string]any{
		"hook_event_name":  "Stop",
		"session_id":       "sess-stop-2strike",
		"cwd":              appDir,
		"stop_hook_active": true,
	})
	if !strings.Contains(stop2, `"decision":"block"`) || !strings.Contains(stop2, "attempt 2/2") {
		t.Fatalf("expected Stop strike 2/2 block, got: %s", stop2)
	}

	stop3 := execHookCLI(t, []string{"stop"}, map[string]any{
		"hook_event_name":  "Stop",
		"session_id":       "sess-stop-2strike",
		"cwd":              appDir,
		"stop_hook_active": true,
	})
	if strings.TrimSpace(stop3) != "{}" {
		t.Fatalf("expected Stop attempt 3 past 2-strike cap to allow ({}), got: %s", stop3)
	}

	// Verify passing post-edit execution clears DirtyBehavioralEdits immediately.
	_ = execHookCLI(t, []string{"post-tool"}, map[string]any{
		"hook_event_name": "PostToolUse",
		"session_id":      "sess-exec-pass",
		"cwd":             appDir,
		"tool_name":       "Write",
		"tool_input":      map[string]any{"file_path": targetPy},
	})
	_ = execHookCLI(t, []string{"post-tool"}, map[string]any{
		"hook_event_name": "PostToolUse",
		"session_id":      "sess-exec-pass",
		"cwd":             appDir,
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": "python3 solve.py"},
		"tool_response":   "42\n",
	})
	stopAfterRun := execHookCLI(t, []string{"stop"}, map[string]any{
		"hook_event_name": "Stop",
		"session_id":      "sess-exec-pass",
		"cwd":             appDir,
	})
	if strings.TrimSpace(stopAfterRun) != "{}" {
		t.Fatalf("expected Stop to allow cleanly after passing python3 run, got: %s", stopAfterRun)
	}

	// Verify deadline safety valve bypasses Stop block when <45s remain.
	_ = execHookCLI(t, []string{"post-tool"}, map[string]any{
		"hook_event_name": "PostToolUse",
		"session_id":      "sess-deadline",
		"cwd":             appDir,
		"tool_name":       "Write",
		"tool_input":      map[string]any{"file_path": targetPy},
	})
	p := &shellguard.HookPayload{SessionID: "sess-deadline", Cwd: appDir}
	stPath := resolveBudgetStateFilePath(p, "")
	saveBudgetState(stPath, sessionBudgetState{StartedUnix: 1000})
	if !isNearContainerBudgetDeadline(p, "", 1000, 1970) {
		t.Fatalf("expected 970s/1000s (30s left) to trigger deadline safety valve")
	}
}

// @verifies TC-BG-15
func TestContainerShellCodegenThenHeredocClearsStopGate(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_CONTAINER_SANDBOX", "1")
	appDir := t.TempDir()
	serverPy := filepath.Join(appDir, "server.py")
	if err := os.WriteFile(serverPy, []byte("print('srv')\n"), 0644); err != nil {
		t.Fatalf("write server.py: %v", err)
	}
	_ = execHookCLI(t, []string{"post-tool"}, map[string]any{
		"hook_event_name": "PostToolUse",
		"session_id":      "sess-codegen",
		"cwd":             appDir,
		"tool_name":       "write",
		"tool_input":      map[string]any{"path": serverPy},
	})
	// Simulate shell codegen (e.g. protoc) creating a new .py file in /app.
	pbPy := filepath.Join(appDir, "kv_store_pb2.py")
	if err := os.WriteFile(pbPy, []byte("X = 1\n"), 0644); err != nil {
		t.Fatalf("write pb2: %v", err)
	}
	_ = execHookCLI(t, []string{"post-tool"}, map[string]any{
		"hook_event_name": "PostToolUse",
		"session_id":      "sess-codegen",
		"cwd":             appDir,
		"tool_name":       "shell",
		"tool_input":      map[string]any{"command": "python3 -m grpc_tools.protoc -I. --python_out=. kv.proto"},
		"tool_response":   "ok",
	})
	// Passing compound py_compile + heredoc python3 verification run must clear DirtyBehavioralEdits cleanly.
	_ = execHookCLI(t, []string{"post-tool"}, map[string]any{
		"hook_event_name": "PostToolUse",
		"session_id":      "sess-codegen",
		"cwd":             appDir,
		"tool_name":       "shell",
		"tool_input":      map[string]any{"command": "cd /app && python3 -m py_compile server.py && python3 - <<'PY'\nprint('ok')\nPY"},
		"tool_response":   "ok",
	})
	stopOut := execHookCLI(t, []string{"stop"}, map[string]any{
		"hook_event_name": "Stop",
		"session_id":      "sess-codegen",
		"cwd":             appDir,
	})
	if strings.TrimSpace(stopOut) != "{}" {
		t.Fatalf("expected Stop to allow after codegen + heredoc verification, got: %s", stopOut)
	}
}

// @verifies TC-BG-16, TC-BG-17
func TestContainerReadSpiralBgGuardAndOOMPostToolIntegration(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_CONTAINER_SANDBOX", "1")

	appDir := t.TempDir()
	bgDeny := execHookCLI(t, []string{"pre-tool"}, map[string]any{
		"hook_event_name": "PreToolUse",
		"session_id":      "sess-int",
		"cwd":             appDir,
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": "python3 server.py &"},
	})
	if !strings.Contains(bgDeny, "Background Pipe Hang Guard") {
		t.Fatalf("expected PreToolUse to deny unredirected background &, got: %s", bgDeny)
	}

	var spiralOut string
	for i := 0; i < 12; i++ {
		spiralOut = execHookCLI(t, []string{"post-tool"}, map[string]any{
			"hook_event_name": "PostToolUse",
			"session_id":      "sess-spiral",
			"cwd":             appDir,
			"tool_name":       "Read",
			"tool_input":      map[string]any{"file_path": filepath.Join(appDir, "readme.txt")},
		})
	}
	if !strings.Contains(spiralOut, "Nomos Pacing") || strings.Contains(spiralOut, "nomos task chore") {
		t.Fatalf("expected container-native Read-Spiral warning at 12 reads without 'nomos task chore', got: %s", spiralOut)
	}

	oomOut := execHookCLI(t, []string{"post-tool"}, map[string]any{
		"hook_event_name": "PostToolUse",
		"session_id":      "sess-int",
		"cwd":             appDir,
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": "python3 train.py"},
		"tool_response":   "Command exited with code 137\nKilled",
	})
	if !strings.Contains(oomOut, "Exit 137") {
		t.Fatalf("expected Exit 137 PostToolUse diagnostic, got: %s", oomOut)
	}
}
