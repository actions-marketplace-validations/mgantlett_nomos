// Shared TypeScript, Go, and Python consumer type declaration and field-access extractors.
// @intent polyglot_ast_gate_spec.md
package presets

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type consumerTypeDecl struct {
	TypeName string
	Fields   []string
	Line     int
}

type consumerFieldAccess struct {
	TypeName  string
	FieldName string
	Line      int
}

type dtoFieldSet struct {
	Fields   map[string]bool
	Required map[string]bool
}

var (
	tsInterfaceDeclRe = regexp.MustCompile(`(?m)^[ \t]*(?:export\s+)?(?:interface|type)\s+([A-Z][A-Za-z0-9_]*)\s*(?:=\s*)?\{`)
	tsPropLineRe      = regexp.MustCompile(`^\s*(?:readonly\s+)?["']?([A-Za-z_][A-Za-z0-9_]*)["']?\s*\??\s*:`)
	tsTypedVarRe      = regexp.MustCompile(`\b(?:const|let|var)?\s*([a-zA-Z_][A-Za-z0-9_]*)\s*:\s*([A-Z][A-Za-z0-9_]*)`)
	tsAsCastRe        = regexp.MustCompile(`\b([a-zA-Z_][A-Za-z0-9_]*)\s*=\s*[^;\n]+\bas\s+([A-Z][A-Za-z0-9_]*)`)
	pyTypedVarRe      = regexp.MustCompile(`\b([a-zA-Z_][A-Za-z0-9_]*)\s*:\s*([A-Z][A-Za-z0-9_]*)`)
	pyClassHeaderRe   = regexp.MustCompile(`(?m)^class\s+([A-Z][A-Za-z0-9_]*)\s*(?:\(([^)]*)\))?\s*:`)
	pyAttrDeclRe      = regexp.MustCompile(`^\s+([a-zA-Z_][A-Za-z0-9_]*)\s*:\s*([^=#\n]+)(?:=\s*(.+))?$`)
	propAccessRe      = regexp.MustCompile(`\b([a-zA-Z_][A-Za-z0-9_]*)\.([a-zA-Z_][A-Za-z0-9_]*)\b`)
	pyKwargCallRe     = regexp.MustCompile(`\b([A-Z][A-Za-z0-9_]*)\s*\(([^)\n]+)\)`)
	pyKwargItemRe     = regexp.MustCompile(`\b([a-zA-Z_][A-Za-z0-9_]*)\s*=`)
)

func extractConsumerTypeDecls(file loadedFile) []consumerTypeDecl {
	ext := strings.ToLower(filepath.Ext(file.RelPath))
	switch ext {
	case extTS, extTSX, extJS, extJSX:
		return extractTSTypeDecls(file.Content)
	case extPy:
		return extractPythonClassDecls(file.Content)
	case extGo:
		return extractGoStructDecls(file.Content)
	default:
		return nil
	}
}

func extractTSTypeDecls(content string) []consumerTypeDecl {
	matches := tsInterfaceDeclRe.FindAllStringSubmatchIndex(content, -1)
	var out []consumerTypeDecl
	for _, idx := range matches {
		typeName := content[idx[2]:idx[3]]
		openBrace := idx[1] - 1
		body := extractBalancedBlock(content, openBrace, '{', '}')
		if body == "" {
			continue
		}
		lineNum := 1 + strings.Count(content[:idx[0]], "\n")
		fields := parseTSInterfaceFields(body)
		if len(fields) > 0 {
			out = append(out, consumerTypeDecl{
				TypeName: typeName,
				Fields:   fields,
				Line:     lineNum,
			})
		}
	}
	return out
}

func extractBalancedBlock(src string, openPos int, openCh, closeCh byte) string {
	if openPos < 0 || openPos >= len(src) || src[openPos] != openCh {
		return ""
	}
	depth := 0
	for i := openPos; i < len(src); i++ {
		switch src[i] {
		case openCh:
			depth++
		case closeCh:
			depth--
			if depth == 0 {
				return src[openPos+1 : i]
			}
		}
	}
	return ""
}

