package tui

import (
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

func TestRenderXrayTerminal_PhysicsSignalsSection(t *testing.T) {
	clean := &xray.XrayReport{
		ProjectName:  "clean",
		Grade:        "A",
		FilesScanned: 4,
		TotalLOC:     100,
		Languages:    map[string]int{"go": 4},
	}
	cleanOut := RenderXrayTerminal(clean)
	if strings.Contains(cleanOut, "Physics Signals") {
		t.Fatalf("expected Physics Signals omitted when all physics counters are zero, got:\n%s", cleanOut)
	}

	dirty := &xray.XrayReport{
		ProjectName:             "dirty",
		HangoverScore:           27,
		Grade:                   "C",
		FilesScanned:            10,
		TotalLOC:                500,
		Languages:               map[string]int{"go": 10},
		LoopAmplifications:      12,
		StateEntropyTypes:       2,
		FlowCausalityIssues:     4,
		ErrorConservationIssues: 3,
		InvertedGravityImports:  1,
		TemporalBreakingChanges: 1,
		TemporalBaseRef:         "v4.30.0",
		DarkMatterPairs: []xray.XrayDarkMatterPair{
			{FileA: "pkg/a/a.go", FileB: "pkg/b/b.go", CoCommits: 5, CouplingPct: 83},
		},
	}
	out := RenderXrayTerminal(dirty)
	for _, want := range []string{
		"Physics Signals",
		"12 loop amp",
		"2 state soup",
		"4 flow/mutex",
		"3 err/bulkhead",
		"1 inverted gravity",
		"1 dark-matter",
		"1 breaking",
		"temporal drift",
		"v4.30.0",
		"dark matter",
		"pkg/a/a.go",
		"pkg/b/b.go",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected Gen2 X-Ray output to contain %q, got:\n%s", want, out)
		}
	}
}
