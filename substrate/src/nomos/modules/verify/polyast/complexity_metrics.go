package polyast

import (
	"go/ast"
	"go/token"
	"regexp"
	"strings"
	"unicode"
)

const maxNPathCap = 1000000

type deepFuncMetrics struct {
	Cognitive      int
	MaxNesting     int
	NPath          int
	Exits          int
	TrivialWrapper bool
}

var (
	polyBranchRe      = regexp.MustCompile(`\b(?:if|elif|elsif|for|while|loop|switch|match|catch|except|rescue|case)\b`)
	polyElseRe        = regexp.MustCompile(`\belse\b`)
	polyLogicalOpRe   = regexp.MustCompile(`&&|\|\||\band\b|\bor\b`)
	polyExitRe        = regexp.MustCompile(`\b(?:return|throw|raise)\b|panic!\s*\(`)
	polySimpleCallRe  = regexp.MustCompile(`^(?:return\s+)?(?:await\s+)?[A-Za-z_][A-Za-z0-9_.]*\s*\(([^()]*)\)\s*;?$`)
	polyTransformOpRe = regexp.MustCompile(`[+\-*/%!=<>|&?^~]|=>|lambda\b`)
)

func computeGoDeepMetrics(fn *ast.FuncDecl, loc int) deepFuncMetrics {
	if fn == nil || fn.Body == nil {
		return deepFuncMetrics{NPath: 1}
	}
	cog, maxNest, exits := walkGoCognitiveAndExits(fn.Body.List, 0)
	npath := computeGoBlockNPath(fn.Body.List)
	trivial := isGoTrivialWrapper(fn, loc, cog, maxNest, npath)
	return deepFuncMetrics{
		Cognitive:      cog,
		MaxNesting:     maxNest,
		NPath:          npath,
		Exits:          exits,
		TrivialWrapper: trivial,
	}
}

func walkGoCognitiveAndExits(stmts []ast.Stmt, depth int) (int, int, int) {
	cog, maxNest, exits := 0, depth, 0
	for _, st := range stmts {
		c, m, e := walkGoStmtMetrics(st, depth)
		cog += c
		exits += e
		if m > maxNest {
			maxNest = m
		}
	}
	return cog, maxNest, exits
}

func walkGoStmtMetrics(st ast.Stmt, depth int) (int, int, int) {
	switch s := st.(type) {
	case *ast.IfStmt:
		return walkGoIfMetrics(s, depth)
	case *ast.ForStmt:
		c, m, e := walkGoCognitiveAndExits(s.Body.List, depth+1)
		return 1 + depth + countGoLogicalOps(s.Cond) + c, maxInt(depth+1, m), e
	case *ast.RangeStmt:
		c, m, e := walkGoCognitiveAndExits(s.Body.List, depth+1)
		return 1 + depth + c, maxInt(depth+1, m), e
	case *ast.SwitchStmt:
		return walkGoSwitchMetrics(s.Body, depth)
	case *ast.TypeSwitchStmt:
		return walkGoSwitchMetrics(s.Body, depth)
	case *ast.SelectStmt:
		return walkGoSwitchMetrics(s.Body, depth)
	case *ast.BlockStmt:
		return walkGoCognitiveAndExits(s.List, depth)
	case *ast.ReturnStmt:
		return 0, depth, 1
	case *ast.ExprStmt:
		if isGoPanicCall(s.X) {
			return 0, depth, 1
		}
		return 0, depth, 0
	default:
		return 0, depth, 0
	}
}

func walkGoIfMetrics(s *ast.IfStmt, depth int) (int, int, int) {
	cog := 1 + depth + countGoLogicalOps(s.Cond)
	c1, m1, e1 := walkGoCognitiveAndExits(s.Body.List, depth+1)
	cog += c1
	maxNest := maxInt(depth+1, m1)
	exits := e1
	if s.Else != nil {
		cog++
		c2, m2, e2 := walkGoStmtMetrics(s.Else, depth)
		cog += c2
		maxNest = maxInt(maxNest, m2)
		exits += e2
	}
	return cog, maxNest, exits
}

