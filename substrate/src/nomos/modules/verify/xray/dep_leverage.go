// Package xray computes manifest dependency import fan-in telemetry without penalizing clean 1-package adapters.
// @intent polyglot_ast_gate_spec.md
package xray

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
	jsImportSpecRe  = regexp.MustCompile(`(?m)(?:from\s+["']([^"']+)["']|require\(\s*["']([^"']+)["']\s*\)|import\s+["']([^"']+)["'])`)
	rustUseCrateRe  = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?use\s+([A-Za-z_][A-Za-z0-9_]*)\s*::`)
	cargoTomlKeyRe  = regexp.MustCompile(`^\s*([A-Za-z0-9_-]+)\s*=`)
	maxSampleImport = 3
)

type manifestDepSpec struct {
	ecosystem string
	manifest  string
	dep       string
}

// ScanDependencyLeverage measures direct manifest dependency fan-in across non-test source files (@intent polyglot_ast_gate_spec.md #XrayDependencyLeverage).
func ScanDependencyLeverage(rootDir string, repoFiles []string) *XrayDependencyLeverage {
	absRoot, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		return nil
	}
	deps := discoverDirectManifestDeps(absRoot)
	if len(deps) == 0 {
		return nil
	}
	files := repoFiles
	if len(files) == 0 {
		files = collectNonTestPathsForLeverage(absRoot)
	}
	importsByEco := collectCorpusExternalImports(absRoot, files)
	items := evaluateManifestDepFanIn(deps, importsByEco)
	return summarizeDepLeverage(items)
}

func collectNonTestPathsForLeverage(absRoot string) []string {
	cands, err := collectRepositoryCandidates(absRoot, nil)
	if err != nil {
		return nil
	}
	var out []string
	for _, c := range cands {
		if !isTestPathForLeverage(c.relSlash) {
			out = append(out, c.relSlash)
		}
	}
	return out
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
		fields := strings.Fields(strings.TrimPrefix(trimmed, "require "))
		if len(fields) >= 2 {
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
			if m := cargoTomlKeyRe.FindStringSubmatch(trimmed); len(m) == 2 {
				out = append(out, manifestDepSpec{ecosystem: "cargo", manifest: relManifest, dep: m[1]})
			}
		}
	}
	return out
}

type fileImportSet struct {
	relFile string
	imports []string
}

func collectCorpusExternalImports(absRoot string, repoFiles []string) map[string][]fileImportSet {
	byEco := map[string][]fileImportSet{}
	sorted := append([]string(nil), repoFiles...)
	sort.Strings(sorted)
	for _, rel := range sorted {
		slash := filepath.ToSlash(rel)
		if isTestPathForLeverage(slash) {
			continue
		}
		eco, imps := extractExternalImportsForFile(absRoot, slash)
		if eco != "" && len(imps) > 0 {
			byEco[eco] = append(byEco[eco], fileImportSet{relFile: slash, imports: imps})
		}
	}
	return byEco
}

func isTestPathForLeverage(relSlash string) bool {
	base := strings.ToLower(filepath.Base(relSlash))
	if strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	return strings.HasPrefix(relSlash, "tests/") || strings.Contains(relSlash, "/tests/") || strings.Contains(relSlash, "/__tests__/")
}

func extractExternalImportsForFile(absRoot, relSlash string) (string, []string) {
	fullPath := filepath.Join(absRoot, filepath.FromSlash(relSlash))
	if workspace.IsWebScriptOrSvelteExt(relSlash) {
		return "npm", extractJSFileImports(fullPath)
	}
	switch workspace.LanguageByExt(relSlash) {
	case "go":
		return "go", extractGoFileImports(fullPath)
	case "rust":
		return "cargo", extractRustFileImports(fullPath)
	default:
		return "", nil
	}
}

func extractGoFileImports(fullPath string) []string {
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

func extractJSFileImports(fullPath string) []string {
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range jsImportSpecRe.FindAllStringSubmatch(string(raw), -1) {
		for _, grp := range m[1:] {
			if grp != "" && !strings.HasPrefix(grp, ".") && !strings.HasPrefix(grp, "/") {
				out = append(out, grp)
			}
		}
	}
	return out
}

func extractRustFileImports(fullPath string) []string {
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range rustUseCrateRe.FindAllStringSubmatch(string(raw), -1) {
		if len(m) == 2 {
			out = append(out, m[1])
		}
	}
	return out
}

func evaluateManifestDepFanIn(deps []manifestDepSpec, byEco map[string][]fileImportSet) []XrayDepLeverageItem {
	items := make([]XrayDepLeverageItem, 0, len(deps))
	for _, d := range deps {
		items = append(items, measureSingleDepFanIn(d, byEco[d.ecosystem]))
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].DirectImportFiles != items[j].DirectImportFiles {
			return items[i].DirectImportFiles < items[j].DirectImportFiles
		}
		if items[i].Ecosystem != items[j].Ecosystem {
			return items[i].Ecosystem < items[j].Ecosystem
		}
		return items[i].Dependency < items[j].Dependency
	})
	return items
}

func measureSingleDepFanIn(d manifestDepSpec, candidates []fileImportSet) XrayDepLeverageItem {
	pkgDirs := make(map[string]bool)
	var samples []string
	fileCount := 0
	for _, cand := range candidates {
		if fileImportsDependency(d.ecosystem, d.dep, cand.imports) {
			fileCount++
			pkgDirs[filepath.ToSlash(filepath.Dir(cand.relFile))] = true
			if len(samples) < maxSampleImport {
				samples = append(samples, cand.relFile)
			}
		}
	}
	return XrayDepLeverageItem{
		Ecosystem:         d.ecosystem,
		Manifest:          d.manifest,
		Dependency:        d.dep,
		DirectImportFiles: fileCount,
		ImportingPackages: len(pkgDirs),
		SampleImporters:   samples,
	}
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

func summarizeDepLeverage(items []XrayDepLeverageItem) *XrayDependencyLeverage {
	rep := &XrayDependencyLeverage{
		TotalDirectDeps: len(items),
		Items:           items,
	}
	for _, it := range items {
		if it.DirectImportFiles == 0 {
			rep.ZeroImportDeps++
		} else if it.ImportingPackages == 1 {
			rep.SingleSiteDeps++
		}
	}
	return rep
}
