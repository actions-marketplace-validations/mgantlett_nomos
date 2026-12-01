package sensorsummary

import (
	"strings"
	"testing"
)

// @verifies TC-AGT-13
func TestScanAssertionWeakening_GoAndPolyglot(t *testing.T) {
	baseGo := []byte(`package demo
import "testing"
func TestAlpha(t *testing.T) {
	if 1 != 2 { t.Fatalf("bad") }
	if 2 != 3 { t.Errorf("worse") }
}
func TestBeta(t *testing.T) {
	if true { t.Fatal("fail") }
}
`)

	cases := []struct {
		name     string
		relPath  string
		base     []byte
		cur      []byte
		wantPart string
	}{
		{
			name:    "go_assertion_stripped",
			relPath: "pkg/demo/demo_test.go",
			base:    baseGo,
			cur: []byte(`package demo
import "testing"
func TestAlpha(t *testing.T) {
	_ = 1
}
func TestBeta(t *testing.T) {
	if true { t.Fatal("fail") }
}
`),
			wantPart: "assertion_stripped",
		},
		{
			name:    "go_fatal_to_log_downgrade",
			relPath: "pkg/demo/demo_test.go",
			base:    baseGo,
			cur: []byte(`package demo
import "testing"
func TestAlpha(t *testing.T) {
	if 1 != 2 { t.Logf("ignored") }
	if 2 != 3 { t.Errorf("worse") }
}
func TestBeta(t *testing.T) {
	if true { t.Fatal("fail") }
}
`),
			wantPart: "fatal_to_log_downgrade",
		},
		{
			name:    "go_assertion_erosion",
			relPath: "pkg/demo/demo_test.go",
			base:    baseGo,
			cur: []byte(`package demo
import "testing"
func TestAlpha(t *testing.T) {
	if 1 != 2 { t.Fatalf("bad") }
}
func TestBeta(t *testing.T) {
	if true { t.Fatal("fail") }
}
`),
			wantPart: "assertion_erosion",
		},
		{
			name:    "go_test_case_deleted",
			relPath: "pkg/demo/demo_test.go",
			base:    baseGo,
			cur: []byte(`package demo
import "testing"
func TestAlpha(t *testing.T) {
	if 1 != 2 { t.Fatalf("bad") }
	if 2 != 3 { t.Errorf("worse") }
}
`),
			wantPart: "test_case_deleted",
		},
		{
			name:    "go_helper_refactor_allowed",
			relPath: "pkg/demo/demo_test.go",
			base:    baseGo,
			cur: []byte(`package demo
import "testing"
func TestAlpha(t *testing.T) {
	assertAlphaCase(t)
}
func TestBeta(t *testing.T) {
	if true { t.Fatal("fail") }
}
`),
			wantPart: "",
		},
		{
			name:     "net_new_test_file_allowed",
			relPath:  "pkg/demo/new_test.go",
			base:     nil,
			cur:      baseGo,
			wantPart: "",
		},
		{
			name:     "ts_assertion_stripped",
			relPath:  "src/app.test.ts",
			base:     []byte("it('ok', () => { expect(1).toBe(1); });\n"),
			cur:      []byte("it('ok', () => { const x = 1; });\n"),
			wantPart: "assertion_stripped",
		},
		{
			name:     "py_case_deleted",
			relPath:  "tests/test_app.py",
			base:     []byte("def test_one():\n    assert 1 == 1\ndef test_two():\n    assert 2 == 2\n"),
			cur:      []byte("def test_one():\n    assert 1 == 1\n"),
			wantPart: "test_case_deleted",
		},
		{
			name:     "non_test_file_ignored",
			relPath:  "pkg/demo/demo.go",
			base:     baseGo,
			cur:      []byte("package demo\n"),
			wantPart: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ScanAssertionWeakening(tc.relPath, tc.base, tc.cur)
			joined := strings.Join(got, "; ")
			if tc.wantPart == "" && len(got) > 0 {
				t.Fatalf("expected clean result, got %v", got)
			}
			if tc.wantPart != "" && !strings.Contains(joined, tc.wantPart) {
				t.Fatalf("expected violation containing %q, got %v", tc.wantPart, got)
			}
		})
	}
}
