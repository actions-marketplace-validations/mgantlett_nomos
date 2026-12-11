package astdebt

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

const (
	// DefaultMinCloneLines defines the minimum function LOC required to evaluate Type-2 structural clones.
	DefaultMinCloneLines  = 18
	minNearCloneLines     = 26
	minNearCloneStmtCount = 10
	minNearCloneShared    = 10
	minNearCloneJaccard   = 0.80
)

type cloneBlockCandidate struct {
	file               string
	startLine, endLine int
	loc                int
	hash               string
}

type goShingleCandidate struct {
	file, funcName     string
	startLine, endLine int
	loc                int
	exactHash          string
	shingles           []string
}

// DetectStructuralClones identifies Type-2 exact and Type-3 shingle near-clone AST structures across scanned source files.
// @intent: #CloneGroup
func DetectStructuralClones(files map[string][]byte, minLines int) []CloneGroup {
	if minLines <= 0 {
		minLines = DefaultMinCloneLines
	}
	buckets := extractCloneBucketsParallel(sortedSourceKeys(files), files, minLines)
	return append(buildCloneGroups(buckets), detectNearCloneShinglesExcludingExact(files, buckets)...)
}

// DetectNearCloneShingles identifies Type-3 Go function near-clones sharing >= 10 statement trigrams and >= 0.80 Jaccard similarity (@intent polyglot_ast_gate_spec.md #CloneGroup).
func DetectNearCloneShingles(files map[string][]byte) []CloneGroup {
	buckets := extractCloneBucketsParallel(sortedSourceKeys(files), files, DefaultMinCloneLines)
	return detectNearCloneShinglesExcludingExact(files, buckets)
}

// extractCloneBucketsParallel extracts Type-2 hash buckets across files using a worker pool.
func extractCloneBucketsParallel(keys []string, files map[string][]byte, minLines int) map[string][]cloneBlockCandidate {
	workers := min(max(runtime.GOMAXPROCS(0), 1), max(len(keys), 1))
	results := make([][]cloneBlockCandidate, len(keys))
	var cursor atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				i := int(cursor.Add(1) - 1)
				if i >= len(keys) {
					return
				}
				results[i] = extractFileCloneCandidates(keys[i], files[keys[i]], minLines)
			}
		}()
	}
	wg.Wait()
	buckets := make(map[string][]cloneBlockCandidate)
	for _, list := range results {
		for _, c := range list {
			buckets[c.hash] = append(buckets[c.hash], c)
		}
	}
	return buckets
}

// extractFileCloneCandidates dispatches Go AST or polyglot tree-sitter clone candidate extraction.
func extractFileCloneCandidates(relPath string, src []byte, minLines int) []cloneBlockCandidate {
	if strings.HasSuffix(relPath, ExtGo) {
		return extractGoCloneCandidates(relPath, src, minLines)
	}
	if lang := polyast.DetectLanguage(relPath); polyglotCloneLangs[lang] {
		return extractPolyglotCloneCandidates(lang, relPath, src, minLines)
	}
	return nil
}

// extractGoCloneCandidates hashes AST skeletons for Go functions meeting minLines.
func extractGoCloneCandidates(relPath string, src []byte, minLines int) []cloneBlockCandidate {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, relPath, src, 0)
	if err != nil {
		return nil
	}
	var out []cloneBlockCandidate
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			start, end := fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line
			if loc := end - start + 1; loc >= minLines {
				if skel := buildGoASTSkeleton(fn.Body); len(skel) >= 24 {
					out = append(out, cloneBlockCandidate{file: filepath.ToSlash(relPath), startLine: start, endLine: end, loc: loc, hash: hashSkeleton("go:" + skel)})
				}
			}
		}
	}
	return out
}

// buildGoASTSkeleton serializes normalized control and call structure inside a Go block.
func buildGoASTSkeleton(body *ast.BlockStmt) string {
	var tokens []string
	ast.Inspect(body, func(n ast.Node) bool {
		if n != nil {
			if tag := goNodeStructuralTag(n); tag != "" {
				tokens = append(tokens, tag)
			}
		}
		return n != nil
	})
	return strings.Join(tokens, ";")
}

