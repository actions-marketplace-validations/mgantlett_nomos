package xray_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

// TestScanDependencyLeverage_ZeroPenaltyOnSinglePackageAdapter verifies dependency fan-in telemetry.
// @verifies TC-XRAY-08
func TestScanDependencyLeverage_ZeroPenaltyOnSinglePackageAdapter(t *testing.T) {
	root := t.TempDir()
	goMod := "module example.com/app\n\ngo 1.26.0\n\nrequire (\n\tgithub.com/acme/sqlwrap v1.0.0\n\tgithub.com/acme/unused v0.2.0\n\tgithub.com/acme/logging v1.1.0\n\tgithub.com/acme/indirectlib v0.1.0 // indirect\n)\n"
	mustWriteDepFile(t, filepath.Join(root, "go.mod"), goMod)
	mustWriteDepFile(t, filepath.Join(root, "cmd/app/main.go"), "package main\n\nimport (\n\t\"example.com/app/internal/store\"\n\t\"github.com/acme/logging\"\n)\n\n// main boots app.\nfunc main() {\n\tlogging.Info(store.Open())\n}\n")
	mustWriteDepFile(t, filepath.Join(root, "internal/store/db.go"), "package store\n\nimport (\n\t\"github.com/acme/logging\"\n\t\"github.com/acme/sqlwrap\"\n)\n\n// Open opens store.\nfunc Open() string {\n\tlogging.Info(\"open\")\n\treturn sqlwrap.Connect()\n}\n")

	rep, err := xray.ScanRepository(root, xray.DefaultScanOptions())
	if err != nil {
		t.Fatalf("ScanRepository failed: %v", err)
	}
	if rep.HangoverScore != 0 {
		t.Fatalf("expected clean 1-package adapter repo to keep HangoverScore 0, got %d", rep.HangoverScore)
	}
	lev := rep.DependencyLeverage
	if lev == nil {
		t.Fatal("expected non-nil DependencyLeverage report")
	}
	if lev.TotalDirectDeps != 3 || lev.ZeroImportDeps != 1 || lev.SingleSiteDeps != 1 {
		t.Fatalf("unexpected DependencyLeverage summary: %+v", lev)
	}
	if lev.Items[0].Dependency != "github.com/acme/unused" || lev.Items[0].DirectImportFiles != 0 {
		t.Fatalf("expected unused dependency ranked first, got %+v", lev.Items[0])
	}
}

func mustWriteDepFile(t *testing.T, fullPath, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
}
