package xray_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

func TestTopologyManifests_LibraryExportsAndScriptsZeroFalsePositives(t *testing.T) {
	libRoot := filepath.Join(t.TempDir(), "clean-library")
	mustWrite := func(rel, body string) {
		full := filepath.Join(libRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/cleanlib\n\ngo 1.26\n")
	mustWrite("mux.go", "package cleanlib\n\n// NewMux creates a router.\nfunc NewMux() int { return 1 }\n")
	mustWrite("middleware/logger.go", "package middleware\n\n// Logger wraps a route.\nfunc Logger() int { return 2 }\n")
	mustWrite("package.json", "{\"name\":\"cleanlib\",\"exports\":{\"./cors\":\"./src/cors.ts\"},\"scripts\":{\"postinstall\":\"node tools/postinstall.mjs\"}}\n")
	mustWrite("src/cors.ts", "import { parseHeader } from './headers.js';\nexport function cors(): number { return parseHeader(); }\n")
	mustWrite("src/headers.ts", "export function parseHeader(): number { return 1; }\n")
	mustWrite("tools/postinstall.mjs", "export function verifyInstall() { return true; }\n")

	rep, err := xray.ScanRepository(libRoot, xray.DefaultScanOptions())
	if err != nil {
		t.Fatalf("ScanRepository failed: %v", err)
	}
	if rep.UnreachedFiles != 0 || rep.HangoverScore != 0 {
		t.Fatalf("expected 0 unreached files and score 0, got unreached=%d score=%d dust=%+v",
			rep.UnreachedFiles, rep.HangoverScore, rep.Topology.Dust)
	}
}

func TestTopologyManifests_EmbeddedScaffoldTemplatesAreEntrypoints(t *testing.T) {
	root := filepath.Join(t.TempDir(), "scaffold-repo")
	write := func(rel, body string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/scaffold\n\ngo 1.26\n")
	write("main.go", "package main\n\n// main starts the CLI.\nfunc main() { println(\"ok\") }\n")
	write("templates/hooks/nomos.ts.tmpl", "/** OpenCode hook template. */\nexport function plugin(): number { return 1; }\n")

	rep, err := xray.ScanRepository(root, xray.DefaultScanOptions())
	if err != nil {
		t.Fatalf("ScanRepository failed: %v", err)
	}
	if rep.UnreachedFiles != 0 || rep.HangoverScore != 0 {
		t.Fatalf("expected embedded .tmpl scaffold to be treated as standalone entrypoint with 0 dust and 0 score, got unreached=%d score=%d dust=%+v",
			rep.UnreachedFiles, rep.HangoverScore, rep.Topology.Dust)
	}
}

func TestTopologyManifests_SvelteKitHooksAndViteMultiConfigRoots(t *testing.T) {
	root := filepath.Join(t.TempDir(), "vite-svelte-repo")
	write := func(rel, body string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("web/package.json", "{\"name\":\"web\"}\n")
	write("web/vite.product.config.js", "export default { build: { rollupOptions: { input: 'src/product-main.ts' } }, resolve: { alias: { '$stub': 'src/product-stubs/Empty.svelte' } } };\n")
	write("web/src/hooks.ts", "/** Universal reroute hook. */\nexport function reroute(): string { return '/'; }\n")
	write("web/src/product-main.ts", "/** Product entrypoint. */\nimport { boot } from './boot';\nexport const ok = boot();\n")
	write("web/src/boot.ts", "/** Boots app. */\nexport function boot(): number { return 1; }\n")
	write("web/src/product-stubs/Empty.svelte", "<script lang=\"ts\">export const empty = true;</script>\n")

	rep, err := xray.ScanRepository(root, xray.DefaultScanOptions())
	if err != nil {
		t.Fatalf("ScanRepository failed: %v", err)
	}
	if rep.UnreachedFiles != 0 {
		t.Fatalf("expected 0 unreached files for SvelteKit hooks.ts and Vite multi-config roots, got %d dust=%+v",
			rep.UnreachedFiles, rep.Topology.Dust)
	}
}
