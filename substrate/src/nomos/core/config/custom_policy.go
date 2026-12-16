// Package config implements declarative custom policy rules, path-scoped threshold
// overrides, probe severity classification, and custom verification gate contracts.
// @intent go_ssot_and_json_schema_spec.md
package config

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// ProbeSeverityError enforces a hard verification failure on gate breach (default).
	ProbeSeverityError = "error"
	// ProbeSeverityWarn records an advisory warning on tunable probes when strict_mode is false.
	ProbeSeverityWarn = "warn"
	// DefaultCustomGateTimeoutSeconds is the default subprocess timeout for custom_gates entries.
	DefaultCustomGateTimeoutSeconds = 60
	// MaxCustomGateTimeoutSeconds bounds custom_gates subprocess execution timeouts.
	MaxCustomGateTimeoutSeconds = 600
	// PluginProtocolVersion identifies Nomos Subprocess Plugin Protocol v1.
	PluginProtocolVersion = "1"
)

var customGateIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// EffectiveSeverity returns normalized severity defaulting to "error".
func (c CustomGateConfig) EffectiveSeverity() string {
	norm := strings.ToLower(strings.TrimSpace(c.Severity))
	if norm == "" {
		return ProbeSeverityError
	}
	return norm
}

// EffectiveTimeoutSeconds returns bounded custom gate timeout in seconds.
func (c CustomGateConfig) EffectiveTimeoutSeconds() int {
	if c.TimeoutSeconds <= 0 {
		return DefaultCustomGateTimeoutSeconds
	}
	return c.TimeoutSeconds
}

// EffectiveName returns the display name for a custom gate.
func (c CustomGateConfig) EffectiveName() string {
	if trimmed := strings.TrimSpace(c.Name); trimmed != "" {
		return trimmed
	}
	return fmt.Sprintf("Custom Gate (%s)", strings.TrimSpace(c.ID))
}

// MatchesPath reports whether relPath matches any glob in the override rule.
func (r ThresholdOverrideRule) MatchesPath(relPath string) bool {
	return MatchesAnyConfigGlob(r.Paths, relPath)
}

// ApplyTo overlays non-zero threshold fields onto base thresholds.
func (r ThresholdOverrideRule) ApplyTo(base ThresholdsConfig) ThresholdsConfig {
	out := base
	applyPositiveInt(&out.MaxCognitiveDebtScore, r.MaxCognitiveDebtScore)
	applyPositiveInt(&out.MaxCyclomaticComplexity, r.MaxCyclomaticComplexity)
	applyPositiveInt(&out.MaxFileLOC, r.MaxFileLOC)
	applyPositiveInt(&out.MaxFuncLOC, r.MaxFuncLOC)
	applyPositiveInt(&out.MinCloneLines, r.MinCloneLines)
	applyPositiveInt(&out.MaxFuncParams, r.MaxFuncParams)
	applyPositiveInt(&out.MaxMagicStringDuplication, r.MaxMagicStringDuplication)
	applyPositiveInt(&out.MaxPackageFiles, r.MaxPackageFiles)
	applyPositiveInt(&out.MaxPackageLOC, r.MaxPackageLOC)
	if r.MinCommentDensityPct != nil {
		out.MinCommentDensityPct = *r.MinCommentDensityPct
	}
	if r.MinTestCoveragePct != nil {
		out.MinTestCoveragePct = *r.MinTestCoveragePct
	}
	return out
}

func applyPositiveInt(dst *int, val int) {
	if val > 0 {
		*dst = val
	}
}

// ResolveEffectiveThresholdsForPath computes thresholds for relPath by overlaying matching rules.
func ResolveEffectiveThresholdsForPath(cfg *EcosystemConfig, relPath string) ThresholdsConfig {
	if cfg == nil {
		return DefaultNomosConfig().Governance.QualityGates.Thresholds
	}
	out := cfg.Governance.QualityGates.Thresholds
	if strings.TrimSpace(relPath) == "" {
		return out
	}
	for _, rule := range cfg.Governance.QualityGates.ThresholdOverrides {
		if rule.MatchesPath(relPath) {
			out = rule.ApplyTo(out)
		}
	}
	return out
}

// CollectAllImmutablePaths merges immutable_test_paths with all custom_gates protected_paths.
func CollectAllImmutablePaths(cfg *EcosystemConfig) []string {
	if cfg == nil {
		return nil
	}
	out := make([]string, 0, len(cfg.Governance.QualityGates.ImmutableTestPaths))
	out = append(out, cfg.Governance.QualityGates.ImmutableTestPaths...)
	for _, gate := range cfg.Governance.QualityGates.CustomGates {
		out = append(out, gate.ProtectedPaths...)
	}
	return out
}

