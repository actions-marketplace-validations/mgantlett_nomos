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

var (
	tsTypedStringVarRe    = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\??\s*:\s*(?:string|String|str|&str|Buffer|Uint8Array|bytes)(?:\s*(?:[;,)=\n]|$))`)
	goTypedStringVarRe    = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s+(?:string|\[\]byte|net\.IP|netip\.Addr)(?:\s*(?:[;,)=\n]|$))`)
	goParsedIPVarRe       = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*:?=\s*(?:net\.ParseIP|netip\.ParseAddr|parseOperatorProbeIP)\s*\(`)
	cStyleStringVarRe     = regexp.MustCompile(`\b(?:string|String|std::string)\s+([A-Za-z_][A-Za-z0-9_]*)\b`)
	jsStringInitVarRe     = regexp.MustCompile(`\b(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*(?:String\s*\(|Buffer\.from\s*\(|['"\x60]|[^;\n]*\.(?:toLowerCase|toUpperCase|trim|trimStart|trimEnd|toString|replace|replaceAll|slice|substring|substr|subarray|join|normalize)\s*\()`)
	jsSplitLoopVarRe      = regexp.MustCompile(`\bfor\s*\(\s*(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s+of\s+[^)\n]*\.split\s*\(`)
	linearCallWithRecvRe  = regexp.MustCompile(`([A-Za-z0-9_$]+|\))\s*\.\s*(includes|indexOf|contains|Contains)\s*\(\s*([^,)]*)`)
	nonStringLinearCallRe = regexp.MustCompile(`\.find\s*\(|\bin_array\s*\(|\bslices\.(?:Contains|Index)\s*\(|\.include\?\s*\(`)
	chainedStringRecvRe   = regexp.MustCompile(`(?:\.(?:toLowerCase|toUpperCase|trim|trimStart|trimEnd|toString|replace|replaceAll|slice|substring|substr|subarray|join|normalize)\s*\([^)]*\)|String\s*\([^)]*\))\s*\.\s*(?:includes|indexOf|contains|Contains)\s*\(`)
	goStmtLaunchRe        = regexp.MustCompile(`^\s*go\s+(?:func\b|[A-Za-z_])`)
	promiseFanoutRe       = regexp.MustCompile(`\bPromise\.(?:all|allSettled|any|race)\s*\(`)
)

func extractStringLikeVars(bodyLines []string) map[string]bool {
	vars := make(map[string]bool)
	for _, raw := range bodyLines {
		for _, re := range []*regexp.Regexp{
			tsTypedStringVarRe, goTypedStringVarRe, goParsedIPVarRe,
			cStyleStringVarRe, jsStringInitVarRe, jsSplitLoopVarRe,
		} {
			for _, m := range re.FindAllStringSubmatch(raw, -1) {
				if len(m) > 1 && m[1] != "" {
					vars[m[1]] = true
				}
			}
		}
	}
	return vars
}

func isStringOrBufferLinearLine(trimmed string, stringVars map[string]bool) bool {
	if nonStringLinearCallRe.MatchString(trimmed) {
		return false
	}
	matches := linearCallWithRecvRe.FindAllStringSubmatch(trimmed, -1)
	if len(matches) == 0 {
		return false
	}
	chained := chainedStringRecvRe.MatchString(trimmed)
	for _, m := range matches {
		recv, method, firstArg := m[1], m[2], strings.TrimSpace(m[3])
		if !isSingleStringOrBufferCall(recv, method, firstArg, chained, stringVars) {
			return false
		}
	}
	return true
}

func isSingleStringOrBufferCall(recv, method, firstArg string, chained bool, stringVars map[string]bool) bool {
	if firstArg != "" && (firstArg[0] == '\'' || firstArg[0] == '"' || firstArg[0] == '`') {
		return true
	}
	if recv == ")" && chained {
		return true
	}
	if stringVars[recv] || (method == "Contains" && stringVars[firstArg]) {
		return true
	}
	if method == "indexOf" && firstArg == "0" && isBufferLikeName(recv) {
		return true
	}
	return false
}

func isBufferLikeName(name string) bool {
	lo := strings.ToLower(name)
	return strings.Contains(lo, "buf") || lo == "data" || lo == "chunk" || lo == "bytes" || lo == "raw"
}

type asyncFanoutState struct {
	goStack      []int
	promiseStack []int
	parenDepth   int
}

func (s *asyncFanoutState) step(lang, trimmed string, prevBrace, curBrace int) bool {
	isGoLaunch := lang == "go" && goStmtLaunchRe.MatchString(trimmed)
	if isGoLaunch && strings.Count(trimmed, "{") > strings.Count(trimmed, "}") {
		s.goStack = append(s.goStack, prevBrace+1)
	}
	for len(s.goStack) > 0 && curBrace < s.goStack[len(s.goStack)-1] {
		s.goStack = s.goStack[:len(s.goStack)-1]
	}
	isPromise := promiseFanoutRe.MatchString(trimmed)
	pOpens, pCloses := strings.Count(trimmed, "("), strings.Count(trimmed, ")")
	if isPromise && pOpens > pCloses {
		s.promiseStack = append(s.promiseStack, s.parenDepth+1)
	}
	s.parenDepth = max(0, s.parenDepth+pOpens-pCloses)
	for len(s.promiseStack) > 0 && s.parenDepth < s.promiseStack[len(s.promiseStack)-1] {
		s.promiseStack = s.promiseStack[:len(s.promiseStack)-1]
	}
	return isGoLaunch || isPromise || len(s.goStack) > 0 || len(s.promiseStack) > 0
}
