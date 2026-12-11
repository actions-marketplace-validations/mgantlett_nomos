package astdebt

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

const (
	maxDesignSlopCorpusFiles = 512
	maxDesignSlopFileBytes   = 512 * 1024
	minTrivialSinglesPerFile = 2
	maxMultiOneLinersPy      = 2
	maxMultiOneLinersRuby    = 2
	maxMultiOneLinersBrace   = 3
)

type wrapperClass int

const (
	wrapperNone wrapperClass = iota
	wrapperDeadTopFossil
	wrapperDeadMethod
	wrapperSingleMiddleman
	wrapperTrivialSingle
	wrapperMultiOneLiner
)

type singleUseHit struct {
	name string
	line int
}

var (
	identWordTokenRe         = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
	polyglotMemberRe         = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:(?:\.|::)[A-Za-z_][A-Za-z0-9_]*)*\(`)
	pyCalleePrefixRe         = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)
	pyForwardDisallowedKwRe  = regexp.MustCompile(`\b(?:and|or|not|if|else|for|in|lambda|is)\b`)
	polyglotSkipWrapperN     = makeWordSet("main constructor new initialize default format read write close keys items values copy clone eq fmt run render init dispose destroy toJSON toString valueOf")
	excludedClassMethodNames = makeWordSet("default format read write close keys items values copy main to_dict from_dict")
	designSlopSkipDirName    = makeWordSet(".git .venv venv node_modules __pycache__ vendor .tmp .nomos")
	designSlopCorpusExts     = makeWordSet(".py .rb .rake .go .ts .tsx .js .jsx .mjs .cjs .rs .java .kt .kts .cs")
)

// DetectPolyglotDesignSlop detects dead pass-through wrappers, 1-line wrapper fragmentation,
// inline type-guard ladders, consecutive same-variable if-chains, and anti-slop idioms across polyglot source files (@intent polyglot_ast_gate_spec.md).
func DetectPolyglotDesignSlop(root string, sources map[string][]byte) []string {
	return detectPolyglotDesignSlopWithLimit(root, sources, maxDesignSlopCorpusFiles)
}

// detectPolyglotDesignSlopWithLimit runs polyglot design-slop detection with an explicit corpus cap.
func detectPolyglotDesignSlopWithLimit(root string, sources map[string][]byte, maxCorpusFiles int) []string {
	if len(sources) == 0 {
		return nil
	}
	corpusCounts, corpusTruncated := buildDesignSlopCorpusCountsWithLimit(root, sources, maxCorpusFiles)
	var out []string
	for _, relPath := range sortedSourceKeys(sources) {
		out = append(out, evaluateSingleFileDesignSlop(root, relPath, sources[relPath], corpusCounts, corpusTruncated)...)
	}
	return out
}

// evaluateSingleFileDesignSlop dispatches design-slop checks for one non-Go, non-test source file.
func evaluateSingleFileDesignSlop(root, relPath string, src []byte, corpusCounts map[string]int, corpusTruncated bool) []string {
	ext := strings.ToLower(filepath.Ext(relPath))
	if ext == ExtGo || ext == ExtSvelte || !designSlopCorpusExts[ext] || isDesignSlopTestRelPath(relPath) {
		return nil
	}
	text := string(src)
	var out []string
	if ext == ExtPy {
		if !corpusTruncated {
			out = append(out, scanPythonFileWrappers(relPath, text, corpusCounts)...)
		}
		lines, funcs := splitAndCollectDirectPythonFuncs(text)
		out = append(out, scanPythonFuncLadders(relPath, funcs)...)
		out = append(out, scanPythonIdiomSlop(relPath, lines, funcs)...)
		return append(out, scanPyExtraIdioms(relPath, lines, funcs)...)
	}
	if !corpusTruncated {
		out = append(out, scanPolyglotFileWrappers(relPath, src, corpusCounts)...)
	}
	return append(out, scanPolyglotIdiomAndControlFlowSlop(root, relPath, text)...)
}

// isDesignSlopTestRelPath exempts language test suites and .d.ts declarations from production wrapper checks.
func isDesignSlopTestRelPath(relPath string) bool {
	if isPythonTestRelPath(relPath) {
		return true
	}
	lower := strings.ToLower(filepath.ToSlash(relPath))
	base := filepath.Base(lower)
	return strings.HasSuffix(lower, ".d.ts") || strings.Contains(lower, "/__tests__/") ||
		strings.Contains(lower, "/spec/") || strings.HasPrefix(lower, "spec/") ||
		strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") ||
		strings.HasSuffix(base, "_test.rb") || strings.HasSuffix(base, "_spec.rb")
}

// sortedSourceKeys returns source map keys in deterministic lexicographical order.
func sortedSourceKeys(sources map[string][]byte) []string {
	paths := make([]string, 0, len(sources))
	for p := range sources {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// buildDesignSlopCorpusCountsWithLimit indexes word frequencies across repo files up to maxFiles.
func buildDesignSlopCorpusCountsWithLimit(root string, sources map[string][]byte, maxFiles int) (map[string]int, bool) {
	merged := make(map[string][]byte, len(sources)+8)
	exceeded := collectWorkspaceSlopFiles(root, maxFiles, merged)
	for k, v := range sources {
		merged[filepath.ToSlash(filepath.Clean(k))] = v
	}
	if maxFiles > 0 && len(merged) > maxFiles {
		exceeded = true
	}
	counts := make(map[string]int, 256)
	for _, raw := range merged {
		for _, tok := range identWordTokenRe.FindAllString(string(raw), -1) {
			counts[tok]++
		}
	}
	return counts, exceeded
}

// collectWorkspaceSlopFiles walks root collecting bounded source files into dst.
func collectWorkspaceSlopFiles(root string, maxFiles int, dst map[string][]byte) bool {
	if root == "" || maxFiles <= 0 {
		return false
	}
	collected, exceeded := 0, false
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if path != root && designSlopSkipDirName[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !designSlopCorpusExts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		if collected >= maxFiles {
			exceeded = true
			return fs.SkipAll
		}
		if addBoundedSlopFile(root, path, d, dst) {
			collected++
		}
		return nil
	})
	return (walkErr != nil && walkErr != fs.SkipAll) || exceeded
}

// addBoundedSlopFile reads one eligible corpus file under maxDesignSlopFileBytes into dst.
func addBoundedSlopFile(root, path string, d fs.DirEntry, dst map[string][]byte) bool {
	info, err := d.Info()
	if err != nil || info.Size() > maxDesignSlopFileBytes {
		return false
	}
	raw, rErr := os.ReadFile(path)
	if rErr != nil {
		return false
	}
	rel, relErr := filepath.Rel(root, path)
	if relErr != nil {
		rel = path
	}
	dst[filepath.ToSlash(rel)] = raw
	return true
}

// countWordInLines counts identifier references for target across a slice of lines.
func countWordInLines(target string, lines []string) int {
	hits := 0
	for _, tok := range identWordTokenRe.FindAllString(strings.Join(lines, "\n"), -1) {
		if tok == target {
			hits++
		}
	}
	return hits
}

// scanPythonFileWrappers flags dead fossils, 1-caller middlemen, and 1-line helper fragmentation in Python.
func scanPythonFileWrappers(relPath, text string, corpusCounts map[string]int) []string {
	var out, multiNames []string
	var singles []singleUseHit
	for _, fn := range polyast.ParsePythonFuncBlocks(text) {
		switch classifyPyOneLiner(fn, corpusCounts) {
		case wrapperDeadTopFossil:
			out = append(out, fmt.Sprintf("%s:%d: dead pass-through wrapper %q has 0 callers (checkpoint fossil); delete unused shim and call target directly (Law 6)", relPath, fn.StartLine, fn.Name))
		case wrapperDeadMethod:
			out = append(out, fmt.Sprintf("%s:%d: dead pass-through method %q has 0 callers (checkpoint fossil); inline expression at callsite (Law 6)", relPath, fn.StartLine, fn.Name))
		case wrapperSingleMiddleman:
			out = append(out, fmt.Sprintf("%s:%d: single-caller pass-through middleman %q forwards to another call with 1 caller; inline target call directly (Law 6)", relPath, fn.StartLine, fn.Name))
		case wrapperTrivialSingle:
			singles = append(singles, singleUseHit{name: fn.Name, line: fn.StartLine})
		case wrapperMultiOneLiner:
			multiNames = append(multiNames, fn.Name)
		}
	}
	return append(out, formatPyWrapperGroupHits(relPath, singles, multiNames)...)
}

// formatPyWrapperGroupHits reports grouped trivial 1-caller and multi-caller Python one-liner fragmentation.
func formatPyWrapperGroupHits(relPath string, singles []singleUseHit, multiNames []string) []string {
	var out []string
	if len(singles) == 1 {
		out = append(out, fmt.Sprintf("%s:%d: single-caller one-line return helper %q has only 1 caller; inline expression directly at callsite (Law 6)", relPath, singles[0].line, singles[0].name))
	} else if len(singles) >= minTrivialSinglesPerFile {
		names := make([]string, len(singles))
		for i, s := range singles {
			names[i] = s.name
		}
		out = append(out, fmt.Sprintf("%s: excessive trivial wrapper fragmentation (%d single-use 1-line return helpers: %s); inline 1-line single-caller wrappers instead of fragmenting module (Law 6)", relPath, len(singles), strings.Join(names, ", ")))
	}
	if len(multiNames) > maxMultiOneLinersPy {
		out = append(out, fmt.Sprintf("%s: module defines %d multi-caller one-line return micro-helpers (%s; max %d); inline trivial predicates/wrappers or consolidate into a dispatch table (Law 6)", relPath, len(multiNames), strings.Join(multiNames, ", "), maxMultiOneLinersPy))
	}
	return out
}

// classifyPyOneLiner classifies a Python function into dead fossil, middleman, or micro-helper buckets.
func classifyPyOneLiner(fn polyast.PyFuncBlock, corpusCounts map[string]int) wrapperClass {
	if isSkippablePyFunc(fn) {
		return wrapperNone
	}
	execLines, bodyFossil := polyast.ExtractPythonExecBody(fn.BodyLines)
	if len(execLines) != 1 || !strings.HasPrefix(execLines[0], "return ") {
		return wrapperNone
	}
	retLine := execLines[0]
	extRefs := corpusCounts[fn.Name] - (countWordInLines(fn.Name, fn.BodyLines) + 1)
	if extRefs <= 0 {
		return classifyDeadPyWrapper(fn, retLine, bodyFossil)
	}
	if extRefs == 1 {
		if isPureCallForwardingReturn(retLine) {
			return wrapperSingleMiddleman
		}
		return wrapperTrivialSingle
	}
	return wrapperMultiOneLiner
}

// classifyDeadPyWrapper classifies zero-caller Python 1-line wrappers into method or top-level fossils.
func classifyDeadPyWrapper(fn polyast.PyFuncBlock, retLine string, bodyFossil bool) wrapperClass {
	hasFossil := fn.HasFossilNote || bodyFossil
	if !hasFossil && !strings.Contains(retLine, "(") && !strings.Contains(retLine, "[") {
		return wrapperNone
	}
	if fn.Indent > 0 {
		return wrapperDeadMethod
	}
	if strings.HasPrefix(fn.Name, "_") || hasFossil {
		return wrapperDeadTopFossil
	}
	return wrapperNone
}

// isSkippablePyFunc exempts decorated endpoints/properties, dunders, visitors, and interface methods.
func isSkippablePyFunc(fn polyast.PyFuncBlock) bool {
	if fn.Decorated || fn.Name == "main" || strings.HasPrefix(fn.Name, "visit_") || (strings.HasPrefix(fn.Name, "__") && strings.HasSuffix(fn.Name, "__")) {
		return true
	}
	return fn.Indent > 0 && excludedClassMethodNames[fn.Name]
}

// isPureCallForwardingReturn detects 1-line return statements that only forward to another call.
func isPureCallForwardingReturn(retLine string) bool {
	expr := strings.TrimSpace(polyast.StripPythonLiterals(strings.TrimSpace(strings.TrimPrefix(retLine, "return"))))
	openIdx := strings.IndexByte(expr, '(')
	if openIdx <= 0 {
		return false
	}
	callee := strings.TrimSpace(expr[:openIdx])
	if !pyCalleePrefixRe.MatchString(callee) && !strings.Contains(callee, "[") {
		return false
	}
	args, closeIdx, ok := polyast.ExtractBalancedParenSpan(expr, openIdx)
	return ok && closeIdx == len(expr)-1 && !strings.ContainsAny(args, "+*/%<>|&^") && !pyForwardDisallowedKwRe.MatchString(args)
}

// scanPolyglotFileWrappers enforces zero-caller and multi-caller wrapper ceilings for brace/Ruby modules.
func scanPolyglotFileWrappers(relPath string, src []byte, corpusCounts map[string]int) []string {
	lang := polyast.DetectLanguage(relPath)
	funcs, err := polyast.ExtractFunctions(lang, relPath, src)
	if err != nil || len(funcs) == 0 {
		return nil
	}
	lines := strings.Split(string(src), "\n")
	var out, multiNames []string
	for _, fn := range funcs {
		retLine, bodyLines, ok := extractPolyglotSingleReturn(lang, fn, lines)
		if !ok || polyglotSkipWrapperN[fn.Name] {
			continue
		}
		msg, isMulti := classifyPolyglotOneLiner(relPath, fn.Name, fn.Line, retLine, corpusCounts[fn.Name]-countWordInLines(fn.Name, bodyLines))
		if msg != "" {
			out = append(out, msg)
		} else if isMulti {
			multiNames = append(multiNames, fn.Name)
		}
	}
	limit := maxMultiOneLinersBrace
	if lang == "ruby" {
		limit = maxMultiOneLinersRuby
	}
	if len(multiNames) > limit {
		out = append(out, fmt.Sprintf("%s: module defines %d multi-caller one-line return micro-helpers (%s; max %d); inline trivial helpers or consolidate into a table (Law 6)", relPath, len(multiNames), strings.Join(multiNames, ", "), limit))
	}
	return out
}

// classifyPolyglotOneLiner classifies one Ruby/brace 1-line helper by external caller count.
func classifyPolyglotOneLiner(relPath, name string, line int, retLine string, extRefs int) (string, bool) {
	if extRefs <= 0 && strings.HasPrefix(name, "_") && !strings.HasPrefix(name, "__") {
		return fmt.Sprintf("%s:%d: dead private wrapper %q has 0 callers; remove unused shim (Law 6)", relPath, line, name), false
	}
	if extRefs == 1 && isBracePassThroughCall(retLine) {
		return fmt.Sprintf("%s:%d: single-caller pass-through middleman %q forwards directly with 1 caller; inline target call (Law 6)", relPath, line, name), false
	}
	return "", extRefs >= 2
}

// isBracePassThroughCall checks whether a single-return body directly forwards to another call.
func isBracePassThroughCall(retStmt string) bool {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimSuffix(retStmt, ";")), "return "))
	return polyglotMemberRe.MatchString(trimmed) && !strings.ContainsAny(trimmed, "+*/%<>|&^?:")
}

// hasPrecedingAttributeOrGetter exempts decorated getters, setters, and attributes from wrapper flags.
func hasPrecedingAttributeOrGetter(lines []string, startIdx int) bool {
	header := strings.TrimSpace(lines[startIdx])
	if strings.HasPrefix(header, "get ") || strings.HasPrefix(header, "set ") {
		return true
	}
	for j := startIdx - 1; j >= 0 && startIdx-j <= 2; j-- {
		if t := strings.TrimSpace(lines[j]); t != "" {
			return strings.HasPrefix(t, "@") || strings.HasPrefix(t, "#[")
		}
	}
	return false
}

// extractRubySingleReturn isolates one executable line from a short Ruby def..end block.
func extractRubySingleReturn(span []string) (string, []string, bool) {
	var body []string
	for _, line := range span[1:] {
		if t := strings.TrimSpace(line); t != "" && t != "end" && !strings.HasPrefix(t, "#") {
			body = append(body, t)
		}
	}
	if len(body) == 1 {
		return body[0], span, true
	}
	return "", nil, false
}
