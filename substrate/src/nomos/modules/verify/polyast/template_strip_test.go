// @intent polyglot_ast_gate_spec.md #PolyglotASTEngine
// @verifies TC-TS-32
package polyast

import (
	"context"
	"strings"
	"testing"
)

func TestResolveAndStripEmbeddedTemplatePlaceholders(t *testing.T) {
	lang, ext, ok := ResolveEmbeddedTemplateLanguage("substrate/cli/templates/hooks/nomos.ts.tmpl")
	if !ok || lang != "typescript" || ext != ".ts" {
		t.Fatalf("expected typescript/.ts template resolution, got lang=%q ext=%q ok=%v", lang, ext, ok)
	}

	raw := "/** Helper fn */\nexport function runHook(name: string): number {\n  const step = {{ .Step }};\n  if (step > 0) {\n    return step;\n  }\n  return 0;\n}\n"
	stripped := StripGoTemplatePlaceholders([]byte(raw), ".ts")
	if strings.Count(string(stripped), "\n") != strings.Count(raw, "\n") {
		t.Fatalf("expected line count preservation across placeholder stripping")
	}

	eng, err := NewPolyglotASTEngine(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rep, err := eng.ParseAndEvaluate(context.Background(), "hooks/nomos.ts.tmpl", []byte(raw))
	if err != nil {
		t.Fatalf("expected clean .ts.tmpl to evaluate, got: %v", err)
	}
	if rep.Total != 1 || rep.Files[0].LOC != 9 {
		t.Fatalf("expected 1 TS function and 9 preserved LOC, got total=%d loc=%d", rep.Total, rep.Files[0].LOC)
	}

	oversized := strings.Repeat("const x = 1;\n", 405)
	overRep, err := eng.ParseAndEvaluate(context.Background(), "hooks/big.ts.tmpl", []byte(oversized))
	if err != nil {
		t.Fatalf("unexpected parse error on oversized template: %v", err)
	}
	if overRep.Passed {
		t.Fatal("expected >400 LOC .ts.tmpl template to fail EngineThresholds MaxFileLOC check")
	}
}
