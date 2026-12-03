// @intent task_lifecycle_cli_spec.md
package tui

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
)

// RenderVerificationSummary renders the Definition of Done law & gate summary table to stdout.
func RenderVerificationSummary(report *verify.PipelineReport) {
	if report == nil {
		return
	}
	fmt.Println(RenderBrandTitle(i18n.T("verify.title")))
	fmt.Println(UiRule(RuleStandard))
	for _, law := range report.LawReports {
		status := i18n.T("verify.status.pass")
		if !law.Passed {
			status = i18n.T("verify.status.fail")
		}
		cells := i18n.TF("verify.cells_badge", map[string]string{
			"passed": strconv.Itoa(law.PassedCells),
			"total":  strconv.Itoa(law.TotalCells),
		})
		fmt.Printf("  %s %s %s     %s   %s\n",
			UiLabelStyle.Render(i18n.TF("verify.law_prefix", map[string]string{"law": strconv.Itoa(law.Law)})),
			PadStyled(law.Name, 30, UiBoldValueStyle),
			PadStyled(cells, 11, UiMutedStyle),
			StyleSemanticBadge(status),
			UiMutedStyle.Render("("+law.Domain+")"))
	}
	fmt.Println(UiRule(RuleStandard))
	if !report.Passed {
		renderFailedGatesBlock(report)
		return
	}
	fmt.Printf("  %s\n", UiSuccessStyle.Render(i18n.TF("verify.all_laws_enforced", map[string]string{
		"passed": strconv.Itoa(report.GatesPassed),
		"total":  strconv.Itoa(report.GatesTotal),
	})))
	if sLine := sensorsummary.FormatSensorSummaryLine(report.SensorSummary, report.UnindexedExtensions); sLine != "" {
		fmt.Printf("  %s\n", UiMutedStyle.Render(i18n.TF("verify.sensor_coverage", map[string]string{"summary": sLine})))
	}
}

func renderFailedGatesBlock(report *verify.PipelineReport) {
	fmt.Printf("  %s\n", UiDangerStyle.Render(i18n.TF("verify.failed_summary", map[string]string{
		"passed": strconv.Itoa(report.GatesPassed),
		"total":  strconv.Itoa(report.GatesTotal),
	})))
	for _, res := range report.GateResults {
		if res.Passed {
			continue
		}
		fmt.Printf("    ⚠️  %s %s\n", UiDangerStyle.Render("["+res.GateName+"]"), UiValueStyle.Render(res.Message))
		if res.Remedy != "" {
			fmt.Printf("       %s %s\n", UiWarnStyle.Render(i18n.T("verify.remedy_label")), UiValueStyle.Render(res.Remedy))
		}
		if res.ProbeID != "" {
			fmt.Printf("       %s %s\n", UiLabelStyle.Render(i18n.T("verify.inspect_label")), UiCommandStyle.Render("nomos capabilities "+res.ProbeID))
		}
	}
}

// RenderGateIntegrityAttestationSummary renders the Cell 2.3 three-vector gate integrity summary.
func RenderGateIntegrityAttestationSummary(report *verify.ProofReport) {
	if report == nil {
		return
	}
	fmt.Println(RenderBrandTitle("🛡️  Nomos Gate Integrity & Invariant Attestation (Cell 2.3)"))
	if report.IsCodebaseTargeted {
		fmt.Printf("  %s %s %s\n", UiLabelStyle.Render("Target Codebase:"), UiBoldValueStyle.Render(report.TargetDir), UiMutedStyle.Render(fmt.Sprintf("(%d Go files analyzed)", report.CodebaseFilesScanned)))
	}
	fmt.Println(UiRule(RuleStandard))
	renderProofVectorRow("Vector 1: Mutation Testing Sensitivity (MS)", fmt.Sprintf("[%.1f%% · %d/%d Killed]", report.MutationScore, report.MutationKilled, report.MutationTotal), passFailLabel(report.MutationScore >= 100.0), report.DurationVector1Micros)
	renderProofVectorRow("Vector 2: Metamorphic Reference Invariance (FPR)", fmt.Sprintf("[%.1f%% · %d/%d Passed]", report.FalsePositiveRate, report.ReferenceGatesPass, report.ReferenceGatesTotal), passFailLabel(report.FalsePositiveRate == 0.0), report.DurationVector2Micros)
	renderProofVectorRow("Vector 3: AST Structural Anti-Vacuity Audit", fmt.Sprintf("[%d/%d Non-Trivial]", report.NonVacuousGates, report.TotalGatesEvaluated), passFailLabel(report.TotalGatesEvaluated > 0 && report.NonVacuousGates >= report.TotalGatesEvaluated), report.DurationVector3Micros)
	fmt.Println(UiRule(RuleStandard))
	totalMs := fmt.Sprintf("(Total: %.2f ms)", float64(report.DurationTotalMicros)/1000.0)
	if report.Passed {
		fmt.Printf("  %s %s\n", UiSuccessStyle.Render("✅ Deterministic Gate Integrity Invariants Satisfied · Exit Code 0"), UiMutedStyle.Render(totalMs))
		return
	}
	fmt.Printf("  %s %s\n", UiDangerStyle.Render("❌ Gate Integrity Invariant Attestation Failed"), UiMutedStyle.Render(totalMs))
}

