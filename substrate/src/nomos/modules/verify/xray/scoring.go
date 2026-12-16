// Package xray implements structural debt scoring and hotspot ranking.
package xray

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/interproc"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/physast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
)

func summarizeFunctionBounds(funcs []polyast.FunctionMetric, th polyast.EngineThresholds) (int, int, int) {
	maxComp := 0
	maxFnLOC := 0
	oversized := 0
	for _, fn := range funcs {
		if fn.Complexity > maxComp {
			maxComp = fn.Complexity
		}
		if fn.LOC > maxFnLOC {
			maxFnLOC = fn.LOC
		}
		if fn.Complexity > th.MaxComplexity || fn.LOC > th.MaxFuncLOC {
			oversized++
		}
	}
	return maxComp, maxFnLOC, oversized
}

func updateBaselineEnvelope(env *XrayBaselineEnvelope, fm fileEvalMetrics) {
	env.ObservedMaxFileLOC = max(env.ObservedMaxFileLOC, fm.loc)
	env.ObservedMaxCDS = max(env.ObservedMaxCDS, fm.cds)
	env.ObservedMaxComplexity = max(env.ObservedMaxComplexity, fm.maxComp)
	env.ObservedMaxFuncLOC = max(env.ObservedMaxFuncLOC, fm.maxFnLOC)
	env.ObservedMaxParams = max(env.ObservedMaxParams, fm.maxParams)
	env.ObservedMaxNesting = max(env.ObservedMaxNesting, fm.maxNesting)
}

func buildHotspotCandidate(fm fileEvalMetrics, th polyast.EngineThresholds) *XrayHotspot {
	reasons := collectHotspotReasons(fm, th)
	return &XrayHotspot{
		File:                 fm.relSlash,
		Language:             fm.lang,
		LOC:                  fm.loc,
		CDS:                  fm.cds,
		MaxComplexity:        fm.maxComp,
		MaxFuncLOC:           fm.maxFnLOC,
		MaxParams:            fm.maxParams,
		MaxNesting:           fm.maxNesting,
		Stubs:                fm.stubs,
		UncheckedErrors:      fm.unchecked,
		SecretLeaks:          fm.secretLeak,
		UntrackedWorkarounds: fm.workarounds,
		SecuritySinks:        fm.sinks,
		Reasons:              reasons,
	}
}

func collectHotspotReasons(fm fileEvalMetrics, th polyast.EngineThresholds) []string {
	var reasons []string
	reasons = appendThresholdReason(reasons, "file_loc", fm.loc, th.MaxFileLOC)
	reasons = appendThresholdReason(reasons, "complexity", fm.maxComp, th.MaxComplexity)
	reasons = appendThresholdReason(reasons, "func_loc", fm.maxFnLOC, th.MaxFuncLOC)
	reasons = appendThresholdReason(reasons, "params", fm.maxParams, astdebt.MaxFunctionParams)
	reasons = appendThresholdReason(reasons, "nesting", fm.maxNesting, astdebt.MaxFunctionNesting)
	reasons = appendCountReason(reasons, "stubs", fm.stubs)
	reasons = appendCountReason(reasons, "swallowed_errors", fm.unchecked)
	reasons = appendCountReason(reasons, "secret_leaks", fm.secretTokens)
	reasons = appendCountReason(reasons, "path_leaks", fm.pathLeaks)
	reasons = appendCountReason(reasons, "cwe_sinks", fm.sinks)
	reasons = appendCountReason(reasons, "untracked_workarounds", fm.workarounds)
	return reasons
}

func appendThresholdReason(reasons []string, key string, val, limit int) []string {
	if val > limit {
		return append(reasons, fmt.Sprintf("%s=%d>%d", key, val, limit))
	}
	return reasons
}

func appendCountReason(reasons []string, key string, val int) []string {
	if val > 0 {
		return append(reasons, fmt.Sprintf("%s=%d", key, val))
	}
	return reasons
}

func applyCloneCountsToHotspots(groups []astdebt.CloneGroup, hotspots map[string]*XrayHotspot) {
	for _, g := range groups {
		seenInGroup := make(map[string]bool)
		for _, occ := range g.Occurrences {
			slash := filepath.ToSlash(occ.File)
			if seenInGroup[slash] {
				continue
			}
			seenInGroup[slash] = true
			if hs, ok := hotspots[slash]; ok {
				hs.Clones++
			}
		}
	}
	for _, hs := range hotspots {
		if hs.Clones > 0 {
			hs.Reasons = append(hs.Reasons, fmt.Sprintf("clones=%d", hs.Clones))
		}
	}
}

