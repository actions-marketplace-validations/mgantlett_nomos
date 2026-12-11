package interproc

import (
	"fmt"
	"path/filepath"
	"strings"
)

const maxWitnessHops = 8

type effectSummary struct {
	Mask        EffectMask
	HopDist     int
	WitnessNext string
	SinkEffect  EffectMask
}

// ScanCallEffectsAndLocks executes Probe 53 (call_effect_causality): k-hop transitive loop I/O,
// transitive lock-held I/O, and static ABBA lock-order deadlock cycles across all 12 languages.
func ScanCallEffectsAndLocks(idx *CorpusIndex) []Finding {
	summaries := propagateCallEffects(idx)
	var findings []Finding
	findings = append(findings, scanTransitiveLoopIO(idx, summaries)...)
	findings = append(findings, scanTransitiveLockHeldIO(idx, summaries)...)
	findings = append(findings, scanLockOrderCycles(idx)...)
	return sortFindings(findings)
}

func propagateCallEffects(idx *CorpusIndex) map[string]*effectSummary {
	summaries := make(map[string]*effectSummary, len(idx.FuncsByID))
	for _, f := range idx.Files {
		for _, fn := range f.Funcs {
			if fn.DirectEffects != EffectNone {
				summaries[fn.ID] = &effectSummary{Mask: fn.DirectEffects, HopDist: 0, SinkEffect: fn.DirectEffects}
			}
		}
	}
	for round := 0; round < maxWitnessHops; round++ {
		if !propagateCallEffectsRound(idx, summaries) {
			break
		}
	}
	return summaries
}

func propagateCallEffectsRound(idx *CorpusIndex, summaries map[string]*effectSummary) bool {
	changed := false
	for _, f := range idx.Files {
		for _, fn := range f.Funcs {
			for _, cs := range fn.Calls {
				if cs.InFanOut {
					continue
				}
				callee := resolveCallee(idx, fn, cs)
				if callee == nil || callee.ID == fn.ID {
					continue
				}
				sub := summaries[callee.ID]
				if sub == nil || sub.Mask == EffectNone {
					continue
				}
				if mergeEffectSummary(summaries, fn.ID, callee.ID, sub) {
					changed = true
				}
			}
		}
	}
	return changed
}

func hasLoopIOSink(m EffectMask) bool {
	return m&(EffectSQL|effectNetRead) != 0
}

func witnessHasLoopIOSink(summaries map[string]*effectSummary, nextID string) bool {
	w := summaries[nextID]
	return w != nil && hasLoopIOSink(w.SinkEffect)
}

func shouldReplaceEqualHopWitness(summaries map[string]*effectSummary, curNext, candID string, candSink EffectMask) bool {
	candLoop := hasLoopIOSink(candSink)
	curLoop := witnessHasLoopIOSink(summaries, curNext)
	if candLoop != curLoop {
		return candLoop
	}
	return candID < curNext
}

func mergeEffectSummary(summaries map[string]*effectSummary, callerID, calleeID string, sub *effectSummary) bool {
	candDist := sub.HopDist + 1
	cur := summaries[callerID]
	if cur == nil {
		summaries[callerID] = &effectSummary{
			Mask: sub.Mask, HopDist: candDist, WitnessNext: calleeID, SinkEffect: sub.SinkEffect,
		}
		return true
	}
	updated := false
	if (cur.Mask | sub.Mask) != cur.Mask {
		cur.Mask |= sub.Mask
		updated = true
	}
	if candDist < cur.HopDist {
		cur.HopDist = candDist
		cur.WitnessNext = calleeID
		cur.SinkEffect = sub.SinkEffect
		return true
	}
	if candDist == cur.HopDist {
		if (cur.SinkEffect | sub.SinkEffect) != cur.SinkEffect {
			cur.SinkEffect |= sub.SinkEffect
			updated = true
		}
		if shouldReplaceEqualHopWitness(summaries, cur.WitnessNext, calleeID, sub.SinkEffect) {
			cur.WitnessNext = calleeID
			updated = true
		}
	}
	return updated
}

func resolveCallee(idx *CorpusIndex, caller *FuncNode, cs CallSite) *FuncNode {
	cands := idx.FuncsByName[cs.Callee]
	if len(cands) == 0 {
		return nil
	}
	callerDir := filepath.ToSlash(filepath.Dir(caller.File))
	if caller.Lang == "go" {
		return resolveGoCallee(cands, callerDir, cs)
	}
	return resolvePolyCallee(cands, caller.Lang, callerDir, cs)
}

func resolveGoCallee(cands []*FuncNode, callerDir string, cs CallSite) *FuncNode {
	if !cs.IsSelector {
		for _, c := range cands {
			if c.Lang == "go" && !c.HasReceiver && filepath.ToSlash(filepath.Dir(c.File)) == callerDir {
				return c
			}
		}
		return nil
	}
	for _, c := range cands {
		if c.Lang == "go" && c.HasReceiver && filepath.ToSlash(filepath.Dir(c.File)) == callerDir {
			return c
		}
	}
	return resolveGoCrossPkgCallee(cands, cs.Qualifier)
}

