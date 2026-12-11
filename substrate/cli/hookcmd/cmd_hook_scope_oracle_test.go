package hookcmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
)

// @verifies TC-TSK-23
// @verifies TC-TSK-24
func TestEvaluatePreToolHook_WorktreeOracleLockAndHardScopeFence(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("NOMOS_HOME", homeDir)

	repo := t.TempDir()
	wtDir := filepath.Join(repo, "worktrees", "demo-SUB-77")
	if err := os.MkdirAll(filepath.Join(wtDir, "src", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wtDir, "src", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wtDir, "tests", "oracle"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeHookFixture(t, filepath.Join(wtDir, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    immutable_test_paths:\n      - tests/oracle/**\n")
	writeHookFixture(t, filepath.Join(wtDir, "src", "auth", "login.ts"), "export const ok = true;\n")
	writeHookFixture(t, filepath.Join(wtDir, "src", "auth", "login.test.ts"), "test('login', () => {});\n")
	writeHookFixture(t, filepath.Join(wtDir, "src", "ui", "nav.ts"), "export const nav = true;\n")
	writeHookFixture(t, filepath.Join(wtDir, "tests", "oracle", "spec.test.ts"), "test('oracle', () => {});\n")

	for _, args := range [][]string{{"init"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "T"}, {"add", "."}, {"commit", "-m", "init"}} {
		if out, err := workspace.SafeGitCommand(wtDir, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}

	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil {
		t.Fatalf("open task store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if cErr := store.CreateTask(task.TaskRecord{
		Key: "SUB-77", Plane: "substrate", SchemaType: task.SchemaSubstrate,
		Title: "Auth fix with locked tests", Status: task.StatusEdit,
		ScopePaths: []string{"src/auth/login.ts"}, LockTests: true,
	}); cErr != nil {
		t.Fatalf("create task: %v", cErr)
	}

	// 1. Committed existing test file blocked by --lock-tests
	dec1 := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Edit", Cwd: wtDir, TargetFile: filepath.Join(wtDir, "src", "auth", "login.test.ts")}, "")
	if dec1.Decision != hookDecisionDeny || !strings.Contains(dec1.Reason, "Held-Out Verification Oracle Violation") {
		t.Fatalf("expected --lock-tests deny on committed test, got %+v", dec1)
	}
	// 2. Out-of-scope file blocked by hard --scope fence
	dec2 := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Edit", Cwd: wtDir, TargetFile: filepath.Join(wtDir, "src", "ui", "nav.ts")}, "")
	if dec2.Decision != hookDecisionDeny || !strings.Contains(dec2.Reason, "Hard Scope Fence Violation") {
		t.Fatalf("expected hard scope fence deny on out-of-scope file, got %+v", dec2)
	}
	// 3. immutable_test_paths blocked
	dec3 := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Edit", Cwd: wtDir, TargetFile: filepath.Join(wtDir, "tests", "oracle", "spec.test.ts")}, "")
	if dec3.Decision != hookDecisionDeny || !strings.Contains(dec3.Reason, "Immutable Verification Oracle Violation") {
		t.Fatalf("expected immutable_test_paths deny, got %+v", dec3)
	}
	// 4. In-scope production file allowed
	dec4 := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Edit", Cwd: wtDir, TargetFile: filepath.Join(wtDir, "src", "auth", "login.ts")}, "")
	if dec4.Decision != hookDecisionAllow {
		t.Fatalf("expected in-scope production file allow, got %+v", dec4)
	}
}

// @verifies TC-TSK-25
// @verifies TC-TSK-26
// @verifies TC-TSK-27
func TestEvaluatePreToolHook_AskFirstRolesAndShellParity(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	repo := t.TempDir()
	wtDir := filepath.Join(repo, "worktrees", "demo-SUB-78")
	for _, d := range []string{"src/auth", "migrations", "tests/oracle"} {
		if err := os.MkdirAll(filepath.Join(wtDir, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeHookFixture(t, filepath.Join(wtDir, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    immutable_test_paths:\n      - tests/oracle/**\n    ask_first_paths:\n      - migrations/**\n")
	writeHookFixture(t, filepath.Join(wtDir, "src", "auth", "login.ts"), "export const ok = true;\n")
	writeHookFixture(t, filepath.Join(wtDir, "src", "auth", "login.test.ts"), "test('login', () => {});\n")
	writeHookFixture(t, filepath.Join(wtDir, "migrations", "001.sql"), "SELECT 1;\n")
	writeHookFixture(t, filepath.Join(wtDir, "tests", "oracle", "spec.test.ts"), "test('o', () => {});\n")
	for _, args := range [][]string{{"init"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "T"}, {"add", "."}, {"commit", "-m", "init"}} {
		if out, err := workspace.SafeGitCommand(wtDir, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil {
		t.Fatalf("open task store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if cErr := store.CreateTask(task.TaskRecord{
		Key: "SUB-78", Plane: "substrate", SchemaType: task.SchemaSubstrate,
		Title: "Ask-first and shell write parity", Status: task.StatusEdit,
		ExcludeScopePaths: []string{"src/auth/secret.ts"}, Role: task.RoleImplementer,
	}); cErr != nil {
		t.Fatalf("create task: %v", cErr)
	}

	// ask_first_paths returns ask across Edit and Claude/Cursor wire adapters
	decAsk := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Edit", Cwd: wtDir, TargetFile: filepath.Join(wtDir, "migrations", "001.sql")}, "")
	if decAsk.Decision != hookDecisionAsk || !strings.Contains(decAsk.Reason, "Operator Approval Required") {
		t.Fatalf("expected ask decision for ask_first_paths, got %+v", decAsk)
	}
	var claudeOut, cursorOut bytes.Buffer
	if err := shellguard.EncodePreToolDecision(&claudeOut, &shellguard.HookPayload{IsClaudeEvent: true}, decAsk); err != nil || !strings.Contains(claudeOut.String(), `"permissionDecision":"ask"`) {
		t.Fatalf("expected Claude permissionDecision ask, err=%v out=%s", err, claudeOut.String())
	}
	if err := shellguard.EncodePreToolDecision(&cursorOut, &shellguard.HookPayload{IsCursorEvent: true}, decAsk); err != nil || !strings.Contains(cursorOut.String(), `"permission":"ask"`) {
		t.Fatalf("expected Cursor permission ask, err=%v out=%s", err, cursorOut.String())
	}

	// Shell write parity intercepts sed -i, redirect, and tee against role/denylist/ask_first_paths
	decShellOracle := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Bash", Cwd: wtDir, CommandLine: `sed -i 's/login/x/' src/auth/login.test.ts`}, "")
	if decShellOracle.Decision != hookDecisionDeny || !strings.Contains(decShellOracle.Reason, "Implementer Role") {
		t.Fatalf("expected shell sed -i on committed test to deny, got %+v", decShellOracle)
	}
	decShellDeny := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Bash", Cwd: wtDir, CommandLine: `echo x > src/auth/secret.ts`}, "")
	if decShellDeny.Decision != hookDecisionDeny || !strings.Contains(decShellDeny.Reason, "Out-of-Scope Denylist Violation") {
		t.Fatalf("expected shell redirect to denylisted path to deny, got %+v", decShellDeny)
	}
	decShellAsk := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Bash", Cwd: wtDir, CommandLine: `echo "ALTER TABLE" | tee -a migrations/001.sql`}, "")
	if decShellAsk.Decision != hookDecisionAsk {
		t.Fatalf("expected shell tee to ask_first_paths to emit ask, got %+v", decShellAsk)
	}
}

func writeHookFixture(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}
