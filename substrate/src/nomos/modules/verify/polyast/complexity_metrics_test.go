package polyast

import (
	"context"
	"testing"
)

func TestDeepMetrics_GoNPathCognitiveAndWrapper(t *testing.T) {
	src := `package sample

// badgesBad has three sequential ifs -> NPath 8, MaxNesting 1, Cognitive 3.
func badgesBad(paid, inStock, express bool) []string {
	var out []string
	if paid {
		out = append(out, "paid")
	}
	if inStock {
		out = append(out, "in stock")
	}
	if express {
		out = append(out, "express")
	}
	return out
}

// ExportedAdapter is exported so it must NOT be flagged as a trivial wrapper.
func ExportedAdapter(x int) int {
	return innerWork(x)
}

func thinHelperA(x int) int { return innerWork(x) }
func thinHelperB(x int) int { return innerWork(x) }
func thinHelperC(x int) int { return innerWork(x) }
`
	eng, err := NewPolyglotASTEngine(context.Background())
	if err != nil {
		t.Fatalf("NewPolyglotASTEngine: %v", err)
	}
	rep, err := eng.ParseAndEvaluate(context.Background(), "sample.go", []byte(src))
	if err != nil {
		t.Fatalf("ParseAndEvaluate: %v", err)
	}
	byName := make(map[string]FunctionMetric, len(rep.Functions))
	for _, fn := range rep.Functions {
		byName[fn.Name] = fn
	}
	bad := byName["badgesBad"]
	if bad.NPath != 8 || bad.MaxNesting != 1 || bad.Cognitive != 3 || bad.Exits != 1 {
		t.Fatalf("unexpected badgesBad metrics: %+v", bad)
	}
	if byName["ExportedAdapter"].TrivialWrapper {
		t.Fatalf("exported adapter must not be flagged as TrivialWrapper")
	}
	for _, name := range []string{"thinHelperA", "thinHelperB", "thinHelperC"} {
		if !byName[name].TrivialWrapper {
			t.Fatalf("expected unexported forwarding helper %s to be flagged as TrivialWrapper", name)
		}
	}
	if len(rep.Files) != 1 || !rep.Files[0].WrapperBurst {
		t.Fatalf("expected WrapperBurst=true with 3 unexported wrappers, got %+v", rep.Files)
	}
}

func TestDeepMetrics_PolyglotNPathAndOptInEnforcement(t *testing.T) {
	cases := []struct {
		name string
		file string
		src  string
		fn   string
		wrap string
	}{
		{
			name: "typescript",
			file: "badges.ts",
			src:  "export function badges(o: any) {\n  const out: string[] = [];\n  if (o.a) { out.push('a'); }\n  if (o.b) { out.push('b'); }\n  if (o.c) { out.push('c'); }\n  return out;\n}\nfunction _forward(x: number) {\n  return compute(x);\n}\n",
			fn:   "badges",
			wrap: "_forward",
		},
		{
			name: "python",
			file: "badges.py",
			src:  "def badges(o):\n    out = []\n    if o.a:\n        out.append('a')\n    if o.b:\n        out.append('b')\n    if o.c:\n        out.append('c')\n    return out\n\ndef _forward(x):\n    return compute(x)\n",
			fn:   "badges",
			wrap: "_forward",
		},
		{
			name: "rust",
			file: "badges.rs",
			src:  "pub fn badges(a: bool, b: bool, c: bool) -> usize {\n    let mut n = 0;\n    if a { n += 1; }\n    if b { n += 1; }\n    if c { n += 1; }\n    return n;\n}\nfn forward(x: i32) -> i32 {\n    return compute(x);\n}\n",
			fn:   "badges",
			wrap: "forward",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			funcs, err := ExtractFunctions(DetectLanguage(tc.file), tc.file, []byte(tc.src))
			if err != nil {
				t.Fatalf("ExtractFunctions(%s): %v", tc.file, err)
			}
			byName := make(map[string]FunctionMetric, len(funcs))
			for _, fn := range funcs {
				byName[fn.Name] = fn
			}
			if byName[tc.fn].NPath < 8 || byName[tc.fn].Exits < 1 {
				t.Fatalf("%s: expected NPath>=8 and Exits>=1, got %+v", tc.name, byName[tc.fn])
			}
			if !byName[tc.wrap].TrivialWrapper {
				t.Fatalf("%s: expected %s TrivialWrapper=true, got %+v", tc.name, tc.wrap, byName[tc.wrap])
			}
			strict := DefaultEngineThresholds()
			strict.MaxNPath = 4
			rep := BuildEvaluationReport(tc.file, 20, funcs, strict)
			if rep.Passed {
				t.Fatalf("%s: expected opt-in MaxNPath=4 to fail evaluation", tc.name)
			}
		})
	}
}
