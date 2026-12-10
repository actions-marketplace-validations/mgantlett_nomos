package physast

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// TestStabilityGradientAndDarkMatter verifies directional instability inversions and Git co-change Dark Matter (@verifies TC-PHYS-05).
func TestStabilityGradientAndDarkMatter(t *testing.T) {
	// Build a synthetic Go corpus where core/bedrock (FanIn=5, FanOut=1 -> I=0.17) imports volatile/leaf (FanIn=1, FanOut=4 -> I=0.80).
	sources := map[string][]byte{
		"core/bedrock/base.go": []byte("package bedrock\nimport \"example.com/app/volatile/leaf\"\nfunc Base() { leaf.Run() }\n"),
		"volatile/leaf/run.go": []byte("package leaf\nimport (\n\t\"example.com/app/d1\"\n\t\"example.com/app/d2\"\n\t\"example.com/app/d3\"\n\t\"example.com/app/d4\"\n)\nfunc Run() {}\n"),
		"d1/a.go":              []byte("package d1\nimport \"example.com/app/core/bedrock\"\nfunc A() { bedrock.Base() }\n"),
		"d2/b.go":              []byte("package d2\nimport \"example.com/app/core/bedrock\"\nfunc B() { bedrock.Base() }\n"),
		"d3/c.go":              []byte("package d3\nimport \"example.com/app/core/bedrock\"\nfunc C() { bedrock.Base() }\n"),
		"d4/d.go":              []byte("package d4\nimport \"example.com/app/core/bedrock\"\nfunc D() { bedrock.Base() }\n"),
		"d5/e.go":              []byte("package d5\nimport \"example.com/app/core/bedrock\"\nfunc E() { bedrock.Base() }\n"),
	}
	hits := ScanCorpusStabilityGradient(sources)
	if len(hits) != 1 || hits[0].CallerPkg != "core/bedrock" || hits[0].CalleePkg != "volatile/leaf" {
		t.Fatalf("expected 1 bedrock->leaf inversion, got %+v", hits)
	}
	if !strings.Contains(FormatStabilityGradientFinding(hits[0]), "inverted_stability_gradient") {
		t.Fatalf("expected formatted finding, got %q", FormatStabilityGradientFinding(hits[0]))
	}

	// Self-corpus check: live nomos repository has zero bedrock-to-volatile inversions.
	selfSources := loadNomosSelfGoSources(t)
	if selfHits := ScanCorpusStabilityGradient(selfSources); len(selfHits) > 0 {
		for _, h := range selfHits {
			t.Logf("self-corpus stability inversion: %s", FormatStabilityGradientFinding(h))
		}
		t.Fatalf("expected 0 stability inversions on nomos self-corpus, got %d", len(selfHits))
	}

	// Dark Matter co-change test: 3 commits touching billing/rate.go and ui/badge.ts with 0 shared imports.
	dir := initWave2BGitRepo(t)
	for i := 1; i <= 3; i++ {
		writeRelFile(t, dir, "billing/rate.go", "package billing\nconst Rate = "+string(rune('0'+i))+"\n")
		writeRelFile(t, dir, "ui/badge.ts", "export const badge = "+string(rune('0'+i))+";\n")
		runGitCmd(t, dir, "add", ".")
		runGitCmd(t, dir, "commit", "-m", "cochange")
	}
	dmSources := map[string][]byte{
		"billing/rate.go": []byte("package billing\nconst Rate = 3\n"),
		"ui/badge.ts":     []byte("export const badge = 3;\n"),
	}
	pairs := ScanDarkMatterCoChanges(dir, dmSources)
	if len(pairs) == 0 || pairs[0].CoCommits < 3 || pairs[0].CouplingPct < 65 {
		t.Fatalf("expected Dark Matter co-change pair, got %+v", pairs)
	}
	if peers := LookupFileDarkMatterPeers(dir, "billing/rate.go"); len(peers) == 0 || peers[0] != "ui/badge.ts" {
		t.Fatalf("expected LookupFileDarkMatterPeers to return ui/badge.ts, got %+v", peers)
	}

	// Hexagonal shared-contract star: ui/card.svelte -> shared/contract.ts <- server/handler.ts is NOT Dark Matter.
	hexDir := initWave2BGitRepo(t)
	writeRelFile(t, hexDir, "shared/contract.ts", "export interface Score { val: number }\n")
	for i := 1; i <= 3; i++ {
		writeRelFile(t, hexDir, "ui/card.ts", "import type { Score } from '../shared/contract';\nexport const v = "+string(rune('0'+i))+";\n")
		writeRelFile(t, hexDir, "server/handler.ts", "import type { Score } from '../shared/contract';\nexport const h = "+string(rune('0'+i))+";\n")
		runGitCmd(t, hexDir, "add", ".")
		runGitCmd(t, hexDir, "commit", "-m", "hex-cochange")
	}
	hexSources := map[string][]byte{
		"shared/contract.ts": []byte("export interface Score { val: number }\n"),
		"ui/card.ts":         []byte("import type { Score } from '../shared/contract';\nexport const v = 3;\n"),
		"server/handler.ts":  []byte("import type { Score } from '../shared/contract';\nexport const h = 3;\n"),
	}
	if hexPairs := ScanDarkMatterCoChanges(hexDir, hexSources); len(hexPairs) != 0 {
		t.Fatalf("expected 0 Dark Matter pairs when mediated by shared internal contract, got %+v", hexPairs)
	}
}

