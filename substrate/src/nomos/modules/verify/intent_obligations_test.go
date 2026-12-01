package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/intentlint"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// @verifies TC-OBL-003
func TestVerifySpecTypeSignaturesAndGate(t *testing.T) {
	tmp := t.TempDir()
	specDir := filepath.Join(tmp, "intent", "architecture", "specs")
	subDir := filepath.Join(tmp, "substrate", "pkg", "sample")
	if err := os.MkdirAll(specDir, 0755); err != nil {
		t.Fatalf("mkdir specDir: %v", err)
	}
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("mkdir subDir: %v", err)
	}

	specBody := "# Sample Spec\n\n```go\npackage sample\ntype WidgetContract struct {\n\tID string\n\tStrict bool\n}\n```\n\n| Vector | Desc |\n| :--- | :--- |\n| `TC-WID-01` | Check |\n"
	if err := os.WriteFile(filepath.Join(specDir, "widget_spec.md"), []byte(specBody), 0644); err != nil {
		t.Fatalf("write widget_spec.md: %v", err)
	}
	driftedGo := "package sample\n// WidgetContract models a widget (@intent widget_spec.md #WidgetContract).\ntype WidgetContract struct {\n\tID string\n}\n// NewWidget creates a widget (@intent widget_spec.md #WidgetContract).\nfunc NewWidget() WidgetContract { return WidgetContract{} }\n"
	if err := os.WriteFile(filepath.Join(subDir, "widget.go"), []byte(driftedGo), 0644); err != nil {
		t.Fatalf("write widget.go: %v", err)
	}

	sigIssues := intentlint.VerifySpecTypeSignatures(tmp, subDir, nil)
	if len(sigIssues) != 1 || !strings.Contains(sigIssues[0], "missing declared field Strict") {
		t.Fatalf("expected missing field Strict drift, got: %v", sigIssues)
	}

	nomosYAML := "project: sample\ndefault_branch: main\ngovernance:\n  boundary:\n    enforce: true\n  quality_gates:\n    strict_mode: true\n    contracts:\n      contracts:\n        enabled: true\n        strict_types: true\n        verify_obligations: true\n    thresholds:\n      max_cognitive_debt_score: 45\n      max_cyclomatic_complexity: 15\n      max_file_loc: 400\n      max_func_loc: 60\n      min_comment_density_pct: 10\n      min_test_coverage_pct: 55\n"
	if err := os.WriteFile(filepath.Join(tmp, "nomos.yaml"), []byte(nomosYAML), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	gate := &IntentTraceabilityGate{}
	ctx := &vscope.VerifyContext{RepoRoot: tmp, WorktreePath: tmp}
	res, err := gate.Evaluate(ctx)
	if err != nil || res == nil || res.Passed || !strings.Contains(res.Message, "Strict") {
		t.Fatalf("expected IntentTraceabilityGate to reject struct field drift, got: %+v, err=%v", res, err)
	}

	alignedGo := "package sample\n// WidgetContract models a widget (@intent widget_spec.md #WidgetContract).\ntype WidgetContract struct {\n\tID string\n\tStrict bool\n}\n// NewWidget creates a widget (@intent widget_spec.md #WidgetContract).\nfunc NewWidget() WidgetContract { return WidgetContract{} }\n"
	if err := os.WriteFile(filepath.Join(subDir, "widget.go"), []byte(alignedGo), 0644); err != nil {
		t.Fatalf("write aligned widget.go: %v", err)
	}
	res2, err2 := gate.Evaluate(ctx)
	if err2 != nil || res2 == nil || res2.Passed || !strings.Contains(res2.Message, "TC-WID-01") {
		t.Fatalf("expected IntentTraceabilityGate to reject unbound TC-WID-01, got: %+v, err=%v", res2, err2)
	}

	testGo := "package sample\nimport \"testing\"\nfunc TestTC_WID_01(t *testing.T) {}\n"
	if err := os.WriteFile(filepath.Join(subDir, "widget_test.go"), []byte(testGo), 0644); err != nil {
		t.Fatalf("write widget_test.go: %v", err)
	}
	res3, err3 := gate.Evaluate(ctx)
	if err3 != nil || res3 == nil || !res3.Passed {
		t.Fatalf("expected IntentTraceabilityGate to pass once struct and TC-WID-01 are aligned, got: %+v, err=%v", res3, err3)
	}
}
