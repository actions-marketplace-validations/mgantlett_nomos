// Package sensorsummary implements Composite-Set Jaccard cross-file taxonomy duplication detection.
// @intent polyglot_ast_gate_spec.md
package sensorsummary

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	minTaxonomySetSize = 4
	maxTaxonomySetSize = 64
	minClusterFiles    = 3
)

// TaxonomySetSite records a single extracted string-literal taxonomy set in a non-test Go file.
type TaxonomySetSite struct {
	File   string   `json:"file"`
	Line   int      `json:"line"`
	Tokens []string `json:"tokens"`
}

// TaxonomyJaccardCluster groups cross-file TaxonomySetSite entries connected by >=0.50 Jaccard overlap.
type TaxonomyJaccardCluster struct {
	FileCount    int               `json:"file_count"`
	SampleTokens []string          `json:"sample_tokens"`
	Sites        []TaxonomySetSite `json:"sites"`
}

// ScanTaxonomyJaccardClusters extracts composite map/slice literals, multi-value case arms, and || string chains
// across non-test Go sources and returns clusters spanning >=3 files with |A∩B|>=4 and Jaccard>=0.50 (@intent polyglot_ast_gate_spec.md).
func ScanTaxonomyJaccardClusters(nonTestSources map[string][]byte) []TaxonomyJaccardCluster {
	files := sortedGoProductionPaths(nonTestSources)
	var sites []TaxonomySetSite
	for _, rel := range files {
		sites = append(sites, extractFileTaxonomySites(rel, nonTestSources[rel])...)
	}
	if len(sites) < minClusterFiles {
		return nil
	}
	return clusterTaxonomySites(sites)
}

// EvaluateTaxonomyJaccardGate runs ScanTaxonomyJaccardClusters over MemoizedCorpusSourceMap and applies brownfield diff ratcheting.
func EvaluateTaxonomyJaccardGate(ctx *vscope.VerifyContext, repoRoot, targetDir string) ([]string, error) {
	sources, err := vscope.MemoizedCorpusSourceMap(ctx, targetDir)
	if err != nil {
		return nil, err
	}
	clusters := ScanTaxonomyJaccardClusters(sources)
	if len(clusters) == 0 {
		return nil, nil
	}
	ratchetScope := resolveTaxonomyRatchetScope(ctx, repoRoot, targetDir)
	var violations []string
	for _, cl := range clusters {
		if len(ratchetScope) > 0 && !clusterTouchesScope(cl, ratchetScope) {
			continue
		}
		violations = append(violations, formatTaxonomyClusterViolation(cl))
	}
	return violations, nil
}

func resolveTaxonomyRatchetScope(ctx *vscope.VerifyContext, repoRoot, targetDir string) map[string]bool {
	if ctx == nil || ctx.Strict {
		return nil
	}
	cfg := vscope.ResolveVerifyConfig(ctx)
	if strings.TrimSpace(cfg.Governance.QualityGates.RatchetMode) == "" {
		return nil
	}
	modified := vscope.GetModifiedFilesInScope(ctx, repoRoot)
	scope := make(map[string]bool, len(modified))
	for _, m := range modified {
		abs := m
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(repoRoot, m)
		}
		if rel, err := filepath.Rel(targetDir, abs); err == nil && !strings.HasPrefix(rel, "..") {
			scope[filepath.ToSlash(rel)] = true
		}
		scope[filepath.ToSlash(m)] = true
	}
	return scope
}

func clusterTouchesScope(cl TaxonomyJaccardCluster, scope map[string]bool) bool {
	for _, s := range cl.Sites {
		if scope[filepath.ToSlash(s.File)] {
			return true
		}
	}
	return false
}

func formatTaxonomyClusterViolation(cl TaxonomyJaccardCluster) string {
	locs := make([]string, 0, len(cl.Sites))
	seen := make(map[string]bool)
	for _, s := range cl.Sites {
		if seen[s.File] {
			continue
		}
		seen[s.File] = true
		locs = append(locs, fmt.Sprintf("%s:%d", s.File, s.Line))
		if len(locs) >= 4 {
			break
		}
	}
	return fmt.Sprintf(
		"taxonomy_jaccard_duplication (%d files share set [%s]: %s)",
		cl.FileCount,
		strings.Join(cl.SampleTokens, ", "),
		strings.Join(locs, ", "),
	)
}

func sortedGoProductionPaths(nonTestSources map[string][]byte) []string {
	out := make([]string, 0, len(nonTestSources))
	for rel := range nonTestSources {
		slash := filepath.ToSlash(rel)
		if !strings.HasSuffix(slash, ".go") || workspace.IsPolyglotTestPath(slash) || strings.Contains(slash, "/testdata/") {
			continue
		}
		out = append(out, slash)
	}
	sort.Strings(out)
	return out
}

func extractFileTaxonomySites(relSlash string, src []byte) []TaxonomySetSite {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, relSlash, src, 0)
	if err != nil {
		return nil
	}
	visitedOr := make(map[ast.Node]bool)
	var sites []TaxonomySetSite
	ast.Inspect(node, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		toks, line := extractNodeTaxonomyTokens(fset, n, visitedOr)
		if len(toks) >= minTaxonomySetSize && len(toks) <= maxTaxonomySetSize {
			sites = append(sites, TaxonomySetSite{File: relSlash, Line: line, Tokens: toks})
		}
		return true
	})
	return sites
}

