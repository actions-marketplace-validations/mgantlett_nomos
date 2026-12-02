// @intent polyglot_ast_gate_spec.md #PolyglotASTEngine
package polyast

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	embeddedTmplMapping = map[string]struct {
		lang string
		ext  string
	}{
		".ts.tmpl":  {lang: langTypeScript, ext: ".ts"},
		".tsx.tmpl": {lang: langTypeScript, ext: ".tsx"},
		".js.tmpl":  {lang: langTypeScript, ext: ".js"},
		".jsx.tmpl": {lang: langTypeScript, ext: ".jsx"},
		".mjs.tmpl": {lang: langTypeScript, ext: ".mjs"},
		".cjs.tmpl": {lang: langTypeScript, ext: ".cjs"},
		".py.tmpl":  {lang: langPython, ext: ".py"},
		".sh.tmpl":  {lang: "shell", ext: ".sh"},
	}
	goTemplateTagRe = regexp.MustCompile(`\{\{-?[\s\S]*?-?\}\}`)
)

// ResolveEmbeddedTemplateLanguage resolves target language and virtual extension for supported scaffold templates (@intent polyglot_ast_gate_spec.md #PolyglotASTEngine).
func ResolveEmbeddedTemplateLanguage(filePath string) (string, string, bool) {
	lower := strings.ToLower(strings.TrimSpace(filePath))
	for suffix, spec := range embeddedTmplMapping {
		if strings.HasSuffix(lower, suffix) {
			return spec.lang, spec.ext, true
		}
	}
	return "", "", false
}

// ResolveTargetExt returns the underlying target source extension for embedded templates or the lowercase file extension otherwise.
func ResolveTargetExt(filePath string) string {
	if _, virtualExt, ok := ResolveEmbeddedTemplateLanguage(filePath); ok {
		return virtualExt
	}
	return strings.ToLower(filepath.Ext(filePath))
}

// StripGoTemplatePlaceholders replaces Go template actions while preserving exact newline counts for target-language AST and LOC gates (@intent polyglot_ast_gate_spec.md #PolyglotASTEngine).
func StripGoTemplatePlaceholders(content []byte, virtualExt string) []byte {
	if len(content) == 0 || !bytes.Contains(content, []byte("{{")) {
		return content
	}
	return goTemplateTagRe.ReplaceAllFunc(content, func(match []byte) []byte {
		if nlCount := bytes.Count(match, []byte{'\n'}); nlCount > 0 {
			return bytes.Repeat([]byte{'\n'}, nlCount)
		}
		return []byte("0")
	})
}
