// Package xray resolves package.json manifest entrypoints across polyglot workspaces.
package xray

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	scriptPathTokRe = regexp.MustCompile(`([A-Za-z0-9_./-]+\.(?:js|mjs|cjs|ts|tsx|svelte|py|rb|go))`)
	htmlModuleSrcRe = regexp.MustCompile(`(?i)\bsrc\s*=\s*["']([^"']+\.(?:ts|tsx|js|mjs|svelte))["']`)
)

type jsWorkspacePkg struct {
	dir       string
	entries   []string
	exportMap map[string][]string
}

func collectUniqueAncestorDirs(fileSet map[string]bool) []string {
	seenDir := map[string]bool{".": true}
	dirs := []string{"."}
	for f := range fileSet {
		for cur := path.Dir(f); cur != "." && cur != "" && !seenDir[cur]; cur = path.Dir(cur) {
			seenDir[cur] = true
			dirs = append(dirs, cur)
		}
	}
	return dirs
}

func discoverManifestEntrypoints(absRoot string, fileSet map[string]bool) map[string]bool {
	roots := make(map[string]bool)
	for _, dir := range collectUniqueAncestorDirs(fileSet) {
		collectPackageJSONEntrypoints(absRoot, dir, fileSet, roots)
		collectViteAndHTMLEntrypoints(absRoot, dir, fileSet, roots)
	}
	return roots
}

func collectViteAndHTMLEntrypoints(absRoot, relDir string, fileSet, roots map[string]bool) {
	dirPath := filepath.Join(absRoot, filepath.FromSlash(relDir))
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		lo := strings.ToLower(ent.Name())
		isViteCfg := strings.HasPrefix(lo, "vite") && strings.Contains(lo, ".config.")
		isHTML := strings.HasSuffix(lo, ".html")
		if !isViteCfg && !isHTML {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(dirPath, ent.Name()))
		if rErr != nil || len(raw) > 256*1024 {
			continue
		}
		scanManifestSourceTokens(relDir, string(raw), isHTML, fileSet, roots)
	}
}

func scanManifestSourceTokens(relDir, text string, isHTML bool, fileSet, roots map[string]bool) {
	re := scriptPathTokRe
	if isHTML {
		re = htmlModuleSrcRe
	}
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			cand := strings.TrimPrefix(strings.TrimSpace(m[1]), "/")
			resolveManifestCandidate(relDir, cand, fileSet, roots)
		}
	}
}

func indexJSWorkspacePackages(absRoot string, fileSet map[string]bool) map[string]jsWorkspacePkg {
	pkgs := make(map[string]jsWorkspacePkg)
	for _, dir := range collectUniqueAncestorDirs(fileSet) {
		name, pkg, ok := parseJSWorkspacePackage(absRoot, dir)
		if ok {
			pkgs[name] = pkg
		}
	}
	return pkgs
}

func parseJSWorkspacePackage(absRoot, relDir string) (string, jsWorkspacePkg, bool) {
	pkgPath := filepath.Join(absRoot, filepath.FromSlash(relDir), "package.json")
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return "", jsWorkspacePkg{}, false
	}
	var parsed struct {
		Name    string          `json:"name"`
		Main    string          `json:"main"`
		Module  string          `json:"module"`
		Svelte  string          `json:"svelte"`
		Exports json.RawMessage `json:"exports"`
	}
	if json.Unmarshal(raw, &parsed) != nil || strings.TrimSpace(parsed.Name) == "" {
		return "", jsWorkspacePkg{}, false
	}
	exportMap := parsePackageExportsMap(parsed.Exports)
	entries := []string{parsed.Main, parsed.Module, parsed.Svelte}
	entries = append(entries, exportMap["."]...)
	return strings.TrimSpace(parsed.Name), jsWorkspacePkg{
		dir:       relDir,
		entries:   entries,
		exportMap: exportMap,
	}, true
}

func parsePackageExportsMap(raw json.RawMessage) map[string][]string {
	out := make(map[string][]string)
	if len(raw) == 0 {
		return out
	}
	var single string
	if json.Unmarshal(raw, &single) == nil && single != "" {
		out["."] = []string{single}
		return out
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return out
	}
	for k, v := range obj {
		leaves := extractJSONStringLeaves(v)
		if len(leaves) == 0 {
			continue
		}
		if strings.HasPrefix(k, ".") {
			out[k] = append(out[k], leaves...)
		} else {
			out["."] = append(out["."], leaves...)
		}
	}
	return out
}

func resolveJSWorkspaceImport(rawImp string, pkgs map[string]jsWorkspacePkg, fileSet map[string]bool) []string {
	if len(pkgs) == 0 {
		return nil
	}
	pkgName, subPath := splitJSPackageSpecifier(strings.TrimSpace(rawImp))
	pkg, ok := pkgs[pkgName]
	if !ok {
		return nil
	}
	cands := buildWorkspaceImportCandidates(pkg, subPath)
	return matchPathCandidates(cands, fileSet)
}

