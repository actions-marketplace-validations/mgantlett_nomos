package polygate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func TestPolygateViolationEvaluatorsAndTDDHelpers(t *testing.T) {
	if len(EvaluateCoverageViolations(50.0, 65.0)) != 1 || len(EvaluateCoverageViolations(80.0, 65.0)) != 0 {
		t.Fatalf("unexpected EvaluateCoverageViolations result")
	}
	if len(EvaluateCDSViolations([]astdebt.FileMetric{{Name: "a.go", CDS: 50}}, 45)) != 1 {
		t.Fatalf("expected CDS violation")
	}
	if len(EvaluateDocstringViolations(50, 90, 1, 2, []string{"Foo"})) != 1 {
		t.Fatalf("expected docstring violation")
	}
	if len(EvaluateComplexityViolations([]astdebt.FunctionMetric{{File: "a.go", Line: 1, Name: "f", Complexity: 20, LOC: 70}}, 14, 55)) != 2 {
		t.Fatalf("expected complexity and LOC violations")
	}
	if len(EvaluateFileLOCViolations([]astdebt.FileMetric{{Name: "a.go", LOC: 450}}, 400)) != 1 {
		t.Fatalf("expected file LOC violation")
	}
	if len(EvaluateZeroFilesystemAliasViolations([]string{"sym"})) != 1 || len(EvaluateZeroFilesystemAliasViolations(nil)) != 0 {
		t.Fatalf("unexpected symlink violation output")
	}

	pct, ok := ParseSimpleCovCoverage([]byte(`{"RSpec":{"coverage":{"/app/lib/foo.rb":{"lines":[1,1,0,null]}}}}`))
	if !ok || pct < 66.0 || pct > 67.0 {
		t.Fatalf("expected ~66.6%% SimpleCov coverage, got pct=%v ok=%v", pct, ok)
	}

	if !IsPolyglotImplFileForTDD("worker.py") || IsPolyglotImplFileForTDD("test_worker.py") || IsPolyglotImplFileForTDD("types.d.ts") {
		t.Fatalf("unexpected IsPolyglotImplFileForTDD classification")
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "calc.go"), []byte("package sample\nfunc Add(a, b int) int { return a + b }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calc_test.go"), []byte("package sample\nimport \"testing\"\nfunc TestAdd(t *testing.T) { if Add(1, 2) != 3 { t.Fatal() } }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	hasGo, hasTest := InspectPackageFiles(dir)
	if !hasGo || !hasTest {
		t.Fatalf("expected coupled Go tests to pass InspectPackageFiles, got hasGo=%v hasTest=%v", hasGo, hasTest)
	}
}

// @verifies TC-TS-30
func TestEvaluatePackageFanOutViolationsEnforcesMaxPackageLOC(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "pkg", "heavy")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		t.Fatal(err)
	}
	body := "package heavy\n" + strings.Repeat("var x = 1\n", 60)
	if err := os.WriteFile(filepath.Join(pkgDir, "part_a.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "part_b.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	thresh := astdebt.DefaultThresholds()
	thresh.MaxPackageLOC = 100
	metrics := []astdebt.FileMetric{{Name: "pkg/heavy/part_a.go", LOC: 61}}
	violations := EvaluatePackageFanOutViolations(nil, dir, metrics, thresh)
	if len(violations) != 1 || !strings.Contains(violations[0], "non-test package LOC") || !strings.Contains(violations[0], "horizontal file sharding") {
		t.Fatalf("expected MaxPackageLOC violation advising against horizontal file sharding, got %v", violations)
	}
	thresh.MaxPackageLOC = 200
	if clean := EvaluatePackageFanOutViolations(nil, dir, metrics, thresh); len(clean) != 0 {
		t.Fatalf("expected package within MaxPackageLOC=200 to pass, got %v", clean)
	}
}

// @verifies TC-PHY-09
func TestResolveGoMerkleCacheDir_EditTiering(t *testing.T) {
	t.Setenv(EnvNoVerifyCache, "")
	t.Setenv(envForceFullGoTest, "")
	cacheDir, isEdit := resolveGoMerkleCacheDir(&vscope.VerifyContext{Phase: "EDIT"}, t.TempDir())
	if !isEdit || cacheDir == "" {
		t.Fatalf("expected EDIT phase with cacheDir, got isEdit=%v cacheDir=%q", isEdit, cacheDir)
	}
	cacheDirRev, isEditRev := resolveGoMerkleCacheDir(&vscope.VerifyContext{Phase: "REVIEW"}, t.TempDir())
	if isEditRev || cacheDirRev == "" {
		t.Fatalf("expected REVIEW phase non-short with cacheDir, got isEdit=%v cacheDir=%q", isEditRev, cacheDirRev)
	}
	if !CanUseToolchainReceiptCache(&vscope.VerifyContext{Phase: "REVIEW"}) {
		t.Fatal("expected REVIEW phase to allow full toolchain receipt cache")
	}
	if CanUseToolchainReceiptCache(&vscope.VerifyContext{Phase: "EDIT"}) {
		t.Fatal("expected EDIT phase to bypass disk full toolchain receipt cache")
	}
}

func TestShouldSkipGoSuiteForNonGoRangePush(t *testing.T) {
	t.Setenv(envForceFullGoTest, "")
	repoDir := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		out, err := workspace.RunSafeGit(repoDir, args...)
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", constants.ValMain)
	runGit("config", "user.email", "test@nomos.local")
	runGit("config", "user.name", "Nomos Test")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# Base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "--no-verify", "-m", "chore: base")
	baseSHA := runGit("rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# Updated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "--no-verify", "-m", "docs: update readme")
	docSHA := runGit("rev-parse", "HEAD")

	if !shouldSkipGoSuiteForNonGoDiff(&vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: repoDir, CommitRange: baseSHA + ".." + docSHA}, repoDir) {
		t.Fatal("expected non-Go pre-push commit range to skip full Go test suite")
	}

	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "--no-verify", "-m", "fix: add main")
	goSHA := runGit("rev-parse", "HEAD")

	if shouldSkipGoSuiteForNonGoDiff(&vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: repoDir, CommitRange: docSHA + ".." + goSHA}, repoDir) {
		t.Fatal("expected Go pre-push commit range to run Go test suite")
	}
}

