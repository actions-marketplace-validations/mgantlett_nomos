// Package customgate evaluates declarative nomos.yaml policy extensions:
// path-scoped threshold overrides, per-probe advisory severities, custom verification gates,
// and Law 7 worktree downgrade guards.
// @intent go_ssot_and_json_schema_spec.md
package customgate

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const advisoryWarnPrefix = "[ADVISORY warn] "

// ApplyProbeSeverities converts failing tunable probes configured as "warn" into advisory passes
// strictly when strict_mode is false.
func ApplyProbeSeverities(ctx *vscope.VerifyContext, results []*vscope.GateResult) {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil || cfg.Governance.QualityGates.StrictMode {
		return
	}
	severities := cfg.Governance.QualityGates.ProbeSeverities
	if len(severities) == 0 {
		return
	}
	for _, res := range results {
		applySingleProbeSeverity(res, severities)
	}
}

func applySingleProbeSeverity(res *vscope.GateResult, severities map[string]string) {
	if res == nil || res.Passed || res.Skipped {
		return
	}
	probeID := strings.ToLower(strings.TrimSpace(res.ProbeID))
	if probeID == "" || config.IsConstitutionalImmutableProbe(probeID) {
		return
	}
	if strings.ToLower(strings.TrimSpace(severities[probeID])) != config.ProbeSeverityWarn {
		return
	}
	res.Passed = true
	res.DebtFlagged = true
	if !strings.HasPrefix(res.Message, advisoryWarnPrefix) {
		res.Message = advisoryWarnPrefix + res.Message
	}
}

// MergeThresholdOverrides overlays matching nomos.yaml threshold_overrides rules for relPath onto base.
func MergeThresholdOverrides(base astdebt.Thresholds, cfg *config.EcosystemConfig, relPath string) astdebt.Thresholds {
	if cfg == nil || len(cfg.Governance.QualityGates.ThresholdOverrides) == 0 || strings.TrimSpace(relPath) == "" {
		return base
	}
	matched := false
	merged := cfg.Governance.QualityGates.Thresholds
	for _, rule := range cfg.Governance.QualityGates.ThresholdOverrides {
		if rule.MatchesPath(relPath) {
			merged = rule.ApplyTo(merged)
			matched = true
		}
	}
	if !matched {
		return base
	}
	return applyConfigThresholdsToAST(base, merged)
}

// applyConfigThresholdsToAST copies non-zero ThresholdsConfig fields onto astdebt.Thresholds.
func applyConfigThresholdsToAST(base astdebt.Thresholds, ct config.ThresholdsConfig) astdebt.Thresholds {
	out := base
	copyPos(&out.MaxFileLOC, ct.MaxFileLOC)
	copyPos(&out.MaxFuncLOC, ct.MaxFuncLOC)
	copyPos(&out.MaxComplexity, ct.MaxCyclomaticComplexity)
	copyPos(&out.MaxCDS, ct.MaxCognitiveDebtScore)
	copyPos(&out.MinCloneLines, ct.MinCloneLines)
	copyPos(&out.MaxFuncParams, ct.MaxFuncParams)
	copyPos(&out.MaxMagicStringDuplication, ct.MaxMagicStringDuplication)
	copyPos(&out.MaxPackageFiles, ct.MaxPackageFiles)
	copyPos(&out.MaxPackageLOC, ct.MaxPackageLOC)
	if ct.MinCommentDensityPct >= 0 {
		out.MinDocstringDensity = ct.MinCommentDensityPct
	}
	if ct.MinTestCoveragePct >= 0 {
		out.MinCoverage = float64(ct.MinTestCoveragePct)
	}
	return out
}

func copyPos(dst *int, val int) {
	if val > 0 {
		*dst = val
	}
}

// CheckStrictCustomPolicy enforces statutory bounds on custom policies when strict_mode is enabled.
func CheckStrictCustomPolicy(cfg *config.EcosystemConfig) string {
	if cfg == nil || !cfg.Governance.QualityGates.StrictMode {
		return ""
	}
	if msg := checkStrictProbeSeverities(cfg.Governance.QualityGates.ProbeSeverities); msg != "" {
		return msg
	}
	if msg := checkStrictCustomGates(cfg.Governance.QualityGates.CustomGates); msg != "" {
		return msg
	}
	return checkStrictThresholdOverrides(cfg.Governance.QualityGates.ThresholdOverrides)
}

// checkStrictProbeSeverities rejects advisory warn severities while strict_mode=true.
func checkStrictProbeSeverities(severities map[string]string) string {
	for probe, sev := range severities {
		if strings.ToLower(strings.TrimSpace(sev)) == config.ProbeSeverityWarn {
			return fmt.Sprintf("probe_severities[%q] cannot use advisory warn while strict_mode=true", probe)
		}
	}
	return ""
}

// checkStrictCustomGates rejects advisory warn custom gates while strict_mode=true.
func checkStrictCustomGates(gates []config.CustomGateConfig) string {
	for _, g := range gates {
		if g.EffectiveSeverity() == config.ProbeSeverityWarn {
			return fmt.Sprintf("custom_gates[%q] cannot use advisory warn while strict_mode=true", g.ID)
		}
	}
	return ""
}

