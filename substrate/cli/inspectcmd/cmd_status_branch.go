package inspectcmd

import (
	"fmt"
	"html"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

const (
	isolationModeNone    = "none"
	stealthMarkerToken   = "# Nomos Local Stealth Trial Start"
	ciNudgeMinCommits    = 3
	rungStealthTrial     = 1
	rungBranchGuard      = 2
	rungCIPRProofs       = 3
	rungStrictOrWorktree = 4
	trunkSwitchCmd       = "git switch -c feat/<topic>"
	trunkSwitchSummary   = "Create a feature branch off protected trunk before editing"
)

func enrichBranchGuardStatus(r *StatusReport, repoRoot string, isWorktree bool) {
	if !isWorktree && !isExistingFile(filepath.Join(repoRoot, constants.FileNomosYAML)) {
		r.IsolationMode = isolationModeNone
		r.NextActions = zeroInitNextActions()
		return
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || cfg == nil {
		return
	}
	mode := cfg.Governance.Boundary.EffectiveIsolationMode()
	r.IsolationMode = mode
	r.ShadowMode = cfg.Governance.Boundary.ShadowMode
	r.StrictMode = cfg.Governance.QualityGates.StrictMode
	if sum, sErr := mem.QueryShieldSummary(repoRoot); sErr == nil && sum != nil {
		r.Shield = sum
	}
	if mode != config.IsolationModeBranch || isWorktree {
		return
	}
	r.StealthLocal = fileContainsToken(filepath.Join(repoRoot, constants.DirGit, "info", "exclude"), stealthMarkerToken)
	r.HooksInstalled = fileContainsToken(filepath.Join(repoRoot, constants.DirGit, "hooks", "pre-commit"), "Nomos")
	r.WiredAgents = detectStatusWiredAgents(repoRoot)
	r.CIEnabled = isExistingFile(filepath.Join(repoRoot, ".github", "workflows", "nomos-verify.yml")) ||
		fileContainsToken(filepath.Join(repoRoot, ".gitlab-ci.yml"), "nomos verify")
	if manifest, mErr := xray.LoadBaselineManifest(repoRoot); mErr == nil && manifest != nil {
		r.HasBaseline, r.BaselineScore, r.BaselineGrade = true, manifest.HangoverScore, manifest.Grade
	}
	r.GraduationRung, r.GraduationName, r.NextActions = computeBranchGraduation(r, cfg.DefaultBranch)
}

func fileContainsToken(path, token string) bool {
	raw, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(raw), token)
}

func isExistingFile(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func detectStatusWiredAgents(repoRoot string) []string {
	checks := []struct{ name, rel string }{
		{"claude", filepath.Join(".claude", "settings.json")},
		{"cursor", filepath.Join(".cursor", "hooks.json")},
		{"opencode", filepath.Join(".opencode", "plugins", "nomos.ts")},
		{"gemini", filepath.Join(".gemini", "settings.json")},
		{"agy", filepath.Join(".agents", "hooks.json")},
		{"vscode", filepath.Join(initcmd.VSCodeHooksDirToken, initcmd.VSCodeHooksSubdirToken, initcmd.VSCodeHooksFileName)},
	}
	var wired []string
	for _, c := range checks {
		if isExistingFile(filepath.Join(repoRoot, c.rel)) {
			wired = append(wired, c.name)
		}
	}
	return wired
}

func computeBranchGraduation(r *StatusReport, defaultBranch string) (int, string, []types.ActionAffordance) {
	if r.ShadowMode {
		return rungStealthTrial, "Shadow Audit", []types.ActionAffordance{
			{Command: "nomos init", Summary: "Promote from 7-day passive shadow audit to fail-closed Branch Guard enforcement"},
			{Command: "nomos xray .", Summary: "Inspect current repository structural hotspots and AI Hangover Score"},
		}
	}
	clean := strings.TrimSpace(r.ActiveBranch)
	onTrunk := clean == "" || clean == "HEAD" || workspace.IsProtectedBranch(clean) ||
		(defaultBranch != "" && strings.EqualFold(clean, strings.TrimSpace(defaultBranch)))

	if r.StrictMode {
		return rungStrictOrWorktree, "Strict", prependTrunkAction(onTrunk, trunkSwitchSummary,
			types.ActionAffordance{Command: "nomos init --worktrees", Summary: "Optional: scale up to parallel isolated agent worktrees when running concurrent agents"})
	}
	if r.StealthLocal {
		return rungStealthTrial, "Stealth Trial", prependTrunkAction(onTrunk, "Switch off protected trunk so your agent can edit freely under Branch Guard",
			types.ActionAffordance{Command: "nomos init", Summary: "Promote from local stealth trial to shared repository governance when ready"})
	}
	if r.CIEnabled {
		nudge := types.ActionAffordance{Command: "nomos xray .", Summary: "Track structural debt progress toward Grade A before enabling --strict"}
		if !r.HasBaseline || r.BaselineScore == 0 || strings.HasPrefix(strings.ToUpper(r.BaselineGrade), "A") {
			nudge = types.ActionAffordance{Command: "nomos init --strict", Summary: "Grade A achieved - promote nomos.yaml to full strict mode"}
		}
		return rungCIPRProofs, "CI PR Proofs", prependTrunkAction(onTrunk, trunkSwitchSummary, nudge,
			types.ActionAffordance{Command: "nomos init --worktrees", Summary: "Optional: graduate to isolated parallel multi-agent git worktrees"})
	}
	verifiedCommits := 0
	if r.Shield != nil {
		verifiedCommits = r.Shield.VerifiedCommits
	}
	next := types.ActionAffordance{Command: "nomos verify", Summary: "Verify touched files on your active branch (0 LLM tokens)"}
	if verifiedCommits >= ciNudgeMinCommits {
		next = types.ActionAffordance{
			Command: "nomos init --ci",
			Summary: fmt.Sprintf("%d verified commits complete - graduate to zero-trust CI PR proofs & SARIF", verifiedCommits),
		}
	}
	return rungBranchGuard, "Branch Guard", prependTrunkAction(onTrunk, trunkSwitchSummary, next)
}

func prependTrunkAction(onTrunk bool, summary string, followUps ...types.ActionAffordance) []types.ActionAffordance {
	var actions []types.ActionAffordance
	if onTrunk {
		actions = append(actions, types.ActionAffordance{Command: trunkSwitchCmd, Summary: summary})
	}
	return append(actions, followUps...)
}

func zeroInitNextActions() []types.ActionAffordance {
	return []types.ActionAffordance{
		{Command: "nomos xray .", Summary: "Run a 5-second read-only codebase health and structural hotspot scan (0 writes)"},
		{Command: "nomos verify --pr", Summary: "Generate a deterministic gate and SHA-256 PR proof receipt on this branch"},
		{Command: "nomos init --local", Summary: "Start a zero-footprint local stealth trial (.git/info/exclude, clean git status)"},
		{Command: "nomos init", Summary: "Enable shared Branch Guard with automatic legacy baseline ratchet"},
	}
}

func renderZeroInitStatusReport(out io.Writer, r *StatusReport) {
	fmt.Fprintln(out, tui.RenderBrandTitle("Nomos Zero-Init Status"))
	fmt.Fprintln(out, tui.KvLine("Governance Mode", 16, tui.UiBoldValueStyle.Render("Uninitialized (Zero-Init Read-Only)")))
	if r.Project != "" {
		fmt.Fprintln(out, tui.KvLine("Project Scope", 16, tui.UiBoldValueStyle.Render(r.Project)))
	}
	fmt.Fprintln(out, tui.KvLine("Active Branch", 16, tui.UiBoldValueStyle.Render(r.ActiveBranch)))
	fmt.Fprintln(out, tui.KvLine("Plug-In Seams", 16, tui.UiMutedStyle.Render("nomos xray --json · nomos verify --pr --json · nomos mcp")))
	tui.RenderNextActions(out, r.NextActions)
}

func renderBranchGuardStatusReport(out io.Writer, r *StatusReport) {
	fmt.Fprintln(out, tui.RenderBrandTitle("Nomos Branch Guard Status"))
	posture := "Ratchet"
	if r.ShadowMode {
		posture = "Passive Shadow Audit"
	} else if r.StrictMode {
		posture = "Strict"
	}
	govLabel := fmt.Sprintf("Branch Guard (%s)", posture)
	if r.StealthLocal {
		govLabel = fmt.Sprintf("Branch Guard (Local Stealth · %s)", posture)
	}
	fmt.Fprintln(out, tui.KvLine("Governance Mode", 16, tui.UiBoldValueStyle.Render(govLabel)))
	if r.Project != "" {
		fmt.Fprintln(out, tui.KvLine("Project Scope", 16, tui.UiBoldValueStyle.Render(r.Project)))
	}
	branchState := fmt.Sprintf("%s %s", tui.UiSuccessStyle.Render(r.ActiveBranch), tui.UiMutedStyle.Render("(feature branch ready)"))
	if workspace.IsProtectedBranch(r.ActiveBranch) {
		branchState = fmt.Sprintf("%s %s", tui.UiWarnStyle.Render(r.ActiveBranch), tui.UiMutedStyle.Render("(protected trunk - switch to feat/* to edit)"))
	}
	fmt.Fprintln(out, tui.KvLine("Active Branch", 16, branchState))

	hookBadge := tui.UiWarnStyle.Render("MISSING")
	if r.HooksInstalled {
		hookBadge = tui.UiSuccessStyle.Render("ACTIVE")
	}
	agents := "none (pass --agents to wire)"
	if len(r.WiredAgents) > 0 {
		agents = strings.Join(r.WiredAgents, ", ")
	}
	fmt.Fprintln(out, tui.KvLine("Defense Hooks", 16, fmt.Sprintf("%s · %s %s", hookBadge, tui.UiMutedStyle.Render("Agents:"), tui.UiValueStyle.Render(agents))))
	fmt.Fprintln(out, tui.KvLine("Shield Score", 16, formatShieldScoreLine(r.Shield)))
	if r.ShadowMode {
		fmt.Fprintln(out, tui.KvLine("7-Day Bleed Rate", 16, formatShadowBleedDigest(r.Shield)))
	}
	if r.HasBaseline {
		fmt.Fprintln(out, tui.KvLine("Day-0 Baseline", 16, fmt.Sprintf("%d/100 %s %s", r.BaselineScore,
			tui.RenderXrayGradeBadge(r.BaselineGrade), tui.UiMutedStyle.Render("(Day-0 anchor - 0 grandfathered files fail)"))))
	}
	fmt.Fprintln(out, tui.KvLine("Graduation", 16, formatGraduationLadder(r.GraduationRung)))
	tui.RenderNextActions(out, r.NextActions)
}

func formatShieldCategoryParts(sum *mem.ShieldSummary) []string {
	order := []struct{ key, label string }{
		{mem.ShieldCategoryAntiCheat, "anti-cheat"},
		{mem.ShieldCategorySecurityAirlock, "security"},
		{mem.ShieldCategoryTrunkGuard, "trunk"},
		{mem.ShieldCategoryStructuralRatchet, "ratchet"},
		{mem.ShieldCategoryStopGuard, "stop-guard"},
	}
	var parts []string
	for _, item := range order {
		if n := sum.CategoryCounts[item.key]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, item.label))
		}
	}
	return parts
}

