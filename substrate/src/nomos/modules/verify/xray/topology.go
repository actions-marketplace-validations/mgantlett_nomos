// Package xray implements polyglot dependency spine, branch, and unreached file cartography.
package xray

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	maxSampledEntrypoints = 16
	maxSampledBranches    = 120
	maxSampledDust        = 120
)

type topologyBuildInput struct {
	absRoot        string
	nonTestSources map[string][]byte
	hotspotsByFile map[string]*XrayHotspot
	testFiles      map[string][]byte
}

type topologyGraphState struct {
	files        []string
	fileSet      map[string]bool
	adj          map[string][]string
	inDegree     map[string]int
	outDegree    map[string]int
	prodRoots    []string
	auxTestReach map[string]bool
}

type spineWalker struct {
	adj        map[string][]string
	depthMap   map[string]int
	outDegree  map[string]int
	hotspots   map[string]*XrayHotspot
	memoLen    map[string]int
	memoWeight map[string]int
	memoNext   map[string]string
	visiting   map[string]bool
}

type spineCandidate struct {
	length int
	weight int
	key    string
}

// EvaluateUnreachedFilesGate scans rootDir and returns violations when unreached files exceed baselineUnreached (@intent polyglot_ast_gate_spec.md #XrayTopologyGraph).
func EvaluateUnreachedFilesGate(rootDir string, baselineUnreached int) ([]string, error) {
	rep, err := ScanRepository(rootDir, DefaultScanOptions())
	if err != nil {
		return nil, err
	}
	ceil := max(baselineUnreached, 0)
	if rep.UnreachedFiles <= ceil {
		return nil, nil
	}
	return formatUnreachedViolations(rep, ceil), nil
}

func formatUnreachedViolations(rep *XrayReport, ceil int) []string {
	var violations []string
	if rep.Topology != nil {
		for _, d := range rep.Topology.Dust {
			violations = append(violations, fmt.Sprintf("%s: unreached source file (0 incoming imports or test callers)", d.File))
		}
	}
	if len(violations) == 0 {
		violations = append(violations, fmt.Sprintf("unreached source files (%d) exceed baseline ceiling (%d)", rep.UnreachedFiles, ceil))
	}
	sort.Strings(violations)
	return violations
}

func applyTopologyMetrics(absRoot string, acc *scanAccumulator) {
	if len(acc.nonTestSources) == 0 {
		acc.report.Topology = &XrayTopologyGraph{}
		return
	}
	in := topologyBuildInput{
		absRoot:        absRoot,
		nonTestSources: acc.nonTestSources,
		hotspotsByFile: acc.hotspotsByFile,
		testFiles:      acc.testSources,
	}
	st := buildTopologyGraphState(in)
	depthMap, parentMap := traverseProductionReachability(st)
	annotateHotspotReachability(acc, depthMap, parentMap)
	spine := extractCriticalSpine(in, st, depthMap)
	spineSet := buildFileLookupSet(spine)
	branches, dust, reachableCount, unreachedCount := classifyBranchesAndDust(in, st, depthMap, parentMap, spineSet)

	entrypoints := append([]string(nil), st.prodRoots...)
	if len(entrypoints) > maxSampledEntrypoints {
		entrypoints = entrypoints[:maxSampledEntrypoints]
	}
	acc.report.SpineDepth = len(spine)
	acc.report.ReachableFiles = reachableCount
	acc.report.UnreachedFiles = unreachedCount
	acc.report.BaselineEnvelope.ObservedUnreachedFiles = unreachedCount
	acc.report.Topology = &XrayTopologyGraph{
		Entrypoints: entrypoints,
		Spine:       spine,
		Branches:    branches,
		Dust:        dust,
	}
}

func buildFileLookupSet(nodes []XrayTopologyNode) map[string]bool {
	out := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		out[n.File] = true
	}
	return out
}

func traverseProductionReachability(st *topologyGraphState) (map[string]int, map[string]string) {
	depthMap := make(map[string]int, len(st.files))
	parentMap := make(map[string]string, len(st.files))
	queue := make([]string, 0, len(st.prodRoots))
	for _, r := range st.prodRoots {
		if _, seen := depthMap[r]; !seen {
			depthMap[r] = 0
			queue = append(queue, r)
		}
	}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		nextDepth := depthMap[cur] + 1
		for _, nb := range st.adj[cur] {
			if _, seen := depthMap[nb]; !seen {
				depthMap[nb] = nextDepth
				parentMap[nb] = cur
				queue = append(queue, nb)
			}
		}
	}
	return depthMap, parentMap
}

// annotateHotspotReachability joins BFS entrypoint hop counts and import chains onto hotspots and totals reachable sinks.
func annotateHotspotReachability(acc *scanAccumulator, depthMap map[string]int, parentMap map[string]string) {
	if acc == nil || len(depthMap) == 0 {
		return
	}
	for file, hs := range acc.hotspotsByFile {
		if hs == nil {
			continue
		}
		d, ok := depthMap[file]
		if !ok {
			continue
		}
		hops := d
		hs.EntrypointHops = &hops
		if hs.SecuritySinks > 0 {
			acc.report.ReachableSinks += hs.SecuritySinks
		}
		if len(hs.Reasons) > 0 || hs.SecuritySinks > 0 {
			hs.EntrypointPath = buildCompactEntrypointChain(file, parentMap)
		}
	}
}

