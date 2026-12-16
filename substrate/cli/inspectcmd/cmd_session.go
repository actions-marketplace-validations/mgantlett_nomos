package inspectcmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/session"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/session/scorecard"
	"github.com/spf13/cobra"
)

// writeIndentedJSON marshals v as indented JSON and writes a trailing newline to out.
func writeIndentedJSON(out io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return types.NewNomosError(types.ErrCodeCore, "failed marshaling JSON: %v", err)
	}
	_, wErr := fmt.Fprintln(out, string(data))
	return wErr
}

// nonEmptyOr returns trimmed val when non-empty, otherwise fallback.
func nonEmptyOr(val, fallback string) string {
	if trimmed := strings.TrimSpace(val); trimmed != "" {
		return trimmed
	}
	return fallback
}

// bindSessionFlags registers shared --brain, optional --root, and --json flags on cmd.
func bindSessionFlags(cmd *cobra.Command, brainDir, repoRoot *string, jsonOutput *bool) {
	cmd.Flags().StringVarP(brainDir, "brain", "b", "", "Session storage or brain directory path override")
	if repoRoot != nil {
		cmd.Flags().StringVarP(repoRoot, "root", "r", "", "Repository root directory path override")
	}
	cmd.Flags().BoolVar(jsonOutput, tui.FlagNameJSON, false, "Output in machine-readable JSON format")
}

// NewSessionCmd constructs the canonical 'nomos session' command group.
func NewSessionCmd() *cobra.Command {
	sessionCmd := &cobra.Command{
		Use:   "session",
		Short: "Manage Tier 1 agent conversation sessions and operator identity labels",
		Long: `Manage Tier 1 agent conversation sessions, name tags, and metadata contracts.
Enables operators to tag and rename sessions so fleet and dashboard views
can distinguish active mission contexts across AGY-IDE, AGY-CLI, Claude Code, and OpenCode.`,
		Example: tui.HelpSessionExample,
	}

	sessionCmd.AddCommand(
		newSessionNameCmd(),
		newSessionListCmd(),
		newSessionVisualCmd(),
		newSessionShowCmd(),
		newSessionExportCmd(),
		newSessionScorecardCmd(),
	)
	return sessionCmd
}

func newSessionListCmd() *cobra.Command {
	var brainDir string
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List discovered agent conversation sessions and their metadata",
		Long:    tui.HelpSessionListLong,
		Example: tui.HelpSessionListExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			sessions, err := session.DiscoverSessions(brainDir, "")
			if err != nil {
				return types.NewNomosError(types.ErrCodeBoundary, "failed discovering sessions: %v", err)
			}
			if jsonOutput {
				return writeIndentedJSON(os.Stdout, sessions)
			}
			renderSessionListTable(sessions)
			return nil
		},
	}
	bindSessionFlags(cmd, &brainDir, nil, &jsonOutput)
	return cmd
}

func newSessionVisualCmd() *cobra.Command {
	var brainDir, repoRoot string
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:     "visual",
		Short:   "Generate Mermaid visual topology of active agent sessions",
		Long:    tui.HelpSessionVisualLong,
		Example: tui.HelpSessionVisualExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			sessions, err := session.DiscoverSessions(brainDir, repoRoot)
			if err != nil {
				return types.NewNomosError(types.ErrCodeBoundary, "failed discovering sessions: %v", err)
			}
			mermaid := session.GenerateMermaidVisual(sessions)
			if jsonOutput {
				return writeIndentedJSON(os.Stdout, session.SessionVisualGraph{Mermaid: mermaid, Sessions: sessions})
			}
			fmt.Println(mermaid)
			return nil
		},
	}
	bindSessionFlags(cmd, &brainDir, &repoRoot, &jsonOutput)
	return cmd
}

