// Package xray implements Rust module tree, Cargo workspace crate, and path/include resolution.
package xray

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	rustModDeclRe      = regexp.MustCompile(`(?m)^\s*(?:pub(?:\s*\([^)]*\))?\s+)?mod\s+([A-Za-z0-9_]+)\s*;`)
	rustPathAttrRe     = regexp.MustCompile(`(?m)#\[\s*path\s*=\s*"([^"]+)"\s*\]`)
	rustIncludeRe      = regexp.MustCompile(`(?m)\binclude!\s*\(\s*"([^"]+)"\s*\)`)
	cargoPackageNameRe = regexp.MustCompile(`(?m)^\s*name\s*=\s*"([A-Za-z0-9_-]+)"`)
)

func isRustDirRootFile(rel string) bool {
	switch strings.ToLower(path.Base(rel)) {
	case "main.rs", "lib.rs", "mod.rs", "build.rs":
		return true
	default:
		return false
	}
}

func appendRustModImports(rel string, imports []string, src []byte) []string {
	text := string(src)
	isRoot := isRustDirRootFile(rel)
	stem := strings.TrimSuffix(path.Base(rel), ".rs")

	for _, m := range rustModDeclRe.FindAllStringSubmatch(text, -1) {
		if len(m) < 2 {
			continue
		}
		if !isRoot && stem != "" {
			imports = append(imports, "./"+stem+"/"+m[1])
		}
		imports = append(imports, "./"+m[1])
	}
	return appendRustPathAndIncludeImports(imports, text, isRoot, stem)
}

func appendRustPathAndIncludeImports(imports []string, text string, isRoot bool, stem string) []string {
	for _, re := range []*regexp.Regexp{rustPathAttrRe, rustIncludeRe} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			target := strings.TrimSpace(m[1])
			if target == "" || strings.HasPrefix(target, "/") {
				continue
			}
			if !strings.HasPrefix(target, ".") {
				target = "./" + target
			}
			imports = append(imports, target)
			if !isRoot && stem != "" && strings.HasPrefix(target, "./") {
				imports = append(imports, "./"+stem+"/"+strings.TrimPrefix(target, "./"))
			}
		}
	}
	return imports
}

func indexCargoWorkspaceCrates(absRoot string, files []string) map[string]string {
	crates := make(map[string]string)
	for _, f := range files {
		if path.Base(f) != "lib.rs" && path.Base(f) != "main.rs" {
			continue
		}
		srcDir := path.Dir(f)
		crateRoot := srcDir
		if path.Base(srcDir) == "src" {
			crateRoot = path.Dir(srcDir)
		}
		name := readCargoCrateName(filepath.Join(absRoot, filepath.FromSlash(crateRoot), "Cargo.toml"))
		if name == "" && crateRoot != "." && crateRoot != "" {
			name = path.Base(crateRoot)
		}
		norm := strings.ReplaceAll(strings.TrimSpace(name), "-", "_")
		if norm != "" {
			crates[norm] = srcDir
		}
	}
	return crates
}

func readCargoCrateName(tomlPath string) string {
	raw, err := os.ReadFile(tomlPath)
	if err != nil {
		return ""
	}
	inPkg := false
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inPkg = trimmed == "[package]"
			continue
		}
		if !inPkg {
			continue
		}
		if m := cargoPackageNameRe.FindStringSubmatch(trimmed); len(m) > 1 {
			return m[1]
		}
	}
	return ""
}

func resolveRustUseCandidates(relFile, trimmed, srcPre string, cargoCrates map[string]string) []string {
	relDir := path.Dir(relFile)
	isRoot := isRustDirRootFile(relFile)
	stem := strings.TrimSuffix(path.Base(relFile), ".rs")

	if strings.HasPrefix(trimmed, "super::") {
		return resolveRustSuperCandidates(relDir, isRoot, trimmed)
	}
	if strings.HasPrefix(trimmed, "self::") {
		rest := rustPathSegments(strings.TrimPrefix(trimmed, "self::"))
		var out []string
		if !isRoot && stem != "" {
			out = append(out, expandRustPrefixes(path.Join(relDir, stem), rest)...)
		}
		return append(out, expandRustPrefixes(relDir, rest)...)
	}
	if strings.HasPrefix(trimmed, "crate::") {
		rest := rustPathSegments(strings.TrimPrefix(trimmed, "crate::"))
		base := srcPre
		if base == "" {
			base = "src"
		}
		return expandRustPrefixes(base, rest)
	}

	segs := rustPathSegments(trimmed)
	if len(segs) == 0 {
		return nil
	}
	if crateSrc, ok := cargoCrates[segs[0]]; ok {
		out := []string{path.Join(crateSrc, "lib.rs")}
		if len(segs) > 1 {
			out = append(expandRustPrefixes(crateSrc, segs[1:]), out...)
		}
		return out
	}
	return expandRustPrefixes(relDir, segs)
}

func resolveRustSuperCandidates(relDir string, isRoot bool, trimmed string) []string {
	cur := relDir
	rem := trimmed
	first := true
	for strings.HasPrefix(rem, "super::") {
		rem = strings.TrimPrefix(rem, "super::")
		if first && !isRoot {
			first = false
			continue
		}
		first = false
		if cur != "." && cur != "" {
			cur = path.Dir(cur)
		}
	}
	return expandRustPrefixes(cur, rustPathSegments(rem))
}

func rustPathSegments(raw string) []string {
	parts := strings.Split(raw, "::")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		clean := strings.TrimSpace(p)
		if clean == "" || clean == "*" || strings.HasPrefix(clean, "{") {
			break
		}
		out = append(out, clean)
	}
	return out
}

func expandRustPrefixes(baseDir string, segs []string) []string {
	if len(segs) == 0 {
		return nil
	}
	var out []string
	full := path.Join(baseDir, strings.Join(segs, "/"))
	out = append(out, full)
	if len(segs) >= 2 {
		parent := path.Join(baseDir, strings.Join(segs[:len(segs)-1], "/"))
		out = append(out, parent)
	}
	return out
}
