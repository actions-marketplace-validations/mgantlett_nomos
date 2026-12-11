package sensorsummary_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// TestScanCorpusBoundaryWireDrift verifies TC-XRAY-03 across TypeScript, Go, and Python boundaries.
// @verifies TC-XRAY-03
func TestScanCorpusBoundaryWireDrift(t *testing.T) {
	cases := []struct {
		name        string
		sources     map[string][]byte
		wantUntyped int
		wantPhantom int
		wantClosest string
	}{
		{
			name: "typescript untyped DTO escape and phantom stem wire key",
			sources: map[string][]byte{
				"backend/types.go": []byte(`package backend
type ScanReport struct {
	HangoverScore int          ` + "`json:\"hangover_score\"`" + `
	Hotspots      []HotspotRow ` + "`json:\"hotspots,omitempty\"`" + `
	LastActiveAt  string       ` + "`json:\"last_active_at\"`" + `
}
type HotspotRow struct {
	File string ` + "`json:\"file\"`" + `
}
`),
				"web/contracts.ts": []byte(`export interface PublicScanResult {
	owner: string;
	report: Record<string, unknown>;
}
`),
				"web/render.ts": []byte(`import type { PublicScanResult } from './contracts';
export function renderMarkdown(result: PublicScanResult, rawSession: Record<string, any>): string {
	const r = result.report;
	const items = r.top_hotspots;
	const ts = rawSession.last_active;
	return String(items || ts || '');
}
`),
			},
			wantUntyped: 1,
			wantPhantom: 2,
			wantClosest: "hotspots",
		},
		{
			name: "go and python untyped DTO escapes flagged while open schema bags pass",
			sources: map[string][]byte{
				"api/dto.go": []byte(`package api
type ToolCallResult struct {
	StructuredContent map[string]any ` + "`json:\"structuredContent,omitempty\"`" + `
	ReportBody        map[string]any ` + "`json:\"report_body\"`" + `
}
`),
				"worker/models.py": []byte(`from typing import Any
class JobSnapshot:
    metadata: dict[str, Any]
    telemetry_bag: dict[str, Any]
`),
			},
			wantUntyped: 2,
			wantPhantom: 0,
		},
		{
			name: "typed contracts and generated declarations produce zero findings",
			sources: map[string][]byte{
				"backend/types.go": []byte(`package backend
type ScanReport struct {
	Hotspots []string ` + "`json:\"hotspots\"`" + `
}
`),
				"web/generated.d.ts": []byte(`// Auto-generated. DO NOT EDIT.
export interface LegacyResult {
	report: Record<string, unknown>;
}
`),
				"web/clean.ts": []byte(`export interface ScanReportPayload {
	hotspots?: string[];
	inputSchema?: Record<string, unknown>;
}
export function readClean(r: ScanReportPayload): number {
	return (r.hotspots || []).length;
}
`),
			},
			wantUntyped: 0,
			wantPhantom: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			findings := sensorsummary.ScanCorpusBoundaryWireDrift(tc.sources)
			untyped, phantom := 0, 0
			var formatted []string
			for _, f := range findings {
				formatted = append(formatted, sensorsummary.FormatBoundaryDriftFinding(f))
				if f.Kind == sensorsummary.KindPhantomWireKey {
					phantom++
				} else if f.Kind == sensorsummary.KindUntypedBoundaryRead {
					untyped++
				}
			}
			if untyped != tc.wantUntyped || phantom != tc.wantPhantom {
				t.Fatalf("got untyped=%d phantom=%d (%v), want untyped=%d phantom=%d",
					untyped, phantom, formatted, tc.wantUntyped, tc.wantPhantom)
			}
			if tc.wantClosest != "" && !strings.Contains(strings.Join(formatted, "\n"), "closest wire tag: "+tc.wantClosest) {
				t.Fatalf("expected closest wire tag %q in %v", tc.wantClosest, formatted)
			}
		})
	}

	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "dto.go"), []byte("package p\ntype BadPayload struct {\n\tBody map[string]any `json:\"body\"`\n}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := sensorsummary.VerifyCorpusWireBoundary(tmp, "other.go"); got != "" {
		t.Fatalf("expected empty scoped result on unmodified file, got %q", got)
	}
	if got := sensorsummary.VerifyCorpusWireBoundary(tmp, "dto.go"); got == "" {
		t.Fatal("expected non-empty scoped result on modified dto.go")
	}
}

// TestVerifyCorpusWireBoundaryScoped_SurfacesCrossFilePhantomCollisionsFromNewGoTags ensures
// git diffs adding Go JSON tags catch newly induced phantom_wire_key collisions in untouched TS files
// while excluding pre-existing untouched collisions whose tags already existed in base HEAD.
func TestVerifyCorpusWireBoundaryScoped_SurfacesCrossFilePhantomCollisionsFromNewGoTags(t *testing.T) {
	tmp := t.TempDir()
	for _, sub := range []string{"books", "legacy", "web"} {
		if err := os.MkdirAll(filepath.Join(tmp, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := workspace.RunSafeGit(tmp, "init"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	if _, err := workspace.RunSafeGit(tmp, "config", "user.email", "test@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.RunSafeGit(tmp, "config", "user.name", "Test User"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "legacy/existing.go"), []byte(
		"package legacy\ntype OldRow struct {\n\tExistingKey string `json:\"existing_key\"`\n}\n",
	), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "web/client.ts"), []byte(
		"export function readExternal(raw: Record<string, unknown>): string {\n\treturn String(raw.current_period_start || '');\n}\n",
	), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "web/unrelated.ts"), []byte(
		"export function readLegacy(raw: Record<string, unknown>): string {\n\treturn String(raw.stale_existing_key || '');\n}\n",
	), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.RunSafeGit(tmp, "add", "."); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.RunSafeGit(tmp, "commit", "-m", "baseline"); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(tmp, "books/types.go"), []byte(
		"package books\ntype PeriodRow struct {\n\tPeriodStart string `json:\"period_start\"`\n}\n",
	), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "legacy/existing.go"), []byte(
		"package legacy\n// modified comment only\ntype OldRow struct {\n\tExistingKey string `json:\"existing_key\"`\n}\n",
	), 0644); err != nil {
		t.Fatal(err)
	}

	ctx := &vscope.VerifyContext{RepoRoot: tmp, WorktreePath: tmp, Phase: "REVIEW"}
	got := sensorsummary.VerifyCorpusWireBoundaryScoped(ctx, tmp)
	if !strings.Contains(got, "web/client.ts") || !strings.Contains(got, "current_period_start") {
		t.Fatalf("expected newly induced collision in web/client.ts, got %q", got)
	}
	if strings.Contains(got, "web/unrelated.ts") {
		t.Fatalf("did not expect pre-existing collision in web/unrelated.ts, got %q", got)
	}
}
