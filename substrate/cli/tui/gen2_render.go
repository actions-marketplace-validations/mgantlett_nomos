// @intent task_lifecycle_cli_spec.md
package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mtpo"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/prproof"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

// RenderXrayTerminal formats an XrayReport using canonical SophiaLabs Lipgloss design tokens.
func RenderXrayTerminal(rep *xray.XrayReport) string {
	if rep == nil {
		return ""
	}
	var sb strings.Builder
	title := fmt.Sprintf("Nomos Brownfield X-Ray · %s (%dms)", rep.ProjectName, rep.DurationMillis)
	sb.WriteString(RenderBrandTitle(title) + "\n")
	appendXraySummaryLines(&sb, rep)
	appendLipglossHotspots(&sb, rep.Hotspots)
	sb.WriteString(UiRule(RuleStandard) + "\n")
	appendLipglossThreeStepRamp(&sb, rep.RampSteps)
	nextSummary := "Freeze existing brownfield debt into a Day-0 ratchet baseline"
	if rep.Initialized {
		nextSummary = "Evaluate all registered deterministic Definition of Done gates across the repository"
	}
	actions := []types.ActionAffordance{
		{Command: rep.NextCommand, Summary: nextSummary},
	}
	if rep.FilesScanned >= 1500 {
		actions = append(actions, types.ActionAffordance{
			Command: "nomos xray <subdir>",
			Summary: "Monorepo scale detected - zoom into a target subsystem seam in milliseconds",
		})
	}
	if rep.FilesScanned >= 50 && len(rep.Languages) >= 2 {
		actions = append(actions, types.ActionAffordance{
			Command: "https://sophialabs.ca/sovereign",
			Summary: "Multi-language repository detected - inspect cross-PR contract hulls and signed compliance receipts",
		})
	}
	RenderNextActions(&sb, actions)
	return sb.String()
}

func appendXraySummaryLines(sb *strings.Builder, rep *xray.XrayReport) {
	scoreVal := fmt.Sprintf("%s %s",
		UiBoldValueStyle.Render(fmt.Sprintf("%d/100", rep.HangoverScore)),
		RenderXrayGradeBadge(rep.Grade))
	if rep.Grade == "N/A" {
		scoreVal = fmt.Sprintf("%s %s",
			UiBoldValueStyle.Render(fmt.Sprintf("N/A (%d%% coverage)", rep.CoveragePct)),
			RenderXrayGradeBadge(rep.Grade))
	}
	sb.WriteString(KvLine("AI Hangover Score", 18, scoreVal) + "\n")
	if rep.UnscannedCodeFiles > 0 {
		covVal := fmt.Sprintf("%s (%d unscanned file(s) · %d LOC · %s)",
			UiBoldValueStyle.Render(fmt.Sprintf("%d%%", rep.CoveragePct)),
			rep.UnscannedCodeFiles, rep.UnscannedCodeLOC,
			UiMutedStyle.Render(xray.FormatLanguageBreakdown(rep.UnscannedLanguages)))
		sb.WriteString(KvLine("Language Coverage", 18, covVal) + "\n")
	}
	if rep.DiffBaseRef != "" {
		diffVal := fmt.Sprintf("vs %s (%d changed source file(s))",
			UiBoldValueStyle.Render(rep.DiffBaseRef), rep.DiffFiles)
		sb.WriteString(KvLine("Diff Scope", 18, diffVal) + "\n")
	}

	footprint := fmt.Sprintf("%s source files · %s LOC · %s",
		UiBoldValueStyle.Render(fmt.Sprintf("%d", rep.FilesScanned)),
		UiBoldValueStyle.Render(fmt.Sprintf("%d", rep.TotalLOC)),
		UiMutedStyle.Render(xray.FormatLanguageBreakdown(rep.Languages)))
	sb.WriteString(KvLine("Corpus Footprint", 18, footprint) + "\n")

	debt := fmt.Sprintf("%s clone group(s) · %s monolith(s) (>%d LOC) · %s oversized func(s) (>%d LOC)",
		styleNonZeroCount(rep.CloneGroups, UiWarnStyle),
		styleNonZeroCount(rep.MonolithFiles, UiWarnStyle),
		positiveOrDefault(rep.MaxFileLOCThreshold, 400),
		styleNonZeroCount(rep.OversizedFuncs, UiWarnStyle),
		positiveOrDefault(rep.MaxFuncLOCThreshold, 60))
	sb.WriteString(KvLine("Debt Signals", 18, debt) + "\n")

	sigReuse := fmt.Sprintf("%s high-arity · %s deep-nesting · %s magic-string cluster(s)",
		styleNonZeroCount(rep.HighArityFuncs, UiWarnStyle),
		styleNonZeroCount(rep.DeepNestingFuncs, UiWarnStyle),
		styleNonZeroCount(rep.MagicStringGroups, UiWarnStyle))
	sb.WriteString(KvLine("Signature & Reuse", 18, sigReuse) + "\n")

	antiCheat := fmt.Sprintf("%s empty/TODO stub(s) · %s skipped test(s) · %s swallowed error(s) · %s untracked workaround(s) · %s secret/path leak(s) · %s",
		styleNonZeroCount(rep.EmptyStubs, UiWarnStyle),
		styleNonZeroCount(rep.SkippedTests, UiWarnStyle),
		styleNonZeroCount(rep.UncheckedErrors, UiWarnStyle),
		styleNonZeroCount(rep.UntrackedWorkarounds, UiWarnStyle),
		styleNonZeroCount(rep.SecretPathLeaks, UiDangerStyle),
		formatStyledSinkSummary(rep))
	sb.WriteString(KvLine("Anti-Cheat Signals", 18, antiCheat) + "\n")
	appendLipglossPhysicsSignals(sb, rep)
	appendXrayGovernanceLines(sb, rep)
}