// @verifies TC-TS-34
func TestStylesheetGuardrails_ReachabilityAndCeiling(t *testing.T) {
	tests := []struct {
		name              string
		files             map[string]string
		wantOrphanSubstr  string
		wantCeilingSubstr string
	}{
		{
			name: "referenced stylesheet partial and app entrypoint pass cleanly",
			files: map[string]string{
				"substrate/ui/src/app.css":           "body { margin: 0; }\n",
				"substrate/ui/src/panel.css":         "@import './panel-partial.css';\n.panel { display: grid; }\n",
				"substrate/ui/src/panel-partial.css": ".panel-item { padding: 4px; }\n",
				"substrate/ui/src/Panel.svelte":      "<script>import './panel.css';</script>\n",
			},
		},
		{
			name: "unreferenced stylesheet fails reachability",
			files: map[string]string{
				"substrate/ui/src/orphan-widget.css": ".orphan { color: red; }\n",
				"substrate/ui/src/Panel.svelte":      "<div>ok</div>\n",
			},
			wantOrphanSubstr: "substrate/ui/src/orphan-widget.css",
		},
		{
			name: "oversized stylesheet fails 1200-LOC ceiling",
			files: map[string]string{
				"substrate/ui/src/giant.css":    strings.Repeat(".row { display: block; }\n", MaxStylesheetFileLOC+5),
				"substrate/ui/src/Panel.svelte": "<script>import './giant.css';</script>\n",
			},
			wantCeilingSubstr: "substrate/ui/src/giant.css",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for rel, content := range tc.files {
				full := filepath.Join(root, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			orphans := FindUnimportedPolyglotModules(nil, root)
			if tc.wantOrphanSubstr == "" && len(orphans) != 0 {
				t.Fatalf("expected 0 orphan stylesheets, got %v", orphans)
			}
			if tc.wantOrphanSubstr != "" {
				if len(orphans) != 1 || !strings.Contains(orphans[0], tc.wantOrphanSubstr) {
					t.Fatalf("expected orphan %q, got %v", tc.wantOrphanSubstr, orphans)
				}
			}

			violations := EvaluatePackageFanOutViolations(nil, root, nil, astdebt.DefaultThresholds())
			if tc.wantCeilingSubstr == "" && len(violations) != 0 {
				t.Fatalf("expected 0 stylesheet LOC violations, got %v", violations)
			}
			if tc.wantCeilingSubstr != "" {
				if len(violations) != 1 || !strings.Contains(violations[0], tc.wantCeilingSubstr) {
					t.Fatalf("expected LOC violation containing %q, got %v", tc.wantCeilingSubstr, violations)
				}
			}
		})
	}
}
