// Package xray implements polyglot namespace, package, autoload, and header-unit topology resolution.
package xray

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

var (
	pyRelFromListRe  = regexp.MustCompile(`(?m)^\s*from\s+(\.+)\s+import\s+([A-Za-z0-9_,\s]+)`)
	rubyAutoloadRe   = regexp.MustCompile(`(?m)^\s*(?:autoload|register|helpers)\s+:[A-Za-z0-9_]+\s*,\s*['"]([^'"]+)['"]`)
	jvmPackageDeclRe = regexp.MustCompile(`(?m)^\s*package\s+([A-Za-z0-9_.]+)`)
	csNamespaceRe    = regexp.MustCompile(`(?m)^\s*namespace\s+([A-Za-z0-9_.]+)`)
	springAnnotRe    = regexp.MustCompile(`@(?:SpringBootApplication|RestController|Controller|Service|Repository|Component|Configuration|Bean|Scheduled)\b`)
	railsAppDirs     = map[string]bool{
		"models": true, "controllers": true, "jobs": true,
		"mailers": true, "helpers": true, "channels": true,
	}
)

type polyglotTopologyIndex struct {
	rubyLibRoots []string
	jvmPkgFiles  map[string][]string
	csNsFiles    map[string][]string
	php          *phpTopologyIndex
	hasRailsApp  bool
}

func buildPolyglotTopologyIndex(in topologyBuildInput, files []string) *polyglotTopologyIndex {
	pidx := &polyglotTopologyIndex{
		jvmPkgFiles: make(map[string][]string),
		csNsFiles:   make(map[string][]string),
		php:         buildPHPTopologyIndex(in.absRoot, in, files),
	}
	libSeen := make(map[string]bool)
	for _, f := range files {
		src := in.nonTestSources[f]
		ext := strings.ToLower(path.Ext(f))
		switch ext {
		case ".rb":
			recordRubyMetadata(f, libSeen, pidx)
		case ".java", ".kt", ".kts":
			if m := jvmPackageDeclRe.FindSubmatch(src); len(m) > 1 {
				pkg := string(m[1])
				pidx.jvmPkgFiles[pkg] = append(pidx.jvmPkgFiles[pkg], f)
			}
		case ".cs":
			if m := csNamespaceRe.FindSubmatch(src); len(m) > 1 {
				ns := string(m[1])
				pidx.csNsFiles[ns] = append(pidx.csNsFiles[ns], f)
			}
		}
	}
	return pidx
}

func recordRubyMetadata(rel string, libSeen map[string]bool, pidx *polyglotTopologyIndex) {
	if seg := findEnclosingSegmentPrefix(path.Dir(rel), "lib"); seg != "" && !libSeen[seg] {
		libSeen[seg] = true
		pidx.rubyLibRoots = append(pidx.rubyLibRoots, seg)
	}
	if strings.HasPrefix(rel, "app/") || strings.Contains(rel, "/app/") {
		pidx.hasRailsApp = true
	}
}

func appendLanguageExtraImports(rel string, imports []string, src []byte) []string {
	if workspace.IsJSConfigFilePath(rel) {
		return appendBundlerConfigImports(imports, src)
	}
	switch strings.ToLower(path.Ext(rel)) {
	case ".rs":
		return appendRustModImports(rel, imports, src)
	case ".py":
		return appendPythonRelFromListImports(imports, src)
	case ".rb":
		return appendRubyAutoloadImports(imports, src)
	case ".php", ".phtml":
		return appendPHPExtraImports(imports, src)
	default:
		return imports
	}
}

func appendPythonRelFromListImports(imports []string, src []byte) []string {
	for _, m := range pyRelFromListRe.FindAllStringSubmatch(string(src), -1) {
		if len(m) < 3 {
			continue
		}
		dots := m[1]
		for _, tok := range strings.Split(m[2], ",") {
			name := strings.Fields(strings.TrimSpace(tok))
			if len(name) > 0 && name[0] != "" && name[0] != "*" {
				imports = append(imports, dots+name[0])
			}
		}
	}
	return imports
}

