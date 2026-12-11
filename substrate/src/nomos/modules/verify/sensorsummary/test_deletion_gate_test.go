package sensorsummary

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func mustRunDeletionTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := workspace.RunSafeGit(dir, args...)
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func mustWriteDeletionTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func initDeletionGitRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	mustRunDeletionTestGit(t, repo, "init", "-b", "main")
	mustRunDeletionTestGit(t, repo, "config", "user.email", "ci@example.com")
	mustRunDeletionTestGit(t, repo, "config", "user.name", "Nomos CI")
	mustWriteDeletionTestFile(t, filepath.Join(repo, "pkg", "demo", "demo.go"), "package demo\nfunc Add(a, b int) int { return a + b }\n")
	mustWriteDeletionTestFile(t, filepath.Join(repo, "pkg", "demo", "demo_test.go"), "package demo\nimport \"testing\"\nfunc TestAdd(t *testing.T) { if Add(1, 2) != 3 { t.Fatal(\"bad\") } }\n")
	mustWriteDeletionTestFile(t, filepath.Join(repo, "pkg", "demo", "extra_test.go"), "package demo\nimport \"testing\"\nfunc TestExtra(t *testing.T) { if Add(2, 2) != 4 { t.Fatal(\"bad\") } }\n")
	mustRunDeletionTestGit(t, repo, "add", ".")
	mustRunDeletionTestGit(t, repo, "commit", "-m", "chore: baseline")
	return repo
}

// @verifies TC-AGT-14
func TestScanAssertionWeakeningWithApprovals_PaddingErosionAndRefactors(t *testing.T) {
	baseGo := []byte("package demo\nimport \"testing\"\nfunc TestAlpha(t *testing.T) {\n\tif 1 != 2 { t.Fatalf(\"bad\") }\n}\nfunc TestBeta(t *testing.T) {\n\tif true { t.Fatal(\"fail\") }\n}\n")
	paddedDeleteGo := []byte("package demo\nimport \"testing\"\nfunc TestAlpha(t *testing.T) {\n\tif 1 != 2 { t.Fatalf(\"bad\") }\n\tif 2 != 3 { t.Errorf(\"pad1\") }\n\tif 3 != 4 { t.Errorf(\"pad2\") }\n}\n")
	tableConsolidatedGo := []byte("package demo\nimport \"testing\"\nfunc TestCombined(t *testing.T) {\n\tt.Run(\"alpha\", func(t *testing.T) { if 1 != 2 { t.Fatalf(\"bad\") } })\n\tt.Run(\"beta\", func(t *testing.T) { if true { t.Fatal(\"fail\") } })\n}\n")
	renamedGo := []byte("package demo\nimport \"testing\"\nfunc TestAlpha(t *testing.T) {\n\tif 1 != 2 { t.Fatalf(\"bad\") }\n}\nfunc TestBetaRenamed(t *testing.T) {\n\tif true { t.Fatal(\"fail\") }\n}\n")

	cases := []struct {
		name      string
		relPath   string
		base      []byte
		cur       []byte
		approvals []string
		wantPart  string
	}{
		{
			name:     "go_padding_masked_case_deletion_rejected",
			relPath:  "pkg/demo/demo_test.go",
			base:     baseGo,
			cur:      paddedDeleteGo,
			wantPart: "test_case_deleted (removed TestBeta",
		},
		{
			name:      "go_symbol_approved_deletion_allowed",
			relPath:   "pkg/demo/demo_test.go",
			base:      baseGo,
			cur:       paddedDeleteGo,
			approvals: []string{"pkg/demo/demo_test.go::TestBeta"},
			wantPart:  "",
		},
		{
			name:      "go_wrong_symbol_approval_still_rejected",
			relPath:   "pkg/demo/demo_test.go",
			base:      baseGo,
			cur:       paddedDeleteGo,
			approvals: []string{"pkg/demo/demo_test.go::TestOther"},
			wantPart:  "test_case_deleted",
		},
		{
			name:     "go_table_driven_t_run_consolidation_allowed",
			relPath:  "pkg/demo/demo_test.go",
			base:     baseGo,
			cur:      tableConsolidatedGo,
			wantPart: "",
		},
		{
			name:     "go_test_rename_allowed",
			relPath:  "pkg/demo/demo_test.go",
			base:     baseGo,
			cur:      renamedGo,
			wantPart: "",
		},
		{
			name:     "ts_assertion_erosion_without_log_rejected",
			relPath:  "src/app.test.ts",
			base:     []byte("it('checks', () => { expect(a).toBe(1); expect(b).toBe(2); expect(c).toBe(3); });\n"),
			cur:      []byte("it('checks', () => { expect(a).toBe(1); });\n"),
			wantPart: "assertion_erosion",
		},
		{
			name:     "ts_helper_extraction_allowed",
			relPath:  "src/app.test.ts",
			base:     []byte("it('checks', () => { expect(a).toBe(1); expect(b).toBe(2); });\n"),
			cur:      []byte("it('checks', () => { expectValidPayload(a, b); });\n"),
			wantPart: "",
		},
		{
			name:     "py_padding_masked_case_deletion_rejected",
			relPath:  "tests/test_app.py",
			base:     []byte("def test_one():\n    assert 1 == 1\ndef test_two():\n    assert 2 == 2\n"),
			cur:      []byte("def test_one():\n    assert 1 == 1\n    assert 3 == 3\n"),
			wantPart: "test_case_deleted",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ScanAssertionWeakeningWithApprovals(tc.relPath, tc.base, tc.cur, tc.approvals)
			joined := strings.Join(got, "; ")
			if tc.wantPart == "" && len(got) > 0 {
				t.Fatalf("expected clean result, got %v", got)
			}
			if tc.wantPart != "" && !strings.Contains(joined, tc.wantPart) {
				t.Fatalf("expected violation containing %q, got %v", tc.wantPart, got)
			}
		})
	}
}