func extractNodeTaxonomyTokens(fset *token.FileSet, n ast.Node, visitedOr map[ast.Node]bool) ([]string, int) {
	switch x := n.(type) {
	case *ast.CompositeLit:
		return normalizeTaxonomySet(extractCompositeLitStrings(x)), fset.Position(x.Pos()).Line
	case *ast.CaseClause:
		if len(x.List) < minTaxonomySetSize {
			return nil, 0
		}
		return normalizeTaxonomySet(extractExprSliceStrings(x.List)), fset.Position(x.Pos()).Line
	case *ast.BinaryExpr:
		if x.Op != token.LOR || visitedOr[x] {
			return nil, 0
		}
		return normalizeTaxonomySet(flattenOrChainEqualityLiterals(x, visitedOr)), fset.Position(x.Pos()).Line
	default:
		return nil, 0
	}
}

func extractCompositeLitStrings(lit *ast.CompositeLit) []string {
	_, isMap := lit.Type.(*ast.MapType)
	var raw []string
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if ok && isMap {
			if s, valid := stringLiteralValue(kv.Key); valid {
				raw = append(raw, s)
			}
			continue
		}
		target := el
		if ok {
			target = kv.Value
		}
		if s, valid := stringLiteralValue(target); valid {
			raw = append(raw, s)
		}
	}
	return raw
}

func extractExprSliceStrings(exprs []ast.Expr) []string {
	var raw []string
	for _, ex := range exprs {
		if s, valid := stringLiteralValue(ex); valid {
			raw = append(raw, s)
		}
	}
	return raw
}

func flattenOrChainEqualityLiterals(expr ast.Expr, visitedOr map[ast.Node]bool) []string {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok {
		return nil
	}
	if bin.Op == token.LOR {
		visitedOr[bin] = true
		left := flattenOrChainEqualityLiterals(bin.X, visitedOr)
		return append(left, flattenOrChainEqualityLiterals(bin.Y, visitedOr)...)
	}
	if bin.Op != token.EQL {
		return nil
	}
	if s, valid := stringLiteralValue(bin.Y); valid {
		return []string{s}
	}
	if s, valid := stringLiteralValue(bin.X); valid {
		return []string{s}
	}
	return nil
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
	bl, ok := expr.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(bl.Value)
	if err != nil {
		return "", false
	}
	return val, isEligibleTaxonomyToken(val)
}

func isEligibleTaxonomyToken(val string) bool {
	if len(val) < 2 || len(val) > 40 {
		return false
	}
	return !strings.ContainsAny(val, " \t\r\n")
}

func normalizeTaxonomySet(raw []string) []string {
	if len(raw) < minTaxonomySetSize {
		return nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	sort.Strings(out)
	return out
}

func clusterTaxonomySites(sites []TaxonomySetSite) []TaxonomyJaccardCluster {
	adj := buildJaccardAdjacency(sites)
	visited := make([]bool, len(sites))
	var clusters []TaxonomyJaccardCluster
	for i := range sites {
		if visited[i] || len(adj[i]) == 0 {
			continue
		}
		comp := collectConnectedSites(i, sites, adj, visited)
		files := countDistinctSiteFiles(comp)
		if files < minClusterFiles {
			continue
		}
		clusters = append(clusters, TaxonomyJaccardCluster{
			FileCount:    files,
			SampleTokens: sampleClusterTokens(comp),
			Sites:        comp,
		})
	}
	sort.Slice(clusters, func(i, j int) bool {
		if clusters[i].FileCount != clusters[j].FileCount {
			return clusters[i].FileCount > clusters[j].FileCount
		}
		return clusters[i].Sites[0].File < clusters[j].Sites[0].File
	})
	return clusters
}

func buildJaccardAdjacency(sites []TaxonomySetSite) [][]int {
	adj := make([][]int, len(sites))
	for i := 0; i < len(sites); i++ {
		for j := i + 1; j < len(sites); j++ {
			if sites[i].File == sites[j].File {
				continue
			}
			if hasTaxonomyJaccardEdge(sites[i].Tokens, sites[j].Tokens) {
				adj[i] = append(adj[i], j)
				adj[j] = append(adj[j], i)
			}
		}
	}
	return adj
}

func hasTaxonomyJaccardEdge(a, b []string) bool {
	inter := countSortedIntersection(a, b)
	if inter < minTaxonomySetSize {
		return false
	}
	union := len(a) + len(b) - inter
	return inter*2 >= union
}

func countSortedIntersection(a, b []string) int {
	i, j, count := 0, 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			count++
			i++
			j++
		case a[i] < b[j]:
			i++
		default:
			j++
		}
	}
	return count
}

func collectConnectedSites(start int, sites []TaxonomySetSite, adj [][]int, visited []bool) []TaxonomySetSite {
	queue := []int{start}
	visited[start] = true
	var comp []TaxonomySetSite
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		comp = append(comp, sites[cur])
		for _, nxt := range adj[cur] {
			if !visited[nxt] {
				visited[nxt] = true
				queue = append(queue, nxt)
			}
		}
	}
	sort.Slice(comp, func(i, j int) bool {
		if comp[i].File != comp[j].File {
			return comp[i].File < comp[j].File
		}
		return comp[i].Line < comp[j].Line
	})
	return comp
}

func countDistinctSiteFiles(sites []TaxonomySetSite) int {
	seen := make(map[string]bool, len(sites))
	for _, s := range sites {
		seen[s.File] = true
	}
	return len(seen)
}

func sampleClusterTokens(sites []TaxonomySetSite) []string {
	if len(sites) == 0 {
		return nil
	}
	toks := sites[0].Tokens
	if len(toks) > 5 {
		return toks[:5]
	}
	return toks
}
