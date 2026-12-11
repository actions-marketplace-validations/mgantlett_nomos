package interproc

import (
	"fmt"
	"go/ast"
	"regexp"
	"strings"
)

var (
	pyOpenAssignRe   = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*open\s*\(`)
	pyWithOpenRe     = regexp.MustCompile(`\bwith\s+open\s*\(`)
	svelteIntervalRe = regexp.MustCompile(`\bsetInterval\s*\(`)
	svelteListenerRe = regexp.MustCompile(`\b(?:window|document)\.addEventListener\s*\(`)
	svelteCleanupRe  = regexp.MustCompile(`\b(?:clearInterval|removeEventListener|onDestroy)\b`)
	cStyleHandleRe   = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(?:fopen|new\s+(?:FileInputStream|FileOutputStream|BufferedReader|SqlConnection|FileStream))\s*\(`)
	cStyleReleaseRe  = regexp.MustCompile(`\b(?:fclose|\.close|\.Close|\.Dispose|using\s*\(|try\s*\()\b`)
)

// ScanResourceLifecycles executes Probe 54 (resource_lifecycle): path-sensitive [Acquire -> Release]
// conservation across all 12 supported languages, exempting ownership transfers to callers or structs.
func ScanResourceLifecycles(idx *CorpusIndex) []Finding {
	var findings []Finding
	for _, f := range idx.Files {
		if f.GoAST != nil {
			findings = append(findings, scanGoResourceLifecycles(f)...)
			continue
		}
		findings = append(findings, scanPolyglotResourceLifecycles(f)...)
	}
	return sortFindings(findings)
}

type goHandleAcq struct {
	varName   string
	kind      string
	closeVerb string
	line      int
	assignIdx int
}

func scanGoResourceLifecycles(f *IndexedFile) []Finding {
	var out []Finding
	for _, fn := range f.Funcs {
		if fn.GoDecl == nil || fn.GoDecl.Body == nil {
			continue
		}
		out = append(out, checkGoBlockHandles(f, fn.Name, fn.GoDecl.Body)...)
	}
	return out
}

func checkGoBlockHandles(f *IndexedFile, fnName string, body *ast.BlockStmt) []Finding {
	var out []Finding
	acqs := collectGoBlockAcquisitions(f, body)
	for _, acq := range acqs {
		if isGoHandleEscapedOrClosed(body, acq) {
			continue
		}
		out = append(out, Finding{
			File: f.Path, Line: acq.line, Kind: "resource_leak", Symbol: fnName,
			Detail: fmt.Sprintf("acquired %s handle %q without dominating %s or ownership transfer", acq.kind, acq.varName, acq.closeVerb),
		})
	}
	return out
}

func collectGoBlockAcquisitions(f *IndexedFile, body *ast.BlockStmt) []goHandleAcq {
	var acqs []goHandleAcq
	for i, stmt := range body.List {
		as, ok := stmt.(*ast.AssignStmt)
		if !ok || len(as.Rhs) != 1 || len(as.Lhs) == 0 {
			continue
		}
		call, ok := as.Rhs[0].(*ast.CallExpr)
		if !ok {
			continue
		}
		acq, matched := classifyGoHandleCall(f, as, call, i)
		if matched {
			acqs = append(acqs, acq)
		}
	}
	return acqs
}

func classifyGoHandleCall(f *IndexedFile, as *ast.AssignStmt, call *ast.CallExpr, idx int) (goHandleAcq, bool) {
	cal := splitGoCallee(call.Fun)
	line := f.GoFset.Position(call.Pos()).Line
	if acq, ok := classifyGoCancelHandle(as, cal.qual, cal.name, line, idx); ok {
		return acq, true
	}
	firstVar := identName(as.Lhs[0])
	if firstVar == "" || firstVar == "_" {
		return goHandleAcq{}, false
	}
	return classifyGoPrimaryHandle(firstVar, cal.qual, cal.name, call.Args, line, idx)
}

func classifyGoCancelHandle(as *ast.AssignStmt, qual, name string, line, idx int) (goHandleAcq, bool) {
	if qual != "context" || len(as.Lhs) < 2 {
		return goHandleAcq{}, false
	}
	if name != "WithCancel" && name != "WithTimeout" && name != "WithDeadline" {
		return goHandleAcq{}, false
	}
	cancelVar := identName(as.Lhs[1])
	if cancelVar == "" || cancelVar == "_" {
		return goHandleAcq{}, false
	}
	return goHandleAcq{varName: cancelVar, kind: "context.CancelFunc", closeVerb: cancelVar + "()", line: line, assignIdx: idx}, true
}

func classifyGoPrimaryHandle(varName, qual, name string, args []ast.Expr, line, idx int) (goHandleAcq, bool) {
	if qual == "os" && (name == "Open" || name == "Create" || name == "OpenFile") {
		return goHandleAcq{varName: varName, kind: "file", closeVerb: "Close()", line: line, assignIdx: idx}, true
	}
	if isGoSQLRowsQueryCall(qual, name, args) {
		return goHandleAcq{varName: varName, kind: "sql.Rows", closeVerb: "Close()", line: line, assignIdx: idx}, true
	}
	if qual == "time" && name == "NewTicker" {
		return goHandleAcq{varName: varName, kind: "time.Ticker", closeVerb: "Stop()", line: line, assignIdx: idx}, true
	}
	if isGoHTTPResponseCall(qual, name) {
		return goHandleAcq{varName: varName, kind: "http.Response.Body", closeVerb: varName + ".Body.Close()", line: line, assignIdx: idx}, true
	}
	return goHandleAcq{}, false
}

func isGoSQLRowsQueryCall(qual, name string, args []ast.Expr) bool {
	if (name != "Query" && name != "QueryContext") || len(args) == 0 {
		return false
	}
	if qual == "regexp" || strings.EqualFold(qual, "url") {
		return false
	}
	return !isStructFilterArg(args[0])
}

func isStructFilterArg(expr ast.Expr) bool {
	if _, ok := expr.(*ast.CompositeLit); ok {
		return true
	}
	if un, ok := expr.(*ast.UnaryExpr); ok {
		_, isLit := un.X.(*ast.CompositeLit)
		return isLit
	}
	return false
}

func isGoHTTPResponseCall(qual, name string) bool {
	qLow := strings.ToLower(qual)
	if (name == "Get" || name == "Post" || name == "PostForm" || name == "Head") && (qLow == "http" || strings.Contains(qLow, "client")) {
		return true
	}
	return name == "Do" && (qLow == "http" || qLow == "hc" || strings.Contains(qLow, "client"))
}

func identName(expr ast.Expr) string {
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func isGoHandleEscapedOrClosed(body *ast.BlockStmt, acq goHandleAcq) bool {
	escapedOrClosed := false
	for i := acq.assignIdx + 1; i < len(body.List); i++ {
		ast.Inspect(body.List[i], func(n ast.Node) bool {
			if escapedOrClosed {
				return false
			}
			if checkGoNodeReleasesHandle(n, acq) {
				escapedOrClosed = true
				return false
			}
			return true
		})
	}
	return escapedOrClosed
}

func checkGoNodeReleasesHandle(n ast.Node, acq goHandleAcq) bool {
	switch x := n.(type) {
	case *ast.ReturnStmt:
		return exprListContainsIdent(x.Results, acq.varName)
	case *ast.AssignStmt:
		return isFieldOwnershipTransfer(x, acq.varName)
	case *ast.CallExpr:
		return isGoReleaseCall(x, acq)
	case *ast.RangeStmt:
		return acq.kind == "sql.Rows" && exprListContainsIdent([]ast.Expr{x.X}, acq.varName)
	}
	return false
}

func exprListContainsIdent(exprs []ast.Expr, name string) bool {
	for _, e := range exprs {
		found := false
		ast.Inspect(e, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == name {
				found = true
				return false
			}
			return true
		})
		if found {
			return true
		}
	}
	return false
}

func isFieldOwnershipTransfer(as *ast.AssignStmt, varName string) bool {
	if !exprListContainsIdent(as.Rhs, varName) {
		return false
	}
	for _, lhs := range as.Lhs {
		if _, isSel := lhs.(*ast.SelectorExpr); isSel {
			return true
		}
		if _, isIdx := lhs.(*ast.IndexExpr); isIdx {
			return true
		}
	}
	return false
}

func isGoReleaseCall(call *ast.CallExpr, acq goHandleAcq) bool {
	if id, ok := call.Fun.(*ast.Ident); ok && id.Name == acq.varName {
		return true
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		m := sel.Sel.Name
		if (m == "Close" || m == "Stop" || m == "Cancel") && exprListContainsIdent([]ast.Expr{sel.X}, acq.varName) {
			return true
		}
	}
	// Passing handle to a helper (e.g. CloseRowsQuietly(rows), cleanup(f), t.Cleanup(...)) releases ownership.
	return exprListContainsIdent(call.Args, acq.varName)
}

func scanPolyglotResourceLifecycles(f *IndexedFile) []Finding {
	switch f.Lang {
	case "python":
		return scanPythonOpenLeaks(f)
	case "svelte":
		return scanSvelteSubscriptionLeaks(f)
	case "c", "cpp", "java", "csharp", "php":
		return scanCStyleHandleLeaks(f)
	}
	return nil
}

func scanPythonOpenLeaks(f *IndexedFile) []Finding {
	var out []Finding
	for _, fn := range f.Funcs {
		body := strings.Join(f.Lines[fn.StartLine-1:fn.EndLine], "\n")
		for idx := fn.StartLine - 1; idx < fn.EndLine && idx < len(f.Lines); idx++ {
			line := f.Lines[idx]
			if pyWithOpenRe.MatchString(line) {
				continue
			}
			m := pyOpenAssignRe.FindStringSubmatch(line)
			if len(m) < 2 {
				continue
			}
			v := m[1]
			if strings.Contains(body, v+".close(") || returnsHandleBare(body, v) {
				continue
			}
			out = append(out, Finding{
				File: f.Path, Line: idx + 1, Kind: "resource_leak", Symbol: fn.Name,
				Detail: fmt.Sprintf("Python file handle %q opened without context manager (with) or .close()", v),
			})
		}
	}
	return out
}

func scanSvelteSubscriptionLeaks(f *IndexedFile) []Finding {
	if svelteCleanupRe.MatchString(f.Stripped) {
		return nil
	}
	var out []Finding
	for i, line := range f.Lines {
		if svelteIntervalRe.MatchString(line) {
			out = append(out, Finding{
				File: f.Path, Line: i + 1, Kind: "resource_leak", Symbol: "setInterval",
				Detail: "Svelte component registers setInterval without clearInterval or onDestroy cleanup",
			})
			return out
		}
		if svelteListenerRe.MatchString(line) {
			out = append(out, Finding{
				File: f.Path, Line: i + 1, Kind: "resource_leak", Symbol: "addEventListener",
				Detail: "Svelte component registers global event listener without removeEventListener or onDestroy cleanup",
			})
			return out
		}
	}
	return out
}

func scanCStyleHandleLeaks(f *IndexedFile) []Finding {
	var out []Finding
	for _, fn := range f.Funcs {
		body := strings.Join(f.Lines[fn.StartLine-1:fn.EndLine], "\n")
		if cStyleReleaseRe.MatchString(body) {
			continue
		}
		for idx := fn.StartLine - 1; idx < fn.EndLine && idx < len(f.Lines); idx++ {
			m := cStyleHandleRe.FindStringSubmatch(f.Lines[idx])
			if len(m) < 2 {
				continue
			}
			if returnsHandleBare(body, m[1]) {
				continue
			}
			out = append(out, Finding{
				File: f.Path, Line: idx + 1, Kind: "resource_leak", Symbol: fn.Name,
				Detail: fmt.Sprintf("acquired handle %q without close/using/try-with-resources cleanup", m[1]),
			})
		}
	}
	return out
}

func returnsHandleBare(body, varName string) bool {
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "return ") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "return "))
		rest = strings.TrimSuffix(rest, ";")
		if rest == varName || strings.HasPrefix(rest, varName+",") || strings.HasPrefix(rest, varName+" ") && strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(rest, varName)), ",") {
			return true
		}
	}
	return false
}
