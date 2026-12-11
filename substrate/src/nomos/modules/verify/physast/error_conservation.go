package physast

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// ErrorConservationFinding describes causal error-context loss or an un-bulkheaded auxiliary leaf termination (#ErrorConservationFinding).
type ErrorConservationFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
	Kind     string `json:"kind"`
	Detail   string `json:"detail"`
}

const (
	kindErrorContextDrop = "error_context_drop"
	kindErrToBool        = "err_to_bool_collapse"
	kindLeafProcessExit  = "leaf_process_exit"
)

var (
	polyCatchHeaderRe   = regexp.MustCompile(`(?:\bcatch\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)\s*:[^)]*\)|\bcatch\s*\([^)]*\b\$?([A-Za-z_][A-Za-z0-9_]*)\s*\)|\bexcept\b[^\n:]*\bas\s+([A-Za-z_][A-Za-z0-9_]*)\s*:|\brescue\b[^\n]*=>\s*([A-Za-z_][A-Za-z0-9_]*))`)
	polyFreshThrowRe    = regexp.MustCompile(`\b(?:throw\s+new\s+[A-Za-z0-9_\\]+|throw\s+std::[A-Za-z0-9_]+|throw\s+[A-Z][A-Za-z0-9_]*|raise\s+[A-Za-z0-9_]+)\s*\([^)\n]*\)|\braise\s+["']`)
	polyReturnFalseRe   = regexp.MustCompile(`\breturn\s+(?:false|False)\b`)
	rustDropMapErrRe    = regexp.MustCompile(`\.map_err\s*\(\s*\|\s*_[A-Za-z0-9_]*\s*\|`)
	csStackResetThrowRe = regexp.MustCompile(`\bthrow\s+([A-Za-z_][A-Za-z0-9_]*)\s*;`)
)

var predicatePrefixes = []string{
	"is", "has", "can", "should", "matches", "match", "exists", "exist",
	"supports", "valid", "verify", "try", "check", "contains", "allow", "accept", "detect",
}

// ScanCorpusErrorConservation detects causal error-entropy loss and un-bulkheaded auxiliary leaf process exits across 12 languages (@intent polyglot_ast_gate_spec.md #ErrorConservationFinding).
func ScanCorpusErrorConservation(sources map[string][]byte, rules []config.ArchitectureBoundaryRule) []ErrorConservationFinding {
	if len(sources) == 0 {
		return nil
	}
	perFile := mapCodeSourcesParallel(sources, func(rel, lang string, data []byte) []ErrorConservationFinding {
		var fileOut []ErrorConservationFinding
		if lang == "go" {
			fileOut = append(fileOut, scanGoErrorConservation(rel, data)...)
		} else {
			fileOut = append(fileOut, scanPolyglotErrorConservation(rel, lang, data)...)
		}
		if isAuxiliaryOrBulkheadFile(rel, rules) {
			fileOut = append(fileOut, scanLeafProcessExits(rel, lang, data)...)
		}
		return fileOut
	})
	var out []ErrorConservationFinding
	for _, hits := range perFile {
		out = append(out, hits...)
	}
	sortErrorFindings(out)
	return out
}

// FormatErrorConservationFinding formats an ErrorConservationFinding for gate diagnostics.
func FormatErrorConservationFinding(f ErrorConservationFinding) string {
	return fmt.Sprintf("%s:%d: %s in %s (%s)", f.File, f.Line, f.Kind, f.Function, f.Detail)
}

func scanGoErrorConservation(rel string, data []byte) []ErrorConservationFinding {
	src, offset := data, 0
	if !strings.Contains(string(data), "package ") {
		src, offset = append([]byte("package p\n"), data...), 1
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, src, 0)
	if err != nil {
		return nil
	}
	var out []ErrorConservationFinding
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || isPredicateFuncName(fn.Name.Name) {
			continue
		}
		singleExportedBool := ast.IsExported(fn.Name.Name) && returnsSingleBool(fn)
		out = append(out, inspectGoFuncErrorBlocks(rel, fn, fset, offset, singleExportedBool)...)
	}
	return out
}