func newSessionShowCmd() *cobra.Command {
	var brainDir, repoRoot string
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:     "show [SESSION_ID]",
		Short:   "Deeply inspect an agent conversation session, events timeline, and Sentinel scorecard",
		Long:    tui.HelpSessionShowLong,
		Example: tui.HelpSessionShowExample,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			explicitID := ""
			if len(args) > 0 {
				explicitID = args[0]
			}
			sessionID, err := resolveSessionTargetID(brainDir, repoRoot, explicitID)
			if err != nil {
				return err
			}
			detail, err := session.GetSessionDetail(brainDir, repoRoot, sessionID)
			if err != nil {
				return types.NewNomosError(types.ErrCodeCore, "failed inspecting session %q: %v", sessionID, err)
			}
			if jsonOutput {
				return writeIndentedJSON(os.Stdout, detail)
			}
			renderSessionDetailCard(detail)
			return nil
		},
	}
	bindSessionFlags(cmd, &brainDir, &repoRoot, &jsonOutput)
	return cmd
}

func newSessionNameCmd() *cobra.Command {
	var sessionID, brainDir string
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "name [NAME]",
		Short: "Assign a human-readable title or alias to an agent conversation session",
		Long: `Assign a human-readable title or alias to an agent conversation session.
If no session ID is specified via --id, the currently active session is auto-discovered.`,
		Example: tui.HelpSessionNameExample,
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := extractNameFromArgs(args)
			if name == "" {
				return types.NewNomosError(types.ErrCodeValidationFailed, "session title/name is required (e.g. nomos session name \"Mission Refactoring\")")
			}
			targetID, err := resolveSessionTargetID(brainDir, "", sessionID)
			if err != nil {
				return err
			}
			meta, err := session.SaveSessionName(brainDir, targetID, name)
			if err != nil {
				return types.NewNomosError(types.ErrCodeCore, "failed saving session metadata: %v", err)
			}
			if jsonOutput {
				return writeIndentedJSON(os.Stdout, meta)
			}
			renderSessionNamedCard(meta)
			return nil
		},
	}
	cmd.Flags().StringVarP(&sessionID, "id", "i", "", "Target conversation session ID (defaults to active session)")
	bindSessionFlags(cmd, &brainDir, nil, &jsonOutput)
	return cmd
}

func newSessionExportCmd() *cobra.Command {
	var brainDir, repoRoot string
	var limit int
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:     "export",
		Short:   "Export joined session trajectories, Sentinel PRM scores, receipts, and Mneme learnings",
		Long:    tui.HelpSessionExportLong,
		Example: tui.HelpSessionExportExample,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			records, err := session.ExportSessionDataset(brainDir, repoRoot, limit)
			if err != nil {
				return types.NewNomosError(types.ErrCodeBoundary, "failed exporting session dataset: %v", err)
			}
			out := cmd.OutOrStdout()
			if jsonOutput {
				return writeIndentedJSON(out, records)
			}
			for _, rec := range records {
				line, mErr := json.Marshal(rec)
				if mErr != nil {
					return types.NewNomosError(types.ErrCodeCore, "failed marshaling JSONL record: %v", mErr)
				}
				if _, wErr := fmt.Fprintln(out, string(line)); wErr != nil {
					return wErr
				}
			}
			return nil
		},
	}
	bindSessionFlags(cmd, &brainDir, &repoRoot, &jsonOutput)
	cmd.Flags().IntVarP(&limit, tui.FlagNameLimit, "n", 20, "Maximum number of sessions to export")
	return cmd
}

func resolveSessionTargetID(brainDir, repoRoot, explicitID string) (string, error) {
	if explicitID != "" {
		return explicitID, nil
	}
	discovered, err := session.DiscoverSessions(brainDir, repoRoot)
	if err != nil || len(discovered) == 0 {
		return "", types.NewNomosError(types.ErrCodeCore, "no active agent conversation sessions found")
	}
	return discovered[0].ID, nil
}

