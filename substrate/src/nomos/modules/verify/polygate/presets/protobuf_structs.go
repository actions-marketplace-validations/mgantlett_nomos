// Protobuf (.proto) and backend Go/Python DTO struct consumer parity analyzers (TC-PRESET-03, TC-PRESET-04).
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

type protoCatalog struct {
	Messages map[string]dtoFieldSet
	Services map[string]map[string]bool
	PkgPaths map[string]string
}

var (
	protoPackageRe    = regexp.MustCompile(`(?m)^\s*package\s+([a-zA-Z0-9_.]+)\s*;`)
	protoMessageRe    = regexp.MustCompile(`(?m)^\s*message\s+([A-Z][A-Za-z0-9_]*)\s*\{`)
	protoFieldRe      = regexp.MustCompile(`^\s*(?:(?:repeated|optional|required)\s+)?(?:map<[^>]+>|[a-zA-Z0-9_.]+)\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*\d+`)
	protoServiceRe    = regexp.MustCompile(`(?m)^\s*service\s+([A-Z][A-Za-z0-9_]*)\s*\{`)
	protoRPCRe        = regexp.MustCompile(`(?m)^\s*rpc\s+([A-Z][A-Za-z0-9_]*)\s*\(`)
	grpcRoutePathRe   = regexp.MustCompile(`["'\x60](/([a-zA-Z0-9_.]+\.)?([A-Z][A-Za-z0-9_]*)/([A-Za-z_][A-Za-z0-9_]*))["'\x60]`)
	grpcClientCallRe  = regexp.MustCompile(`\b([a-zA-Z_][A-Za-z0-9_]*Client)\.([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	pyBaseModelRe     = regexp.MustCompile(`(?m)^class\s+([A-Z][A-Za-z0-9_]*)\s*\(([^)]*(?:BaseModel|TypedDict)[^)]*)\)\s*:`)
	pyDataclassRe     = regexp.MustCompile(`(?m)^@dataclass(?:\([^)]*\))?\s*\nclass\s+([A-Z][A-Za-z0-9_]*)\s*(?:\([^)]*\))?\s*:`)
)

func evaluateProtobufPreset(
	label string,
	rule config.PolyglotPresetRule,
	sources []loadedFile,
	consumers []loadedFile,
) []string {
	cat := parseProtoSources(sources)
	var violations []string
	violations = append(violations, verifyConsumerTypesAgainstCatalog(label, cat.Messages, consumers, rule.StrictFields)...)
	for _, file := range consumers {
		violations = append(violations, scanConsumerProtoRPCs(label, file, cat)...)
	}
	return violations
}

func parseProtoSources(sources []loadedFile) protoCatalog {
	cat := protoCatalog{
		Messages: make(map[string]dtoFieldSet),
		Services: make(map[string]map[string]bool),
		PkgPaths: make(map[string]string),
	}
	for _, src := range sources {
		pkg := ""
		if pm := protoPackageRe.FindStringSubmatch(src.Content); len(pm) == 2 {
			pkg = pm[1]
		}
		parseProtoMessages(src.Content, cat.Messages)
		parseProtoServices(src.Content, pkg, cat.Services, cat.PkgPaths)
	}
	return cat
}

func parseProtoMessages(content string, messages map[string]dtoFieldSet) {
	for _, idx := range protoMessageRe.FindAllStringSubmatchIndex(content, -1) {
		name := content[idx[2]:idx[3]]
		body := extractBalancedBlock(content, idx[1]-1, '{', '}')
		if body == "" {
			continue
		}
		fields := make(map[string]bool)
		for _, line := range strings.Split(body, "\n") {
			if m := protoFieldRe.FindStringSubmatch(line); len(m) == 2 {
				raw := m[1]
				fields[raw] = true
				fields[snakeToCamel(raw)] = true
				fields[snakeToPascal(raw)] = true
			}
		}
		if len(fields) > 0 {
			messages[name] = dtoFieldSet{
				Fields:   fields,
				Required: make(map[string]bool),
			}
		}
	}
}

func parseProtoServices(
	content string,
	pkg string,
	services map[string]map[string]bool,
	pkgPaths map[string]string,
) {
	for _, idx := range protoServiceRe.FindAllStringSubmatchIndex(content, -1) {
		svcName := content[idx[2]:idx[3]]
		body := extractBalancedBlock(content, idx[1]-1, '{', '}')
		if body == "" {
			continue
		}
		if services[svcName] == nil {
			services[svcName] = make(map[string]bool)
		}
		if pkg != "" {
			pkgPaths[pkg+"."+svcName] = svcName
		}
		for _, m := range protoRPCRe.FindAllStringSubmatch(body, -1) {
			rpcName := m[1]
			services[svcName][rpcName] = true
			services[svcName][lowerFirst(rpcName)] = true
			services[svcName][pascalToSnake(rpcName)] = true
		}
	}
}

func scanConsumerProtoRPCs(label string, file loadedFile, cat protoCatalog) []string {
	var violations []string
	lines := strings.Split(file.Content, "\n")
	for i, line := range lines {
		lineNum := i + 1
		violations = append(violations, checkLineGRPCRoutes(label, file.RelPath, line, lineNum, cat)...)
		violations = append(violations, checkLineGRPCClients(label, file.RelPath, line, lineNum, cat)...)
	}
	return violations
}

func checkLineGRPCRoutes(
	label string,
	relPath string,
	line string,
	lineNum int,
	cat protoCatalog,
) []string {
	var out []string
	for _, m := range grpcRoutePathRe.FindAllStringSubmatch(line, -1) {
		svc := m[3]
		rpc := m[4]
		methods, ok := cat.Services[svc]
		if !ok {
			continue
		}
		if !methods[rpc] {
			out = append(out, fmt.Sprintf("preset %s: %s:%d invokes undeclared Protobuf RPC %s/%s", label, relPath, lineNum, svc, rpc))
		}
	}
	return out
}

func checkLineGRPCClients(
	label string,
	relPath string,
	line string,
	lineNum int,
	cat protoCatalog,
) []string {
	var out []string
	for _, m := range grpcClientCallRe.FindAllStringSubmatch(line, -1) {
		rawClient := strings.TrimSuffix(m[1], "Client")
		method := m[2]
		svcName := resolveProtoServiceByPrefix(rawClient, cat.Services)
		if svcName == "" || isBuiltinMethodName(method) {
			continue
		}
		if !cat.Services[svcName][method] {
			out = append(out, fmt.Sprintf("preset %s: %s:%d calls undeclared Protobuf RPC %s.%s", label, relPath, lineNum, svcName, method))
		}
	}
	return out
}

func resolveProtoServiceByPrefix(prefix string, services map[string]map[string]bool) string {
	lowerPrefix := strings.ToLower(strings.TrimSpace(prefix))
	for svc := range services {
		lowerSvc := strings.ToLower(svc)
		if lowerSvc == lowerPrefix || strings.TrimSuffix(lowerSvc, "service") == lowerPrefix {
			return svc
		}
	}
	return ""
}

func evaluateBackendStructPreset(
	label string,
	rule config.PolyglotPresetRule,
	sources []loadedFile,
	consumers []loadedFile,
) []string {
	catalog := extractBackendStructCatalog(sources)
	if len(catalog) == 0 {
		return nil
	}
	return verifyConsumerTypesAgainstCatalog(label, catalog, consumers, rule.StrictFields)
}

func extractBackendStructCatalog(sources []loadedFile) map[string]dtoFieldSet {
	catalog := make(map[string]dtoFieldSet)
	for _, src := range sources {
		ext := strings.ToLower(filepath.Ext(src.RelPath))
		switch ext {
		case extGo:
			collectGoBackendDTOs(src.Content, catalog)
		case extPy:
			collectPythonBackendDTOs(src.Content, catalog)
		}
	}
	return catalog
}

func collectGoBackendDTOs(content string, catalog map[string]dtoFieldSet) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "backend.go", content, 0)
	if err != nil {
		return
	}
	ast.Inspect(node, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok || !ts.Name.IsExported() {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		dto := parseGoBackendStructFields(st)
		if len(dto.Fields) > 0 {
			catalog[ts.Name.Name] = dto
		}
		return true
	})
}

func parseGoBackendStructFields(st *ast.StructType) dtoFieldSet {
	fields := make(map[string]bool)
	required := make(map[string]bool)
	for _, f := range st.Fields.List {
		if len(f.Names) == 0 || !f.Names[0].IsExported() {
			continue
		}
		name, omitEmpty, skip := parseGoJSONFieldMeta(f)
		if skip || name == "" {
			continue
		}
		fields[name] = true
		if !omitEmpty {
			required[name] = true
		}
	}
	return dtoFieldSet{
		Fields:   fields,
		Required: required,
	}
}

func parseGoJSONFieldMeta(f *ast.Field) (string, bool, bool) {
	raw, ok := extractStructTagValue(f, "json")
	if !ok {
		return "", false, true
	}
	parts := strings.Split(raw, ",")
	name := strings.TrimSpace(parts[0])
	if name == "-" {
		return "", false, true
	}
	if name == "" {
		name = f.Names[0].Name
	}
	omit := false
	for _, opt := range parts[1:] {
		if strings.TrimSpace(opt) == "omitempty" {
			omit = true
		}
	}
	return name, omit, false
}

func collectPythonBackendDTOs(content string, catalog map[string]dtoFieldSet) {
	lines := strings.Split(content, "\n")
	for _, m := range pyBaseModelRe.FindAllStringSubmatchIndex(content, -1) {
		name := content[m[2]:m[3]]
		startLine := 1 + strings.Count(content[:m[0]], "\n")
		registerPythonDTOFields(name, lines, startLine, catalog)
	}
	for _, m := range pyDataclassRe.FindAllStringSubmatchIndex(content, -1) {
		name := content[m[2]:m[3]]
		startLine := 1 + strings.Count(content[:m[1]], "\n")
		registerPythonDTOFields(name, lines, startLine, catalog)
	}
}

func registerPythonDTOFields(name string, lines []string, startLine int, catalog map[string]dtoFieldSet) {
	fields := make(map[string]bool)
	required := make(map[string]bool)
	for j := startLine; j < len(lines); j++ {
		raw := lines[j]
		if !isIndentedPythonBodyLine(raw) {
			if strings.TrimSpace(raw) != "" && !strings.HasPrefix(strings.TrimSpace(raw), "#") {
				break
			}
			continue
		}
		recordPythonAttrDecl(raw, fields, required)
	}
	if len(fields) > 0 {
		catalog[name] = dtoFieldSet{
			Fields:   fields,
			Required: required,
		}
	}
}

func isIndentedPythonBodyLine(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return false
	}
	return strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")
}

func recordPythonAttrDecl(raw string, fields, required map[string]bool) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "@") {
		return
	}
	am := pyAttrDeclRe.FindStringSubmatch(raw)
	if len(am) < 3 || strings.HasPrefix(am[1], "_") {
		return
	}
	fields[am[1]] = true
	if len(am) < 4 || strings.TrimSpace(am[3]) == "" {
		required[am[1]] = true
	}
}

func lowerFirst(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func pascalToSnake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