// formatStyledSinkSummary renders the CWE sink count with reachable sink count when non-zero.
func formatStyledSinkSummary(rep *xray.XrayReport) string {
	sinks := styleNonZeroCount(rep.SecuritySinks, UiDangerStyle)
	if rep.ReachableSinks > 0 {
		return fmt.Sprintf("%s CWE sink(s) (%d reachable)", sinks, rep.ReachableSinks)
	}
	return fmt.Sprintf("%s CWE sink(s)", sinks)
}

func appendXrayGovernanceLines(sb *strings.Builder, rep *xray.XrayReport) {
	bounds := fmt.Sprintf("%s zero-violation architecture boundary rule(s) ready",
		UiSuccessStyle.Render(fmt.Sprintf("%d", rep.InferredBoundaries)))
	sb.WriteString(KvLine("Clean Boundaries", 18, bounds) + "\n")

	spineLine := fmt.Sprintf("%s step(s) · %s reachable · %s unreached dust file(s)",
		UiBoldValueStyle.Render(fmt.Sprintf("%d", rep.SpineDepth)),
		UiBoldValueStyle.Render(fmt.Sprintf("%d", rep.ReachableFiles)),
		styleNonZeroCount(rep.UnreachedFiles, UiWarnStyle))
	sb.WriteString(KvLine("Topology Spine", 18, spineLine) + "\n")
	appendLipglossInstructionDrift(sb, rep.InstructionDrift)
	appendLipglossNeverCoverage(sb, rep.NeverCoverage)
}

