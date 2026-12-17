package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyScopeAndTDDModeHelpers(t *testing.T) {
	var nilQG *QualityGatesConfig
	if got := nilQG.EffectiveVerifyScope(); got != VerifyScopeDiff {
		t.Fatalf("expected nil QualityGatesConfig verify_scope=%s, got %s", VerifyScopeDiff, got)
	}
	if got := nilQG.EffectiveTDDMode(); got != TDDModeStrict {
		t.Fatalf("expected nil QualityGatesConfig tdd_mode=%s, got %s", TDDModeStrict, got)
	}
	if got := nilQG.EffectiveCoverageMode(); got != CoverageModeLive {
		t.Fatalf("expected nil QualityGatesConfig coverage_mode=%s, got %s", CoverageModeLive, got)
	}

	qg := &QualityGatesConfig{StrictMode: false, VerifyScope: " repo "}
	if got := qg.EffectiveVerifyScope(); got != VerifyScopeRepo {
		t.Fatalf("expected normalized verify_scope=repo, got %s", got)
	}
	if got := qg.EffectiveTDDMode(); got != TDDModeRatchet {
		t.Fatalf("expected brownfield default tdd_mode=ratchet, got %s", got)
	}

	cases := []struct {
		scope string
		rank  int
		valid bool
	}{
		{"", -1, true},
		{"diff", 1, true},
		{"REPO", 2, true},
		{"bogus", -1, false},
	}
	for _, tc := range cases {
		r, ok := VerifyScopeRank(tc.scope)
		if r != tc.rank || ok != tc.valid {
			t.Errorf("VerifyScopeRank(%q) = (%d, %v), want (%d, %v)", tc.scope, r, ok, tc.rank, tc.valid)
		}
	}

	cfg := DefaultNomosConfig()
	cfg.Governance.QualityGates.VerifyScope = "invalid"
	if err := ValidateConfig(cfg); err == nil {
		t.Fatalf("expected ValidateConfig to reject invalid verify_scope")
	}
	cfg.Governance.QualityGates.VerifyScope = VerifyScopeRepo
	cfg.Governance.QualityGates.TDDExclude = []string{"**/*.svelte"}
	if err := ValidateConfig(cfg); err != nil {
		t.Fatalf("expected valid VerifyScope and TDDExclude to pass ValidateConfig: %v", err)
	}

	var nilBoundary *BoundaryConfig
	if got := nilBoundary.EffectiveCredentialReadMode(); got != CredentialReadModeHostDeny {
		t.Fatalf("expected nil BoundaryConfig credential_read_mode=%s, got %s", CredentialReadModeHostDeny, got)
	}
	cfg.Governance.Boundary.CredentialReadMode = " STRICT "
	if got := cfg.Governance.Boundary.EffectiveCredentialReadMode(); got != CredentialReadModeStrict {
		t.Fatalf("expected normalized credential_read_mode=strict, got %s", got)
	}
	if err := ValidateConfig(cfg); err != nil {
		t.Fatalf("expected strict credential_read_mode to pass ValidateConfig: %v", err)
	}
	cfg.Governance.Boundary.CredentialReadMode = "invalid_mode"
	if err := ValidateConfig(cfg); err == nil {
		t.Fatalf("expected ValidateConfig to reject invalid credential_read_mode")
	}
	cfg.Governance.Boundary.CredentialReadMode = ""

	if got := nilBoundary.EffectiveIsolationMode(); got != IsolationModeWorktree {
		t.Fatalf("expected nil BoundaryConfig isolation_mode=%s, got %s", IsolationModeWorktree, got)
	}
	cfg.Governance.Boundary.IsolationMode = " BRANCH "
	if got := cfg.Governance.Boundary.EffectiveIsolationMode(); got != IsolationModeBranch {
		t.Fatalf("expected normalized isolation_mode=branch, got %s", got)
	}
	if err := ValidateConfig(cfg); err != nil {
		t.Fatalf("expected branch isolation_mode to pass ValidateConfig: %v", err)
	}
	cfg.Governance.Boundary.IsolationMode = "invalid_isolation"
	if err := ValidateConfig(cfg); err == nil {
		t.Fatalf("expected ValidateConfig to reject invalid isolation_mode")
	}
}

