package tui

import (
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mtpo"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/prproof"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

func TestRenderXrayAndPRProofLipgloss(t *testing.T) {
	xrayOut := RenderXrayTerminal(&xray.XrayReport{
		ProjectName:        "demo-svc",
		DurationMillis:     14,
		FilesScanned:       12,
		TotalLOC:           1420,
		Languages:          map[string]int{"go": 10, "ts": 2},
		HangoverScore:      22,
		Grade:              "B",
		CloneGroups:        1,
		MonolithFiles:      1,
		InferredBoundaries: 3,
		Hotspots: []xray.XrayHotspot{
			{File: "pkg/core/engine.go", Language: "go", LOC: 412, CDS: 64, MaxComplexity: 14, Reasons: []string{"monolith >400 LOC"}},
		},
		NextCommand: "nomos init --baseline",
	})
	for _, want := range []string{"Nomos Brownfield X-Ray", "demo-svc", "22/100", "pkg/core/engine.go", "nomos init --baseline"} {
		if !strings.Contains(xrayOut, want) {
			t.Fatalf("expected %q in RenderXrayTerminal output:\n%s", want, xrayOut)
		}
	}
	if strings.Contains(xrayOut, "https://sophialabs.ca/sovereign") {
		t.Fatalf("expected <50-file repo to omit multi-language extension hint:\n%s", xrayOut)
	}

	polyglotOut := RenderXrayTerminal(&xray.XrayReport{
		ProjectName:  "enterprise-monorepo",
		FilesScanned: 84,
		TotalLOC:     14200,
		Languages:    map[string]int{"go": 50, "typescript": 34},
		Grade:        "A",
		NextCommand:  "nomos verify --all",
		Initialized:  true,
	})
	if !strings.Contains(polyglotOut, "https://sophialabs.ca/sovereign") {
		t.Fatalf("expected >=50-file multi-language repo to surface cross-PR contract/compliance hint:\n%s", polyglotOut)
	}
	if strings.Contains(polyglotOut, "nomos xray <subdir>") {
		t.Fatalf("expected <1500-file repo to omit monorepo subtree hint:\n%s", polyglotOut)
	}

	monorepoOut := RenderXrayTerminal(&xray.XrayReport{
		ProjectName:  "grafana",
		FilesScanned: 17464,
		TotalLOC:     3519137,
		Languages:    map[string]int{"go": 7240, "typescript": 10224},
		Grade:        "F",
		NextCommand:  "nomos init --baseline",
	})
	if !strings.Contains(monorepoOut, "nomos xray <subdir>") {
		t.Fatalf("expected >=1500-file monorepo to surface subtree xray affordance:\n%s", monorepoOut)
	}

	mutRep := &prproof.DiffMutationReport{
		BaseRef:         "HEAD~1",
		MutantsTotal:    8,
		MutantsKilled:   7,
		MutantsSurvived: 1,
		KillScorePct:    87.5,
		Passed:          false,
		DurationMillis:  45,
		Survivors: []prproof.DiffMutant{
			{ID: "MUT-01", File: "engine.go", Line: 42, Function: "Check", OriginalOp: "==", MutatedOp: "!="},
		},
	}
	proofOut := RenderPRProofTerminal(&prproof.PRProofReceipt{
		ProjectName:      "demo-svc",
		BaseRef:          "HEAD~1",
		HeadCommit:       "abc12345",
		GatesPassed:      42,
		GatesTotal:       42,
		PlaneSummary:     "substrate",
		DebtDelta:        prproof.PRDebtDelta{BaseScore: 24, HeadScore: 22, DeltaScore: -2, HeadGrade: "B"},
		MutationReport:   mutRep,
		PreReviewCatches: 3,
		Passed:           false,
		ReceiptSHA256:    strings.Repeat("a", 64),
	})
	for _, want := range []string{"PR Proof Receipt", "42/42", "87.5%", "MUT-01", "engine.go:42", "Pre-Review Catches", "3 shortcut(s) intercepted before review"} {
		if !strings.Contains(proofOut, want) {
			t.Fatalf("expected %q in RenderPRProofTerminal output:\n%s", want, proofOut)
		}
	}

	diffOut := RenderDiffMutationTerminal(mutRep)
	if !strings.Contains(diffOut, "Diff Micro-Mutation Oracle") || !strings.Contains(diffOut, "MUT-01") {
		t.Fatalf("unexpected RenderDiffMutationTerminal output:\n%s", diffOut)
	}

	mtpoOut := RenderMTPOAdvisories([]mtpo.MTPOConflict{
		{
			EarlierSeq:         8,
			EarlierTaskKey:     "SUB-2410",
			LaterSeq:           9,
			LaterTaskKey:       "SUB-2411",
			HazardKind:         "WRITE_WRITE",
			OverlappingFiles:   []string{"server.go"},
			OverlappingSymbols: []string{"NewServer"},
		},
	})
	if !strings.Contains(mtpoOut, "SUB-2411") || !strings.Contains(mtpoOut, "seq #9") {
		t.Fatalf("unexpected RenderMTPOAdvisories output:\n%s", mtpoOut)
	}
}

func TestRenderXrayTerminal_NeverCoverage(t *testing.T) {
	out := RenderXrayTerminal(&xray.XrayReport{
		ProjectName: "demo-svc",
		Grade:       "A",
		NeverCoverage: &xray.XrayNeverCoverage{
			TotalNevers:    4,
			BackedNevers:   3,
			WishNevers:     1,
			CoveragePct:    75,
			SourcesScanned: []string{"AGENTS.md"},
			UnbackedWishes: []xray.XrayNeverRule{
				{File: "AGENTS.md", Line: 12, Text: "Never skip review", SuggestedSensor: "CODEOWNERS"},
			},
		},
		NextCommand: "nomos verify --all",
	})
	for _, want := range []string{"Never Coverage", "75%", "3/4 backed", "AGENTS.md:12", "CODEOWNERS"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in RenderXrayTerminal NeverCoverage output:\n%s", want, out)
		}
	}
}

