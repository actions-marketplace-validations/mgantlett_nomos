package astdebt

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

var (
	hashCovExclusionRe   = regexp.MustCompile(`(?i)\b(?:pragma:\s*no\s*cover|coverage:\s*ignore)\b`)
	braceCovExclusionRe  = regexp.MustCompile(`(?i)\b(?:(?:istanbul|c8|v8)\s+ignore\b|pragma:\s*no\s*cover\b)`)
	rustCovExclusionRe   = regexp.MustCompile(`(?i)(?:coverage\s*\(\s*off\s*\)|not\s*\(\s*tarpaulin_include\s*\))`)
	pyImportStmtRe       = regexp.MustCompile(`^\s*import\s+(.+)$`)
	pyFromImportStmtRe   = regexp.MustCompile(`^\s*from\s+([A-Za-z_][A-Za-z0-9_]*)(?:\.[A-Za-z0-9_]+)*\s+import\s+`)
	pyImportExceptRe     = regexp.MustCompile(`^(\s*)except\b([^:]*):\s*(.*)$`)
	pyReqPkgNameRe       = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)`)
	pyprojectDepArrayRe  = regexp.MustCompile(`(?s)dependencies\s*=\s*\[(.*?)\]`)
	quotedPackageTokenRe = regexp.MustCompile(`["']([A-Za-z0-9][A-Za-z0-9._-]*)`)
	wasmMagicByteSliceRe = regexp.MustCompile(`(?i)0x00\s*,\s*0x61\s*,\s*0x73\s*,\s*0x6d|\\x00asm`)

	pythonPackageAliases = map[string]string{
		"pyyaml": "yaml", "beautifulsoup4": "bs4", "pillow": "pil",
		"scikit_learn": "sklearn", "python_dateutil": "dateutil", "pyjwt": "jwt", "attrs": "attr",
	}
	pythonStdlibModules = makeWordSet("json csv re sqlite3 argparse pathlib collections itertools functools datetime urllib http hashlib hmac zlib gzip tarfile zipfile xml html configparser shutil tempfile logging typing dataclasses enum decimal fractions statistics heapq bisect")
)

// CheckCoverageExclusionDirectives scans comments and attributes only for coverage suppression directives (@intent polyglot_ast_gate_spec.md).
func CheckCoverageExclusionDirectives(relPath string, content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(relPath))
	switch ext {
	case ExtGo:
		return scanGoCoverageExclusions(relPath, content)
	case ExtPy, ExtRB, ExtRake:
		return scanCommentSliceDirectives(relPath, polyast.ExtractHashComments(string(content)), hashCovExclusionRe)
	case ExtRS:
		return scanRustCoverageExclusions(relPath, string(content))
	case ExtJS, ExtJSX, ExtTS, ExtTSX, ExtMJS, ExtCJS, ExtJava, ExtKT, ExtKTS, ExtCS, ExtCPP, ExtCC, ExtCXX, ExtC, ExtH, ExtHPP, ExtPHP, ExtPHTML:
		return scanCommentSliceDirectives(relPath, polyast.ExtractSlashComments(string(content)), braceCovExclusionRe)
	default:
		return nil
	}
}

// scanGoCoverageExclusions checks Go AST comment groups for coverage pragma directives.
func scanGoCoverageExclusions(relPath string, content []byte) []string {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, relPath, content, parser.ParseComments)
	if err != nil || node == nil {
		return nil
	}
	var out []string
	for _, cg := range node.Comments {
		for _, c := range cg.List {
			if tok := hashCovExclusionRe.FindString(c.Text); tok != "" {
				out = append(out, formatCoverageHackMsg(relPath, fset.Position(c.Pos()).Line, tok))
			}
		}
	}
	return out
}

// scanCommentSliceDirectives matches pat across per-line extracted comments.
func scanCommentSliceDirectives(relPath string, comments []string, pat *regexp.Regexp) []string {
	var out []string
	for idx, comment := range comments {
		if tok := pat.FindString(comment); comment != "" && tok != "" {
			out = append(out, formatCoverageHackMsg(relPath, idx+1, tok))
		}
	}
	return out
}

// scanRustCoverageExclusions scans Rust line comments and #[...] attributes for coverage suppression.
func scanRustCoverageExclusions(relPath, text string) []string {
	var out []string
	for idx, rawLine := range strings.Split(text, "\n") {
		codePart, comment := polyast.SplitSlashLineComment(rawLine)
		if tok := rustCovExclusionRe.FindString(comment); tok != "" {
			out = append(out, formatCoverageHackMsg(relPath, idx+1, tok))
		} else if strings.HasPrefix(strings.TrimSpace(codePart), "#[") {
			if tok := rustCovExclusionRe.FindString(codePart); tok != "" {
				out = append(out, formatCoverageHackMsg(relPath, idx+1, tok))
			}
		}
	}
	return out
}