func appendLipglossInstructionDrift(sb *strings.Builder, drift *xray.XrayInstructionDrift) {
	if drift == nil || drift.FilesChecked == 0 {
		return
	}
	summary := fmt.Sprintf("%s stale ref(s) across %d doc/skill file(s) (%d path · %d script · %d symbol)",
		styleNonZeroCount(drift.TotalDrifted, UiWarnStyle),
		drift.FilesChecked, drift.DeadPaths, drift.DeadScripts, drift.DeadSymbols)
	sb.WriteString(KvLine("Instruction Drift", 18, summary) + "\n")
	limit := len(drift.Items)
	if limit > 3 {
		limit = 3
	}
	for i := 0; i < limit; i++ {
		it := drift.Items[i]
		sb.WriteString(fmt.Sprintf("    %s %s [%s] -> %s %s\n",
			UiWarnStyle.Render("drift"),
			UiCommandStyle.Render(fmt.Sprintf("%s:%d", it.File, it.Line)),
			it.Kind,
			it.Target,
			UiMutedStyle.Render("("+it.Detail+")")))
	}
}

func appendLipglossThreeStepRamp(sb *strings.Builder, steps []string) {
	if len(steps) == 0 {
		return
	}
	sb.WriteString("  " + UiHeaderStyle.Render("3-Step Tonight Ramp:") + "\n")
	for _, s := range steps {
		sb.WriteString("    " + UiMutedStyle.Render(s) + "\n")
	}
}

func appendLipglossNeverCoverage(sb *strings.Builder, cov *xray.XrayNeverCoverage) {
	if cov == nil || cov.TotalNevers == 0 {
		return
	}
	pctStyle := UiSuccessStyle
	if cov.CoveragePct < 50 {
		pctStyle = UiDangerStyle
	} else if cov.CoveragePct < 80 {
		pctStyle = UiWarnStyle
	}
	summary := fmt.Sprintf("%s (%d/%d backed · %s wish(es) across %s)",
		pctStyle.Render(fmt.Sprintf("%d%%", cov.CoveragePct)),
		cov.BackedNevers, cov.TotalNevers,
		styleNonZeroCount(cov.WishNevers, UiWarnStyle),
		strings.Join(cov.SourcesScanned, ", "))
	sb.WriteString(KvLine("Never Coverage", 18, summary) + "\n")
	limit := len(cov.UnbackedWishes)
	if limit > 3 {
		limit = 3
	}
	for i := 0; i < limit; i++ {
		w := cov.UnbackedWishes[i]
		sb.WriteString(fmt.Sprintf("    %s %s -> %s %s\n",
			UiWarnStyle.Render("wish"),
			UiCommandStyle.Render(fmt.Sprintf("%s:%d", w.File, w.Line)),
			w.Text,
			UiMutedStyle.Render("(sensor: "+w.SuggestedSensor+")")))
	}
}

func positiveOrDefault(val, fallback int) int {
	if val > 0 {
		return val
	}
	return fallback
}

func appendLipglossHotspots(sb *strings.Builder, hotspots []xray.XrayHotspot) {
	if len(hotspots) == 0 {
		sb.WriteString(KvLine("Top Hotspots", 18, UiSuccessStyle.Render("none (all scanned files within strict thresholds)")) + "\n")
		return
	}
	sb.WriteString("  " + UiHeaderStyle.Render("Top Hotspots:") + "\n")
	for i, h := range hotspots {
		reasons := xray.FormatHotspotTriggerSummary(h)
		rank := UiMutedStyle.Render(fmt.Sprintf("%2d.", i+1))
		fileCol := PadStyled(h.File, 42, UiCommandStyle)
		meta := fmt.Sprintf("[%s · %d LOC · CDS %s · V(G) %d]",
			UiSubstrateStyle.Render(h.Language),
			h.LOC,
			styleHotspotCDS(h.CDS),
			h.MaxComplexity)
		sb.WriteString(fmt.Sprintf("    %s %s %s %s\n", rank, fileCol, meta, UiMutedStyle.Render("("+reasons+")")))
	}
}