func walkGoSwitchMetrics(body *ast.BlockStmt, depth int) (int, int, int) {
	if body == nil {
		return 1 + depth, depth + 1, 0
	}
	cog, maxNest, exits := 1+depth, depth+1, 0
	for _, clause := range body.List {
		var list []ast.Stmt
		switch cc := clause.(type) {
		case *ast.CaseClause:
			list = cc.Body
		case *ast.CommClause:
			list = cc.Body
		}
		c, m, e := walkGoCognitiveAndExits(list, depth+1)
		cog += c
		maxNest = maxInt(maxNest, m)
		exits += e
	}
	return cog, maxNest, exits
}

func computeGoBlockNPath(stmts []ast.Stmt) int {
	total := 1
	for _, st := range stmts {
		total = mulCapped(total, computeGoStmtNPath(st))
	}
	return total
}

func computeGoStmtNPath(st ast.Stmt) int {
	switch s := st.(type) {
	case *ast.IfStmt:
		condBranches := countGoLogicalOps(s.Cond)
		thenPaths := computeGoBlockNPath(s.Body.List)
		elsePaths := 1
		if s.Else != nil {
			elsePaths = computeGoStmtNPath(s.Else)
		}
		return addCapped(addCapped(thenPaths, elsePaths), condBranches)
	case *ast.ForStmt:
		return addCapped(1, addCapped(computeGoBlockNPath(s.Body.List), countGoLogicalOps(s.Cond)))
	case *ast.RangeStmt:
		return addCapped(1, computeGoBlockNPath(s.Body.List))
	case *ast.SwitchStmt:
		return computeGoSwitchNPath(s.Body)
	case *ast.TypeSwitchStmt:
		return computeGoSwitchNPath(s.Body)
	case *ast.SelectStmt:
		return computeGoSwitchNPath(s.Body)
	case *ast.BlockStmt:
		return computeGoBlockNPath(s.List)
	default:
		return 1
	}
}

func computeGoSwitchNPath(body *ast.BlockStmt) int {
	if body == nil || len(body.List) == 0 {
		return 1
	}
	sum := 0
	for _, clause := range body.List {
		var list []ast.Stmt
		switch cc := clause.(type) {
		case *ast.CaseClause:
			list = cc.Body
		case *ast.CommClause:
			list = cc.Body
		}
		sum = addCapped(sum, computeGoBlockNPath(list))
	}
	if sum < 1 {
		return 1
	}
	return sum
}

func countGoLogicalOps(expr ast.Expr) int {
	if expr == nil {
		return 0
	}
	ops := 0
	ast.Inspect(expr, func(n ast.Node) bool {
		if bin, ok := n.(*ast.BinaryExpr); ok && (bin.Op == token.LAND || bin.Op == token.LOR) {
			ops++
		}
		return true
	})
	return ops
}

func isGoPanicCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	ident, ok := call.Fun.(*ast.Ident)
	return ok && ident.Name == "panic"
}

func isGoTrivialWrapper(fn *ast.FuncDecl, loc, cog, maxNest, npath int) bool {
	if fn.Name == nil || fn.Name.Name == "" || !unicode.IsLower(rune(fn.Name.Name[0])) {
		return false
	}
	if loc > 5 || cog > 0 || maxNest > 0 || npath > 1 || len(fn.Body.List) != 1 {
		return false
	}
	call := extractSingleGoCall(fn.Body.List[0])
	if call == nil {
		return false
	}
	return areSimpleGoCallArgs(call.Args)
}

func extractSingleGoCall(stmt ast.Stmt) *ast.CallExpr {
	switch st := stmt.(type) {
	case *ast.ReturnStmt:
		if len(st.Results) != 1 {
			return nil
		}
		call, _ := st.Results[0].(*ast.CallExpr)
		return call
	case *ast.ExprStmt:
		call, _ := st.X.(*ast.CallExpr)
		return call
	default:
		return nil
	}
}

func areSimpleGoCallArgs(args []ast.Expr) bool {
	for _, arg := range args {
		switch arg.(type) {
		case *ast.Ident, *ast.SelectorExpr, *ast.BasicLit:
		default:
			return false
		}
	}
	return true
}

