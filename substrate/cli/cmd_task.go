// @intent task_lifecycle_cli_spec.md
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/spf13/cobra"
)

// NewTaskCmd constructs the canonical 'nomos task' command hierarchy.
// @intent task_lifecycle_cli_spec.md
func NewTaskCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "task",
		Short: "Manage optional isolated Git worktrees and parallel agent task lifecycles",
		Long: `Optional multi-agent Git worktree lifecycle management (--worktrees mode).
Isolates concurrent coding agents across dedicated worktrees with phased verification:
IDLE -> PLAN -> EDIT -> REVIEW -> SYNC -> LEARN.`,
		Example: tui.HelpTaskExample,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	defaultHelp := cmd.HelpFunc()
	cmd.SetHelpFunc(func(target *cobra.Command, args []string) {
		renderCobraHelpStyled(target, args, defaultHelp)
		if target == cmd && shouldShowNonWorktreeTaskHint() {
			fmt.Fprintln(target.OutOrStdout(), "\nTip: This repository is not configured for --worktrees mode. For everyday single-agent work, edit directly on feat/* branches without 'nomos task' (or run 'nomos init --worktrees' to enable isolated parallel agent worktrees).")
		}
	})

	cmd.AddCommand(newTaskCreateCmd())
	cmd.AddCommand(newTaskPairCmd())
	cmd.AddCommand(taskcmd.NewTaskBatchCmd())
	cmd.AddCommand(taskcmd.NewTaskChoreCmd())
	cmd.AddCommand(taskcmd.NewTaskProjectCmd())
	cmd.AddCommand(newTaskStartCmd())
	cmd.AddCommand(newTaskEditCmd())
	cmd.AddCommand(taskcmd.NewTaskCommitCmd())
	cmd.AddCommand(newTaskReviewCmd())
	cmd.AddCommand(newTaskSyncCmd())
	cmd.AddCommand(newTaskAbortCmd())
	cmd.AddCommand(taskcmd.NewTaskClaimCmd())
	cmd.AddCommand(taskcmd.NewTaskHandoffCmd())
	cmd.AddCommand(taskcmd.NewTaskTakeoverCmd())
	cmd.AddCommand(taskcmd.NewTaskPruneCmd())
	cmd.AddCommand(newTaskListCmd())
	cmd.AddCommand(newTaskDAGCmd())
	cmd.AddCommand(newTaskShowCmd())
	return cmd
}

func shouldShowNonWorktreeTaskHint() bool {
	repoRoot, err := workspace.FindRepoRoot("")
	if err != nil || repoRoot == "" {
		return true
	}
	if _, sErr := os.Stat(filepath.Join(repoRoot, constants.FileNomosYAML)); sErr != nil {
		return true
	}
	cfg, cErr := config.LoadConfig(repoRoot)
	if cErr != nil || cfg == nil {
		return false
	}
	return cfg.Governance.Boundary.EffectiveIsolationMode() == config.IsolationModeBranch
}

func newTaskListCmd() *cobra.Command {
	var opts taskcmd.TaskListFilterOpts

	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List and filter registered Living Ledger task records",
		Long:    tui.HelpTaskListLong,
		Example: tui.HelpTaskListExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			return taskcmd.WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
				all := store.ListTasks()
				tasks, fErr := taskcmd.ApplyTaskListFilters(all, opts)
				if fErr != nil {
					return fErr
				}
				out := cmd.OutOrStdout()
				if opts.JSONOut {
					return taskcmd.EmitStructuredJSON(out, tasks)
				}
				renderTaskList(out, tasks)
				projFilter, allowUnassigned := taskcmd.ResolveEffectiveProjectFilter(opts.Project, opts.AllProjects)
				scopedPool := task.FilterTasksByProject(all, projFilter, allowUnassigned)
				taskcmd.RenderTaskListNextActions(out, tasks, len(scopedPool))
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&opts.Project, tui.FlagNameProject, "", "Filter tasks by repository project identifier (defaults to active repo)")
	cmd.Flags().BoolVarP(&opts.AllProjects, tui.FlagNameAllProjects, "A", false, "Include tasks across all repositories on workstation")
	cmd.Flags().StringVarP(&opts.Status, tui.FlagNameStatus, "s", "", "Filter by status (TODO, PLAN, EDIT, REVIEW, DONE, ABORTED; comma-separated)")
	cmd.Flags().BoolVar(&opts.Pending, tui.FlagNamePending, false, "Show only unfinished tasks (excludes DONE and ABORTED)")
	cmd.Flags().StringVarP(&opts.Plane, tui.FlagNamePlane, "p", "", "Filter tasks by plane (intent or substrate)")
	cmd.Flags().StringVarP(&opts.Tier, tui.FlagNameTier, "t", "", "Filter tasks by cognitive tier (T1 or T2)")
	cmd.Flags().IntVarP(&opts.Limit, tui.FlagNameLimit, "n", 0, "Maximum number of tasks to return (0 = all)")
	cmd.Flags().BoolVar(&opts.JSONOut, tui.FlagNameJSON, false, "Emit task list as structured JSON")
	return cmd
}

