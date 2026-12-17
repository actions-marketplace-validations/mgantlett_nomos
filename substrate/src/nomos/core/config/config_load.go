// Package config loads, decodes, and validates EcosystemConfig YAML declarations.
// @intent go_ssot_and_json_schema_spec.md
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
	"gopkg.in/yaml.v3"
)

// LoadConfig loads and parses the ecosystem configuration from the specified path or dynamic SSoT.
func LoadConfig(path string) (*EcosystemConfig, error) {
	target, found, err := resolveLoadTarget(path)
	if err != nil {
		return nil, err
	}
	if !found {
		return DefaultNomosConfig(), nil
	}

	data, err := os.ReadFile(target)
	if err != nil {
		return nil, fmt.Errorf("failed reading config from %s: %w", target, err)
	}

	cfg := DefaultNomosConfig()
	if err := decodeConfigYAMLStrict(data, cfg); err != nil {
		return nil, fmt.Errorf("failed parsing config yaml: %w", err)
	}
	cfg.Governance.QualityGates.HasForbiddenLiteralsOverride = hasExplicitForbiddenLiteralsKey(data)
	applyContractEnableOverrides(data, cfg)
	return cfg, nil
}

type strictEcosystemEnvelope struct {
	*EcosystemConfig `yaml:",inline"`
	Extensions       map[string]any `yaml:",inline"`
}

var misplacedRootConfigKeys = map[string]bool{
	"boundary":      true,
	"contracts":     true,
	"defaultBranch": true,
	"governence":    true,
	"quality_gates": true,
	"strict_mode":   true,
	"thresholds":    true,
}

func decodeConfigYAMLStrict(data []byte, cfg *EcosystemConfig) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	env := strictEcosystemEnvelope{EcosystemConfig: cfg}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&env); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	for k := range env.Extensions {
		if misplacedRootConfigKeys[k] {
			return fmt.Errorf("field %s is mis-nested or misspelled at nomos.yaml root", k)
		}
	}
	return nil
}

func resolveLoadTarget(path string) (string, bool, error) {
	if path == "" {
		resolved, err := LocateConfigPath()
		if err != nil {
			return "", false, nil
		}
		return resolved, true, nil
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		if found := checkConfigPaths(path); found != "" {
			return found, true, nil
		}
		return "", false, nil
	}
	return path, true, nil
}

func hasExplicitForbiddenLiteralsKey(data []byte) bool {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return false
	}
	gov, ok := raw["governance"].(map[string]any)
	if !ok {
		return false
	}
	qg, ok := gov["quality_gates"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := qg["forbidden_literals"]
	return exists
}

// ValidateConfig validates an EcosystemConfig struct against architectural invariants.
func ValidateConfig(cfg *EcosystemConfig) error {
	if cfg == nil {
		return fmt.Errorf("ecosystem config cannot be nil")
	}
	if cfg.Project == "" {
		return fmt.Errorf("project identifier cannot be empty")
	}
	if cfg.DefaultBranch == "" {
		return fmt.Errorf("default_branch cannot be empty")
	}
	thresholds := cfg.Governance.QualityGates.Thresholds
	if thresholds.MinTestCoveragePct < 0 || thresholds.MinTestCoveragePct > 100 {
		return fmt.Errorf("min_test_coverage_pct must be between 0 and 100, got %d", thresholds.MinTestCoveragePct)
	}
	if thresholds.MinCommentDensityPct < 0 || thresholds.MinCommentDensityPct > 100 {
		return fmt.Errorf("min_comment_density_pct must be between 0 and 100, got %d", thresholds.MinCommentDensityPct)
	}
	if thresholds.MaxFileLOC <= 0 {
		return fmt.Errorf("max_file_loc must be greater than zero, got %d", thresholds.MaxFileLOC)
	}
	if thresholds.MaxFuncLOC <= 0 {
		return fmt.Errorf("max_func_loc must be greater than zero, got %d", thresholds.MaxFuncLOC)
	}
	return validateGovernanceModes(cfg)
}

func validateGovernanceModes(cfg *EcosystemConfig) error {
	if !IsValidRatchetMode(cfg.Governance.QualityGates.RatchetMode) {
		return fmt.Errorf("ratchet_mode must be standard or upstream, got %q", cfg.Governance.QualityGates.RatchetMode)
	}
	if _, ok := VerifyScopeRank(cfg.Governance.QualityGates.VerifyScope); !ok {
		return fmt.Errorf("verify_scope must be diff or repo, got %q", cfg.Governance.QualityGates.VerifyScope)
	}
	if _, ok := IntentTwinModeRank(cfg.Governance.QualityGates.IntentTwinMode); !ok {
		return fmt.Errorf("intent_twin_mode must be off, feat, or strict, got %q", cfg.Governance.QualityGates.IntentTwinMode)
	}
	if _, ok := TDDModeRank(cfg.Governance.QualityGates.TDDMode); !ok {
		return fmt.Errorf("tdd_mode must be off, ratchet, diff, or strict, got %q", cfg.Governance.QualityGates.TDDMode)
	}
	if _, ok := CoverageModeRank(cfg.Governance.QualityGates.CoverageMode); !ok {
		return fmt.Errorf("coverage_mode must be off, artifact, or live, got %q", cfg.Governance.QualityGates.CoverageMode)
	}
	if !IsValidEgressMode(cfg.Governance.Boundary.EgressMode) {
		return fmt.Errorf("egress_mode must be standard, offline, or allowlist, got %q", cfg.Governance.Boundary.EgressMode)
	}
	if !IsValidCredentialReadMode(cfg.Governance.Boundary.CredentialReadMode) {
		return fmt.Errorf("credential_read_mode must be host_deny, strict, or taint_only, got %q", cfg.Governance.Boundary.CredentialReadMode)
	}
	if !IsValidIsolationMode(cfg.Governance.Boundary.IsolationMode) {
		return fmt.Errorf("isolation_mode must be worktree or branch, got %q", cfg.Governance.Boundary.IsolationMode)
	}
	if err := validateBoundaryIngressModes(cfg.Governance.Boundary); err != nil {
		return err
	}
	if !i18n.IsValidLocale(cfg.Locale) {
		return fmt.Errorf("locale must be en, pl, or pt-br, got %q", cfg.Locale)
	}
	if err := ValidateCustomPolicies(cfg); err != nil {
		return err
	}
	return ValidateCoordinationConfig(cfg.Coordination)
}

func validateBoundaryIngressModes(b BoundaryConfig) error {
	if _, ok := ControlPlaneLockRank(b.ControlPlaneLock); !ok {
		return fmt.Errorf("control_plane_lock must be ask, deny, or off, got %q", b.ControlPlaneLock)
	}
	if _, ok := GitIngressModeRank(b.GitIngressMode); !ok {
		return fmt.Errorf("git_ingress_mode must be warn, quarantine, or off, got %q", b.GitIngressMode)
	}
	return ValidatePinnedAgentConfigs(b.PinnedAgentConfigs)
}
