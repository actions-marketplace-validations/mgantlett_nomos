package polyast

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	pyClassDeclRe   = regexp.MustCompile(`^(\s*)class\s+([A-Za-z_][A-Za-z0-9_]*)\b`)
	pyTypedFieldRe  = regexp.MustCompile(`^\s*(?:self\.)?([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([^=#]+)`)
	pyAssignFieldRe = regexp.MustCompile(`^\s*self\.([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(None|False|True)\b`)
	rbClassDeclRe   = regexp.MustCompile(`^\s*class\s+([A-Za-z_][A-Za-z0-9_]*)\b`)
	rbStructNewRe   = regexp.MustCompile(`^\s*([A-Z][A-Za-z0-9_]*)\s*=\s*Struct\.new\s*\(([^)]+)\)`)
	rbAttrFieldRe   = regexp.MustCompile(`^\s*attr_(?:accessor|reader|writer)\s+(.+)`)
	rbIvarAssignRe  = regexp.MustCompile(`^\s*@([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(nil|false|true)\b`)
	braceTypeDeclRe = regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:public|private|protected|internal|pub(?:\([^)]*\))?|sealed|abstract|final|data|readonly|static|\s)*\b(?:struct|class|interface|record)\s+([A-Za-z_][A-Za-z0-9_]*)\b|^\s*(?:export\s+)?type\s+([A-Za-z_][A-Za-z0-9_]*)\s*=\s*\{`)
	braceFieldRe    = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+|public\s+|private\s+|protected\s+|readonly\s+|var\s+|val\s+|let\s+|const\s+|final\s+)*([A-Za-z_$][A-Za-z0-9_$]*)\s*(\??)\s*:\s*([^;,{=]+)`)
	cStyleFieldRe   = regexp.MustCompile(`^\s*(?:public\s+|private\s+|protected\s+|internal\s+|readonly\s+|final\s+|volatile\s+)*([A-Za-z_][A-Za-z0-9_<>,\.\?\*\s\[\]]+?)\s+\$?([A-Za-z_][A-Za-z0-9_]*)\s*(?:=|;|,|\))`)
	recordParamRe   = regexp.MustCompile(`\b(?:record|data\s+class)\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(([^)]*)\)`)
	cStyleLangs     = map[string]bool{langPHP: true, langJava: true, langCSharp: true, "c": true, "cpp": true}
)

// StripSourceForPhysics strips language comments and string literals while preserving exact line numbers.
func StripSourceForPhysics(lang, src string) string {
	if lang == "svelte" {
		return maskSvelteToScriptOnly(src)
	}
	if lang == langPython || lang == langRuby {
		return stripHashLangLiterals(src)
	}
	return StripCLikeLiterals(src, lang != langRust)
}

func maskSvelteToScriptOnly(src string) string {
	loc := svelteScript.FindStringSubmatchIndex(src)
	if len(loc) < 6 {
		return strings.Repeat("\n", strings.Count(src, "\n"))
	}
	prefix := strings.Repeat("\n", strings.Count(src[:loc[4]], "\n"))
	body := StripCLikeLiterals(src[loc[4]:loc[5]], true)
	suffix := strings.Repeat("\n", strings.Count(src[loc[5]:], "\n"))
	return prefix + body + suffix
}

func stripHashLangLiterals(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); i++ {
		if src[i] == '#' {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				break
			}
			out.WriteByte('\n')
			i += end
			continue
		}
		if next, ok := skipMultilineStringSpan(src, i, &out); ok {
			i = next
			continue
		}
		if src[i] == '"' || src[i] == '\'' {
			i = copyQuotedNewlines(src, i, src[i], &out)
			continue
		}
		out.WriteByte(src[i])
	}
	return out.String()
}

func copyQuotedNewlines(src string, start int, quote byte, out *strings.Builder) int {
	end := advanceUntilQuoteClose(src, start, quote)
	span := src[start+1:]
	if end < len(src) {
		span = src[start+1 : end]
	}
	out.WriteByte(' ')
	out.WriteString(strings.Repeat("\n", strings.Count(span, "\n")))
	return end
}

// IsCodeFamilyLanguage reports whether lang belongs to the 12 supported polyglot code families.
func IsCodeFamilyLanguage(lang string) bool {
	_, ok := langScannerMap[lang]
	return ok
}

