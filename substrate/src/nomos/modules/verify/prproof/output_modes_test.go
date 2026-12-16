package prproof

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func TestWriteJSONOrTextAndSarif(t *testing.T) {
	var jsonBuf bytes.Buffer
	if err := WriteJSONOrText(&jsonBuf, true, map[string]string{"status": "ok"}, nil); err != nil {
		t.Fatalf("unexpected JSON error: %v", err)
	}
	if !strings.Contains(jsonBuf.String(), `"status": "ok"`) {
		t.Fatalf("unexpected JSON output: %s", jsonBuf.String())
	}

	var textBuf bytes.Buffer
	if err := WriteJSONOrText(&textBuf, false, nil, func() string { return "rendered-text" }); err != nil {
		t.Fatalf("unexpected text error: %v", err)
	}
	if textBuf.String() != "rendered-text" {
		t.Fatalf("unexpected text output: %s", textBuf.String())
	}

	var sarifBuf bytes.Buffer
	rep := &verify.PipelineReport{Passed: true, GatesPassed: 1, GatesTotal: 1}
	if err := WriteVerifySarif(&sarifBuf, rep, "v0.0.0-test"); err != nil {
		t.Fatalf("unexpected SARIF error: %v", err)
	}
	if !strings.Contains(sarifBuf.String(), "2.1.0") {
		t.Fatalf("expected SARIF 2.1.0 output, got: %s", sarifBuf.String())
	}
}

func TestClassifyVerifyShieldCategory(t *testing.T) {
	if got := mem.ClassifyGateShieldCategory("TDD Test Pair Invariant"); got != mem.ShieldCategoryAntiCheat {
		t.Fatalf("expected anti-cheat, got %s", got)
	}
	if got := mem.ClassifyGateShieldCategory("Secret Airlock Invariant"); got != mem.ShieldCategorySecurityAirlock {
		t.Fatalf("expected security airlock, got %s", got)
	}
	if got := mem.ClassifyGateShieldCategory("Cognitive Debt Budget"); got != mem.ShieldCategoryStructuralRatchet {
		t.Fatalf("expected structural ratchet, got %s", got)
	}
	homeDir := t.TempDir()
	t.Setenv("NOMOS_HOME", homeDir)
	t.Setenv("NOMOS_MNEME_DB_PATH", filepath.Join(homeDir, "mneme.db"))

	RecordFailedReportShieldEvents("", "", nil)
	repoDir := t.TempDir()
	RecordFailedReportShieldEvents(repoDir, "feature/SUB-1", &verify.PipelineReport{
		GateResults: []*vscope.GateResult{
			{GateName: "Secret Airlock", Passed: false, Message: "leak"},
			{GateName: "TDD Test Pair Invariant", Passed: false, Message: "missing test"},
			{GateName: "Go Toolchain Gate", Passed: true, Message: "ok"},
		},
	})
	sum, err := mem.QueryShieldSummary(repoDir)
	if err != nil {
		t.Fatalf("QueryShieldSummary: %v", err)
	}
	if sum.ShortcutsBlocked != 2 {
		t.Fatalf("expected 2 batched shield catches, got %+v", sum)
	}
}
