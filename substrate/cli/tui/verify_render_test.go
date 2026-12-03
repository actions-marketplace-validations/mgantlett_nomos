package tui

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func TestRenderVerificationSummaryAndRadar(t *testing.T) {
	RenderVerificationSummary(nil)
	RenderVerificationSummary(&verify.PipelineReport{
		Passed:      true,
		GatesPassed: 42,
		GatesTotal:  42,
		LawReports:  []*verify.LawReport{{Law: 1, Name: "Dual-Core", PassedCells: 3, TotalCells: 3, Passed: true, Domain: "Core"}},
	})
	RenderVerificationSummary(&verify.PipelineReport{
		Passed:      false,
		GatesPassed: 41,
		GatesTotal:  42,
		LawReports:  []*verify.LawReport{{Law: 2, Name: "Proof", PassedCells: 2, TotalCells: 3, Passed: false, Domain: "AST"}},
		GateResults: []*vscope.GateResult{{GateName: "TDD", ProbeID: "tdd", Passed: false, Message: "missing", Remedy: "add test"}},
	})
	RenderGateIntegrityAttestationSummary(nil)
	RenderFastFileRadar(nil)
	RenderFastFileRadar(&sensorsummary.FastFileRadarResult{
		File:     "foo.go",
		Breaches: []string{"LOC 410/400"},
		Warnings: []string{"LOC 330/400"},
	})
}

func TestRenderImpactMap(t *testing.T) {
	var emptyBuf bytes.Buffer
	RenderImpactMap(&emptyBuf, &impact.WorkspaceImpactReport{})
	if !strings.Contains(emptyBuf.String(), "No modified source files") {
		t.Fatalf("expected empty impact message, got: %s", emptyBuf.String())
	}

	var fullBuf bytes.Buffer
	RenderImpactMap(&fullBuf, &impact.WorkspaceImpactReport{
		ImpactedPackages: []string{"substrate/cli"},
		IndirectBoundaries: []impact.IndirectBoundarySignal{
			{Category: "CLI", File: "cmd_verify.go", Summary: "cobra command", Symbols: []string{"NewVerifyCmd"}},
		},
	})
	if !strings.Contains(fullBuf.String(), "substrate/cli") || !strings.Contains(fullBuf.String(), "NewVerifyCmd") {
		t.Fatalf("expected impact details in output, got: %s", fullBuf.String())
	}
}

// @verifies TC-I18N-04
func TestRenderVerificationSummary_PolishLocale(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEN) })
	i18n.SetLocale(i18n.LocalePL)

	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	RenderVerificationSummary(&verify.PipelineReport{
		Passed:      true,
		GatesPassed: 42,
		GatesTotal:  42,
		LawReports:  []*verify.LawReport{{Law: 1, Name: "Dual-Core", PassedCells: 3, TotalCells: 3, Passed: true, Domain: "Core"}},
	})
	_ = w.Close()
	os.Stdout = origStdout

	var out bytes.Buffer
	_, _ = out.ReadFrom(r)
	_ = r.Close()
	if !strings.Contains(out.String(), "bramek zaliczonych") || !strings.Contains(out.String(), "Definicja Ukończenia") {
		t.Fatalf("expected Polish verify summary, got:\n%s", out.String())
	}
}
