// OpenAPI v3 and Swagger v2 consumer route, method, and schema field parity analyzer (TC-PRESET-01).
// @intent polyglot_ast_gate_spec.md
package presets

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"gopkg.in/yaml.v3"
)

type openAPIDocument struct {
	BasePath    string                          `yaml:"basePath"`
	Servers     []struct{ URL string `yaml:"url"` } `yaml:"servers"`
	Paths       map[string]map[string]any       `yaml:"paths"`
	Definitions map[string]openAPISchemaObject  `yaml:"definitions"`
	Components  struct {
		Schemas map[string]openAPISchemaObject `yaml:"schemas"`
	} `yaml:"components"`
}

type openAPISchemaObject struct {
	Properties map[string]any `yaml:"properties"`
	Required   []string       `yaml:"required"`
}

type openAPICatalog struct {
	Routes   map[string]map[string]bool
	Prefixes map[string]bool
	Schemas  map[string]dtoFieldSet
}

type httpCallRef struct {
	Method string
	Path   string
	Line   int
}

const (
	httpMethodGET    = "GET"
	httpMethodPOST   = "POST"
	httpMethodPUT    = "PUT"
	httpMethodPATCH  = "PATCH"
	httpMethodDELETE = "DELETE"
	httpMethodHEAD   = "HEAD"
)

var (
	jsFetchRouteRe  = regexp.MustCompile(`fetch\s*\(\s*["'\x60]([^"'\x60]+)["'\x60]([^)\n]*)`)
	jsFetchMethodRe = regexp.MustCompile(`(?i)method\s*:\s*["'](GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)["']`)
	clientMethodRe  = regexp.MustCompile(`\b(?:axios|client|api|httpClient|requests|httpx)\.(get|post|put|patch|delete)\s*\(\s*[fF]?["'\x60]([^"'\x60]+)["'\x60]`)
	goNewReqRe      = regexp.MustCompile(`http\.NewRequest(?:WithContext)?\s*\([^)]*["'](GET|POST|PUT|PATCH|DELETE)["']\s*,\s*["'\x60]([^"'\x60]+)["'\x60]`)
	goHTTPGetRe     = regexp.MustCompile(`http\.(Get|Post|Head)\s*\(\s*["'\x60]([^"'\x60]+)["'\x60]`)
	tmplExprSegRe   = regexp.MustCompile(`\$\{[^}]+\}`)
	pyFormatSegRe   = regexp.MustCompile(`\{[^}]+\}`)
)

func evaluateOpenAPIPreset(
	label string,
	rule config.PolyglotPresetRule,
	sources []loadedFile,
	consumers []loadedFile,
) []string {
	catalog, parseErrs := parseOpenAPISources(label, rule.RoutePrefix, sources)
	if len(parseErrs) > 0 {
		return parseErrs
	}
	var violations []string
	for _, file := range consumers {
		for _, call := range extractHTTPCallRefs(file.Content) {
			if msg := checkHTTPCallParity(label, file.RelPath, rule.RoutePrefix, call, catalog); msg != "" {
				violations = append(violations, msg)
			}
		}
	}
	violations = append(violations, verifyConsumerTypesAgainstCatalog(label, catalog.Schemas, consumers, rule.StrictFields)...)
	return violations
}

func parseOpenAPISources(label, routePrefix string, sources []loadedFile) (openAPICatalog, []string) {
	cat := openAPICatalog{
		Routes:   make(map[string]map[string]bool),
		Prefixes: make(map[string]bool),
		Schemas:  make(map[string]dtoFieldSet),
	}
	var errs []string
	for _, src := range sources {
		var doc openAPIDocument
		if err := yaml.Unmarshal([]byte(src.Content), &doc); err != nil {
			errs = append(errs, fmt.Sprintf("preset %s: failed parsing OpenAPI source %s: %v", label, src.RelPath, err))
			continue
		}
		basePrefix := resolveOpenAPIBasePrefix(doc, routePrefix)
		mergeOpenAPIPaths(&cat, basePrefix, doc.Paths)
		mergeOpenAPISchemas(&cat, doc.Components.Schemas)
		mergeOpenAPISchemas(&cat, doc.Definitions)
	}
	if pref := cleanRoutePrefix(routePrefix); pref != "" {
		cat.Prefixes[pref] = true
	}
	return cat, errs
}

