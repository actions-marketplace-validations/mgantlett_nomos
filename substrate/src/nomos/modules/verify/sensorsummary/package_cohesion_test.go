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