// checkStrictThresholdOverrides rejects path overrides relaxing statutory ceilings under strict_mode=true.
func checkStrictThresholdOverrides(rules []config.ThresholdOverrideRule) string {
	for i, r := range rules {
		if r.MaxCyclomaticComplexity > 15 || r.MaxFileLOC > 400 || r.MaxFuncLOC > 60 {
			return fmt.Sprintf("threshold_overrides[%d] relaxes statutory bounds while strict_mode=true", i)
		}
		if r.MinTestCoveragePct != nil && *r.MinTestCoveragePct < 55 {
			return fmt.Sprintf("threshold_overrides[%d] relaxes min_test_coverage_pct below 55%% while strict_mode=true", i)
		}
	}
	return ""
}

// CheckWorktreeCustomPolicyDowngrade rejects worktree mutations or weakenings across custom policy blocks.
func CheckWorktreeCustomPolicyDowngrade(trunkCfg, wtCfg *config.EcosystemConfig) string {
	if trunkCfg == nil || wtCfg == nil {
		return ""
	}
	if !reflect.DeepEqual(trunkCfg.Governance.QualityGates.CustomGates, wtCfg.Governance.QualityGates.CustomGates) {
		return "worktree nomos.yaml illegally modifies, prunes, or injects governance.quality_gates.custom_gates from trunk baseline"
	}
	if !reflect.DeepEqual(trunkCfg.Governance.QualityGates.ThresholdOverrides, wtCfg.Governance.QualityGates.ThresholdOverrides) {
		return "worktree nomos.yaml illegally modifies governance.quality_gates.threshold_overrides from trunk baseline"
	}
	if !reflect.DeepEqual(trunkCfg.Governance.QualityGates.ProbeSeverities, wtCfg.Governance.QualityGates.ProbeSeverities) {
		return "worktree nomos.yaml illegally modifies governance.quality_gates.probe_severities from trunk baseline"
	}
	if !reflect.DeepEqual(trunkCfg.Governance.Boundary.AllowedPlugins, wtCfg.Governance.Boundary.AllowedPlugins) {
		return "worktree nomos.yaml illegally modifies governance.boundary.allowed_plugins from trunk baseline"
	}
	return ""
}

// FileLOCFilterFunc matches polygate.FilterRatchetedFileLOC without creating an import cycle.
type FileLOCFilterFunc func(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric, thresh astdebt.Thresholds) []astdebt.FileMetric

// FilterFileLOCWithOverrides applies per-path threshold_overrides before ratcheted file LOC evaluation.
func FilterFileLOCWithOverrides(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric, base astdebt.Thresholds, filter FileLOCFilterFunc) []astdebt.FileMetric {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil || len(cfg.Governance.QualityGates.ThresholdOverrides) == 0 {
		return filter(ctx, root, metrics, base)
	}
	var out []astdebt.FileMetric
	for _, m := range metrics {
		eff := MergeThresholdOverrides(base, cfg, m.Name)
		out = append(out, filter(ctx, root, []astdebt.FileMetric{m}, eff)...)
	}
	return out
}

// ComplexityFilterFunc matches polygate.FilterRatchetedComplexity without creating an import cycle.
type ComplexityFilterFunc func(ctx *vscope.VerifyContext, root string, funcs []astdebt.FunctionMetric, thresh astdebt.Thresholds) ([]astdebt.FunctionMetric, bool)

// FilterComplexityWithOverrides applies per-path threshold_overrides before ratcheted complexity evaluation.
func FilterComplexityWithOverrides(ctx *vscope.VerifyContext, root string, funcs []astdebt.FunctionMetric, base astdebt.Thresholds, filter ComplexityFilterFunc) ([]astdebt.FunctionMetric, bool) {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil || len(cfg.Governance.QualityGates.ThresholdOverrides) == 0 {
		return filter(ctx, root, funcs, base)
	}
	var out []astdebt.FunctionMetric
	checkArity := false
	for _, fn := range funcs {
		eff := MergeThresholdOverrides(base, cfg, fn.File)
		matched, arity := filter(ctx, root, []astdebt.FunctionMetric{fn}, eff)
		out = append(out, matched...)
		if arity {
			checkArity = true
		}
	}
	return out, checkArity
}

// CDSViolationsFunc matches polygate.EvaluateRatchetedCDSViolations without creating an import cycle.
type CDSViolationsFunc func(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric, sources map[string][]byte, thresh astdebt.Thresholds) []string

// EvaluateCDSWithOverrides applies per-path threshold_overrides before ratcheted cognitive debt checks.
func EvaluateCDSWithOverrides(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric, sources map[string][]byte, base astdebt.Thresholds, eval CDSViolationsFunc) []string {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil || len(cfg.Governance.QualityGates.ThresholdOverrides) == 0 {
		return eval(ctx, root, metrics, sources, base)
	}
	var out []string
	for _, m := range metrics {
		eff := MergeThresholdOverrides(base, cfg, m.Name)
		out = append(out, eval(ctx, root, []astdebt.FileMetric{m}, sources, eff)...)
	}
	return out
}