func TestRenderXrayTerminal_InstructionDriftWorkaroundsAndRamp(t *testing.T) {
	out := RenderXrayTerminal(&xray.XrayReport{
		ProjectName:          "drift-svc",
		Grade:                "B",
		UntrackedWorkarounds: 2,
		InstructionDrift: &xray.XrayInstructionDrift{
			FilesChecked: 3,
			DeadPaths:    1,
			DeadScripts:  1,
			TotalDrifted: 2,
			Items: []xray.XrayDriftItem{
				{File: "CLAUDE.md", Line: 8, Kind: "dead_path", Target: "pkg/old/deleted.go", Detail: "referenced path absent from repository"},
			},
		},
		RampSteps: []string{
			"1. Read-Only X-Ray (Done): 12/100 Grade B across 40 files (0 repo writes)",
			"2. Solo Tonight Guard (30s): nomos init locks existing debt",
		},
		NextCommand: "nomos init --baseline",
	})
	for _, want := range []string{"untracked workaround(s)", "Instruction Drift", "CLAUDE.md:8", "pkg/old/deleted.go", "3-Step Tonight Ramp"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in RenderXrayTerminal output:\n%s", want, out)
		}
	}
}

func TestRenderXrayTerminal_ReachableSecuritySinks(t *testing.T) {
	hops := 2
	out := RenderXrayTerminal(&xray.XrayReport{
		ProjectName:    "sink-svc",
		Grade:          "B",
		SecuritySinks:  2,
		ReachableSinks: 1,
		Hotspots: []xray.XrayHotspot{
			{
				File:           "internal/db/store.go",
				Language:       "go",
				LOC:            48,
				CDS:            10,
				MaxComplexity:  4,
				SecuritySinks:  1,
				EntrypointHops: &hops,
				EntrypointPath: "cmd/server/main.go -> internal/db/store.go",
				Reasons:        []string{"cwe_sinks=1"},
			},
		},
		NextCommand: "nomos verify --all",
	})
	for _, want := range []string{"CWE sink(s) (1 reachable)", "entrypoint_hops=2 via cmd/server/main.go -> internal/db/store.go"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in RenderXrayTerminal output:\n%s", want, out)
		}
	}
}