func parseTSInterfaceFields(body string) []string {
	var fields []string
	depth := 0
	for _, rawLine := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if depth == 0 {
			if m := tsPropLineRe.FindStringSubmatch(rawLine); len(m) == 2 && !strings.HasPrefix(trimmed, "return ") {
				fields = append(fields, m[1])
			}
		}
		depth += strings.Count(rawLine, "{") - strings.Count(rawLine, "}")
	}
	return fields
}

func extractPythonClassDecls(content string) []consumerTypeDecl {
	lines := strings.Split(content, "\n")
	var out []consumerTypeDecl
	for i, line := range lines {
		m := pyClassHeaderRe.FindStringSubmatch(line)
		if len(m) < 2 {
			continue
		}
		fields := collectPythonClassFields(lines, i+1)
		if len(fields) > 0 {
			out = append(out, consumerTypeDecl{
				TypeName: m[1],
				Fields:   fields,
				Line:     i + 1,
			})
		}
	}
	return out
}

func collectPythonClassFields(lines []string, start int) []string {
	var fields []string
	for j := start; j < len(lines); j++ {
		raw := lines[j]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
			break
		}
		if strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "@") {
			continue
		}
		if am := pyAttrDeclRe.FindStringSubmatch(raw); len(am) >= 3 && !strings.HasPrefix(am[1], "_") {
			fields = append(fields, am[1])
		}
	}
	return fields
}

func extractGoStructDecls(content string) []consumerTypeDecl {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "consumer.go", content, 0)
	if err != nil {
		return nil
	}
	var out []consumerTypeDecl
	ast.Inspect(node, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		fields := extractGoStructJSONKeys(st)
		if len(fields) > 0 {
			out = append(out, consumerTypeDecl{
				TypeName: ts.Name.Name,
				Fields:   fields,
				Line:     fset.Position(ts.Pos()).Line,
			})
		}
		return true
	})
	return out
}

func extractGoStructJSONKeys(st *ast.StructType) []string {
	var fields []string
	for _, f := range st.Fields.List {
		if len(f.Names) == 0 || !f.Names[0].IsExported() {
			continue
		}
		key := parseGoStructJSONKey(f)
		if key != "" && key != "-" {
			fields = append(fields, key)
		}
	}
	return fields
}

