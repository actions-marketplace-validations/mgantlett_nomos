// Package astdebt computes Go AST cognitive debt scores, structural clones, and magic-string duplication.
package astdebt

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// FileMetric records lines of code and cognitive debt score for a file (#FileMetric).
type FileMetric struct {
	Name string `json:"name"`
	LOC  int    `json:"loc"`
	CDS  int    `json:"cds"`
}

// FunctionMetric records complexity and LOC for an individual function (#FunctionMetric).
type FunctionMetric struct {
	File       string `json:"file"`
	Line       int    `json:"line"`
	Name       string `json:"name"`
	Complexity int    `json:"complexity"`
	LOC        int    `json:"loc"`
}

// Thresholds captures the numerical quality bounds for gates (#Thresholds).
type Thresholds struct {
	MinCoverage               float64 `json:"min_coverage"`
	MinDocstringDensity       int     `json:"min_docstring_density"`
	MinTraceabilityDensity    int     `json:"min_traceability_density"`
	MaxCDS                    int     `json:"max_cds"`
	MaxComplexity             int     `json:"max_complexity"`
	MaxFuncLOC                int     `json:"max_func_loc"`
	MaxFileLOC                int     `json:"max_file_loc"`
	MaxFuncParams             int     `json:"max_func_params"`
	MinCloneLines             int     `json:"min_clone_lines"`
	MaxMagicStringDuplication int     `json:"max_magic_string_duplication"`
	MaxPackageFiles           int     `json:"max_package_files"`
	MaxPackageLOC             int     `json:"max_package_loc"`
}

// DefaultThresholds returns canonical statutory quality gate thresholds (@intent polyglot_ast_gate_spec.md #Thresholds).
func DefaultThresholds() Thresholds {
	return Thresholds{
		MinCoverage: 55.0, MinDocstringDensity: 10, MinTraceabilityDensity: 50,
		MaxCDS: 45, MaxComplexity: 15, MaxFuncLOC: 60, MaxFileLOC: 400, MaxFuncParams: 8,
		MinCloneLines: 18, MaxMagicStringDuplication: 2, MaxPackageFiles: 40, MaxPackageLOC: 5000,
	}
}

// FunctionDebt captures cyclomatic complexity and cognitive debt score (#FunctionDebt).
type FunctionDebt struct {
	Name       string `json:"name"`
	File       string `json:"file"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	LOC        int    `json:"loc"`
	Complexity int    `json:"complexity"`
	DebtScore  int    `json:"debt_score"`
}

// FileDebtReport aggregates cognitive debt metrics across all functions in a file (#FileDebtReport).
type FileDebtReport struct {
	Path      string         `json:"path"`
	TotalLOC  int            `json:"total_loc"`
	DebtScore int            `json:"debt_score"`
	Functions []FunctionDebt `json:"functions"`
}

// WorkspaceDebtReport represents aggregate cognitive debt across analyzed source files (#WorkspaceDebtReport).
type WorkspaceDebtReport struct {
	TotalFiles int              `json:"total_files"`
	TotalDebt  int              `json:"total_debt"`
	CleanFiles int              `json:"clean_files"`
	DebtFiles  int              `json:"debt_files"`
	Files      []FileDebtReport `json:"files"`
}

// TokenEntropy represents lexical token probability and frequency distribution (#TokenEntropy).
type TokenEntropy struct {
	Token string  `json:"token"`
	Count int     `json:"count"`
	P     float64 `json:"p"`
}

// FileEntropyReport represents Shannon information entropy H(X) for a source file (#FileEntropyReport).
type FileEntropyReport struct {
	Path         string         `json:"path"`
	TotalTokens  int            `json:"total_tokens"`
	UniqueTokens int            `json:"unique_tokens"`
	Entropy      float64        `json:"entropy"`
	TopTokens    []TokenEntropy `json:"top_tokens"`
}

// WorkspaceEntropyReport aggregates Shannon information entropy across the workspace (#WorkspaceEntropyReport).
type WorkspaceEntropyReport struct {
	TotalFiles  int                 `json:"total_files"`
	TotalTokens int                 `json:"total_tokens"`
	MeanEntropy float64             `json:"mean_entropy"`
	Files       []FileEntropyReport `json:"files"`
}

// CloneOccurrence identifies the exact file location of a structural clone block (#CloneOccurrence).
type CloneOccurrence struct {
	File      string `json:"file"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// CloneGroup represents a cluster of structurally duplicated code blocks (#CloneGroup).
type CloneGroup struct {
	Hash        string            `json:"hash"`
	LineCount   int               `json:"line_count"`
	Occurrences []CloneOccurrence `json:"occurrences"`
}

// CalculateFunctionDebt computes penalty points exceeding maximum complexity and line length.
func CalculateFunctionDebt(loc, complexity, maxLoc, maxComp int) int {
	return max(complexity-maxComp, 0)*10 + max(loc-maxLoc, 0)*2
}

// CalculateShannonEntropy calculates information entropy H(X) = -sum(p * log2(p)).
func CalculateShannonEntropy(tokens []string) (float64, []TokenEntropy) {
	if len(tokens) == 0 {
		return 0.0, nil
	}
	freq := make(map[string]int, len(tokens))
	for _, tok := range tokens {
		freq[tok]++
	}
	total := float64(len(tokens))
	var entropy float64
	tokenEntropies := make([]TokenEntropy, 0, len(freq))
	for tok, count := range freq {
		p := float64(count) / total
		entropy -= p * math.Log2(p)
		tokenEntropies = append(tokenEntropies, TokenEntropy{Token: tok, Count: count, P: p})
	}
	sort.Slice(tokenEntropies, func(i, j int) bool { return tokenEntropies[i].Count > tokenEntropies[j].Count })
	return entropy, tokenEntropies
}

// AnalyzeFileDebt extracts cognitive debt metrics from Go or polyglot source.
func AnalyzeFileDebt(filePath string, src []byte, maxComp, maxFuncLOC int) (*FileDebtReport, error) {
	if strings.HasSuffix(filePath, ".go") {
		return analyzeGoFileDebt(filePath, src, maxComp, maxFuncLOC)
	}
	if lang := polyast.DetectLanguage(filePath); lang != "" {
		return analyzePolyglotFileDebt(filePath, src, maxComp, maxFuncLOC)
	}
	return nil, types.NewNomosError(types.ErrCodeCore, "failed parsing source %s: unsupported format", filePath)
}

// analyzeGoFileDebt computes function and file cognitive debt across a Go AST file.
func analyzeGoFileDebt(filePath string, src []byte, maxComp, maxFuncLOC int) (*FileDebtReport, error) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, filePath, src, parser.ParseComments)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "failed parsing source %s: %v", filePath, err)
	}
	var funcDebts []FunctionDebt
	totalDebt := 0
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			start, end := fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line
			loc, comp := end-start+1, CalculateCyclomaticComplexity(fn)
			debt := CalculateFunctionDebt(loc, comp, maxFuncLOC, maxComp)
			funcDebts = append(funcDebts, FunctionDebt{Name: fn.Name.Name, File: filePath, StartLine: start, EndLine: end, LOC: loc, Complexity: comp, DebtScore: debt})
			totalDebt += debt
		}
	}
	return &FileDebtReport{Path: filePath, TotalLOC: fset.Position(node.End()).Line, DebtScore: totalDebt, Functions: funcDebts}, nil
}

