package task

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// @verifies TC-TSK-23
func TestEvaluateTaskWriteBoundaries_HeldOutOracleLock(t *testing.T) {
	repo := t.TempDir()
	runScopeGit(t, repo, "init")
	runScopeGit(t, repo, "config", "user.email", "test@example.com")
	runScopeGit(t, repo, "config", "user.name", "Test")

	writeScopeFile(t, repo, "pkg/calc/calc.go", "package calc\nfunc Add(a, b int) int { return a + b }\n")
	writeScopeFile(t, repo, "pkg/calc/calc_test.go", "package calc\nimport \"testing\"\nfunc TestAdd(t *testing.T) {}\n")
	writeScopeFile(t, repo, "tests/oracle/contract_test.go", "package oracle\n")
	runScopeGit(t, repo, "add", ".")
	runScopeGit(t, repo, "commit", "-m", "seed repo")

	lockedRec := &TaskRecord{Key: "SUB-23", Plane: "substrate", LockTests: true}
	if reason := EvaluateTaskWriteBoundaries(repo, "SUB-23", "pkg/calc/calc_test.go", lockedRec, nil); !strings.Contains(reason, "Held-Out Verification Oracle Violation") {
		t.Fatalf("expected --lock-tests to block editing committed test file, got %q", reason)
	}
	if reason := EvaluateTaskWriteBoundaries(repo, "SUB-23", "pkg/calc/calc_extra_test.go", lockedRec, nil); reason != "" {
		t.Fatalf("expected --lock-tests to permit net-new test file, got %q", reason)
	}
	if reason := EvaluateTaskWriteBoundaries(repo, "SUB-23", "pkg/calc/calc.go", lockedRec, nil); reason != "" {
		t.Fatalf("expected --lock-tests to permit production source file, got %q", reason)
	}

	unlockedRec := &TaskRecord{Key: "SUB-24", Plane: "substrate", LockTests: false}
	if reason := EvaluateTaskWriteBoundaries(repo, "SUB-24", "tests/oracle/contract_test.go", unlockedRec, []string{"tests/oracle/**"}); !strings.Contains(reason, "Immutable Verification Oracle Violation") {
		t.Fatalf("expected immutable_test_paths to block SUB edit, got %q", reason)
	}
	if reason := EvaluateTaskWriteBoundaries(repo, "INT-24", "tests/oracle/contract_test.go", nil, []string{"tests/oracle/**"}); reason != "" {
		t.Fatalf("expected immutable_test_paths not to trigger on INT task, got %q", reason)
	}
}

// @verifies TC-TSK-24
func TestEvaluateTaskWriteBoundaries_HardScopeWriteFence(t *testing.T) {
	rec := &TaskRecord{
		Key:        "SUB-24",
		Plane:      "substrate",
		ScopePaths: []string{"src/auth/login.ts", "pkg/billing/**"},
	}
	cases := []struct {
		name      string
		relPath   string
		wantBlock bool
	}{
		{name: "exact_scoped_file_allowed", relPath: "src/auth/login.ts", wantBlock: false},
		{name: "paired_ts_test_allowed", relPath: "src/auth/login.test.ts", wantBlock: false},
		{name: "paired_dunder_tests_allowed", relPath: "src/auth/__tests__/login.test.ts", wantBlock: false},
		{name: "glob_dir_file_allowed", relPath: "pkg/billing/invoice.go", wantBlock: false},
		{name: "scratch_tmp_allowed", relPath: ".tmp/walkthrough-SUB-24.md", wantBlock: false},
		{name: "unrelated_file_blocked", relPath: "src/ui/navbar.ts", wantBlock: true},
		{name: "unrelated_test_blocked", relPath: "src/ui/navbar.test.ts", wantBlock: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason := EvaluateTaskWriteBoundaries("", "SUB-24", tc.relPath, rec, nil)
			if tc.wantBlock && !strings.Contains(reason, "Hard Scope Fence Violation") {
				t.Fatalf("expected Hard Scope Fence Violation for %s, got %q", tc.relPath, reason)
			}
			if !tc.wantBlock && reason != "" {
				t.Fatalf("expected %s to be permitted, got %q", tc.relPath, reason)
			}
		})
	}
}