func resolveOpenAPIBasePrefix(doc openAPIDocument, override string) string {
	if p := cleanRoutePrefix(override); p != "" {
		return p
	}
	if p := cleanRoutePrefix(doc.BasePath); p != "" {
		return p
	}
	for _, srv := range doc.Servers {
		if u, err := url.Parse(strings.TrimSpace(srv.URL)); err == nil {
			if p := cleanRoutePrefix(u.Path); p != "" {
				return p
			}
		}
	}
	return ""
}

func mergeOpenAPIPaths(cat *openAPICatalog, basePrefix string, paths map[string]map[string]any) {
	for rawPath, methods := range paths {
		norm := normalizeRoutePath(joinRoutePrefix(basePrefix, rawPath))
		if norm == "" {
			continue
		}
		if cat.Routes[norm] == nil {
			cat.Routes[norm] = make(map[string]bool)
		}
		recordRoutePrefix(cat.Prefixes, norm)
		for rawMethod := range methods {
			if m := canonicalHTTPMethod(rawMethod); m != "" {
				cat.Routes[norm][m] = true
			}
		}
	}
}

func mergeOpenAPISchemas(cat *openAPICatalog, schemas map[string]openAPISchemaObject) {
	for name, obj := range schemas {
		if len(obj.Properties) == 0 {
			continue
		}
		fields := make(map[string]bool, len(obj.Properties))
		for k := range obj.Properties {
			fields[k] = true
		}
		req := make(map[string]bool, len(obj.Required))
		for _, r := range obj.Required {
			req[r] = true
		}
		cat.Schemas[name] = dtoFieldSet{
			Fields:   fields,
			Required: req,
		}
	}
}

func extractHTTPCallRefs(content string) []httpCallRef {
	lines := strings.Split(content, "\n")
	var out []httpCallRef
	for i, line := range lines {
		lineNum := i + 1
		out = append(out, extractJSFetchCalls(line, lineNum)...)
		out = append(out, extractClientMethodCalls(line, lineNum)...)
		out = append(out, extractGoHTTPCalls(line, lineNum)...)
	}
	return out
}

func extractJSFetchCalls(line string, lineNum int) []httpCallRef {
	var out []httpCallRef
	for _, m := range jsFetchRouteRe.FindAllStringSubmatch(line, -1) {
		method := httpMethodGET
		if mm := jsFetchMethodRe.FindStringSubmatch(m[2]); len(mm) == 2 {
			method = strings.ToUpper(mm[1])
		}
		out = append(out, httpCallRef{
			Method: method,
			Path:   m[1],
			Line:   lineNum,
		})
	}
	return out
}

func extractClientMethodCalls(line string, lineNum int) []httpCallRef {
	var out []httpCallRef
	for _, m := range clientMethodRe.FindAllStringSubmatch(line, -1) {
		out = append(out, httpCallRef{
			Method: strings.ToUpper(m[1]),
			Path:   m[2],
			Line:   lineNum,
		})
	}
	return out
}

func extractGoHTTPCalls(line string, lineNum int) []httpCallRef {
	var out []httpCallRef
	for _, m := range goNewReqRe.FindAllStringSubmatch(line, -1) {
		out = append(out, httpCallRef{
			Method: strings.ToUpper(m[1]),
			Path:   m[2],
			Line:   lineNum,
		})
	}
	for _, m := range goHTTPGetRe.FindAllStringSubmatch(line, -1) {
		out = append(out, httpCallRef{
			Method: strings.ToUpper(m[1]),
			Path:   m[2],
			Line:   lineNum,
		})
	}
	return out
}

