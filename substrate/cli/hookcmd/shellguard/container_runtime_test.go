package shellguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// @verifies TC-BG-14
func TestFormatContainerRuntimeBrief(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dataset.bin"), make([]byte, 2048), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	brief := FormatContainerRuntimeBrief(dir, 900, "v4.39.0")
	for _, want := range []string{
		"Nomos Container Runtime Handshake (v4.39.0",
		"dataset.bin (2.0KB)",
		"src/",
		"CPU cores",
		"900s wall-clock limit",
		"Execute and verify modified code/artifacts",
	} {
		if !strings.Contains(brief, want) {
			t.Fatalf("expected brief to contain %q, got:\n%s", want, brief)
		}
	}
}

// @verifies TC-BG-16
func TestEvaluateUnredirectedBackgroundGuard(t *testing.T) {
	cases := []struct {
		name     string
		cmd      string
		wantDeny bool
	}{
		{"denies bare background server spawn", "python3 server.py &", true},
		{"denies background spawn followed by sleep without kill", "uvicorn app:app --port 8000 & sleep 2 && curl http://127.0.0.1:8000", true},
		{"allows redirected stdout and stderr background spawn", "python3 server.py >/tmp/srv.log 2>&1 </dev/null &", false},
		{"allows bash &> combined redirection", "python3 server.py &>/tmp/srv.log &", false},
		{"allows ephemeral background server cleaned up with kill", "python3 server.py & pid=$!; sleep 1; curl http://127.0.0.1:8000; kill $pid", false},
		{"allows logical AND chains and quoted ampersands", `echo "a & b" && pytest -q`, false},
		{"allows standard 2>&1 stderr merge without background spawn", "pytest -q 2>&1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec := EvaluateUnredirectedBackgroundGuard(tc.cmd)
			gotDeny := dec.Decision == DecisionDeny
			if gotDeny != tc.wantDeny {
				t.Fatalf("cmd=%q got decision=%q reason=%q, wantDeny=%v", tc.cmd, dec.Decision, dec.Reason, tc.wantDeny)
			}
		})
	}
}

// @verifies TC-BG-17
func TestEvaluateExitSignalDiagnostic(t *testing.T) {
	oom := EvaluateExitSignalDiagnostic("python3 load.py", "Command exited with code 137\nKilled")
	if !strings.Contains(oom, "Exit 137") || !strings.Contains(oom, "container OOM") {
		t.Fatalf("expected Exit 137 OOM diagnostic, got %q", oom)
	}
	oomV2 := EvaluateExitSignalDiagnostic("python3 load.py", "(no output)\nExit code: 137")
	if !strings.Contains(oomV2, "Exit 137") {
		t.Fatalf("expected OpenCode v2 'Exit code: 137' diagnostic, got %q", oomV2)
	}
	tout := EvaluateExitSignalDiagnostic("timeout 30s ./solve", "Command exited with status 124")
	if !strings.Contains(tout, "Exit 124") {
		t.Fatalf("expected Exit 124 timeout diagnostic, got %q", tout)
	}
	toutV2 := EvaluateExitSignalDiagnostic("timeout 30s ./solve", "Exit code: 124")
	if !strings.Contains(toutV2, "Exit 124") {
		t.Fatalf("expected OpenCode v2 'Exit code: 124' diagnostic, got %q", toutV2)
	}
	if !IsReadOnlyTool("shell") {
		t.Fatalf("expected OpenCode v2 'shell' tool to be recognized as shell read-check tool")
	}
	if ok := EvaluateExitSignalDiagnostic("pytest", "5 passed in 0.12s"); ok != "" {
		t.Fatalf("expected clean output to emit empty diagnostic, got %q", ok)
	}
}

// @verifies TC-BG-16
func TestEvaluateSelfKillGuard(t *testing.T) {
	cases := []struct {
		name     string
		cmd      string
		wantDeny bool
	}{
		{"denies exact trajectory_api ps args kill pipeline", `ps -eo pid,args | grep "[t]rajectory_api" | awk '{print $1}' | xargs -r kill -9`, true},
		{"denies ps aux grep kill pipeline", `ps aux | grep trajectory_api | awk '{print $2}' | xargs kill -9`, true},
		{"denies ps ef grep kill pipeline", `ps -ef | grep server.py | awk '{print $2}' | xargs kill`, true},
		{"denies kill with ps command subshell", `kill -9 $(ps -eo pid,command | grep my_app | awk '{print $1}')`, true},
		{"denies unanchored pkill -f", `pkill -f trajectory_api`, true},
		{"denies combined short flag pkill -9f", `pkill -9f server.py`, true},
		{"denies pgrep -f piped to kill", `pgrep -f trajectory_api | xargs -r kill -9`, true},
		{"denies kill with pgrep -f subshell", `kill -9 $(pgrep -f trajectory_api)`, true},
		{"denies anchored agent binary pkill -f", `pkill -f '^claude'`, true},
		{"allows tracked PID kill", `kill -9 $SERVER_PID`, false},
		{"allows literal PID kill", `kill 12345`, false},
		{"allows fuser port kill", `fuser -k 8765/tcp`, false},
		{"allows lsof port kill", `lsof -ti :8765 | xargs -r kill -9`, false},
		{"allows pkill exact comm match", `pkill -9 -x python3`, false},
		{"allows pkill comm without -f", `pkill uvicorn`, false},
		{"allows pkill -F uppercase pidfile", `pkill -F /tmp/server.pid`, false},
		{"allows pkill -f anchored to python3", `pkill -f '^python3 trajectory_api.py'`, false},
		{"allows pkill -f anchored to uvicorn", `pkill -f "^uvicorn "`, false},
		{"allows read-only pgrep -f without kill", `pgrep -f trajectory_api`, false},
		{"allows ps comm only kill", `ps -eo pid,comm | awk '$2=="python3"{print $1}' | xargs -r kill`, false},
		{"allows ps args kill excluding agent harnesses", `ps -eo pid,args | grep "[t]rajectory_api" | grep -vE "claude|codex|gemini|opencode" | awk '{print $1}' | xargs -r kill -9`, false},
		{"allows static heredoc script write mentioning pkill -f", "cat > stop.sh <<'EOF'\npkill -f trajectory_api\nEOF", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec := EvaluateSelfKillGuard(tc.cmd)
			if (dec.Decision == DecisionDeny) != tc.wantDeny {
				t.Fatalf("cmd=%q got decision=%q reason=%q, wantDeny=%v", tc.cmd, dec.Decision, dec.Reason, tc.wantDeny)
			}
		})
	}
}