func inspectGoFuncErrorBlocks(rel string, fn *ast.FuncDecl, fset *token.FileSet, offset int, singleBool bool) []ErrorConservationFinding {
	var out []ErrorConservationFinding
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok || ifStmt.Body == nil {
			return true
		}
		errVar := extractNilCheckErrIdent(ifStmt.Cond)
		if errVar == "" {
			return true
		}
		if f, found := evaluateGoErrIfBlock(rel, fn.Name.Name, errVar, ifStmt.Body, fset, offset, singleBool); found {
			out = append(out, f)
		}
		return true
	})
	return out
}

func evaluateGoErrIfBlock(rel, fnName, errVar string, body *ast.BlockStmt, fset *token.FileSet, offset int, singleBool bool) (ErrorConservationFinding, bool) {
	if blockReferencesIdent(body, errVar) {
		return ErrorConservationFinding{}, false
	}
	for _, stmt := range body.List {
		ret, ok := stmt.(*ast.ReturnStmt)
		if !ok || len(ret.Results) == 0 {
			continue
		}
		lineNo := fset.Position(ret.Pos()).Line - offset
		if singleBool && len(ret.Results) == 1 && isBoolFalseExpr(ret.Results[0]) {
			return ErrorConservationFinding{
				File: rel, Line: lineNo, Function: fnName, Kind: kindErrToBool,
				Detail: "collapses " + errVar + " into bare false without preserving or logging cause",
			}, true
		}
		if isStaticErrorDropReturn(ret.Results) {
			return ErrorConservationFinding{
				File: rel, Line: lineNo, Function: fnName, Kind: kindErrorContextDrop,
				Detail: "returns static error discarding caught " + errVar + " (wrap with %w or %v)",
			}, true
		}
	}
	return ErrorConservationFinding{}, false
}

func extractNilCheckErrIdent(cond ast.Expr) string {
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.NEQ {
		return ""
	}
	if id, ok := bin.X.(*ast.Ident); ok && isNilIdent(bin.Y) && looksLikeErrIdent(id.Name) {
		return id.Name
	}
	if id, ok := bin.Y.(*ast.Ident); ok && isNilIdent(bin.X) && looksLikeErrIdent(id.Name) {
		return id.Name
	}
	return ""
}

func isNilIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "nil"
}

func looksLikeErrIdent(name string) bool {
	low := strings.ToLower(name)
	return low == "err" || strings.HasSuffix(low, "err")
}

func returnsSingleBool(fn *ast.FuncDecl) bool {
	if fn.Type.Results == nil || len(fn.Type.Results.List) != 1 || len(fn.Type.Results.List[0].Names) > 1 {
		return false
	}
	id, ok := fn.Type.Results.List[0].Type.(*ast.Ident)
	return ok && id.Name == "bool"
}

func isBoolFalseExpr(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "false"
}

func blockReferencesIdent(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
			return false
		}
		return !found
	})
	return found
}

func isStaticErrorDropReturn(results []ast.Expr) bool {
	for _, expr := range results {
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			continue
		}
		if (pkg.Name == "errors" && sel.Sel.Name == "New") || (pkg.Name == "fmt" && sel.Sel.Name == "Errorf" && len(call.Args) == 1) {
			return true
		}
	}
	return false
}

func scanPolyglotErrorConservation(rel, lang string, data []byte) []ErrorConservationFinding {
	funcs, err := polyast.ExtractFunctions(lang, rel, data)
	if err != nil || len(funcs) == 0 {
		return nil
	}
	lines := strings.Split(polyast.StripSourceForPhysics(lang, string(data)), "\n")
	var out []ErrorConservationFinding
	for _, fn := range funcs {
		if fn.Line < 1 || fn.LOC < 1 || fn.Line > len(lines) || isPredicateFuncName(fn.Name) {
			continue
		}
		endIdx := min(len(lines), fn.Line-1+fn.LOC)
		out = append(out, scanPolyglotFuncErrors(rel, lang, fn.Name, fn.Line, lines[fn.Line-1:endIdx])...)
	}
	return out
}