// RenderPRProofTerminal renders a PRProofReceipt card using Lipgloss semantic styles.
func RenderPRProofTerminal(receipt *prproof.PRProofReceipt) string {
	if receipt == nil {
		return ""
	}
	var sb strings.Builder
	verdictToken := "PASS"
	if !receipt.Passed {
		verdictToken = "FAIL"
	}
	sb.WriteString(fmt.Sprintf("%s %s\n",
		RenderBrandTitle("Nomos Zero-Trust PR Proof Receipt"),
		StyleSemanticBadge(verdictToken)))
	appendPRProofCoreFields(&sb, receipt)
	sb.WriteString(UiRule(RuleStandard) + "\n")
	appendPRProofMutationAndSeal(&sb, receipt)
	return sb.String()
}

func appendPRProofCoreFields(sb *strings.Builder, receipt *prproof.PRProofReceipt) {
	projVal := fmt.Sprintf("%s @ %s %s",
		UiBoldValueStyle.Render(receipt.ProjectName),
		UiCommandStyle.Render(receipt.HeadCommit),
		UiMutedStyle.Render(fmt.Sprintf("(base %s)", receipt.BaseRef)))
	sb.WriteString(KvLine("Project / Head", 18, projVal) + "\n")

	gateStyle := UiSuccessStyle
	if receipt.GatesPassed < receipt.GatesTotal {
		gateStyle = UiDangerStyle
	}
	gateVal := fmt.Sprintf("%s deterministic gates satisfied",
		gateStyle.Render(fmt.Sprintf("%d/%d", receipt.GatesPassed, receipt.GatesTotal)))
	sb.WriteString(KvLine("DoD Gate Posture", 18, gateVal) + "\n")
	sb.WriteString(KvLine("Plane Separation", 18, StylePlane(receipt.PlaneSummary)) + "\n")

	sign := ""
	deltaStyle := UiSuccessStyle
	if receipt.DebtDelta.DeltaScore > 0 {
		sign = "+"
		deltaStyle = UiDangerStyle
	}
	debtVal := fmt.Sprintf("%d -> %d (%s, %s)",
		receipt.DebtDelta.BaseScore,
		receipt.DebtDelta.HeadScore,
		deltaStyle.Render(fmt.Sprintf("%s%d", sign, receipt.DebtDelta.DeltaScore)),
		RenderXrayGradeBadge(receipt.DebtDelta.HeadGrade))
	sb.WriteString(KvLine("X-Ray Debt Delta", 18, debtVal) + "\n")
	if receipt.PreReviewCatches > 0 {
		catchVal := UiSuccessStyle.Render(fmt.Sprintf("%d shortcut(s) intercepted before review", receipt.PreReviewCatches))
		sb.WriteString(KvLine("Pre-Review Catches", 18, catchVal) + "\n")
	}
}

func appendPRProofMutationAndSeal(sb *strings.Builder, receipt *prproof.PRProofReceipt) {
	if receipt.MutationReport != nil {
		rep := receipt.MutationReport
		mutStyle := UiSuccessStyle
		if !rep.Passed {
			mutStyle = UiDangerStyle
		}
		mutVal := fmt.Sprintf("%s killed (%d/%d mutants, %d survived)",
			mutStyle.Render(fmt.Sprintf("%.1f%%", rep.KillScorePct)),
			rep.MutantsKilled, rep.MutantsTotal, rep.MutantsSurvived)
		sb.WriteString(KvLine("Diff Micro-Mutation", 18, mutVal) + "\n")
	}
	sb.WriteString(KvLine("Receipt SHA-256", 18, UiMutedStyle.Render(receipt.ReceiptSHA256)) + "\n")
	if receipt.MutationReport != nil && len(receipt.MutationReport.Survivors) > 0 {
		appendLipglossMutantSurvivors(sb, receipt.MutationReport.Survivors)
	}
}