// TestTemporalCompatibility_BreakingAndAuthorized verifies breaking wire/schema/CLI/SQLite removals vs INT-* and version bump authorization (@verifies TC-PHYS-06).
func TestTemporalCompatibility_BreakingAndAuthorized(t *testing.T) {
	dir := initWave2BGitRepo(t)
	writeRelFile(t, dir, "pkg/api/dto.go", "package api\ntype UserDTO struct {\n\tID string `json:\"id\"`\n\tEmail string `json:\"email\"`\n}\n")
	writeRelFile(t, dir, "cli/run.go", "package cli\nfunc initCmd(cmd any) { cmd.Flags().Bool(\"strict\", false, \"strict\") }\n")
	writeRelFile(t, dir, "nomos.schema.json", `{"type":"object","properties":{"project":{"type":"string"},"legacy":{"type":"string"}}}`)
	writeRelFile(t, dir, "db/schema.sql", "CREATE TABLE items (id INTEGER PRIMARY KEY, legacy_col TEXT);")
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "v0.1.0 baseline")
	runGitCmd(t, dir, "tag", "v0.1.0")

	// Mutate contracts breaking all 4 surfaces without INT-* or version bump.
	writeRelFile(t, dir, "pkg/api/dto.go", "package api\ntype UserDTO struct {\n\tID string `json:\"id\"`\n}\n")
	writeRelFile(t, dir, "cli/run.go", "package cli\nfunc initCmd(cmd any) {}\n")
	writeRelFile(t, dir, "nomos.schema.json", `{"type":"object","required":["project"],"properties":{"project":{"type":"string"}}}`)
	writeRelFile(t, dir, "db/schema.sql", "CREATE TABLE items (id INTEGER PRIMARY KEY);")

	hits, ref := ScanTemporalCompatibility(dir, "", true)
	if ref != "v0.1.0" || len(hits) < 4 {
		t.Fatalf("expected >=4 breaking temporal findings against v0.1.0, got ref=%q hits=%+v", ref, hits)
	}
	surfaces := make(map[string]bool)
	for _, h := range hits {
		surfaces[h.Surface] = true
		if FormatTemporalCompatFinding(h) == "" {
			t.Fatalf("expected non-empty formatted temporal finding")
		}
	}
	for _, want := range []string{"wire_dto", "cli_flag", "json_schema", "sqlite_schema"} {
		if !surfaces[want] {
			t.Fatalf("missing expected surface %q in %+v", want, hits)
		}
	}

	// Authorizing via an INT-* spec change clears temporal_compat when allowIntentAuth=true.
	writeRelFile(t, dir, "intent/architecture/specs/api_spec.md", "# Deprecation\n")
	runGitCmd(t, dir, "add", "intent/architecture/specs/api_spec.md")
	if authHits, _ := ScanTemporalCompatibility(dir, "", true); len(authHits) != 0 {
		t.Fatalf("expected INT-* spec change to authorize breaking change, got %+v", authHits)
	}
}

// TestTemporalCompatibility_SubpackageMitosisAndSubdirScan verifies subpackage mitosis preserves contracts and subdir scans resolve git root (@verifies TC-PHYS-06).
func TestTemporalCompatibility_SubpackageMitosisAndSubdirScan(t *testing.T) {
	dir := initWave2BGitRepo(t)
	writeRelFile(t, dir, "pkg/api/dto.go", "package api\ntype UserDTO struct {\n\tID string `json:\"id\"`\n\tEmail string `json:\"email\"`\n}\n")
	writeRelFile(t, dir, "cli/run.go", "package cli\nfunc initCmd(cmd any) { cmd.Flags().Bool(\"strict\", false, \"strict\") }\n")
	writeRelFile(t, dir, "db/schema.sql", "CREATE TABLE items (id INTEGER PRIMARY KEY, legacy_col TEXT);")
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "v0.1.0 baseline")
	runGitCmd(t, dir, "tag", "v0.1.0")

	// Relocate DTO, CLI flag, and SQLite schema into child subpackages without dropping any wire contract.
	if err := os.Remove(filepath.Join(dir, "pkg/api/dto.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "cli/run.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "db/schema.sql")); err != nil {
		t.Fatal(err)
	}
	writeRelFile(t, dir, "pkg/api/users/dto.go", "package users\ntype UserDTO struct {\n\tID string `json:\"id\"`\n\tEmail string `json:\"email\"`\n}\n")
	writeRelFile(t, dir, "cli/runcmd/run.go", "package runcmd\nfunc initCmd(cmd any) { cmd.Flags().Bool(\"strict\", false, \"strict\") }\n")
	writeRelFile(t, dir, "db/migrations/schema.sql", "CREATE TABLE items (id INTEGER PRIMARY KEY, legacy_col TEXT);")

	if hits, _ := ScanTemporalCompatibility(dir, "", false); len(hits) != 0 {
		t.Fatalf("expected 0 breaking findings after pure subpackage mitosis, got %+v", hits)
	}
	if subHits, _ := ScanTemporalCompatibility(filepath.Join(dir, "pkg/api/users"), "", false); len(subHits) != 0 {
		t.Fatalf("expected 0 breaking findings on subdir xray scan, got %+v", subHits)
	}

	// Genuinely dropping a JSON wire key inside the relocated subpackage must still fail closed.
	writeRelFile(t, dir, "pkg/api/users/dto.go", "package users\ntype UserDTO struct {\n\tID string `json:\"id\"`\n}\n")
	hits, _ := ScanTemporalCompatibility(dir, "", false)
	if len(hits) != 1 || hits[0].Surface != "wire_dto" || hits[0].Symbol != "UserDTO.email" {
		t.Fatalf("expected wire_dto removal for UserDTO.email after dropping field in relocated subpackage, got %+v", hits)
	}
}

func initWave2BGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-b", "main")
	runGitCmd(t, dir, "config", "user.email", "test@example.com")
	runGitCmd(t, dir, "config", "user.name", "Test User")
	return dir
}

func writeRelFile(t *testing.T, root, rel, body string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := workspace.SafeGitCommand(dir, args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
	}
}
