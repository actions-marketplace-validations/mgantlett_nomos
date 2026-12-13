// @intent task_lifecycle_cli_spec.md
package empiricallab

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// @verifies TC-LAB-RUNBOOK-01
func TestExtractAndVerifyExecutableRunbook(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "docs"), 0o755); err != nil {
		t.Fatalf("mkdir docs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "docs", "ref.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("write ref.txt: %v", err)
	}
	md := "# Ops\nRef `docs/ref.txt`.\n```sh\necho ignored\n```\n```sh runnable\necho passed\n```\n"
	if err := os.WriteFile(filepath.Join(tmp, "docs", "ops.md"), []byte(md), 0o644); err != nil {
		t.Fatalf("write ops.md: %v", err)
	}

	blocks := ExtractRunnableBlocks(md)
	if len(blocks) != 1 || blocks[0].Command != "echo passed" {
		t.Fatalf("expected 1 runnable block, got %+v", blocks)
	}

	rep, err := VerifyExecutableRunbook(context.Background(), tmp, "docs/ops.md", nil)
	if err != nil {
		t.Fatalf("verify runbook: %v", err)
	}
	if !rep.Passed || rep.BlocksPassed != 1 || !strings.HasPrefix(rep.ReceiptDigest, "sha256:") {
		t.Fatalf("unexpected runbook report: %+v", rep)
	}
}

// @verifies TC-LAB-RUNBOOK-01
func TestCheckRunbookDriftAndFailure(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "docs"), 0o755); err != nil {
		t.Fatalf("mkdir docs: %v", err)
	}
	badMD := "Broken `docs/absent.txt`.\n```bash verify\nexit 1\n```\n"
	if err := os.WriteFile(filepath.Join(tmp, "docs", "bad.md"), []byte(badMD), 0o644); err != nil {
		t.Fatalf("write bad.md: %v", err)
	}
	rep, err := VerifyExecutableRunbook(context.Background(), tmp, "docs/bad.md", nil)
	if err != nil {
		t.Fatalf("verify bad runbook: %v", err)
	}
	if rep.Passed || rep.BlocksPassed != 0 || len(rep.DriftFindings) != 1 {
		t.Fatalf("expected fail-closed report with 1 drift finding, got %+v", rep)
	}
	if _, escErr := VerifyExecutableRunbook(context.Background(), tmp, "../escape.md", nil); escErr == nil {
		t.Fatal("expected path escape error")
	}
}

// @verifies TC-LAB-AUTOTUNE-01
func TestEvaluateAutotuneRatchetAcceptAndReject(t *testing.T) {
	base := AutotuneSample{Label: "base", LatencyMs: 400, AllocBytes: 10000, CostUSD: 0.02, VerifyPassed: true}
	better := AutotuneSample{Label: "fast", LatencyMs: 320, AllocBytes: 9800, CostUSD: 0.02, VerifyPassed: true}
	tol := DefaultAutotuneTolerance()

	rep, err := EvaluateAutotuneRatchet("bench-ast", "INT-2639", base, better, tol)
	if err != nil {
		t.Fatalf("evaluate autotune: %v", err)
	}
	if !rep.Accepted || !rep.ParetoImproved || !strings.HasPrefix(rep.ScorecardDigest, "sha256:") {
		t.Fatalf("expected accepted Pareto gain, got %+v", rep)
	}

	regressed := AutotuneSample{Label: "slow", LatencyMs: 500, AllocBytes: 10000, CostUSD: 0.02, VerifyPassed: false, PPABreaches: 1}
	badRep, err := EvaluateAutotuneRatchet("bench-ast", "INT-2639", base, regressed, tol)
	if err != nil {
		t.Fatalf("evaluate regressed autotune: %v", err)
	}
	if badRep.Accepted || len(badRep.Violations) < 3 {
		t.Fatalf("expected fail-closed rejection with violations, got %+v", badRep)
	}
}
