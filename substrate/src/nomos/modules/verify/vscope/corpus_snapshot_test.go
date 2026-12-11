package vscope

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMemoizedCorpusSourceMapCachesNonTestSources(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pkg", "testdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "static", "sandbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nomos.yaml"), []byte("project: demo\ngovernance:\n  quality_gates:\n    exclude:\n      - \"static/sandbox\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "svc.go"), []byte("package pkg\nfunc Run() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "svc_test.go"), []byte("package pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "testdata", "sample.go"), []byte("package pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "static", "sandbox", "bundle.js"), []byte("function a(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := &VerifyContext{RepoRoot: dir}
	BeginVerifyContextCache(ctx)
	defer EndVerifyContextCache(ctx)

	first, err := MemoizedCorpusSourceMap(ctx, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(first) != 1 || string(first["pkg/svc.go"]) == "" {
		t.Fatalf("expected strictly pkg/svc.go in corpus snapshot, got %v", first)
	}

	if err := os.Remove(filepath.Join(dir, "pkg", "svc.go")); err != nil {
		t.Fatal(err)
	}
	second, sErr := MemoizedCorpusSourceMap(ctx, dir)
	if sErr != nil || len(second) != 1 {
		t.Fatalf("expected cached corpus snapshot on second lookup, got len=%d err=%v", len(second), sErr)
	}
}
