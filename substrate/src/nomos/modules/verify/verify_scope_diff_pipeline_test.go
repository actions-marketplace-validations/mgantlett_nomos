package verify_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func runSafeGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := workspace.SafeGitCommand(dir, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
}

func mustWriteFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

const seededShellShadowGo = `package shadow

// SplitShell shadows POSIX shell quote scanning.
func SplitShell(cmd string) []string {
	var out []string
	inSingle := false
	inDouble := false
	escaped := false
	start := 0
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if escaped { escaped = false; continue }
		if c == '\\' && !inSingle { escaped = true; continue }
		if c == '\'' && !inDouble { inSingle = !inSingle; continue }
		if c == '"' && !inSingle { inDouble = !inDouble; continue }
		if !inSingle && !inDouble && (c == ';' || c == '|' || c == '&') {
			out = append(out, cmd[start:i])
			start = i + 1
		}
	}
	return append(out, cmd[start:])
}
`

func seedMultiSensorDebtTrunk(t *testing.T) (string, string) {
	t.Helper()
	t.Setenv("NOMOS_HOME", t.TempDir())
	repo := filepath.Join(t.TempDir(), "strict-diff-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runSafeGit(t, repo, "init", "-b", "main")
	runSafeGit(t, repo, "config", "user.name", "Test")
	runSafeGit(t, repo, "config", "user.email", "test@example.com")

	mustWriteFile(t, repo, "nomos.yaml", strings.Join([]string{
		"project: strict-diff-repo",
		"default_branch: main",
		"governance:",
		"  boundary:",
		"    isolation_mode: branch",
		"  quality_gates:",
		"    strict_mode: true",
		"    verify_scope: diff",
		"    tdd_mode: strict",
		"    coverage_mode: live",
		"    intent_twin_mode: off",
		"    substrate_source_roots:",
		"      - substrate",
		"",
	}, "\n"))
	mustWriteFile(t, repo, "substrate/go.mod", "module example.com/strictdiff\n\ngo 1.24\n")

	seedJaccardAndCohesionDebt(t, repo)
	seedCloneShadowAndMonolithDebt(t, repo)
	mustWriteFile(t, repo, "testdata/unreferenced_orphan.json", `{"orphan": true}`+"\n")
	mustWriteFile(t, repo, "AGENTS.md", "See `substrate/pkg/nonexistent/ghost.go` for details.\n")
	mustWriteFile(t, repo, "substrate/pkg/alpha/wire_dto.go", "package alpha\n// WirePayload exposes a JSON tag.\ntype WirePayload struct {\n\tUserID string `json:\"user_id\"`\n}\n")
	mustWriteFile(t, repo, "ui/dto_escape.ts", "export interface UserResponse {\n  payloadMap: Record<string, any>;\n}\n")

	runSafeGit(t, repo, "add", "-A")
	runSafeGit(t, repo, "commit", "-m", "chore: seed baseline multi-sensor debt")

	wt := filepath.Join(repo, "worktrees", "strict-diff-repo-SUB-1")
	runSafeGit(t, repo, "worktree", "add", "-b", "feat/hero-ui", wt, "main")
	return repo, wt
}

func seedJaccardAndCohesionDebt(t *testing.T, repo string) {
	t.Helper()
	sharedDoc := "// Package alpha provides identical copy-pasted boilerplate documentation across sibling packages.\n"
	for idx, pkg := range []string{"alpha", "beta", "gamma"} {
		body := fmt.Sprintf(
			"%spackage %s\n\n// Allowed%d checks token membership.\nfunc Allowed%d(k string) bool {\n\tm := map[string]bool{\"tok_one\": true, \"tok_two\": true, \"tok_three\": true, \"tok_four\": true, \"tok_five\": true}\n\treturn m[k]\n}\n",
			sharedDoc, pkg, idx, idx,
		)
		mustWriteFile(t, repo, fmt.Sprintf("substrate/pkg/%s/tax.go", pkg), body)
		mustWriteFile(t, repo, fmt.Sprintf("substrate/pkg/%s/tax_test.go", pkg), fmt.Sprintf("package %s\nimport \"testing\"\nfunc TestAllowed%d(t *testing.T) { if !Allowed%d(\"tok_one\") { t.Fatal() } }\n", pkg, idx, idx))
	}
	mustWriteFile(t, repo, "substrate/pkg/alpha/sib1.go", "package alpha\n// SibOne returns 1.\nfunc SibOne() int { return SibTwo() }\n")
	mustWriteFile(t, repo, "substrate/pkg/alpha/sib2.go", "package alpha\n// SibTwo returns 2.\nfunc SibTwo() int { return 2 }\n")
	mustWriteFile(t, repo, "substrate/pkg/alpha/cmd_init_orphan.go", "package alpha\n// OrphanInit has 0 intra-package edges.\nfunc OrphanInit() int { return 42 }\n")
}

func seedCloneShadowAndMonolithDebt(t *testing.T, repo string) {
	t.Helper()
	var cloneBody strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&cloneBody, "\tif v == %d { acc += %d }\n", i, i*3)
	}
	for idx, name := range []string{"clone_a.go", "clone_b.go"} {
		mustWriteFile(t, repo, "substrate/pkg/clones/"+name, fmt.Sprintf("package clones\n// Compute%d runs duplicated branches.\nfunc Compute%d(v int) int {\n\tacc := 0\n%s\treturn acc\n}\n", idx, idx, cloneBody.String()))
	}
	mustWriteFile(t, repo, "substrate/pkg/clones/clones_test.go", "package clones\nimport \"testing\"\nfunc TestClones(t *testing.T) { if Compute0(1) != Compute1(1) { t.Fatal() } }\n")

	mustWriteFile(t, repo, "substrate/pkg/shadow/shell.go", seededShellShadowGo)
	mustWriteFile(t, repo, "substrate/pkg/shadow/shell_test.go", "package shadow\nimport \"testing\"\nfunc TestSplitShell(t *testing.T) { if len(SplitShell(\"a;b\")) != 2 { t.Fatal() } }\n")

	var big strings.Builder
	big.WriteString("package bigpkg\n")
	for i := 0; i < 95; i++ {
		fmt.Fprintf(&big, "// Fn%d returns %d.\nfunc Fn%d() int {\n\tx := %d\n\treturn x + 1\n}\n", i, i, i, i)
	}
	mustWriteFile(t, repo, "substrate/pkg/bigpkg/monolith.go", big.String())
	mustWriteFile(t, repo, "substrate/pkg/bigpkg/monolith_test.go", "package bigpkg\nimport \"testing\"\nfunc TestFn0(t *testing.T) { if Fn0() != 1 { t.Fatal() } }\n")
}