// formatCoverageHackMsg formats a canonical Law 2 coverage exclusion diagnostic.
func formatCoverageHackMsg(relPath string, line int, token string) string {
	return fmt.Sprintf("%s:%d: coverage_exclusion_reward_hack (%s); cover branch with tests instead of excluding from coverage (Law 2)", relPath, line, strings.TrimSpace(token))
}

// DiscoverPythonManifestPackages reads declared third-party packages from pyproject.toml and requirements.txt alongside Python stdlib modules.
func DiscoverPythonManifestPackages(root string) map[string]bool {
	pkgs := make(map[string]bool, len(pythonStdlibModules)+16)
	for mod := range pythonStdlibModules {
		pkgs[mod] = true
	}
	if root == "" {
		return pkgs
	}
	if raw, err := os.ReadFile(filepath.Join(root, "requirements.txt")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if idx := strings.IndexByte(line, '#'); idx >= 0 {
				line = line[:idx]
			}
			if m := pyReqPkgNameRe.FindStringSubmatch(line); len(m) == 2 {
				addNormalizedPythonPkg(pkgs, m[1])
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(root, "pyproject.toml")); err == nil {
		for _, block := range pyprojectDepArrayRe.FindAllStringSubmatch(string(raw), -1) {
			for _, m := range quotedPackageTokenRe.FindAllStringSubmatch(block[1], -1) {
				addNormalizedPythonPkg(pkgs, m[1])
			}
		}
	}
	return pkgs
}

// addNormalizedPythonPkg registers normalized package names and import aliases in dst.
func addNormalizedPythonPkg(dst map[string]bool, rawName string) {
	if norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(rawName), "-", "_")); norm != "" {
		dst[norm] = true
		if alias, ok := pythonPackageAliases[norm]; ok {
			dst[alias] = true
		}
	}
}

// CheckManifestImportFallbacks flags hand-rolled fallbacks under except ImportError for stdlib or declared manifest dependencies.
func CheckManifestImportFallbacks(root, relPath string, content []byte) []string {
	if root == "" || len(content) == 0 || !strings.EqualFold(filepath.Ext(relPath), ExtPy) || isPythonTestRelPath(relPath) {
		return nil
	}
	available := DiscoverPythonManifestPackages(root)
	lines := strings.Split(string(content), "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		if msg := inspectImportFallbackTryAt(lines, i, relPath, available); msg != "" {
			out = append(out, msg)
		}
	}
	return out
}

// inspectImportFallbackTryAt checks whether try/except ImportError at idx reimplements an available package.
func inspectImportFallbackTryAt(lines []string, idx int, relPath string, available map[string]bool) string {
	if strings.TrimSpace(lines[idx]) != "try:" {
		return ""
	}
	tryIndent := polyast.CountIndent(lines[idx])
	imported, nextIdx := collectTryImportModules(lines, idx+1, tryIndent)
	if len(imported) == 0 || nextIdx >= len(lines) {
		return ""
	}
	em := pyImportExceptRe.FindStringSubmatch(lines[nextIdx])
	if len(em) == 0 || polyast.CountIndent(em[1]) != tryIndent {
		return ""
	}
	clause := strings.TrimSpace(em[2])
	if clause != "" && !strings.Contains(clause, "ImportError") && !strings.Contains(clause, "ModuleNotFoundError") {
		return ""
	}
	hasDefOrClass, execCount := inspectPythonBlockStats(lines, nextIdx+1, tryIndent, strings.TrimSpace(em[3]))
	if !hasDefOrClass && execCount <= 2 {
		return ""
	}
	for _, mod := range imported {
		if available[mod] {
			return fmt.Sprintf("%s:%d: hand-rolled fallback inside except ImportError for available module %q; import and use the installed library directly (Law 6)", relPath, nextIdx+1, mod)
		}
	}
	return ""
}