func checkHTTPCallParity(
	label string,
	relPath string,
	routePrefix string,
	call httpCallRef,
	cat openAPICatalog,
) string {
	normPath := normalizeRoutePath(extractURLPath(call.Path))
	if normPath == "" || !matchesAnyRoutePrefix(normPath, routePrefix, cat.Prefixes) {
		return ""
	}
	methods, found := matchOpenAPIRoute(normPath, cat.Routes)
	if !found {
		return fmt.Sprintf("preset %s: %s:%d calls undeclared OpenAPI route %s %s", label, relPath, call.Line, call.Method, normPath)
	}
	if !methods[call.Method] {
		return fmt.Sprintf("preset %s: %s:%d calls undeclared HTTP method %s on OpenAPI route %s", label, relPath, call.Line, call.Method, normPath)
	}
	return ""
}

func matchOpenAPIRoute(consumerPath string, routes map[string]map[string]bool) (map[string]bool, bool) {
	if methods, ok := routes[consumerPath]; ok {
		return methods, true
	}
	cSegs := strings.Split(strings.Trim(consumerPath, "/"), "/")
	for routePath, methods := range routes {
		rSegs := strings.Split(strings.Trim(routePath, "/"), "/")
		if routeSegmentsMatch(rSegs, cSegs) {
			return methods, true
		}
	}
	return nil, false
}

func routeSegmentsMatch(routeSegs, consumerSegs []string) bool {
	if len(routeSegs) != len(consumerSegs) {
		return false
	}
	for i := range routeSegs {
		if routeSegs[i] == "{}" || consumerSegs[i] == "{}" {
			continue
		}
		if routeSegs[i] != consumerSegs[i] {
			return false
		}
	}
	return true
}

func matchesAnyRoutePrefix(path, explicitPrefix string, inferred map[string]bool) bool {
	if pref := cleanRoutePrefix(explicitPrefix); pref != "" {
		return path == pref || strings.HasPrefix(path, pref+"/")
	}
	for pref := range inferred {
		if path == pref || strings.HasPrefix(path, pref+"/") {
			return true
		}
	}
	return false
}

func recordRoutePrefix(prefixes map[string]bool, normPath string) {
	segs := strings.Split(strings.Trim(normPath, "/"), "/")
	if len(segs) > 0 && segs[0] != "" && segs[0] != "{}" {
		prefixes["/"+segs[0]] = true
	}
}

func extractURLPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		if u, err := url.Parse(trimmed); err == nil {
			return u.Path
		}
	}
	if idx := strings.Index(trimmed, "/"); idx >= 0 {
		return trimmed[idx:]
	}
	return ""
}

func normalizeRoutePath(raw string) string {
	if !strings.HasPrefix(raw, "/") {
		return ""
	}
	replaced := tmplExprSegRe.ReplaceAllString(raw, "{}")
	replaced = pyFormatSegRe.ReplaceAllString(replaced, "{}")
	segs := strings.Split(strings.Trim(replaced, "/"), "/")
	var clean []string
	for _, seg := range segs {
		if seg == "" {
			continue
		}
		if strings.HasPrefix(seg, ":") {
			clean = append(clean, "{}")
			continue
		}
		clean = append(clean, seg)
	}
	if len(clean) == 0 {
		return "/"
	}
	return "/" + strings.Join(clean, "/")
}

func joinRoutePrefix(prefix, rel string) string {
	p := cleanRoutePrefix(prefix)
	if p == "" {
		return rel
	}
	if strings.HasPrefix(rel, p+"/") || rel == p {
		return rel
	}
	return p + "/" + strings.TrimPrefix(rel, "/")
}

func cleanRoutePrefix(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" || trimmed == "/" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "/") {
		return "/" + trimmed
	}
	return trimmed
}

func canonicalHTTPMethod(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case httpMethodGET, httpMethodPOST, httpMethodPUT, httpMethodPATCH, httpMethodDELETE, httpMethodHEAD:
		return strings.ToUpper(strings.TrimSpace(raw))
	default:
		return ""
	}
}
