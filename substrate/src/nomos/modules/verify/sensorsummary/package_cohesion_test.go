package sensorsummary

import (
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// @verifies TC-TS-27
func TestScanPackageCohesionViolationsDetectsClonedDocstringsAndCommandSpillover(t *testing.T) {
	sources := map[string][]byte{
		"cli/root.go":              []byte("// Package cli implements Tier 1 agent adapters, software physics telemetry, and CLI command dispatch contracts.\npackage cli\nfunc Root() int { return helper() }\n"),
		"cli/helper.go":            []byte("package cli\nfunc helper() int { return 1 }\n"),
		"cli/tui/style.go":         []byte("// Package tui implements Tier 1 agent adapters, software physics telemetry, and CLI command dispatch contracts.\npackage tui\nfunc Render() string { return pad() }\n"),
		"cli/tui/pad.go":           []byte("package tui\nfunc pad() string { return \"ok\" }\n"),
		"cli/tui/cmd_task_card.go": []byte("package tui\nfunc BuildCard() string { return \"card\" }\n"),
	}
	findings := ScanPackageCohesionViolations(sources)
	if len(findings) != 2 {
		t.Fatalf("expected strictly 2 package cohesion findings (1 docstring clone + 1 spillover), got %+v", findings)
	}
}

func TestNomosSubstrateZeroPackageCohesionViolations(t *testing.T) {
	substrateDir, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	sources, sErr := vscope.MemoizedCorpusSourceMap(nil, substrateDir)
	if sErr != nil {
		t.Fatal(sErr)
	}
	findings := ScanPackageCohesionViolations(sources)
	for _, f := range findings {
		t.Logf("[%s] %s:%d -> %s", f.Kind, f.File, f.Line, f.Detail)
	}
	if len(findings) > 0 {
		t.Fatalf("expected 0 package cohesion violations in nomos substrate, found %d", len(findings))
	}
}

// @verifies TC-TS-30
func TestScanPackageCohesionViolationsRejectsDumpShardFilenames(t *testing.T) {
	sources := map[string][]byte{
		"pkg/auth/token_validator.go": []byte("package auth\nfunc Validate() bool { return true }\n"),
		"pkg/auth/auth_helpers.go":    []byte("package auth\nfunc trimTok(s string) string { return s }\n"),
		"pkg/auth/common.go":          []byte("package auth\nconst DefaultIssuer = \"nomos\"\n"),
		"pkg/auth/parse_utils.go":     []byte("package auth\nfunc parsePart() int { return 1 }\n"),
		"pkg/auth/wire_extra.go":      []byte("package auth\nfunc extraWire() int { return 2 }\n"),
	}
	findings := ScanPackageCohesionViolations(sources)
	if len(findings) != 4 {
		t.Fatalf("expected 4 dump_shard_filename findings while cohesive token_validator.go passes, got %+v", findings)
	}
	for _, f := range findings {
		if f.Kind != "dump_shard_filename" {
			t.Fatalf("expected kind dump_shard_filename, got %+v", f)
		}
	}
}

func TestScanPackageCohesionViolationsRejectsTemporalPlanScaffoldingFilenames(t *testing.T) {
	sources := map[string][]byte{
		"pkg/verify/gates_amplification_entropy.go": []byte("package verify\nfunc Check() bool { return true }\n"),
		"pkg/cockpit/handlers_wavefront.go":         []byte("package cockpit\nfunc Handle() int { return 1 }\n"),
		"pkg/state/phase_transition.go":             []byte("package state\nfunc Step() int { return 2 }\n"),
		"pkg/verify/gates_wave1b.go":                []byte("package verify\nfunc Eval() bool { return true }\n"),
		"web/src/lib/data/gates-part1.ts":           []byte("export const GATES = [];\n"),
		"pkg/deck/decisions_producers_ext.go":       []byte("package deck\nfunc Emit() int { return 3 }\n"),
		"pkg/verify/unstuffed_eval.go":              []byte("package verify\nfunc Run() int { return 4 }\n"),
	}
	findings := ScanPackageCohesionViolations(sources)
	if len(findings) != 4 {
		t.Fatalf("expected 4 temporal plan-scaffolding findings while domain names pass, got %+v", findings)
	}
}
