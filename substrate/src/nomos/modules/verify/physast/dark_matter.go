package physast

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// DarkMatterPair describes two frequently co-mutating files with zero direct AST import edge (#DarkMatterPair).
type DarkMatterPair struct {
	FileA       string `json:"file_a"`
	FileB       string `json:"file_b"`
	CoCommits   int    `json:"co_commits"`
	CouplingPct int    `json:"coupling_pct"`
}

const (
	darkMatterMaxCommits     = 120
	darkMatterMaxCommitFiles = 25
	darkMatterMinCoCommits   = 3
	darkMatterMinCouplingPct = 65
	darkMatterMaxPairs       = 10
)

// ScanDarkMatterCoChanges mines bounded Git history for entangled file pairs with zero direct AST import edge (@intent polyglot_ast_gate_spec.md #DarkMatterPair).
func ScanDarkMatterCoChanges(repoRoot string, sources map[string][]byte) []DarkMatterPair {
	if strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	outBytes, err := workspace.SafeGitCommand(repoRoot, "log", "-n", "120", "--name-only", "--pretty=format:--COMMIT--").Output()
	if err != nil || len(outBytes) == 0 {
		return nil
	}
	commits := parseDarkMatterCommitBatches(string(outBytes), sources)
	if len(commits) < darkMatterMinCoCommits {
		return nil
	}
	fileCounts, pairCounts := countCoChangePairs(commits)
	var graph *pkgImportGraph
	if len(sources) > 0 {
		graph = buildPackageImportGraph(sources)
	}
	return rankDarkMatterPairs(fileCounts, pairCounts, graph)
}

// LookupFileDarkMatterPeers returns up to 2 hidden co-change peer files for relFile lacking a direct AST import edge.
func LookupFileDarkMatterPeers(repoRoot, relFile string) []string {
	target := filepath.ToSlash(filepath.Clean(relFile))
	if target == "" || strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	pairs := ScanDarkMatterCoChanges(repoRoot, nil)
	var peers []string
	for _, p := range pairs {
		if p.FileA == target {
			peers = append(peers, p.FileB)
		} else if p.FileB == target {
			peers = append(peers, p.FileA)
		}
		if len(peers) >= 2 {
			break
		}
	}
	return peers
}

func parseDarkMatterCommitBatches(raw string, sources map[string][]byte) [][]string {
	var batches [][]string
	var cur []string
	seen := make(map[string]bool)
	flush := func() {
		if len(cur) >= 2 && len(cur) <= darkMatterMaxCommitFiles {
			sort.Strings(cur)
			batches = append(batches, cur)
		}
		cur = nil
		seen = make(map[string]bool)
	}
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "--COMMIT--" {
			flush()
			continue
		}
		if trimmed == "" {
			continue
		}
		slash := filepath.ToSlash(filepath.Clean(trimmed))
		if seen[slash] || polyast.IsPhysicsTestFile(slash) || !polyast.IsCodeFamilyLanguage(polyast.DetectLanguage(slash)) {
			continue
		}
		if len(sources) > 0 {
			if _, ok := sources[slash]; !ok {
				continue
			}
		}
		seen[slash] = true
		cur = append(cur, slash)
	}
	flush()
	if len(batches) > darkMatterMaxCommits {
		return batches[:darkMatterMaxCommits]
	}
	return batches
}

func countCoChangePairs(batches [][]string) (map[string]int, map[string]int) {
	fileCounts := make(map[string]int)
	pairCounts := make(map[string]int)
	for _, files := range batches {
		for i := 0; i < len(files); i++ {
			fileCounts[files[i]]++
			for j := i + 1; j < len(files); j++ {
				if polyast.DirOfSlashPath(files[i]) == polyast.DirOfSlashPath(files[j]) {
					continue
				}
				pairCounts[files[i]+"\x00"+files[j]]++
			}
		}
	}
	return fileCounts, pairCounts
}

func rankDarkMatterPairs(fileCounts, pairCounts map[string]int, graph *pkgImportGraph) []DarkMatterPair {
	var pairs []DarkMatterPair
	for key, co := range pairCounts {
		if co < darkMatterMinCoCommits {
			continue
		}
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) != 2 {
			continue
		}
		fa, fb := parts[0], parts[1]
		if hasDirectPkgEdge(graph, fa, fb) || hasSharedInternalContractPkg(graph, fa, fb) {
			continue
		}
		denom := min(fileCounts[fa], fileCounts[fb])
		if denom <= 0 {
			continue
		}
		pct := (co * 100) / denom
		if pct < darkMatterMinCouplingPct {
			continue
		}
		pairs = append(pairs, DarkMatterPair{FileA: fa, FileB: fb, CoCommits: co, CouplingPct: pct})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].CoCommits != pairs[j].CoCommits {
			return pairs[i].CoCommits > pairs[j].CoCommits
		}
		if pairs[i].CouplingPct != pairs[j].CouplingPct {
			return pairs[i].CouplingPct > pairs[j].CouplingPct
		}
		return pairs[i].FileA < pairs[j].FileA
	})
	if len(pairs) > darkMatterMaxPairs {
		return pairs[:darkMatterMaxPairs]
	}
	return pairs
}

func hasDirectPkgEdge(g *pkgImportGraph, fa, fb string) bool {
	if g == nil {
		return false
	}
	da, db := polyast.DirOfSlashPath(fa), polyast.DirOfSlashPath(fb)
	if da == db {
		return true
	}
	if g.outEdges[da][db] != "" || g.outEdges[db][da] != "" {
		return true
	}
	return false
}

func hasSharedInternalContractPkg(g *pkgImportGraph, fa, fb string) bool {
	if g == nil {
		return false
	}
	da, db := polyast.DirOfSlashPath(fa), polyast.DirOfSlashPath(fb)
	outA, outB := g.outEdges[da], g.outEdges[db]
	if len(outA) == 0 || len(outB) == 0 {
		return false
	}
	for target := range outA {
		if target != da && target != db && outB[target] != "" {
			return true
		}
	}
	return false
}
