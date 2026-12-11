package physast

import (
	"fmt"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// StabilityGradientFinding describes a directional bedrock-to-volatile package import inversion (#StabilityGradientFinding).
type StabilityGradientFinding struct {
	File              string  `json:"file"`
	CallerPkg         string  `json:"caller_pkg"`
	CalleePkg         string  `json:"callee_pkg"`
	CallerInstability float64 `json:"caller_instability"`
	CalleeInstability float64 `json:"callee_instability"`
	DeltaI            float64 `json:"delta_i"`
}

type pkgImportGraph struct {
	pkgDirs  map[string]bool
	outEdges map[string]map[string]string
	inEdges  map[string]map[string]bool
}

var (
	relJSImportRe    = regexp.MustCompile(`(?m)(?:from\s+["']([^"']+)["']|require\(\s*["']([^"']+)["']\s*\)|import\s+["']([^"']+)["'])`)
	pyFromImportRe   = regexp.MustCompile(`(?m)^\s*from\s+(\.+[A-Za-z0-9_.]*|[A-Za-z_][A-Za-z0-9_.]*)\s+import\b|^\s*import\s+([A-Za-z_][A-Za-z0-9_.]*)`)
	rustModImportRe  = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?use\s+(?:crate|super)::([A-Za-z0-9_:]+)`)
	cIncludeQuoteRe  = regexp.MustCompile(`(?m)^\s*#include\s+"([^"]+)"`)
	rbReqRelRe       = regexp.MustCompile(`(?m)\brequire_relative\s+["']([^"']+)["']`)
	jvmUseImportRe   = regexp.MustCompile(`(?m)^\s*(?:import|using|use)\s+([A-Za-z0-9_.\\]+)`)
)

// ScanCorpusStabilityGradient computes directional package instability across 12 languages and flags bedrock-to-volatile inversions (@intent polyglot_ast_gate_spec.md #StabilityGradientFinding).
func ScanCorpusStabilityGradient(sources map[string][]byte) []StabilityGradientFinding {
	if len(sources) == 0 {
		return nil
	}
	g := buildPackageImportGraph(sources)
	instability := make(map[string]float64, len(g.pkgDirs))
	fanIn := make(map[string]int, len(g.pkgDirs))
	fanOut := make(map[string]int, len(g.pkgDirs))
	for pkg := range g.pkgDirs {
		fi, fo := len(g.inEdges[pkg]), len(g.outEdges[pkg])
		fanIn[pkg], fanOut[pkg] = fi, fo
		if fi+fo > 0 {
			instability[pkg] = float64(fo) / float64(fi+fo)
		}
	}
	var out []StabilityGradientFinding
	for callerPkg, callees := range g.outEdges {
		if fanIn[callerPkg] < 5 || instability[callerPkg] > 0.25 {
			continue
		}
		for calleePkg, sampleFile := range callees {
			if strings.HasPrefix(calleePkg, callerPkg+"/") {
				continue
			}
			if fanIn[calleePkg] <= 1 && fanOut[calleePkg] >= 4 && instability[calleePkg] >= 0.80 {
				delta := instability[calleePkg] - instability[callerPkg]
				if delta >= 0.55 {
					out = append(out, StabilityGradientFinding{
						File: sampleFile, CallerPkg: callerPkg, CalleePkg: calleePkg,
						CallerInstability: instability[callerPkg], CalleeInstability: instability[calleePkg], DeltaI: delta,
					})
				}
			}
		}
	}
	sortStabilityFindings(out)
	return out
}

// FormatStabilityGradientFinding formats a StabilityGradientFinding for gate diagnostics.
func FormatStabilityGradientFinding(f StabilityGradientFinding) string {
	return fmt.Sprintf("%s: inverted_stability_gradient %s (I=%.2f) -> %s (I=%.2f, dI=+%.2f)",
		f.File, f.CallerPkg, f.CallerInstability, f.CalleePkg, f.CalleeInstability, f.DeltaI)
}

func buildPackageImportGraph(sources map[string][]byte) *pkgImportGraph {
	g := &pkgImportGraph{
		pkgDirs:  make(map[string]bool),
		outEdges: make(map[string]map[string]string),
		inEdges:  make(map[string]map[string]bool),
	}
	dirBySuffix := make(map[string]string)
	for _, rel := range polyast.SortedSourceKeys(sources) {
		if polyast.IsPhysicsTestFile(rel) || !polyast.IsCodeFamilyLanguage(polyast.DetectLanguage(rel)) {
			continue
		}
		dir := polyast.DirOfSlashPath(filepath.ToSlash(filepath.Clean(rel)))
		if dir == "" {
			dir = "."
		}
		g.pkgDirs[dir] = true
		registerDirSuffixes(dir, dirBySuffix)
	}
	type fileImportEdges struct {
		callerDir string
		slash     string
		callees   []string
	}
	perFile := mapCodeSourcesParallel(sources, func(rel, lang string, data []byte) fileImportEdges {
		slash := filepath.ToSlash(filepath.Clean(rel))
		callerDir := polyast.DirOfSlashPath(slash)
		if callerDir == "" {
			callerDir = "."
		}
		return fileImportEdges{
			callerDir: callerDir,
			slash:     slash,
			callees:   resolveFileImportedDirs(slash, callerDir, lang, data, g.pkgDirs, dirBySuffix),
		}
	})
	for _, item := range perFile {
		for _, calleeDir := range item.callees {
			if calleeDir == "" || calleeDir == item.callerDir {
				continue
			}
			recordPkgEdge(g, item.callerDir, calleeDir, item.slash)
		}
	}
	return g
}

func registerDirSuffixes(dir string, bySuffix map[string]string) {
	parts := strings.Split(dir, "/")
	for i := range parts {
		suf := strings.Join(parts[i:], "/")
		if prev, exists := bySuffix[suf]; !exists {
			bySuffix[suf] = dir
		} else if prev != dir {
			bySuffix[suf] = ""
		}
	}
}

func recordPkgEdge(g *pkgImportGraph, caller, callee, file string) {
	if g.outEdges[caller] == nil {
		g.outEdges[caller] = make(map[string]string)
	}
	if _, exists := g.outEdges[caller][callee]; !exists {
		g.outEdges[caller][callee] = file
	}
	if g.inEdges[callee] == nil {
		g.inEdges[callee] = make(map[string]bool)
	}
	g.inEdges[callee][caller] = true
}

func resolveFileImportedDirs(rel, callerDir, lang string, content []byte, pkgDirs map[string]bool, bySuffix map[string]string) []string {
	if lang == "go" {
		return resolveGoImportedDirs(content, pkgDirs, bySuffix)
	}
	raw := string(content)
	switch lang {
	case "typescript", "javascript", "svelte":
		return resolveWebImportedDirs(callerDir, raw, pkgDirs, bySuffix)
	case "python":
		return resolvePythonImportedDirs(callerDir, raw, pkgDirs, bySuffix)
	case "rust":
		return resolveRustImportedDirs(raw, pkgDirs, bySuffix)
	case "c", "cpp":
		return resolveRelativePatternDirs(callerDir, raw, cIncludeQuoteRe, pkgDirs)
	case "ruby":
		return resolveRelativePatternDirs(callerDir, raw, rbReqRelRe, pkgDirs)
	default:
		return resolveJVMOrPHPImportedDirs(raw, pkgDirs, bySuffix)
	}
}

func resolveGoImportedDirs(content []byte, pkgDirs map[string]bool, bySuffix map[string]string) []string {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "", content, parser.ImportsOnly)
	if err != nil || node == nil {
		return nil
	}
	var out []string
	for _, imp := range node.Imports {
		if imp.Path == nil {
			continue
		}
		impPath := strings.Trim(imp.Path.Value, `"`)
		if matched := matchLongestDirSuffix(impPath, pkgDirs, bySuffix); matched != "" {
			out = append(out, matched)
		}
	}
	return out
}

