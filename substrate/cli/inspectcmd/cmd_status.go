package inspectcmd

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/spf13/cobra"
)

// StatusReport models the unified status snapshot for machine and human consumption.
type StatusReport struct {
	Phase            string                     `json:"phase"`
	ActiveTask       string                     `json:"active_task,omitempty"`
	Assignee         string                     `json:"assignee,omitempty"`
	StepBudget       int                        `json:"step_budget,omitempty"`
	TokensUsed       int                        `json:"tokens_used,omitempty"`
	Project          string                     `json:"project,omitempty"`
	RepoRoot         string                     `json:"repo_root"`
	ActiveBranch     string                     `json:"active_branch"`
	IsWorktree       bool                       `json:"is_worktree"`
	IsolationMode    string                     `json:"isolation_mode,omitempty"`
	ShadowMode       bool                       `json:"shadow_mode,omitempty"`
	StrictMode       bool                       `json:"strict_mode,omitempty"`
	StealthLocal     bool                       `json:"stealth_local,omitempty"`
	HooksInstalled   bool                       `json:"hooks_installed,omitempty"`
	WiredAgents      []string                   `json:"wired_agents,omitempty"`
	BaselineScore    int                        `json:"baseline_score,omitempty"`
	BaselineGrade    string                     `json:"baseline_grade,omitempty"`
	HasBaseline      bool                       `json:"has_baseline,omitempty"`
	CIEnabled        bool                       `json:"ci_enabled,omitempty"`
	Shield           *mem.ShieldSummary         `json:"shield,omitempty"`
	GraduationRung   int                        `json:"graduation_rung,omitempty"`
	GraduationName   string                     `json:"graduation_name,omitempty"`
	DatabasePath     string                     `json:"database_path"`
	DatabaseStatus   string                     `json:"database_status"`
	TotalTasks       int                        `json:"total_tasks"`
	ActiveTasks      int                        `json:"active_tasks"`
	PendingTasks     int                        `json:"pending_tasks"`
	WavefrontCount   int                        `json:"wavefront_count"`
	RemoteAheadCount int                        `json:"remote_ahead_count"`
	StaleObligations []task.StaleSpecObligation `json:"stale_obligations,omitempty"`
	NextActions      []types.ActionAffordance   `json:"next_actions,omitempty"`
}

type statusPhaseSnapshot struct {
	phase, activeTask, assignee string
	stepBudget, tokensUsed      int
	actions                     []types.ActionAffordance
}

// NewStatusCmd constructs the top-level 'nomos status' command.
func NewStatusCmd() *cobra.Command {
	var jsonOutput, allProjects, badgeOutput, badgeSVGOutput bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show active repository governance posture, branch state, and next steps",
		Long: `Emit a status summary covering active repository governance mode (Zero-Init,
Branch Guard, or isolated worktrees), active Git branch, and recommended next actions.`,
		Example: tui.HelpStatusExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateStatusOutputFlags(jsonOutput, badgeOutput, badgeSVGOutput); err != nil {
				return err
			}
			report := collectStatusReportWithScope(allProjects)
			if badgeOutput {
				_, wErr := fmt.Fprintln(cmd.OutOrStdout(), FormatShieldBadgeMarkdown(report.Shield))
				return wErr
			}
			if badgeSVGOutput {
				_, wErr := fmt.Fprintln(cmd.OutOrStdout(), FormatShieldBadgeSVG(report.Shield))
				return wErr
			}
			if jsonOutput {
				return writeIndentedJSON(cmd.OutOrStdout(), report)
			}
			renderStatusReport(cmd.OutOrStdout(), report)
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, tui.FlagNameJSON, false, "Emit status as structured JSON")
	cmd.Flags().BoolVar(&badgeOutput, "badge", false, "Emit a shareable Shields.io Markdown Shield effectiveness badge snippet")
	cmd.Flags().BoolVar(&badgeSVGOutput, "badge-svg", false, "Emit a standalone deterministic SVG Shield effectiveness badge")
	cmd.Flags().BoolVarP(&allProjects, tui.FlagNameAllProjects, "A", false, "Aggregate Living Ledger metrics across all workstation repositories")
	return cmd
}

// CollectStatusReport gathers repository state, active tasks, worktrees, and health indicators for 'nomos status'.
// @intent task_lifecycle_cli_spec.md
// @intent mneme_memory_spec.md
func CollectStatusReport() *StatusReport {
	return collectStatusReportWithScope(false)
}