func computePolyglotDeepMetrics(lang, name, header string, bodyLines []string, loc int) deepFuncMetrics {
	acc := deepFuncMetrics{NPath: 1}
	braceDepth, baseIndent := 0, -1
	isIndentLang := lang == "python" || lang == "ruby"

	for i, raw := range bodyLines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || (i == 0 && !isIndentLang) {
			braceDepth = advanceBraceDepth(isIndentLang, braceDepth, trimmed)
			continue
		}
		if isIndentLang && baseIndent < 0 {
			baseIndent = CountIndent(raw)
		}
		depth := computeLineNestDepth(isIndentLang, raw, trimmed, baseIndent, braceDepth)
		stepPolyglotLineMetrics(&acc, trimmed, depth)
		braceDepth = advanceBraceDepth(isIndentLang, braceDepth, trimmed)
	}
	acc.TrivialWrapper = isPolyglotTrivialWrapper(lang, name, header, bodyLines, loc, acc)
	return acc
}

func stepPolyglotLineMetrics(acc *deepFuncMetrics, trimmed string, depth int) {
	if polyExitRe.MatchString(trimmed) {
		acc.Exits++
	}
	branches := len(polyBranchRe.FindAllString(trimmed, -1))
	logOps := len(polyLogicalOpRe.FindAllString(trimmed, -1))
	if branches > 0 {
		acc.Cognitive += branches*(1+depth) + logOps
		acc.MaxNesting = maxInt(acc.MaxNesting, depth+1)
		acc.NPath = mulCapped(acc.NPath, 2+logOps)
	} else if polyElseRe.MatchString(trimmed) {
		acc.Cognitive++
	}
}

func advanceBraceDepth(isIndentLang bool, braceDepth int, trimmed string) int {
	if isIndentLang {
		return braceDepth
	}
	next := braceDepth + strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
	if next < 0 {
		return 0
	}
	return next
}

func computeLineNestDepth(isIndentLang bool, raw, trimmed string, baseIndent, braceDepth int) int {
	if isIndentLang {
		if baseIndent < 0 {
			return 0
		}
		delta := CountIndent(raw) - baseIndent
		if delta <= 0 {
			return 0
		}
		return delta / 4
	}
	d := braceDepth - 1
	if strings.HasPrefix(trimmed, "}") && d > 0 {
		d--
	}
	if d < 0 {
		return 0
	}
	return d
}

func isPolyglotTrivialWrapper(lang, name, header string, bodyLines []string, loc int, acc deepFuncMetrics) bool {
	if loc > 5 || acc.Cognitive > 0 || acc.MaxNesting > 0 || acc.NPath > 1 || isPolyglotExported(lang, name, header) {
		return false
	}
	stmts := extractPolyglotBodyStatements(lang, bodyLines)
	if len(stmts) != 1 {
		return false
	}
	match := polySimpleCallRe.FindStringSubmatch(stmts[0])
	if len(match) < 2 {
		return false
	}
	return !polyTransformOpRe.MatchString(match[1])
}

func isPolyglotExported(lang, name, header string) bool {
	h := " " + strings.TrimSpace(header) + " "
	switch lang {
	case "python", "ruby":
		return !strings.HasPrefix(name, "_")
	case langRust:
		return strings.Contains(h, " pub ") || strings.Contains(h, " pub(")
	case langTypeScript, "svelte":
		return strings.Contains(h, " export ") || strings.Contains(h, " public ")
	default:
		return strings.Contains(h, " public ") || strings.Contains(h, " protected ")
	}
}

func extractPolyglotBodyStatements(lang string, bodyLines []string) []string {
	start := 1
	if lang == "python" {
		start = 0
	}
	var stmts []string
	for i := start; i < len(bodyLines); i++ {
		t := strings.TrimSpace(bodyLines[i])
		if t == "" || t == "{" || t == "}" || t == "end" {
			continue
		}
		stmts = append(stmts, t)
	}
	return stmts
}

func mulCapped(a, b int) int {
	if a <= 0 {
		a = 1
	}
	if b <= 0 {
		b = 1
	}
	if a > maxNPathCap/b {
		return maxNPathCap
	}
	return a * b
}

func addCapped(a, b int) int {
	if a+b > maxNPathCap {
		return maxNPathCap
	}
	return a + b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
