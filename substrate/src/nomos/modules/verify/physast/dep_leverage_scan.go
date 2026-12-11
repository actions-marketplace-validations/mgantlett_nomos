package physast

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

var (
	depJSImportSpecRe = regexp.MustCompile(`(?m)(?:from\s+["']([^"']+)["']|require\(\s*["']([^"']+)["']\s*\)|import\s+["']([^"']+)["'])`)
	depRustUseCrateRe = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?use\s+([A-Za-z_][A-Za-z0-9_]*)\s*::`)
	depCargoTomlKeyRe = regexp.MustCompile(`^\s*([A-Za-z0-9_-]+)\s*=`)
	depMaxSamples     = 3
)

type manifestDepSpec struct {
	ecosystem string
	manifest  string
	dep       string
}

type depFileImportSet struct {
	relFile string
	imports []string
}

type depFanInRow struct {
	eco         string
	manifest    string
	dep         string
	directFiles int
	impPkgs     int
	samples     []string
}

// ScanManifestDependencyFanIn discovers direct manifest dependencies and emits per-dependency import fan-in via emit.
// @intent polyglot_ast_gate_spec.md #XrayDependencyLeverage
func ScanManifestDependencyFanIn(absRoot string, files []string, emit func(eco, manifest, dep string, directFiles, impPkgs int, samples []string)) int {
	deps := discoverDirectManifestDeps(absRoot)
	if len(deps) == 0 {
		return 0
	}
	importsByEco := collectCorpusExternalImports(absRoot, files)
	rows := evaluateManifestDepFanIn(deps, importsByEco)
	for _, r := range rows {
		emit(r.eco, r.manifest, r.dep, r.directFiles, r.impPkgs, r.samples)
	}
	return len(rows)
}

func discoverDirectManifestDeps(absRoot string) []manifestDepSpec {
	var out []manifestDepSpec
	for _, relMod := range []string{"go.mod", "substrate/go.mod"} {
		out = append(out, parseGoModDirectDeps(absRoot, relMod)...)
	}
	out = append(out, parsePackageJSONDirectDeps(absRoot, "package.json")...)
	out = append(out, parseCargoTomlDirectDeps(absRoot, "Cargo.toml")...)
	return out
}

func parseGoModDirectDeps(absRoot, relManifest string) []manifestDepSpec {
	raw, err := os.ReadFile(filepath.Join(absRoot, filepath.FromSlash(relManifest)))
	if err != nil {
		return nil
	}
	var out []manifestDepSpec
	inRequireBlock := false
	for _, line := range strings.Split(string(raw), "\n") {
		inRequireBlock, out = stepGoModRequireLine(line, relManifest, inRequireBlock, out)
	}
	return out
}

func stepGoModRequireLine(line, relManifest string, inBlock bool, out []manifestDepSpec) (bool, []manifestDepSpec) {
	isIndirect := strings.Contains(line, "// indirect")
	if idx := strings.Index(line, "//"); idx >= 0 {
		line = line[:idx]
	}
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return inBlock, out
	}
	if strings.HasPrefix(trimmed, "require (") || trimmed == "require(" {
		return true, out
	}
	if inBlock && trimmed == ")" {
		return false, out
	}
	if isIndirect {
		return inBlock, out
	}
	if strings.HasPrefix(trimmed, "require ") {
		if fields := strings.Fields(strings.TrimPrefix(trimmed, "require ")); len(fields) >= 2 {
			out = append(out, manifestDepSpec{ecosystem: "go", manifest: relManifest, dep: fields[0]})
		}
		return inBlock, out
	}
	if inBlock {
		if fields := strings.Fields(trimmed); len(fields) >= 2 {
			out = append(out, manifestDepSpec{ecosystem: "go", manifest: relManifest, dep: fields[0]})
		}
	}
	return inBlock, out
}

func parsePackageJSONDirectDeps(absRoot, relManifest string) []manifestDepSpec {
	raw, err := os.ReadFile(filepath.Join(absRoot, filepath.FromSlash(relManifest)))
	if err != nil {
		return nil
	}
	var parsed struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if jErr := json.Unmarshal(raw, &parsed); jErr != nil || len(parsed.Dependencies) == 0 {
		return nil
	}
	names := make([]string, 0, len(parsed.Dependencies))
	for name := range parsed.Dependencies {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]manifestDepSpec, 0, len(names))
	for _, name := range names {
		out = append(out, manifestDepSpec{ecosystem: "npm", manifest: relManifest, dep: name})
	}
	return out
}

func parseCargoTomlDirectDeps(absRoot, relManifest string) []manifestDepSpec {
	raw, err := os.ReadFile(filepath.Join(absRoot, filepath.FromSlash(relManifest)))
	if err != nil {
		return nil
	}
	var out []manifestDepSpec
	inDeps := false
	for _, line := range strings.Split(string(raw), "\n") {
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inDeps = trimmed == "[dependencies]"
			continue
		}
		if inDeps {
			if m := depCargoTomlKeyRe.FindStringSubmatch(trimmed); len(m) == 2 {
				out = append(out, manifestDepSpec{ecosystem: "cargo", manifest: relManifest, dep: m[1]})
			}
		}
	}
	return out
}

func collectCorpusExternalImports(absRoot string, repoFiles []string) map[string][]depFileImportSet {
	byEco := map[string][]depFileImportSet{}
	sorted := append([]string(nil), repoFiles...)
	sort.Strings(sorted)
	for _, rel := range sorted {
		slash := filepath.ToSlash(rel)
		if isDepLeverageTestPath(slash) {
			continue
		}
		eco, imps := extractExternalImportsForFile(absRoot, slash)
		if eco != "" && len(imps) > 0 {
			byEco[eco] = append(byEco[eco], depFileImportSet{relFile: slash, imports: imps})
		}
	}
	return byEco
}

func isDepLeverageTestPath(relSlash string) bool {
	base := strings.ToLower(filepath.Base(relSlash))
	if strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	return strings.HasPrefix(relSlash, "tests/") || strings.Contains(relSlash, "/tests/") || strings.Contains(relSlash, "/__tests__/")
}

func extractExternalImportsForFile(absRoot, relSlash string) (string, []string) {
	fullPath := filepath.Join(absRoot, filepath.FromSlash(relSlash))
	if workspace.IsWebScriptOrSvelteExt(relSlash) {
		return "npm", extractDepJSImports(fullPath)
	}
	switch workspace.LanguageByExt(relSlash) {
	case "go":
		return "go", extractDepGoImports(fullPath)
	case "rust":
		return "cargo", extractDepRustImports(fullPath)
	default:
		return "", nil
	}
}

func extractDepGoImports(fullPath string) []string {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, fullPath, nil, parser.ImportsOnly)
	if err != nil || node == nil {
		return nil
	}
	out := make([]string, 0, len(node.Imports))
	for _, imp := range node.Imports {
		if imp.Path != nil {
			out = append(out, strings.Trim(imp.Path.Value, `"`))
		}
	}
	return out
}