func collectStatusReportWithScope(allProjects bool) *StatusReport {
	repoRoot, err := workspace.FindRepoRoot("")
	if err != nil {
		repoRoot = "."
	}
	treeRoot, tErr := workspace.FindWorkingTreeRoot("")
	if tErr != nil {
		treeRoot = repoRoot
	}
	isWorktree := strings.Contains(treeRoot, "worktrees")
	project := task.ResolveRepoProject(repoRoot)
	if allProjects {
		project = "all"
	}

	dbPath := config.ResolveGlobalDBPath()
	dbStatus := "CONNECTED"
	total, active, pending, wavefront := queryTaskMetrics(dbPath, project, allProjects)
	if total == -1 {
		dbStatus = "DEGRADED"
		total, active, pending, wavefront = 0, 0, 0, 0
	}
	snap := resolveStatusPhaseSnapshot(treeRoot, isWorktree)
	report := &StatusReport{
		Phase: snap.phase, ActiveTask: snap.activeTask, Assignee: snap.assignee,
		StepBudget: snap.stepBudget, TokensUsed: snap.tokensUsed, Project: project,
		RepoRoot: repoRoot, ActiveBranch: resolveBranchName(treeRoot), IsWorktree: isWorktree,
		DatabasePath: dbPath, DatabaseStatus: dbStatus, TotalTasks: total, ActiveTasks: active,
		PendingTasks: pending, WavefrontCount: wavefront, RemoteAheadCount: resolveRemoteAheadCount(repoRoot),
		StaleObligations: ResolveStaleObligations(repoRoot), NextActions: snap.actions,
	}
	if !allProjects {
		enrichBranchGuardStatus(report, repoRoot, isWorktree)
	}
	return report
}

func resolveStatusPhaseSnapshot(treeRoot string, isWorktree bool) statusPhaseSnapshot {
	if ev, hErr := handshake.SynthesizeDynamicHandshake(treeRoot); hErr == nil && ev != nil {
		return statusPhaseSnapshot{
			phase: string(ev.Phase), activeTask: ev.ActiveTask, assignee: ev.Seat,
			stepBudget: ev.StepBudget, tokensUsed: ev.TokensUsed, actions: ev.NextActions,
		}
	}
	if isWorktree {
		return statusPhaseSnapshot{
			phase:   string(types.PhaseEdit),
			actions: types.BuildPhaseNextActions(types.PhaseEdit, "", treeRoot, nil, nil),
		}
	}
	return statusPhaseSnapshot{
		phase:   string(types.PhaseIdle),
		actions: types.BuildPhaseNextActions(types.PhaseIdle, "", "", nil, nil),
	}
}

// ResolveStaleObligations detects intent specifications whose backing substrate files have drifted (@intent task_lifecycle_cli_spec.md).
func ResolveStaleObligations(repoRoot string) []task.StaleSpecObligation {
	computedStale, err := task.ComputeStaleSpecObligations(repoRoot, "")
	if err != nil {
		return nil
	}
	return computedStale
}

func resolveBranchName(repoRoot string) string {
	out, err := workspace.SafeGitCommand(repoRoot, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return BranchTopologyUnknown
	}
	return strings.TrimSpace(string(out))
}

func resolveRemoteAheadCount(repoRoot string) int {
	for _, ref := range []string{"@{u}..HEAD", "origin/main..HEAD", "origin/master..HEAD"} {
		if out, err := workspace.SafeGitCommand(repoRoot, "rev-list", ref, "--count").Output(); err == nil {
			if count, cErr := strconv.Atoi(strings.TrimSpace(string(out))); cErr == nil {
				return count
			}
		}
	}
	return 0
}

func queryTaskMetrics(dbPath, project string, allProjects bool) (int, int, int, int) {
	db, err := storage.OpenDB(dbPath)
	if err != nil {
		return -1, -1, -1, -1
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			// Best-effort close on status query.
		}
	}()
	store := task.NewSQLiteTaskStore(db)
	tasks := store.ListTasks()
	if !allProjects {
		tasks = task.FilterTasksByProject(tasks, project, true)
	}
	active, pending := 0, 0
	for _, t := range tasks {
		if task.IsInProgressStatus(t.Status) {
			active++
		}
		if !task.IsTerminalStatus(t.Status) {
			pending++
		}
	}
	wfCount := 0
	if wf, wfErr := store.GetWavefront(); wfErr == nil {
		for _, cand := range wf {
			if !task.IsInProgressStatus(cand.Status) && (allProjects || task.MatchesProject(cand.Project, project, true)) {
				wfCount++
			}
		}
	}
	return len(tasks), active, pending, wfCount
}