func passFailLabel(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func renderProofVectorRow(label, metric, status string, durationMicros int64) {
	fmt.Printf("  %s %s %s   %s\n", PadStyled(label, 50, UiBoldValueStyle), PadStyled(metric, 22, UiMutedStyle), StyleSemanticBadge(status), UiMutedStyle.Render(fmt.Sprintf("(%.2f ms)", float64(durationMicros)/1000.0)))
}

// RenderFastFileRadar prints single-file AST and security breaches/warnings to stdout.
func RenderFastFileRadar(res *sensorsummary.FastFileRadarResult) {
	if res == nil {
		return
	}
	for _, b := range res.Breaches {
		fmt.Printf("🚨 %s %s: %s\n", UiDangerStyle.Render("[Nomos Radar Breach]"), UiBoldValueStyle.Render(res.File), UiValueStyle.Render(b))
	}
	for _, w := range res.Warnings {
		fmt.Printf("⚠️  %s %s: %s\n", UiWarnStyle.Render("[Nomos Radar >=80% Budget]"), UiBoldValueStyle.Render(res.File), UiValueStyle.Render(w))
	}
}

// RenderImpactMap formats a 1-hop AST blast-radius report to the given writer.
func RenderImpactMap(out io.Writer, rep *impact.WorkspaceImpactReport) {
	if out == nil || rep == nil {
		return
	}
	fmt.Fprintln(out, RenderBrandTitle("🧭 Nomos 1-Hop AST Blast-Radius & Impact Map"))
	fmt.Fprintln(out, UiRule(RuleStandard))
	if len(rep.ImpactedPackages) == 0 && len(rep.IndirectBoundaries) == 0 && len(rep.FederatedImpacts) == 0 {
		fmt.Fprintf(out, "  %s\n", UiMutedStyle.Render("No modified source files detected in workspace."))
		return
	}
	for _, item := range rep.ImpactedPackages {
		fmt.Fprintf(out, "  %s %s\n", UiSubstrateStyle.Render("•"), UiValueStyle.Render(item))
	}
	if len(rep.IndirectBoundaries) > 0 {
		fmt.Fprintf(out, "  %s\n", UiWarnStyle.Render("⚡ Indirect Coupling Boundaries (Runtime / Wire / Non-AST):"))
		for _, b := range rep.IndirectBoundaries {
			syms := ""
			if len(b.Symbols) > 0 {
				syms = " [" + strings.Join(b.Symbols, ", ") + "]"
			}
			fmt.Fprintf(out, "    • [%s] %s — %s%s\n", UiLabelStyle.Render(b.Category), UiBoldValueStyle.Render(b.File), UiMutedStyle.Render(b.Summary), UiValueStyle.Render(syms))
		}
	}
	if len(rep.FederatedImpacts) > 0 {
		fmt.Fprintf(out, "  %s\n", UiWarnStyle.Render("🌐 Federated Sibling Consumer References:"))
		for _, f := range rep.FederatedImpacts {
			fmt.Fprintf(out, "    • [%s] %s -> %s (%s)\n", UiLabelStyle.Render(f.ConsumerRepo), UiBoldValueStyle.Render(f.ConsumerFile), UiMutedStyle.Render(f.ReferencedToken), UiValueStyle.Render(f.SourceFile))
		}
	}
}
