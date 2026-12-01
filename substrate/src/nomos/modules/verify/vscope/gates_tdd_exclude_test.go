package vscope

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func initDiffScopeTestRepo(t *testing.T, verifyScope string) string {
	t.Helper()
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@nomos.local"},
		{"config", "user.name", "Nomos Test"},
	} {
		if out, err := workspace.SafeGitCommand(repo, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	cfgYAML := "version: \"1.0\"\ngovernance:\n  quality_gates:\n    strict_mode: true\n    verify_scope: " + verifyScope + "\n"
	for rel, body := range map[string]string{
		"nomos.yaml":         cfgYAML,
		"substrate/pkg/a.go": "package pkg\n",
		"ui/hero.svelte":     "<h1>ok</h1>\n",
	} {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "chore: seed"}} {
		if out, err := workspace.SafeGitCommand(repo, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	return repo
}

// @verifies TC-TS-28
func TestResolveDiffScope_GuardsAndSubtargetProjection(t *testing.T) {
	if scope, ok := ResolveDiffScope(nil, "", ""); ok || scope != nil {
		t.Fatalf("nil ctx must return (nil, false), got (%v, %v)", scope, ok)
	}
	nonGit := t.TempDir()
	if scope, ok := ResolveDiffScope(&VerifyContext{RepoRoot: nonGit, Strict: true}, nonGit, nonGit); ok || scope != nil {
		t.Fatalf("non-git dir must return (nil, false), got (%v, %v)", scope, ok)
	}

	repoScoped := initDiffScopeTestRepo(t, "repo")
	if _, ok := ResolveDiffScope(&VerifyContext{RepoRoot: repoScoped}, repoScoped, repoScoped); ok {
		t.Fatal("verify_scope=repo must return diffScoped=false")
	}

	repo := initDiffScopeTestRepo(t, "diff")
	if out, err := workspace.SafeGitCommand(repo, "checkout", "-b", "feature/SUB-77").CombinedOutput(); err != nil {
		t.Fatalf("checkout feature branch: %v (%s)", err, string(out))
	}
	wtCtx := &VerifyContext{RepoRoot: repo, WorktreePath: repo, TaskID: "SUB-77", Strict: true}

	assertZeroDiffAndSvelteProjection(t, wtCtx, repo)
}

func assertZeroDiffAndSvelteProjection(t *testing.T, wtCtx *VerifyContext, repo string) {
	t.Helper()
	subTarget := filepath.Join(repo, "substrate")
	emptyScope, ok := ResolveDiffScope(wtCtx, repo, subTarget)
	if !ok || len(emptyScope) != 0 {
		t.Fatalf("clean feature worktree must return empty diffScoped=true, got (%v, %v)", emptyScope, ok)
	}
	var walked []string
	if err := WalkTargetFiles(wtCtx, subTarget, func(p string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			walked = append(walked, p)
		}
		return nil
	}); err != nil || len(walked) != 0 {
		t.Fatalf("WalkTargetFiles on 0-diff strict worktree must visit 0 files, err=%v walked=%v", err, walked)
	}

	if err := os.WriteFile(filepath.Join(repo, "ui", "hero.svelte"), []byte("<h1>v2</h1>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rootScope, ok := ResolveDiffScope(wtCtx, repo, repo)
	if !ok || !rootScope["ui/hero.svelte"] || HasScopedExtension(rootScope, ".go") || !HasScopedExtension(rootScope, ".SVELTE") {
		t.Fatalf("unexpected rootScope projection: ok=%v scope=%v", ok, rootScope)
	}
	subScope, ok := ResolveDiffScope(wtCtx, repo, subTarget)
	if !ok || len(subScope) != 0 {
		t.Fatalf("svelte edit outside substrate/ must project to empty subScope with diffScoped=true, got (%v, %v)", subScope, ok)
	}
}
