package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCoordinationConfigDefaultsAndValidation(t *testing.T) {
	var nilCfg *CoordinationConfig
	if nilCfg.EffectiveMode() != CoordinationModeLocal || nilCfg.IsDistributed() {
		t.Fatalf("expected nil CoordinationConfig to default to local")
	}
	if nilCfg.EffectiveRemote() != DefaultCoordinationRemote {
		t.Fatalf("expected default remote %q, got %q", DefaultCoordinationRemote, nilCfg.EffectiveRemote())
	}
	if nilCfg.EffectiveClaimTTLSeconds() != DefaultClaimTTLSeconds {
		t.Fatalf("expected default TTL %d, got %d", DefaultClaimTTLSeconds, nilCfg.EffectiveClaimTTLSeconds())
	}
	if nilCfg.EffectiveCollisionPolicy() != CollisionPolicyAdvisory {
		t.Fatalf("expected default policy %q, got %q", CollisionPolicyAdvisory, nilCfg.EffectiveCollisionPolicy())
	}

	valid := &CoordinationConfig{
		Mode:            " DISTRIBUTED ",
		Remote:          "upstream",
		ClaimTTLSeconds: 900,
		CollisionPolicy: "BLOCK",
	}
	if !valid.IsDistributed() || valid.EffectiveRemote() != "upstream" || valid.EffectiveClaimTTLSeconds() != 900 || valid.EffectiveCollisionPolicy() != CollisionPolicyBlock {
		t.Fatalf("unexpected effective values: %+v", valid)
	}
	if err := ValidateCoordinationConfig(valid); err != nil {
		t.Fatalf("expected valid CoordinationConfig, got %v", err)
	}

	for _, bad := range []*CoordinationConfig{
		{Mode: "mesh"},
		{CollisionPolicy: "warn"},
		{ClaimTTLSeconds: 30},
	} {
		if err := ValidateCoordinationConfig(bad); err == nil {
			t.Fatalf("expected ValidateCoordinationConfig to fail for %+v", bad)
		}
	}
}

func TestLoadConfigWithCoordinationAndSchema(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "nomos.yaml")
	body := "project: demo\ndefault_branch: main\ncoordination:\n  mode: distributed\n  remote: upstream\n  claim_ttl_seconds: 1200\n  collision_policy: block\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if err := ValidateConfig(cfg); err != nil {
		t.Fatalf("ValidateConfig: %v", err)
	}
	if cfg.Coordination == nil || !cfg.Coordination.IsDistributed() || cfg.Coordination.EffectiveClaimTTLSeconds() != 1200 {
		t.Fatalf("unexpected loaded coordination config: %+v", cfg.Coordination)
	}

	raw, err := GenerateConfigJSONSchema()
	if err != nil {
		t.Fatalf("GenerateConfigJSONSchema: %v", err)
	}
	var root JSONSchemaNode
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	coord := root.Properties["coordination"]
	if coord == nil || coord.Properties["mode"] == nil || coord.Properties["claim_ttl_seconds"] == nil {
		t.Fatalf("expected coordination properties in JSON schema, got %+v", coord)
	}
}