var constitutionalImmutableProbes = map[string]bool{
	"anti_shim":           true,
	"capbac_release":      true,
	"commit_schema":       true,
	"config_immutability": true,
	"contract_parity":     true,
	"cwe_sinks":           true,
	"dead_code":           true,
	"forbidden_literals":  true,
	"go_toolchain":        true,
	"intent_parity":       true,
	"intent_steelman":     true,
	"intent_traceability": true,
	"plane_separation":    true,
	"polyglot_toolchain":  true,
	"protected_branch":    true,
	"secret":              true,
	"tdd":                 true,
	"test_hygiene":        true,
	"threshold_integrity": true,
	"worktree_boundary":   true,
	"zero_alias":          true,
}

// IsConstitutionalImmutableProbe reports whether probeID cannot be downgraded to advisory warn.
func IsConstitutionalImmutableProbe(probeID string) bool {
	return constitutionalImmutableProbes[strings.ToLower(strings.TrimSpace(probeID))]
}

// ValidateCustomPolicies validates threshold_overrides, probe_severities, custom_gates, and allowed_plugins.
func ValidateCustomPolicies(cfg *EcosystemConfig) error {
	if cfg == nil {
		return nil
	}
	if err := validateThresholdOverrides(cfg.Governance.QualityGates.ThresholdOverrides); err != nil {
		return err
	}
	if err := validateProbeSeverities(cfg.Governance.QualityGates.ProbeSeverities); err != nil {
		return err
	}
	if err := validateCustomGates(cfg.Governance.QualityGates.CustomGates); err != nil {
		return err
	}
	if err := validatePolyglotPresets(cfg.Governance.QualityGates.GetContractsBoundary().Presets); err != nil {
		return err
	}
	return validateAllowedPlugins(cfg.Governance.Boundary.AllowedPlugins)
}

func validateThresholdOverrides(rules []ThresholdOverrideRule) error {
	for i, rule := range rules {
		if len(rule.Paths) == 0 {
			return fmt.Errorf("threshold_overrides[%d] requires at least one path glob", i)
		}
		if err := validateOverrideValues(i, rule); err != nil {
			return err
		}
	}
	return nil
}

func validateOverrideValues(idx int, r ThresholdOverrideRule) error {
	ints := []struct {
		key string
		val int
	}{
		{"max_cognitive_debt_score", r.MaxCognitiveDebtScore},
		{"max_cyclomatic_complexity", r.MaxCyclomaticComplexity},
		{"max_file_loc", r.MaxFileLOC},
		{"max_func_loc", r.MaxFuncLOC},
		{"min_clone_lines", r.MinCloneLines},
		{"max_func_params", r.MaxFuncParams},
		{"max_magic_string_duplication", r.MaxMagicStringDuplication},
		{"max_package_files", r.MaxPackageFiles},
		{"max_package_loc", r.MaxPackageLOC},
	}
	for _, item := range ints {
		if item.val < 0 {
			return fmt.Errorf("threshold_overrides[%d].%s must be non-negative, got %d", idx, item.key, item.val)
		}
	}
	if err := validateOptionalPct(idx, "min_comment_density_pct", r.MinCommentDensityPct); err != nil {
		return err
	}
	return validateOptionalPct(idx, "min_test_coverage_pct", r.MinTestCoveragePct)
}

func validateOptionalPct(idx int, key string, val *int) error {
	if val != nil && (*val < 0 || *val > 100) {
		return fmt.Errorf("threshold_overrides[%d].%s must be between 0 and 100, got %d", idx, key, *val)
	}
	return nil
}

func validateProbeSeverities(severities map[string]string) error {
	for rawProbe, rawSev := range severities {
		probe := strings.ToLower(strings.TrimSpace(rawProbe))
		if probe == "" {
			return fmt.Errorf("probe_severities cannot contain an empty probe ID")
		}
		sev := strings.ToLower(strings.TrimSpace(rawSev))
		if sev != ProbeSeverityError && sev != ProbeSeverityWarn {
			return fmt.Errorf("probe_severities[%q] must be error or warn, got %q", probe, rawSev)
		}
		if sev == ProbeSeverityWarn && IsConstitutionalImmutableProbe(probe) {
			return fmt.Errorf("probe_severities[%q] cannot be downgraded to warn: constitutional integrity probe", probe)
		}
	}
	return nil
}

