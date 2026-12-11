package interproc

import (
	"go/ast"
	"go/token"
	"strings"
)

type goWalkCtx struct {
	file       *IndexedFile
	fn         *FuncNode
	inLoop     bool
	inFanOut   bool
	inPollLoop bool
}

func indexGoFileFuncs(f *IndexedFile, idx *CorpusIndex) {
	for _, decl := range f.GoAST.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil || fd.Name == nil {
			continue
		}
		hasRecv, recvType := extractGoRecvType(fd.Recv)
		fn := &FuncNode{
			ID:           f.Path + ":" + fd.Name.Name,
			Name:         fd.Name.Name,
			File:         f.Path,
			Lang:         "go",
			StartLine:    f.GoFset.Position(fd.Pos()).Line,
			EndLine:      f.GoFset.Position(fd.End()).Line,
			HasReceiver:  hasRecv,
			ReceiverType: recvType,
			GoDecl:       fd,
		}
		wctx := goWalkCtx{file: f, fn: fn}
		walkGoBlock(wctx, fd.Body, nil)
		registerFuncNode(fn, f, idx)
	}
}

func walkGoBlock(wctx goWalkCtx, body *ast.BlockStmt, held []string) {
	if body == nil {
		return
	}
	active := append([]string(nil), held...)
	for _, stmt := range body.List {
		active = walkGoStmt(wctx, stmt, active)
	}
}

func walkGoStmt(wctx goWalkCtx, stmt ast.Stmt, held []string) []string {
	switch s := stmt.(type) {
	case *ast.ExprStmt:
		return inspectGoExprEffects(wctx, s.X, held)
	case *ast.AssignStmt:
		return inspectGoExprList(wctx, s.Rhs, held)
	case *ast.ReturnStmt:
		return inspectGoExprList(wctx, s.Results, held)
	case *ast.GoStmt:
		fan := wctx
		fan.inFanOut = true
		inspectGoExprEffects(fan, s.Call, nil)
		return held
	case *ast.DeferStmt:
		if _, isUnlock := extractGoLockOp(s.Call); !isUnlock {
			inspectGoExprEffects(wctx, s.Call, held)
		}
		return held
	default:
		return walkGoControlStmt(wctx, stmt, held)
	}
}

func walkGoControlStmt(wctx goWalkCtx, stmt ast.Stmt, held []string) []string {
	switch s := stmt.(type) {
	case *ast.IfStmt:
		if s.Init != nil {
			held = walkGoStmt(wctx, s.Init, held)
		}
		inspectGoExprEffects(wctx, s.Cond, held)
		walkGoBlock(wctx, s.Body, held)
		if s.Else != nil {
			walkGoStmt(wctx, s.Else, held)
		}
	case *ast.ForStmt:
		walkGoLoopBlock(wctx, s.Pos(), s.End(), s.Body, held, isGoEventPumpFor(s))
	case *ast.RangeStmt:
		walkGoLoopBlock(wctx, s.Pos(), s.End(), s.Body, held, false)
	case *ast.BlockStmt:
		walkGoBlock(wctx, s, held)
	case *ast.SwitchStmt:
		walkGoBlock(wctx, s.Body, held)
	case *ast.TypeSwitchStmt:
		walkGoBlock(wctx, s.Body, held)
	case *ast.SelectStmt:
		walkGoBlock(wctx, s.Body, held)
	case *ast.CaseClause:
		return walkGoStmtSlice(wctx, s.Body, held)
	case *ast.CommClause:
		return walkGoStmtSlice(wctx, s.Body, held)
	}
	return held
}

func walkGoLoopBlock(wctx goWalkCtx, start, end token.Pos, body *ast.BlockStmt, held []string, isEventPump bool) {
	loopCtx := wctx
	loopCtx.inLoop = true
	loopCtx.inPollLoop = wctx.inPollLoop || isEventPump || isGoPollLoop(wctx.file, start, end)
	walkGoBlock(loopCtx, body, held)
}

func isGoEventPumpFor(s *ast.ForStmt) bool {
	if s == nil || s.Init != nil || s.Cond != nil || s.Post != nil {
		return false
	}
	return isGoEventPumpBody(s.Body)
}

