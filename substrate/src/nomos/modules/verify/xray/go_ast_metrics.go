// Package xray implements Go AST skip and anti-shim helpers for zero-init scanning.
package xray

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
)

var explicitCSharpStubRe = regexp.MustCompile(`=>\s*throw\s+new\s+NotImplementedException\b`)

func countExplicitPolyglotStubs(lang string, data []byte) int {
	switch lang {
	case "go":
		return countMatchingGoFuncs(data, func(fn *ast.FuncDecl) bool {
			dto := verify.ScanFunctionAntiShim(fn)
			return dto.IsPanicShim || dto.IsTrivialPassShim
		})
	case "python":
		return countPythonExplicitStubs(data)
	case "rust":
		return len(explicitRustStubRe.FindAll(data, -1))
	case "typescript", "javascript", "svelte":
		return len(explicitTSStubRe.FindAll(data, -1))
	case "csharp":
		return len(explicitCSharpStubRe.FindAll(data, -1))
	default:
		return 0
	}
}

func countSkippedTests(lang string, data []byte) int {
	if lang != "go" {
		return len(polyast.DetectSkippedTests(lang, data))
	}
	return countMatchingGoFuncs(data, isUnconditionalGoSkipFunc)
}

func countMatchingGoFuncs(data []byte, match func(*ast.FuncDecl) bool) int {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "scan.go", data, 0)
	if err != nil {
		return 0
	}
	count := 0
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Body != nil && match(fn) {
			count++
		}
	}
	return count
}

func isUnconditionalGoSkipFunc(fn *ast.FuncDecl) bool {
	if fn.Name == nil || !strings.HasPrefix(fn.Name.Name, "Test") || len(fn.Body.List) == 0 {
		return false
	}
	exprStmt, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := exprStmt.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, isSel := call.Fun.(*ast.SelectorExpr)
	if !isSel || sel.Sel == nil {
		return false
	}
	return sel.Sel.Name == "Skip" || sel.Sel.Name == "Skipf" || sel.Sel.Name == "SkipNow"
}

// ScanInstructionDrift audits agent instruction and skill files in rootDir and returns an XrayInstructionDrift summary (@intent polyglot_ast_gate_spec.md #XrayInstructionDrift).
func ScanInstructionDrift(rootDir string, _ []string, _ map[string]map[string]bool) *XrayInstructionDrift {
	sum := sensorsummary.ScanRepoInstructionDrift(rootDir)
	if sum == nil {
		return nil
	}
	items := make([]XrayDriftItem, 0, len(sum.Findings))
	for _, f := range sum.Findings {
		items = append(items, XrayDriftItem{
			File: f.File, Line: f.Line, Kind: f.Kind, Target: f.Target, Detail: f.Detail,
		})
	}
	return &XrayInstructionDrift{
		FilesChecked: sum.FilesChecked,
		DeadPaths:    sum.DeadPaths,
		DeadScripts:  sum.DeadScripts,
		DeadSymbols:  sum.DeadSymbols,
		TotalDrifted: sum.TotalDrifted,
		Items:        items,
	}
}

func buildThreeStepRamp(rep *XrayReport) []string {
	if rep == nil {
		return nil
	}
	step1 := fmt.Sprintf("1. Read-Only X-Ray (Done): %d/100 Grade %s across %d files (0 repo writes)", rep.HangoverScore, rep.Grade, rep.FilesScanned)
	if rep.Grade == "N/A" {
		step1 = fmt.Sprintf("1. Read-Only X-Ray (Done): Ungraded (%d%% language coverage across %d supported files; 0 repo writes)", rep.CoveragePct, rep.FilesScanned)
	}
	if rep.Initialized {
		return []string{
			step1,
			"2. Solo Tonight Guard (Active): nomos verify --all enforces protected tests, anti-shim AST checks, and baseline ratchets",
			"3. Scale by Blast Radius: nomos init --ci for PR mutation proofs or nomos init --worktrees for parallel agent isolation",
		}
	}
	return []string{
		step1,
		"2. Solo Tonight Guard (30s): nomos init (or --local) locks existing debt and blocks test edits, stubs, and stripped workarounds on feat/*",
		"3. Scale by Blast Radius: nomos init --ci for PR mutation proofs or nomos init --worktrees for parallel agent isolation",
	}
}

func intPtr(v int) *int {
	val := v
	return &val
}

func instructionDriftTotal(d *XrayInstructionDrift) int {
	if d == nil {
		return 0
	}
	return d.TotalDrifted
}

func isExampleOrTypingStubExempt(relSlash, lang string) bool {
	lower := strings.ToLower(relSlash)
	for _, seg := range strings.Split(lower, "/") {
		if seg == "_examples" || seg == "examples" {
			return true
		}
	}
	if lang == "python" {
		base := path.Base(lower)
		if base == "_types.py" || base == "types.py" {
			return true
		}
	}
	return false
}

func countPythonExplicitStubs(data []byte) int {
	lines := strings.Split(string(data), "\n")
	count := 0
	for i, line := range lines {
		if !explicitPyStubRe.MatchString(line) {
			continue
		}
		if isPythonAbstractOrPragmaStub(lines, i) {
			continue
		}
		count++
	}
	return count
}

func isPythonAbstractOrPragmaStub(lines []string, idx int) bool {
	end := min(len(lines), idx+4)
	for j := idx; j < end; j++ {
		if strings.Contains(strings.ToLower(lines[j]), "pragma: no cover") {
			return true
		}
		if j > idx && strings.Contains(lines[j], ")") {
			break
		}
	}
	start := max(0, idx-4)
	for j := idx - 1; j >= start; j-- {
		trimmed := strings.TrimSpace(lines[j])
		if strings.HasPrefix(trimmed, "@abstractmethod") || strings.HasPrefix(trimmed, "@abc.abstractmethod") || strings.HasPrefix(trimmed, "@overload") || strings.HasPrefix(trimmed, "@typing.overload") {
			return true
		}
	}
	return false
}
