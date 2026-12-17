package astdebt

import (
	"strings"
	"testing"
)

// @verifies TC-TS-35
func TestScanHorizontalPacking_RulesAndIdiomaticExemptions(t *testing.T) {
	tests := []struct {
		name      string
		relPath   string
		src       string
		wantKinds []string
	}{
		{
			name:    "go flags all five packing rules",
			relPath: "pkg/demo/packed.go",
			src: `package demo

type packedStruct struct{ a, b int }

func wideSignatureWithLongParameters(firstParam string, secondParam string, thirdParam string, fourthParam string) string {
	return firstParam + secondParam + thirdParam + fourthParam
}

func oneLineBody(x int) int { if x > 0 { return x }; return 0 }

type item struct {
	Alpha string
	Beta  string
	Gamma string
}

func makeItem() item {
	a := 1; b := 2
	_ = a + b
	return item{Alpha: "alpha-value-long", Beta: "beta-value-long", Gamma: "gamma-value-long"}
}
`,
			wantKinds: []string{
				"single_line_type_fields",
				"wide_param_signature",
				"packed_one_line_func_body",
				"multi_stmt_line",
				"wide_single_line_literal",
			},
		},
		{
			name:    "go idiomatic one-liners and vertical code pass",
			relPath: "pkg/demo/clean.go",
			src: `package demo

type empty struct{}
type wrap struct{ val string }

type Gate struct{}

func (g *Gate) Name() string { return "Clean Gate" }

func run(items []int) int {
	total := 0
	for i := 0; i < len(items); i++ {
		if v := items[i]; v > 0 {
			total += v
		}
	}
	return total
}
`,
		},
		{
			name:    "go test files are exempt for table-driven test rows",
			relPath: "pkg/demo/clean_test.go",
			src: `package demo

type row struct{ a, b int }

func testHelper() row {
	return row{a: 1111111111111111, b: 2222222222222222}
}
`,
		},
		{
			name:    "typescript flags packed interface, wide sig, wide literal, and multi-stmt",
			relPath: "src/lib/packed.ts",
			src: `export interface Row { id: string; label: string; active: boolean }
export function buildRow(firstArg: string, secondArg: string, thirdArg: string, fourthArg: string, fifthArg: string): Row {
	const x = 1; const y = 2;
	return { id: firstArg + secondArg, label: thirdArg + fourthArg, active: Boolean(fifthArg + x + y) };
}
`,
			wantKinds: []string{
				"single_line_type_fields",
				"wide_param_signature",
				"multi_stmt_line",
				"wide_single_line_literal",
			},
		},
		{
			name:    "typescript destructuring, imports, and for loop pass",
			relPath: "src/lib/clean.ts",
			src: `import { alpha, beta, gamma, delta } from './types';

export function pick(opts: Record<string, string>): string {
	const { first, second, third, fourth } = opts;
	let out = first + second + third + fourth;
	for (let i = 0; i < 3; i++) {
		out += alpha + beta + gamma + delta;
	}
	return out;
}
`,
		},
		{
			name:    "python flags multi-statement semicolon line",
			relPath: "src/worker.py",
			src: `def run(x):
    a = x + 1; b = x + 2
    return a + b
`,
			wantKinds: []string{"multi_stmt_line"},
		},
		{
			name:    "css flags single-line multi-property rule and exempts keyframes stops",
			relPath: "src/styles/panel.css",
			src: `.card { display: flex; gap: 8px; }
@keyframes pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.4; transform: scale(0.9); }
}
.clean {
  display: grid;
  gap: 8px;
}
`,
			wantKinds: []string{"single_line_multi_prop_css"},
		},
		{
			name:    "svelte scans both script and style blocks",
			relPath: "src/lib/Widget.svelte",
			src: `<script lang="ts">
const a = 1; const b = 2;
</script>
<div>{a + b}</div>
<style>
.box { color: red; padding: 4px; }
</style>
`,
			wantKinds: []string{"multi_stmt_line", "single_line_multi_prop_css"},
		},
		{
			name:    "go flags squished top-level declarations without blank separator",
			relPath: "pkg/squished.go",
			src: `package demo

func Alpha(x int) int {
	return x + 1
}
func Beta(x int) int {
	return x + 2
}
`,
			wantKinds: []string{"squished_top_level_decl"},
		},
		{
			name:    "go flags gofmt drift on files with at least 15 lines",
			relPath: "pkg/unformatted.go",
			src: `package demo

func Compute(a int, b int) int {
	x:=a+b
	if x > 10 {
		return x * 2
	}
	return x
}

func Helper(v int) int {
	y := v + 1
	if y < 0 {
		return 0
	}
	return y
}
`,
			wantKinds: []string{"gofmt_drift"},
		},
		{
			name:    "goformatted multi-function file passes with zero findings",
			relPath: "pkg/clean_fmt.go",
			src: `package demo

func Compute(a int, b int) int {
	x := a + b
	if x > 10 {
		return x * 2
	}
	return x
}

func Helper(v int) int {
	y := v + 1
	if y < 0 {
		return 0
	}
	return y
}
`,
			wantKinds: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings := ScanHorizontalPackingFindings(tc.relPath, []byte(tc.src))
			if len(tc.wantKinds) == 0 {
				if len(findings) != 0 {
					t.Fatalf("expected 0 findings, got %+v", findings)
				}
				return
			}
			gotKinds := make(map[string]bool, len(findings))
			for _, f := range findings {
				gotKinds[f.Kind] = true
				if !strings.Contains(f.Message, f.Kind) {
					t.Fatalf("expected message %q to contain kind %q", f.Message, f.Kind)
				}
			}
			for _, want := range tc.wantKinds {
				if !gotKinds[want] {
					t.Fatalf("missing expected kind %q in findings: %+v", want, findings)
				}
			}
		})
	}
}
