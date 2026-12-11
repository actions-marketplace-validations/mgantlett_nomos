package interproc

import (
	"fmt"
	"regexp"
)

var (
	internalFetchRe = regexp.MustCompile(`(?:fetch|axios\.(?:get|post|put|patch|delete)|requests\.(?:get|post|put|patch|delete)|httpx\.(?:get|post|put|patch|delete)|http\.(?:Get|Post|NewRequest))\s*\(\s*["'\x60](/api/[^"'\x60?\s]+)["'\x60]`)
	jsonVarAssignRe = regexp.MustCompile(`\b(?:const|let|var)\s+([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(?:await\s+)?[A-Za-z0-9_.]+\.json\s*\(`)
	pyJSONAssignRe  = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*[A-Za-z0-9_.]+\.json\s*\(`)
	propReadRe      = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\.([A-Za-z_][A-Za-z0-9_]*)\b`)
	builtinWireKeys = map[string]bool{
		"ok": true, "status": true, "error": true, "message": true, "detail": true,
		"length": true, "map": true, "filter": true, "forEach": true, "reduce": true,
		"find": true, "some": true, "every": true, "slice": true, "push": true,
		"then": true, "catch": true, "finally": true, "keys": true, "values": true,
		"entries": true, "toString": true, "valueOf": true, "hasOwnProperty": true,
		"json": true, "text": true, "blob": true, "headers": true, "get": true,
	}
)

// ScanWireConservation executes Probe 56 (wire_conservation): cross-language HTTP producer DTO
// to client consumer field conservation across all 12 languages.
func ScanWireConservation(idx *CorpusIndex) []Finding {
	routes := collectProducerRoutes(idx)
	if len(routes) == 0 {
		return nil
	}
	var findings []Finding
	for _, f := range idx.Files {
		findings = append(findings, scanFileWireConsumers(f, routes)...)
	}
	return sortFindings(findings)
}

func scanFileWireConsumers(f *IndexedFile, routes map[string]*RouteSchema) []Finding {
	var out []Finding
	for i, rawLine := range f.RawLines {
		m := internalFetchRe.FindStringSubmatch(rawLine)
		if len(m) < 2 {
			continue
		}
		norm := normalizeRoutePath(m[1])
		rs := routes[norm]
		if rs == nil || rs.DynamicSchema || len(rs.Fields) == 0 {
			continue
		}
		out = append(out, checkConsumerWindowFields(f, i, rs)...)
	}
	return out
}

func checkConsumerWindowFields(f *IndexedFile, fetchLineIdx int, rs *RouteSchema) []Finding {
	end := min(len(f.RawLines)-1, fetchLineIdx+18)
	varName := findDecodedJSONVar(f.RawLines, fetchLineIdx, end)
	if varName == "" {
		return nil
	}
	var out []Finding
	seen := make(map[string]bool)
	for i := fetchLineIdx + 1; i <= end; i++ {
		for _, pm := range propReadRe.FindAllStringSubmatch(f.Lines[i], -1) {
			if pm[1] != varName {
				continue
			}
			field := pm[2]
			if builtinWireKeys[field] || rs.Fields[field] || seen[field] {
				continue
			}
			seen[field] = true
			out = append(out, Finding{
				File: f.Path, Line: i + 1, Kind: "wire_field_drift", Symbol: rs.Route,
				Detail:  fmt.Sprintf("consumer reads field %q absent from producer DTO at %s:%d", field, rs.File, rs.Line),
				Witness: []string{rs.Route, field},
			})
		}
	}
	return out
}

func findDecodedJSONVar(lines []string, start, end int) string {
	for i := start; i <= end && i < len(lines); i++ {
		if m := jsonVarAssignRe.FindStringSubmatch(lines[i]); len(m) > 1 {
			return m[1]
		}
		if m := pyJSONAssignRe.FindStringSubmatch(lines[i]); len(m) > 1 {
			return m[1]
		}
	}
	return ""
}