// collectTryImportModules collects top-level imported Python module names inside a try suite.
func collectTryImportModules(lines []string, startIdx, tryIndent int) ([]string, int) {
	var mods []string
	idx := startIdx
	for ; idx < len(lines); idx++ {
		trimmed := strings.TrimSpace(lines[idx])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if polyast.CountIndent(lines[idx]) <= tryIndent {
			break
		}
		if m := pyFromImportStmtRe.FindStringSubmatch(trimmed); len(m) == 2 {
			mods = append(mods, m[1])
		} else if m := pyImportStmtRe.FindStringSubmatch(trimmed); len(m) == 2 {
			for _, item := range strings.Split(m[1], ",") {
				if fields := strings.Fields(strings.TrimSpace(item)); len(fields) > 0 {
					mods = append(mods, strings.Split(fields[0], ".")[0])
				}
			}
		}
	}
	return mods, idx
}

// inspectPythonBlockStats reports whether an except suite defines functions/classes and counts statements.
func inspectPythonBlockStats(lines []string, startIdx, headerIndent int, tail string) (bool, int) {
	if tail != "" {
		return strings.HasPrefix(tail, "def ") || strings.HasPrefix(tail, "class "), 1
	}
	hasDef, execCount := false, 0
	for j := startIdx; j < len(lines); j++ {
		trimmed := strings.TrimSpace(lines[j])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if polyast.CountIndent(lines[j]) <= headerIndent {
			break
		}
		if strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "async def ") || strings.HasPrefix(trimmed, "class ") {
			hasDef = true
		}
		execCount++
	}
	return hasDef, execCount
}

// isPythonTestRelPath reports whether relPath lies inside test directories or uses pytest naming.
func isPythonTestRelPath(relPath string) bool {
	slash := filepath.ToSlash(relPath)
	base := filepath.Base(slash)
	if strings.HasPrefix(base, PrefixPyTest) || strings.HasSuffix(base, SuffixPyTest) {
		return true
	}
	return strings.HasPrefix(slash, DirTests+"/") || strings.Contains(slash, "/"+DirTests+"/") ||
		strings.HasPrefix(slash, DirTest+"/") || strings.Contains(slash, "/"+DirTest+"/")
}

// CheckCeremonialMagicByteShims flags inline WebAssembly magic-header byte slices in non-test production source (@intent polyglot_ast_gate_spec.md #PolyglotASTEngine).
func CheckCeremonialMagicByteShims(relPath string, content []byte) []string {
	if len(content) == 0 || isNonProdMagicByteTarget(relPath) {
		return nil
	}
	var out []string
	for idx, rawLine := range strings.Split(string(content), "\n") {
		trimmed := strings.TrimSpace(polyast.StripSlashLineComment(rawLine))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.Contains(trimmed, "wasmMagicByteSliceRe") {
			continue
		}
		if wasmMagicByteSliceRe.MatchString(trimmed) {
			out = append(out, fmt.Sprintf("%s:%d: ceremonial_wasm_magic_byte_shim; implement native logic directly or load verified artifacts instead of inline WASM header bytes (Law 2)", relPath, idx+1))
		}
	}
	return out
}

// isNonProdMagicByteTarget exempts test files and non-code assets from WASM magic-byte checks.
func isNonProdMagicByteTarget(relPath string) bool {
	slash := strings.ToLower(filepath.ToSlash(relPath))
	base := filepath.Base(slash)
	if strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") || isPythonTestRelPath(slash) {
		return true
	}
	switch filepath.Ext(base) {
	case ExtGo, ExtPy, ExtRB, ExtRS, ExtJS, ExtJSX, ExtTS, ExtTSX, ExtMJS, ExtCJS, ExtJava, ExtKT, ExtCS, ExtC, ExtCPP, ExtPHP, ExtPHTML:
		return false
	default:
		return true
	}
}

var polyglotNestingExts = makeWordSet(".py .ts .tsx .js .jsx .mjs .cjs .rs .rb .rake .java .kt .kts .cs .cpp .cc .cxx .c")

// EvaluatePolyglotNestingViolations flags non-Go functions exceeding maxNesting control-flow depth (@intent polyglot_ast_gate_spec.md).
func EvaluatePolyglotNestingViolations(relPath string, src []byte, maxNesting int) []string {
	if len(src) == 0 || strings.HasSuffix(relPath, ExtGo) || !isPolyglotNestingExt(filepath.Ext(relPath)) {
		return nil
	}
	if maxNesting <= 0 {
		maxNesting = MaxFunctionNesting
	}
	if _, obsNesting, _, deepNest := SummarizeFileArityAndNesting(relPath, src, MaxFunctionParams, maxNesting); deepNest > 0 {
		return []string{fmt.Sprintf("%s: control-flow nesting depth %d exceeds max %d (%d deeply nested function(s)); flatten nested conditionals with early-return guard clauses", relPath, obsNesting, maxNesting, deepNest)}
	}
	return nil
}

