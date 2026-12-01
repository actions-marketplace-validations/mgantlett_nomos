package astdebt

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"hash/fnv"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// GoSurfaceFingerprint captures CLI command/flag, YAML struct tag, and governance token sets (#GoSurfaceFingerprint).
type GoSurfaceFingerprint struct {
	CLITokens  map[string]bool
	YAMLFields map[string]bool
	GovTokens  map[string]bool
}

var (
	cobraFlagVarMethods    = makeWordSet("StringVar StringVarP BoolVar BoolVarP IntVar IntVarP Int64Var Int64VarP UintVar UintVarP Float64Var Float64VarP DurationVar DurationVarP StringSliceVar StringArrayVar CountVar CountVarP")
	cobraDirectFlagMethods = makeWordSet("String StringP Bool BoolP Int IntP Duration StringSlice")
	cobraFlagSetAccessors  = makeWordSet("Flags PersistentFlags LocalFlags")
	sqlMutationPrefixRe    = regexp.MustCompile(`(?i)^\s*(CREATE\s+TABLE(?:\s+IF\s+NOT\s+EXISTS)?|ALTER\s+TABLE|DROP\s+TABLE(?:\s+IF\s+EXISTS)?|INSERT(?:\s+OR\s+[A-Z]+)?\s+INTO|UPDATE|DELETE\s+FROM)\s+` + "`?" + `([A-Za-z_][A-Za-z0-9_]*)`)
	webBlockCommentRe      = regexp.MustCompile(`(?s)/\*.*?\*/`)
	webLineCommentRe       = regexp.MustCompile(`(?m)//.*$`)
	webExportValRe         = regexp.MustCompile(`(?m)^\s*export\s+(?:(?:async\s+)?function|const|let|var|class|enum)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	webExportTypeRe        = regexp.MustCompile(`(?m)^\s*export\s+(?:interface|type)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
)

// ParseGoSurfaceFingerprint executes deterministic astdebt verification logic (@intent polyglot_ast_gate_spec.md).
func ParseGoSurfaceFingerprint(src []byte) GoSurfaceFingerprint {
	return ParseGoSurfaceFingerprintForPath("", src)
}

// inspectGenDeclSurface collects YAML/JSON struct tags, exported types, and governance constants.
func inspectGenDeclSurface(gd *ast.GenDecl, pkgScope string, fp *GoSurfaceFingerprint) {
	for _, spec := range gd.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			if st, ok := s.Type.(*ast.StructType); ok {
				collectStructTaggedFields("", s.Name.Name, st, "yaml", "", fp.YAMLFields)
				if pkgScope != "" && s.Name.IsExported() {
					collectStructTaggedFields(pkgScope, s.Name.Name, st, "json", "json_field:", fp.GovTokens)
				}
			}
			if pkgScope != "" && s.Name != nil && s.Name.IsExported() {
				fp.GovTokens["export_type:"+pkgScope+"."+s.Name.Name] = true
				collectCommentGroupIntentRefs(gd.Doc, s.Doc, pkgScope, s.Name.Name, fp.GovTokens)
			}
		case *ast.ValueSpec:
			if gd.Tok == token.CONST && pkgScope != "" {
				collectConstThresholdSpec(pkgScope, s, fp.GovTokens)
			} else {
				collectGovernanceValueSpec(s, fp.GovTokens)
			}
		}
	}
}

// collectStructTaggedFields records tagged Go struct fields under prefix+typeName.
func collectStructTaggedFields(pkgScope, typeName string, st *ast.StructType, tagKey, prefix string, out map[string]bool) {
	if st == nil || st.Fields == nil {
		return
	}
	scopedType := typeName
	if pkgScope != "" {
		scopedType = pkgScope + "." + typeName
	}
	for _, f := range st.Fields.List {
		if f.Tag == nil {
			continue
		}
		if rawTag, err := strconv.Unquote(f.Tag.Value); err == nil {
			if fieldName := strings.TrimSpace(strings.Split(reflect.StructTag(rawTag).Get(tagKey), ",")[0]); fieldName != "" && fieldName != "-" {
				out[prefix+scopedType+"."+fieldName] = true
			}
		}
	}
}

// collectConstThresholdSpec records exported Go consts and unexported non-string thresholds.
func collectConstThresholdSpec(pkgScope string, vs *ast.ValueSpec, out map[string]bool) {
	if vs == nil {
		return
	}
	for i, nameIdent := range vs.Names {
		if nameIdent == nil || nameIdent.Name == "_" {
			continue
		}
		valSig := "iota"
		if i < len(vs.Values) {
			if lit, isLit := vs.Values[i].(*ast.BasicLit); !nameIdent.IsExported() && isLit && lit.Kind == token.STRING {
				continue
			}
			valSig = formatConstExprCompact(vs.Values[i])
		}
		out["gov_const:"+pkgScope+"."+nameIdent.Name+"="+valSig] = true
	}
}

// formatConstExprCompact renders a deterministic single-line Go AST constant value signature.
func formatConstExprCompact(expr ast.Expr) string {
	var buf bytes.Buffer
	if err := format.Node(&buf, token.NewFileSet(), expr); err != nil {
		return "?"
	}
	compact := strings.Join(strings.Fields(buf.String()), "")
	return compact[:min(len(compact), 48)]
}

