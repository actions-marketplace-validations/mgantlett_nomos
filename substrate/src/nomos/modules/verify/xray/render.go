// Package xray implements ANSI terminal and GitHub Markdown report formatters.
package xray

import (
	"fmt"
	"sort"
	"strings"
)

// FormatTerminal renders a deterministic human-readable XrayReport card for CLI output.
func FormatTerminal(rep *XrayReport) string {
	if rep == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("🔬 Nomos Brownfield X-Ray · %s (%dms)\n", rep.ProjectName, rep.DurationMillis))
	sb.WriteString(strings.Repeat("─", 76) + "\n")
	if rep.Grade == "N/A" {
		sb.WriteString(fmt.Sprintf("  AI Hangover Score : N/A (Ungraded - %d%% verified language coverage)\n", rep.CoveragePct))
	} else {
		sb.WriteString(fmt.Sprintf("  AI Hangover Score : %d/100 (Grade %s)\n", rep.HangoverScore, rep.Grade))
	}
	if rep.UnscannedCodeFiles > 0 {
		sb.WriteString(fmt.Sprintf("  Language Coverage : %d%% (%d unscanned file(s) · %d LOC · %s)\n",
			rep.CoveragePct, rep.UnscannedCodeFiles, rep.UnscannedCodeLOC, FormatLanguageBreakdown(rep.UnscannedLanguages)))
	}
	if rep.DiffBaseRef != "" {
		sb.WriteString(fmt.Sprintf("  Diff Scope        : vs %s (%d changed source file(s))\n", rep.DiffBaseRef, rep.DiffFiles))
	}
	sb.WriteString(fmt.Sprintf("  Corpus Footprint  : %d source files · %d LOC · %s\n",
		rep.FilesScanned, rep.TotalLOC, FormatLanguageBreakdown(rep.Languages)))
	sb.WriteString(fmt.Sprintf("  Debt Signals      : %d clone group(s) · %d monolith(s) (>%d LOC) · %d oversized func(s) (>%d LOC / V(G)>%d)\n",
		rep.CloneGroups, rep.MonolithFiles, effectiveMaxFileLOC(rep), rep.OversizedFuncs, effectiveMaxFuncLOC(rep), effectiveMaxComplexity(rep)))
	sb.WriteString(fmt.Sprintf("  Signature & Reuse : %d high-arity func(s) · %d deep-nesting func(s) · %d magic-string cluster(s)\n",
		rep.HighArityFuncs, rep.DeepNestingFuncs, rep.MagicStringGroups))
	appendTerminalComplexitySummary(&sb, rep)
	sb.WriteString(fmt.Sprintf("  Anti-Cheat Signals: %d empty/TODO stub(s) · %d skipped test(s) · %d swallowed error(s) · %d untracked workaround(s) · %d secret/path leak(s) · %s\n",
		rep.EmptyStubs, rep.SkippedTests, rep.UncheckedErrors, rep.UntrackedWorkarounds, rep.SecretPathLeaks, formatTerminalSinkSummary(rep)))
	appendTerminalPhysicsSignals(&sb, rep)
	sb.WriteString(fmt.Sprintf("  Clean Boundaries  : %d zero-violation architecture boundary rule(s) ready\n", rep.InferredBoundaries))
	sb.WriteString(fmt.Sprintf("  Topology Spine    : %d step(s) · %d reachable · %d unreached dust file(s)\n",
		rep.SpineDepth, rep.ReachableFiles, rep.UnreachedFiles))
	appendTerminalInstructionDrift(&sb, rep.InstructionDrift)
	appendTerminalAgentIngress(&sb, rep)
	appendTerminalNeverCoverage(&sb, rep.NeverCoverage)
	appendTerminalHotspots(&sb, rep.Hotspots)
	sb.WriteString(strings.Repeat("─", 76) + "\n")
	appendTerminalRamp(&sb, rep)
	return sb.String()
}

func appendTerminalComplexitySummary(sb *strings.Builder, rep *XrayReport) {
	if len(rep.ComplexitySummary) == 0 && rep.TrivialWrappers == 0 {
		return
	}
	var parts []string
	for _, row := range rep.ComplexitySummary {
		if row.Metric == "cognitive" || row.Metric == "npath" || row.Metric == "exits" {
			parts = append(parts, fmt.Sprintf("%s max %d (avg %.1f)", row.Metric, row.Max, row.Avg))
		}
	}
	if rep.TrivialWrappers > 0 {
		parts = append(parts, fmt.Sprintf("%d trivial wrapper(s)", rep.TrivialWrappers))
	}
	if len(parts) > 0 {
		sb.WriteString(fmt.Sprintf("  Function Profile  : %s\n", strings.Join(parts, " · ")))
	}
}

