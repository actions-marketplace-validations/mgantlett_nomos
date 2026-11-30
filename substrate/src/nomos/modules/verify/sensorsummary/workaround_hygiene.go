// Package sensorsummary implements untracked workaround comment counting and Chesterton's-fence diff stripping checks (Law 2 & Law 7).
// @intent tree_sitter_ast_gate_spec.md
package sensorsummary

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	excuseMarkerRe = regexp.MustCompile(`(?i)\b(WORKAROUND|HACK|FIXME|XXX)\b(?:\s*\([^)]*\))?\s*[:\-]`)
	fenceGuardRe   = regexp.MustCompile(`(?i)\b(WORKAROUND|HACK|SAFETY|INVARIANT)\b(?:\s*\([^)]*\))?\s*[:\-]`)
	trackingRefRe  = regexp.MustCompile(`(?:#\d+\b|\b[A-Z]{2,10}-\d+\b|https?://\S+)`)
	testFileExts   = []string{"_test.go", ".test.ts", ".spec.ts", ".test.js", "_test.py"}
)

type quoteScanState struct {
	quote   byte
	escaped bool
}

// CountUntrackedWorkarounds counts non-test source comments carrying WORKAROUND/HACK/FIXME/XXX without an issue, task, or ADR reference.
func CountUntrackedWorkarounds(relPath string, src []byte) int {
	return len(ScanUntrackedWorkaroundViolations(relPath, src))
}

// ScanUntrackedWorkaroundViolations returns per-line violation strings for untracked WORKAROUND/HACK/FIXME/XXX comments.
func ScanUntrackedWorkaroundViolations(relPath string, src []byte) []string {
	if len(src) == 0 || isTestOrFixtureFile(relPath) {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(relPath))
	if !isScannableCodeExt(ext) {
		return nil
	}
	lines := strings.Split(string(src), "\n")
	var out []string
	inBlock := false
	for idx, raw := range lines {
		commentText, nextBlock := extractLineCommentBody(ext, raw, inBlock)
		inBlock = nextBlock
		if label := matchUntrackedExcuse(lines, idx, ext, commentText); label != "" {
			out = append(out, fmt.Sprintf("%s:%d: untracked_workaround_comment (%s); bind #issue, TASK-ID, or ADR ref or fix underlying workaround", filepath.ToSlash(relPath), idx+1, label))
		}
	}
	return out
}

func matchUntrackedExcuse(lines []string, idx int, ext, commentText string) string {
	if commentText == "" {
		return ""
	}
	match := excuseMarkerRe.FindStringSubmatch(commentText)
	if len(match) < 2 || hasTrackingReference(lines, idx, ext) {
		return ""
	}
	return strings.ToUpper(match[1])
}

// ScanChestertonsFenceStripping rejects comment-only deletion of WORKAROUND/HACK/SAFETY/INVARIANT markers when guarded code is unchanged.
func ScanChestertonsFenceStripping(relPath string, baseSrc, curSrc []byte) []string {
	if len(baseSrc) == 0 || len(curSrc) == 0 || isTestOrFixtureFile(relPath) {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(relPath))
	if !isScannableCodeExt(ext) {
		return nil
	}
	if ext == ".go" {
		return scanGoChestertonsFence(filepath.ToSlash(relPath), baseSrc, curSrc)
	}
	return scanPolyglotChestertonsFence(filepath.ToSlash(relPath), ext, baseSrc, curSrc)
}