func formatShieldScoreLine(sum *mem.ShieldSummary) string {
	if sum == nil {
		return tui.UiMutedStyle.Render("0 shortcuts blocked · 0 verified commits · 0 lessons")
	}
	parts := formatShieldCategoryParts(sum)
	blocked := fmt.Sprintf("%s shortcut(s) blocked", tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", sum.ShortcutsBlocked)))
	if sum.BlockedLast30Days > 0 && sum.BlockedLast30Days != sum.ShortcutsBlocked {
		parts = append(parts, fmt.Sprintf("%d in 30d", sum.BlockedLast30Days))
	}
	if len(parts) > 0 {
		blocked += " " + tui.UiMutedStyle.Render("("+strings.Join(parts, ", ")+")")
	}
	line := fmt.Sprintf("%s · %s verified commit(s) · %s lesson(s)",
		blocked, tui.UiSuccessStyle.Render(fmt.Sprintf("%d", sum.VerifiedCommits)), tui.UiSubstrateStyle.Render(fmt.Sprintf("%d", sum.DistilledLessons)))
	if sum.MnemeDeflections > 0 {
		line += fmt.Sprintf(" · %s deflection(s)", tui.UiSuccessStyle.Render(fmt.Sprintf("%d", sum.MnemeDeflections)))
	}
	return line
}

func formatShadowBleedDigest(sum *mem.ShieldSummary) string {
	if sum == nil || sum.BlockedLast7Days == 0 {
		return tui.UiMutedStyle.Render("0 unblocked issues observed in 7d (passive shadow audit active)")
	}
	parts := formatShieldCategoryParts(sum)
	detail := ""
	if len(parts) > 0 {
		detail = " (" + strings.Join(parts, ", ") + ")"
	}
	return fmt.Sprintf("%s%s -> %s",
		tui.UiWarnStyle.Render(fmt.Sprintf("%d unblocked shortcut(s) leaked in 7d", sum.BlockedLast7Days)),
		tui.UiMutedStyle.Render(detail),
		tui.UiCommandStyle.Render("run 'nomos init' to enforce"))
}

func formatGraduationLadder(currentRung int) string {
	rungs := []struct {
		num   int
		label string
	}{
		{rungStealthTrial, "[1] Stealth"},
		{rungBranchGuard, "[2] Branch Guard"},
		{rungCIPRProofs, "[3] CI PR Proofs"},
		{rungStrictOrWorktree, "[4] Strict/Worktrees"},
	}
	parts := make([]string, 0, len(rungs))
	for _, r := range rungs {
		switch {
		case r.num == currentRung:
			parts = append(parts, tui.UiSuccessStyle.Render(r.label+"*"))
		case r.num < currentRung:
			parts = append(parts, tui.UiValueStyle.Render(r.label))
		default:
			parts = append(parts, tui.UiMutedStyle.Render(r.label))
		}
	}
	return strings.Join(parts, tui.UiMutedStyle.Render(" -> "))
}

func validateStatusOutputFlags(jsonOutput, badgeOutput, badgeSVGOutput bool) error {
	count := 0
	for _, set := range []bool{jsonOutput, badgeOutput, badgeSVGOutput} {
		if set {
			count++
		}
	}
	if count > 1 {
		return types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine --json, --badge, and --badge-svg on nomos status").
			WithRemedy("specify at most one output format (--json, --badge, or --badge-svg)")
	}
	return nil
}

func formatShieldBadgeValue(sum *mem.ShieldSummary) (string, string) {
	if sum == nil || sum.ShortcutsBlocked == 0 {
		return "active · 0 shortcuts", "#0ea5e9"
	}
	return fmt.Sprintf("%d shortcuts blocked", sum.ShortcutsBlocked), "#10b981"
}

// FormatShieldBadgeMarkdown returns a shareable Shields.io Markdown Shield effectiveness badge (#ShieldSummary).
func FormatShieldBadgeMarkdown(sum *mem.ShieldSummary) string {
	value, hexColor := formatShieldBadgeValue(sum)
	encoded := url.PathEscape(strings.ReplaceAll(value, "-", "--"))
	color := strings.TrimPrefix(hexColor, "#")
	return fmt.Sprintf("[![Nomos Shield](https://img.shields.io/badge/Nomos_Shield-%s-%s?style=flat-square)](https://github.com/mgantlett/nomos)", encoded, color)
}

// FormatShieldBadgeSVG renders a deterministic standalone flat-square SVG Shield effectiveness badge (#ShieldSummary).
func FormatShieldBadgeSVG(sum *mem.ShieldSummary) string {
	label := "Nomos Shield"
	value, color := formatShieldBadgeValue(sum)
	leftW := 94
	rightW := len(value)*7 + 16
	totalW := leftW + rightW
	leftCenter := leftW * 5
	rightCenter := (leftW + rightW/2) * 10
	escVal := html.EscapeString(value)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s">`+
		`<title>%s: %s</title>`+
		`<g shape-rendering="crispEdges"><rect width="%d" height="20" fill="#1e293b"/><rect x="%d" width="%d" height="20" fill="%s"/></g>`+
		`<g fill="#fff" text-anchor="middle" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" text-rendering="geometricPrecision" font-size="110">`+
		`<text x="%d" y="140" transform="scale(.1)">%s</text><text x="%d" y="140" transform="scale(.1)">%s</text></g></svg>`,
		totalW, label, escVal, label, escVal, leftW, leftW, rightW, color, leftCenter, label, rightCenter, escVal)
}