func extractNameFromArgs(args []string) string {
	var parts []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "name=") {
			return strings.TrimSpace(strings.Trim(strings.TrimPrefix(arg, "name="), "\"'"))
		}
		parts = append(parts, strings.Trim(arg, "\"'"))
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func renderSessionNamedCard(meta *session.SessionMetadata) {
	fmt.Println(tui.RenderBrandTitle("Nomos Session Renamed"))
	fmt.Println(tui.KvLine("Session ID", 10, tui.UiCommandStyle.Render(meta.ID)))
	fmt.Println(tui.KvLine("Title", 10, tui.UiBoldValueStyle.Render(meta.Name)))
	fmt.Println(tui.KvLine("Updated At", 10, tui.UiMutedStyle.Render(meta.UpdatedAt.Format(time.RFC3339))))
}

func renderSessionListTable(sessions []session.AgentSession) {
	fmt.Println(tui.RenderBrandTitle("Nomos Agent Conversation Sessions"))
	fmt.Printf("  %s %s %s %s %s\n",
		tui.PadStyled("SESSION ID", 38, tui.UiHeaderStyle),
		tui.PadStyled("AGENT TYPE", 20, tui.UiHeaderStyle),
		tui.PadStyled("STATUS", 10, tui.UiHeaderStyle),
		tui.PadStyled("LAST ACTIVE", 22, tui.UiHeaderStyle),
		tui.UiHeaderStyle.Render("SESSION NAME / TITLE"))
	fmt.Println(tui.UiRule(tui.RuleSession))

	for _, s := range sessions {
		nameStr := tui.UiValueStyle.Render(s.Name)
		if s.Name == "" {
			nameStr = tui.UiMutedStyle.Render("[unnamed]")
		}
		fmt.Printf("  %s %s %s %s %s\n",
			tui.PadStyled(s.ID, 38, tui.UiCommandStyle),
			tui.PadStyled(s.AgentType, 20, tui.UiWarnStyle),
			tui.StyleSemanticBadgeWidth(s.Status, 10),
			tui.PadStyled(s.LastActiveAt.Format("2006-01-02 15:04:05"), 22, tui.UiMutedStyle),
			nameStr)
	}
}