func extractDepJSImports(fullPath string) []string {
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range depJSImportSpecRe.FindAllStringSubmatch(string(raw), -1) {
		for _, grp := range m[1:] {
			if grp != "" && !strings.HasPrefix(grp, ".") && !strings.HasPrefix(grp, "/") {
				out = append(out, grp)
			}
		}
	}
	return out
}

func extractDepRustImports(fullPath string) []string {
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range depRustUseCrateRe.FindAllStringSubmatch(string(raw), -1) {
		if len(m) == 2 {
			out = append(out, m[1])
		}
	}
	return out
}

func evaluateManifestDepFanIn(deps []manifestDepSpec, byEco map[string][]depFileImportSet) []depFanInRow {
	rows := make([]depFanInRow, 0, len(deps))
	for _, d := range deps {
		rows = append(rows, measureSingleDepFanIn(d, byEco[d.ecosystem]))
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].directFiles != rows[j].directFiles {
			return rows[i].directFiles < rows[j].directFiles
		}
		if rows[i].eco != rows[j].eco {
			return rows[i].eco < rows[j].eco
		}
		return rows[i].dep < rows[j].dep
	})
	return rows
}

func measureSingleDepFanIn(d manifestDepSpec, candidates []depFileImportSet) depFanInRow {
	pkgDirs := make(map[string]bool)
	var samples []string
	fileCount := 0
	for _, cand := range candidates {
		if fileImportsDependency(d.ecosystem, d.dep, cand.imports) {
			fileCount++
			pkgDirs[filepath.ToSlash(filepath.Dir(cand.relFile))] = true
			if len(samples) < depMaxSamples {
				samples = append(samples, cand.relFile)
			}
		}
	}
	return depFanInRow{eco: d.ecosystem, manifest: d.manifest, dep: d.dep, directFiles: fileCount, impPkgs: len(pkgDirs), samples: samples}
}

func fileImportsDependency(ecosystem, dep string, imports []string) bool {
	rustCrate := strings.ReplaceAll(dep, "-", "_")
	for _, imp := range imports {
		if ecosystem == "cargo" && imp == rustCrate {
			return true
		}
		if ecosystem != "cargo" && (imp == dep || strings.HasPrefix(imp, dep+"/")) {
			return true
		}
	}
	return false
}