// analyzePolyglotFileDebt computes function and file cognitive debt across a non-Go source file.
func analyzePolyglotFileDebt(filePath string, src []byte, maxComp, maxFuncLOC int) (*FileDebtReport, error) {
	engine, err := polyast.GetDefaultEngine()
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "failed initializing treesitter engine: %v", err)
	}
	rep, err := engine.ParseAndEvaluate(context.Background(), filePath, src)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "failed parsing source %s: %v", filePath, err)
	}
	var funcDebts []FunctionDebt
	totalDebt := 0
	for _, fn := range rep.Functions {
		debt := CalculateFunctionDebt(fn.LOC, fn.Complexity, maxFuncLOC, maxComp)
		funcDebts = append(funcDebts, FunctionDebt{Name: fn.Name, File: filePath, StartLine: fn.Line, EndLine: fn.Line + fn.LOC - 1, LOC: fn.LOC, Complexity: fn.Complexity, DebtScore: debt})
		totalDebt += debt
	}
	return &FileDebtReport{Path: filePath, TotalLOC: strings.Count(string(src), "\n") + 1, DebtScore: totalDebt, Functions: funcDebts}, nil
}

// CalculateCyclomaticComplexity computes McCabe cyclomatic complexity for a Go function.
func CalculateCyclomaticComplexity(fn *ast.FuncDecl) int {
	if fn == nil || fn.Body == nil {
		return 1
	}
	comp := 1
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.CaseClause, *ast.CommClause:
			comp++
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				comp++
			}
		}
		return true
	})
	return comp
}

// CloneLangFamily returns the canonical structural clone language family for relPath, or "".
func CloneLangFamily(relPath string) string {
	if strings.HasSuffix(relPath, ExtGo) {
		return "go"
	}
	if lang := polyast.DetectLanguage(relPath); polyglotCloneLangs[lang] {
		return lang
	}
	return ""
}