func renderTaskList(out io.Writer, tasks []task.TaskRecord) {
	fmt.Fprintln(out, tui.RenderBrandTitle("Nomos Living Ledger Tasks"))
	fmt.Fprintf(out, "  %s %s %s %s %s %s\n",
		tui.PadStyled("KEY", 10, tui.UiHeaderStyle),
		tui.PadStyled("PLANE", 10, tui.UiHeaderStyle),
		tui.PadStyled("STATUS", 10, tui.UiHeaderStyle),
		tui.PadStyled("TIER", 5, tui.UiHeaderStyle),
		tui.PadStyled("PRIO", 5, tui.UiHeaderStyle),
		tui.UiHeaderStyle.Render("TITLE"))
	fmt.Fprintln(out, tui.UiRule(tui.RuleStandard))
	if len(tasks) == 0 {
		fmt.Fprintf(out, "  %s\n", tui.UiMutedStyle.Render("(No matching tasks in Living Ledger)"))
	}
	for _, t := range tasks {
		fmt.Fprintf(out, "  %s %s %s %s %s %s\n",
			tui.StyleTaskKeyWidth(t.Key, 10),
			tui.StylePlaneWidth(t.Plane, 10),
			tui.StyleSemanticBadgeWidth(string(t.Status), 10),
			tui.PadStyled(string(t.Tier), 5, tui.UiMutedStyle),
			tui.PadStyled(fmt.Sprintf("%d", t.Priority), 5, tui.UiLabelStyle),
			tui.UiValueStyle.Render(t.Title))
	}
}

func newTaskDAGCmd() *cobra.Command {
	var opts taskcmd.TaskDAGFilterOpts

	cmd := &cobra.Command{
		Use:     "dag",
		Short:   "Display causal DAG wavefront of unblocked candidate tasks",
		Long:    tui.HelpTaskDAGLong,
		Example: tui.HelpTaskDAGExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			return taskcmd.WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
				wf, err := store.GetWavefront()
				if err != nil {
					return err
				}
				filtered, fErr := taskcmd.ApplyWavefrontFilters(wf, store, opts)
				if fErr != nil {
					return fErr
				}
				out := cmd.OutOrStdout()
				if opts.JSONOut {
					return taskcmd.EmitStructuredJSON(out, filtered)
				}
				renderWavefront(out, filtered)
				taskcmd.RenderWavefrontNextActions(out, filtered)
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&opts.Project, tui.FlagNameProject, "", "Filter wavefront candidates by repository project identifier (defaults to active repo)")
	cmd.Flags().BoolVarP(&opts.AllProjects, tui.FlagNameAllProjects, "A", false, "Include wavefront candidates across all repositories on workstation")
	cmd.Flags().StringVarP(&opts.Plane, tui.FlagNamePlane, "p", "", "Filter wavefront candidates by plane (intent or substrate)")
	cmd.Flags().StringVarP(&opts.Tier, tui.FlagNameTier, "t", "", "Filter wavefront candidates by cognitive tier (T1 or T2)")
	cmd.Flags().IntVarP(&opts.Limit, tui.FlagNameLimit, "n", 0, "Maximum wavefront candidates to display (0 = all)")
	cmd.Flags().BoolVar(&opts.JSONOut, tui.FlagNameJSON, false, "Emit wavefront as structured JSON")
	return cmd
}

