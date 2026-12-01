// @intent intent.md task_lifecycle_cli_spec.md nomos_intent_traceability_spec.md polyglot_ast_gate_spec.md
package prproof

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// WriteJSONOrText writes payload as indented JSON when jsonOutput is true, or writes textFn() otherwise.
// @intent task_lifecycle_cli_spec.md
func WriteJSONOrText(out io.Writer, jsonOutput bool, payload any, textFn func() string) error {
	if jsonOutput {
		encoded, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return types.NewNomosError(types.ErrCodeCore, "failed marshaling JSON output: %v", err)
		}
		if _, wErr := fmt.Fprintln(out, string(encoded)); wErr != nil {
			return types.NewNomosError(types.ErrCodeCore, "failed writing JSON output: %v", wErr)
		}
		return nil
	}
	if textFn != nil {
		if _, wErr := fmt.Fprint(out, textFn()); wErr != nil {
			return types.NewNomosError(types.ErrCodeCore, "failed writing terminal output: %v", wErr)
		}
	}
	return nil
}

// ExecuteUpdateBenchBaseline runs the configured benchmark ratchet and updates its baseline metric file.
// @intent software_physics_engine_spec.md
func ExecuteUpdateBenchBaseline(out io.Writer, targetDir string, jsonOutput bool) error {
	cfg, err := config.LoadConfig(targetDir)
	if err != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "failed loading nomos.yaml: %v", err)
	}
	basePath, metrics, uErr := polygate.UpdateBenchmarkBaseline(targetDir, cfg.Governance.QualityGates.BenchmarkRatchet)
	if uErr != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "benchmark baseline update failed: %v", uErr)
	}
	return WriteJSONOrText(out, jsonOutput, map[string]any{"baseline_file": basePath, "metrics": metrics}, func() string {
		return fmt.Sprintf("✅ Updated benchmark ratchet baseline (%d metric(s)) at %s\n", len(metrics), filepath.Base(basePath))
	})
}

// WriteVerifySarif serializes report as OASIS SARIF 2.1.0 JSON to out.
// @intent task_lifecycle_cli_spec.md #SarifLog
func WriteVerifySarif(out io.Writer, report *verify.PipelineReport, version string) error {
	raw, err := MarshalSarifIndent(SarifFromVerifyReport(report, version))
	if err != nil {
		return types.NewNomosError(types.ErrCodeCore, "SARIF serialization failed: %v", err)
	}
	if _, wErr := fmt.Fprintln(out, string(raw)); wErr != nil {
		return types.NewNomosError(types.ErrCodeCore, "SARIF write failed: %v", wErr)
	}
	return nil
}

// ExecutePRProofOutput builds, optionally writes to disk, and renders a Pull Request proof receipt.
// @intent nomos_intent_traceability_spec.md #PRProofReceipt
func ExecutePRProofOutput(out io.Writer, targetDir string, report *verify.PipelineReport, opts PRProofOptions, jsonOutput bool, renderTerminal func(*PRProofReceipt) string) error {
	posture := GatePostureSummary{
		GatesPassed: report.GatesPassed, GatesTotal: report.GatesTotal, PipelinePass: report.Passed,
	}
	receipt, err := BuildPRProofReceipt(targetDir, posture, opts)
	if err != nil {
		return types.NewNomosError(types.ErrCodeCore, "PR proof generation failed: %v", err)
	}
	if strings.TrimSpace(opts.OutputPath) != "" {
		md := FormatPRProofMarkdownForRepo(receipt, targetDir)
		if wErr := os.WriteFile(opts.OutputPath, []byte(md), 0644); wErr != nil {
			return types.NewNomosError(types.ErrCodeCore, "failed writing PR proof receipt %s: %v", opts.OutputPath, wErr)
		}
	}
	if err := WriteJSONOrText(out, jsonOutput, receipt, func() string { return renderTerminal(receipt) }); err != nil {
		return err
	}
	if !receipt.Passed {
		return types.NewNomosError(types.ErrCodeInvariant, "PR proof verification failed")
	}
	return nil
}

// ExecuteIntentBriefOutput renders an Architectural Intent Brief decision card in JSON or Markdown.
// @intent nomos_intent_traceability_spec.md
func ExecuteIntentBriefOutput(out io.Writer, targetDir string, report *verify.PipelineReport, baseRef string, jsonOutput bool) error {
	brief := BuildArchitecturalIntentBrief(targetDir, baseRef, report.Passed)
	if err := WriteJSONOrText(out, jsonOutput, brief, func() string { return FormatArchitecturalIntentBrief(brief) }); err != nil {
		return err
	}
	if !report.Passed {
		return types.NewNomosError(types.ErrCodeInvariant, "verification failed: %d/%d gates passed", report.GatesPassed, report.GatesTotal)
	}
	return nil
}

// ExecuteVerifyFixesOutput builds a repair plan, optionally applies lossless fixes and re-runs the pipeline, and renders output.
// @intent task_lifecycle_cli_spec.md
func ExecuteVerifyFixesOutput(out io.Writer, ctx *vscope.VerifyContext, report *verify.PipelineReport, applyFix, jsonOutput bool) (*verify.PipelineReport, error) {
	plan := BuildVerifyFixPlan(report.Passed, report.GatesPassed, report.GatesTotal, report.GateResults)
	if applyFix {
		applied, fixErr := ApplySafeAutoFixes(ctx.WorktreePath, ctx.IsBaseline, plan)
		if fixErr != nil {
			return report, fixErr
		}
		if len(applied) > 0 {
			recheck, rErr := verify.NewPipeline(verify.DefaultBaselineGates()).Execute(ctx)
			if rErr != nil {
				return report, rErr
			}
			report = recheck
			plan = BuildVerifyFixPlan(report.Passed, report.GatesPassed, report.GatesTotal, report.GateResults)
			plan.AppliedFixes = applied
		}
	}
	err := WriteJSONOrText(out, jsonOutput, plan, func() string { return FormatFixPlanTerminal(plan) })
	return report, err
}

// RecordFailedReportShieldEvents records categorized shield telemetry events for failed verification gates.
func RecordFailedReportShieldEvents(repoRoot, branch string, report *verify.PipelineReport) {
	if report == nil {
		return
	}
	for _, res := range report.GateResults {
		if !res.Passed {
			mem.RecordShieldEvent(repoRoot, classifyVerifyShieldCategory(res.GateName), res.GateName, branch, res.Message)
		}
	}
}

func classifyVerifyShieldCategory(gateName string) string {
	lower := strings.ToLower(gateName)
	for _, k := range []string{"shim", "test", "tdd", "mutation"} {
		if strings.Contains(lower, k) {
			return mem.ShieldCategoryAntiCheat
		}
	}
	for _, k := range []string{"security", "secret", "forbidden", "boundary", "dependency"} {
		if strings.Contains(lower, k) {
			return mem.ShieldCategorySecurityAirlock
		}
	}
	return mem.ShieldCategoryStructuralRatchet
}