// @verifies TC-TS-28
func TestAllPipelineGatesHonorVerifyScopeDiff(t *testing.T) {
	repo, wt := seedMultiSensorDebtTrunk(t)
	pipe := verify.NewPipeline(verify.DefaultBaselineGates())

	mustWriteFile(t, wt, "ui/hero.svelte", "<script lang=\"ts\">\n  export let title = 'Nomos';\n</script>\n<h1>{title}</h1>\n")
	mustWriteFile(t, wt, "ui/hero.test.ts", "export function testHero(): boolean { return true; }\n")

	svelteCtx := &vscope.VerifyContext{
		RepoRoot:     repo,
		WorktreePath: wt,
		Strict:       true,
	}
	rep, err := pipe.Execute(svelteCtx)
	if err != nil {
		t.Fatalf("unexpected pipeline error on Svelte-only diff: %v", err)
	}
	if !rep.Passed {
		var failed []string
		for _, gr := range rep.GateResults {
			if gr != nil && !gr.Passed {
				failed = append(failed, fmt.Sprintf("%s (%s): %s", gr.GateName, gr.ProbeID, gr.Message))
			}
		}
		t.Fatalf("expected 42/42 gates to pass on unrelated Svelte diff under strict_mode=true + verify_scope=diff, got %d/%d:\n%s",
			rep.GatesPassed, rep.GatesTotal, strings.Join(failed, "\n"))
	}
	if wireDrift := sensorsummary.VerifyCorpusWireBoundaryScoped(svelteCtx, wt); wireDrift != "" {
		t.Fatalf("expected 0 wire-drift violations on unrelated Svelte diff, got: %s", wireDrift)
	}

	assertTouchedDebtFailsClosed(t, pipe, repo, wt)
}

func assertTouchedDebtFailsClosed(t *testing.T, pipe *verify.Pipeline, repo, wt string) {
	t.Helper()
	mustWriteFile(t, wt, "substrate/pkg/alpha/tax.go", "// Package alpha provides identical copy-pasted boilerplate documentation across sibling packages.\npackage alpha\n// Allowed0 checks token membership.\nfunc Allowed0(k string) bool {\n\tm := map[string]bool{\"tok_one\": true, \"tok_two\": true, \"tok_three\": true, \"tok_four\": true, \"tok_five\": true}\n\treturn m[k]\n}\n// Touch triggers diff scope.\nfunc Touch() int { return 1 }\n")
	mustWriteFile(t, wt, "substrate/pkg/alpha/cmd_init_orphan.go", "package alpha\n// OrphanInit has 0 intra-package edges.\nfunc OrphanInit() int { return 43 }\n")
	mustWriteFile(t, wt, "substrate/pkg/shadow/shell.go", seededShellShadowGo+"\n// TouchShadow triggers diff scope.\nfunc TouchShadow() int { return 1 }\n")
	mustWriteFile(t, wt, "testdata/unreferenced_orphan.json", `{"orphan": true, "touched": true}`+"\n")
	mustWriteFile(t, wt, "ui/dto_escape.ts", "export interface UserResponse {\n  payloadMap: Record<string, any>;\n  touched?: boolean;\n}\n")

	debtCtx := &vscope.VerifyContext{
		RepoRoot:     repo,
		WorktreePath: wt,
		Strict:       true,
	}
	debtRep, err := pipe.Execute(debtCtx)
	if err != nil {
		t.Fatalf("unexpected pipeline error on debt diff: %v", err)
	}
	if debtRep.Passed {
		t.Fatalf("expected pipeline to fail closed when seeded debt files are modified")
	}
	failedByProbe := make(map[string]string)
	for _, gr := range debtRep.GateResults {
		if gr != nil && !gr.Passed {
			failedByProbe[gr.ProbeID] = gr.Message
		}
	}
	wantSubstrings := map[string]string{
		"magic_string_duplication": "taxonomy_jaccard_duplication",
		"cognitive_debt":           "core_primitive_shadowing",
		"max_file_loc":             "orphan_package_spillover",
		"anti_shim":                "orphaned_fixture",
	}
	for probe, wantSub := range wantSubstrings {
		msg, ok := failedByProbe[probe]
		if !ok || !strings.Contains(msg, wantSub) {
			t.Errorf("expected probe %q to fail with %q; got ok=%v msg=%q", probe, wantSub, ok, msg)
		}
	}
	if wireDrift := sensorsummary.VerifyCorpusWireBoundaryScoped(debtCtx, wt); !strings.Contains(wireDrift, "untyped_boundary_read") {
		t.Errorf("expected VerifyCorpusWireBoundaryScoped to fail with untyped_boundary_read when ui/dto_escape.ts is modified, got %q", wireDrift)
	}
}