func renderStatusReport(out io.Writer, r *StatusReport) {
	if r.IsolationMode == isolationModeNone && !r.IsWorktree {
		renderZeroInitStatusReport(out, r)
		return
	}
	if r.IsolationMode == config.IsolationModeBranch && !r.IsWorktree {
		renderBranchGuardStatusReport(out, r)
		return
	}
	fmt.Fprintln(out, tui.RenderBrandTitle("Nomos Operational Status"))
	fmt.Fprintln(out, tui.KvLine("Active Phase", 15, tui.StyleSemanticBadge(r.Phase)))
	if r.ActiveTask != "" {
		fmt.Fprintln(out, tui.KvLine("Active Task", 15, tui.StyleTaskKey(r.ActiveTask)))
	}
	if r.StepBudget > 0 {
		budgetLine := fmt.Sprintf("%d / %d steps consumed", r.TokensUsed, r.StepBudget)
		if r.Assignee != "" {
			budgetLine += " (" + r.Assignee + ")"
		}
		fmt.Fprintln(out, tui.KvLine("CapBAC Lease", 15, tui.UiValueStyle.Render(budgetLine)))
	}
	if r.Project != "" {
		fmt.Fprintln(out, tui.KvLine("Project Scope", 15, tui.UiBoldValueStyle.Render(r.Project)))
	}
	fmt.Fprintln(out, tui.KvLine("Active Branch", 15, tui.UiBoldValueStyle.Render(r.ActiveBranch)))
	wtLabel := tui.UiMutedStyle.Render("false")
	if r.IsWorktree {
		wtLabel = tui.UiSubstrateStyle.Render("true")
	}
	fmt.Fprintln(out, tui.KvLine("Is Worktree", 15, wtLabel))
	fmt.Fprintln(out, tui.KvLine("Database Status", 15, fmt.Sprintf("%s %s",
		tui.StyleSemanticBadge(r.DatabaseStatus), tui.UiMutedStyle.Render("("+r.DatabasePath+")"))))
	sep := tui.UiMutedStyle.Render("|")
	fmt.Fprintln(out, tui.KvLine("Living Ledger", 15, fmt.Sprintf("%s Total %s %s In Progress %s %s Pending %s %s Wavefront Ready",
		formatLedgerCount(r.TotalTasks, "bold"), sep,
		formatLedgerCount(r.ActiveTasks, "substrate"), sep,
		formatLedgerCount(r.PendingTasks, "value"), sep,
		formatLedgerCount(r.WavefrontCount, "success"))))
	if r.Shield != nil {
		fmt.Fprintln(out, tui.KvLine("Shield Score", 15, formatShieldScoreLine(r.Shield)))
	}
	syncStatus := fmt.Sprintf("%s %s", tui.UiSuccessStyle.Render("✓"), tui.UiValueStyle.Render("Synced with origin"))
	if r.RemoteAheadCount > 0 {
		syncStatus = fmt.Sprintf("%s  %s",
			tui.UiWarnStyle.Render(fmt.Sprintf("! %d unpushed commit(s) ahead of origin", r.RemoteAheadCount)),
			tui.UiMutedStyle.Render("(run 'git push origin main refs/notes/nomos/releases')"))
	}
	fmt.Fprintln(out, tui.KvLine("Remote Sync", 15, syncStatus))
	if len(r.StaleObligations) > 0 {
		fmt.Fprintln(out, tui.KvLine("Obligations", 15, fmt.Sprintf("%s  %s",
			tui.UiWarnStyle.Render(fmt.Sprintf("! %d spec(s) updated since last SUB-* receipt", len(r.StaleObligations))),
			tui.UiMutedStyle.Render("("+r.StaleObligations[0].SpecPath+")"))))
	}
	tui.RenderNextActions(out, r.NextActions)
}

func formatLedgerCount(n int, tone string) string {
	if n == 0 {
		return tui.UiMutedStyle.Render("0")
	}
	s := strconv.Itoa(n)
	switch tone {
	case "substrate":
		return tui.UiSubstrateStyle.Render(s)
	case "success":
		return tui.UiSuccessStyle.Render(s)
	case "bold":
		return tui.UiBoldValueStyle.Render(s)
	default:
		return tui.UiValueStyle.Render(s)
	}
}