func appendTerminalPhysicsSignals(sb *strings.Builder, rep *XrayReport) {
	total := rep.LoopAmplifications + rep.StateEntropyTypes + rep.FlowCausalityIssues +
		rep.ErrorConservationIssues + rep.InvertedGravityImports + rep.TemporalBreakingChanges + len(rep.DarkMatterPairs)
	interprocTotal := rep.TransitiveCallEffects + rep.ResourceLifecycleLeaks + rep.RetryIdempotencyIssues +
		rep.WireConservationDrifts + rep.ClosureRaceHazards + rep.MockTheaterTests
	if total+interprocTotal == 0 {
		return
	}
	if total > 0 {
		sb.WriteString(fmt.Sprintf("  Physics Signals   : %d loop amp · %d state soup · %d flow/mutex · %d err/bulkhead · %d inverted gravity · %d dark-matter · %d breaking\n",
			rep.LoopAmplifications, rep.StateEntropyTypes, rep.FlowCausalityIssues, rep.ErrorConservationIssues,
			rep.InvertedGravityImports, len(rep.DarkMatterPairs), rep.TemporalBreakingChanges))
	}
	if interprocTotal > 0 {
		sb.WriteString(fmt.Sprintf("  3rd-Order Physics : %d call/lock · %d resource leak · %d retry storm · %d wire drift · %d closure race · %d mock oracle\n",
			rep.TransitiveCallEffects, rep.ResourceLifecycleLeaks, rep.RetryIdempotencyIssues,
			rep.WireConservationDrifts, rep.ClosureRaceHazards, rep.MockTheaterTests))
	}
	if rep.TemporalBreakingChanges > 0 && rep.TemporalBaseRef != "" {
		sb.WriteString(fmt.Sprintf("    temporal drift  : %d breaking contract change(s) since %s\n", rep.TemporalBreakingChanges, rep.TemporalBaseRef))
	}
	for i := 0; i < len(rep.DarkMatterPairs) && i < 3; i++ {
		dm := rep.DarkMatterPairs[i]
		sb.WriteString(fmt.Sprintf("    dark matter     : %s <-> %s (%d co-commits · %d%% coupling · 0 AST edges)\n",
			dm.FileA, dm.FileB, dm.CoCommits, dm.CouplingPct))
	}
}

func appendTerminalInstructionDrift(sb *strings.Builder, drift *XrayInstructionDrift) {
	if drift == nil || drift.FilesChecked == 0 {
		return
	}
	sb.WriteString(fmt.Sprintf("  Instruction Drift : %d stale ref(s) across %d doc/skill file(s) (%d path · %d script · %d symbol)\n",
		drift.TotalDrifted, drift.FilesChecked, drift.DeadPaths, drift.DeadScripts, drift.DeadSymbols))
	limit := len(drift.Items)
	if limit > 3 {
		limit = 3
	}
	for i := 0; i < limit; i++ {
		it := drift.Items[i]
		sb.WriteString(fmt.Sprintf("    drift %s:%d [%s] -> %s (%s)\n", it.File, it.Line, it.Kind, it.Target, it.Detail))
	}
}

func appendTerminalAgentIngress(sb *strings.Builder, rep *XrayReport) {
	if rep == nil || len(rep.AgentIngressIssues) == 0 {
		return
	}
	sb.WriteString(fmt.Sprintf("  Agent Ingress     : %d Law 7 supply-chain alert(s) detected\n", len(rep.AgentIngressIssues)))
	limit := min(len(rep.AgentIngressIssues), 3)
	for i := 0; i < limit; i++ {
		f := rep.AgentIngressIssues[i]
		sb.WriteString(fmt.Sprintf("    ingress %s:%d [%s] -> %s\n", f.File, max(1, f.Line), f.RuleID, f.Summary))
	}
}

func appendTerminalRamp(sb *strings.Builder, rep *XrayReport) {
	if len(rep.RampSteps) == 0 {
		sb.WriteString(fmt.Sprintf("  ◈ Next Action: %s\n", rep.NextCommand))
		return
	}
	sb.WriteString("  ◈ 3-Step Tonight Ramp:\n")
	for _, step := range rep.RampSteps {
		sb.WriteString(fmt.Sprintf("    %s\n", step))
	}
	sb.WriteString(fmt.Sprintf("  ◈ Next Action: %s\n", rep.NextCommand))
}

func appendTerminalNeverCoverage(sb *strings.Builder, cov *XrayNeverCoverage) {
	if cov == nil || cov.TotalNevers == 0 {
		return
	}
	sb.WriteString(fmt.Sprintf("  Never Coverage    : %d%% (%d/%d backed · %d wish(es) across %s)\n",
		cov.CoveragePct, cov.BackedNevers, cov.TotalNevers, cov.WishNevers, strings.Join(cov.SourcesScanned, ", ")))
	limit := len(cov.UnbackedWishes)
	if limit > 3 {
		limit = 3
	}
	for i := 0; i < limit; i++ {
		w := cov.UnbackedWishes[i]
		sb.WriteString(fmt.Sprintf("    wish %s:%d -> %s (sensor: %s)\n", w.File, w.Line, w.Text, w.SuggestedSensor))
	}
}

