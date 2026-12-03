package inspectcmd_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli"
	"github.com/mgantlett/nomos/substrate/cli/inspectcmd"
)

func loadCompiledCatalog(t *testing.T) inspectcmd.CapabilitiesCatalog {
	t.Helper()
	t.Setenv("NOMOS_PLUGINS_ROOT", t.TempDir())
	var buf strings.Builder
	root := cli.NewRootCmd()
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{"capabilities", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("execute capabilities --json: %v", err)
	}
	var cat inspectcmd.CapabilitiesCatalog
	if err := json.Unmarshal([]byte(buf.String()), &cat); err != nil {
		t.Fatalf("unmarshal CapabilitiesCatalog: %v", err)
	}
	return cat
}

// @verifies TC-SSOT-08
func TestVerifyDocSurfaceParity_LiveRepoAndDriftRejection(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	cat := loadCompiledCatalog(t)
	if err := inspectcmd.VerifyDocSurfaceParity(repoRoot, cat); err != nil {
		t.Fatalf("live repo failed VerifyDocSurfaceParity: %v", err)
	}

	tmp := t.TempDir()
	if wErr := os.WriteFile(filepath.Join(tmp, "llms.txt"), []byte(inspectcmd.RenderCanonicalLLMsTxt(cat)), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	capBytes, rErr := os.ReadFile(filepath.Join(repoRoot, "CAPABILITIES.md"))
	if rErr != nil {
		t.Fatal(rErr)
	}
	driftedCap := strings.Replace(string(capBytes), "`66` compiled capability descriptors", "`99` compiled capability descriptors", 1)
	if wErr := os.WriteFile(filepath.Join(tmp, "CAPABILITIES.md"), []byte(driftedCap), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if dErr := inspectcmd.VerifyDocSurfaceParity(tmp, cat); dErr == nil {
		t.Fatalf("expected VerifyDocSurfaceParity to reject drifted CAPABILITIES.md count")
	}

	if wErr := os.WriteFile(filepath.Join(tmp, "llms.txt"), []byte("stale Tree-sitter `.scm`, and WASM text\n"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if lErr := inspectcmd.VerifyDocSurfaceParity(tmp, cat); lErr == nil {
		t.Fatalf("expected VerifyDocSurfaceParity to reject drifted llms.txt")
	}
}