func isTestOrFixtureFile(relPath string) bool {
	slash := strings.ToLower(filepath.ToSlash(relPath))
	if strings.Contains(slash, "/testdata/") || strings.Contains(slash, "/__tests__/") || strings.HasPrefix(slash, "testdata/") {
		return true
	}
	base := filepath.Base(slash)
	if strings.HasPrefix(base, "test_") {
		return true
	}
	for _, suf := range testFileExts {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	return false
}

func isScannableCodeExt(ext string) bool {
	switch ext {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".svelte", ".py", ".rs", ".rb", ".java", ".kt", ".cs", ".c", ".cc", ".cpp", ".h", ".hpp":
		return true
	default:
		return false
	}
}

func usesHashComments(ext string) bool {
	return ext == ".py" || ext == ".rb"
}

func extractLineCommentBody(ext, raw string, inBlock bool) (string, bool) {
	if usesHashComments(ext) {
		if idx := findUnquotedSeq(raw, "#"); idx >= 0 {
			return strings.TrimSpace(raw[idx+1:]), false
		}
		return "", false
	}
	if inBlock {
		return consumeBlockCommentLine(raw)
	}
	if idx := findUnquotedSeq(raw, "//"); idx >= 0 {
		return strings.TrimSpace(raw[idx+2:]), false
	}
	if start := findUnquotedSeq(raw, "/*"); start >= 0 {
		return consumeBlockCommentLine(raw[start+2:])
	}
	return "", false
}

func consumeBlockCommentLine(rest string) (string, bool) {
	if end := strings.Index(rest, "*/"); end >= 0 {
		return strings.TrimSpace(rest[:end]), false
	}
	return strings.TrimSpace(rest), true
}

func findUnquotedSeq(line, seq string) int {
	var st quoteScanState
	for i := 0; i < len(line); i++ {
		if st.quote == 0 && strings.HasPrefix(line[i:], seq) {
			return i
		}
		advanceQuoteState(line[i], &st)
	}
	return -1
}

func advanceQuoteState(ch byte, st *quoteScanState) {
	if st.escaped {
		st.escaped = false
		return
	}
	if ch == '\\' && (st.quote == '\'' || st.quote == '"') {
		st.escaped = true
		return
	}
	if st.quote == 0 && (ch == '\'' || ch == '"' || ch == '`') {
		st.quote = ch
		return
	}
	if ch == st.quote {
		st.quote = 0
	}
}

func hasTrackingReference(lines []string, idx int, ext string) bool {
	inBlock := false
	for i := maxInt(0, idx-1); i <= minInt(len(lines)-1, idx+1); i++ {
		c, next := extractLineCommentBody(ext, lines[i], inBlock)
		inBlock = next
		if trackingRefRe.MatchString(c) {
			return true
		}
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func scanGoChestertonsFence(relSlash string, baseSrc, curSrc []byte) []string {
	baseFset, curFset := token.NewFileSet(), token.NewFileSet()
	baseFile, bErr := parser.ParseFile(baseFset, relSlash, baseSrc, parser.ParseComments)
	curFile, cErr := parser.ParseFile(curFset, relSlash, curSrc, parser.ParseComments)
	if bErr != nil || cErr != nil || baseFile == nil || curFile == nil {
		return nil
	}
	baseGuards := collectGoFuncGuardCounts(baseFset, baseFile)
	curGuards := collectGoFuncGuardCounts(curFset, curFile)
	baseBodies := renderGoFuncBodiesCommentFree(baseFile)
	curBodies := renderGoFuncBodiesCommentFree(curFile)
	var out []string
	for fnName, baseCount := range baseGuards {
		if curGuards[fnName] < baseCount && baseBodies[fnName] != "" && baseBodies[fnName] == curBodies[fnName] {
			out = append(out, fmt.Sprintf("%s: chestertons_fence_stripped (%s); deleted WORKAROUND/HACK/SAFETY/INVARIANT comment while guarded function AST remained unchanged", relSlash, fnName))
		}
	}
	return out
}

func collectGoFuncGuardCounts(fset *token.FileSet, f *ast.File) map[string]int {
	counts := make(map[string]int)
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if fenceGuardRe.MatchString(c.Text) {
				if fn := findOwningOrNextGoFunc(fset, f, fset.Position(c.Pos()).Line); fn != "" {
					counts[fn]++
				}
			}
		}
	}
	return counts
}

func findOwningOrNextGoFunc(fset *token.FileSet, f *ast.File, commentLine int) string {
	bestNext, bestDelta := "", 1000000
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil {
			continue
		}
		start, end := fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line
		if commentLine >= start && commentLine <= end {
			return fn.Name.Name
		}
		if delta := start - commentLine; delta > 0 && delta <= 6 && delta < bestDelta {
			bestDelta, bestNext = delta, fn.Name.Name
		}
	}
	return bestNext
}

func renderGoFuncBodiesCommentFree(f *ast.File) map[string]string {
	out := make(map[string]string)
	emptyFset := token.NewFileSet()
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Body == nil {
			continue
		}
		var buf bytes.Buffer
		cp := *fn
		cp.Doc = nil
		if err := format.Node(&buf, emptyFset, &cp); err == nil {
			out[fn.Name.Name] = buf.String()
		}
	}
	return out
}

func scanPolyglotChestertonsFence(relSlash, ext string, baseSrc, curSrc []byte) []string {
	baseLines := strings.Split(string(baseSrc), "\n")
	curLines := strings.Split(string(curSrc), "\n")
	if countRawFenceGuards(ext, curLines) >= countRawFenceGuards(ext, baseLines) {
		return nil
	}
	curNorm := normalizeNonCommentCode(ext, curLines)
	inBlock := false
	for idx, raw := range baseLines {
		c, next := extractLineCommentBody(ext, raw, inBlock)
		inBlock = next
		if fenceGuardRe.MatchString(c) {
			if anchor := extractFollowingCodeAnchor(ext, baseLines, idx+1); anchor != "" && strings.Contains(curNorm, anchor) {
				return []string{fmt.Sprintf("%s:%d: chestertons_fence_stripped; deleted WORKAROUND/HACK/SAFETY/INVARIANT comment while guarded code block remained unchanged", relSlash, idx+1)}
			}
		}
	}
	return nil
}

func countRawFenceGuards(ext string, lines []string) int {
	count, inBlock := 0, false
	for _, raw := range lines {
		c, next := extractLineCommentBody(ext, raw, inBlock)
		inBlock = next
		if fenceGuardRe.MatchString(c) {
			count++
		}
	}
	return count
}

func normalizeNonCommentCode(ext string, lines []string) string {
	var parts []string
	for _, raw := range lines {
		if trimmed := strings.TrimSpace(stripLineCommentFromCode(ext, raw)); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, "\n")
}

func extractFollowingCodeAnchor(ext string, lines []string, startIdx int) string {
	var chunk []string
	for i := startIdx; i < len(lines) && len(chunk) < 3; i++ {
		if code := strings.TrimSpace(stripLineCommentFromCode(ext, lines[i])); code != "" {
			chunk = append(chunk, code)
		}
	}
	return strings.Join(chunk, "\n")
}

func stripLineCommentFromCode(ext, raw string) string {
	marker := "//"
	if usesHashComments(ext) {
		marker = "#"
	}
	if idx := findUnquotedSeq(raw, marker); idx >= 0 {
		return raw[:idx]
	}
	return raw
}
