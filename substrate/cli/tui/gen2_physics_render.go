package tui

import (
	"fmt"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

// appendLipglossPhysicsSignals renders dynamical Software Physics signals, temporal contract drift,
// and co-change Dark Matter pairs inside the Gen2 Lipgloss X-Ray terminal card.
func appendLipglossPhysicsSignals(sb *strings.Builder, rep *xray.XrayReport) {
	if rep == nil {
		return
	}
	total := rep.LoopAmplifications + rep.StateEntropyTypes + rep.FlowCausalityIssues +
		rep.ErrorConservationIssues + rep.InvertedGravityImports + rep.TemporalBreakingChanges + len(rep.DarkMatterPairs)
	if total == 0 {
		return
	}
	summary := fmt.Sprintf("%s loop amp · %s state soup · %s flow/mutex · %s err/bulkhead · %s inverted gravity · %s dark-matter · %s breaking",
		styleNonZeroCount(rep.LoopAmplifications, UiWarnStyle),
		styleNonZeroCount(rep.StateEntropyTypes, UiWarnStyle),
		styleNonZeroCount(rep.FlowCausalityIssues, UiWarnStyle),
		styleNonZeroCount(rep.ErrorConservationIssues, UiWarnStyle),
		styleNonZeroCount(rep.InvertedGravityImports, UiWarnStyle),
		styleNonZeroCount(len(rep.DarkMatterPairs), UiWarnStyle),
		styleNonZeroCount(rep.TemporalBreakingChanges, UiDangerStyle))
	sb.WriteString(KvLine("Physics Signals", 18, summary) + "\n")
	if rep.TemporalBreakingChanges > 0 && rep.TemporalBaseRef != "" {
		sb.WriteString(fmt.Sprintf("    %s %d breaking contract change(s) since %s\n",
			UiDangerStyle.Render("temporal drift"), rep.TemporalBreakingChanges, UiCommandStyle.Render(rep.TemporalBaseRef)))
	}
	for i := 0; i < len(rep.DarkMatterPairs) && i < 3; i++ {
		dm := rep.DarkMatterPairs[i]
		sb.WriteString(fmt.Sprintf("    %s %s <-> %s %s\n",
			UiWarnStyle.Render("dark matter"),
			UiCommandStyle.Render(dm.FileA),
			UiCommandStyle.Render(dm.FileB),
			UiMutedStyle.Render(fmt.Sprintf("(%d co-commits · %d%% coupling · 0 AST edges)", dm.CoCommits, dm.CouplingPct))))
	}
}
