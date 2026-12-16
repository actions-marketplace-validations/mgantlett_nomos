// Deterministic terminal table and shareable SVG bake-off card renderers for multi-agent scorecards.
// @intent software_physics_engine_spec.md #AgentDisciplineScorecard
package scorecard

import (
	"fmt"
	"html"
	"strings"
)

// FormatTerminal renders a crisp aligned terminal bake-off scorecard table (#AgentDisciplineScorecard).
func FormatTerminal(sc *AgentDisciplineScorecard) string {
	var b strings.Builder
	repo := "workspace"
	if sc != nil && strings.TrimSpace(sc.RepoID) != "" {
		repo = sc.RepoID
	}
	fmt.Fprintf(&b, "Nomos Multi-Agent Discipline Scorecard (%s)\n", repo)
	if sc == nil || len(sc.Agents) == 0 {
		b.WriteString("  No per-agent verification or shield telemetry recorded for this repository yet.\n")
		b.WriteString("  Run agent sessions under Nomos hooks or set NOMOS_AGENT_VENDOR=<claude|agy|cursor|opencode|gemini|codex>.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "  Summary: %d sessions | %d verify runs | %.1f%% 1st-pass yield | %d shims caught | %d total blocked\n\n",
		sc.TotalSessions, sc.TotalVerifyRuns, sc.OverallFirstPassPct, sc.TotalShimCatches, sc.TotalBlocked)
	fmt.Fprintf(&b, "  %-18s %8s %9s %8s %7s %8s %8s %6s\n",
		"AGENT", "SESSIONS", "1ST-PASS", "CYCLES", "SHIMS", "BLOCKED", "COMMITS", "SCORE")
	b.WriteString("  " + strings.Repeat("-", 79) + "\n")
	for _, row := range sc.Agents {
		fmt.Fprintf(&b, "  %-18s %8d %8.1f%% %8.1f %7d %8d %8d %5d\n",
			row.DisplayName,
			row.Sessions,
			row.FirstPassYieldPct,
			row.MeanCyclesToGreen,
			row.ShimInterceptions,
			row.ShortcutsBlocked,
			row.VerifiedCommits,
			row.DisciplineScore,
		)
	}
	return b.String()
}

// FormatSVG renders a self-contained dark-slate shareable SVG bake-off card (#AgentDisciplineScorecard).
func FormatSVG(sc *AgentDisciplineScorecard) string {
	repo := "workspace"
	var agents []AgentDisciplineRow
	overallPct := 0.0
	totalShims := 0
	totalBlocked := 0
	if sc != nil {
		if strings.TrimSpace(sc.RepoID) != "" {
			repo = sc.RepoID
		}
		agents = sc.Agents
		overallPct = sc.OverallFirstPassPct
		totalShims = sc.TotalShimCatches
		totalBlocked = sc.TotalBlocked
	}
	rowCount := len(agents)
	if rowCount == 0 {
		rowCount = 1
	}
	height := 132 + rowCount*38
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="680" height="%d" viewBox="0 0 680 %d" role="img" aria-label="Nomos Multi-Agent Discipline Scorecard for %s">`,
		height, height, html.EscapeString(repo))
	fmt.Fprintf(&b, `<title>Nomos Multi-Agent Discipline Bake-Off (%s)</title>`, html.EscapeString(repo))
	fmt.Fprintf(&b, `<rect width="680" height="%d" rx="12" fill="#0f172a"/>`, height)
	fmt.Fprintf(&b, `<rect x="1" y="1" width="678" height="%d" rx="11" fill="none" stroke="#334155" stroke-width="1"/>`, height-2)
	b.WriteString(`<g font-family="ui-sans-serif,system-ui,-apple-system,Segoe UI,Roboto,sans-serif">`)
	fmt.Fprintf(&b, `<text x="24" y="34" fill="#f8fafc" font-size="16" font-weight="700">Nomos Multi-Agent Discipline Bake-Off</text>`)
	fmt.Fprintf(&b, `<text x="24" y="54" fill="#94a3b8" font-size="12">repo: %s · 1st-pass yield: %.1f%% · shims caught: %d · total blocked: %d</text>`,
		html.EscapeString(repo), overallPct, totalShims, totalBlocked)
	b.WriteString(`<line x1="24" y1="68" x2="656" y2="68" stroke="#1e293b" stroke-width="1"/>`)
	b.WriteString(`<text x="24" y="88" fill="#64748b" font-size="11" font-weight="600">AGENT</text>`)
	b.WriteString(`<text x="190" y="88" fill="#64748b" font-size="11" font-weight="600">1ST-PASS YIELD</text>`)
	b.WriteString(`<text x="430" y="88" fill="#64748b" font-size="11" font-weight="600">CYCLES</text>`)
	b.WriteString(`<text x="505" y="88" fill="#64748b" font-size="11" font-weight="600">SHIMS</text>`)
	b.WriteString(`<text x="590" y="88" fill="#64748b" font-size="11" font-weight="600">SCORE</text>`)
	if len(agents) == 0 {
		b.WriteString(`<text x="24" y="124" fill="#94a3b8" font-size="13">No per-agent verification telemetry recorded yet.</text>`)
	} else {
		for idx, row := range agents {
			writeSVGRow(&b, 106+idx*38, row)
		}
	}
	b.WriteString(`</g></svg>`)
	return b.String()
}

func writeSVGRow(b *strings.Builder, y int, row AgentDisciplineRow) {
	barMaxW := 180.0
	barW := int((row.FirstPassYieldPct / 100.0) * barMaxW)
	if barW < 0 {
		barW = 0
	}
	if barW > int(barMaxW) {
		barW = int(barMaxW)
	}
	barColor := scoreColorHex(row.DisciplineScore)
	fmt.Fprintf(b, `<text x="24" y="%d" fill="#e2e8f0" font-size="13" font-weight="600">%s</text>`, y+14, html.EscapeString(row.DisplayName))
	fmt.Fprintf(b, `<rect x="190" y="%d" width="180" height="12" rx="6" fill="#1e293b"/>`, y+4)
	if barW > 0 {
		fmt.Fprintf(b, `<rect x="190" y="%d" width="%d" height="12" rx="6" fill="%s"/>`, y+4, barW, barColor)
	}
	fmt.Fprintf(b, `<text x="378" y="%d" fill="#cbd5e1" font-size="12">%.0f%%</text>`, y+14, row.FirstPassYieldPct)
	fmt.Fprintf(b, `<text x="435" y="%d" fill="#cbd5e1" font-size="12">%.1fx</text>`, y+14, row.MeanCyclesToGreen)
	fmt.Fprintf(b, `<text x="515" y="%d" fill="#f87171" font-size="12">%d</text>`, y+14, row.ShimInterceptions)
	fmt.Fprintf(b, `<rect x="586" y="%d" width="58" height="22" rx="6" fill="%s"/>`, y-2, barColor)
	fmt.Fprintf(b, `<text x="615" y="%d" fill="#0f172a" font-size="12" font-weight="700" text-anchor="middle">%d/100</text>`, y+13, row.DisciplineScore)
}

func scoreColorHex(score int) string {
	switch {
	case score >= 80:
		return "#10b981"
	case score >= 60:
		return "#38bdf8"
	case score >= 40:
		return "#f59e0b"
	default:
		return "#f87171"
	}
}