// goNodeStructuralTag encodes a canonical structural token for an AST node.
func goNodeStructuralTag(n ast.Node) string {
	switch x := n.(type) {
	case *ast.IfStmt:
		return "IF"
	case *ast.ForStmt:
		return "FOR"
	case *ast.RangeStmt:
		return "RANGE"
	case *ast.SwitchStmt, *ast.TypeSwitchStmt:
		return "SWITCH"
	case *ast.CaseClause:
		return "CASE"
	case *ast.ReturnStmt:
		return fmt.Sprintf("RET:%d", len(x.Results))
	case *ast.AssignStmt:
		return fmt.Sprintf("ASN:%s", x.Tok.String())
	case *ast.BinaryExpr:
		return fmt.Sprintf("BIN:%s", x.Op.String())
	case *ast.CallExpr:
		return formatGoCallTag(x)
	default:
		return ""
	}
}

// formatGoCallTag formats a normalized callee/arity tag for a Go CallExpr.
func formatGoCallTag(call *ast.CallExpr) string {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		return fmt.Sprintf("CALL:.%s/%d", sel.Sel.Name, len(call.Args))
	}
	if ident, ok := call.Fun.(*ast.Ident); ok {
		return fmt.Sprintf("CALL:%s/%d", ident.Name, len(call.Args))
	}
	return fmt.Sprintf("CALL:?/%d", len(call.Args))
}

// detectNearCloneShinglesExcludingExact compares 3-statement shingles across Go functions not in the same exact bucket.
func detectNearCloneShinglesExcludingExact(files map[string][]byte, exactBuckets map[string][]cloneBlockCandidate) []CloneGroup {
	var cands []goShingleCandidate
	for _, rel := range sortedSourceKeys(files) {
		if strings.HasSuffix(rel, ExtGo) {
			cands = append(cands, extractGoShingleCandidates(rel, files[rel])...)
		}
	}
	var groups []CloneGroup
	for i := 0; i < len(cands); i++ {
		for j := i + 1; j < len(cands); j++ {
			if cg, ok := compareGoShinglePair(cands[i], cands[j], exactBuckets); ok {
				groups = append(groups, cg)
			}
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Hash < groups[j].Hash })
	return groups
}

// collectNetNewFocusShingleFuncs extracts Go shingle candidates modified or added relative to baseSources.
func collectNetNewFocusShingleFuncs(focusSources, baseSources map[string][]byte) []goShingleCandidate {
	var out []goShingleCandidate
	for _, rel := range sortedSourceKeys(focusSources) {
		norm := filepath.ToSlash(rel)
		if !strings.HasSuffix(norm, ExtGo) {
			continue
		}
		baseSet := make(map[string]bool)
		for _, bc := range extractGoShingleCandidates(norm, baseSources[norm]) {
			baseSet[strings.Join(bc.shingles, "\x00")] = true
		}
		for _, cc := range extractGoShingleCandidates(norm, focusSources[rel]) {
			if !baseSet[strings.Join(cc.shingles, "\x00")] {
				out = append(out, cc)
			}
		}
	}
	return out
}

// matchFocusAgainstSiblingShingles pairs modified Go shingle candidates against unmodified corpus siblings.
func matchFocusAgainstSiblingShingles(focus, siblings []goShingleCandidate, exactBuckets map[string][]cloneBlockCandidate) []CloneGroup {
	var groups []CloneGroup
	for _, f := range focus {
		for _, s := range siblings {
			if f.file != s.file || f.startLine != s.startLine {
				if cg, ok := compareGoShinglePair(f, s, exactBuckets); ok {
					groups = append(groups, cg)
				}
			}
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Hash < groups[j].Hash })
	return groups
}

