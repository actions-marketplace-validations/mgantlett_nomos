package customgate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// @verifies TC-CST-01
func TestApplyProbeSeveritiesAndStrictAndWorktreeIntegrity(t *testing.T) {
	tmp := t.TempDir()
	yamlText := "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    strict_mode: false\n    probe_severities:\n      loop_amplification: warn\n"
	if err := os.WriteFile(filepath.Join(tmp, "nomos.yaml"), []byte(yamlText), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	ctx := &vscope.VerifyContext{RepoRoot: tmp, WorktreePath: tmp}
	results := []*vscope.GateResult{
		{GateName: "Loop", ProbeID: "loop_amplification", Passed: false, Message: "nested loop"},
		{GateName: "Secret", ProbeID: "secret", Passed: false, Message: "leaked key"},
	}
	ApplyProbeSeverities(ctx, results)
	if !results[0].Passed || !results[0].DebtFlagged || !strings.HasPrefix(results[0].Message, advisoryWarnPrefix) {
		t.Fatalf("expected tunable probe downgraded to advisory warn, got %+v", results[0])
	}
	if results[1].Passed {
		t.Fatalf("expected constitutional secret probe to remain failed")
	}

	strictCfg := config.DefaultNomosConfig()
	strictCfg.Governance.QualityGates.StrictMode = true
	strictCfg.Governance.QualityGates.ProbeSeverities = map[string]string{"loop_amplification": "warn"}
	if msg := CheckStrictCustomPolicy(strictCfg); msg == "" {
		t.Fatalf("expected strict_mode=true to reject warn probe severity")
	}

	trunkCfg := config.DefaultNomosConfig()
	trunkCfg.Governance.QualityGates.CustomGates = []config.CustomGateConfig{{ID: "openapi", Command: "echo ok"}}
	wtCfg := config.DefaultNomosConfig()
	if msg := CheckWorktreeCustomPolicyDowngrade(trunkCfg, wtCfg); msg == "" {
		t.Fatalf("expected worktree pruning custom_gates to fail integrity check")
	}
}

func TestMergeThresholdOverrides(t *testing.T) {
	cfg := config.DefaultNomosConfig()
	cfg.Governance.QualityGates.StrictMode = false
	cfg.Governance.QualityGates.ThresholdOverrides = []config.ThresholdOverrideRule{
		{Name: "legacy", Paths: []string{"legacy/**"}, MaxFileLOC: 700, MaxFuncLOC: 90},
	}
	base := astdebt.DefaultThresholds()
	got := MergeThresholdOverrides(base, cfg, "legacy/old.go")
	if got.MaxFileLOC != 700 || got.MaxFuncLOC != 90 {
		t.Fatalf("expected legacy thresholds merged, got %+v", got)
	}
	untouched := MergeThresholdOverrides(base, cfg, "core/new.go")
	if untouched.MaxFileLOC != base.MaxFileLOC {
		t.Fatalf("expected unmatched path to preserve base thresholds")
	}
}