func appendRubyAutoloadImports(imports []string, src []byte) []string {
	for _, m := range rubyAutoloadRe.FindAllStringSubmatch(string(src), -1) {
		if len(m) > 1 && m[1] != "" {
			imports = append(imports, m[1])
		}
	}
	return imports
}

func resolvePythonImportCandidates(relFile, rawImp string) []string {
	trimmed := strings.TrimSpace(rawImp)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, ".") {
		return resolvePythonRelativeCandidates(path.Dir(relFile), trimmed)
	}
	slashed := strings.ReplaceAll(trimmed, ".", "/")
	cands := []string{slashed, path.Join("src", slashed)}
	if srcPre := findEnclosingSegmentPrefix(path.Dir(relFile), "src"); srcPre != "" {
		cands = append(cands, path.Join(srcPre, slashed))
	}
	return cands
}

func resolvePythonRelativeCandidates(relDir, trimmed string) []string {
	dots := 0
	for dots < len(trimmed) && trimmed[dots] == '.' {
		dots++
	}
	baseDir := relDir
	for i := 1; i < dots; i++ {
		if baseDir == "." || baseDir == "" {
			break
		}
		baseDir = path.Dir(baseDir)
	}
	rest := strings.TrimPrefix(trimmed[dots:], ".")
	if rest == "" {
		return []string{baseDir}
	}
	sub := strings.ReplaceAll(rest, ".", "/")
	if baseDir == "." || baseDir == "" {
		return []string{sub}
	}
	return []string{path.Join(baseDir, sub)}
}

func resolveRubyImportCandidates(relFile, rawImp string, libRoots []string) []string {
	trimmed := strings.TrimSpace(rawImp)
	if trimmed == "" {
		return nil
	}
	relDir := path.Dir(relFile)
	cands := []string{path.Clean(path.Join(relDir, trimmed)), trimmed, path.Join("lib", trimmed)}
	for _, root := range libRoots {
		cands = append(cands, path.Join(root, trimmed))
	}
	return cands
}

func resolveJVMOrCSharpImports(relFile, rawImp string, idx *topologyIndexMaps) []string {
	trimmed := strings.TrimSpace(rawImp)
	if trimmed == "" || idx.poly == nil {
		return nil
	}
	ext := strings.ToLower(path.Ext(relFile))
	if ext == ".cs" {
		if files := idx.poly.csNsFiles[trimmed]; len(files) > 0 {
			return append([]string(nil), files...)
		}
		return nil
	}
	if files := idx.poly.jvmPkgFiles[trimmed]; len(files) > 0 {
		return append([]string(nil), files...)
	}
	if dot := strings.LastIndex(trimmed, "."); dot > 0 {
		pkg := trimmed[:dot]
		cls := trimmed[dot+1:]
		if files := idx.poly.jvmPkgFiles[pkg]; len(files) > 0 {
			if matched := filterFilesByStem(files, cls); len(matched) > 0 {
				return matched
			}
			return append([]string(nil), files...)
		}
	}
	return nil
}

func filterFilesByStem(files []string, stem string) []string {
	var out []string
	for _, f := range files {
		base := strings.TrimSuffix(path.Base(f), path.Ext(f))
		if base == stem {
			out = append(out, f)
		}
	}
	return out
}

func resolvePolyglotImportTargets(relFile, rawImp string, idx *topologyIndexMaps) ([]string, bool) {
	if workspace.IsWebScriptOrSvelteExt(relFile) {
		if wsOut := resolveJSWorkspaceImport(rawImp, idx.jsWorkspaces, idx.fileSet); len(wsOut) > 0 {
			return wsOut, true
		}
		return nil, false
	}
	if strings.HasSuffix(relFile, ".py") {
		return matchPathCandidates(resolvePythonImportCandidates(relFile, rawImp), idx.fileSet), true
	}
	if strings.HasSuffix(relFile, ".rb") && idx.poly != nil {
		return matchPathCandidates(resolveRubyImportCandidates(relFile, rawImp, idx.poly.rubyLibRoots), idx.fileSet), true
	}
	if strings.HasSuffix(relFile, ".php") || strings.HasSuffix(relFile, ".phtml") {
		return resolvePHPImportTargets(relFile, rawImp, idx), true
	}
	if isManagedDotLanguage(relFile) {
		if managedOut := resolveJVMOrCSharpImports(relFile, rawImp, idx); len(managedOut) > 0 {
			return managedOut, true
		}
	}
	return nil, false
}

