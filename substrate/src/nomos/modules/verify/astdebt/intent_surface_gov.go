package astdebt

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	requiredCobraFields    = []string{"Use", "Short", "Long", "Example"}
	intentDocTagRe         = regexp.MustCompile(`@intent:?\s+([^\s)]+(?:\s+#[A-Za-z0-9_.-]+)?)`)
	handshakeBannerFieldRe = regexp.MustCompile(`^  [A-Z][A-Za-z0-9 &_-]{2,22}\s*:\s*`)
	govRuleMarkers         = []string{"%s:%d", "(Law ", "[NOMOS ", "[Nomos "}
)

// ScanCobraAliasesInDir executes deterministic astdebt verification logic (@intent polyglot_ast_gate_spec.md).
func ScanCobraAliasesInDir(cliDir string) ([]string, error) {
	fset := token.NewFileSet()
	var aliases []string
	err := filepath.Walk(cliDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if node, pErr := parser.ParseFile(fset, path, nil, 0); pErr == nil {
			ast.Inspect(node, func(n ast.Node) bool {
				if kv, ok := n.(*ast.KeyValueExpr); ok {
					if key, isIdent := kv.Key.(*ast.Ident); isIdent && key.Name == "Aliases" {
						aliases = append(aliases, fmt.Sprintf("%v", kv.Value))
					}
				}
				return true
			})
		}
		return nil
	})
	return aliases, err
}

// ScanCobraSurfaceCompletenessInDir inspects CLI Go ASTs to ensure every static cobra.Command defines Use, Short, Long, and Example.
func ScanCobraSurfaceCompletenessInDir(cliDir string) ([]string, error) {
	fset := token.NewFileSet()
	var violations []string
	err := filepath.Walk(cliDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		node, pErr := parser.ParseFile(fset, path, nil, 0)
		if pErr != nil {
			return nil
		}
		rel, rErr := filepath.Rel(cliDir, path)
		if rErr != nil {
			rel = filepath.Base(path)
		}
		ast.Inspect(node, func(n ast.Node) bool {
			if comp, ok := n.(*ast.CompositeLit); ok && isCobraCommandType(comp.Type) {
				for _, missing := range ValidateCobraCommandCompositeLit(comp) {
					violations = append(violations, fmt.Sprintf("%s:%d (%s)", rel, fset.Position(comp.Pos()).Line, missing))
				}
			}
			return true
		})
		return nil
	})
	return violations, err
}

// isCobraCommandType reports whether expr refers to cobra.Command.
func isCobraCommandType(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkgIdent, ok := sel.X.(*ast.Ident)
	return ok && pkgIdent.Name == "cobra" && sel.Sel.Name == "Command"
}

// ValidateCobraCommandCompositeLit returns missing or empty contract fields on a cobra.Command literal.
func ValidateCobraCommandCompositeLit(comp *ast.CompositeLit) []string {
	if comp == nil {
		return nil
	}
	present := make(map[string]bool, len(comp.Elts))
	cmdUse := "<unnamed>"
	for _, elt := range comp.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if id, isIdent := kv.Value.(*ast.Ident); key.Name == "DisableFlagParsing" && isIdent && id.Name == "true" {
			return nil
		}
		if !isEmptyStringLiteral(kv.Value) {
			present[key.Name] = true
			if lit, isLit := kv.Value.(*ast.BasicLit); key.Name == "Use" && isLit {
				cmdUse = strings.Trim(lit.Value, "\"`")
			}
		}
	}
	var missing []string
	for _, req := range requiredCobraFields {
		if !present[req] {
			missing = append(missing, fmt.Sprintf("command %q missing non-empty %s", cmdUse, req))
		}
	}
	return missing
}

// isEmptyStringLiteral reports whether expr is nil or an empty/whitespace Go string literal.
func isEmptyStringLiteral(expr ast.Expr) bool {
	if expr == nil {
		return true
	}
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && strings.TrimSpace(strings.Trim(lit.Value, "\"`")) == ""
}

// ParseGoSurfaceFingerprintForPath parses Go AST CLI, YAML, and path-scoped governance tokens (@intent nomos_hermetic_worktree_spec.md #NormativeSurfaceDelta).
func ParseGoSurfaceFingerprintForPath(relPath string, src []byte) GoSurfaceFingerprint {
	fp := GoSurfaceFingerprint{CLITokens: make(map[string]bool), YAMLFields: make(map[string]bool), GovTokens: make(map[string]bool)}
	if len(src) == 0 {
		return fp
	}
	node, err := parser.ParseFile(token.NewFileSet(), "surface.go", src, parser.ParseComments)
	if err != nil || node == nil {
		return fp
	}
	pkgScope := resolveSurfacePkgScope(relPath, node.Name.Name)
	govPath := isGovernanceRuleSourcePath(relPath)
	for _, decl := range node.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			inspectGenDeclSurface(d, pkgScope, &fp)
		case *ast.FuncDecl:
			inspectExportedFuncDecl(d, pkgScope, fp.GovTokens)
		}
	}
	ast.Inspect(node, func(n ast.Node) bool {
		inspectSurfaceBodyNode(n, pkgScope, govPath, &fp)
		return true
	})
	return fp
}