func isGoEventPumpBody(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		if _, ok := n.(*ast.SelectStmt); ok {
			found = true
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			name := splitGoCallee(call.Fun).name
			if isBlockingStreamReaderName(name) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func isBlockingStreamReaderName(name string) bool {
	if name == "ReadMessage" || name == "Accept" || name == "ReadJSON" {
		return true
	}
	return strings.Contains(name, "WebSocket") || strings.Contains(name, "ReadFrame")
}

func walkGoStmtSlice(wctx goWalkCtx, stmts []ast.Stmt, held []string) []string {
	active := held
	for _, sub := range stmts {
		active = walkGoStmt(wctx, sub, active)
	}
	return active
}

func inspectGoExprList(wctx goWalkCtx, exprs []ast.Expr, held []string) []string {
	active := held
	for _, expr := range exprs {
		active = inspectGoExprEffects(wctx, expr, active)
	}
	return active
}

func isGoPollLoop(f *IndexedFile, startPos, endPos token.Pos) bool {
	sLine := f.GoFset.Position(startPos).Line
	eLine := f.GoFset.Position(endPos).Line
	if sLine < 1 || eLine > len(f.Lines) {
		return false
	}
	snippet := strings.ToLower(strings.Join(f.Lines[sLine-1:eLine], "\n"))
	return polyPollLoopRe.MatchString(snippet)
}

func inspectGoExprEffects(wctx goWalkCtx, expr ast.Expr, held []string) []string {
	if expr == nil {
		return held
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		held = recordGoCallEffect(wctx, call, held)
		return true
	})
	return held
}

type goCallee struct {
	qual       string
	name       string
	isSelector bool
}

func recordGoCallEffect(wctx goWalkCtx, call *ast.CallExpr, held []string) []string {
	line := wctx.file.GoFset.Position(call.Pos()).Line
	if lockName, isUnlock := extractGoLockOp(call); lockName != "" {
		return applyGoLockState(wctx.fn, line, lockName, isUnlock, held)
	}
	cal := splitGoCallee(call.Fun)
	if cal.name == "" {
		return held
	}
	if eff := classifyGoDirectEffect(wctx.file, wctx.fn, cal.qual, cal.name, len(call.Args)); eff != EffectNone {
		wctx.fn.DirectEffects |= eff
		return held
	}
	if !callSkipTokens[cal.name] {
		wctx.fn.Calls = append(wctx.fn.Calls, CallSite{
			Line: line, Callee: cal.name, Qualifier: cal.qual, IsSelector: cal.isSelector,
			InLoop: wctx.inLoop, InFanOut: wctx.inFanOut, InPollLoop: wctx.inPollLoop,
			HeldLocks: append([]string(nil), held...),
		})
	}
	return held
}

func applyGoLockState(fn *FuncNode, line int, lockName string, isUnlock bool, held []string) []string {
	if isUnlock {
		return removeLockName(held, lockName)
	}
	for _, h := range held {
		if h != lockName {
			fn.LockEdges = append(fn.LockEdges, LockEdge{Line: line, Held: h, Target: lockName})
		}
	}
	fn.DirectLocks = appendUniqueLock(fn.DirectLocks, lockName)
	return appendUniqueLock(held, lockName)
}

func extractGoLockOp(call *ast.CallExpr) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	m := sel.Sel.Name
	if m != "Lock" && m != "RLock" && m != "Unlock" && m != "RUnlock" {
		return "", false
	}
	return normalizeLockExpr(sel.X), m == "Unlock" || m == "RUnlock"
}

func extractGoRecvType(recv *ast.FieldList) (bool, string) {
	if recv == nil || len(recv.List) == 0 {
		return false, ""
	}
	expr := recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if idx, ok := expr.(*ast.IndexExpr); ok {
		expr = idx.X
	}
	if id, ok := expr.(*ast.Ident); ok {
		return true, id.Name
	}
	return true, ""
}

func normalizeLockExpr(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if e.Sel != nil {
			return e.Sel.Name
		}
	case *ast.CallExpr:
		return splitGoCallee(e.Fun).name
	}
	return ""
}

func splitGoCallee(fun ast.Expr) goCallee {
	if id, ok := fun.(*ast.Ident); ok {
		return goCallee{name: id.Name}
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		return goCallee{qual: normalizeLockExpr(sel.X), name: sel.Sel.Name, isSelector: true}
	}
	return goCallee{}
}

func classifyGoDirectEffect(f *IndexedFile, fn *FuncNode, qual, name string, argCount int) EffectMask {
	qLow := strings.ToLower(qual)
	if isGoSQLMethod(name) && qLow != "regexp" && argCount > 0 {
		return EffectSQL
	}
	if isGoNetMethod(name) && isGoHTTPQualifier(qLow) {
		if name == "Get" || name == "Head" || (name == "Do" && funcUsesGoHTTPGet(f, fn)) {
			return EffectNetIO | effectNetRead
		}
		return EffectNetIO
	}
	if isGoDiskMethod(name) && (qLow == "os" || qLow == "ioutil") {
		return EffectDiskIO
	}
	return EffectNone
}

func funcUsesGoHTTPGet(f *IndexedFile, fn *FuncNode) bool {
	if f == nil || fn == nil || fn.StartLine < 1 || fn.EndLine > len(f.RawLines) {
		return false
	}
	body := strings.Join(f.RawLines[fn.StartLine-1:fn.EndLine], "\n")
	return strings.Contains(body, "http.MethodGet") || strings.Contains(body, `"GET"`)
}

func isGoSQLMethod(name string) bool {
	switch name {
	case "Query", "QueryRow", "QueryContext", "QueryRowContext", "Exec", "ExecContext":
		return true
	}
	return false
}

func isGoNetMethod(name string) bool {
	switch name {
	case "Get", "Post", "PostForm", "Head", "Do":
		return true
	}
	return false
}

func isGoHTTPQualifier(qLow string) bool {
	return qLow == "http" || qLow == "hc" || strings.Contains(qLow, "client")
}

func isGoDiskMethod(name string) bool {
	switch name {
	case "ReadFile", "WriteFile", "Open", "OpenFile", "Create":
		return true
	}
	return false
}
