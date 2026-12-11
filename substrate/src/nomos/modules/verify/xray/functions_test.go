package xray

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// @verifies TC-XRAY-09
func TestScanFunctions_SingleFileAndCompactBudget(t *testing.T) {
	dir := t.TempDir()
	goFile := filepath.Join(dir, "sample.go")
	src := `package sample

func check(a, b, c bool) int {
	n := 0
	if a {
		n++
	}
	if b {
		n++
	}
	if c {
		n++
	}
	return n
}

func wrapA(x int) int { return inner(x) }
func wrapB(x int) int { return inner(x) }
func wrapC(x int) int { return inner(x) }
`
	if err := os.WriteFile(goFile, []byte(src), 0644); err != nil {
		t.Fatalf("write sample.go: %v", err)
	}
	rep, err := ScanFunctions([]string{goFile}, FunctionScanOptions{Top: 10})
	if err != nil {
		t.Fatalf("ScanFunctions: %v", err)
	}
	if rep.FilesScanned != 1 || rep.FunctionsCount != 4 || rep.TrivialWrappers != 3 {
		t.Fatalf("unexpected counts: %+v", rep)
	}
	if len(rep.WrapperBurstFiles) != 1 || !rep.Passed {
		t.Fatalf("expected 1 wrapper burst file and advisory Passed=true, got %+v", rep)
	}
	table := RenderFunctionsTable(rep)
	if !strings.Contains(table, "npath") || !strings.Contains(table, "Wrapper Burst") || len(table) > 4096 {
		t.Fatalf("unexpected table output (len=%d):\n%s", len(table), table)
	}

	strict, err := ScanFunctions([]string{goFile}, FunctionScanOptions{Top: 10, MaxNPath: 4, BlockTrivialWrappers: true})
	if err != nil {
		t.Fatalf("ScanFunctions strict: %v", err)
	}
	if strict.Passed || len(strict.Violations) < 4 {
		t.Fatalf("expected strict opt-in gates to fail with violations, got %+v", strict)
	}

	repoRep, err := ScanRepository(dir, XrayScanOptions{})
	if err != nil {
		t.Fatalf("ScanRepository: %v", err)
	}
	if len(repoRep.ComplexitySummary) != 5 || repoRep.TrivialWrappers != 3 || len(repoRep.WrapperBurstFiles) != 1 {
		t.Fatalf("expected ScanRepository complexity parity, got summary=%d wrappers=%d bursts=%v",
			len(repoRep.ComplexitySummary), repoRep.TrivialWrappers, repoRep.WrapperBurstFiles)
	}
	if term := FormatTerminal(repoRep); !strings.Contains(term, "Function Profile") || !strings.Contains(term, "npath max 8") {
		t.Fatalf("expected FormatTerminal to render Function Profile with npath max 8, got:\n%s", term)
	}
}