// formatTerminalSinkSummary formats total CWE sinks with production-reachable sink count when non-zero.
func formatTerminalSinkSummary(rep *XrayReport) string {
	if rep != nil && rep.ReachableSinks > 0 {
		return fmt.Sprintf("%d CWE sink(s) (%d reachable)", rep.SecuritySinks, rep.ReachableSinks)
	}
	return fmt.Sprintf("%d CWE sink(s)", rep.SecuritySinks)
}

// FormatHotspotTriggerSummary joins hotspot trigger reasons with entrypoint reachability metadata for security sinks.
func FormatHotspotTriggerSummary(h XrayHotspot) string {
	reasons := append([]string(nil), h.Reasons...)
	if h.SecuritySinks > 0 {
		if h.EntrypointHops != nil {
			reasons = append(reasons, fmt.Sprintf("entrypoint_hops=%d via %s", *h.EntrypointHops, h.EntrypointPath))
		} else {
			reasons = append(reasons, "unreached_sink")
		}
	}
	if len(reasons) == 0 {
		return fmt.Sprintf("cds=%d", h.CDS)
	}
	return strings.Join(reasons, ", ")
}

func appendTerminalHotspots(sb *strings.Builder, hotspots []XrayHotspot) {
	if len(hotspots) == 0 {
		sb.WriteString("  Top Hotspots      : none (all scanned files within strict thresholds)\n")
		return
	}
	sb.WriteString("  Top Hotspots:\n")
	for i, h := range hotspots {
		sb.WriteString(fmt.Sprintf("    %2d. %-42s [%s · %d LOC · CDS %d · V(G) %d] (%s)\n",
			i+1, h.File, h.Language, h.LOC, h.CDS, h.MaxComplexity, FormatHotspotTriggerSummary(h)))
	}
}

// FormatMarkdown renders a shareable GitHub-flavored Markdown report for PRs, issues, or READMEs.
func FormatMarkdown(rep *XrayReport) string {
	if rep == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Nomos Brownfield X-Ray: `%s`\n\n", rep.ProjectName))
	appendMarkdownHeaderSummary(&sb, rep)
	appendMarkdownSignalTable(&sb, rep)
	sb.WriteString("\n")
	appendMarkdownHotspots(&sb, rep.Hotspots)
	appendMarkdownRamp(&sb, rep)
	sb.WriteString(fmt.Sprintf("Lock baseline debt with zero upfront cleanup:\n```sh\n%s\n```\n\n%s\n", rep.NextCommand, FormatBadgeMarkdown(rep)))
	return sb.String()
}

func appendMarkdownHeaderSummary(sb *strings.Builder, rep *XrayReport) {
	if rep.DiffBaseRef != "" {
		sb.WriteString(fmt.Sprintf("**Diff Scope:** `%s...HEAD` (`%d` changed source files) · **Hangover Score:** `%d/100` (Grade **%s**) · **Scanned:** `%d` files (`%d` LOC) in `%dms`\n\n",
			rep.DiffBaseRef, rep.DiffFiles, rep.HangoverScore, rep.Grade, rep.FilesScanned, rep.TotalLOC, rep.DurationMillis))
		return
	}
	if rep.Grade == "N/A" {
		sb.WriteString(fmt.Sprintf("**Hangover Score:** `N/A` (Ungraded - `%d%%` language coverage; unscanned: `%s`) · **Scanned:** `%d` files (`%d` LOC) in `%dms`\n\n",
			rep.CoveragePct, FormatLanguageBreakdown(rep.UnscannedLanguages), rep.FilesScanned, rep.TotalLOC, rep.DurationMillis))
		return
	}
	sb.WriteString(fmt.Sprintf("**Hangover Score:** `%d/100` (Grade **%s**) · **Scanned:** `%d` files (`%d` LOC) in `%dms`\n\n",
		rep.HangoverScore, rep.Grade, rep.FilesScanned, rep.TotalLOC, rep.DurationMillis))
}

