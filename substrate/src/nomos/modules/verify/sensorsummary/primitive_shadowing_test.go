package sensorsummary

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// @verifies TC-TS-26
func TestScanCorePrimitiveShadowingFlagsNonCoreShellLoopAndAllowsCoreAndCommentScanners(t *testing.T) {
	sources := map[string][]byte{
		"cli/hookcmd/shadow_shell.go": []byte(`package hookcmd
func splitCmd(s string) []string {
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\\' && !inSingle { i++; continue }
		if ch == '\'' && !inDouble { inSingle = !inSingle }
		if ch == '"' && !inSingle { inDouble = !inDouble }
		if !inSingle && !inDouble && (ch == ';' || ch == '|') { return nil }
	}
	return nil
}
`),
		"src/nomos/core/capbac/shell_lex.go": []byte(`package capbac
func Split(s string) []string {
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' || s[i] == '"' || s[i] == '\\' || s[i] == ';' { return nil }
	}
	return nil
}
`),
		"src/nomos/modules/verify/comment_strip.go": []byte(`package verify
func strip(s string) string {
	const open = "/*"
	const close = "*/"
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' || s[i] == '"' || s[i] == '\\' || s[i] == ';' { return open + close }
	}
	return s
}
`),
	}
	findings := ScanCorePrimitiveShadowing(sources)
	if len(findings) != 1 || findings[0].File != "cli/hookcmd/shadow_shell.go" {
		t.Fatalf("expected strictly cli/hookcmd/shadow_shell.go to be flagged, got %+v", findings)
	}
}

func TestNomosSubstrateZeroCorePrimitiveShadowing(t *testing.T) {
	substrateDir, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	sources, sErr := vscope.MemoizedCorpusSourceMap(nil, substrateDir)
	if sErr != nil {
		t.Fatal(sErr)
	}
	findings := ScanCorePrimitiveShadowing(sources)
	for _, f := range findings {
		t.Logf("Shadowed core/capbac shell primitive: %s:%d (%s)", f.File, f.Line, f.Symbol)
	}
	if len(findings) > 0 {
		t.Fatalf("expected 0 shadowed core/capbac shell lexers in nomos substrate, found %d", len(findings))
	}
	for rel, raw := range sources {
		if hits := ScanInlineScriptGolf(rel, raw); len(hits) > 0 {
			t.Fatalf("expected 0 inline script golf violations in nomos substrate (%s), got %v", rel, hits)
		}
	}
}

// @verifies TC-TS-31
func TestScanInlineScriptGolfRejectsSemicolonGolfAndAllowsReadableScripts(t *testing.T) {
	golfed := "package runner\nconst pyGolf = `\nimport os, sys\ndef run(root):\n" +
		"    a = 1; b = 2\n" +
		"    if a > 0: x = 10; y = 20\n" +
		"    z = x + y; sys.exit(0)\n" +
		"    # note; ignored comment\n" +
		"    msg = \"hello; world\"\n" +
		strings.Repeat("    step()\n", 15) + "`\n"
	hits := ScanInlineScriptGolf("pkg/runner/inline.go", []byte(golfed))
	if len(hits) != 1 || !strings.Contains(hits[0], "inline_script_semicolon_golf") {
		t.Fatalf("expected 1 inline_script_semicolon_golf violation, got %v", hits)
	}

	clean := "package runner\nconst pyClean = `\nimport os\nimport sys\ndef run(root):\n" +
		"    msg = \"semi; inside string\"\n" +
		"    # comment with; semicolon\n" +
		strings.Repeat("    step = 1\n", 18) + "    sys.exit(0)\n`\n"
	if cleanHits := ScanInlineScriptGolf("pkg/runner/clean.go", []byte(clean)); len(cleanHits) != 0 {
		t.Fatalf("expected readable multi-line inline script to pass with 0 hits, got %v", cleanHits)
	}
}
