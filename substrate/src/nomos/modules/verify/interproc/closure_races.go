package interproc

import (
	"fmt"
	"go/ast"
	"go/token"
	"regexp"
	"strings"
)

var (
	polySpawnRe     = regexp.MustCompile(`\b(?:tokio::spawn|thread::spawn|threading\.Thread|CompletableFuture\.runAsync|Task\.Run|Thread\.new|std::thread)\b`)
	polySyncGuardRe = regexp.MustCompile(`\b(?:Mutex|RwLock|Lock|lock\s*\(|synchronized|atomic|Atomic|Interlocked|ConcurrentHashMap|ConcurrentDictionary)\b`)
	polyGlobalMutRe = regexp.MustCompile(`\bglobal\s+([A-Za-z_][A-Za-z0-9_]*)|\bstatic\s+mut\s+([A-Za-z_][A-Za-z0-9_]*)`)
)

// ScanClosureRaces executes Probe 57 (closure_race_safety): detects unsynchronized writes to
// outer scope variables or shared collections inside spawned concurrent closures across 12 languages.
func ScanClosureRaces(idx *CorpusIndex) []Finding {
	var findings []Finding
	for _, f := range idx.Files {
		if f.GoAST != nil {
			findings = append(findings, scanGoClosureRaces(f)...)
			continue
		}
		findings = append(findings, scanPolyglotClosureRaces(f)...)
	}
	return sortFindings(findings)
}

type goClosureWrite struct {
	target string
	line   int
	kind   string
	inLoop bool
	isRMW  bool
}

func scanGoClosureRaces(f *IndexedFile) []Finding {
	var out []Finding
	for _, fn := range f.Funcs {
		if fn.GoDecl == nil || fn.GoDecl.Body == nil {
			continue
		}
		out = append(out, scanGoFuncClosureRaces(f, fn)...)
	}
	return out
}

func scanGoFuncClosureRaces(f *IndexedFile, fn *FuncNode) []Finding {
	outerVars := collectGoDeclaredVars(fn.GoDecl)
	var writes []goClosureWrite
	writersPerVar := make(map[string]int)
	collectGoSpawnedWrites(f, fn.GoDecl.Body, outerVars, false, &writes, writersPerVar)
	var out []Finding
	for _, w := range writes {
		if !w.inLoop && w.kind != "map" && !w.isRMW && writersPerVar[w.target] < 2 {
			continue
		}
		out = append(out, Finding{
			File: f.Path, Line: w.line, Kind: "closure_capture_race", Symbol: fn.Name,
			Detail: fmt.Sprintf("spawned goroutine mutates captured outer %s %q without mutex or atomic synchronization", w.kind, w.target),
		})
	}
	return out
}

func collectGoSpawnedWrites(f *IndexedFile, node ast.Node, outerVars map[string]bool, inLoop bool, writes *[]goClosureWrite, writers map[string]int) {
	if node == nil {
		return
	}
	ast.Inspect(node, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if fs, ok := n.(*ast.ForStmt); ok && n != node {
			collectGoSpawnedWrites(f, fs.Body, outerVars, true, writes, writers)
			return false
		}
		if rs, ok := n.(*ast.RangeStmt); ok && n != node {
			collectGoSpawnedWrites(f, rs.Body, outerVars, true, writes, writers)
			return false
		}
		if lit := extractGoSpawnedFuncLit(n); lit != nil && lit.Body != nil {
			cw := inspectGoSpawnedClosureWrites(f, lit, outerVars, inLoop)
			*writes = append(*writes, cw...)
			for _, w := range cw {
				writers[w.target]++
			}
			return false
		}
		return true
	})
}

func extractGoSpawnedFuncLit(n ast.Node) *ast.FuncLit {
	if gs, ok := n.(*ast.GoStmt); ok && gs.Call != nil {
		if lit, isLit := gs.Call.Fun.(*ast.FuncLit); isLit {
			return lit
		}
	}
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Go" {
		return nil
	}
	if lit, isLit := call.Args[0].(*ast.FuncLit); isLit {
		return lit
	}
	return nil
}

func collectGoDeclaredVars(fd *ast.FuncDecl) map[string]bool {
	vars := make(map[string]bool)
	if fd.Type != nil && fd.Type.Params != nil {
		for _, field := range fd.Type.Params.List {
			for _, name := range field.Names {
				vars[name.Name] = true
			}
		}
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		recordGoLocalDecl(n, vars)
		return true
	})
	return vars
}

func recordGoLocalDecl(n ast.Node, vars map[string]bool) {
	if as, ok := n.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
		for _, lhs := range as.Lhs {
			if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
				vars[id.Name] = true
			}
		}
	}
	if vs, ok := n.(*ast.ValueSpec); ok {
		for _, id := range vs.Names {
			if id.Name != "_" {
				vars[id.Name] = true
			}
		}
	}
}

func inspectGoSpawnedClosureWrites(f *IndexedFile, lit *ast.FuncLit, outerVars map[string]bool, inLoop bool) []goClosureWrite {
	if goBlockHasSyncGuard(lit.Body) {
		return nil
	}
	locals := collectClosureLocals(lit)
	var out []goClosureWrite
	reported := make(map[string]bool)
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		w := detectGoUnsyncedMutation(f, n, outerVars, locals, inLoop)
		if w.target == "" || reported[w.target] {
			return true
		}
		reported[w.target] = true
		out = append(out, w)
		return true
	})
	return out
}

