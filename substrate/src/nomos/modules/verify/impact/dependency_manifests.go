// @intent go_ssot_and_json_schema_spec.md #DependencyPolicyConfig
package impact

import (
	"encoding/json"
	"regexp"
	"strings"
)

var (
	pyReqSplitRe    = regexp.MustCompile(`^([A-Za-z0-9._-]+)(?:\[[^\]]+\])?\s*(.*)$`)
	tomlQuotedValRe = regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
)

func newManifestDep(eco, manifest, name, spec string) ManifestDep {
	return ManifestDep{
		Ecosystem: eco,
		Manifest:  manifest,
		Name:      name,
		Spec:      strings.TrimSpace(spec),
	}
}

func parseManifestByEcosystem(eco, slashRel, content string) parsedManifest {
	if strings.TrimSpace(content) == "" {
		return parsedManifest{}
	}
	switch eco {
	case depEcoGo:
		return parsedManifest{deps: parseGoModDeps(slashRel, content)}
	case depEcoNode:
		return parsePackageJSONDeps(slashRel, content)
	case depEcoPython:
		if strings.HasSuffix(strings.ToLower(slashRel), ".toml") {
			return parsePyprojectTOMLDeps(slashRel, content)
		}
		return parsedManifest{deps: parseRequirementsTxtDeps(slashRel, content)}
	case depEcoRust:
		return parseCargoTOMLDeps(slashRel, content)
	default:
		return parsedManifest{}
	}
}

func parseGoModDeps(manifest, content string) []ManifestDep {
	var deps []ManifestDep
	inRequire := false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") || strings.Contains(line, "// indirect") {
			continue
		}
		if strings.HasPrefix(line, "require (") || line == "require(" {
			inRequire = true
			continue
		}
		if inRequire && line == ")" {
			inRequire = false
			continue
		}
		if dep, ok := parseGoModDirectiveLine(manifest, line, inRequire); ok {
			deps = append(deps, dep)
		}
	}
	return deps
}

func parseGoModDirectiveLine(manifest, line string, inRequire bool) (ManifestDep, bool) {
	if strings.HasPrefix(line, "replace ") && strings.Contains(line, "=>") {
		return parseGoModLocalReplace(manifest, line)
	}
	if !inRequire && !strings.HasPrefix(line, "require ") {
		return ManifestDep{}, false
	}
	fields := strings.Fields(strings.TrimPrefix(line, "require "))
	if len(fields) < 2 {
		return ManifestDep{}, false
	}
	return newManifestDep(depEcoGo, manifest, fields[0], fields[1]), true
}

func parseGoModLocalReplace(manifest, line string) (ManifestDep, bool) {
	parts := strings.SplitN(strings.TrimPrefix(line, "replace "), "=>", 2)
	left := strings.Fields(parts[0])
	right := strings.TrimSpace(parts[1])
	if len(left) == 0 || (!strings.HasPrefix(right, ".") && !strings.HasPrefix(right, "/")) {
		return ManifestDep{}, false
	}
	return newManifestDep(depEcoGo, manifest, left[0], "file:"+right), true
}

func parsePackageJSONDeps(manifest, content string) parsedManifest {
	var doc map[string]any
	if err := json.Unmarshal([]byte(content), &doc); err != nil || doc == nil {
		return parsedManifest{}
	}
	license := ""
	if rawLic, ok := doc["license"].(string); ok {
		license = strings.TrimSpace(rawLic)
	}
	var deps []ManifestDep
	for _, sec := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		m, ok := doc[sec].(map[string]any)
		if !ok {
			continue
		}
		for name, rawVal := range m {
			spec := ""
			if s, sOK := rawVal.(string); sOK {
				spec = s
			}
			deps = append(deps, newManifestDep(depEcoNode, manifest, name, spec))
		}
	}
	return parsedManifest{deps: deps, license: license}
}

func parseRequirementsTxtDeps(manifest, content string) []ManifestDep {
	var deps []ManifestDep
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if line == "" || strings.HasPrefix(line, "-r ") || strings.HasPrefix(line, "--") {
			continue
		}
		if hasAnyPrefixFold(line, "git+", "http://", "https://") {
			deps = append(deps, newManifestDep(depEcoPython, manifest, line, line))
			continue
		}
		if m := pyReqSplitRe.FindStringSubmatch(line); len(m) == 3 {
			deps = append(deps, newManifestDep(depEcoPython, manifest, m[1], m[2]))
		}
	}
	return deps
}

