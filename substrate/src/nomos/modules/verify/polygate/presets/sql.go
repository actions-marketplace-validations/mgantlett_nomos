// SQL DDL table-column parity analyzer across Go, Python, and TypeScript models and queries (TC-PRESET-02).
// @intent polyglot_ast_gate_spec.md
package presets

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
)

type sqlSchemaCatalog struct {
	Tables map[string]map[string]bool
}

type sqlColRef struct {
	Table  string
	Column string
	Line   int
}

var (
	sqlBlockCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)
	sqlLineCommentRe  = regexp.MustCompile(`(?m)--[^\n]*`)
	sqlCreateTableRe  = regexp.MustCompile(`(?i)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:[a-zA-Z0-9_"` + "`" + `]+\.)?["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?\s*\(`)
	sqlAlterAddColRe  = regexp.MustCompile(`(?i)ALTER\s+TABLE\s+(?:[a-zA-Z0-9_"` + "`" + `]+\.)?["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?\s+ADD\s+(?:COLUMN\s+)?(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?`)
	sqlAlterDropColRe = regexp.MustCompile(`(?i)ALTER\s+TABLE\s+(?:[a-zA-Z0-9_"` + "`" + `]+\.)?["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?\s+DROP\s+(?:COLUMN\s+)?(?:IF\s+EXISTS\s+)?["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?`)
	sqlSelectRe       = regexp.MustCompile(`(?i)\bSELECT\s+([a-zA-Z0-9_.,\s*]+?)\s+FROM\s+["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?`)
	sqlInsertRe       = regexp.MustCompile(`(?i)\bINSERT\s+INTO\s+["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?\s*\(([^)]+)\)`)
	sqlUpdateSetRe    = regexp.MustCompile(`(?i)\bUPDATE\s+["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?\s+SET\s+([^;\n"'` + "`" + `]+?)(?:\s+WHERE\b|$)`)
	sqlAssignColRe    = regexp.MustCompile(`\b([a-zA-Z_][a-zA-Z0-9_]*)\s*=`)
	goTableMethodRe   = regexp.MustCompile(`func\s*\(\s*[a-zA-Z0-9_]*\s*\*?([A-Z][A-Za-z0-9_]*)\s*\)\s*TableName\s*\(\s*\)\s*string\s*\{\s*return\s*["']([a-zA-Z_][a-zA-Z0-9_]*)["']`)
	pyTableNameRe     = regexp.MustCompile(`__tablename__\s*=\s*["']([a-zA-Z_][a-zA-Z0-9_]*)["']`)
	pySQLColAssignRe  = regexp.MustCompile(`^\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*(?::[^=\n]+)?=\s*(?:Column|mapped_column|db\.Column)\s*\(`)
)

func evaluateSQLModelPreset(
	label string,
	_ config.PolyglotPresetRule,
	sources []loadedFile,
	consumers []loadedFile,
) []string {
	schema := parseSQLDDLSources(sources)
	if len(schema.Tables) == 0 {
		return nil
	}
	var violations []string
	for _, file := range consumers {
		refs := collectSQLConsumerRefs(file, schema)
		for _, ref := range refs {
			cols, ok := schema.Tables[ref.Table]
			if !ok {
				continue
			}
			if !cols[ref.Column] {
				violations = append(violations, fmt.Sprintf("preset %s: %s:%d references phantom SQL column %s.%s absent from DDL",
					label, file.RelPath, ref.Line, ref.Table, ref.Column))
			}
		}
	}
	return violations
}

func parseSQLDDLSources(sources []loadedFile) sqlSchemaCatalog {
	cat := sqlSchemaCatalog{Tables: make(map[string]map[string]bool)}
	for _, src := range sources {
		cleaned := sqlBlockCommentRe.ReplaceAllString(src.Content, " ")
		cleaned = sqlLineCommentRe.ReplaceAllString(cleaned, "")
		parseSQLCreateTables(cleaned, cat.Tables)
		parseSQLAlterTables(cleaned, cat.Tables)
	}
	return cat
}