func goBlockHasSyncGuard(body *ast.BlockStmt) bool {
	guarded := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		cal := splitGoCallee(call.Fun)
		if cal.name == "Lock" || cal.name == "RLock" || strings.EqualFold(cal.qual, "atomic") {
			guarded = true
			return false
		}
		return true
	})
	return guarded
}

func collectClosureLocals(lit *ast.FuncLit) map[string]bool {
	locals := make(map[string]bool)
	if lit.Type != nil && lit.Type.Params != nil {
		for _, field := range lit.Type.Params.List {
			for _, id := range field.Names {
				locals[id.Name] = true
			}
		}
	}
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		recordGoLocalDecl(n, locals)
		return true
	})
	return locals
}

func detectGoUnsyncedMutation(f *IndexedFile, n ast.Node, outerVars, locals map[string]bool, inLoop bool) goClosureWrite {
	switch x := n.(type) {
	case *ast.AssignStmt:
		if x.Tok != token.DEFINE {
			return checkGoAssignMutation(f, x, outerVars, locals, inLoop)
		}
	case *ast.IncDecStmt:
		if id, ok := x.X.(*ast.Ident); ok && outerVars[id.Name] && !locals[id.Name] {
			return goClosureWrite{target: id.Name, line: f.GoFset.Position(x.Pos()).Line, kind: "variable", inLoop: inLoop, isRMW: true}
		}
	case *ast.CallExpr:
		return checkGoDeleteMutation(f, x, outerVars, locals, inLoop)
	}
	return goClosureWrite{}
}

func checkGoDeleteMutation(f *IndexedFile, x *ast.CallExpr, outerVars, locals map[string]bool, inLoop bool) goClosureWrite {
	id, ok := x.Fun.(*ast.Ident)
	if !ok || id.Name != "delete" || len(x.Args) == 0 {
		return goClosureWrite{}
	}
	if mID, ok := x.Args[0].(*ast.Ident); ok && outerVars[mID.Name] && !locals[mID.Name] {
		return goClosureWrite{target: mID.Name, line: f.GoFset.Position(x.Pos()).Line, kind: "map", inLoop: inLoop, isRMW: true}
	}
	return goClosureWrite{}
}

func checkGoAssignMutation(f *IndexedFile, as *ast.AssignStmt, outerVars, locals map[string]bool, inLoop bool) goClosureWrite {
	line := f.GoFset.Position(as.Pos()).Line
	isRMW := as.Tok != token.ASSIGN || isAppendSelfAssign(as)
	for _, lhs := range as.Lhs {
		if id, ok := lhs.(*ast.Ident); ok && outerVars[id.Name] && !locals[id.Name] {
			return goClosureWrite{target: id.Name, line: line, kind: "variable", inLoop: inLoop, isRMW: isRMW}
		}
		if idxExpr, ok := lhs.(*ast.IndexExpr); ok {
			if baseID, ok := idxExpr.X.(*ast.Ident); ok && outerVars[baseID.Name] && !locals[baseID.Name] && isLikelyMapKey(idxExpr.Index, locals) {
				return goClosureWrite{target: baseID.Name, line: line, kind: "map", inLoop: inLoop, isRMW: true}
			}
		}
	}
	return goClosureWrite{}
}

func isAppendSelfAssign(as *ast.AssignStmt) bool {
	for _, rhs := range as.Rhs {
		if call, ok := rhs.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "append" {
				return true
			}
		}
	}
	return false
}

func isLikelyMapKey(indexExpr ast.Expr, locals map[string]bool) bool {
	if lit, ok := indexExpr.(*ast.BasicLit); ok {
		return lit.Kind == token.STRING
	}
	if id, ok := indexExpr.(*ast.Ident); ok {
		if locals[id.Name] && isLoopIndexName(id.Name) {
			return false
		}
		return strings.Contains(strings.ToLower(id.Name), "key") || strings.Contains(strings.ToLower(id.Name), "name")
	}
	return false
}

func isLoopIndexName(name string) bool {
	switch name {
	case "i", "j", "k", "idx", "index", "pos", "slot":
		return true
	}
	return false
}

func scanPolyglotClosureRaces(f *IndexedFile) []Finding {
	var out []Finding
	for _, fn := range f.Funcs {
		body := strings.Join(f.Lines[fn.StartLine-1:fn.EndLine], "\n")
		if !polySpawnRe.MatchString(body) || polySyncGuardRe.MatchString(body) {
			continue
		}
		for i := fn.StartLine - 1; i < fn.EndLine && i < len(f.Lines); i++ {
			if m := polyGlobalMutRe.FindStringSubmatch(f.Lines[i]); len(m) > 2 {
				sym := firstNonEmpty(m[1], m[2])
				out = append(out, Finding{
					File: f.Path, Line: i + 1, Kind: "closure_capture_race", Symbol: fn.Name,
					Detail: fmt.Sprintf("concurrent spawn mutates unsynchronized shared/global binding %q", sym),
				})
				break
			}
		}
	}
	return out
}