// IsPhysicsTestFile reports whether a repository-relative path is a test or fixture suite.
func IsPhysicsTestFile(rel string) bool {
	slash := strings.ToLower(filepath.ToSlash(rel))
	base := filepath.Base(slash)
	if strings.Contains(slash, "/tests/") || strings.Contains(slash, "/__tests__/") || strings.Contains(slash, "/testdata/") {
		return true
	}
	for _, suf := range []string{"_test.go", ".test.ts", ".spec.ts", ".test.tsx", ".spec.tsx", ".test.js", ".spec.js", "_test.py", "_test.rs", "_spec.rb", "test.java", "tests.cs", "test.cs", "test.php", "test.kt"} {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	return strings.HasPrefix(base, "test_")
}

// SortedSourceKeys returns deterministically sorted file keys from a source corpus map.
func SortedSourceKeys(sources map[string][]byte) []string {
	keys := make([]string, 0, len(sources))
	for k := range sources {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func countLeadingIndent(line string) int {
	n := 0
	for _, ch := range line {
		if ch == ' ' {
			n++
		} else if ch == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func splitQualifiedCallee(callee string) (string, string) {
	if idx := strings.LastIndexByte(callee, '.'); idx >= 0 {
		return callee[:idx], callee[idx+1:]
	}
	return "", callee
}

// DirOfSlashPath returns the parent directory prefix of a forward-slash relative path.
func DirOfSlashPath(rel string) string {
	if idx := strings.LastIndexByte(rel, '/'); idx >= 0 {
		return rel[:idx]
	}
	return ""
}

// BaseDirName returns the immediate directory name of a forward-slash relative path.
func BaseDirName(rel string) string {
	dir := DirOfSlashPath(rel)
	if idx := strings.LastIndexByte(dir, '/'); idx >= 0 {
		return dir[idx+1:]
	}
	return dir
}

// ScanSingleFilePhysicsBreaches evaluates loop_amplification and state_entropy on one file for <15ms radar hooks.
func ScanSingleFilePhysicsBreaches(relFile string, data, base []byte, hasBase bool) []string {
	cur := map[string][]byte{relFile: data}
	baseLoops, baseStates := make(map[string]bool), make(map[string]bool)
	if hasBase {
		bm := map[string][]byte{relFile: base}
		for _, bf := range ScanCorpusLoopAmplifications(bm) {
			baseLoops[bf.Function+"|"+bf.Kind] = true
		}
		for _, bs := range ScanCorpusStateEntropy(bm) {
			baseStates[bs.TypeName+"|"+bs.Kind] = true
		}
	}
	var breaches []string
	for _, f := range ScanCorpusLoopAmplifications(cur) {
		if !baseLoops[f.Function+"|"+f.Kind] {
			breaches = append(breaches, "loop_amplification: "+FormatLoopAmplificationFinding(f))
		}
	}
	for _, s := range ScanCorpusStateEntropy(cur) {
		if !baseStates[s.TypeName+"|"+s.Kind] {
			breaches = append(breaches, "state_entropy: "+FormatStateEntropyFinding(s))
		}
	}
	return breaches
}

func extractPythonClassRecords(rel, cleaned string) []recordSchema {
	lines := strings.Split(cleaned, "\n")
	var records []recordSchema
	for i := 0; i < len(lines); i++ {
		m := pyClassDeclRe.FindStringSubmatch(lines[i])
		if len(m) != 3 {
			continue
		}
		records = append(records, scanPythonClassBody(rel, m[2], i+1, len(m[1]), lines[i+1:]))
	}
	return records
}

func scanPythonClassBody(rel, name string, lineNo, baseIndent int, rest []string) recordSchema {
	rec := recordSchema{file: rel, line: lineNo, name: name}
	seen := make(map[string]bool)
	for _, raw := range rest {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if countLeadingIndent(raw) <= baseIndent {
			break
		}
		if f, ok := parsePythonFieldLine(trimmed, seen); ok {
			seen[f.name] = true
			rec.fields = append(rec.fields, f)
		}
	}
	return rec
}

func parsePythonFieldLine(trimmed string, seen map[string]bool) (recordField, bool) {
	if strings.HasPrefix(trimmed, "def ") {
		return recordField{}, false
	}
	if fm := pyTypedFieldRe.FindStringSubmatch(trimmed); len(fm) == 3 && !seen[fm[1]] {
		return makeRecordField(fm[1], fm[2], false), true
	}
	if am := pyAssignFieldRe.FindStringSubmatch(trimmed); len(am) == 3 && !seen[am[1]] {
		isB := am[2] == "False" || am[2] == "True"
		return recordField{name: am[1], typeExpr: am[2], isBool: isB, nullable: am[2] == "None"}, true
	}
	return recordField{}, false
}

func extractRubyClassRecords(rel, cleaned string) []recordSchema {
	lines := strings.Split(cleaned, "\n")
	var records []recordSchema
	for i := 0; i < len(lines); i++ {
		if sm := rbStructNewRe.FindStringSubmatch(lines[i]); len(sm) == 3 {
			records = append(records, parseRubyStructNew(rel, sm[1], i+1, sm[2]))
			continue
		}
		if cm := rbClassDeclRe.FindStringSubmatch(lines[i]); len(cm) == 2 {
			baseIndent := countLeadingIndent(lines[i])
			records = append(records, scanRubyClassBody(rel, cm[1], i+1, baseIndent, lines[i+1:]))
		}
	}
	return records
}

func parseRubyStructNew(rel, name string, lineNo int, rawSyms string) recordSchema {
	rec := recordSchema{file: rel, line: lineNo, name: name}
	for _, sym := range strings.Split(rawSyms, ",") {
		if clean := strings.TrimPrefix(strings.TrimSpace(sym), ":"); clean != "" {
			rec.fields = append(rec.fields, inferUntypedRecordField(clean))
		}
	}
	return rec
}

func scanRubyClassBody(rel, name string, lineNo, baseIndent int, rest []string) recordSchema {
	rec := recordSchema{file: rel, line: lineNo, name: name}
	seen := make(map[string]bool)
	for _, raw := range rest {
		t := strings.TrimSpace(raw)
		if t == "end" && countLeadingIndent(raw) <= baseIndent {
			break
		}
		appendRubyFieldLine(t, seen, &rec)
	}
	return rec
}

func appendRubyFieldLine(trimmed string, seen map[string]bool, rec *recordSchema) {
	if am := rbAttrFieldRe.FindStringSubmatch(trimmed); len(am) == 2 {
		for _, sym := range strings.Split(am[1], ",") {
			if n := strings.TrimPrefix(strings.TrimSpace(sym), ":"); n != "" && !seen[n] {
				seen[n] = true
				rec.fields = append(rec.fields, inferUntypedRecordField(n))
			}
		}
		return
	}
	if im := rbIvarAssignRe.FindStringSubmatch(trimmed); len(im) == 3 && !seen[im[1]] {
		seen[im[1]] = true
		isB := im[2] == "false" || im[2] == "true"
		rec.fields = append(rec.fields, recordField{name: im[1], typeExpr: im[2], isBool: isB, nullable: im[2] == "nil"})
	}
}

func extractBraceRecords(rel, lang, cleaned string) []recordSchema {
	lines := strings.Split(cleaned, "\n")
	var records []recordSchema
	for i := 0; i < len(lines); i++ {
		if m := recordParamRe.FindStringSubmatch(lines[i]); len(m) == 3 {
			records = append(records, recordSchema{file: rel, line: i + 1, name: m[1], fields: parseParamListFields(m[2])})
			continue
		}
		name, ok := matchBraceTypeName(lines[i])
		if !ok {
			continue
		}
		body, endIdx := collectBraceBlock(lines, i)
		records = append(records, recordSchema{file: rel, line: i + 1, name: name, fields: parseBraceFields(lang, body)})
		i = max(i, endIdx)
	}
	return records
}

func matchBraceTypeName(line string) (string, bool) {
	m := braceTypeDeclRe.FindStringSubmatch(line)
	if len(m) == 0 {
		return "", false
	}
	if m[1] != "" {
		return m[1], true
	}
	return m[2], m[2] != ""
}

func collectBraceBlock(lines []string, start int) ([]string, int) {
	depth, started := 0, false
	var body []string
	for j := start; j < len(lines); j++ {
		opens, closes := strings.Count(lines[j], "{"), strings.Count(lines[j], "}")
		started = started || opens > 0
		if started && depth == 1 && j > start {
			body = append(body, lines[j])
		}
		depth += opens - closes
		if started && depth <= 0 {
			return body, j
		}
	}
	return body, start
}

func parseParamListFields(raw string) []recordField {
	var fields []recordField
	for _, part := range strings.Split(raw, ",") {
		if f, ok := parseSingleBraceField("kotlin", strings.TrimSpace(part)+";"); ok {
			fields = append(fields, f)
		} else if f, ok := parseSingleBraceField(langJava, strings.TrimSpace(part)+";"); ok {
			fields = append(fields, f)
		}
	}
	return fields
}

func parseBraceFields(lang string, bodyLines []string) []recordField {
	var fields []recordField
	for _, line := range bodyLines {
		if f, ok := parseSingleBraceField(lang, strings.TrimSpace(line)); ok {
			fields = append(fields, f)
		}
	}
	return fields
}

func parseSingleBraceField(lang, t string) (recordField, bool) {
	if t == "" || isSkippableMemberLine(t) {
		return recordField{}, false
	}
	if m := braceFieldRe.FindStringSubmatch(t); len(m) == 4 {
		return makeRecordField(strings.TrimPrefix(m[1], "$"), m[3], m[2] == "?"), true
	}
	if cStyleLangs[lang] {
		if m := cStyleFieldRe.FindStringSubmatch(t); len(m) == 3 && !nonCalleeKeywords[strings.ToLower(m[2])] {
			return makeRecordField(m[2], m[1], false), true
		}
	}
	return recordField{}, false
}

func isSkippableMemberLine(t string) bool {
	if strings.Contains(t, "(") && !strings.Contains(t, ":") {
		return true
	}
	for _, pfx := range []string{"fn ", "function ", "def ", "return "} {
		if strings.HasPrefix(t, pfx) {
			return true
		}
	}
	return false
}