func parseSQLCreateTables(sqlText string, tables map[string]map[string]bool) {
	matches := sqlCreateTableRe.FindAllStringSubmatchIndex(sqlText, -1)
	for _, idx := range matches {
		tableName := strings.ToLower(sqlText[idx[2]:idx[3]])
		body := extractBalancedBlock(sqlText, idx[1]-1, '(', ')')
		if body == "" {
			continue
		}
		if tables[tableName] == nil {
			tables[tableName] = make(map[string]bool)
		}
		for _, item := range splitTopLevelCommas(body) {
			if col := extractDDLColumnName(item); col != "" {
				tables[tableName][col] = true
			}
		}
	}
}

func parseSQLAlterTables(sqlText string, tables map[string]map[string]bool) {
	for _, m := range sqlAlterAddColRe.FindAllStringSubmatch(sqlText, -1) {
		tbl := strings.ToLower(m[1])
		col := strings.ToLower(m[2])
		if tables[tbl] == nil {
			tables[tbl] = make(map[string]bool)
		}
		tables[tbl][col] = true
	}
	for _, m := range sqlAlterDropColRe.FindAllStringSubmatch(sqlText, -1) {
		tbl := strings.ToLower(m[1])
		col := strings.ToLower(m[2])
		if tables[tbl] != nil {
			delete(tables[tbl], col)
		}
	}
}

func splitTopLevelCommas(body string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, body[start:i])
				start = i + 1
			}
		}
	}
	if start < len(body) {
		parts = append(parts, body[start:])
	}
	return parts
}

func extractDDLColumnName(clause string) string {
	fields := strings.Fields(strings.TrimSpace(clause))
	if len(fields) < 2 {
		return ""
	}
	first := strings.Trim(fields[0], "\"`[]")
	upper := strings.ToUpper(first)
	switch upper {
	case "PRIMARY", "FOREIGN", "UNIQUE", "CHECK", "CONSTRAINT", "INDEX", "KEY":
		return ""
	default:
		return strings.ToLower(first)
	}
}

func collectSQLConsumerRefs(file loadedFile, schema sqlSchemaCatalog) []sqlColRef {
	var refs []sqlColRef
	refs = append(refs, extractSQLQueryRefs(file.Content, schema)...)
	ext := strings.ToLower(filepath.Ext(file.RelPath))
	switch ext {
	case extGo:
		refs = append(refs, extractGoDBModelRefs(file.Content)...)
	case extPy:
		refs = append(refs, extractPythonSQLModelRefs(file.Content)...)
	case extTS, extTSX:
		refs = append(refs, extractTSRowModelRefs(file.Content, schema)...)
	}
	return refs
}

func extractSQLQueryRefs(content string, schema sqlSchemaCatalog) []sqlColRef {
	var refs []sqlColRef
	for i, line := range strings.Split(content, "\n") {
		lineNum := i + 1
		refs = append(refs, parseSelectCols(line, lineNum, schema)...)
		refs = append(refs, parseInsertCols(line, lineNum, schema)...)
		refs = append(refs, parseUpdateCols(line, lineNum, schema)...)
	}
	return refs
}

func parseSelectCols(line string, lineNum int, schema sqlSchemaCatalog) []sqlColRef {
	var out []sqlColRef
	for _, m := range sqlSelectRe.FindAllStringSubmatch(line, -1) {
		out = appendCommaColRefs(out, strings.ToLower(m[2]), m[1], lineNum, schema)
	}
	return out
}

func parseInsertCols(line string, lineNum int, schema sqlSchemaCatalog) []sqlColRef {
	var out []sqlColRef
	for _, m := range sqlInsertRe.FindAllStringSubmatch(line, -1) {
		out = appendCommaColRefs(out, strings.ToLower(m[1]), m[2], lineNum, schema)
	}
	return out
}

func appendCommaColRefs(
	out []sqlColRef,
	tbl string,
	csvCols string,
	lineNum int,
	schema sqlSchemaCatalog,
) []sqlColRef {
	if schema.Tables[tbl] == nil {
		return out
	}
	for _, raw := range strings.Split(csvCols, ",") {
		if col := cleanSelectIdentifier(raw); col != "" {
			out = append(out, sqlColRef{
				Table:  tbl,
				Column: col,
				Line:   lineNum,
			})
		}
	}
	return out
}

