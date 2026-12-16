package cli

import (
	"encoding/json"
	"fmt"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"os"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/telemetry"
	"github.com/spf13/cobra"
)

// NewHandshakeCmd constructs the canonical 'nomos handshake' command.
func NewHandshakeCmd() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "handshake",
		Short: i18n.T("handshake.short"),
		Long: `Run on session boot to initialize state, sync protocols, and receive dynamic
Just-In-Time (JIT) Phase Invariant Envelopes under indirect control.`,
		Example: tui.HelpHandshakeExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			repoRoot, err := os.Getwd()
			if err != nil {
				return types.NewNomosError(types.ErrCodeBoundary, "failed resolving working directory: %v", err)
			}

			hookRoot := repoRoot
			if pr, pErr := workspace.FindRepoRoot(repoRoot); pErr == nil {
				hookRoot = pr
			}

			installed, hErr := workspace.EnsureHooksInstalled(hookRoot)
			if hErr != nil {
				return hErr
			}

			runAutomaticSubstrateMaintenance(hookRoot, false)
			telemetry.RecordWorkflowInvocationSafe("", "wf-handshake", "Nomos Handshake", "human_workflow")

			event, sErr := handshake.SynthesizeDynamicHandshake(repoRoot)
			if sErr != nil {
				return sErr
			}

			if jsonOutput {
				data, mErr := json.MarshalIndent(event, "", "  ")
				if mErr != nil {
					return types.NewNomosError(types.ErrCodeCore, "failed marshaling handshake JSON: %v", mErr)
				}
				fmt.Println(string(data))
				return nil
			}

			renderHandshakeBanner(event, installed, hookRoot)
			if alert := hookcmd.EvaluateSessionStartIngressPreflight(hookRoot); alert != "" {
				fmt.Println()
				fmt.Println(alert)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output handshake event in machine-readable JSON format")
	return cmd
}