func validateCustomGates(gates []CustomGateConfig) error {
	seen := make(map[string]bool, len(gates))
	for i, gate := range gates {
		id := strings.TrimSpace(gate.ID)
		if !customGateIDPattern.MatchString(id) {
			return fmt.Errorf("custom_gates[%d].id must match ^[a-z0-9][a-z0-9_-]*$, got %q", i, gate.ID)
		}
		if seen[id] {
			return fmt.Errorf("custom_gates contains duplicate id %q", id)
		}
		seen[id] = true
		if strings.TrimSpace(gate.Command) == "" {
			return fmt.Errorf("custom_gates[%q].command cannot be empty", id)
		}
		sev := gate.EffectiveSeverity()
		if sev != ProbeSeverityError && sev != ProbeSeverityWarn {
			return fmt.Errorf("custom_gates[%q].severity must be error or warn, got %q", id, gate.Severity)
		}
		if gate.TimeoutSeconds < 0 || gate.TimeoutSeconds > MaxCustomGateTimeoutSeconds {
			return fmt.Errorf("custom_gates[%q].timeout_seconds must be between 0 and %d, got %d", id, MaxCustomGateTimeoutSeconds, gate.TimeoutSeconds)
		}
	}
	return nil
}

func validateAllowedPlugins(allowed []string) error {
	for i, raw := range allowed {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			return fmt.Errorf("allowed_plugins[%d] cannot be empty", i)
		}
		if strings.HasPrefix(name, "nomos-plugin-") {
			return fmt.Errorf("allowed_plugins[%d] should use short plugin name without nomos-plugin- prefix: %q", i, raw)
		}
	}
	return nil
}

func validatePolyglotPresets(presets []PolyglotPresetRule) error {
	for i, rule := range presets {
		if !IsValidPolyglotPreset(rule.Preset) {
			return fmt.Errorf("contracts.presets[%d].preset must be one of %s, %s, %s, or %s, got %q",
				i, PolyglotPresetOpenAPI, PolyglotPresetSQLModel, PolyglotPresetProtobuf, PolyglotPresetBackendStruct, rule.Preset)
		}
		if err := validateRelativePresetPaths(i, "sources", rule.Sources); err != nil {
			return err
		}
		if err := validateRelativePresetPaths(i, "consumers", rule.Consumers); err != nil {
			return err
		}
	}
	return nil
}

func isEscapingRelativePath(raw, clean string) bool {
	if filepath.IsAbs(raw) || strings.HasPrefix(clean, "/") {
		return true
	}
	return clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../")
}

func validateRelativePresetPaths(idx int, field string, paths []string) error {
	for j, raw := range paths {
		clean := filepath.ToSlash(strings.TrimSpace(raw))
		if clean == "" {
			return fmt.Errorf("contracts.presets[%d].%s[%d] cannot be empty", idx, field, j)
		}
		if isEscapingRelativePath(raw, clean) {
			return fmt.Errorf("contracts.presets[%d].%s[%d] must stay workspace-relative without traversal: %q", idx, field, j, raw)
		}
	}
	return nil
}

// MatchesAnyConfigGlob reports whether relPath matches any glob pattern in patterns.
func MatchesAnyConfigGlob(patterns []string, relPath string) bool {
	norm := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./")
	for _, raw := range patterns {
		if MatchConfigGlob(raw, norm) {
			return true
		}
	}
	return false
}

// MatchConfigGlob matches a workspace-relative path against a glob supporting **, *, and prefixes.
func MatchConfigGlob(pattern, relPath string) bool {
	pat := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(pattern)), "./")
	target := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./")
	if pat == "" || target == "" {
		return false
	}
	if pat == target || pat == "**" {
		return true
	}
	if strings.HasSuffix(pat, "/**") {
		prefix := strings.TrimSuffix(pat, "/**")
		return target == prefix || strings.HasPrefix(target, prefix+"/")
	}
	if strings.Contains(pat, "**") {
		return matchDoubleStarSegments(strings.Split(pat, "/"), strings.Split(target, "/"))
	}
	matched, err := filepath.Match(pat, target)
	return err == nil && matched
}

func matchDoubleStarSegments(patSegs, pathSegs []string) bool {
	if len(patSegs) == 0 {
		return len(pathSegs) == 0
	}
	if patSegs[0] == "**" {
		if matchDoubleStarSegments(patSegs[1:], pathSegs) {
			return true
		}
		return len(pathSegs) > 0 && matchDoubleStarSegments(patSegs, pathSegs[1:])
	}
	if len(pathSegs) == 0 {
		return false
	}
	ok, err := filepath.Match(patSegs[0], pathSegs[0])
	if err != nil || !ok {
		return false
	}
	return matchDoubleStarSegments(patSegs[1:], pathSegs[1:])
}
