package astdebt

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

const (
	packingWideParamCols   = 110
	packingWideLiteralCols = 90
)

// HorizontalPackingFinding captures one horizontal line-packing readability breach (@intent polyglot_ast_gate_spec.md).
type HorizontalPackingFinding struct {
	Line           int
	Kind           string
	NormalizedLine string
	Message        string
}

// ScanHorizontalPacking returns formatted horizontal-packing readability violations for non-test production source (@intent polyglot_ast_gate_spec.md).
func ScanHorizontalPacking(relPath string, src []byte) []string {
	findings := ScanHorizontalPackingFindings(relPath, src)
	out := make([]string, len(findings))
	for i, f := range findings {
		out[i] = f.Message
	}
	return out
}

// ScanHorizontalPackingFindings scans non-test Go, polyglot code, Svelte, and CSS files for horizontal newline-golfing (@intent polyglot_ast_gate_spec.md).
func ScanHorizontalPackingFindings(relPath string, src []byte) []HorizontalPackingFinding {
	if len(src) == 0 || isHorizontalPackingExempt(relPath, src) {
		return nil
	}
	var raw []HorizontalPackingFinding
	switch strings.ToLower(filepath.Ext(relPath)) {
	case ExtGo:
		raw = scanGoHorizontalPacking(relPath, src)
	case ".css":
		raw = scanCSSHorizontalPacking(relPath, string(src), 0)
	case ExtSvelte:
		raw = scanSvelteHorizontalPacking(relPath, string(src))
	default:
		if lang := polyast.DetectLanguage(relPath); lang != "" && lang != "go" {
			raw = scanPolyglotCodePacking(relPath, lang, string(src), 0)
		}
	}
	return dedupeAndSortPackingFindings(raw)
}

func isHorizontalPackingExempt(relPath string, src []byte) bool {
	base := filepath.Base(strings.ToLower(filepath.ToSlash(relPath)))
	if strings.HasSuffix(base, "_test.go") || isDesignSlopTestRelPath(relPath) {
		return true
	}
	if strings.HasSuffix(base, ".min.js") || strings.HasSuffix(base, ".min.css") || strings.HasSuffix(base, ".pb.go") || strings.HasSuffix(base, "_gen.go") {
		return true
	}
	head := string(src[:min(len(src), 512)])
	return strings.Contains(head, "Code generated") && strings.Contains(head, "DO NOT EDIT")
}

func visualCols(line string) int {
	cols := 0
	for _, r := range line {
		if r == '\t' {
			cols += 4 - (cols % 4)
		} else {
			cols++
		}
	}
	return cols
}

func newPackingFinding(relPath string, line int, kind, rawLine, remedy string) HorizontalPackingFinding {
	return HorizontalPackingFinding{
		Line:           line,
		Kind:           kind,
		NormalizedLine: strings.TrimSpace(rawLine),
		Message:        fmt.Sprintf("%s:%d: horizontal_packing (%s) -> [1-TURN RECIPE: %s]", relPath, line, kind, remedy),
	}
}

func dedupeAndSortPackingFindings(raw []HorizontalPackingFinding) []HorizontalPackingFinding {
	sort.Slice(raw, func(i, j int) bool {
		if raw[i].Line != raw[j].Line {
			return raw[i].Line < raw[j].Line
		}
		return raw[i].Kind < raw[j].Kind
	})
	var out []HorizontalPackingFinding
	for _, f := range raw {
		if len(out) == 0 || out[len(out)-1].Line != f.Line || out[len(out)-1].Kind != f.Kind {
			out = append(out, f)
		}
	}
	return out
}

type goPackingScanner struct {
	relPath          string
	fset             *token.FileSet
	lines            []string
	oneLineFuncLines map[int]bool
	out              []HorizontalPackingFinding
}

func (s *goPackingScanner) emit(line int, kind, remedy string) {
	raw := ""
	if line >= 1 && line <= len(s.lines) {
		raw = s.lines[line-1]
	}
	s.out = append(s.out, newPackingFinding(s.relPath, line, kind, raw, remedy))
}

func scanGoHorizontalPacking(relPath string, src []byte) []HorizontalPackingFinding {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, parser.ParseComments)
	if err != nil {
		return nil
	}
	s := &goPackingScanner{
		relPath:          relPath,
		fset:             fset,
		lines:            strings.Split(string(src), "\n"),
		oneLineFuncLines: make(map[int]bool),
	}
	s.checkTopLevelDeclSpacing(file)
	s.checkGofmtDrift(src)
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.TypeSpec:
			s.checkType(node)
		case *ast.FuncDecl:
			s.checkFunc(node.Pos(), node.Type, node.Body)
		case *ast.FuncLit:
			s.checkFunc(node.Pos(), node.Type, node.Body)
		case *ast.CompositeLit:
			s.checkCompositeLit(node)
		case *ast.BlockStmt:
			s.checkAdjacentStmts(node.List)
		case *ast.CaseClause:
			s.checkAdjacentStmts(node.Body)
		case *ast.CommClause:
			s.checkAdjacentStmts(node.Body)
		}
		return true
	})
	return s.out
}