func applyMagicAndTaxonomyHotspots(
	magicClusters []verify.MagicStringCluster,
	taxClusters []sensorsummary.TaxonomyJaccardCluster,
	hotspots map[string]*XrayHotspot,
) {
	for _, mc := range magicClusters {
		if hs := hotspots[filepath.ToSlash(mc.File)]; hs != nil {
			preview := mc.Literal
			if len(preview) > 28 {
				preview = preview[:25] + "..."
			}
			hs.Reasons = append(hs.Reasons, fmt.Sprintf("magic_string=%q(%dx)", preview, mc.Count))
		}
	}
	for _, tc := range taxClusters {
		if len(tc.Sites) == 0 {
			continue
		}
		if hs := hotspots[filepath.ToSlash(tc.Sites[0].File)]; hs != nil {
			sample := strings.Join(tc.SampleTokens[:min(len(tc.SampleTokens), 3)], ",")
			hs.Reasons = append(hs.Reasons, fmt.Sprintf("taxonomy_cluster(%d_files:%s)", tc.FileCount, sample))
		}
	}
}

func applyBoundaryDriftFindings(findings []sensorsummary.BoundaryDriftFinding, rep *XrayReport, hotspots map[string]*XrayHotspot) {
	for _, f := range findings {
		hs := hotspots[f.File]
		if f.Kind == sensorsummary.KindPhantomWireKey {
			rep.PhantomWireKeys++
			if hs != nil {
				hs.PhantomWireKeys++
			}
			continue
		}
		rep.UntypedBoundaryReads++
		if hs != nil {
			hs.UntypedBoundaryReads++
		}
	}
	for _, hs := range hotspots {
		hs.Reasons = appendCountReason(hs.Reasons, "untyped_boundary_reads", hs.UntypedBoundaryReads)
		hs.Reasons = appendCountReason(hs.Reasons, "phantom_wire_keys", hs.PhantomWireKeys)
	}
}

func tallyFileHits[T any](
	items []T,
	fileOf func(T) string,
	repDst *int,
	hotspots map[string]*XrayHotspot,
	hsInc func(*XrayHotspot),
) {
	for _, it := range items {
		*repDst++
		if hs := hotspots[fileOf(it)]; hs != nil {
			hsInc(hs)
		}
	}
}

func applyPhysicsFindings(absRoot string, sources map[string][]byte, rep *XrayReport, hotspots map[string]*XrayHotspot) {
	var rules []config.ArchitectureBoundaryRule
	if cfg, err := config.LoadConfig(filepath.Join(absRoot, constants.FileNomosYAML)); err == nil && cfg != nil {
		rules = cfg.Governance.QualityGates.ArchitectureBoundaries
	}
	tallyFileHits(polyast.ScanCorpusLoopAmplifications(sources), func(f polyast.LoopAmplificationFinding) string { return f.File }, &rep.LoopAmplifications, hotspots, func(h *XrayHotspot) { h.LoopAmplifications++ })
	tallyFileHits(polyast.ScanCorpusStateEntropy(sources), func(s polyast.StateEntropyFinding) string { return s.File }, &rep.StateEntropyTypes, hotspots, func(h *XrayHotspot) { h.StateEntropyTypes++ })
	tallyFileHits(physast.ScanCorpusFlowCausality(sources), func(f physast.FlowCausalityFinding) string { return f.File }, &rep.FlowCausalityIssues, hotspots, func(h *XrayHotspot) { h.FlowCausalityIssues++ })
	tallyFileHits(physast.ScanCorpusErrorConservation(sources, rules), func(e physast.ErrorConservationFinding) string { return e.File }, &rep.ErrorConservationIssues, hotspots, func(h *XrayHotspot) { h.ErrorConservationIssues++ })
	for _, hs := range hotspots {
		hs.Reasons = appendCountReason(hs.Reasons, "loop_amplification", hs.LoopAmplifications)
		hs.Reasons = appendCountReason(hs.Reasons, "state_entropy", hs.StateEntropyTypes)
		hs.Reasons = appendCountReason(hs.Reasons, "flow_causality", hs.FlowCausalityIssues)
		hs.Reasons = appendCountReason(hs.Reasons, "error_conservation", hs.ErrorConservationIssues)
	}
	applyStructuralAndTemporalPhysicsFindings(absRoot, sources, rep, hotspots)
	applyInterprocPhysicsFindings(sources, rep, hotspots)
}