// DetectFocusedCorpusClones matches net-new exact and shingle clones in focusSources against unmodified corpus siblings.
// @intent polyglot_ast_gate_spec.md #CloneGroup
func DetectFocusedCorpusClones(focusSources, baseSources map[string][]byte, minLines int, walkSiblingCorpus func(langs map[string]bool, visit func(relPath string, src []byte))) []CloneGroup {
	if minLines <= 0 {
		minLines = DefaultMinCloneLines
	}
	targetHashes, langs, buckets := collectNetNewFocusClones(focusSources, baseSources, minLines)
	shingleFocus := collectNetNewFocusShingleFuncs(focusSources, baseSources)
	if len(shingleFocus) > 0 {
		langs["go"] = true
	}
	if (len(targetHashes) == 0 && len(shingleFocus) == 0) || walkSiblingCorpus == nil {
		return nil
	}
	var siblingShingles []goShingleCandidate
	walkSiblingCorpus(langs, func(relPath string, src []byte) {
		for _, c := range extractFileCloneCandidates(relPath, src, minLines) {
			if targetHashes[c.hash] {
				buckets[c.hash] = append(buckets[c.hash], c)
			}
		}
		if len(shingleFocus) > 0 && strings.HasSuffix(relPath, ExtGo) {
			siblingShingles = append(siblingShingles, extractGoShingleCandidates(relPath, src)...)
		}
	})
	groups := buildCloneGroups(buckets)
	return append(groups, matchFocusAgainstSiblingShingles(shingleFocus, siblingShingles, buckets)...)
}

// collectNetNewFocusClones isolates clone hashes introduced or multiplied in focusSources relative to baseSources.
func collectNetNewFocusClones(focusSources, baseSources map[string][]byte, minLines int) (map[string]bool, map[string]bool, map[string][]cloneBlockCandidate) {
	totalCount := make(map[string]int)
	var allCands []cloneBlockCandidate
	curByFile := make(map[string]map[string]int, len(focusSources))
	baseByFile := make(map[string]map[string]int, len(focusSources))
	for _, rel := range sortedSourceKeys(focusSources) {
		norm := filepath.ToSlash(rel)
		cands := extractFileCloneCandidates(norm, focusSources[rel], minLines)
		allCands = append(allCands, cands...)
		curByFile[norm] = countCandidateHashes(cands, totalCount)
		baseByFile[norm] = countCandidateHashes(extractFileCloneCandidates(norm, baseSources[norm], minLines), nil)
	}
	targetHashes, langs := make(map[string]bool), make(map[string]bool)
	buckets := make(map[string][]cloneBlockCandidate)
	for _, c := range allCands {
		if curByFile[c.file][c.hash] > baseByFile[c.file][c.hash] && totalCount[c.hash] < 2 {
			targetHashes[c.hash] = true
			if fam := CloneLangFamily(c.file); fam != "" {
				langs[fam] = true
			}
			buckets[c.hash] = append(buckets[c.hash], c)
		}
	}
	return targetHashes, langs, buckets
}

// countCandidateHashes tallies per-file and optional global clone hash occurrences.
func countCandidateHashes(cands []cloneBlockCandidate, total map[string]int) map[string]int {
	counts := make(map[string]int, len(cands))
	for _, c := range cands {
		counts[c.hash]++
		if total != nil {
			total[c.hash]++
		}
	}
	return counts
}

// EnrichCDSViolations appends file decomposition blueprints and structural clone diagnostics to CDS violations.
// @intent: #FileDebtReport
func EnrichCDSViolations(root string, metrics []FileMetric, sources map[string][]byte, thresh Thresholds, checkClones bool) []string {
	var violations []string
	for _, f := range metrics {
		if f.CDS > thresh.MaxCDS {
			msg := fmt.Sprintf("%s has cognitive debt %d (exceeds max %d)", f.Name, f.CDS, thresh.MaxCDS)
			violations = append(violations, msg+PrescribeFileDecomposition(root, f.Name, sources[f.Name], f.LOC, f.CDS, thresh.MaxComplexity, thresh.MaxFuncLOC))
		}
	}
	if checkClones && len(sources) > 0 {
		minLines := thresh.MinCloneLines
		if minLines <= 0 {
			minLines = DefaultMinCloneLines
		}
		violations = append(violations, FormatCloneViolations(DetectStructuralClones(sources, minLines))...)
		violations = append(violations, DetectPolyglotDesignSlop(root, sources)...)
	}
	return violations
}

// EnrichFileLOCViolations appends baseline deltas and top extraction candidate functions to LOC violations.
// @intent: #FileMetric
func EnrichFileLOCViolations(root string, metrics []FileMetric, thresh Thresholds) []string {
	var violations []string
	for _, f := range metrics {
		if f.LOC > thresh.MaxFileLOC {
			msg := fmt.Sprintf("%s has %d LOC (exceeds max %d)", f.Name, f.LOC, thresh.MaxFileLOC)
			if src, err := os.ReadFile(filepath.Join(root, f.Name)); err == nil {
				msg += PrescribeFileDecomposition(root, f.Name, src, f.LOC, 0, thresh.MaxComplexity, thresh.MaxFuncLOC)
			}
			violations = append(violations, msg)
		}
	}
	return violations
}
