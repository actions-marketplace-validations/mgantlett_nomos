// Package xray implements PHP Composer PSR-4, classmap, and include topology resolution.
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
	phpNamespaceRe     = regexp.MustCompile(`(?m)^\s*namespace\s+([A-Za-z0-9_\\]+)\s*[;{]`)
	phpClassDeclRe     = regexp.MustCompile(`(?m)^\s*(?:(?:abstract|final|readonly)\s+)*(?:class|interface|trait|enum)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	phpClassRefRe      = regexp.MustCompile(`\b(?:extends|implements|new)\s+\\?([A-Za-z_][A-Za-z0-9_\\]*)|\\?([A-Za-z_][A-Za-z0-9_\\]+)::[A-Za-z_$]`)
	phpQuotedPathRe    = regexp.MustCompile(`['"]([A-Za-z0-9_./-]+\.php)['"]`)
	bundlerEntryPathRe = regexp.MustCompile(`\b(?:input|entry)\s*:\s*['"]([^'"]+\.(?:js|mjs|cjs|ts|tsx))['"]`)
	phpBuiltinClasses  = map[string]bool{
		"self": true, "static": true, "parent": true, "stdclass": true,
		"exception": true, "throwable": true, "error": true, "datetime": true,
		"datetimeimmutable": true, "pdo": true, "closure": true, "arrayobject": true,
	}
	phpEntryDirSegments = map[string]bool{
		"actions": true, "controllers": true, "routes": true, "commands": true,
		"migrations": true, "installer": true, "bin": true, "drivers": true,
		"public_html": true, "config": true,
	}
)

type phpTopologyIndex struct {
	psr4            map[string][]string
	autoloadFiles   map[string]bool
	fqcnToFile      map[string]string
	shortClassFiles map[string][]string
	nsToFiles       map[string][]string
}

func buildPHPTopologyIndex(absRoot string, in topologyBuildInput, files []string) *phpTopologyIndex {
	idx := &phpTopologyIndex{
		psr4:            make(map[string][]string),
		autoloadFiles:   make(map[string]bool),
		fqcnToFile:      make(map[string]string),
		shortClassFiles: make(map[string][]string),
		nsToFiles:       make(map[string][]string),
	}
	loadComposerAutoload(absRoot, idx)
	for _, rel := range files {
		ext := strings.ToLower(path.Ext(rel))
		if ext != ".php" && ext != ".phtml" {
			continue
		}
		indexSinglePHPFile(rel, in.nonTestSources[rel], idx)
	}
	return idx
}

func loadComposerAutoload(absRoot string, idx *phpTopologyIndex) {
	raw, err := os.ReadFile(filepath.Join(absRoot, "composer.json"))
	if err != nil {
		return
	}
	var parsed struct {
		Autoload struct {
			PSR4  map[string]json.RawMessage `json:"psr-4"`
			PSR0  map[string]json.RawMessage `json:"psr-0"`
			Files []string                   `json:"files"`
		} `json:"autoload"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return
	}
	registerComposerPSRMap(parsed.Autoload.PSR4, idx.psr4)
	registerComposerPSRMap(parsed.Autoload.PSR0, idx.psr4)
	for _, f := range parsed.Autoload.Files {
		clean := strings.TrimPrefix(path.Clean(filepath.ToSlash(strings.TrimSpace(f))), "./")
		if clean != "" && clean != "." {
			idx.autoloadFiles[clean] = true
		}
	}
}

func registerComposerPSRMap(rawMap map[string]json.RawMessage, dst map[string][]string) {
	for ns, rawDirs := range rawMap {
		normNS := strings.ToLower(strings.Trim(strings.TrimSpace(ns), `\`))
		for _, d := range decodeComposerDirList(rawDirs) {
			clean := strings.TrimPrefix(path.Clean(filepath.ToSlash(strings.TrimSpace(d))), "./")
			if clean == "." {
				clean = ""
			}
			dst[normNS] = append(dst[normNS], clean)
		}
	}
}

func decodeComposerDirList(raw json.RawMessage) []string {
	var single string
	if json.Unmarshal(raw, &single) == nil && single != "" {
		return []string{single}
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	return nil
}

func indexSinglePHPFile(rel string, src []byte, idx *phpTopologyIndex) {
	ns := ""
	if m := phpNamespaceRe.FindSubmatch(src); len(m) > 1 {
		ns = strings.ToLower(strings.Trim(string(m[1]), `\`))
		idx.nsToFiles[ns] = append(idx.nsToFiles[ns], rel)
	}
	for _, m := range phpClassDeclRe.FindAllSubmatch(src, -1) {
		if len(m) < 2 {
			continue
		}
		cls := strings.ToLower(string(m[1]))
		idx.shortClassFiles[cls] = append(idx.shortClassFiles[cls], rel)
		fqcn := cls
		if ns != "" {
			fqcn = ns + `\` + cls
		}
		idx.fqcnToFile[fqcn] = rel
	}
}

func appendPHPExtraImports(imports []string, src []byte) []string {
	seen := make(map[string]bool, len(imports))
	for _, imp := range imports {
		seen[imp] = true
	}
	add := func(tok string) {
		if tok != "" && !seen[tok] {
			seen[tok] = true
			imports = append(imports, tok)
		}
	}
	for _, m := range phpQuotedPathRe.FindAllSubmatch(src, -1) {
		if len(m) > 1 {
			add(string(m[1]))
		}
	}
	for _, m := range phpClassRefRe.FindAllSubmatch(src, -1) {
		tok := string(m[1])
		if tok == "" && len(m) > 2 {
			tok = string(m[2])
		}
		if lower := strings.ToLower(strings.TrimPrefix(tok, `\`)); lower != "" && !phpBuiltinClasses[lower] {
			add(tok)
		}
	}
	return imports
}

func appendBundlerConfigImports(imports []string, src []byte) []string {
	for _, m := range bundlerEntryPathRe.FindAllSubmatch(src, -1) {
		if len(m) > 1 && m[1] != nil {
			imports = append(imports, string(m[1]))
		}
	}
	return imports
}

func resolvePHPImportTargets(relFile, rawImp string, idx *topologyIndexMaps) []string {
	if idx.poly == nil || idx.poly.php == nil {
		return nil
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(rawImp, `\`))
	if trimmed == "" {
		return nil
	}
	if strings.HasSuffix(strings.ToLower(trimmed), ".php") {
		return resolvePHPPathTarget(relFile, trimmed, idx.fileSet)
	}
	return resolvePHPClassOrNamespace(trimmed, idx.poly.php, idx.fileSet)
}

func resolvePHPPathTarget(relFile, rawPath string, fileSet map[string]bool) []string {
	relDir := path.Dir(relFile)
	clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(rawPath, `\`, "/")), "./")
	cands := []string{
		strings.TrimPrefix(path.Clean(path.Join(relDir, clean)), "./"),
		clean,
		path.Join("program", clean),
		path.Join("program/include", clean),
	}
	var out []string
	seen := make(map[string]bool)
	for _, c := range cands {
		if fileSet[c] && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

func resolvePHPClassOrNamespace(rawSym string, phpIdx *phpTopologyIndex, fileSet map[string]bool) []string {
	lower := strings.ToLower(strings.Trim(rawSym, `\`))
	if hit := phpIdx.fqcnToFile[lower]; hit != "" && fileSet[hit] {
		return []string{hit}
	}
	if files := phpIdx.nsToFiles[lower]; len(files) > 0 {
		return append([]string(nil), files...)
	}
	if psrHits := resolvePHPPSR4Targets(rawSym, phpIdx.psr4, fileSet); len(psrHits) > 0 {
		return psrHits
	}
	short := lower
	if sep := strings.LastIndex(lower, `\`); sep >= 0 {
		short = lower[sep+1:]
	}
	if files := phpIdx.shortClassFiles[short]; len(files) > 0 && len(files) <= 4 {
		return append([]string(nil), files...)
	}
	return nil
}

func resolvePHPPSR4Targets(rawSym string, psr4 map[string][]string, fileSet map[string]bool) []string {
	lower := strings.ToLower(strings.Trim(rawSym, `\`))
	var out []string
	for prefix, dirs := range psr4 {
		if prefix != "" && !strings.HasPrefix(lower, prefix+`\`) {
			continue
		}
		rest := strings.TrimPrefix(strings.Trim(rawSym, `\`), `\`)
		if prefix != "" {
			rest = rest[len(prefix)+1:]
		}
		relPHP := strings.ReplaceAll(rest, `\`, "/") + ".php"
		for _, psrDir := range dirs {
			probe := strings.TrimPrefix(path.Clean(path.Join(psrDir, relPHP)), "./")
			if fileSet[probe] {
				out = append(out, probe)
			}
		}
	}
	return out
}

func isPHPEntrypoint(relSlash string, pidx *polyglotTopologyIndex) bool {
	lower := strings.ToLower(relSlash)
	if !strings.Contains(lower, "/") || lower == "public/index.php" {
		return true
	}
	if pidx != nil && pidx.php != nil && pidx.php.autoloadFiles[relSlash] {
		return true
	}
	segs := strings.Split(path.Dir(lower), "/")
	for _, seg := range segs {
		if phpEntryDirSegments[seg] {
			return true
		}
	}
	if len(segs) >= 2 && segs[0] == "plugins" {
		stem := strings.TrimSuffix(path.Base(lower), path.Ext(lower))
		if stem == segs[1] || stem == "index" {
			return true
		}
	}
	return false
}