func applyStructuralAndTemporalPhysicsFindings(absRoot string, sources map[string][]byte, rep *XrayReport, hotspots map[string]*XrayHotspot) {
	tallyFileHits(physast.ScanCorpusStabilityGradient(sources), func(sg physast.StabilityGradientFinding) string { return sg.File }, &rep.InvertedGravityImports, hotspots, func(h *XrayHotspot) { h.InvertedGravityImports++ })
	for _, dm := range physast.ScanDarkMatterCoChanges(absRoot, sources) {
		rep.DarkMatterPairs = append(rep.DarkMatterPairs, XrayDarkMatterPair{
			FileA:       dm.FileA,
			FileB:       dm.FileB,
			CoCommits:   dm.CoCommits,
			CouplingPct: dm.CouplingPct,
		})
		if hs := hotspots[filepath.ToSlash(dm.FileA)]; hs != nil {
			hs.Reasons = append(hs.Reasons, fmt.Sprintf("dark_matter=%s(%d%%)", filepath.Base(dm.FileB), dm.CouplingPct))
		}
	}
	tempHits, baseRef := physast.ScanTemporalCompatibility(absRoot, rep.DiffBaseRef, false)
	rep.TemporalBaseRef = baseRef
	tallyFileHits(tempHits, func(tf physast.TemporalCompatFinding) string { return tf.File }, &rep.TemporalBreakingChanges, hotspots, func(h *XrayHotspot) { h.TemporalBreakingChanges++ })
	for _, hs := range hotspots {
		hs.Reasons = appendCountReason(hs.Reasons, "inverted_gravity", hs.InvertedGravityImports)
		hs.Reasons = appendCountReason(hs.Reasons, "temporal_breaking", hs.TemporalBreakingChanges)
	}
}

func applyInterprocPhysicsFindings(sources map[string][]byte, rep *XrayReport, hotspots map[string]*XrayHotspot) {
	suite := interproc.ScanAll(sources)
	fileOf := func(f interproc.Finding) string { return f.File }
	tallyFileHits(suite.CallEffects, fileOf, &rep.TransitiveCallEffects, hotspots, func(h *XrayHotspot) { h.TransitiveCallEffects++ })
	tallyFileHits(suite.ResourceLeaks, fileOf, &rep.ResourceLifecycleLeaks, hotspots, func(h *XrayHotspot) { h.ResourceLifecycleLeaks++ })
	tallyFileHits(suite.RetryIdempotency, fileOf, &rep.RetryIdempotencyIssues, hotspots, func(h *XrayHotspot) { h.RetryIdempotencyIssues++ })
	tallyFileHits(suite.WireConservation, fileOf, &rep.WireConservationDrifts, hotspots, func(h *XrayHotspot) { h.WireConservationDrifts++ })
	tallyFileHits(suite.ClosureRaces, fileOf, &rep.ClosureRaceHazards, hotspots, func(h *XrayHotspot) { h.ClosureRaceHazards++ })
	tallyFileHits(suite.TestOracleSignals, fileOf, &rep.MockTheaterTests, hotspots, func(h *XrayHotspot) { h.MockTheaterTests++ })
	for _, hs := range hotspots {
		hs.Reasons = appendCountReason(hs.Reasons, "call_effect_causality", hs.TransitiveCallEffects)
		hs.Reasons = appendCountReason(hs.Reasons, "resource_lifecycle", hs.ResourceLifecycleLeaks)
		hs.Reasons = appendCountReason(hs.Reasons, "retry_idempotency", hs.RetryIdempotencyIssues)
		hs.Reasons = appendCountReason(hs.Reasons, "wire_conservation", hs.WireConservationDrifts)
		hs.Reasons = appendCountReason(hs.Reasons, "closure_race_safety", hs.ClosureRaceHazards)
		hs.Reasons = appendCountReason(hs.Reasons, "test_oracle_signal", hs.MockTheaterTests)
	}
}

func boundedMagicStringFaults(groups, filesScanned int) int {
	if groups <= 0 {
		return 0
	}
	return min(groups*2, max(20, filesScanned/5))
}