// buildCompactEntrypointChain reconstructs the shortest entrypoint-to-file import chain capped to four segments.
func buildCompactEntrypointChain(file string, parentMap map[string]string) string {
	var rev []string
	seen := make(map[string]bool)
	for cur := file; cur != "" && !seen[cur]; cur = parentMap[cur] {
		seen[cur] = true
		rev = append(rev, cur)
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	if len(rev) > 4 {
		return rev[0] + " -> ... -> " + rev[len(rev)-2] + " -> " + rev[len(rev)-1]
	}
	return strings.Join(rev, " -> ")
}

func extractCriticalSpine(in topologyBuildInput, st *topologyGraphState, depthMap map[string]int) []XrayTopologyNode {
	if len(depthMap) == 0 {
		return nil
	}
	w := &spineWalker{
		adj:        st.adj,
		depthMap:   depthMap,
		outDegree:  st.outDegree,
		hotspots:   in.hotspotsByFile,
		memoLen:    make(map[string]int, len(depthMap)),
		memoWeight: make(map[string]int, len(depthMap)),
		memoNext:   make(map[string]string, len(depthMap)),
		visiting:   make(map[string]bool, len(depthMap)),
	}
	var best spineCandidate
	for _, r := range st.prodRoots {
		candLen, candWeight := w.walk(r)
		cand := spineCandidate{length: candLen, weight: candWeight, key: r}
		if isBetterChainCandidate(cand, best) {
			best = cand
		}
	}
	return buildSpineNodesFromRoot(best.key, w.memoNext, in, st)
}

func (w *spineWalker) nodeWeight(file string) int {
	weight := w.outDegree[file] * 50
	if hs := w.hotspots[file]; hs != nil {
		weight += hs.CDS*4 + hs.LOC
	}
	return weight
}

func (w *spineWalker) walk(u string) (int, int) {
	if val, ok := w.memoLen[u]; ok {
		return val, w.memoWeight[u]
	}
	if w.visiting[u] {
		return 0, 0
	}
	w.visiting[u] = true
	selfWeight := w.nodeWeight(u)
	best := spineCandidate{length: 1, weight: selfWeight}
	for _, v := range w.adj[u] {
		if w.depthMap[v] <= w.depthMap[u] {
			continue
		}
		childLen, childWeight := w.walk(v)
		cand := spineCandidate{length: 1 + childLen, weight: selfWeight + childWeight, key: v}
		if isBetterChainCandidate(cand, best) {
			best = cand
		}
	}
	w.visiting[u] = false
	w.memoLen[u] = best.length
	w.memoWeight[u] = best.weight
	w.memoNext[u] = best.key
	return best.length, best.weight
}

func isBetterChainCandidate(cand, best spineCandidate) bool {
	if cand.length != best.length {
		return cand.length > best.length
	}
	if cand.weight != best.weight {
		return cand.weight > best.weight
	}
	return best.key == "" || cand.key < best.key
}

func buildSpineNodesFromRoot(bestRoot string, memoNext map[string]string, in topologyBuildInput, st *topologyGraphState) []XrayTopologyNode {
	if bestRoot == "" {
		return nil
	}
	var out []XrayTopologyNode
	cur, prev := bestRoot, ""
	seen := make(map[string]bool)
	for depth := 0; cur != "" && !seen[cur]; depth++ {
		seen[cur] = true
		node := buildNodeFromHotspot(cur, in.hotspotsByFile[cur], st)
		node.Depth = depth
		node.ParentFile = prev
		out = append(out, node)
		prev = cur
		cur = memoNext[cur]
	}
	return out
}

func classifyBranchesAndDust(
	in topologyBuildInput,
	st *topologyGraphState,
	depthMap map[string]int,
	parentMap map[string]string,
	spineSet map[string]bool,
) ([]XrayTopologyNode, []XrayTopologyNode, int, int) {
	var allBranches, allDust []XrayTopologyNode
	reachableCount, unreachedCount := 0, 0

	for _, f := range st.files {
		node := buildNodeFromHotspot(f, in.hotspotsByFile[f], st)
		if d, ok := depthMap[f]; ok {
			reachableCount++
			node.Depth = d
			node.ParentFile = parentMap[f]
			if !spineSet[f] {
				allBranches = append(allBranches, node)
			}
			continue
		}
		if st.auxTestReach[f] {
			reachableCount++
			node.Depth = 1
			allBranches = append(allBranches, node)
			continue
		}
		unreachedCount++
		node.Depth = -1
		allDust = append(allDust, node)
	}
	return capSortedNodes(allBranches, maxSampledBranches), capSortedNodes(allDust, maxSampledDust), reachableCount, unreachedCount
}

func buildNodeFromHotspot(relFile string, hs *XrayHotspot, st *topologyGraphState) XrayTopologyNode {
	node := XrayTopologyNode{
		File:      relFile,
		Label:     compactTopologyLabel(relFile),
		InDegree:  st.inDegree[relFile],
		OutDegree: st.outDegree[relFile],
	}
	if hs != nil {
		node.Language = hs.Language
		node.LOC = hs.LOC
		node.CDS = hs.CDS
	}
	return node
}

func capSortedNodes(nodes []XrayTopologyNode, limit int) []XrayTopologyNode {
	sort.Slice(nodes, func(i, j int) bool {
		mi := nodes[i].LOC + nodes[i].CDS*4 + nodes[i].InDegree*10
		mj := nodes[j].LOC + nodes[j].CDS*4 + nodes[j].InDegree*10
		if mi != mj {
			return mi > mj
		}
		return nodes[i].File < nodes[j].File
	})
	if len(nodes) > limit {
		return nodes[:limit]
	}
	return nodes
}

func compactTopologyLabel(relSlash string) string {
	base := path.Base(relSlash)
	stem := strings.TrimSuffix(base, path.Ext(base))
	if workspace.IsBarrelOrEntryStem(stem) || strings.HasPrefix(stem, "+") {
		parent := path.Base(path.Dir(relSlash))
		if parent != "." && parent != "/" && parent != "" {
			return parent + "/" + stem
		}
	}
	return stem
}