func resolveWebImportedDirs(callerDir, raw string, pkgDirs map[string]bool, bySuffix map[string]string) []string {
	var out []string
	for _, m := range relJSImportRe.FindAllStringSubmatch(raw, -1) {
		spec := firstNonEmptyGroup(m[1:])
		if spec == "" {
			continue
		}
		if strings.HasPrefix(spec, ".") {
			joined := path.Clean(path.Join(callerDir, spec))
			if dir := resolveCandidatePkgDir(joined, pkgDirs); dir != "" {
				out = append(out, dir)
			}
			continue
		}
		clean := strings.TrimPrefix(strings.TrimPrefix(spec, "$lib/"), "@/")
		if matched := matchLongestDirSuffix(clean, pkgDirs, bySuffix); matched != "" {
			out = append(out, matched)
		}
	}
	return out
}

func resolvePythonImportedDirs(callerDir, raw string, pkgDirs map[string]bool, bySuffix map[string]string) []string {
	var out []string
	for _, m := range pyFromImportRe.FindAllStringSubmatch(raw, -1) {
		spec := firstNonEmptyGroup(m[1:])
		if spec == "" {
			continue
		}
		if strings.HasPrefix(spec, ".") {
			dots := len(spec) - len(strings.TrimLeft(spec, "."))
			rest := strings.ReplaceAll(spec[dots:], ".", "/")
			base := callerDir
			for i := 1; i < dots; i++ {
				base = path.Dir(base)
			}
			if dir := resolveCandidatePkgDir(path.Clean(path.Join(base, rest)), pkgDirs); dir != "" {
				out = append(out, dir)
			}
			continue
		}
		slash := strings.ReplaceAll(spec, ".", "/")
		if matched := matchLongestDirSuffix(slash, pkgDirs, bySuffix); matched != "" {
			out = append(out, matched)
		}
	}
	return out
}