func parseUpdateCols(line string, lineNum int, schema sqlSchemaCatalog) []sqlColRef {
	var out []sqlColRef
	for _, m := range sqlUpdateSetRe.FindAllStringSubmatch(line, -1) {
		tbl := strings.ToLower(m[1])
		if schema.Tables[tbl] == nil {
			continue
		}
		for _, am := range sqlAssignColRe.FindAllStringSubmatch(m[2], -1) {
			out = append(out, sqlColRef{
				Table:  tbl,
				Column: strings.ToLower(am[1]),
				Line:   lineNum,
			})
		}
	}
	return out
}

func cleanSelectIdentifier(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "*" || strings.ContainsAny(trimmed, "()'") {
		return ""
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	tokenStr := strings.Trim(fields[0], "\"`")
	if idx := strings.LastIndexByte(tokenStr, '.'); idx >= 0 {
		tokenStr = tokenStr[idx+1:]
	}
	if tokenStr == "" || tokenStr == "*" {
		return ""
	}
	return strings.ToLower(tokenStr)
}

func extractGoDBModelRefs(content string) []sqlColRef {
	structTables := make(map[string]string)
	for _, m := range goTableMethodRe.FindAllStringSubmatch(content, -1) {
		structTables[m[1]] = strings.ToLower(m[2])
	}
	if len(structTables) == 0 {
		return nil
	}
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "model.go", content, 0)
	if err != nil {
		return nil
	}
	var refs []sqlColRef
	ast.Inspect(node, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		tbl, mapped := structTables[ts.Name.Name]
		st, isStruct := ts.Type.(*ast.StructType)
		if !mapped || !isStruct || st.Fields == nil {
			return true
		}
		for _, f := range st.Fields.List {
			if col := parseGoDBTag(f); col != "" {
				refs = append(refs, sqlColRef{
					Table:  tbl,
					Column: col,
					Line:   fset.Position(f.Pos()).Line,
				})
			}
		}
		return true
	})
	return refs
}

func parseGoDBTag(f *ast.Field) string {
	raw, ok := extractStructTagValue(f, "db")
	if !ok {
		return ""
	}
	col := strings.TrimSpace(strings.Split(raw, ",")[0])
	if col == "" || col == "-" {
		return ""
	}
	return strings.ToLower(col)
}

func extractPythonSQLModelRefs(content string) []sqlColRef {
	lines := strings.Split(content, "\n")
	var refs []sqlColRef
	for i, line := range lines {
		if !pyClassHeaderRe.MatchString(line) {
			continue
		}
		refs = append(refs, scanPythonSQLModelBlock(lines, i+1)...)
	}
	return refs
}

func scanPythonSQLModelBlock(lines []string, start int) []sqlColRef {
	tableName := ""
	var pending []sqlColRef
	for j := start; j < len(lines); j++ {
		raw := lines[j]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
			break
		}
		if tm := pyTableNameRe.FindStringSubmatch(trimmed); len(tm) == 2 {
			tableName = strings.ToLower(tm[1])
			continue
		}
		if cm := pySQLColAssignRe.FindStringSubmatch(raw); len(cm) == 2 {
			pending = append(pending, sqlColRef{
				Column: strings.ToLower(cm[1]),
				Line:   j + 1,
			})
		}
	}
	if tableName == "" {
		return nil
	}
	for i := range pending {
		pending[i].Table = tableName
	}
	return pending
}

func extractTSRowModelRefs(content string, schema sqlSchemaCatalog) []sqlColRef {
	tableByType := make(map[string]string)
	for tbl := range schema.Tables {
		pascal := snakeToPascal(tbl)
		tableByType[pascal+"Row"] = tbl
		tableByType[pascal+"Record"] = tbl
		if strings.HasSuffix(pascal, "s") && len(pascal) > 1 {
			sing := strings.TrimSuffix(pascal, "s")
			tableByType[sing+"Row"] = tbl
			tableByType[sing+"Record"] = tbl
		}
	}
	var refs []sqlColRef
	for _, decl := range extractTSTypeDecls(content) {
		tbl, ok := tableByType[decl.TypeName]
		if !ok {
			continue
		}
		for _, field := range decl.Fields {
			refs = append(refs, sqlColRef{
				Table:  tbl,
				Column: strings.ToLower(field),
				Line:   decl.Line,
			})
		}
	}
	return refs
}