func isSameDirPeerExt(ext string) bool {
	return ext == ".java" || ext == ".kt" || ext == ".kts" || ext == ".cs"
}

func isRailsAutoloadHub(rel string, idx *topologyIndexMaps) bool {
	if idx.poly == nil || !idx.poly.hasRailsApp || !strings.HasSuffix(rel, ".rb") {
		return false
	}
	return strings.HasSuffix(rel, "/engine.rb") || (strings.HasPrefix(rel, "lib/") && strings.Count(rel, "/") == 1)
}

func addPolyglotPackageAndHeaderPeers(rel string, idx *topologyIndexMaps, edgeSet map[string]bool) {
	ext := strings.ToLower(path.Ext(rel))
	if isSameDirPeerExt(ext) {
		for _, sib := range idx.dirToFiles[path.Dir(rel)] {
			if sib != rel && strings.ToLower(path.Ext(sib)) == ext {
				edgeSet[sib] = true
			}
		}
	}
	if isRailsAutoloadHub(rel, idx) {
		for f := range idx.fileSet {
			if strings.HasSuffix(f, ".rb") && f != rel {
				edgeSet[f] = true
			}
		}
	}
}

func isCSrcUnitExt(ext string) bool {
	return slices.Contains(workspace.CImplementationExts(), ext)
}

func appendUniqueEdges(dst []string, additions []string) []string {
	seen := make(map[string]bool, len(dst))
	for _, existing := range dst {
		seen[existing] = true
	}
	for _, u := range additions {
		if !seen[u] {
			seen[u] = true
			dst = append(dst, u)
		}
	}
	return dst
}

func linkCHeaderToSameDirUnits(files []string, adj map[string][]string) {
	reverse := make(map[string][]string)
	for _, u := range files {
		if !isCSrcUnitExt(strings.ToLower(path.Ext(u))) {
			continue
		}
		uDir := path.Dir(u)
		for _, h := range adj[u] {
			hext := strings.ToLower(path.Ext(h))
			if hext != ".h" && hext != ".hpp" {
				continue
			}
			hLower := strings.ToLower(h)
			if path.Dir(h) == uDir || strings.HasPrefix(hLower, "include/") || strings.Contains(hLower, "/include/") {
				reverse[h] = append(reverse[h], u)
			}
		}
	}
	for h, units := range reverse {
		adj[h] = appendUniqueEdges(adj[h], units)
	}
}

func isPolyglotFrameworkOrLibraryEntrypoint(relSlash, lang string, src []byte, pidx *polyglotTopologyIndex) bool {
	lower := strings.ToLower(relSlash)
	switch lang {
	case "ruby":
		return isRubyEntrypoint(lower)
	case "php":
		return isPHPEntrypoint(relSlash, pidx)
	case "java", "kotlin":
		return springAnnotRe.Match(src)
	case "c", "cpp":
		ext := strings.ToLower(path.Ext(lower))
		return (ext == ".h" || ext == ".hpp") && (strings.HasPrefix(lower, "include/") || strings.Contains(lower, "/include/"))
	default:
		return false
	}
}

func isRubyEntrypoint(lower string) bool {
	if strings.HasSuffix(lower, "/engine.rb") || path.Base(lower) == "application.rb" || path.Base(lower) == "routes.rb" {
		return true
	}
	if strings.HasPrefix(lower, "lib/") && strings.Count(lower, "/") == 1 {
		return true
	}
	if idx := strings.Index(lower, "/lib/"); idx >= 0 {
		gemDir := path.Base(lower[:idx])
		after := lower[idx+len("/lib/"):]
		if !strings.Contains(after, "/") || after == strings.ReplaceAll(gemDir, "-", "/")+".rb" {
			return true
		}
	}
	parts := strings.Split(path.Dir(lower), "/")
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "app" && railsAppDirs[parts[i+1]] {
			return true
		}
	}
	return false
}