func scanPolyglotFuncErrors(rel, lang, fnName string, startLine int, body []string) []ErrorConservationFinding {
	var out []ErrorConservationFinding
	for i, raw := range body {
		trimmed := strings.TrimSpace(raw)
		if lang == "rust" && rustDropMapErrRe.MatchString(trimmed) {
			out = append(out, ErrorConservationFinding{
				File: rel, Line: startLine + i, Function: fnName, Kind: kindErrorContextDrop,
				Detail: "map_err(|_| ...) discards original error context",
			})
			continue
		}
		errVar := extractPolyCatchVar(trimmed)
		if errVar == "" {
			continue
		}
		window := strings.Join(body[i:min(len(body), i+5)], "\n")
		if f, ok := classifyPolyCatchWindow(rel, lang, fnName, startLine+i, errVar, window); ok {
			out = append(out, f)
		}
	}
	return out
}

func classifyPolyCatchWindow(rel, lang, fnName string, lineNo int, errVar, window string) (ErrorConservationFinding, bool) {
	if lang == "csharp" {
		if m := csStackResetThrowRe.FindStringSubmatch(window); len(m) == 2 && m[1] == errVar {
			return ErrorConservationFinding{
				File: rel, Line: lineNo, Function: fnName, Kind: kindErrorContextDrop,
				Detail: "throw " + errVar + "; resets stack trace (use bare throw;)",
			}, true
		}
	}
	afterHeader := stripCatchHeaderLine(window)
	if containsIdentToken(afterHeader, errVar) || strings.Contains(afterHeader, "from "+errVar) || strings.Contains(afterHeader, "from None") {
		return ErrorConservationFinding{}, false
	}
	if polyFreshThrowRe.MatchString(afterHeader) {
		return ErrorConservationFinding{
			File: rel, Line: lineNo, Function: fnName, Kind: kindErrorContextDrop,
			Detail: "rethrows static error without preserving caught cause " + errVar,
		}, true
	}
	if polyReturnFalseRe.MatchString(afterHeader) {
		return ErrorConservationFinding{
			File: rel, Line: lineNo, Function: fnName, Kind: kindErrToBool,
			Detail: "collapses caught " + errVar + " into bare false",
		}, true
	}
	return ErrorConservationFinding{}, false
}

func stripCatchHeaderLine(window string) string {
	if idx := strings.IndexByte(window, '{'); idx >= 0 && idx+1 < len(window) {
		return window[idx+1:]
	}
	if idx := strings.IndexByte(window, '\n'); idx >= 0 && idx+1 < len(window) {
		return window[idx+1:]
	}
	return ""
}

func extractPolyCatchVar(line string) string {
	m := polyCatchHeaderRe.FindStringSubmatch(line)
	for i := 1; i < len(m); i++ {
		if m[i] != "" {
			return m[i]
		}
	}
	return ""
}

func isPredicateFuncName(name string) bool {
	if strings.HasSuffix(name, "?") || strings.Contains(name, "If") {
		return true
	}
	low := strings.ToLower(strings.TrimLeft(name, "_"))
	for _, pfx := range predicatePrefixes {
		if strings.HasPrefix(low, pfx) {
			return true
		}
	}
	return false
}

func containsIdentToken(text, ident string) bool {
	if ident == "" {
		return false
	}
	for off := 0; off <= len(text)-len(ident); {
		idx := strings.Index(text[off:], ident)
		if idx < 0 {
			return false
		}
		s := off + idx
		e := s + len(ident)
		left := s == 0 || !isWordChar(text[s-1])
		right := e == len(text) || !isWordChar(text[e])
		if left && right {
			return true
		}
		off = s + 1
	}
	return false
}

func isWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func sortErrorFindings(findings []ErrorConservationFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Kind < findings[j].Kind
	})
}