func resolveRustImportedDirs(raw string, pkgDirs map[string]bool, bySuffix map[string]string) []string {
	var out []string
	for _, m := range rustModImportRe.FindAllStringSubmatch(raw, -1) {
		slash := strings.ReplaceAll(m[1], "::", "/")
		if matched := matchLongestDirSuffix(slash, pkgDirs, bySuffix); matched != "" {
			out = append(out, matched)
		}
	}
	return out
}

func resolveRelativePatternDirs(callerDir, raw string, re *regexp.Regexp, pkgDirs map[string]bool) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(raw, -1) {
		if dir := resolveCandidatePkgDir(path.Clean(path.Join(callerDir, m[1])), pkgDirs); dir != "" {
			out = append(out, dir)
		}
	}
	return out
}

func resolveJVMOrPHPImportedDirs(raw string, pkgDirs map[string]bool, bySuffix map[string]string) []string {
	var out []string
	for _, m := range jvmUseImportRe.FindAllStringSubmatch(raw, -1) {
		slash := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(m[1], "\\", "/"), ".", "/"))
		if matched := matchLongestDirSuffix(slash, pkgDirs, bySuffix); matched != "" {
			out = append(out, matched)
		}
	}
	return out
}

func resolveCandidatePkgDir(candidate string, pkgDirs map[string]bool) string {
	if pkgDirs[candidate] {
		return candidate
	}
	if parent := path.Dir(candidate); pkgDirs[parent] {
		return parent
	}
	return ""
}

func matchLongestDirSuffix(impPath string, pkgDirs map[string]bool, bySuffix map[string]string) string {
	if pkgDirs[impPath] {
		return impPath
	}
	parts := strings.Split(strings.Trim(impPath, "/"), "/")
	for i := 0; i < len(parts); i++ {
		suf := strings.Join(parts[i:], "/")
		if dir := bySuffix[suf]; dir != "" {
			return dir
		}
		if i < len(parts)-1 {
			parentSuf := strings.Join(parts[i:len(parts)-1], "/")
			if dir := bySuffix[parentSuf]; dir != "" {
				return dir
			}
		}
	}
	return ""
}

func firstNonEmptyGroup(groups []string) string {
	for _, g := range groups {
		if g != "" {
			return g
		}
	}
	return ""
}

func sortStabilityFindings(findings []StabilityGradientFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].CallerPkg != findings[j].CallerPkg {
			return findings[i].CallerPkg < findings[j].CallerPkg
		}
		return findings[i].CalleePkg < findings[j].CalleePkg
	})
}
