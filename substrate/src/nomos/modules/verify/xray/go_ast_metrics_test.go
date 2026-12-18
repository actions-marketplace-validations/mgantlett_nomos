package xray

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCountExplicitPolyglotStubs_CSharpAndGo(t *testing.T) {
	csSrc := []byte("public class Handler {\n\tpublic void Run() => throw new NotImplementedException();\n}\n")
	if got := countExplicitPolyglotStubs("csharp", csSrc); got != 1 {
		t.Fatalf("expected 1 expression-bodied C# stub, got %d", got)
	}
	goSrc := []byte("package p\nfunc Stub() { panic(\"todo\") }\nfunc Real() { x := 1; _ = x }\n")
	if got := countExplicitPolyglotStubs("go", goSrc); got != 1 {
		t.Fatalf("expected 1 Go panic stub, got %d", got)
	}
	pyAbstract := []byte("class Base:\n    def decode(self, data):\n        raise NotImplementedError()  # pragma: no cover\n\n    @abstractmethod\n    def flush(self):\n        raise NotImplementedError()\n\ndef real_stub():\n    raise NotImplementedError()\n")
	if got := countExplicitPolyglotStubs("python", pyAbstract); got != 1 {
		t.Fatalf("expected 1 non-abstract Python stub (exempting pragma/abstractmethod), got %d", got)
	}
	if !isExampleOrTypingStubExempt("_examples/logging/main.go", "go") || !isExampleOrTypingStubExempt("httpx/_types.py", "python") {
		t.Fatalf("expected _examples and python _types.py to be stub-exempt")
	}
}

// @verifies TC-XRAY-06
// @verifies TC-XRAY-07
func TestScanRepositoryInstructionDriftWorkaroundsAndRamp(t *testing.T) {
	root := t.TempDir()
	svcDir := filepath.Join(root, "svc")
	if err := os.MkdirAll(svcDir, 0755); err != nil {
		t.Fatalf("mkdir svc: %v", err)
	}
	goCode := "package main\n\n// HACK: bypass race until queue refactor\nfunc main() { println(\"ok\") }\n"
	if err := os.WriteFile(filepath.Join(svcDir, "main.go"), []byte(goCode), 0644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("Check `svc/missing.go` before editing.\n"), 0644); err != nil {
		t.Fatalf("write CLAUDE.md: %v", err)
	}

	rep, err := ScanRepository(root, DefaultScanOptions())
	if err != nil {
		t.Fatalf("ScanRepository failed: %v", err)
	}
	if rep.UntrackedWorkarounds != 1 {
		t.Fatalf("expected UntrackedWorkarounds=1, got %d", rep.UntrackedWorkarounds)
	}
	if rep.InstructionDrift == nil || rep.InstructionDrift.TotalDrifted != 1 {
		t.Fatalf("expected InstructionDrift.TotalDrifted=1, got %+v", rep.InstructionDrift)
	}
	if rep.HangoverScore != 3 {
		t.Fatalf("expected bounded HangoverScore=3 (2 drift + 1 workaround), got %d", rep.HangoverScore)
	}
	if len(rep.RampSteps) != 3 {
		t.Fatalf("expected 3-Step Tonight Ramp, got %+v", rep.RampSteps)
	}
	term := FormatTerminal(rep)
	md := FormatMarkdown(rep)
	if !strings.Contains(term, "Instruction Drift") || !strings.Contains(term, "3-Step Tonight Ramp") {
		t.Fatalf("expected terminal output to contain Instruction Drift and 3-Step Tonight Ramp:\n%s", term)
	}
	if !strings.Contains(md, "3-Step Tonight Ramp") || !strings.Contains(md, "Stale Agent Instruction") {
		t.Fatalf("expected markdown output to contain 3-Step Tonight Ramp and drift row:\n%s", md)
	}
}