func TestContractSurfaceEnableOverrides_OmittedVsExplicit(t *testing.T) {
	dir := t.TempDir()
	load := func(name, content string) *EcosystemConfig {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		cfg, err := LoadConfig(p)
		if err != nil {
			t.Fatalf("LoadConfig(%s): %v", name, err)
		}
		return cfg
	}

	omitted := load("omitted.yaml", "project: auto\ndefault_branch: main\ngovernance:\n  quality_gates:\n    contracts:\n      infra:\n        fail_on_orphan_env: true\n")
	cb := omitted.Governance.QualityGates.GetContractsBoundary()
	if cb.Infra.IsExplicitlyDisabled() || cb.Membrane.IsExplicitlyDisabled() {
		t.Fatalf("expected omitted enabled keys to stay auto-armable, got infra=%+v membrane=%+v", cb.Infra, cb.Membrane)
	}

	disabled := load("disabled.yaml", "project: optout\ndefault_branch: main\ngovernance:\n  quality_gates:\n    contracts:\n      infra:\n        enabled: false\n      membrane:\n        enabled: false\n")
	dcb := disabled.Governance.QualityGates.GetContractsBoundary()
	if !dcb.Infra.IsExplicitlyDisabled() || !dcb.Membrane.IsExplicitlyDisabled() {
		t.Fatalf("expected explicit enabled:false to mark IsExplicitlyDisabled, got infra=%+v membrane=%+v", dcb.Infra, dcb.Membrane)
	}

	enabled := load("enabled.yaml", "project: on\ndefault_branch: main\ngovernance:\n  quality_gates:\n    contracts:\n      infra:\n        enabled: true\n      membrane:\n        enabled: true\n")
	ecb := enabled.Governance.QualityGates.GetContractsBoundary()
	if !ecb.Infra.Enabled || ecb.Infra.IsExplicitlyDisabled() || ecb.Membrane == nil || !ecb.Membrane.Enabled || ecb.Membrane.IsExplicitlyDisabled() {
		t.Fatalf("expected explicit enabled:true to stay active, got infra=%+v membrane=%+v", ecb.Infra, ecb.Membrane)
	}
}

func TestBoundaryAgentIngressModeValidation(t *testing.T) {
	var b BoundaryConfig
	if got := b.EffectiveControlPlaneLock(false); got != ControlPlaneLockAsk {
		t.Fatalf("expected non-strict default ask, got %q", got)
	}
	if got := b.EffectiveControlPlaneLock(true); got != ControlPlaneLockDeny {
		t.Fatalf("expected strict default deny, got %q", got)
	}
	if got := b.EffectiveGitIngressMode(); got != GitIngressModeWarn {
		t.Fatalf("expected default git_ingress_mode warn, got %q", got)
	}
	validPin := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := ValidatePinnedAgentConfigs(map[string]string{".vscode/tasks.json": validPin}); err != nil {
		t.Fatalf("expected valid pin map to pass: %v", err)
	}
	if err := ValidatePinnedAgentConfigs(map[string]string{"../escape.json": validPin}); err == nil {
		t.Fatal("expected traversal pin key to fail")
	}
	if err := ValidatePinnedAgentConfigs(map[string]string{".vscode/tasks.json": "not-sha256"}); err == nil {
		t.Fatal("expected non-hex pin digest to fail")
	}
	cfg := DefaultNomosConfig()
	cfg.Governance.Boundary.ControlPlaneLock = "invalid"
	if err := ValidateConfig(cfg); err == nil {
		t.Fatal("expected invalid control_plane_lock to fail ValidateConfig")
	}
	cfg.Governance.Boundary.ControlPlaneLock = ControlPlaneLockDeny
	cfg.Governance.Boundary.GitIngressMode = "invalid"
	if err := ValidateConfig(cfg); err == nil {
		t.Fatal("expected invalid git_ingress_mode to fail ValidateConfig")
	}
}