func appendMarkdownSignalTable(sb *strings.Builder, rep *XrayReport) {
	sb.WriteString("| Signal | Count |\n| :--- | ---: |\n")
	for _, row := range []struct {
		label string
		val   int
	}{
		{"Structural Clone Groups", rep.CloneGroups},
		{fmt.Sprintf("Monolith Files (`>%d` LOC)", effectiveMaxFileLOC(rep)), rep.MonolithFiles},
		{fmt.Sprintf("Oversized / Complex Functions (`>%d` LOC / `V(G)>%d`)", effectiveMaxFuncLOC(rep), effectiveMaxComplexity(rep)), rep.OversizedFuncs},
		{"High-Arity Functions (`>8` params)", rep.HighArityFuncs},
		{"Deep-Nesting Functions (`>5` levels)", rep.DeepNestingFuncs},
		{"Magic-String Clusters (`>10` repeats)", rep.MagicStringGroups},
		{"Empty / Stub Blocks", rep.EmptyStubs},
		{"Skipped Tests", rep.SkippedTests},
		{"Swallowed / Unchecked Errors", rep.UncheckedErrors},
		{"Untracked Workaround Comments (`HACK`/`FIXME`)", rep.UntrackedWorkarounds},
		{"Secret / Host-Path Leaks", rep.SecretPathLeaks},
		{"Security Sinks (`CWE-89`/`22`/`78`/`295`/`522`)", rep.SecuritySinks},
		{"Untyped DTO Boundary Escapes", rep.UntypedBoundaryReads},
		{"Phantom Wire Keys", rep.PhantomWireKeys},
		{"Dependency Spine Depth", rep.SpineDepth},
		{"Reachable Source Files", rep.ReachableFiles},
		{"Unreached Dust Files", rep.UnreachedFiles},
		{"Inferred Clean Architecture Rules", rep.InferredBoundaries},
	} {
		sb.WriteString(fmt.Sprintf("| %s | `%d` |\n", row.label, row.val))
	}
	if rep.SecuritySinks > 0 {
		sb.WriteString(fmt.Sprintf("| Entrypoint-Reachable Security Sinks | `%d` |\n", rep.ReachableSinks))
	}
	if rep.InstructionDrift != nil && rep.InstructionDrift.FilesChecked > 0 {
		sb.WriteString(fmt.Sprintf("| Stale Agent Instruction / Skill Refs | `%d` (`%d` docs scanned) |\n",
			rep.InstructionDrift.TotalDrifted, rep.InstructionDrift.FilesChecked))
	}
	if rep.NeverCoverage != nil && rep.NeverCoverage.TotalNevers > 0 {
		sb.WriteString(fmt.Sprintf("| Never Coverage by Sensors | `%d%%` (`%d/%d` backed, `%d` wishes) |\n",
			rep.NeverCoverage.CoveragePct, rep.NeverCoverage.BackedNevers, rep.NeverCoverage.TotalNevers, rep.NeverCoverage.WishNevers))
	}
}

func appendMarkdownRamp(sb *strings.Builder, rep *XrayReport) {
	if len(rep.RampSteps) == 0 {
		return
	}
	sb.WriteString("### 3-Step Tonight Ramp\n\n")
	for _, step := range rep.RampSteps {
		sb.WriteString(fmt.Sprintf("- %s\n", step))
	}
	sb.WriteString("\n")
}

func appendMarkdownHotspots(sb *strings.Builder, hotspots []XrayHotspot) {
	if len(hotspots) == 0 {
		return
	}
	sb.WriteString("### Top Structural Hotspots\n\n")
	sb.WriteString("| File | Language | LOC | CDS | Max Complexity | Triggers |\n")
	sb.WriteString("| :--- | :--- | ---: | ---: | ---: | :--- |\n")
	for _, h := range hotspots {
		sb.WriteString(fmt.Sprintf("| `%s` | `%s` | `%d` | `%d` | `%d` | `%s` |\n",
			h.File, h.Language, h.LOC, h.CDS, h.MaxComplexity, FormatHotspotTriggerSummary(h)))
	}
	sb.WriteString("\n")
}

// FormatLanguageBreakdown formats scanned file counts per language in deterministic descending order.
func FormatLanguageBreakdown(langs map[string]int) string {
	if len(langs) == 0 {
		return "no supported code files"
	}
	keys := make([]string, 0, len(langs))
	for k := range langs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if langs[keys[i]] != langs[keys[j]] {
			return langs[keys[i]] > langs[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s:%d", k, langs[k]))
	}
	return strings.Join(parts, ", ")
}

func effectiveMaxFileLOC(rep *XrayReport) int {
	if rep != nil && rep.MaxFileLOCThreshold > 0 {
		return rep.MaxFileLOCThreshold
	}
	return 400
}

func effectiveMaxFuncLOC(rep *XrayReport) int {
	if rep != nil && rep.MaxFuncLOCThreshold > 0 {
		return rep.MaxFuncLOCThreshold
	}
	return 60
}

func effectiveMaxComplexity(rep *XrayReport) int {
	if rep != nil && rep.MaxComplexityThreshold > 0 {
		return rep.MaxComplexityThreshold
	}
	return 15
}
