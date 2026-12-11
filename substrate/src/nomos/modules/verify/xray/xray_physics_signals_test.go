package xray_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

func TestScanRepository_Wave2BPhysicsFindings(t *testing.T) {
	root := t.TempDir()
	mustWriteXrayFile(t, filepath.Join(root, "go.mod"), "module example.com/w2b\n\ngo 1.24\n")
	mustWriteXrayFile(t, filepath.Join(root, "core/core.go"), "package core\nimport \"example.com/w2b/leaf\"\nfunc Base() int { return leaf.Run() }\n")
	for _, c := range []string{"c1", "c2", "c3", "c4", "c5"} {
		mustWriteXrayFile(t, filepath.Join(root, c, c+".go"), "package "+c+"\nimport \"example.com/w2b/core\"\nfunc Use() int { return core.Base() }\n")
	}
	for _, d := range []string{"d1", "d2", "d3", "d4"} {
		mustWriteXrayFile(t, filepath.Join(root, d, d+".go"), "package "+d+"\nfunc Val() int { return 1 }\n")
	}
	mustWriteXrayFile(t, filepath.Join(root, "leaf/leaf.go"), "package leaf\nimport (\n\t\"example.com/w2b/d1\"\n\t\"example.com/w2b/d2\"\n\t\"example.com/w2b/d3\"\n\t\"example.com/w2b/d4\"\n)\nfunc Run() int { return d1.Val() + d2.Val() + d3.Val() + d4.Val() }\n")
	mustWriteXrayFile(t, filepath.Join(root, "api/dto.go"), "package api\ntype Wire struct {\n\tID string `json:\"id\"`\n\tSecret string `json:\"secret\"`\n}\n")

	runXrayGit(t, root, "init", "-b", "main")
	runXrayGit(t, root, "config", "user.email", "test@nomos.local")
	runXrayGit(t, root, "config", "user.name", "Nomos Test")
	for i := 0; i < 4; i++ {
		mustWriteXrayFile(t, filepath.Join(root, "alpha/a.go"), "package alpha\nconst V = "+string(rune('1'+i))+"\n")
		mustWriteXrayFile(t, filepath.Join(root, "beta/b.go"), "package beta\nconst V = "+string(rune('1'+i))+"\n")
		runXrayGit(t, root, "add", ".")
		runXrayGit(t, root, "commit", "-m", "cochange")
	}
	// Remove an exported JSON wire key without an intent update to trigger temporal_compat.
	mustWriteXrayFile(t, filepath.Join(root, "api/dto.go"), "package api\ntype Wire struct {\n\tID string `json:\"id\"`\n}\n")

	rep, err := xray.ScanRepository(root, xray.DefaultScanOptions())
	if err != nil {
		t.Fatalf("ScanRepository failed: %v", err)
	}
	if rep.InvertedGravityImports < 1 {
		t.Fatalf("expected InvertedGravityImports>=1, got %d", rep.InvertedGravityImports)
	}
	if len(rep.DarkMatterPairs) < 1 {
		t.Fatalf("expected DarkMatterPairs>=1, got %+v", rep.DarkMatterPairs)
	}
	if rep.TemporalBreakingChanges < 1 {
		t.Fatalf("expected TemporalBreakingChanges>=1, got %d", rep.TemporalBreakingChanges)
	}
	term := xray.FormatTerminal(rep)
	if !strings.Contains(term, "inverted gravity") || !strings.Contains(term, "dark matter") || !strings.Contains(term, "temporal drift") {
		t.Fatalf("expected Physics Signals in terminal output, got:\n%s", term)
	}
}

func TestScanRepository_InterprocPhysicsFindings(t *testing.T) {
	root := t.TempDir()
	mustWriteXrayFile(t, filepath.Join(root, "go.mod"), "module example.com/ip\n\ngo 1.24\n")
	mustWriteXrayFile(t, filepath.Join(root, "pkg/io/leak.go"), "package io\nimport \"os\"\nfunc Leak(p string) error {\n\tf, err := os.Open(p)\n\tif err != nil {\n\t\treturn err\n\t}\n\t_ = f.Name()\n\treturn nil\n}\n")
	rep, err := xray.ScanRepository(root, xray.DefaultScanOptions())
	if err != nil {
		t.Fatalf("ScanRepository failed: %v", err)
	}
	if rep.ResourceLifecycleLeaks < 1 {
		t.Fatalf("expected ResourceLifecycleLeaks>=1, got %d", rep.ResourceLifecycleLeaks)
	}
	term := xray.FormatTerminal(rep)
	if !strings.Contains(term, "3rd-Order Physics") || !strings.Contains(term, "1 resource leak") {
		t.Fatalf("expected 3rd-Order Physics line in terminal output, got:\n%s", term)
	}
}

func mustWriteXrayFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func runXrayGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := workspace.SafeGitCommand(dir, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
