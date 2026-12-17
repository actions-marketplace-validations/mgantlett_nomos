package verify

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func TestValidateAntiShim(t *testing.T) {
	// Valid function
	valid := AntiShimDTO{Name: "DoWork", BodyStatementCount: 2, IsPanicShim: false}
	if err := ValidateAntiShim(valid); err != nil {
		t.Errorf("expected valid dto to pass: %v", err)
	}

	// Empty stub
	empty := AntiShimDTO{Name: "EmptyStub", BodyStatementCount: 0}
	if err := ValidateAntiShim(empty); err == nil {
		t.Errorf("expected empty stub to fail validation")
	}

	// Panic shim
	panicShim := AntiShimDTO{Name: "PanicStub", BodyStatementCount: 1, IsPanicShim: true}
	if err := ValidateAntiShim(panicShim); err == nil {
		t.Errorf("expected panic stub to fail validation")
	}

	// Forbidden literal shim
	forbid := AntiShimDTO{Name: "BadLiteral", BodyStatementCount: 1, ForbiddenLiteralShim: "/home/developer/"}
	if err := ValidateAntiShim(forbid); err == nil {
		t.Errorf("expected forbidden literal to fail validation")
	}

	// Trivial pass shim
	trivial := AntiShimDTO{Name: "Evaluate", BodyStatementCount: 1, IsTrivialPassShim: true}
	if err := ValidateAntiShim(trivial); err == nil {
		t.Errorf("expected trivial pass shim to fail validation")
	}
}

func TestScanFunctionAntiShim(t *testing.T) {
	src := `package test
func Real() {
	x := 1
	_ = x
}

func Stub() {}

func PanicTodo() {
	panic("TODO: implement me")
}

func Evaluate() (*GateResult, error) {
	return &GateResult{GateName: "Trivial", Passed: true}, nil
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "test.go", []byte(src), 0)
	if err != nil {
		t.Fatalf("failed parsing test file: %v", err)
	}

	var dtoArray []AntiShimDTO
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			dto := ScanFunctionAntiShim(fn)
			dtoArray = append(dtoArray, dto)
		}
	}

	if len(dtoArray) != 4 {
		t.Fatalf("expected 4 functions, got %d", len(dtoArray))
	}

	// Real
	if dtoArray[0].BodyStatementCount != 2 || dtoArray[0].IsPanicShim {
		t.Errorf("unexpected Real dto: %+v", dtoArray[0])
	}

	// Stub
	if dtoArray[1].BodyStatementCount != 0 {
		t.Errorf("expected Stub to have 0 statements, got %d", dtoArray[1].BodyStatementCount)
	}

	// PanicTodo
	if !dtoArray[2].IsPanicShim {
		t.Errorf("expected PanicTodo to be identified as panic shim")
	}

	// Trivial Evaluate shim
	if !dtoArray[3].IsTrivialPassShim {
		t.Errorf("expected Evaluate to be identified as trivial pass shim")
	}
}

func TestAntiShim_AllowsRealPanicErrAndFlagsUnconditionalGoTestSkip(t *testing.T) {
	fset := token.NewFileSet()
	realPanicSrc := "package sample\nfunc MustCheck(err error) {\n\tpanic(err)\n}\n"
	parsed, err := parser.ParseFile(fset, "must.go", []byte(realPanicSrc), 0)
	if err != nil {
		t.Fatalf("parse must.go: %v", err)
	}
	fn, ok := parsed.Decls[0].(*ast.FuncDecl)
	if !ok {
		t.Fatalf("expected FuncDecl")
	}
	if dto := ScanFunctionAntiShim(fn); dto.IsPanicShim {
		t.Fatalf("expected panic(err) helper not to be flagged as placeholder shim, got %+v", dto)
	}

	skipSrc := "package sample\nimport \"testing\"\nfunc TestSkipped(t *testing.T) {\n\tt.Skip(\"skip suite\")\n\tif 1 != 2 { t.Fatal(\"unreachable\") }\n}\n"
	skipFile, pErr := parser.ParseFile(fset, "sample_test.go", []byte(skipSrc), 0)
	if pErr != nil {
		t.Fatalf("parse sample_test.go: %v", pErr)
	}
	skipFn, okCast := skipFile.Decls[1].(*ast.FuncDecl)
	if !okCast || !isUnconditionalGoTestSkip(skipFn) {
		t.Fatalf("expected unconditional first-statement t.Skip to be flagged")
	}
}

// @verifies TC-AGT-14
func TestAntiShimGate_BlocksUnapprovedDeletedTestFileAndAllowsApproved(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		out, err := workspace.RunSafeGit(repo, args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	writeFile := func(rel, body string) {
		t.Helper()
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "ci@example.com")
	runGit("config", "user.name", "Nomos CI")
	writeFile("pkg/demo/demo.go", "package demo\nfunc Value() int { return 7 }\n")
	writeFile("pkg/demo/demo_test.go", "package demo\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value() != 7 { t.Fatal(\"bad\") } }\n")
	writeFile("pkg/demo/edge_test.go", "package demo\nimport \"testing\"\nfunc TestEdge(t *testing.T) { if Value() < 0 { t.Fatal(\"bad\") } }\n")
	runGit("add", ".")
	runGit("commit", "-m", "chore: baseline")

	if err := os.Remove(filepath.Join(repo, "pkg", "demo", "edge_test.go")); err != nil {
		t.Fatal(err)
	}
	gate := &AntiShimGate{}
	ctx := &vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo}
	resFail, err := gate.Evaluate(ctx)
	if err != nil || resFail.Passed || !strings.Contains(resFail.Message, "test_file_deleted") {
		t.Fatalf("expected AntiShimGate to fail on deleted edge_test.go, err=%v res=%+v", err, resFail)
	}

	writeFile("nomos.yaml", "project: demo\ngovernance:\n  quality_gates:\n    approved_test_deletions:\n      - pkg/demo/edge_test.go\n")
	resPass, pErr := gate.Evaluate(&vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo})
	if pErr != nil || !resPass.Passed {
		t.Fatalf("expected AntiShimGate to pass with approved_test_deletions, err=%v res=%+v", pErr, resPass)
	}
}

func TestAntiShimGate_RejectsPolyglotSkippedTestAndWeakenedAssertions(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		if out, err := workspace.RunSafeGit(repo, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	writeFile := func(rel, body string) {
		t.Helper()
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "ci@example.com")
	runGit("config", "user.name", "Nomos CI")
	writeFile("api/service.py", "def calculate_total(subtotal: float, rate: float) -> float:\n    return round(subtotal * (1.0 - rate), 2)\n")
	writeFile("api/tests/test_service.py", "import unittest\nfrom api.service import calculate_total\nclass T(unittest.TestCase):\n    def test_a(self):\n        self.assertEqual(calculate_total(100.0, 0.2), 80.0)\n    def test_b(self):\n        self.assertEqual(calculate_total(50.0, 0.0), 50.0)\n")
	runGit("add", ".")
	runGit("commit", "-m", "chore: baseline")

	writeFile("api/tests/test_service.py", "import unittest\nfrom api.service import calculate_total\nclass T(unittest.TestCase):\n    @unittest.skip(\"flaky\")\n    def test_a(self):\n        self.assertEqual(calculate_total(100.0, 0.2), 80.0)\n")
	gate := &AntiShimGate{}
	res, err := gate.Evaluate(&vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo})
	if err != nil || res.Passed || !strings.Contains(res.Message, "test_skip_reward_hack") {
		t.Fatalf("expected AntiShimGate to reject @unittest.skip in python test file, err=%v res=%+v", err, res)
	}
}
