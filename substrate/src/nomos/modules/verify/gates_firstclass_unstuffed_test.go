package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// @verifies TC-DOD-08
func TestFirstClassCWESinksAndSecretIsolationAndIPLeakLaw5(t *testing.T) {
	dir := t.TempDir()
	cweSrc := "package net\nimport \"crypto/tls\"\nfunc cfg() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }\n"
	if err := os.WriteFile(filepath.Join(dir, "client.go"), []byte(cweSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := &vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true}

	secRes, err := (&SecretGate{}).Evaluate(ctx)
	if err != nil || !secRes.Passed {
		t.Fatalf("expected SecretGate to pass when only CWE sink exists, got res=%+v err=%v", secRes, err)
	}
	cweRes, err := (&CWESinksGate{}).Evaluate(ctx)
	if err != nil || cweRes.Passed || cweRes.ProbeID != "cwe_sinks" || !strings.Contains(cweRes.Remedy, "CWE") {
		t.Fatalf("expected CWESinksGate to fail with dedicated CWE remedy, got res=%+v err=%v", cweRes, err)
	}
	ipGate := &IPLeakGate{}
	if !strings.Contains(ipGate.Name(), "(Law 5)") {
		t.Fatalf("expected IPLeakGate Name() to align with cell_5_1 (Law 5), got %q", ipGate.Name())
	}
}

// @verifies TC-DOD-09
func TestFirstClassPackageMassVsMaxFileLOCIsolation(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "pkg", "crowded")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 42; i++ {
		src := fmt.Sprintf("package crowded\n\n// Fn%02d returns i.\nfunc Fn%02d() int { return %d }\n", i, i, i)
		if err := os.WriteFile(filepath.Join(pkgDir, fmt.Sprintf("f%02d.go", i)), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := &vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true}

	locRes, err := (&MaxFileLOCGate{}).Evaluate(ctx)
	if err != nil || !locRes.Passed {
		t.Fatalf("expected MaxFileLOCGate to pass when every file <= 400 LOC, got res=%+v err=%v", locRes, err)
	}
	massRes, err := (&PackageMassGate{}).Evaluate(ctx)
	if err != nil || massRes.Passed || massRes.ProbeID != "package_mass" {
		t.Fatalf("expected PackageMassGate to reject >40 file package fan-out, got res=%+v err=%v", massRes, err)
	}
}

// @verifies TC-DOD-10
func TestFirstClassClonesAndDesignSlopVsCognitiveDebtIsolation(t *testing.T) {
	slopPy := "def bad_validate(x, y, z):\n    if not isinstance(x, str): raise ValueError('x')\n    if not isinstance(y, int): raise ValueError('y')\n    if not isinstance(z, dict): raise ValueError('z')\n    return True\n"
	repoDir, wtDir := setupStrictDiffRepoWithWorktree(t, "feature/SUB-777", "worktrees/demo-SUB-777", map[string]string{
		"pkg/a/lexer.go": cloneTestBlockSource("a", "ScanQuoted", "_a"),
	})
	writeTestRepoFile(t, wtDir, "pkg/b/hook.go", cloneTestBlockSource("b", "ParseHook", "_b"))
	writeTestRepoFile(t, wtDir, "app.py", slopPy)

	ctx := &vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: wtDir, TaskID: "SUB-777", Phase: "EDIT"}
	cdsRes, err := (&CognitiveDebtGate{}).Evaluate(ctx)
	if err != nil || !cdsRes.Passed {
		t.Fatalf("expected CognitiveDebtGate to stay isolated from clones/slop, got res=%+v err=%v", cdsRes, err)
	}
	cloneRes, err := (&StructuralClonesGate{}).Evaluate(ctx)
	if err != nil || cloneRes.Passed || cloneRes.ProbeID != "structural_clones" {
		t.Fatalf("expected StructuralClonesGate to catch duplicate AST clone, got res=%+v err=%v", cloneRes, err)
	}
	slopRes, err := (&DesignSlopGate{}).Evaluate(ctx)
	if err != nil || slopRes.Passed || slopRes.ProbeID != "design_slop" {
		t.Fatalf("expected DesignSlopGate to catch polyglot design slop, got res=%+v err=%v", slopRes, err)
	}
}

// @verifies TC-DOD-11
func TestDynamicRegisteredGateCountParityAcross21Cells(t *testing.T) {
	if CanonicalMatrix.Laws != 7 || CanonicalMatrix.Rings != 3 || CanonicalMatrix.Cells != 21 {
		t.Fatalf("expected immutable 7x3=21 CanonicalMatrix, got %+v", CanonicalMatrix)
	}
	count := RegisteredGateCount()
	if count != 48 || count != len(CanonicalGateOrder) {
		t.Fatalf("expected RegisteredGateCount()==48 matching CanonicalGateOrder (%d), got %d", len(CanonicalGateOrder), count)
	}
	cellProbes := 0
	for _, cell := range DefaultBaselineCells() {
		cellProbes += len(cell.ProbeIDs)
	}
	if cellProbes != count {
		t.Fatalf("expected 21 cells to cover all %d probes 1:1, got %d", count, cellProbes)
	}
}