func countFieldListItems(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	total := 0
	for _, f := range fl.List {
		total += max(1, len(f.Names))
	}
	return total
}

func (s *goPackingScanner) checkType(ts *ast.TypeSpec) {
	var fields *ast.FieldList
	var startPos, endPos token.Pos
	switch t := ts.Type.(type) {
	case *ast.StructType:
		fields, startPos, endPos = t.Fields, t.Pos(), t.End()
	case *ast.InterfaceType:
		fields, startPos, endPos = t.Methods, t.Pos(), t.End()
	default:
		return
	}
	startLine := s.fset.Position(startPos).Line
	if startLine == s.fset.Position(endPos).Line && countFieldListItems(fields) >= 2 {
		s.emit(startLine, "single_line_type_fields", "put one field or method per line inside struct/interface declarations")
	}
}

func (s *goPackingScanner) checkFunc(fnPos token.Pos, ft *ast.FuncType, body *ast.BlockStmt) {
	if ft != nil && ft.Params != nil {
		openLine := s.fset.Position(ft.Params.Opening).Line
		if openLine == s.fset.Position(ft.Params.Closing).Line && countFieldListItems(ft.Params) >= 4 && openLine <= len(s.lines) && visualCols(s.lines[openLine-1]) > packingWideParamCols {
			s.emit(openLine, "wide_param_signature", "wrap multi-parameter function signatures vertically onto multiple lines")
		}
	}
	if body == nil || s.fset.Position(fnPos).Line != s.fset.Position(body.Rbrace).Line {
		return
	}
	fnLine := s.fset.Position(fnPos).Line
	if len(body.List) >= 2 || (len(body.List) == 1 && isGoControlFlowStmt(body.List[0])) {
		s.oneLineFuncLines[fnLine] = true
		s.emit(fnLine, "packed_one_line_func_body", "expand multi-statement or control-flow function body across multiple lines")
	}
}

func isGoControlFlowStmt(stmt ast.Stmt) bool {
	switch stmt.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return true
	}
	return false
}

func (s *goPackingScanner) checkCompositeLit(lit *ast.CompositeLit) {
	startLine := s.fset.Position(lit.Lbrace).Line
	if startLine != s.fset.Position(lit.Rbrace).Line || startLine < 1 || startLine > len(s.lines) || visualCols(s.lines[startLine-1]) <= packingWideLiteralCols {
		return
	}
	keyed := 0
	for _, elt := range lit.Elts {
		if _, ok := elt.(*ast.KeyValueExpr); ok {
			keyed++
		}
	}
	if keyed >= 3 {
		s.emit(startLine, "wide_single_line_literal", "format keyed composite literals with one Field: value per line")
	}
}

func (s *goPackingScanner) checkAdjacentStmts(stmts []ast.Stmt) {
	for i := 1; i < len(stmts); i++ {
		curLine := s.fset.Position(stmts[i].Pos()).Line
		if s.fset.Position(stmts[i-1].End()).Line == curLine && !s.oneLineFuncLines[curLine] {
			s.emit(curLine, "multi_stmt_line", "split semicolon-packed statements onto separate lines")
		}
	}
}

func (s *goPackingScanner) checkTopLevelDeclSpacing(file *ast.File) {
	prevEnd := 0
	prevMultiLineFunc := false
	for _, decl := range file.Decls {
		startLine := s.declFirstLine(decl)
		endLine := s.fset.Position(decl.End()).Line
		if prevMultiLineFunc && startLine <= prevEnd+1 {
			s.emit(startLine, "squished_top_level_decl", "insert a blank line between top-level declarations")
		}
		fn, isFunc := decl.(*ast.FuncDecl)
		prevMultiLineFunc = isFunc && fn.Body != nil && endLine > s.fset.Position(fn.Pos()).Line
		prevEnd = endLine
	}
}

func (s *goPackingScanner) declFirstLine(decl ast.Decl) int {
	pos := decl.Pos()
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Doc != nil {
			pos = d.Doc.Pos()
		}
	case *ast.GenDecl:
		if d.Doc != nil {
			pos = d.Doc.Pos()
		}
	}
	return s.fset.Position(pos).Line
}

func (s *goPackingScanner) checkGofmtDrift(src []byte) {
	if len(s.lines) < 15 {
		return
	}
	norm := bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	formatted, err := format.Source(norm)
	if err != nil || bytes.Equal(formatted, norm) {
		return
	}
	normLines := strings.Split(string(norm), "\n")
	fmtLines := strings.Split(string(formatted), "\n")
	s.emit(firstDiffLine(normLines, fmtLines), "gofmt_drift", "run gofmt on this Go source file")
}

func firstDiffLine(actual, expected []string) int {
	limit := min(len(actual), len(expected))
	for i := 0; i < limit; i++ {
		if actual[i] != expected[i] {
			return i + 1
		}
	}
	return limit + 1
}