func computeHangoverScore(rep *XrayReport) int {
	ingressPts := boundedAgentIngressPenalty(len(rep.AgentIngressIssues))
	if rep.FilesScanned == 0 {
		return ingressPts
	}
	faults := rep.CloneGroups*10 +
		rep.MonolithFiles*8 +
		rep.OversizedFuncs*4 +
		rep.HighArityFuncs*3 +
		rep.DeepNestingFuncs*3 +
		rep.EmptyStubs*7 +
		rep.SkippedTests*6 +
		rep.UncheckedErrors*5 +
		rep.SecretPathLeaks*12 +
		boundedMagicStringFaults(rep.MagicStringGroups, rep.FilesScanned) +
		rep.SecuritySinks*14 +
		rep.LoopAmplifications*5 + rep.StateEntropyTypes*5 +
		rep.FlowCausalityIssues*6 + rep.ErrorConservationIssues*5 +
		rep.InvertedGravityImports*6 + rep.TemporalBreakingChanges*7 + len(rep.DarkMatterPairs)*3 +
		rep.TransitiveCallEffects*6 + rep.ResourceLifecycleLeaks*6 + rep.RetryIdempotencyIssues*6 +
		rep.WireConservationDrifts*7 + rep.ClosureRaceHazards*7 + rep.MockTheaterTests*5 +
		rep.UntypedBoundaryReads*6 +
		rep.PhantomWireKeys*8 +
		rep.UnreachedFiles*5
	driftPts := boundedInstructionDriftPenalty(rep.InstructionDrift)
	workaroundPts := boundedWorkaroundPenalty(rep.UntrackedWorkarounds)
	if faults == 0 && driftPts == 0 && workaroundPts == 0 && ingressPts == 0 {
		return 0
	}
	normalized := 0
	if faults > 0 {
		const halfSaturationDensity = 75.0
		scale := 1.0 + float64(rep.FilesScanned)/50.0
		rawDensity := float64(faults) / scale
		normalized = int((100.0 * rawDensity / (rawDensity + halfSaturationDensity)) + 0.5)
		if normalized < 1 {
			normalized = 1
		}
	}
	return min(100, normalized+driftPts+workaroundPts+ingressPts)
}

func boundedAgentIngressPenalty(count int) int {
	if count <= 0 {
		return 0
	}
	return min(45, 26+(count-1)*8)
}

func boundedInstructionDriftPenalty(drift *XrayInstructionDrift) int {
	if drift == nil || drift.TotalDrifted <= 0 {
		return 0
	}
	return min(6, drift.TotalDrifted*2)
}

func boundedWorkaroundPenalty(count int) int {
	if count <= 0 {
		return 0
	}
	return min(4, (count+1)/2)
}

func applyCoverageGuard(rep *XrayReport) {
	if rep == nil {
		return
	}
	totalCodeLOC := rep.TotalLOC + rep.UnscannedCodeLOC
	if totalCodeLOC == 0 {
		if rep.FilesScanned == 0 && rep.UnscannedCodeFiles > 0 {
			rep.CoveragePct = 0
			rep.CoverageState = "unsupported_primary"
			return
		}
		rep.CoveragePct = 100
		rep.CoverageState = "full"
		return
	}
	rep.CoveragePct = int(float64(rep.TotalLOC)*100.0/float64(totalCodeLOC) + 0.5)
	if rep.CoveragePct >= 100 && rep.UnscannedCodeFiles > 0 {
		rep.CoveragePct = 99
	}
	switch {
	case (rep.FilesScanned == 0 && rep.UnscannedCodeFiles > 0) || rep.CoveragePct < 50:
		rep.CoverageState = "unsupported_primary"
	case rep.CoveragePct < 95:
		rep.CoverageState = "partial"
	default:
		rep.CoverageState = "full"
	}
}

func computeHangoverGrade(score int) string {
	switch {
	case score <= 10:
		return "A"
	case score <= 25:
		return "B"
	case score <= 50:
		return "C"
	case score <= 75:
		return "D"
	default:
		return "F"
	}
}

// hotspotRankWeight computes deterministic hotspot priority, elevating production-reachable security sinks.
func hotspotRankWeight(h *XrayHotspot) int {
	return h.CDS*3 + h.MaxComplexity*4 + h.Clones*25 + h.Stubs*20 +
		h.UncheckedErrors*15 + h.SecretLeaks*30 + h.SecuritySinks*35 +
		h.UntypedBoundaryReads*15 + h.PhantomWireKeys*25 +
		h.UntrackedWorkarounds*12 + len(h.Reasons)*15 + h.LOC/10 + hotspotReachBonus(h)
}

// hotspotReachBonus boosts hotspots and security sinks reachable from production entrypoints.
func hotspotReachBonus(h *XrayHotspot) int {
	if h == nil || h.EntrypointHops == nil {
		return 0
	}
	if h.SecuritySinks > 0 {
		return 20
	}
	return 5
}

func selectTopHotspots(byFile map[string]*XrayHotspot, limit int) []XrayHotspot {
	candidates := make([]XrayHotspot, 0, len(byFile))
	for _, hs := range byFile {
		if len(hs.Reasons) > 0 {
			candidates = append(candidates, *hs)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		wi := hotspotRankWeight(&candidates[i])
		wj := hotspotRankWeight(&candidates[j])
		if wi != wj {
			return wi > wj
		}
		return candidates[i].File < candidates[j].File
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}