// extractSQLMutationToken fingerprints SQLite DDL/DML statements so unexported persistence mutations require INT twins.
func extractSQLMutationToken(pkgScope, literalVal string) string {
	m := sqlMutationPrefixRe.FindStringSubmatch(literalVal)
	if len(m) < 3 {
		return ""
	}
	verb := strings.Join(strings.Fields(strings.ToUpper(m[1])), "_")
	h := fnv.New32a()
	if _, err := h.Write([]byte(strings.Join(strings.Fields(strings.ToLower(literalVal)), " "))); err != nil {
		return ""
	}
	return fmt.Sprintf("sql_dml:%s:%s:%s:%08x", pkgScope, verb, strings.ToLower(m[2]), h.Sum32())
}

// collectGovernanceValueSpec extracts compiled commit schema regex literals from package var blocks.
func collectGovernanceValueSpec(vs *ast.ValueSpec, out map[string]bool) {
	for i, nameIdent := range vs.Names {
		if nameIdent.Name == "goldenSubjectSchema" && i < len(vs.Values) {
			if call, ok := vs.Values[i].(*ast.CallExpr); ok && len(call.Args) > 0 {
				if pat, ok := extractStringLiteral(call.Args[0]); ok && pat != "" {
					out["commit_schema:"+pat] = true
				}
			}
		}
	}
}

// inspectCobraCommandLit records primary CLI command names from cobra.Command composite literals.
func inspectCobraCommandLit(lit *ast.CompositeLit, cliOut map[string]bool) {
	if !isCobraCommandType(lit.Type) {
		return
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if keyIdent, isIdent := kv.Key.(*ast.Ident); isIdent && keyIdent.Name == "Use" {
			if useVal, okLit := extractStringLiteral(kv.Value); okLit {
				if fields := strings.Fields(useVal); len(fields) > 0 {
					cliOut["cmd:"+fields[0]] = true
				}
			}
		}
	}
}

// inspectSurfaceCallExpr records RegisterGate IDs and Cobra flag registrations.
func inspectSurfaceCallExpr(call *ast.CallExpr, fp *GoSurfaceFingerprint) {
	if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "RegisterGate" && len(call.Args) > 0 {
		if probeID, okLit := extractStringLiteral(call.Args[0]); okLit && probeID != "" {
			fp.GovTokens["gate:"+probeID] = true
			return
		}
	}
	if flagName := extractCobraFlagCall(call); flagName != "" {
		fp.CLITokens["--"+flagName] = true
	}
}

// extractCobraFlagCall extracts a CLI flag name from Cobra FlagSet registration calls.
func extractCobraFlagCall(call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return ""
	}
	if cobraFlagVarMethods[sel.Sel.Name] && len(call.Args) > 1 {
		if name, okLit := extractStringLiteral(call.Args[1]); okLit {
			return name
		}
		return ""
	}
	if cobraDirectFlagMethods[sel.Sel.Name] && isFlagSetChain(sel.X) && len(call.Args) > 0 {
		if name, okLit := extractStringLiteral(call.Args[0]); okLit {
			return name
		}
	}
	return ""
}

// isFlagSetChain reports whether expr invokes Flags(), PersistentFlags(), or LocalFlags().
func isFlagSetChain(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && cobraFlagSetAccessors[sel.Sel.Name]
}

// extractStringLiteral unquotes a Go string BasicLit.
func extractStringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	return val, err == nil
}

// MergeSymmetricDiff executes deterministic astdebt verification logic (@intent polyglot_ast_gate_spec.md).
func MergeSymmetricDiff(dst, base, curr map[string]bool) {
	for k := range curr {
		if !base[k] {
			dst["+"+k] = true
		}
	}
	for k := range base {
		if !curr[k] {
			dst["-"+k] = true
		}
	}
}

// IsNonTestWebSourcePath reports whether relPath is a non-test TypeScript, JavaScript, or Svelte source file (@intent nomos_hermetic_worktree_spec.md #NormativeSurfaceDelta).
func IsNonTestWebSourcePath(relPath string) bool {
	norm := strings.ToLower(filepath.ToSlash(strings.TrimSpace(relPath)))
	if norm == "" || workspace.HasIgnoredPathSegment(norm) || workspace.IsPolyglotTestPath(norm) || workspace.IsTypeDeclarationFile(norm) || strings.HasPrefix(norm, "dist/") || strings.HasPrefix(norm, "build/") {
		return false
	}
	ext := filepath.Ext(norm)
	return ext != ".tsx" && ext != ".jsx" && ext != ".cjs" && workspace.IsWebScriptOrSvelteExt(norm)
}

// ParseWebSurfaceFingerprintForPath extracts directory-scoped TS/JS exports and Svelte component tokens (@intent nomos_hermetic_worktree_spec.md #NormativeSurfaceDelta).
func ParseWebSurfaceFingerprintForPath(relPath string, src []byte) map[string]bool {
	out := make(map[string]bool)
	if len(src) == 0 || !IsNonTestWebSourcePath(relPath) {
		return out
	}
	norm := filepath.ToSlash(strings.TrimSpace(relPath))
	dirScope := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(filepath.FromSlash(norm))), "./")
	if dirScope == "" || dirScope == "." {
		dirScope = "root"
	}
	if strings.HasSuffix(strings.ToLower(norm), ".svelte") {
		if compName := strings.TrimSuffix(filepath.Base(norm), filepath.Ext(norm)); compName != "" {
			out["svelte_component:"+dirScope+":"+compName] = true
		}
	}
	clean := webLineCommentRe.ReplaceAllString(webBlockCommentRe.ReplaceAllString(string(src), ""), "")
	for _, m := range webExportValRe.FindAllStringSubmatch(clean, -1) {
		out["export_ts:"+dirScope+"."+m[1]] = true
	}
	for _, m := range webExportTypeRe.FindAllStringSubmatch(clean, -1) {
		out["export_type_ts:"+dirScope+"."+m[1]] = true
	}
	return out
}