// RenderDiffMutationTerminal renders a standalone --mutate-diff report with Lipgloss emphasis.
func RenderDiffMutationTerminal(rep *prproof.DiffMutationReport) string {
	if rep == nil {
		return ""
	}
	var sb strings.Builder
	verdict := "PASS"
	scoreStyle := UiSuccessStyle
	if !rep.Passed {
		verdict = "FAIL"
		scoreStyle = UiDangerStyle
	}
	sb.WriteString(fmt.Sprintf("%s %s · %s (%d/%d mutants vs %s in %dms)\n",
		RenderBrandTitle("Nomos Diff Micro-Mutation Oracle"),
		StyleSemanticBadge(verdict),
		scoreStyle.Render(fmt.Sprintf("%.1f%% Killed", rep.KillScorePct)),
		rep.MutantsKilled, rep.MutantsTotal,
		UiCommandStyle.Render(rep.BaseRef),
		rep.DurationMillis))
	if len(rep.Survivors) > 0 {
		appendLipglossMutantSurvivors(&sb, rep.Survivors)
	}
	return sb.String()
}

// RenderMTPOAdvisories styles MTPO conflict advisories with Lipgloss hemisphere and hazard tokens.
func RenderMTPOAdvisories(conflicts []mtpo.MTPOConflict) string {
	if len(conflicts) == 0 {
		return ""
	}
	lines := make([]string, 0, len(conflicts))
	for _, c := range conflicts {
		kindBadge := UiWarnStyle.Render("[" + c.HazardKind + "]")
		if strings.Contains(strings.ToUpper(c.HazardKind), "WRITE") {
			kindBadge = UiDangerStyle.Render("[" + c.HazardKind + "]")
		}
		line := fmt.Sprintf("! %s Trajectory %s (%s) overlaps predecessor %s (%s) %s files=%v symbols=%v",
			UiWarnStyle.Render("[Nomos MTPO Advisory]"),
			StyleTaskKey(c.LaterTaskKey),
			UiCommandStyle.Render(fmt.Sprintf("seq #%d", c.LaterSeq)),
			StyleTaskKey(c.EarlierTaskKey),
			UiCommandStyle.Render(fmt.Sprintf("seq #%d", c.EarlierSeq)),
			kindBadge,
			c.OverlappingFiles,
			c.OverlappingSymbols)
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func appendLipglossMutantSurvivors(sb *strings.Builder, survivors []prproof.DiffMutant) {
	for _, s := range survivors {
		loc := UiCommandStyle.Render(fmt.Sprintf("%s:%d", s.File, s.Line))
		fn := UiBoldValueStyle.Render(s.Function)
		mut := UiDangerStyle.Render(fmt.Sprintf("%q -> %q", s.OriginalOp, s.MutatedOp))
		sb.WriteString(fmt.Sprintf("  ! [%s] %s (%s) operator %s survived package tests\n",
			UiWarnStyle.Render(s.ID), loc, fn, mut))
	}
}

// RenderXrayGradeBadge colors A/B/C/D-F grades using semantic Lipgloss tokens.
func RenderXrayGradeBadge(grade string) string {
	g := strings.ToUpper(strings.TrimSpace(grade))
	switch {
	case strings.HasPrefix(g, "A"):
		return UiSuccessStyle.Render("Grade " + grade)
	case strings.HasPrefix(g, "B"):
		return UiSubstrateStyle.Render("Grade " + grade)
	case strings.HasPrefix(g, "C"):
		return UiWarnStyle.Render("Grade " + grade)
	default:
		return UiDangerStyle.Render("Grade " + grade)
	}
}

func styleNonZeroCount(n int, nonZeroStyle lipgloss.Style) string {
	if n == 0 {
		return UiMutedStyle.Render("0")
	}
	return nonZeroStyle.Render(fmt.Sprintf("%d", n))
}

func styleHotspotCDS(cds int) string {
	if cds >= 60 {
		return UiDangerStyle.Render(fmt.Sprintf("%d", cds))
	}
	if cds >= 30 {
		return UiWarnStyle.Render(fmt.Sprintf("%d", cds))
	}
	return UiBoldValueStyle.Render(fmt.Sprintf("%d", cds))
}