// extractGoShingleCandidates builds sorted 3-statement AST shingle sets for Go functions >= 26 LOC.
func extractGoShingleCandidates(relPath string, src []byte) []goShingleCandidate {
	if len(src) == 0 {
		return nil
	}
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, relPath, src, 0)
	if err != nil {
		return nil
	}
	canon := filepath.ToSlash(relPath)
	var out []goShingleCandidate
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		start, end := fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line
		if loc := end - start + 1; loc >= minNearCloneLines {
			stmts := collectGoStmtShapeTokens(fn.Body)
			if shingles := buildSortedStmtTrigrams(stmts); len(stmts) >= minNearCloneStmtCount && len(shingles) >= minNearCloneShared {
				out = append(out, goShingleCandidate{file: canon, funcName: fn.Name.Name, startLine: start, endLine: end, loc: loc, exactHash: hashSkeleton("go:" + buildGoASTSkeleton(fn.Body)), shingles: shingles})
			}
		}
	}
	return out
}

// compareGoShinglePair evaluates Jaccard trigram similarity between two Go functions.
func compareGoShinglePair(a, b goShingleCandidate, exactBuckets map[string][]cloneBlockCandidate) (CloneGroup, bool) {
	if a.exactHash != "" && a.exactHash == b.exactHash && len(exactBuckets[a.exactHash]) >= 2 {
		return CloneGroup{}, false
	}
	minLen, maxLen := min(len(a.shingles), len(b.shingles)), max(len(a.shingles), len(b.shingles))
	if minLen < minNearCloneShared || float64(minLen)/float64(maxLen) < minNearCloneJaccard {
		return CloneGroup{}, false
	}
	inter := countSortedIntersection(a.shingles, b.shingles)
	if union := len(a.shingles) + len(b.shingles) - inter; inter < minNearCloneShared || float64(inter)/float64(union) < minNearCloneJaccard {
		return CloneGroup{}, false
	}
	first, second := a, b
	if b.file < a.file || (b.file == a.file && b.startLine < a.startLine) {
		first, second = b, a
	}
	return CloneGroup{
		Hash:        hashSkeleton(fmt.Sprintf("shingle:%s:%d:%s:%d", first.file, first.startLine, second.file, second.startLine)),
		LineCount:   max(first.loc, second.loc),
		Occurrences: []CloneOccurrence{{File: first.file, StartLine: first.startLine, EndLine: first.endLine}, {File: second.file, StartLine: second.startLine, EndLine: second.endLine}},
	}, true
}

// hashSkeleton computes a short deterministic SHA-256 prefix digest of a normalized skeleton.
func hashSkeleton(skel string) string {
	sum := sha256.Sum256([]byte(skel))
	return hex.EncodeToString(sum[:8])
}

// buildCloneGroups converts multi-occurrence skeleton hash buckets into sorted CloneGroups.
func buildCloneGroups(buckets map[string][]cloneBlockCandidate) []CloneGroup {
	var groups []CloneGroup
	for hash, list := range buckets {
		if len(list) < 2 {
			continue
		}
		occs := make([]CloneOccurrence, 0, len(list))
		maxLOC := 0
		for _, item := range list {
			maxLOC = max(maxLOC, item.loc)
			occs = append(occs, CloneOccurrence{File: item.file, StartLine: item.startLine, EndLine: item.endLine})
		}
		groups = append(groups, CloneGroup{Hash: hash, LineCount: maxLOC, Occurrences: occs})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Hash < groups[j].Hash })
	return groups
}

// FormatCloneViolations renders structural clone groups into actionable Law 6 violation strings.
// @intent: #CloneGroup
func FormatCloneViolations(clones []CloneGroup) []string {
	var violations []string
	for _, cg := range clones {
		if len(cg.Occurrences) >= 2 {
			locs := make([]string, len(cg.Occurrences))
			for i, occ := range cg.Occurrences {
				locs[i] = fmt.Sprintf("%s:%d-%d", occ.File, occ.StartLine, occ.EndLine)
			}
			violations = append(violations, fmt.Sprintf("structural AST clone [%s] (%d lines duplicated across %d locations: %s) -> [SEAM: consolidate duplicate logic into a single shared canonical function (Law 6)]", cg.Hash[:8], cg.LineCount, len(cg.Occurrences), strings.Join(locs, ", ")))
		}
	}
	return violations
}