func resolveGoCrossPkgCallee(cands []*FuncNode, qualifier string) *FuncNode {
	if qualifier == "" {
		return nil
	}
	for _, c := range cands {
		if c.Lang != "go" {
			continue
		}
		cDir := filepath.ToSlash(filepath.Dir(c.File))
		if !c.HasReceiver && filepath.Base(cDir) == qualifier {
			return c
		}
		if c.HasReceiver && receiverMatchesQualifier(qualifier, c.ReceiverType) {
			return c
		}
	}
	return nil
}

func receiverMatchesQualifier(qualifier, recvType string) bool {
	q := strings.ToLower(strings.TrimSpace(qualifier))
	r := strings.ToLower(strings.TrimSpace(recvType))
	if q == "" || r == "" {
		return false
	}
	return q == r || strings.HasSuffix(q, r) || (len(q) >= 4 && strings.HasSuffix(r, q))
}

func resolvePolyCallee(cands []*FuncNode, lang, callerDir string, cs CallSite) *FuncNode {
	if !cs.IsSelector {
		for _, c := range cands {
			if c.Lang == lang && filepath.ToSlash(filepath.Dir(c.File)) == callerDir {
				return c
			}
		}
		if len(cands) == 1 && cands[0].Lang == lang {
			return cands[0]
		}
		return nil
	}
	for _, c := range cands {
		if c.Lang != lang {
			continue
		}
		cDir := filepath.ToSlash(filepath.Dir(c.File))
		if cDir == callerDir || filepath.Base(cDir) == cs.Qualifier {
			return c
		}
	}
	return nil
}

func scanTransitiveLoopIO(idx *CorpusIndex, summaries map[string]*effectSummary) []Finding {
	var out []Finding
	seen := make(map[string]bool)
	for _, f := range idx.Files {
		if isCLIBatchPath(f.Path) {
			continue
		}
		for _, fn := range f.Funcs {
			out = append(out, scanFuncTransitiveLoopIO(idx, summaries, fn, seen)...)
		}
	}
	return out
}

func scanFuncTransitiveLoopIO(idx *CorpusIndex, summaries map[string]*effectSummary, fn *FuncNode, seen map[string]bool) []Finding {
	var out []Finding
	for _, cs := range fn.Calls {
		finding, ok := checkLoopCallEffect(idx, summaries, fn, cs, seen)
		if ok {
			out = append(out, finding)
		}
	}
	return out
}

func checkLoopCallEffect(idx *CorpusIndex, summaries map[string]*effectSummary, fn *FuncNode, cs CallSite, seen map[string]bool) (Finding, bool) {
	if !cs.InLoop || cs.InFanOut || cs.InPollLoop {
		return Finding{}, false
	}
	callee := resolveCallee(idx, fn, cs)
	if callee == nil || callee.ID == fn.ID {
		return Finding{}, false
	}
	sub := summaries[callee.ID]
	if sub == nil || sub.HopDist < 1 || sub.SinkEffect&(EffectSQL|effectNetRead) == 0 {
		return Finding{}, false
	}
	key := fmt.Sprintf("%s:%d:%s", fn.File, cs.Line, callee.Name)
	if seen[key] {
		return Finding{}, false
	}
	seen[key] = true
	return Finding{
		File: fn.File, Line: cs.Line, Kind: "transitive_loop_io", Symbol: fn.Name,
		Detail:  fmt.Sprintf("loop transitively triggers %s across %d hops", sub.SinkEffect.String(), sub.HopDist+1),
		Witness: buildEffectWitness(idx, summaries, fn.Name, callee.ID),
	}, true
}

func isCLIBatchPath(rel string) bool {
	low := strings.ToLower(rel)
	for _, seg := range []string{"/cmd/", "/cli/", "/scripts/", "/ship/"} {
		if strings.Contains(low, seg) {
			return true
		}
	}
	return strings.HasPrefix(low, "cmd/")
}

func buildEffectWitness(idx *CorpusIndex, summaries map[string]*effectSummary, startName, calleeID string) []string {
	chain := []string{startName}
	visited := make(map[string]bool)
	curID := calleeID
	for step := 0; step < maxWitnessHops && curID != ""; step++ {
		if visited[curID] {
			break
		}
		visited[curID] = true
		node := idx.FuncsByID[curID]
		if node == nil {
			break
		}
		chain = append(chain, node.Name)
		sub := summaries[curID]
		if sub == nil || sub.WitnessNext == "" {
			if sub != nil && sub.SinkEffect != EffectNone {
				chain = append(chain, "["+sub.SinkEffect.String()+"]")
			}
			break
		}
		curID = sub.WitnessNext
	}
	return chain
}
