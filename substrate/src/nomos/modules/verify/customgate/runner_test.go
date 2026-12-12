package customgate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// @verifies TC-CST-01
func TestEvaluateCustomGatesJSONAndAdvisoryModes(t *testing.T) {
	tmp := t.TempDir()
	yamlText := `project: demo
default_branch: main
governance:
  quality_gates:
    strict_mode: false
    verify_scope: repo
    custom_gates:
      - id: json-pass
        name: JSON Pass Gate
        command: 'printf "{\"passed\":true,\"message\":\"proto=%s\"}" "$NOMOS_PLUGIN_PROTOCOL"'
      - id: warn-fail
        command: 'echo "schema drift" >&2; exit 1'
        severity: warn
        remedy: 'run make schema'
      - id: hard-fail
        command: 'printf "{\"passed\":false,\"message\":\"broken api\",\"remedy\":\"fix openapi\"}"'
`
	if err := os.WriteFile(filepath.Join(tmp, "nomos.yaml"), []byte(yamlText), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	ctx := &vscope.VerifyContext{RepoRoot: tmp, WorktreePath: tmp, AllFiles: true}
	results, err := EvaluateCustomGates(ctx)
	if err != nil {
		t.Fatalf("EvaluateCustomGates error: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 custom gate results, got %d", len(results))
	}
	if !results[0].Passed || results[0].ProbeID != "custom:json-pass" || !strings.Contains(results[0].Message, "proto=1") {
		t.Fatalf("expected json-pass with NOMOS_PLUGIN_PROTOCOL=1, got %+v", results[0])
	}
	if !results[1].Passed || !results[1].DebtFlagged || !strings.HasPrefix(results[1].Message, advisoryWarnPrefix) {
		t.Fatalf("expected warn-fail to become advisory pass, got %+v", results[1])
	}
	if results[2].Passed || results[2].Remedy != "fix openapi" {
		t.Fatalf("expected hard-fail to reject with JSON remedy, got %+v", results[2])
	}
}
