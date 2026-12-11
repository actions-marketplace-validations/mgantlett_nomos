package handshake

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

func TestWorkspaceHullAndPlainBannerHelpers(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte("requests>=2.0 # http\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "solver.py"), []byte("def solve_board(grid):\n    return grid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if HasWorkspaceAutomatedTests(dir) {
		t.Fatalf("expected no automated tests initially")
	}
	var b strings.Builder
	AppendPlainWorkspaceHull(&b, dir, true)
	out := b.String()
	if !strings.Contains(out, "requests") || !strings.Contains(out, "solver.py (solve_board)") || !strings.Contains(out, "Regression Suite") {
		t.Fatalf("unexpected hull output:\n%s", out)
	}

	tmpTests := filepath.Join(dir, ".tmp", "tests")
	if err := os.MkdirAll(tmpTests, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpTests, "test_solver.py"), []byte("def test_ok(): pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !HasWorkspaceAutomatedTests(dir) {
		t.Fatalf("expected .tmp/tests/test_solver.py to satisfy automated test check")
	}

	ev := &HandshakeEvent{
		StrictMode: false,
		BrownfieldTopology: &BrownfieldTopologyBrief{
			TDDMode: "strict", CoverageMode: "live",
			Languages: []string{"python"}, SourceRoots: []string{"./"},
		},
		RepoAxioms:  []string{"axiom-1"},
		NextActions: []types.ActionAffordance{{Command: "git commit -m x", Summary: "s"}, {Command: "nomos verify", Summary: "v"}},
	}
	b.Reset()
	AppendPlainBrownfieldTopology(&b, ev)
	AppendPlainTurnZeroTelemetry(&b, ev, true)
	rendered := b.String()
	if !strings.Contains(rendered, "BROWNFIELD") || strings.Contains(rendered, "git commit") || !strings.Contains(rendered, "nomos verify") {
		t.Fatalf("unexpected telemetry render:\n%s", rendered)
	}
}
