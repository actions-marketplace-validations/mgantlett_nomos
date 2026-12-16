package config

import (
	"encoding/json"
	"strings"
	"testing"
)

// @verifies TC-SSOT-09
func TestCustomPolicySchemaReflectionAndValidation(t *testing.T) {
	raw, err := GenerateConfigJSONSchema()
	if err != nil {
		t.Fatalf("GenerateConfigJSONSchema failed: %v", err)
	}
	var parsed JSONSchemaNode
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	gov := parsed.Properties["governance"]
	if gov.Properties["boundary"].Properties["allowed_plugins"] == nil {
		t.Fatalf("expected allowed_plugins in boundary schema")
	}
	qg := gov.Properties["quality_gates"]
	for _, key := range []string{"threshold_overrides", "probe_severities", "custom_gates"} {
		if qg.Properties[key] == nil {
			t.Fatalf("expected %s property in quality_gates schema", key)
		}
	}
	ps := qg.Properties["probe_severities"]
	if ps.Type != "object" || len(ps.PatternProperties) == 0 {
		t.Fatalf("expected patternProperties on probe_severities, got %+v", ps)
	}
}

// @verifies TC-SSOT-09
func TestValidateCustomPoliciesRejectsInvalidRules(t *testing.T) {
	t.Run("constitutional_probe_warn_rejected", func(t *testing.T) {
		cfg := DefaultNomosConfig()
		cfg.Governance.QualityGates.ProbeSeverities = map[string]string{"secret": "warn"}
		if err := ValidateConfig(cfg); err == nil || !strings.Contains(err.Error(), "constitutional") {
			t.Fatalf("expected constitutional probe warn rejection, got %v", err)
		}
	})

	t.Run("invalid_probe_severity_off_rejected", func(t *testing.T) {
		cfg := DefaultNomosConfig()
		cfg.Governance.QualityGates.ProbeSeverities = map[string]string{"loop_amplification": "off"}
		if err := ValidateConfig(cfg); err == nil {
			t.Fatalf("expected invalid severity off to be rejected")
		}
	})

	t.Run("tunable_probe_warn_accepted", func(t *testing.T) {
		cfg := DefaultNomosConfig()
		cfg.Governance.QualityGates.ProbeSeverities = map[string]string{"loop_amplification": "warn"}
		if err := ValidateConfig(cfg); err != nil {
			t.Fatalf("expected tunable probe warn to pass ValidateConfig, got %v", err)
		}
	})

	t.Run("custom_gate_duplicate_and_bad_id_rejected", func(t *testing.T) {
		cfg := DefaultNomosConfig()
		cfg.Governance.QualityGates.CustomGates = []CustomGateConfig{
			{ID: "Bad ID", Command: "echo ok"},
		}
		if err := ValidateConfig(cfg); err == nil {
			t.Fatalf("expected invalid custom gate id to fail")
		}
		cfg.Governance.QualityGates.CustomGates = []CustomGateConfig{
			{ID: "openapi-lint", Command: "echo ok"},
			{ID: "openapi-lint", Command: "echo ok2"},
		}
		if err := ValidateConfig(cfg); err == nil {
			t.Fatalf("expected duplicate custom gate id to fail")
		}
	})

	t.Run("allowed_plugins_prefix_rejected", func(t *testing.T) {
		cfg := DefaultNomosConfig()
		cfg.Governance.Boundary.AllowedPlugins = []string{"nomos-plugin-jira"}
		if err := ValidateConfig(cfg); err == nil {
			t.Fatalf("expected prefixed plugin name to fail validation")
		}
	})

	t.Run("polyglot_presets_validation", func(t *testing.T) {
		cfg := DefaultNomosConfig()
		cfg.Governance.QualityGates.Contracts = &ContractsBoundaryConfig{
			Presets: []PolyglotPresetRule{
				{Name: "api", Preset: PolyglotPresetOpenAPI, Sources: []string{"api/openapi.yaml"}, Consumers: []string{"web/src"}},
				{Preset: PolyglotPresetSQLModel},
				{Preset: PolyglotPresetProtobuf},
				{Preset: PolyglotPresetBackendStruct, StrictFields: true},
			},
		}
		if err := ValidateConfig(cfg); err != nil {
			t.Fatalf("expected valid polyglot presets, got %v", err)
		}
		cfg.Governance.QualityGates.Contracts.Presets = []PolyglotPresetRule{{Preset: "graphql-magic"}}
		if err := ValidateConfig(cfg); err == nil {
			t.Fatalf("expected unknown preset kind to fail validation")
		}
		cfg.Governance.QualityGates.Contracts.Presets = []PolyglotPresetRule{
			{Preset: PolyglotPresetOpenAPI, Sources: []string{"../escape.yaml"}},
		}
		if err := ValidateConfig(cfg); err == nil {
			t.Fatalf("expected parent traversal source path to fail validation")
		}
	})
}

func TestResolveEffectiveThresholdsForPathAndImmutablePaths(t *testing.T) {
	zero := 0
	cfg := DefaultNomosConfig()
	cfg.Governance.QualityGates.ImmutableTestPaths = []string{"tests/critical/**"}
	cfg.Governance.QualityGates.ThresholdOverrides = []ThresholdOverrideRule{
		{Name: "legacy", Paths: []string{"src/legacy/**"}, MaxFileLOC: 650, MinCommentDensityPct: &zero},
		{Name: "core", Paths: []string{"src/core/**/*.go"}, MaxFileLOC: 250, MaxFuncLOC: 40},
	}
	cfg.Governance.QualityGates.CustomGates = []CustomGateConfig{
		{ID: "openapi", Command: "echo ok", ProtectedPaths: []string{"scripts/gates/**"}},
	}

	legacy := ResolveEffectiveThresholdsForPath(cfg, "src/legacy/adapter.go")
	if legacy.MaxFileLOC != 650 || legacy.MinCommentDensityPct != 0 {
		t.Fatalf("expected legacy override applied, got %+v", legacy)
	}
	core := ResolveEffectiveThresholdsForPath(cfg, "src/core/engine/run.go")
	if core.MaxFileLOC != 250 || core.MaxFuncLOC != 40 {
		t.Fatalf("expected core override applied, got %+v", core)
	}
	untouched := ResolveEffectiveThresholdsForPath(cfg, "src/other/foo.go")
	if untouched.MaxFileLOC != 400 {
		t.Fatalf("expected default 400 for unmatched path, got %d", untouched.MaxFileLOC)
	}
	immut := CollectAllImmutablePaths(cfg)
	if len(immut) != 2 || immut[1] != "scripts/gates/**" {
		t.Fatalf("expected protected_paths merged into immutable paths, got %v", immut)
	}
}
