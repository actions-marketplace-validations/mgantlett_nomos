package interproc

import (
	"fmt"
	"go/ast"
	"go/token"
	"regexp"
	"strings"
)

var (
	polySpawnRe    = regexp.MustCompile(`\b(?:tokio::spawn|thread::spawn|threading\.Thread|CompletableFuture\.runAsync|Task\.Run|Thread\.new|std::thread)\b`)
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

func scanGoClosureRaces(f *IndexedFile) []Finding {
	var out []Finding
	for _, fn := range f.Funcs {
		if fn.GoDecl == nil || fn.GoDecl.Body == nil {
			continue
		}
		outerVars := collectGoDeclaredVars(fn.GoDecl)
		ast.Inspect(fn.GoDecl.Body, func(n ast.Node) bool {
			lit := extractGoSpawnedFuncLit(n)
			if lit == nil || lit.Body == nil {
				return true
			}
			out = append(out, checkGoSpawnedClosure(f, fn.Name, lit, outerVars)...)
			return false
		})
	}
	return out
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

func checkGoSpawnedClosure(f *IndexedFile, fnName string, lit *ast.FuncLit, outerVars map[string]bool) []Finding {
	if goBlockHasSyncGuard(lit.Body) {
		return nil
	}
	locals := collectClosureLocals(lit)
	var out []Finding
	reported := make(map[string]bool)
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		target, line, kind := detectGoUnsyncedMutation(f, n, outerVars, locals)
		if target == "" || reported[target] {
			return true
		}
		reported[target] = true
		out = append(out, Finding{
			File: f.Path, Line: line, Kind: "closure_capture_race", Symbol: fnName,
			Detail: fmt.Sprintf("spawned goroutine mutates captured outer %s %q without mutex or atomic synchronization", kind, target),
		})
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

func detectGoUnsyncedMutation(f *IndexedFile, n ast.Node, outerVars, locals map[string]bool) (string, int, string) {
	switch x := n.(type) {
	case *ast.AssignStmt:
		if x.Tok == token.DEFINE {
			return "", 0, ""
		}
		return checkGoAssignMutation(f, x, outerVars, locals)
	case *ast.IncDecStmt:
		if id, ok := x.X.(*ast.Ident); ok && outerVars[id.Name] && !locals[id.Name] {
			return id.Name, f.GoFset.Position(x.Pos()).Line, "variable"
		}
	case *ast.CallExpr:
		if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "delete" && len(x.Args) > 0 {
			if mID, ok := x.Args[0].(*ast.Ident); ok && outerVars[mID.Name] && !locals[mID.Name] {
				return mID.Name, f.GoFset.Position(x.Pos()).Line, "map"
			}
		}
	}
	return "", 0, ""
}

func checkGoAssignMutation(f *IndexedFile, as *ast.AssignStmt, outerVars, locals map[string]bool) (string, int, string) {
	line := f.GoFset.Position(as.Pos()).Line
	for _, lhs := range as.Lhs {
		if id, ok := lhs.(*ast.Ident); ok && outerVars[id.Name] && !locals[id.Name] {
			return id.Name, line, "variable"
		}
		// Flag map writes outerMap[k] = v only when key is non-integer-index heuristic (string/struct key);
		// skip pre-allocated disjoint slice writes out[idx] = v where idx is a local/param.
		if idxExpr, ok := lhs.(*ast.IndexExpr); ok {
			if baseID, ok := idxExpr.X.(*ast.Ident); ok && outerVars[baseID.Name] && !locals[baseID.Name] {
				if isLikelyMapKey(idxExpr.Index, locals) {
					return baseID.Name, line, "map"
				}
			}
		}
	}
	return "", 0, ""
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