func renderWavefront(out io.Writer, wf []task.WavefrontCandidate) {
	fmt.Fprintln(out, tui.RenderBrandTitle("Nomos Causal DAG Wavefront (Unblocked Ready Tasks)"))
	if len(wf) == 0 {
		fmt.Fprintf(out, "  %s\n", tui.UiMutedStyle.Render("(No pending unblocked tasks in current wavefront)"))
	}
	for _, cand := range wf {
		dot := tui.UiSubstrateStyle.Render("•")
		if strings.HasPrefix(strings.ToUpper(cand.Key), "INT-") {
			dot = tui.UiIntentStyle.Render("•")
		}
		meta := fmt.Sprintf("(%s, %s)", cand.Plane, cand.Tier)
		if len(cand.OverlapsActive) > 0 {
			meta += fmt.Sprintf(" [MTPO overlap: %s]", strings.Join(cand.OverlapsActive, ", "))
		}
		fmt.Fprintf(out, "  %s [%s] %s %s\n", dot, tui.StyleTaskKey(cand.Key), tui.UiBoldValueStyle.Render(cand.Title), tui.UiMutedStyle.Render(meta))
	}
	fmt.Fprintln(out, tui.UiRule(tui.RuleStandard))
}

func newTaskShowCmd() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:     "show <key>",
		Short:   "Inspect Living Ledger task card and twin status",
		Long:    tui.HelpTaskShowLong,
		Example: tui.HelpTaskShowExample,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := strings.ToUpper(strings.TrimSpace(args[0]))
			return taskcmd.WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
				t, err := store.GetTask(key)
				if err != nil {
					return err
				}
				rec := task.BuildInspectionRecord(*t, t.Dependencies, nil, "", "")
				if jsonOutput {
					return taskcmd.EmitStructuredJSON(cmd.OutOrStdout(), rec)
				}
				tui.RenderTaskShowCard(cmd.OutOrStdout(), rec)
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, tui.FlagNameJSON, false, "Emit task inspection card as structured JSON")
	return cmd
}

type taskPairOpts struct {
	tier        string
	priority    int
	lockTests   bool
	forbidPaths []string
	role        string
	card        taskcmd.TaskCardFlags
	stdin       io.Reader
}

func newTaskPairCmd() *cobra.Command {
	var opts taskPairOpts

	cmd := &cobra.Command{
		Use:     "pair <title>",
		Short:   "Atomically allocate twinned INT (Intent) and SUB (Substrate) tasks",
		Long:    tui.HelpTaskPairLong,
		Example: tui.HelpTaskPairExample,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.stdin = cmd.InOrStdin()
			return taskcmd.WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
				return executeTaskPair(store, args[0], opts)
			})
		},
	}
	cmd.Flags().StringVarP(&opts.tier, tui.FlagNameTier, "t", "T1", "Cognitive tier (T1|T2)")
	cmd.Flags().IntVarP(&opts.priority, "priority", "r", 50, "Priority (0-100)")
	cmd.Flags().BoolVar(&opts.lockTests, "lock-tests", false, "Freeze pre-existing committed verification suites during SUB execution")
	cmd.Flags().StringSliceVar(&opts.forbidPaths, "forbid-paths", nil, "Denied file/directory paths or globs for SUB exclude_scope_paths")
	cmd.Flags().StringVar(&opts.role, "role", "", "SUB task write role boundary (implementer|tester|docs)")
	taskcmd.BindTaskCardFlags(cmd, &opts.card, true)
	return cmd
}

