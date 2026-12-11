package workspace

import "testing"

func TestWorkspaceTaxonomyPredicates(t *testing.T) {
	if !IsIgnoredScanDir("node_modules") || !IsIgnoredScanDir("worktrees") || !IsIgnoredScanDir(".venv") {
		t.Fatal("expected canonical build, worktree, and virtualenv directories to be ignored")
	}
	if IsIgnoredScanDir("substrate") || IsIgnoredScanDir("testdata") {
		t.Fatal("expected source and testdata directories not to be classified as ignored intermediate dirs")
	}
	if !HasIgnoredPathSegment("web/node_modules/pkg/index.js") || HasIgnoredPathSegment("substrate/cli/root.go") {
		t.Fatal("unexpected HasIgnoredPathSegment classification")
	}
	if LanguageByExt("main.go") != "go" || LanguageByExt(".tsx") != "typescript" || LanguageByExt("App.svelte") != "svelte" {
		t.Fatal("unexpected LanguageByExt mapping")
	}
	if !IsCodeSourceExt("service.py") || IsCodeSourceExt("types.d.ts") || IsCodeSourceExt("README.md") {
		t.Fatal("unexpected IsCodeSourceExt result")
	}
	if !IsJSFamilyExt("index.mjs") || !IsWebScriptOrSvelteExt("View.svelte") || !IsCFamilyExt("engine.hpp") {
		t.Fatal("unexpected language family helper result")
	}
	if !IsPolyglotTestPath("pkg/foo_test.go") || !IsPolyglotTestPath("src/__tests__/app.ts") || IsPolyglotTestPath("pkg/foo.go") {
		t.Fatal("unexpected IsPolyglotTestPath classification")
	}
	if !IsJSConfigFilePath("vite.config.ts") || !IsBarrelOrEntryStem("__init__") || len(DefaultBaseBranchRefs()) != 4 {
		t.Fatal("unexpected config, barrel, or base-branch helper result")
	}
}