func extractStructTagValue(f *ast.Field, key string) (string, bool) {
	if f.Tag == nil {
		return "", false
	}
	tag := strings.Trim(f.Tag.Value, "`")
	prefix := key + `:"`
	idx := strings.Index(tag, prefix)
	if idx < 0 {
		return "", false
	}
	rest := tag[idx+len(prefix):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

func parseGoStructJSONKey(f *ast.Field) string {
	raw, ok := extractStructTagValue(f, "json")
	if !ok {
		return f.Names[0].Name
	}
	name := strings.TrimSpace(strings.Split(raw, ",")[0])
	if name == "" {
		return f.Names[0].Name
	}
	return name
}

func extractTypedFieldAccesses(file loadedFile, knownTypes map[string]dtoFieldSet) []consumerFieldAccess {
	ext := strings.ToLower(filepath.Ext(file.RelPath))
	varTypes := make(map[string]string)
	collectTypedVars(file.Content, ext, knownTypes, varTypes)
	var out []consumerFieldAccess
	lines := strings.Split(file.Content, "\n")
	for i, line := range lines {
		out = append(out, extractLineFieldAccesses(line, i+1, varTypes)...)
		if ext == extPy {
			out = append(out, extractPythonKwargAccesses(line, i+1, knownTypes)...)
		}
	}
	return out
}

func collectTypedVars(content, ext string, knownTypes map[string]dtoFieldSet, varTypes map[string]string) {
	var patterns []*regexp.Regexp
	switch ext {
	case extTS, extTSX, extJS, extJSX:
		patterns = []*regexp.Regexp{tsTypedVarRe, tsAsCastRe}
	case extPy:
		patterns = []*regexp.Regexp{pyTypedVarRe}
	}
	for _, pat := range patterns {
		for _, m := range pat.FindAllStringSubmatch(content, -1) {
			if _, ok := knownTypes[m[2]]; ok {
				varTypes[m[1]] = m[2]
			}
		}
	}
}

func extractLineFieldAccesses(line string, lineNum int, varTypes map[string]string) []consumerFieldAccess {
	var out []consumerFieldAccess
	for _, m := range propAccessRe.FindAllStringSubmatch(line, -1) {
		typeName, ok := varTypes[m[1]]
		if !ok || isBuiltinMethodName(m[2]) {
			continue
		}
		out = append(out, consumerFieldAccess{
			TypeName:  typeName,
			FieldName: m[2],
			Line:      lineNum,
		})
	}
	return out
}

func extractPythonKwargAccesses(line string, lineNum int, knownTypes map[string]dtoFieldSet) []consumerFieldAccess {
	var out []consumerFieldAccess
	for _, m := range pyKwargCallRe.FindAllStringSubmatch(line, -1) {
		if _, ok := knownTypes[m[1]]; !ok {
			continue
		}
		for _, kw := range pyKwargItemRe.FindAllStringSubmatch(m[2], -1) {
			out = append(out, consumerFieldAccess{
				TypeName:  m[1],
				FieldName: kw[1],
				Line:      lineNum,
			})
		}
	}
	return out
}

func isBuiltinMethodName(name string) bool {
	switch name {
	case "toString", "valueOf", "hasOwnProperty", "map", "filter", "forEach", "length", "keys", "items", "values", "get", "dict", "model_dump":
		return true
	default:
		return false
	}
}

func verifyConsumerTypesAgainstCatalog(
	label string,
	catalog map[string]dtoFieldSet,
	consumers []loadedFile,
	strictFields bool,
) []string {
	var violations []string
	for _, file := range consumers {
		for _, decl := range extractConsumerTypeDecls(file) {
			spec, ok := catalog[decl.TypeName]
			if !ok {
				continue
			}
			violations = append(violations, diffTypeDeclFields(label, file.RelPath, decl, spec, strictFields)...)
		}
		for _, acc := range extractTypedFieldAccesses(file, catalog) {
			spec := catalog[acc.TypeName]
			if !spec.Fields[acc.FieldName] {
				violations = append(violations, fmt.Sprintf("preset %s: %s:%d accesses phantom field %s.%s absent from contract SSoT",
					label, file.RelPath, acc.Line, acc.TypeName, acc.FieldName))
			}
		}
	}
	return violations
}

func diffTypeDeclFields(
	label string,
	relPath string,
	decl consumerTypeDecl,
	spec dtoFieldSet,
	strictFields bool,
) []string {
	var violations []string
	declared := make(map[string]bool, len(decl.Fields))
	for _, f := range decl.Fields {
		declared[f] = true
		if !spec.Fields[f] {
			violations = append(violations, fmt.Sprintf("preset %s: %s:%d declares phantom field %s.%s absent from contract SSoT",
				label, relPath, decl.Line, decl.TypeName, f))
		}
	}
	if strictFields {
		var missing []string
		for req := range spec.Required {
			if !declared[req] {
				missing = append(missing, req)
			}
		}
		sort.Strings(missing)
		for _, req := range missing {
			violations = append(violations, fmt.Sprintf("preset %s: %s:%d omits required contract field %s.%s",
				label, relPath, decl.Line, decl.TypeName, req))
		}
	}
	return violations
}

func snakeToCamel(s string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "_")
	var b strings.Builder
	for i, part := range parts {
		if part == "" {
			continue
		}
		if i == 0 {
			b.WriteString(part)
			continue
		}
		runes := []rune(part)
		runes[0] = unicode.ToUpper(runes[0])
		b.WriteString(string(runes))
	}
	return b.String()
}

func snakeToPascal(s string) string {
	camel := snakeToCamel(s)
	if camel == "" {
		return ""
	}
	runes := []rune(camel)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