func splitJSPackageSpecifier(spec string) (string, string) {
	if spec == "" || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") {
		return "", ""
	}
	parts := strings.Split(spec, "/")
	if strings.HasPrefix(spec, "@") {
		if len(parts) < 2 {
			return "", ""
		}
		return parts[0] + "/" + parts[1], strings.Join(parts[2:], "/")
	}
	return parts[0], strings.Join(parts[1:], "/")
}

func buildWorkspaceImportCandidates(pkg jsWorkspacePkg, subPath string) []string {
	var rawTargets []string
	if subPath == "" {
		rawTargets = append(rawTargets, pkg.entries...)
		rawTargets = append(rawTargets, "./src/index", "./index")
	} else {
		rawTargets = append(rawTargets, matchWorkspaceExportTargets(pkg.exportMap, subPath)...)
		rawTargets = append(rawTargets, "./src/"+subPath, "./"+subPath)
	}
	out := make([]string, 0, len(rawTargets)*2)
	for _, t := range rawTargets {
		out = append(out, expandPackageTargetVariants(pkg.dir, t)...)
	}
	return out
}

func matchWorkspaceExportTargets(exportMap map[string][]string, subPath string) []string {
	var out []string
	if exact := exportMap["./"+subPath]; len(exact) > 0 {
		out = append(out, exact...)
	}
	for key, targets := range exportMap {
		if !strings.HasSuffix(key, "/*") {
			continue
		}
		prefix := strings.TrimPrefix(strings.TrimSuffix(key, "*"), "./")
		if prefix != "" && !strings.HasPrefix(subPath, prefix) {
			continue
		}
		rest := strings.TrimPrefix(subPath, prefix)
		for _, tmpl := range targets {
			out = append(out, strings.Replace(tmpl, "*", rest, 1))
		}
	}
	return out
}

func expandPackageTargetVariants(relDir, cand string) []string {
	clean := strings.TrimSpace(cand)
	if clean == "" || strings.Contains(clean, "*") {
		return nil
	}
	joined := clean
	if relDir != "." && relDir != "" {
		joined = path.Join(relDir, clean)
	}
	joined = strings.TrimPrefix(path.Clean(joined), "./")
	variants := []string{joined, stripTypeScriptJSExt(joined)}
	if strings.Contains(joined, "dist/") || strings.Contains(joined, "build/") {
		srcSwap := strings.Replace(strings.Replace(joined, "dist/", "src/", 1), "build/", "src/", 1)
		variants = append(variants, srcSwap, stripTypeScriptJSExt(srcSwap))
	}
	return variants
}

func collectPackageJSONEntrypoints(absRoot, relDir string, fileSet, roots map[string]bool) {
	pkgPath := filepath.Join(absRoot, filepath.FromSlash(relDir), "package.json")
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return
	}
	var parsed struct {
		Main    string            `json:"main"`
		Module  string            `json:"module"`
		Types   string            `json:"types"`
		Svelte  string            `json:"svelte"`
		Bin     json.RawMessage   `json:"bin"`
		Exports json.RawMessage   `json:"exports"`
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return
	}
	candidates := []string{parsed.Main, parsed.Module, parsed.Types, parsed.Svelte}
	candidates = append(candidates, extractJSONStringLeaves(parsed.Bin)...)
	candidates = append(candidates, extractJSONStringLeaves(parsed.Exports)...)
	candidates = append(candidates, extractScriptFileTokens(parsed.Scripts)...)
	for _, c := range candidates {
		resolveManifestCandidate(relDir, c, fileSet, roots)
	}
}

func extractScriptFileTokens(scripts map[string]string) []string {
	var out []string
	for _, cmd := range scripts {
		for _, m := range scriptPathTokRe.FindAllStringSubmatch(cmd, -1) {
			if len(m) > 1 {
				out = append(out, m[1])
			}
		}
	}
	return out
}

func extractJSONStringLeaves(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return []string{s}
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) == nil {
		var out []string
		for _, v := range m {
			out = append(out, extractJSONStringLeaves(v)...)
		}
		return out
	}
	return nil
}

func resolveManifestCandidate(relDir, cand string, fileSet, roots map[string]bool) {
	clean := strings.TrimSpace(cand)
	if clean == "" {
		return
	}
	joined := clean
	if relDir != "." && relDir != "" {
		joined = path.Join(relDir, clean)
	}
	joined = strings.TrimPrefix(path.Clean(joined), "./")
	variants := []string{joined, stripTypeScriptJSExt(joined)}
	if strings.Contains(joined, "dist/") || strings.Contains(joined, "build/") {
		srcSwap := strings.Replace(strings.Replace(joined, "dist/", "src/", 1), "build/", "src/", 1)
		variants = append(variants, srcSwap, stripTypeScriptJSExt(srcSwap))
	}
	for _, v := range variants {
		for _, suf := range sourceExtsTry {
			probe := strings.TrimPrefix(path.Clean(v+suf), "./")
			if fileSet[probe] {
				roots[probe] = true
			}
		}
	}
}
