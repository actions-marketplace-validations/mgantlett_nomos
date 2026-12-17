package polyast

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// LoopAmplificationFinding describes a direct or transitive loop I/O sink or nested linear scan (#LoopAmplificationFinding).
type LoopAmplificationFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
	Kind     string `json:"kind"`
	Chain    string `json:"chain,omitempty"`
	Detail   string `json:"detail"`
}

type loopSinkRule struct {
	kind string
	re   *regexp.Regexp
}

type funcLoopInfo struct {
	file        string
	lang        string
	name        string
	startLine   int
	directSinks []string
	callees     []string
	loopCalls   []loopCallSite
	directHits  []LoopAmplificationFinding
}

type loopCallSite struct {
	line   int
	callee string
}

const maxLoopCallHops = 4

var (
	loopSinkRules = []loopSinkRule{
		{kind: "regex_in_loop", re: regexp.MustCompile(`\b(?:regexp\.(?:Must)?Compile|new\s+RegExp|re\.compile|Regex::new|Pattern\.compile|new\s+Regex|Regexp\.new)\s*\(`)},
		{kind: "http_in_loop", re: regexp.MustCompile(`\b(?:http\.(?:Get|Post|Head|NewRequest(?:WithContext)?)|axios\.(?:get|post|put|delete)|requests\.(?:get|post|put|delete)|urllib\.request\.urlopen|reqwest::(?:blocking::)?get|curl_exec|Net::HTTP\.get)\s*\(|\bfetch\s*\(`)},
		{kind: "sql_in_loop", re: regexp.MustCompile(`(?:\.(?:QueryRow(?:Context)?|Query(?:Context)?|findUnique|findFirst|find_by)\s*\(\s*[^)\s]|(?:cursor\.execute|session\.query|->query)\s*\()`)},
	}
	loopHeaderBraceRe = regexp.MustCompile(`^\s*(?:for|while|foreach)\b`)
	loopHeaderPyRe    = regexp.MustCompile(`^\s*(?:async\s+)?(?:for|while)\b`)
	loopHeaderRubyRe  = regexp.MustCompile(`^\s*(?:for|while|until)\b|\.each\s*(?:do|\{)`)
	funcLoopCallRe    = regexp.MustCompile(`\.(?:forEach|map|filter|flatMap|each|select|Where)\s*(?:\(|\{)|\barray_filter\s*\(`)
	linearLookupRe    = regexp.MustCompile(`\.(?:includes|indexOf|contains|Contains|include\?)\s*\(|\bin_array\s*\(|\bslices\.(?:Contains|Index)\s*\(`)
	stringContainsRe  = regexp.MustCompile(`\b(?:strings|bytes)\.(?:Contains|Index)\s*\(`)
	callTokenRe       = regexp.MustCompile(`(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	pyListCompInRe    = regexp.MustCompile(`\[[^\]]*\bfor\s+\w+\s+in\s+\w+[^\]]*\bif\s+\w+\s+in\s+\w+`)
	fixedLitLoopRe      = regexp.MustCompile(`\brange\s+\[\]|\bin\s+\[|\bof\s+\[`)
	daemonOrRetryLoopRe = regexp.MustCompile(`^\s*for\s*\{\s*$|^\s*while\s*\(\s*(?:true|1)\s*\)|\bfor\s+(?:_\s*,\s*)?\w*\s*:?=\s*range\s+\w*[Tt]icker\b|\bfor\s*\(?\s*(?:(?:let|var)\s+)?(?:attempt|retry|tryIdx)\b|\b(?:for|while)\b[^;{]*(?:deadline|Date\.now\(\)|time\.Now\(\))|\bfor\s+(?:[A-Za-z_]\w*\s*,\s*)?turn\s*:?=\s*(?:0|1|range\b)`)
	lazyMemoInitRe      = regexp.MustCompile(`\b(?:get_or_init|get_or_try_init|OnceLock|LazyLock|Lazy::new|lazy_static|OnceValue|OnceValues|lru_cache)\b|\bOnce\b.*\.\s*Do\s*\(`)
)

var nonCalleeKeywords = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "case": true, "return": true,
	"catch": true, "func": true, "function": true, "def": true, "fn": true, "class": true,
	"struct": true, "new": true, "make": true, "len": true, "cap": true, "append": true,
	"delete": true, "copy": true, "close": true, "panic": true, "recover": true, "range": true,
	"sizeof": true, "typeof": true, "string": true, "int": true, "int64": true, "float64": true,
	"bool": true, "byte": true, "rune": true, "error": true, "any": true, "print": true,
	"println": true, "super": true, "this": true, "self": true, "foreach": true, "select": true,
	"defer": true, "go": true, "elif": true, "match": true, "lambda": true, "require": true,
	"assert": true, "min": true, "max": true, "abs": true, "list": true, "dict": true, "set": true,
}

// ScanCorpusLoopAmplifications detects direct/transitive loop I/O sinks and quadratic nested scans across 12 languages (@intent polyglot_ast_gate_spec.md #LoopAmplificationFinding).
func ScanCorpusLoopAmplifications(sources map[string][]byte) []LoopAmplificationFinding {
	if len(sources) == 0 {
		return nil
	}
	perFile := mapSortedSourcesParallel(sources, extractFileLoopInfos)
	var allFuncs []*funcLoopInfo
	byName := make(map[string][]*funcLoopInfo)
	for _, infos := range perFile {
		for _, info := range infos {
			allFuncs = append(allFuncs, info)
			key := strings.ToLower(info.name)
			byName[key] = append(byName[key], info)
		}
	}
	findings := collectLoopFindings(allFuncs, byName)
	sortLoopFindings(findings)
	return findings
}

// FormatLoopAmplificationFinding formats a single LoopAmplificationFinding for gate diagnostics.
func FormatLoopAmplificationFinding(f LoopAmplificationFinding) string {
	if f.Chain != "" {
		return fmt.Sprintf("%s:%d: %s in %s (%s: %s)", f.File, f.Line, f.Kind, f.Function, f.Chain, f.Detail)
	}
	return fmt.Sprintf("%s:%d: %s in %s (%s)", f.File, f.Line, f.Kind, f.Function, f.Detail)
}

func collectLoopFindings(allFuncs []*funcLoopInfo, byName map[string][]*funcLoopInfo) []LoopAmplificationFinding {
	var findings []LoopAmplificationFinding
	seen := make(map[string]bool)
	for _, fn := range allFuncs {
		for _, hit := range fn.directHits {
			k := fmt.Sprintf("%s:%d:%s", hit.File, hit.Line, hit.Kind)
			if !seen[k] {
				seen[k] = true
				findings = append(findings, hit)
			}
		}
		for _, call := range fn.loopCalls {
			if hit, ok := resolveTransitiveSink(fn, call, byName); ok {
				k := fmt.Sprintf("%s:%d:%s:%s", hit.File, hit.Line, hit.Kind, hit.Chain)
				if !seen[k] {
					seen[k] = true
					findings = append(findings, hit)
				}
			}
		}
	}
	return findings
}

type transitiveHop struct {
	fn    *funcLoopInfo
	chain []string
}

func resolveTransitiveSink(origin *funcLoopInfo, call loopCallSite, byName map[string][]*funcLoopInfo) (LoopAmplificationFinding, bool) {
	visited := map[*funcLoopInfo]bool{origin: true}
	queue := seedTransitiveQueue(origin, call.callee, byName, visited)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if len(cur.fn.directSinks) > 0 {
			sink := cur.fn.directSinks[0]
			return LoopAmplificationFinding{
				File: origin.file, Line: call.line, Function: origin.name,
				Kind: "transitive_" + sink, Chain: strings.Join(cur.chain, " -> "),
				Detail: "loop invokes helper chain reaching " + sink,
			}, true
		}
		if len(cur.chain)-1 < maxLoopCallHops {
			queue = expandTransitiveHops(cur, byName, visited, queue)
		}
	}
	return LoopAmplificationFinding{}, false
}

func seedTransitiveQueue(origin *funcLoopInfo, callee string, byName map[string][]*funcLoopInfo, visited map[*funcLoopInfo]bool) []transitiveHop {
	var queue []transitiveHop
	for _, t := range matchCalleeCandidates(origin, callee, byName) {
		if !visited[t] {
			visited[t] = true
			queue = append(queue, transitiveHop{fn: t, chain: []string{origin.name, t.name}})
		}
	}
	return queue
}

func expandTransitiveHops(cur transitiveHop, byName map[string][]*funcLoopInfo, visited map[*funcLoopInfo]bool, queue []transitiveHop) []transitiveHop {
	for _, nextName := range cur.fn.callees {
		for _, nxt := range matchCalleeCandidates(cur.fn, nextName, byName) {
			if !visited[nxt] {
				visited[nxt] = true
				queue = append(queue, transitiveHop{fn: nxt, chain: append(append([]string{}, cur.chain...), nxt.name)})
			}
		}
	}
	return queue
}

func matchCalleeCandidates(caller *funcLoopInfo, callee string, byName map[string][]*funcLoopInfo) []*funcLoopInfo {
	qualifier, bare := splitQualifiedCallee(callee)
	cands := byName[strings.ToLower(bare)]
	if len(cands) == 0 {
		return nil
	}
	callerDir := DirOfSlashPath(caller.file)
	var sameFile, sameDir, pkgMatch []*funcLoopInfo
	for _, c := range cands {
		if c.lang != caller.lang {
			continue
		}
		if c.file == caller.file {
			sameFile = append(sameFile, c)
		} else if DirOfSlashPath(c.file) == callerDir {
			sameDir = append(sameDir, c)
		} else if qualifier != "" && strings.EqualFold(BaseDirName(c.file), qualifier) {
			pkgMatch = append(pkgMatch, c)
		}
	}
	if len(sameFile) > 0 {
		return sameFile
	}
	if len(sameDir) > 0 && qualifier == "" {
		return sameDir
	}
	return pkgMatch
}

func extractFileLoopInfos(rel, lang string, content []byte) []*funcLoopInfo {
	funcs, err := ExtractFunctions(lang, rel, content)
	if err != nil || len(funcs) == 0 {
		return nil
	}
	lines := strings.Split(StripSourceForPhysics(lang, string(content)), "\n")
	var infos []*funcLoopInfo
	for _, fn := range funcs {
		if fn.Line >= 1 && fn.LOC >= 1 && fn.Line <= len(lines) {
			endIdx := min(len(lines), fn.Line-1+fn.LOC)
			infos = append(infos, analyzeFunctionLoopBody(rel, lang, fn.Name, fn.Line, lines[fn.Line-1:endIdx]))
		}
	}
	return infos
}

func analyzeFunctionLoopBody(rel, lang, name string, startLine int, bodyLines []string) *funcLoopInfo {
	info := &funcLoopInfo{file: rel, lang: lang, name: name, startLine: startLine}
	stringVars := extractStringLikeVars(bodyLines)
	sinkSet, calleeSet := make(map[string]bool), make(map[string]bool)
	var loopStack []int
	var fanout asyncFanoutState
	braceDepth, memoDepth := 0, 0
	for idx, rawLine := range bodyLines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		inMemo := memoDepth > 0 || lazyMemoInitRe.MatchString(trimmed)
		if memoDepth == 0 && inMemo && strings.Count(trimmed, "{") > strings.Count(trimmed, "}") {
			memoDepth = braceDepth + 1
		}
		sinks := detectDirectLoopSinks(trimmed, inMemo)
		appendUniqueStrings(&info.directSinks, sinkSet, sinks)
		calls := extractLineCallees(trimmed, name)
		appendUniqueStrings(&info.callees, calleeSet, calls)
		prevBrace := braceDepth
		loopStack, braceDepth = stepLoopScope(lang, rawLine, trimmed, loopStack, braceDepth)
		if memoDepth > 0 && braceDepth < memoDepth {
			memoDepth = 0
		}
		inAsync := fanout.step(lang, trimmed, prevBrace, braceDepth)
		if len(loopStack) > 0 || funcLoopCallRe.MatchString(trimmed) {
			recordLoopLineFindings(info, loopLineInput{startLine + idx, len(loopStack), trimmed, sinks, calls, inAsync}, stringVars)
		}
	}
	return info
}

type loopLineInput struct {
	lineNo, loopDepth int
	trimmed           string
	sinks, calls      []string
	inAsync           bool
}

func appendUniqueStrings(dst *[]string, seen map[string]bool, items []string) {
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			*dst = append(*dst, item)
		}
	}
}

func recordLoopLineFindings(info *funcLoopInfo, in loopLineInput, stringVars map[string]bool) {
	for _, sink := range in.sinks {
		if in.inAsync && (sink == "http_in_loop" || sink == "sql_in_loop") {
			continue
		}
		info.directHits = append(info.directHits, LoopAmplificationFinding{
			File: info.file, Line: in.lineNo, Function: info.name,
			Kind: sink, Detail: "direct " + sink + " inside loop scope",
		})
	}
	if isQuadraticLinearLine(info.lang, in.trimmed, in.loopDepth, stringVars) {
		info.directHits = append(info.directHits, LoopAmplificationFinding{
			File: info.file, Line: in.lineNo, Function: info.name,
			Kind: "quadratic_nested_scan", Detail: "linear collection lookup inside loop scope (O(N^2))",
		})
	}
	if !in.inAsync {
		for _, c := range in.calls {
			info.loopCalls = append(info.loopCalls, loopCallSite{line: in.lineNo, callee: c})
		}
	}
}

func isQuadraticLinearLine(lang, trimmed string, loopDepth int, stringVars map[string]bool) bool {
	if stringContainsRe.MatchString(trimmed) || isStringOrBufferLinearLine(trimmed, stringVars) {
		return false
	}
	hasLinear := linearLookupRe.MatchString(trimmed) || isCollectionFindCall(lang, trimmed)
	if (funcLoopCallRe.MatchString(trimmed) && hasLinear) || (pyListCompInRe.MatchString(trimmed) && loopDepth >= 1) {
		return true
	}
	if loopDepth < 1 || !hasLinear {
		return false
	}
	return (!strings.Contains(trimmed, "slices.Contains(") && !strings.Contains(trimmed, "slices.Index(")) || loopDepth >= 2
}

func isCollectionFindCall(lang, trimmed string) bool {
	if lang == langPython || !strings.Contains(trimmed, ".find(") || loopHeaderBraceRe.MatchString(trimmed) {
		return false
	}
	_, after, ok := strings.Cut(trimmed, ".find(")
	return ok && (strings.Contains(after, "=>") || strings.Contains(after, "function") || strings.Contains(after, "|"))
}

func stepLoopScope(lang, rawLine, trimmed string, stack []int, braceDepth int) ([]int, int) {
	switch lang {
	case langPython:
		return stepPythonLoopScope(rawLine, trimmed, stack), braceDepth
	case langRuby:
		return stepRubyLoopScope(trimmed, stack), braceDepth
	default:
		return stepBraceLoopScope(trimmed, stack, braceDepth)
	}
}

func stepPythonLoopScope(rawLine, trimmed string, stack []int) []int {
	indent := countLeadingIndent(rawLine)
	for len(stack) > 0 && indent <= stack[len(stack)-1] {
		stack = stack[:len(stack)-1]
	}
	if loopHeaderPyRe.MatchString(trimmed) && !strings.HasPrefix(trimmed, "[") && !fixedLitLoopRe.MatchString(trimmed) {
		return append(stack, indent)
	}
	return stack
}

func stepRubyLoopScope(trimmed string, stack []int) []int {
	if trimmed == "end" && len(stack) > 0 {
		stack = stack[:len(stack)-1]
	}
	if loopHeaderRubyRe.MatchString(trimmed) {
		return append(stack, len(stack)+1)
	}
	return stack
}

func stepBraceLoopScope(trimmed string, stack []int, braceDepth int) ([]int, int) {
	opens, closes := strings.Count(trimmed, "{"), strings.Count(trimmed, "}")
	if loopHeaderBraceRe.MatchString(trimmed) && opens > 0 && !fixedLitLoopRe.MatchString(trimmed) && !daemonOrRetryLoopRe.MatchString(trimmed) {
		stack = append(stack, braceDepth+1)
	}
	braceDepth = max(0, braceDepth+opens-closes)
	for len(stack) > 0 && braceDepth < stack[len(stack)-1] {
		stack = stack[:len(stack)-1]
	}
	return stack, braceDepth
}

func detectDirectLoopSinks(line string, inMemo bool) []string {
	if strings.IndexByte(line, '(') < 0 {
		return nil
	}
	var hits []string
	for _, rule := range loopSinkRules {
		if (!inMemo || rule.kind != "regex_in_loop") && rule.re.MatchString(line) {
			hits = append(hits, rule.kind)
		}
	}
	return hits
}

func extractLineCallees(line, selfName string) []string {
	if strings.IndexByte(line, '(') < 0 {
		return nil
	}
	matches := callTokenRe.FindAllStringSubmatch(line, -1)
	if len(matches) == 0 {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, m := range matches {
		qual, id := m[1], m[2]
		if len(id) < 2 || nonCalleeKeywords[strings.ToLower(id)] || strings.EqualFold(id, selfName) {
			continue
		}
		tok := id
		if qual != "" && qual != "this" && qual != "self" {
			tok = qual + "." + id
		}
		appendUniqueStrings(&out, seen, []string{tok})
	}
	return out
}

func sortLoopFindings(findings []LoopAmplificationFinding) {
	sort.Slice(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		return a.File < b.File || (a.File == b.File && (a.Line < b.Line || (a.Line == b.Line && a.Kind < b.Kind)))
	})
}
