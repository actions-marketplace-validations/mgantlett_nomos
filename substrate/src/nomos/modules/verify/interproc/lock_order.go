package interproc

import (
	"fmt"
	"sort"
)

type directedLockEdge struct {
	From string
	To   string
	File string
	Line int
	Fn   string
}

func scanTransitiveLockHeldIO(idx *CorpusIndex, summaries map[string]*effectSummary) []Finding {
	var out []Finding
	seen := make(map[string]bool)
	for _, f := range idx.Files {
		for _, fn := range f.Funcs {
			for _, cs := range fn.Calls {
				if len(cs.HeldLocks) == 0 || cs.InFanOut {
					continue
				}
				callee := resolveCallee(idx, fn, cs)
				if callee == nil || callee.ID == fn.ID {
					continue
				}
				sub := summaries[callee.ID]
				if sub == nil || sub.Mask&EffectNetIO == 0 {
					continue
				}
				lockName := cs.HeldLocks[0]
				key := fmt.Sprintf("%s:%d:%s:%s", f.Path, cs.Line, lockName, callee.Name)
				if seen[key] {
					continue
				}
				seen[key] = true
				witness := buildEffectWitness(idx, summaries, "lock("+lockName+"):"+fn.Name, callee.ID)
				out = append(out, Finding{
					File: f.Path, Line: cs.Line, Kind: "transitive_lock_held_io", Symbol: fn.Name,
					Detail:  fmt.Sprintf("mutex %s held across transitive %s call", lockName, sub.SinkEffect.String()),
					Witness: witness,
				})
			}
		}
	}
	return out
}

func scanLockOrderCycles(idx *CorpusIndex) []Finding {
	transitiveLocks := propagateAcquiredLocks(idx)
	edges := collectLockOrderEdges(idx, transitiveLocks)
	adj := make(map[string][]directedLockEdge)
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], e)
	}
	return detectABBALockCycles(edges, adj)
}

func propagateAcquiredLocks(idx *CorpusIndex) map[string][]string {
	locksByFn := make(map[string][]string, len(idx.FuncsByID))
	for _, f := range idx.Files {
		for _, fn := range f.Funcs {
			if len(fn.DirectLocks) > 0 {
				locksByFn[fn.ID] = append([]string(nil), fn.DirectLocks...)
			}
		}
	}
	for round := 0; round < maxWitnessHops; round++ {
		if !propagateLocksRound(idx, locksByFn) {
			break
		}
	}
	return locksByFn
}

func propagateLocksRound(idx *CorpusIndex, locksByFn map[string][]string) bool {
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
				for _, lk := range locksByFn[callee.ID] {
					before := len(locksByFn[fn.ID])
					locksByFn[fn.ID] = appendUniqueLock(locksByFn[fn.ID], lk)
					if len(locksByFn[fn.ID]) > before {
						changed = true
					}
				}
			}
		}
	}
	return changed
}

func collectLockOrderEdges(idx *CorpusIndex, locksByFn map[string][]string) []directedLockEdge {
	var edges []directedLockEdge
	for _, f := range idx.Files {
		pkgKey := f.Lang + ":" + dirKey(f.Path) + ":"
		for _, fn := range f.Funcs {
			for _, le := range fn.LockEdges {
				edges = append(edges, directedLockEdge{
					From: pkgKey + le.Held, To: pkgKey + le.Target,
					File: f.Path, Line: le.Line, Fn: fn.Name,
				})
			}
			edges = append(edges, collectTransitiveLockEdges(idx, fn, pkgKey, locksByFn)...)
		}
	}
	return edges
}

func collectTransitiveLockEdges(idx *CorpusIndex, fn *FuncNode, pkgKey string, locksByFn map[string][]string) []directedLockEdge {
	var edges []directedLockEdge
	for _, cs := range fn.Calls {
		if len(cs.HeldLocks) == 0 || cs.InFanOut {
			continue
		}
		callee := resolveCallee(idx, fn, cs)
		if callee == nil || callee.ID == fn.ID {
			continue
		}
		for _, held := range cs.HeldLocks {
			for _, acquired := range locksByFn[callee.ID] {
				if held == acquired {
					continue
				}
				edges = append(edges, directedLockEdge{
					From: pkgKey + held, To: pkgKey + acquired,
					File: fn.File, Line: cs.Line, Fn: fn.Name,
				})
			}
		}
	}
	return edges
}

func detectABBALockCycles(edges []directedLockEdge, adj map[string][]directedLockEdge) []Finding {
	var out []Finding
	reported := make(map[string]bool)
	for _, e := range edges {
		for _, rev := range adj[e.To] {
			if rev.To != e.From {
				continue
			}
			pair := []string{e.From, e.To}
			sort.Strings(pair)
			cycleKey := pair[0] + "<->" + pair[1]
			if reported[cycleKey] {
				continue
			}
			reported[cycleKey] = true
			out = append(out, Finding{
				File: e.File, Line: e.Line, Kind: "lock_order_cycle", Symbol: e.Fn,
				Detail:  fmt.Sprintf("ABBA deadlock cycle between %s and %s (reverse at %s:%d)", shortLockLabel(e.From), shortLockLabel(e.To), rev.File, rev.Line),
				Witness: []string{shortLockLabel(e.From), shortLockLabel(e.To), shortLockLabel(e.From)},
			})
		}
	}
	return out
}

func dirKey(slashPath string) string {
	idx := len(slashPath) - 1
	for idx >= 0 && slashPath[idx] != '/' {
		idx--
	}
	if idx <= 0 {
		return "."
	}
	return slashPath[:idx]
}

func shortLockLabel(scoped string) string {
	idx := len(scoped) - 1
	for idx >= 0 && scoped[idx] != ':' {
		idx--
	}
	if idx < 0 {
		return scoped
	}
	return scoped[idx+1:]
}