func renderHandshakeBanner(event *handshake.HandshakeEvent, installed bool, hookRoot string) {
	if hookcmd.ResolveAdvisoryStyle("", "NOMOS_ADVISORY_STYLE") == hookcmd.AdvisoryStyleTerse {
		hookcmd.RenderCompactHandshakeBanner(event)
		return
	}
	if event != nil && !event.StrictMode && event.BrownfieldTopology != nil {
		renderBrownfieldHandshakeBanner(event, event.BrownfieldTopology, hookRoot)
		return
	}
	hookMsg := i18n.T("handshake.hooks_verified")
	if installed {
		hookMsg = i18n.T("handshake.hooks_installed")
	}

	fmt.Println(tui.RenderBrandTitle(i18n.T("handshake.title")))
	fmt.Println(tui.KvLine(i18n.T("handshake.active_repo"), 17, tui.UiBoldValueStyle.Render(event.Repository)))
	fmt.Println(tui.KvLine(i18n.T("handshake.workstation_seat"), 17, tui.UiValueStyle.Render(event.Seat)))
	renderHandshakePhaseAndLease(event)
	renderHandshakeGhostWorktrees(event)

	if installed {
		fmt.Println(tui.KvLine("Defense Hooks", 17, tui.UiSuccessStyle.Render(hookMsg)))
	} else {
		fmt.Println(tui.KvLine("Defense Hooks", 17, tui.StyleSemanticBadge(hookMsg)))
	}
	if event.DatabasesHealthy {
		fmt.Println(tui.KvLine("Database Health", 17, tui.StyleSemanticBadge("HEALTHY")))
	} else {
		fmt.Println(tui.KvLine("Database Health", 17, tui.StyleSemanticBadge("UNHEALTHY")))
	}
	fmt.Println(tui.KvLine("DoD Quality Gates", 17, fmt.Sprintf("%s deterministic gates active",
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", event.GateCount)))))
	renderHandshakeShieldPosture(event)
	fmt.Println(tui.KvLine("Ready Wavefront", 17, formatHandshakeWavefront(event.ReadyWavefront)))
	renderHandshakePeerClaims(hookRoot, event.ActiveTask)
	if len(event.Directives) > 0 {
		dirVal := fmt.Sprintf("%s active %s",
			tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", len(event.Directives))),
			tui.UiMutedStyle.Render("("+strings.Join(event.Directives, ", ")+")"))
		fmt.Println(tui.KvLine("JIT Directives", 17, dirVal))
	}
	renderHandshakeAutoArmedSurfaces(event.AutoArmedSurfaces)
	renderHandshakeUpdateAndDriftAdvisories(hookRoot)
	renderHandshakeMnemeTelemetry(event)
	tui.RenderNextActions(os.Stdout, event.NextActions)
}

func renderHandshakeShieldPosture(event *handshake.HandshakeEvent) {
	if event == nil || event.Shield == nil {
		return
	}
	s := event.Shield
	if s.ShortcutsBlocked == 0 && s.VerifiedCommits == 0 && s.DistilledLessons == 0 && s.MnemeDeflections == 0 {
		return
	}
	val := fmt.Sprintf("%s shortcut(s) blocked · %s verified commit(s) · %s lesson(s)",
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", s.ShortcutsBlocked)),
		tui.UiSuccessStyle.Render(fmt.Sprintf("%d", s.VerifiedCommits)),
		tui.UiSubstrateStyle.Render(fmt.Sprintf("%d", s.DistilledLessons)))
	if s.MnemeDeflections > 0 {
		val += fmt.Sprintf(" · %s deflection(s)", tui.UiSuccessStyle.Render(fmt.Sprintf("%d", s.MnemeDeflections)))
	}
	fmt.Println(tui.KvLine("Shield Posture", 17, val))
}

func renderHandshakePhaseAndLease(event *handshake.HandshakeEvent) {
	if event.ActiveTask == "" {
		phaseVal := fmt.Sprintf("%s %s",
			tui.StyleSemanticBadge(string(event.Phase)),
			tui.UiMutedStyle.Render("(Trunk baseline)"))
		fmt.Println(tui.KvLine("Workspace Phase", 17, phaseVal))
		renderHandshakeActiveWorktrees(event.ActiveWorktrees)
		return
	}
	phaseVal := fmt.Sprintf("%s %s",
		tui.StyleSemanticBadge(string(event.Phase)),
		tui.UiMutedStyle.Render("(Task: "+tui.StyleTaskKey(event.ActiveTask)+")"))
	fmt.Println(tui.KvLine("Workspace Phase", 17, phaseVal))
	renderHandshakeActiveWorktrees(event.ActiveWorktrees)
	if event.TokenID != "" {
		leaseVal := fmt.Sprintf("%s %s",
			tui.UiCommandStyle.Render(event.TokenID),
			tui.UiMutedStyle.Render(fmt.Sprintf("[Budget: %d, Used: %d]", event.StepBudget, event.TokensUsed)))
		fmt.Println(tui.KvLine("CapBAC Lease", 17, leaseVal))
	}
}

func renderHandshakeActiveWorktrees(keys []string) {
	if len(keys) == 0 {
		return
	}
	styled := make([]string, 0, len(keys))
	for _, k := range keys {
		styled = append(styled, tui.StyleTaskKey(k))
	}
	val := fmt.Sprintf("[%s] %s",
		strings.Join(styled, ", "),
		tui.UiMutedStyle.Render("(isolated - safe to run parallel tasks)"))
	fmt.Println(tui.KvLine("Active Worktrees", 17, val))
}

func renderHandshakeGhostWorktrees(event *handshake.HandshakeEvent) {
	if event == nil {
		return
	}
	if len(event.PrunedGhostWorktrees) > 0 {
		fmt.Println(tui.KvLine("Ghost Worktrees", 17, tui.UiSuccessStyle.Render(fmt.Sprintf("auto-pruned %d empty dir(s): %s", len(event.PrunedGhostWorktrees), strings.Join(event.PrunedGhostWorktrees, ", ")))))
	}
	if len(event.GhostWorktrees) > 0 {
		fmt.Println(tui.KvLine("Ghost Worktree Warn", 17, tui.UiWarnStyle.Render(fmt.Sprintf("%d dir(s) lacking .git (%s) -> run 'nomos task prune'", len(event.GhostWorktrees), strings.Join(event.GhostWorktrees, ", ")))))
	}
}

func renderHandshakeUpdateAndDriftAdvisories(hookRoot string) {
	binPath, err := initcmd.ResolveCurrentBinaryPath()
	if err != nil {
		binPath = ""
	}
	if updNotice := initcmd.RefreshAndFormatUpdateNotice(RootCmdVersion, binPath, time.Now()); updNotice != "" {
		fmt.Println(tui.KvLine("Update Available", 17, tui.UiWarnStyle.Render(updNotice)))
	}
	if driftNotice := initcmd.FormatWorkspaceDriftNotice(hookRoot); driftNotice != "" {
		fmt.Println(tui.KvLine("Contract Sync", 17, tui.UiWarnStyle.Render(driftNotice)))
	}
}

func formatHandshakeWavefront(keys []string) string {
	if len(keys) == 0 {
		return tui.UiMutedStyle.Render("[None]")
	}
	styled := make([]string, 0, len(keys))
	for _, k := range keys {
		styled = append(styled, tui.StyleTaskKey(k))
	}
	return fmt.Sprintf("[%s] %s",
		strings.Join(styled, ", "),
		tui.UiMutedStyle.Render(fmt.Sprintf("(%d task(s))", len(keys))))
}

// renderHandshakeMnemeTelemetry prints stale spec obligations, 1-hop AST blast radius, and Mneme recall blocks.
func renderHandshakeMnemeTelemetry(event *handshake.HandshakeEvent) {
	if len(event.StaleObligations) > 0 {
		fmt.Println(tui.KvLine("Stale Obligations", 17, tui.UiWarnStyle.Render(fmt.Sprintf("! %d spec(s) modified since last SUB-* verification receipt", len(event.StaleObligations)))))
		for _, s := range event.StaleObligations {
			fmt.Printf("    %s %s %s\n", tui.UiWarnStyle.Render("!"), tui.UiValueStyle.Render(s.SpecPath), tui.UiMutedStyle.Render("(last verified by "+s.LastVerifiedBy+")"))
		}
	}
	if len(event.ImpactSummary) > 0 {
		fmt.Println(tui.KvLine("1-Hop Impact Map", 17, fmt.Sprintf("%d modified source target(s)", len(event.ImpactSummary))))
		for _, item := range event.ImpactSummary {
			fmt.Printf("    %s %s\n", tui.UiSubstrateStyle.Render("•"), tui.UiValueStyle.Render(item))
		}
	}
	renderHandshakeRecallSection("Repo Axioms", fmt.Sprintf("%d architectural axiom(s) active", len(event.RepoAxioms)), "•", event.RepoAxioms, false)
	renderHandshakeRecallSection("Learned Pitfalls", tui.UiWarnStyle.Render(fmt.Sprintf("%d distilled repo trap(s) active", len(event.LearnedPitfalls))), "!", event.LearnedPitfalls, false)
	renderHandshakeRecallSection("Verified Patterns", fmt.Sprintf("%d structural blueprint(s) active", len(event.VerifiedPatterns)), "•", event.VerifiedPatterns, true)
	renderHandshakeRecallSection("Tier B Candidates", tui.UiIntentStyle.Render(fmt.Sprintf("%d recurring invariant(s) ready for nomos.yaml", len(event.GraduationCandidates))), "•", event.GraduationCandidates, true)
}

func renderHandshakeAutoArmedSurfaces(surfaces []string) {
	if len(surfaces) == 0 {
		return
	}
	fmt.Println(tui.KvLine("Auto-Armed Surfaces", 19, tui.UiValueStyle.Render(strings.Join(surfaces, ", "))))
}

// renderHandshakeRecallSection prints a non-empty Mneme recall section with a uniform bullet icon.
func renderHandshakeRecallSection(title, summary, icon string, items []string, muted bool) {
	if len(items) == 0 {
		return
	}
	fmt.Println(tui.KvLine(title, 17, summary))
	style := tui.UiValueStyle
	if muted {
		style = tui.UiMutedStyle
	}
	for _, entry := range items {
		fmt.Printf("    %s %s\n", icon, style.Render(entry))
	}
}

func renderBrownfieldHandshakeBanner(event *handshake.HandshakeEvent, bf *handshake.BrownfieldTopologyBrief, hookRoot string) {
	fmt.Println(tui.RenderBrandTitle("Nomos Brownfield Session Handshake"))
	fmt.Println(tui.KvLine("Active Repository", 17, tui.UiBoldValueStyle.Render(event.Repository)))
	if event.ActiveTask != "" {
		phaseVal := fmt.Sprintf("%s %s",
			tui.StyleSemanticBadge(string(event.Phase)),
			tui.UiMutedStyle.Render("(Task: "+tui.StyleTaskKey(event.ActiveTask)+")"))
		fmt.Println(tui.KvLine("Workspace Phase", 17, phaseVal))
	} else {
		phaseVal := fmt.Sprintf("%s %s",
			tui.StyleSemanticBadge(string(event.Phase)),
			tui.UiMutedStyle.Render("(Trunk baseline)"))
		fmt.Println(tui.KvLine("Workspace Phase", 17, phaseVal))
	}
	renderHandshakeActiveWorktrees(event.ActiveWorktrees)
	govVal := fmt.Sprintf("BROWNFIELD (scope=%s, tdd=%s, cov=%s, %d gates)",
		handshake.EffectiveBriefScope(bf), bf.TDDMode, bf.CoverageMode, event.GateCount)
	fmt.Println(tui.KvLine("Governance Mode", 17, tui.UiBoldValueStyle.Render(govVal)))
	for _, item := range handshake.BuildBrownfieldTopologyPairs(bf) {
		fmt.Println(tui.KvLine(item.Label, 17, tui.UiValueStyle.Render(item.Value)))
	}
	renderHandshakeAutoArmedSurfaces(event.AutoArmedSurfaces)
	renderHandshakeUpdateAndDriftAdvisories(hookRoot)
	renderHandshakeMnemeTelemetry(event)
	tui.RenderNextActions(os.Stdout, event.NextActions)
}