func parsePyprojectTOMLDeps(manifest, content string) parsedManifest {
	var deps []ManifestDep
	license, section, inArray := "", "", false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if line == "" {
			continue
		}
		if nextSec, ok := parseTOMLSectionHeader(line); ok {
			section, inArray = nextSec, false
			continue
		}
		var parsed []ManifestDep
		license, inArray, parsed = parsePyprojectLine(manifest, section, line, license, inArray)
		deps = append(deps, parsed...)
	}
	return parsedManifest{deps: deps, license: license}
}

func parsePyprojectLine(
	manifest, section, line, curLicense string,
	inArray bool,
) (string, bool, []ManifestDep) {
	if section == "project" && strings.HasPrefix(line, "license") && strings.Contains(line, "=") {
		return extractFirstTOMLQuoted(line), inArray, nil
	}
	if section == "project" && strings.HasPrefix(line, "dependencies") && strings.Contains(line, "[") {
		return curLicense, !strings.Contains(line, "]"), parsePEP621ArrayLine(manifest, line)
	}
	if inArray {
		return curLicense, !strings.Contains(line, "]"), parsePEP621ArrayLine(manifest, line)
	}
	if section == "tool.poetry.dependencies" && strings.Contains(line, "=") {
		k, v := splitTOMLKeyVal(line)
		if k != "" && !strings.EqualFold(k, depEcoPython) {
			return curLicense, false, []ManifestDep{newManifestDep(depEcoPython, manifest, k, v)}
		}
	}
	return curLicense, inArray, nil
}

func parsePEP621ArrayLine(manifest, line string) []ManifestDep {
	var out []ManifestDep
	for _, m := range tomlQuotedValRe.FindAllStringSubmatch(line, -1) {
		val := strings.TrimSpace(firstNonEmptyMatch(m[1], m[2]))
		if rm := pyReqSplitRe.FindStringSubmatch(val); len(rm) == 3 {
			out = append(out, newManifestDep(depEcoPython, manifest, rm[1], rm[2]))
		}
	}
	return out
}

func parseCargoTOMLDeps(manifest, content string) parsedManifest {
	var deps []ManifestDep
	license, section := "", ""
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if line == "" {
			continue
		}
		if nextSec, ok := parseTOMLSectionHeader(line); ok {
			section = nextSec
			continue
		}
		if section == "package" && strings.HasPrefix(line, "license") && strings.Contains(line, "=") {
			license = extractFirstTOMLQuoted(line)
			continue
		}
		if isCargoDepSection(section) && strings.Contains(line, "=") {
			if k, v := splitTOMLKeyVal(line); k != "" {
				deps = append(deps, newManifestDep(depEcoRust, manifest, k, v))
			}
		}
	}
	return parsedManifest{deps: deps, license: license}
}

func parseTOMLSectionHeader(line string) (string, bool) {
	if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
		return strings.ToLower(strings.Trim(line, "[] ")), true
	}
	return "", false
}

func isCargoDepSection(sec string) bool {
	return sec == "dependencies" || sec == "dev-dependencies" || sec == "build-dependencies" || sec == "workspace.dependencies"
}

func splitTOMLKeyVal(line string) (string, string) {
	parts := strings.SplitN(line, "=", 2)
	if len(parts) != 2 {
		return "", ""
	}
	key := strings.Trim(strings.TrimSpace(parts[0]), `"'`)
	val := strings.TrimSpace(parts[1])
	if strings.HasPrefix(val, "{") {
		return key, val
	}
	return key, strings.Trim(val, `"'`)
}

func extractFirstTOMLQuoted(line string) string {
	parts := strings.SplitN(line, "=", 2)
	if len(parts) != 2 {
		return ""
	}
	if m := tomlQuotedValRe.FindStringSubmatch(parts[1]); len(m) == 3 {
		return strings.TrimSpace(firstNonEmptyMatch(m[1], m[2]))
	}
	return ""
}

func firstNonEmptyMatch(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func hasAnyPrefixFold(s string, prefixes ...string) bool {
	lower := strings.ToLower(s)
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}