func renderSessionDetailCard(detail *session.SessionDetail) {
	fmt.Println(tui.RenderBrandTitle("Nomos Agent Session Inspection"))
	fmt.Println(tui.KvLine("Session ID", 12, tui.UiCommandStyle.Render(detail.ID)))
	fmt.Println(tui.KvLine("Agent Type", 12, tui.UiBoldValueStyle.Render(detail.AgentType)))
	if detail.Name != "" {
		fmt.Println(tui.KvLine("Session Name", 12, tui.UiBoldValueStyle.Render(detail.Name)))
	}
	if detail.TaskKey != "" {
		fmt.Println(tui.KvLine("Task Key", 12, fmt.Sprintf("%s (Phase: %s)",
			tui.StyleTaskKey(detail.TaskKey), tui.StyleSemanticBadge(detail.Phase))))
	}
	if detail.WorktreePath != "" {
		fmt.Println(tui.KvLine("Worktree", 12, tui.UiMutedStyle.Render(detail.WorktreePath)))
	}
	if detail.SubagentCount > 0 {
		fmt.Println(tui.KvLine("Subagents", 12, fmt.Sprintf("%d total (%d active)", detail.SubagentCount, detail.ActiveSubagents)))
	}
	fmt.Println(tui.KvLine("Turn Count", 12, fmt.Sprintf("%s %s Tool Calls: %s",
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", detail.TurnCount)),
		tui.UiMutedStyle.Render("|"),
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", detail.ToolCallCount)))))
	fmt.Println(tui.KvLine("Last Active", 12, fmt.Sprintf("%s (Status: %s)",
		tui.UiMutedStyle.Render(detail.LastActiveAt.Format(time.RFC3339)),
		tui.StyleSemanticBadge(detail.Status))))

	renderSessionDeliberationSection(detail.Deliberation)
	if detail.Sentinel != nil {
		fmt.Println(tui.UiRuleStyle.Render("  ────────────────── Sentinel Evaluation ───────────────────"))
		fmt.Println(tui.KvLine("Integrity", 12, fmt.Sprintf("%s (Score: %d/100)",
			tui.StyleSemanticBadge(detail.Sentinel.IntegrityStatus), detail.Sentinel.OverallScore)))
	}
	if detail.Trajectory != nil {
		fmt.Println(tui.UiRuleStyle.Render("  ────────────────── Causal Trajectory ─────────────────────"))
		fmt.Println(tui.KvLine("Stage", 12, fmt.Sprintf("%s (%d/%d completed)",
			tui.UiBoldValueStyle.Render(detail.Trajectory.CurrentStage),
			detail.Trajectory.CompletedCount, detail.Trajectory.TotalCount)))
	}
	fmt.Println(tui.UiRule(tui.RuleNarrow))
}

func renderSessionDeliberationSection(dm *session.DeliberationMetrics) {
	if dm == nil {
		return
	}
	fmt.Println(tui.UiRuleStyle.Render("  ────────────────── Deliberation Physics ──────────────────"))
	fmt.Println(tui.KvLine("Thinking", 12, fmt.Sprintf("%s (%d step(s)) %s Max Read Streak: %s",
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%.1f KiB", float64(dm.ThinkingBytes)/1024.0)),
		dm.ThinkingStepCount,
		tui.UiMutedStyle.Render("|"),
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", dm.MaxReadStreak)))))
	fmt.Println(tui.KvLine("Mutations", 12, fmt.Sprintf("%s %s Bytes/Mutation: %s",
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", dm.MutationCallCount)),
		tui.UiMutedStyle.Render("|"),
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%.1f", dm.DeliberationToMutationRatio)))))
}

func newSessionScorecardCmd() *cobra.Command {
	var brainDir, repoRoot string
	var jsonOutput, svgOutput bool

	cmd := &cobra.Command{
		Use:     "scorecard",
		Short:   "Render a local multi-agent discipline scorecard and shareable bake-off card",
		Long:    "Aggregate repo-local hook ledger sessions and shield_events across claude, agy, cursor, opencode, gemini, and codex into first-pass verify yield, cycles-to-green, and shim interception scorecards.",
		Example: "  nomos session scorecard\n  nomos session scorecard --json\n  nomos session scorecard --svg > bakeoff.svg",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if jsonOutput && svgOutput {
				return types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine --json and --svg on nomos session scorecard").
					WithRemedy("specify at most one format flag (--json or --svg)")
			}
			targetRoot := resolveScorecardTargetRoot(repoRoot)
			sc, err := scorecard.BuildRepoScorecard(brainDir, targetRoot)
			if err != nil {
				return types.NewNomosError(types.ErrCodeSubstrate, "failed building multi-agent scorecard: %v", err)
			}
			if jsonOutput {
				return writeIndentedJSON(cmd.OutOrStdout(), sc)
			}
			if svgOutput {
				_, wErr := fmt.Fprintln(cmd.OutOrStdout(), scorecard.FormatSVG(sc))
				return wErr
			}
			_, wErr := fmt.Fprint(cmd.OutOrStdout(), scorecard.FormatTerminal(sc))
			return wErr
		},
	}
	bindSessionFlags(cmd, &brainDir, &repoRoot, &jsonOutput)
	cmd.Flags().BoolVar(&svgOutput, "svg", false, "Emit a standalone shareable SVG multi-agent bake-off card")
	return cmd
}

func resolveScorecardTargetRoot(repoRoot string) string {
	if trimmed := strings.TrimSpace(repoRoot); trimmed != "" {
		return trimmed
	}
	if resolved, err := workspace.FindRepoRoot(""); err == nil && resolved != "" {
		return resolved
	}
	return "."
}