// inspectSurfaceBodyNode collects Cobra commands, gate registrations, SQL DML, and governance rule tokens.
func inspectSurfaceBodyNode(n ast.Node, pkgScope string, govPath bool, fp *GoSurfaceFingerprint) {
	switch x := n.(type) {
	case *ast.CompositeLit:
		inspectCobraCommandLit(x, fp.CLITokens)
	case *ast.CallExpr:
		inspectSurfaceCallExpr(x, fp)
	case *ast.BasicLit:
		if val, ok := extractStringLiteral(x); ok {
			if pkgScope != "" {
				if sqlTok := extractSQLMutationToken(pkgScope, val); sqlTok != "" {
					fp.GovTokens[sqlTok] = true
				}
			}
			if govPath {
				if tok := extractGovRuleToken(pkgScope, val); tok != "" {
					fp.GovTokens[tok] = true
				}
			}
		}
	}
}

// resolveSurfacePkgScope qualifies package name with normalized directory path when present.
func resolveSurfacePkgScope(relPath, pkgName string) string {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return pkgName
	}
	normDir := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(filepath.FromSlash(trimmed))), "./")
	if normDir == "." || normDir == "" {
		return pkgName
	}
	return normDir + ":" + pkgName
}

// isGovernanceRuleSourcePath reports whether relPath belongs to verify/ or hookcmd/ governance roots.
func isGovernanceRuleSourcePath(relPath string) bool {
	norm := filepath.ToSlash(strings.TrimSpace(relPath))
	return norm != "" && !strings.HasSuffix(norm, "_test.go") &&
		(strings.HasPrefix(norm, "substrate/src/nomos/modules/verify/") || strings.HasPrefix(norm, "substrate/cli/hookcmd/"))
}

// inspectExportedFuncDecl records exported Go function/method tokens and @intent doc references.
func inspectExportedFuncDecl(fn *ast.FuncDecl, pkgScope string, govOut map[string]bool) {
	if fn == nil || fn.Name == nil || !fn.Name.IsExported() {
		return
	}
	declName := fn.Name.Name
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		if recv := unwrapIdentName(fn.Recv.List[0].Type); recv != "" {
			declName = recv + "." + declName
		}
	}
	govOut["export_fn:"+pkgScope+"."+declName] = true
	collectCommentGroupIntentRefs(fn.Doc, nil, pkgScope, declName, govOut)
}

// unwrapIdentName extracts the base type identifier from receiver pointer or generic expressions.
func unwrapIdentName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return unwrapIdentName(t.X)
	case *ast.IndexExpr:
		return unwrapIdentName(t.X)
	case *ast.IndexListExpr:
		return unwrapIdentName(t.X)
	default:
		return ""
	}
}

// collectCommentGroupIntentRefs extracts @intent references from declaration comment groups.
func collectCommentGroupIntentRefs(primary, secondary *ast.CommentGroup, pkgScope, declName string, govOut map[string]bool) {
	for _, group := range []*ast.CommentGroup{primary, secondary} {
		if group == nil {
			continue
		}
		for _, comment := range group.List {
			for _, match := range intentDocTagRe.FindAllStringSubmatch(comment.Text, -1) {
				if target := strings.TrimRight(strings.Join(strings.Fields(match[1]), " "), ".,)"); target != "" {
					govOut["intent_ref:"+pkgScope+"."+declName+"->"+target] = true
				}
			}
		}
	}
}

// extractGovRuleToken fingerprints governance rule format literals in verify/ and hookcmd/.
func extractGovRuleToken(pkgScope, literalVal string) string {
	matched := handshakeBannerFieldRe.MatchString(literalVal)
	for _, marker := range govRuleMarkers {
		matched = matched || strings.Contains(literalVal, marker)
	}
	if !matched {
		return ""
	}
	if normalized := strings.Join(strings.Fields(literalVal), " "); normalized != "" {
		return "gov_rule:" + pkgScope + ":" + normalized[:min(len(normalized), 48)]
	}
	return ""
}