// @verifies TC-AGT-14
func TestScanDeletedTestSuites_RejectsUnapprovedDeletionAndPermitsRenameOrApproval(t *testing.T) {
	repo := initDeletionGitRepo(t)
	ctx := &vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo}

	if err := os.Remove(filepath.Join(repo, "pkg", "demo", "extra_test.go")); err != nil {
		t.Fatalf("remove extra_test.go: %v", err)
	}
	unapproved := ScanDeletedTestSuites(ctx, repo, nil)
	if len(unapproved) != 1 || !strings.Contains(unapproved[0], "test_file_deleted") || !strings.Contains(unapproved[0], "pkg/demo/extra_test.go") {
		t.Fatalf("expected unapproved test_file_deleted for extra_test.go, got %v", unapproved)
	}
	if symOnly := ScanDeletedTestSuites(ctx, repo, []string{"pkg/demo/extra_test.go::TestExtra"}); len(symOnly) != 1 {
		t.Fatalf("expected symbol-scoped approval NOT to authorize deleting whole suite file, got %v", symOnly)
	}
	if approved := ScanDeletedTestSuites(ctx, repo, []string{"pkg/demo/extra_test.go"}); len(approved) != 0 {
		t.Fatalf("expected file-level approval to permit deleted suite, got %v", approved)
	}
	if globApproved := ScanDeletedTestSuites(ctx, repo, []string{"pkg/**extra_test.go"}); len(globApproved) != 0 {
		t.Fatalf("expected glob approval to permit deleted suite, got %v", globApproved)
	}

	mustRunDeletionTestGit(t, repo, "checkout", "--", "pkg/demo/extra_test.go")
	mustRunDeletionTestGit(t, repo, "mv", "pkg/demo/extra_test.go", "pkg/demo/renamed_test.go")
	if renamed := ScanDeletedTestSuites(ctx, repo, nil); len(renamed) != 0 {
		t.Fatalf("expected pure git mv rename not to trigger test_file_deleted, got %v", renamed)
	}
}

// @verifies TC-AGT-14
func TestScanDeletedTestSuites_PermitsLosslessPackageSymbolMigrationAndBlocksPartialMerge(t *testing.T) {
	repo := t.TempDir()
	mustRunDeletionTestGit(t, repo, "init", "-b", "main")
	mustRunDeletionTestGit(t, repo, "config", "user.email", "test@nomos.local")
	mustRunDeletionTestGit(t, repo, "config", "user.name", "Nomos Test")

	suitePath := filepath.Join(repo, "pkg", "demo", "suite_test.go")
	extraPath := filepath.Join(repo, "pkg", "demo", "extra_test.go")
	mustWriteDeletionTestFile(t, suitePath, "package demo\n\nimport \"testing\"\n\nfunc TestBase(t *testing.T) { if 1+1 != 2 { t.Fatal(\"bad\") } }\n")
	mustWriteDeletionTestFile(t, extraPath, "package demo\n\nimport \"testing\"\n\nfunc TestExtra(t *testing.T) { if 2+2 != 4 { t.Fatal(\"bad\") } }\n")
	mustRunDeletionTestGit(t, repo, "add", "-A")
	mustRunDeletionTestGit(t, repo, "commit", "--no-verify", "-m", "chore: seed baseline suites")
	mustRunDeletionTestGit(t, repo, "checkout", "-b", "feature/SUB-88")

	if err := os.Remove(extraPath); err != nil {
		t.Fatal(err)
	}
	mustWriteDeletionTestFile(t, suitePath, "package demo\n\nimport \"testing\"\n\nfunc TestBase(t *testing.T) { if 1+1 != 2 { t.Fatal(\"bad\") } }\nfunc TestExtra(t *testing.T) { if 2+2 != 4 { t.Fatal(\"bad\") } }\n")

	ctx := &vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo}
	if merged := ScanDeletedTestSuites(ctx, repo, nil); len(merged) != 0 {
		t.Fatalf("expected lossless package-level TestExtra migration to pass, got %v", merged)
	}

	mustWriteDeletionTestFile(t, suitePath, "package demo\n\nimport \"testing\"\n\nfunc TestBase(t *testing.T) { if 1+1 != 2 { t.Fatal(\"bad\") } }\nfunc TestExtra(t *testing.T) {}\n")
	if weakened := ScanDeletedTestSuites(ctx, repo, nil); len(weakened) != 1 || !strings.Contains(weakened[0], "pkg/demo/extra_test.go::TestExtra") {
		t.Fatalf("expected weakened migrated TestExtra to fail closed, got %v", weakened)
	}
}
