package interproc

import (
	"go/ast"
	"reflect"
	"regexp"
	"strings"
)

// RouteSchema describes a statically typed HTTP producer endpoint and its serialized JSON keys.
type RouteSchema struct {
	Route         string
	File          string
	Line          int
	Fields        map[string]bool
	DynamicSchema bool
}

var (
	routeParamSegRe = regexp.MustCompile(`^(?::[A-Za-z0-9_]+|\{[^{}]+\}|\[[^\[\]]+\]|<[^<>]+>)$`)
	polyRouteRegRe  = regexp.MustCompile(`(?:HandleFunc|Handle|Get|Post|Put|Patch|Delete|get|post|put|patch|delete|route|GetMapping|PostMapping|HttpGet|HttpPost|MapGet|MapPost)\s*\(\s*["'\x60](/api/[^"'\x60?\s]+)["'\x60]`)
	goStructFieldRe = regexp.MustCompile(`json:"([^"]+)"`)
	tsInterfaceRe   = regexp.MustCompile(`(?m)^\s*(?:export\s+)?interface\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{`)
	tsPropKeyRe     = regexp.MustCompile(`^\s*(?:readonly\s+)?([A-Za-z_][A-Za-z0-9_]*)\??\s*:`)
	pyModelDeclRe   = regexp.MustCompile(`^\s*class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*(?:BaseModel|TypedDict)[^)]*\)\s*:`)
	pyFieldDeclRe   = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*:\s*[^=]+`)
	rustStructRe    = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?struct\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{`)
	rustFieldRe     = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*:`)
	polyRespModelRe = regexp.MustCompile(`(?:response_model\s*=\s*|Json\s*<\s*|return\s+new\s+|:\s*Promise<|Response<)([A-Z][A-Za-z0-9_]*)`)
	dynamicRespRe   = regexp.MustCompile(`\b(?:map\[string\]|interface\{\}|Record<string|any\b|dict\b|jsonify\s*\(\s*\{|json\s*\(\s*\{)`)
)

func normalizeRoutePath(raw string) string {
	clean := strings.TrimSpace(raw)
	if q := strings.IndexByte(clean, '?'); q >= 0 {
		clean = clean[:q]
	}
	clean = strings.TrimRight(clean, "/")
	if clean == "" {
		return ""
	}
	segs := strings.Split(clean, "/")
	for i, s := range segs {
		if routeParamSegRe.MatchString(s) || strings.HasPrefix(s, "${") {
			segs[i] = "{*}"
		}
	}
	return strings.Join(segs, "/")
}

func collectProducerRoutes(idx *CorpusIndex) map[string]*RouteSchema {
	dtos := collectCorpusDTOFields(idx)
	routes := make(map[string]*RouteSchema)
	for _, f := range idx.Files {
		if f.GoAST != nil {
			collectGoRoutes(f, dtos, routes)
			continue
		}
		collectPolyglotRoutes(f, dtos, routes)
	}
	return routes
}

func collectCorpusDTOFields(idx *CorpusIndex) map[string]map[string]bool {
	dtos := make(map[string]map[string]bool)
	for _, f := range idx.Files {
		if f.GoAST != nil {
			collectGoStructDTOs(f.GoAST, dtos)
			continue
		}
		collectPolyglotDTOs(f, dtos)
	}
	return dtos
}

func collectGoStructDTOs(file *ast.File, dtos map[string]map[string]bool) {
	embeds := make(map[string][]string)
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok || st.Fields == nil {
				continue
			}
			fields, emb := extractGoStructJSONTags(st)
			if len(fields) > 0 {
				dtos[ts.Name.Name] = fields
			}
			if len(emb) > 0 {
				embeds[ts.Name.Name] = emb
			}
		}
	}
	flattenEmbeddedDTOs(dtos, embeds)
}

func extractGoStructJSONTags(st *ast.StructType) (map[string]bool, []string) {
	fields := make(map[string]bool)
	var emb []string
	for _, fld := range st.Fields.List {
		if len(fld.Names) == 0 {
			if embName := embeddedTypeName(fld.Type); embName != "" {
				emb = append(emb, embName)
			}
			continue
		}
		if key := parseGoJSONFieldKey(fld); key != "" {
			fields[key] = true
		}
	}
	return fields, emb
}

func parseGoJSONFieldKey(fld *ast.Field) string {
	if fld.Tag == nil {
		return ""
	}
	rawTag := strings.Trim(fld.Tag.Value, "`")
	tagVal := reflect.StructTag(rawTag).Get("json")
	if tagVal == "" || tagVal == "-" {
		return ""
	}
	name := strings.Split(tagVal, ",")[0]
	if name == "" || name == "-" {
		return ""
	}
	return name
}

func embeddedTypeName(expr ast.Expr) string {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel != nil {
		return sel.Sel.Name
	}
	return ""
}

func flattenEmbeddedDTOs(dtos map[string]map[string]bool, embeds map[string][]string) {
	for owner, list := range embeds {
		if dtos[owner] == nil {
			dtos[owner] = make(map[string]bool)
		}
		for _, emb := range list {
			for k := range dtos[emb] {
				dtos[owner][k] = true
			}
		}
	}
}

func collectPolyglotDTOs(f *IndexedFile, dtos map[string]map[string]bool) {
	isIndent := f.Lang == "python"
	for i, line := range f.Lines {
		name, fieldRe := matchPolyDTODecl(f.Lang, line)
		if name == "" {
			continue
		}
		end := findPolyFuncEnd(f.Lines, i, isIndent)
		fields := extractPolyDTOFields(f.Lines, i+1, end, fieldRe)
		if len(fields) > 0 {
			dtos[name] = fields
		}
	}
}

func matchPolyDTODecl(lang, line string) (string, *regexp.Regexp) {
	if (lang == "typescript" || lang == "svelte") && tsInterfaceRe.MatchString(line) {
		return tsInterfaceRe.FindStringSubmatch(line)[1], tsPropKeyRe
	}
	if lang == "python" && pyModelDeclRe.MatchString(line) {
		return pyModelDeclRe.FindStringSubmatch(line)[1], pyFieldDeclRe
	}
	if lang == "rust" && rustStructRe.MatchString(line) {
		return rustStructRe.FindStringSubmatch(line)[1], rustFieldRe
	}
	return "", nil
}

func extractPolyDTOFields(lines []string, start, end int, fieldRe *regexp.Regexp) map[string]bool {
	fields := make(map[string]bool)
	for i := start; i <= end && i < len(lines); i++ {
		if m := fieldRe.FindStringSubmatch(lines[i]); len(m) > 1 {
			fields[m[1]] = true
		}
	}
	return fields
}

func collectGoRoutes(f *IndexedFile, dtos map[string]map[string]bool, routes map[string]*RouteSchema) {
	handlerDTOs := indexGoHandlerDTOs(f, dtos)
	for i, rawLine := range f.RawLines {
		m := polyRouteRegRe.FindStringSubmatch(rawLine)
		if len(m) < 2 {
			continue
		}
		norm := normalizeRoutePath(m[1])
		if norm == "" {
			continue
		}
		mergeRouteFromHandlerLine(routes, norm, f.Path, i+1, rawLine, handlerDTOs)
	}
}

type goHandlerSchema struct {
	Fields  map[string]bool
	Dynamic bool
}

func indexGoHandlerDTOs(f *IndexedFile, dtos map[string]map[string]bool) map[string]goHandlerSchema {
	out := make(map[string]goHandlerSchema)
	for _, fn := range f.Funcs {
		if fn.GoDecl == nil || fn.GoDecl.Body == nil {
			continue
		}
		snippet := strings.Join(f.RawLines[fn.StartLine-1:fn.EndLine], "\n")
		hs := goHandlerSchema{Fields: make(map[string]bool)}
		if dynamicRespRe.MatchString(snippet) {
			hs.Dynamic = true
		}
		for dtoName, fields := range dtos {
			if strings.Contains(snippet, dtoName) {
				for k := range fields {
					hs.Fields[k] = true
				}
			}
		}
		out[fn.Name] = hs
	}
	return out
}

func mergeRouteFromHandlerLine(routes map[string]*RouteSchema, norm, file string, line int, rawLine string, handlers map[string]goHandlerSchema) {
	rs := ensureRouteSchema(routes, norm, file, line)
	matchedAny := false
	for hName, hs := range handlers {
		if !strings.Contains(rawLine, hName) {
			continue
		}
		matchedAny = true
		if hs.Dynamic {
			rs.DynamicSchema = true
		}
		for k := range hs.Fields {
			rs.Fields[k] = true
		}
	}
	if !matchedAny {
		rs.DynamicSchema = true
	}
}

func collectPolyglotRoutes(f *IndexedFile, dtos map[string]map[string]bool, routes map[string]*RouteSchema) {
	for i, rawLine := range f.RawLines {
		m := polyRouteRegRe.FindStringSubmatch(rawLine)
		if len(m) < 2 {
			continue
		}
		norm := normalizeRoutePath(m[1])
		if norm == "" {
			continue
		}
		rs := ensureRouteSchema(routes, norm, f.Path, i+1)
		end := min(len(f.RawLines)-1, i+25)
		span := strings.Join(f.RawLines[i:end+1], "\n")
		if dynamicRespRe.MatchString(span) {
			rs.DynamicSchema = true
			continue
		}
		if rm := polyRespModelRe.FindStringSubmatch(span); len(rm) > 1 {
			for k := range dtos[rm[1]] {
				rs.Fields[k] = true
			}
		}
	}
}

func ensureRouteSchema(routes map[string]*RouteSchema, norm, file string, line int) *RouteSchema {
	if existing, ok := routes[norm]; ok {
		return existing
	}
	rs := &RouteSchema{Route: norm, File: file, Line: line, Fields: make(map[string]bool)}
	routes[norm] = rs
	return rs
}
