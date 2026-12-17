// @intent software_physics_engine_spec.md #GoPackageMerkleCache
// @verifies TC-PHY-08
package vscope

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGoPackageMerkleDigests_TransitiveInvalidationAndLeafIsolation(t *testing.T) {
	modDir := t.TempDir()
	writePkgFile(t, filepath.Join(modDir, "go.mod"), "module example.com/merkletest\n\ngo 1.24\n")
	writePkgFile(t, filepath.Join(modDir, "core", "core.go"), "package core\n\n// Val returns base.\nfunc Val() int { return 1 }\n")
	writePkgFile(t, filepath.Join(modDir, "svc", "svc.go"), "package svc\n\nimport \"example.com/merkletest/core\"\n\n// Use wraps core.\nfunc Use() int { return core.Val() }\n")
	writePkgFile(t, filepath.Join(modDir, "leaf", "leaf.go"), "package leaf\n\n// Alone returns 9.\nfunc Alone() int { return 9 }\n")

	base, err := ComputeGoPackageMerkleDigests(modDir)
	if err != nil {
		t.Fatalf("ComputeGoPackageMerkleDigests baseline failed: %v", err)
	}
	if len(base) != 3 {
		t.Fatalf("expected 3 packages, got %d (%v)", len(base), base)
	}

	writePkgFile(t, filepath.Join(modDir, "core", "core.go"), "package core\n\n// Val returns updated base.\nfunc Val() int { return 2 }\n")
	afterCore, err := ComputeGoPackageMerkleDigests(modDir)
	if err != nil {
		t.Fatalf("ComputeGoPackageMerkleDigests after core edit failed: %v", err)
	}
	if afterCore["./core"] == base["./core"] || afterCore["./svc"] == base["./svc"] {
		t.Fatalf("expected core change to invalidate ./core and transitive importer ./svc")
	}
	if afterCore["./leaf"] != base["./leaf"] {
		t.Fatalf("expected unrelated ./leaf digest %s to stay unchanged, got %s", base["./leaf"], afterCore["./leaf"])
	}

	writePkgFile(t, filepath.Join(modDir, "core", "core_test.go"), "package core\n\nimport \"testing\"\n\nfunc TestVal(t *testing.T) {}\n")
	afterCoreTest, err := ComputeGoPackageMerkleDigests(modDir)
	if err != nil {
		t.Fatalf("ComputeGoPackageMerkleDigests after test edit failed: %v", err)
	}
	if afterCoreTest["./core"] == afterCore["./core"] {
		t.Fatal("expected core_test.go edit to invalidate ./core")
	}
	if afterCoreTest["./svc"] != afterCore["./svc"] {
		t.Fatal("expected core_test.go edit NOT to invalidate downstream non-test importer ./svc")
	}
}

func TestExpandAndSplitCachedGoPackages_SaveAndReuse(t *testing.T) {
	modDir := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "pkg-merkle")
	writePkgFile(t, filepath.Join(modDir, "go.mod"), "module example.com/split\n\ngo 1.24\n")
	writePkgFile(t, filepath.Join(modDir, "a", "a.go"), "package a\nfunc F() int { return 1 }\n")
	writePkgFile(t, filepath.Join(modDir, "b", "b.go"), "package b\nfunc G() int { return 2 }\n")

	plan, err := ExpandAndSplitCachedGoPackages(modDir, cacheDir, []string{"./..."})
	if err != nil || len(plan.UncachedPkgs) != 2 || len(plan.CachedCoverages) != 0 {
		t.Fatalf("expected 2 uncached pkgs initially, got %+v err=%v", plan, err)
	}
	testOut := "ok  \texample.com/split/a\t0.010s\tcoverage: 80.0% of statements\nok  \texample.com/split/b\t0.012s\tcoverage: 60.0% of statements\n"
	SavePassingGoPackageMerkleReceipts(cacheDir, plan, testOut, "2026-12-01T00:00:00Z")

	plan2, err := ExpandAndSplitCachedGoPackages(modDir, cacheDir, []string{"./..."})
	if err != nil || len(plan2.UncachedPkgs) != 0 || len(plan2.CachedCoverages) != 2 {
		t.Fatalf("expected 0 uncached and 2 cached after save, got %+v err=%v", plan2, err)
	}
	if got := CombineGoCoverageAverage(plan2.CachedCoverages, 0, 0); got != 70.0 {
		t.Fatalf("expected combined avg coverage 70.0, got %.2f", got)
	}
}

func TestExpandAndSplitCachedGoPackages_ExcludesBuildTagOnlyPackage(t *testing.T) {
	modDir := t.TempDir()
	writePkgFile(t, filepath.Join(modDir, "go.mod"), "module example.com/buildtagtest\n\ngo 1.24\n")
	writePkgFile(t, filepath.Join(modDir, "core", "core.go"), "package core\nfunc Ok() int { return 1 }\n")
	writePkgFile(t, filepath.Join(modDir, "foundryonly", "secret.go"), "//go:build foundry\n\npackage foundryonly\nfunc Hidden() int { return 2 }\n")

	plan, err := ExpandAndSplitCachedGoPackages(modDir, "", []string{"./..."})
	if err != nil {
		t.Fatalf("ExpandAndSplitCachedGoPackages failed: %v", err)
	}
	if len(plan.UncachedPkgs) != 1 || plan.UncachedPkgs[0] != "./core" {
		t.Fatalf("expected only ./core (excluding //go:build foundry package), got %v", plan.UncachedPkgs)
	}
}

func TestExpandAndSplitCachedGoPackages_ExcludesUnderscoreAndNestedGoModules(t *testing.T) {
	modDir := t.TempDir()
	writePkgFile(t, filepath.Join(modDir, "go.mod"), "module example.com/root\n\ngo 1.24\n")
	writePkgFile(t, filepath.Join(modDir, "core", "core.go"), "package core\nfunc Ok() int { return 1 }\n")
	writePkgFile(t, filepath.Join(modDir, "_examples", "demo", "main.go"), "package main\nfunc main() {}\n")
	writePkgFile(t, filepath.Join(modDir, "submod", "go.mod"), "module example.com/submod\n\ngo 1.24\n")
	writePkgFile(t, filepath.Join(modDir, "submod", "sub.go"), "package submod\nfunc Sub() int { return 2 }\n")

	plan, err := ExpandAndSplitCachedGoPackages(modDir, "", []string{"./..."})
	if err != nil {
		t.Fatalf("ExpandAndSplitCachedGoPackages failed: %v", err)
	}
	if len(plan.UncachedPkgs) != 1 || plan.UncachedPkgs[0] != "./core" {
		t.Fatalf("expected only ./core (excluding _examples and nested go.mod), got %v", plan.UncachedPkgs)
	}
}

func writePkgFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
