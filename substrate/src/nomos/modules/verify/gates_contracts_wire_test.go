package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// TestContractParityGate_RejectsUntypedBoundaryAndPhantomWireKey verifies TC-XRAY-03 in Law 4.
// @verifies TC-XRAY-03
func TestContractParityGate_RejectsUntypedBoundaryAndPhantomWireKey(t *testing.T) {
	tempDir := t.TempDir()
	cfgContent := `
governance:
  quality_gates:
    contracts:
      contracts:
        enabled: true
        schema_files: ["nomos.schema.json"]
        backend_roots: ["substrate/src/nomos"]
`
	if err := os.WriteFile(filepath.Join(tempDir, "nomos.yaml"), []byte(cfgContent), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	schemaBytes, sErr := config.GenerateConfigJSONSchema()
	if sErr != nil {
		t.Fatalf("generate schema: %v", sErr)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "nomos.schema.json"), schemaBytes, 0644); err != nil {
		t.Fatalf("write schema: %v", err)
	}
	goDir := filepath.Join(tempDir, "substrate", "src", "nomos")
	if err := os.MkdirAll(goDir, 0755); err != nil {
		t.Fatalf("mkdir goDir: %v", err)
	}
	goBody := "package nomos\ntype ScanReport struct {\n\tHotspots []string `json:\"hotspots\"`\n}\n"
	if err := os.WriteFile(filepath.Join(goDir, "report.go"), []byte(goBody), 0644); err != nil {
		t.Fatalf("write report.go: %v", err)
	}
	webDir := filepath.Join(tempDir, "web")
	if err := os.MkdirAll(webDir, 0755); err != nil {
		t.Fatalf("mkdir webDir: %v", err)
	}
	tsBody := "export interface PublicScanResult {\n\treport: Record<string, unknown>;\n}\nexport function render(res: PublicScanResult): unknown {\n\tconst r = res.report;\n\treturn r.top_hotspots;\n}\n"
	if err := os.WriteFile(filepath.Join(webDir, "view.ts"), []byte(tsBody), 0644); err != nil {
		t.Fatalf("write view.ts: %v", err)
	}

	gate := &ContractParityGate{}
	ctx := &vscope.VerifyContext{WorktreePath: tempDir, RepoRoot: tempDir}
	res, err := gate.Evaluate(ctx)
	if err != nil {
		t.Fatalf("unexpected gate error: %v", err)
	}
	if res.Passed {
		t.Fatalf("expected ContractParityGate failure on untyped DTO and phantom wire key, got pass: %+v", res)
	}
	if !strings.Contains(res.Message, "untyped_boundary_read") || !strings.Contains(res.Message, "closest wire tag: hotspots") {
		t.Fatalf("expected untyped_boundary_read and closest wire tag hotspots in message, got: %s", res.Message)
	}
	if scoped := sensorsummary.VerifyCorpusWireBoundary(tempDir, "substrate/src/nomos/report.go"); scoped != "" {
		t.Fatalf("expected untouched legacy web/view.ts to be excluded when diff only modifies report.go, got: %s", scoped)
	}
	if scoped := sensorsummary.VerifyCorpusWireBoundary(tempDir, "web/view.ts"); scoped == "" {
		t.Fatal("expected modified web/view.ts to fail VerifyCorpusWireBoundary")
	}
}

// TestContractParityGate_PolyglotPresetsOutOfTheBox verifies turnkey Law 4 preset execution without legacy contracts.enabled.
func TestContractParityGate_PolyglotPresetsOutOfTheBox(t *testing.T) {
	tempDir := t.TempDir()
	cfgContent := `
governance:
  quality_gates:
    contracts:
      presets:
        - name: public-api
          preset: openapi-consumer
`
	if err := os.WriteFile(filepath.Join(tempDir, "nomos.yaml"), []byte(cfgContent), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "openapi.yaml"), []byte("openapi: 3.0.3\npaths:\n  /api/items:\n    get: {}\n"), 0644); err != nil {
		t.Fatalf("write openapi.yaml: %v", err)
	}
	webDir := filepath.Join(tempDir, "web")
	if err := os.MkdirAll(webDir, 0755); err != nil {
		t.Fatalf("mkdir web: %v", err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "app.ts"), []byte("export function run() { return fetch(\"/api/ghost\"); }\n"), 0644); err != nil {
		t.Fatalf("write app.ts: %v", err)
	}

	gate := &ContractParityGate{}
	ctx := &vscope.VerifyContext{WorktreePath: tempDir, RepoRoot: tempDir}
	failRes, err := gate.Evaluate(ctx)
	if err != nil {
		t.Fatalf("unexpected gate error: %v", err)
	}
	if failRes.Passed || !strings.Contains(failRes.Message, "/api/ghost") {
		t.Fatalf("expected ContractParityGate preset failure on /api/ghost, got: %+v", failRes)
	}

	if err := os.WriteFile(filepath.Join(webDir, "app.ts"), []byte("export function run() { return fetch(\"/api/items\"); }\n"), 0644); err != nil {
		t.Fatalf("rewrite app.ts: %v", err)
	}
	passRes, err := gate.Evaluate(ctx)
	if err != nil {
		t.Fatalf("unexpected gate error on aligned consumer: %v", err)
	}
	if !passRes.Passed {
		t.Fatalf("expected ContractParityGate preset pass on aligned consumer, got: %+v", passRes)
	}
}