// @verifies TC-TSK-25
// @verifies TC-TSK-26
func TestEvaluateTaskWritePolicy_AskFirstDenylistAndRoles(t *testing.T) {
	repo := t.TempDir()
	runScopeGit(t, repo, "init")
	runScopeGit(t, repo, "config", "user.email", "test@example.com")
	runScopeGit(t, repo, "config", "user.name", "Test")
	writeScopeFile(t, repo, "pkg/auth/auth.go", "package auth\n")
	writeScopeFile(t, repo, "pkg/auth/auth_test.go", "package auth\n")
	writeScopeFile(t, repo, "migrations/001.sql", "SELECT 1;\n")
	writeScopeFile(t, repo, "docs/guide.md", "# Guide\n")
	runScopeGit(t, repo, "add", ".")
	runScopeGit(t, repo, "commit", "-m", "seed")

	askRec := &TaskRecord{Key: "SUB-25", Plane: "substrate"}
	vAsk := EvaluateTaskWritePolicy(repo, "SUB-25", "migrations/001.sql", askRec, nil, []string{"migrations/**"})
	if vAsk.Decision != WriteDecisionAsk || !strings.Contains(vAsk.Reason, "Operator Approval Required") {
		t.Fatalf("expected ask decision on ask_first_paths, got %+v", vAsk)
	}
	if verifyDeny := EvaluateTaskWriteBoundaries(repo, "SUB-25", "migrations/001.sql", askRec, nil); verifyDeny != "" {
		t.Fatalf("expected nomos verify to allow operator-approved ask_first_paths edit, got %q", verifyDeny)
	}

	denyRec := &TaskRecord{Key: "SUB-26", Plane: "substrate", ScopePaths: []string{"pkg/**"}, ExcludeScopePaths: []string{"pkg/auth/**"}}
	if v := EvaluateTaskWritePolicy(repo, "SUB-26", "pkg/auth/auth.go", denyRec, nil, nil); v.Decision != WriteDecisionDeny || !strings.Contains(v.Reason, "Out-of-Scope Denylist Violation") {
		t.Fatalf("expected denylist to override allowlist, got %+v", v)
	}

	testerRec := &TaskRecord{Key: "SUB-26", Plane: "substrate", Role: RoleTester}
	if v := EvaluateTaskWritePolicy(repo, "SUB-26", "pkg/auth/auth.go", testerRec, nil, nil); v.Decision != WriteDecisionDeny || !strings.Contains(v.Reason, "Tester Role") {
		t.Fatalf("expected tester role to deny prod edit, got %+v", v)
	}
	if v := EvaluateTaskWritePolicy(repo, "SUB-26", "pkg/auth/auth_test.go", testerRec, nil, nil); v.Decision != WriteDecisionAllow {
		t.Fatalf("expected tester role to permit test edit, got %+v", v)
	}

	implRec := &TaskRecord{Key: "SUB-26", Plane: "substrate", Role: RoleImplementer}
	if v := EvaluateTaskWritePolicy(repo, "SUB-26", "pkg/auth/auth_test.go", implRec, nil, nil); v.Decision != WriteDecisionDeny || !strings.Contains(v.Reason, "Implementer Role") {
		t.Fatalf("expected implementer role to deny committed test edit, got %+v", v)
	}
	if v := EvaluateTaskWritePolicy(repo, "SUB-26", "pkg/auth/auth_extra_test.go", implRec, nil, nil); v.Decision != WriteDecisionAllow {
		t.Fatalf("expected implementer role to permit net-new test, got %+v", v)
	}

	docsRec := &TaskRecord{Key: "SUB-26", Plane: "substrate", Role: RoleDocs}
	if v := EvaluateTaskWritePolicy(repo, "SUB-26", "pkg/auth/auth.go", docsRec, nil, nil); v.Decision != WriteDecisionDeny || !strings.Contains(v.Reason, "Docs Role") {
		t.Fatalf("expected docs role to deny code edit, got %+v", v)
	}
	if v := EvaluateTaskWritePolicy(repo, "SUB-26", "docs/guide.md", docsRec, nil, nil); v.Decision != WriteDecisionAllow {
		t.Fatalf("expected docs role to permit markdown edit, got %+v", v)
	}
	if _, err := ValidateTaskRole("bogus"); err == nil {
		t.Fatal("expected ValidateTaskRole to reject unknown role")
	}
}

// @verifies TC-ASC-07
func TestASC07WorktreeControlPlaneSubDenyVsIntAndNarrowScope(t *testing.T) {
	repo := t.TempDir()
	unscopedSub := &TaskRecord{Key: "SUB-77", Plane: "substrate"}
	broadSub := &TaskRecord{Key: "SUB-78", Plane: "substrate", ScopePaths: []string{"**"}}
	docsSub := &TaskRecord{Key: "SUB-79", Plane: "substrate", Role: RoleDocs}
	narrowSub := &TaskRecord{Key: "SUB-80", Plane: "substrate", ScopePaths: []string{".github/workflows/**"}}
	intentRec := &TaskRecord{Key: "INT-77", Plane: "intent"}

	for _, rel := range []string{".vscode/settings.json", ".cursor/mcp.json", "AGENTS.md", "CLAUDE.md", ".github/workflows/ci.yml"} {
		if v := EvaluateTaskWritePolicy(repo, "SUB-77", rel, unscopedSub, nil, nil); v.Decision != WriteDecisionDeny {
			t.Fatalf("expected unscoped SUB-* to deny %s, got %+v", rel, v)
		}
		if v := EvaluateTaskWritePolicy(repo, "SUB-78", rel, broadSub, nil, nil); v.Decision != WriteDecisionDeny {
			t.Fatalf("expected broad-wildcard SUB-* to deny %s, got %+v", rel, v)
		}
		if v := EvaluateTaskWritePolicy(repo, "INT-77", rel, intentRec, nil, nil); v.Decision != WriteDecisionAllow {
			t.Fatalf("expected INT-* to allow %s, got %+v", rel, v)
		}
	}
	if v := EvaluateTaskWritePolicy(repo, "SUB-79", "AGENTS.md", docsSub, nil, nil); v.Decision != WriteDecisionDeny {
		t.Fatalf("expected SUB-* docs role to deny AGENTS.md, got %+v", v)
	}
	if v := EvaluateTaskWritePolicy(repo, "SUB-80", ".github/workflows/ci.yml", narrowSub, nil, nil); v.Decision != WriteDecisionAllow {
		t.Fatalf("expected explicit narrow control-plane scope to allow .github/workflows/ci.yml, got %+v", v)
	}
}

func writeScopeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func runScopeGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := workspace.SafeGitCommand(dir, args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
	}
}

func TestIsTestSuiteRelPath_PHPUnit(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{path: "src/MailerTest.php", want: true},
		{path: "src/mailer_test.php", want: true},
		{path: "tests/Unit/ImapTest.php", want: true},
		{path: "src/Mailer.php", want: false},
	}
	for _, tc := range cases {
		if got := IsTestSuiteRelPath(tc.path); got != tc.want {
			t.Fatalf("IsTestSuiteRelPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}