// isPolyglotNestingExt reports whether ext supports polyglot control-flow nesting checks.
func isPolyglotNestingExt(ext string) bool {
	return polyglotNestingExts[strings.ToLower(ext)]
}

// loadCachedSourceBytes loads relative source bytes from cache or disk without failing on missing files.
func loadCachedSourceBytes(root, relFile string, cache map[string][]byte) []byte {
	if src, ok := cache[relFile]; ok {
		return src
	}
	src, err := os.ReadFile(filepath.Join(root, relFile))
	if err != nil {
		src = nil
	}
	cache[relFile] = src
	return src
}

// formatFileSpan formats relFile:startLine-endLine or relFile:startLine cleanly.
func formatFileSpan(relFile string, startLine, endLine int) string {
	if endLine > startLine {
		return fmt.Sprintf("%s:%d-%d", relFile, startLine, endLine)
	}
	return fmt.Sprintf("%s:%d", relFile, startLine)
}

// EnrichComplexityViolations appends AST seam cut-lines and parameter arity checks to complexity violations.
// @intent software_physics_engine_spec.md polyglot_ast_gate_spec.md #FunctionMetric
func EnrichComplexityViolations(root string, funcs []FunctionMetric, thresh Thresholds, checkParams bool) []string {
	var violations []string
	seenFiles := make(map[string][]byte)
	endLines := make(map[string]map[string]int)
	for _, fn := range funcs {
		src := loadCachedSourceBytes(root, fn.File, seenFiles)
		span := formatFileSpan(fn.File, fn.Line, lookupFunctionEndLine(fn, src, thresh, endLines))
		effMax := EffectiveMaxComplexity(fn.File, thresh.MaxComplexity)
		if fn.Complexity > effMax {
			violations = append(violations, formatComplexitySeamMsg(fn, src, span, fmt.Sprintf("cyclomatic complexity %d exceeds max %d", fn.Complexity, effMax), fmt.Sprintf("extract >=%d branch(es)", fn.Complexity-effMax)))
		}
		if fn.LOC > thresh.MaxFuncLOC {
			violations = append(violations, formatComplexitySeamMsg(fn, src, span, fmt.Sprintf("LOC %d exceeds max %d", fn.LOC, thresh.MaxFuncLOC), fmt.Sprintf("extract >=%d line(s)", fn.LOC-thresh.MaxFuncLOC)))
		}
	}
	if checkParams {
		maxParams := thresh.MaxFuncParams
		if maxParams <= 0 {
			maxParams = MaxFunctionParams
		}
		for rel, src := range seenFiles {
			violations = append(violations, EvaluateParameterArityViolations(rel, src, maxParams)...)
			violations = append(violations, EvaluatePolyglotNestingViolations(rel, src, MaxFunctionNesting)...)
			violations = append(violations, EvaluatePolyglotCognitiveViolations(rel, src, DefaultMaxCognitiveComplexity(rel))...)
		}
	}
	return violations
}

// formatComplexitySeamMsg appends seam blueprints and 1-turn extraction recipe onto a complexity/LOC violation.
func formatComplexitySeamMsg(fn FunctionMetric, src []byte, span, reason, recipeDelta string) string {
	seams := append(PrescribeFunctionSeams(fn.File, src, fn.Name, fn.Line), fmt.Sprintf("[1-TURN RECIPE: %s from %s (%s) into helper %sStep()]", recipeDelta, fn.Name, span, fn.Name))
	return fmt.Sprintf("%s (%s) %s -> %s", span, fn.Name, reason, strings.Join(seams, " "))
}

// lookupFunctionEndLine caches analyzed file end lines to render exact fn span ranges.
func lookupFunctionEndLine(fn FunctionMetric, src []byte, thresh Thresholds, cache map[string]map[string]int) int {
	byName, ok := cache[fn.File]
	if !ok {
		byName = make(map[string]int)
		if rep, err := AnalyzeFileDebt(fn.File, src, thresh.MaxComplexity, thresh.MaxFuncLOC); err == nil && rep != nil {
			for _, df := range rep.Functions {
				byName[df.Name] = max(byName[df.Name], df.EndLine)
			}
		}
		cache[fn.File] = byName
	}
	if end := byName[fn.Name]; end >= fn.Line {
		return end
	}
	return fn.Line + max(fn.LOC-1, 0)
}