func executeTaskPair(store task.TaskStore, title string, opts taskPairOpts) error {
	if err := taskcmd.MaterializeCardStdin(opts.stdin, &opts.card); err != nil {
		return taskcmd.AttachCardRemedy(err, "pair", title, "substrate")
	}
	intIR, subIR, err := resolvePairCardIRs(title, opts.card)
	if err != nil {
		return err
	}
	intKey, err := taskcmd.AllocateNextKey(store, "intent")
	if err != nil {
		return err
	}
	subKey, err := taskcmd.AllocateNextKey(store, "substrate")
	if err != nil {
		return err
	}
	deps, err := taskcmd.ResolveValidatedDependencies(store, opts.card.DependsOn, intKey, subKey)
	if err != nil {
		return err
	}
	role, rErr := task.ValidateTaskRole(opts.role)
	if rErr != nil {
		return rErr
	}
	project := taskcmd.ResolveActiveTaskProject(opts.card.Project)
	intTask := buildPairedRecord(pairedRecordSpec{key: intKey, plane: "intent", twinKey: subKey, project: project, title: title}, opts, intIR, deps)
	subTask := buildPairedRecord(pairedRecordSpec{key: subKey, plane: "substrate", twinKey: intKey, project: project, title: title}, opts, subIR, deps)
	subTask.LockTests = opts.lockTests
	subTask.ExcludeScopePaths = task.NormalizeScopePaths(opts.forbidPaths)
	subTask.Role = role
	if err := taskcmd.PersistTwinnedPair(store, intTask, subTask); err != nil {
		return err
	}
	if opts.card.JSONOut {
		return taskcmd.EmitStructuredJSON(os.Stdout, []task.TaskRecord{intTask, subTask})
	}
	renderTaskPairSuccess(intKey, subKey, title)
	return nil
}

type pairedRecordSpec struct {
	key, plane, twinKey, project, title string
}

func buildPairedRecord(spec pairedRecordSpec, opts taskPairOpts, ir *taskcmd.ResolvedCardIR, deps []string) task.TaskRecord {
	return task.TaskRecord{
		Key: spec.key, Plane: spec.plane, Project: spec.project, SchemaType: task.SchemaType(spec.plane),
		Title: spec.title, Description: ir.Body, ScopePaths: ir.ScopePaths,
		Obligations: ir.Obligations, AcceptanceCriteria: ir.AcceptanceCriteria,
		VerifyCmd: ir.VerifyCmd, Status: task.StatusTodo,
		Tier: task.Tier(opts.tier), Priority: opts.priority, TwinKey: spec.twinKey,
		Dependencies: deps, Burden: ir.Burden,
	}
}

func resolvePairCardIRs(title string, card taskcmd.TaskCardFlags) (*taskcmd.ResolvedCardIR, *taskcmd.ResolvedCardIR, error) {
	intCard := card
	if card.IntScope != "" {
		intCard.Scope = card.IntScope
	}
	intIR, err := taskcmd.ResolveCardIR(nil, "pair", title, "intent", intCard)
	if err != nil {
		return nil, nil, err
	}
	subCard := card
	if card.SubScope != "" {
		subCard.Scope = card.SubScope
	}
	subIR, err := taskcmd.ResolveCardIR(nil, "pair", title, "substrate", subCard)
	return intIR, subIR, err
}

func renderTaskPairSuccess(intKey, subKey, title string) {
	fmt.Println(tui.RenderBrandTitle("Nomos Atomic Twin Provisioning Complete"))
	fmt.Println(tui.KvLine("Intent Task", 14, fmt.Sprintf("%s (%s)", tui.StyleTaskKey(intKey), tui.UiValueStyle.Render(title))))
	fmt.Println(tui.KvLine("Substrate Task", 14, fmt.Sprintf("%s (%s)", tui.StyleTaskKey(subKey), tui.UiValueStyle.Render(title))))
	fmt.Println(tui.KvLine("Bilateral Link", 14, fmt.Sprintf("%s %s %s",
		tui.StyleTaskKey(intKey), tui.UiMutedStyle.Render("<─── twin ───>"), tui.StyleTaskKey(subKey))))
	tui.RenderNextActions(os.Stdout, []types.ActionAffordance{
		{Command: fmt.Sprintf("nomos task start %s --edit", intKey), Summary: "Start Intent twin in isolated EDIT worktree"},
		{Command: fmt.Sprintf("nomos task start %s --edit", subKey), Summary: "Start Substrate twin in isolated EDIT worktree"},
	})
}
