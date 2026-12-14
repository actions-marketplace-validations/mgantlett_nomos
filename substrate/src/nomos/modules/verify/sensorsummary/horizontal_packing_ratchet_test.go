package sensorsummary

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func TestEvaluateNetNewHorizontalPackingFile_DiffRatchetAndFastRadar(t *testing.T) {
	repoDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		if out, err := workspace.RunSafeGit(repoDir, args...); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init", "-b", constants.ValMain)
	runGit("config", "user.email", "test@nomos.local")
	runGit("config", "user.name", "Nomos Test")

	goRel := "substrate/src/demo/legacy.go"
	goAbs := filepath.Join(repoDir, filepath.FromSlash(goRel))
	if err := os.MkdirAll(filepath.Dir(goAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	baseGo := `package demo

type legacyPacked struct{ a, b int }

func clean() int {
	return 1
}
`
	if err := os.WriteFile(goAbs, []byte(baseGo), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "--no-verify", "-m", "chore: baseline legacy packed line")

	ctx := &vscope.VerifyContext{
		RepoRoot:     repoDir,
		WorktreePath: repoDir,
	}

	// Unrelated edit in the same file must NOT flag the pre-existing baseline packed struct.
	unrelatedEdit := strings.Replace(baseGo, "return 1", "return 2", 1)
	if err := os.WriteFile(goAbs, []byte(unrelatedEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	if breaches := EvaluateNetNewHorizontalPackingFile(ctx, repoDir, goAbs, goRel, []byte(unrelatedEdit)); len(breaches) != 0 {
		t.Fatalf("expected pre-existing baseline packed line to be ratcheted, got %v", breaches)
	}

	// Adding a net-new packed statement MUST fail closed immediately.
	netNewPacked := strings.Replace(unrelatedEdit, "return 2", "x := 1; y := 2\n\treturn x + y", 1)
	if err := os.WriteFile(goAbs, []byte(netNewPacked), 0o644); err != nil {
		t.Fatal(err)
	}
	breaches := EvaluateNetNewHorizontalPackingFile(ctx, repoDir, goAbs, goRel, []byte(netNewPacked))
	if len(breaches) != 1 || !strings.Contains(breaches[0], "multi_stmt_line") {
		t.Fatalf("expected 1 net-new multi_stmt_line breach, got %v", breaches)
	}

	// Brand-new CSS file edited via FastFileRadar must flag single-line multi-property CSS.
	cssAbs := filepath.Join(repoDir, "substrate", "ui", "card.css")
	if err := os.MkdirAll(filepath.Dir(cssAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cssAbs, []byte(".card { display: flex; gap: 8px; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	radar, err := EvaluateFastFileRadar(repoDir, cssAbs)
	if err != nil {
		t.Fatal(err)
	}
	if len(radar.Breaches) != 1 || !strings.Contains(radar.Breaches[0], "single_line_multi_prop_css") {
		t.Fatalf("expected FastFileRadar CSS horizontal packing breach, got %+v", radar.Breaches)
	}
}
