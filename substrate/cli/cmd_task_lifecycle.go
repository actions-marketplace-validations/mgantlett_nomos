// @intent task_lifecycle_cli_spec.md
package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/spf13/cobra"
)

type taskCreateOpts struct {
	plane       string
	tier        string
	customKey   string
	twinOf      string
	priority    int
	forbidPaths []string
	role        string
	card        taskcmd.TaskCardFlags
	stdin       io.Reader
}

func newTaskCreateCmd() *cobra.Command {
	var opts taskCreateOpts

	cmd := &cobra.Command{
		Use:     "create <title>",
		Short:   "Allocate and persist a new Living Ledger task record",
		Long:    tui.HelpTaskCreateLong,
		Example: tui.HelpTaskCreateExample,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.stdin = cmd.InOrStdin()
			return executeTaskCreate(args[0], opts)
		},
	}
	cmd.Flags().StringVarP(&opts.plane, tui.FlagNamePlane, "p", "substrate", "Target plane (intent|substrate)")
	cmd.Flags().StringVarP(&opts.tier, tui.FlagNameTier, "t", "T1", "Cognitive tier (T1|T2)")
	cmd.Flags().IntVarP(&opts.priority, "priority", "r", 50, "Priority (0-100)")
	cmd.Flags().StringVarP(&opts.customKey, "key", "k", "", "Explicit task key (e.g. SUB-1212)")
	cmd.Flags().StringVar(&opts.twinOf, "twin-of", "", "Twin task key in opposite plane to link with")
	cmd.Flags().StringSliceVar(&opts.forbidPaths, "forbid-paths", nil, "Denied file/directory paths or globs for exclude_scope_paths")
	cmd.Flags().StringVar(&opts.role, "role", "", "Task write role boundary (implementer|tester|docs)")
	taskcmd.BindTaskCardFlags(cmd, &opts.card, false)
	return cmd
}

func executeTaskCreate(title string, opts taskCreateOpts) error {
	opts.plane = taskcmd.NormalizePlaneInput(opts.plane, opts.customKey)
	ir, err := taskcmd.ResolveCardIR(opts.stdin, "create", title, opts.plane, opts.card)
	if err != nil {
		return err
	}
	twinOf := strings.ToUpper(strings.TrimSpace(opts.twinOf))
	if twinOf != "" {
		if vErr := task.ValidateTaskKey(twinOf); vErr != nil {
			return fmt.Errorf("invalid twin task key: %w", vErr)
		}
	}
	role, rErr := task.ValidateTaskRole(opts.role)
	if rErr != nil {
		return rErr
	}
	return taskcmd.WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
		t, deps, cErr := persistTaskCreateWithRetry(store, title, twinOf, role, ir, opts)
		if cErr != nil {
			return cErr
		}
		if twinOf != "" {
			if err := store.BindTwin(t.Key, twinOf); err != nil {
				return fmt.Errorf("failed linking twin %s: %w", twinOf, err)
			}
		}
		if opts.card.JSONOut {
			return taskcmd.EmitStructuredJSON(os.Stdout, t)
		}
		renderCreatedTaskSummary(t.Key, opts.plane, title, twinOf, deps)
		return nil
	})
}

func persistTaskCreateWithRetry(
	store task.TaskStore, title, twinOf, role string,
	ir *taskcmd.ResolvedCardIR, opts taskCreateOpts,
) (task.TaskRecord, []string, error) {
	maxAttempts := 1
	if opts.customKey == "" {
		maxAttempts = 8
	}
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt*15) * time.Millisecond)
		}
		key, kErr := resolveOrAllocateCreateKey(store, opts.plane, opts.customKey)
		if kErr != nil {
			return task.TaskRecord{}, nil, kErr
		}
		deps, dErr := taskcmd.ResolveValidatedDependencies(store, opts.card.DependsOn, key)
		if dErr != nil {
			return task.TaskRecord{}, nil, dErr
		}
		t := task.TaskRecord{
			Key: key, Plane: opts.plane, Project: taskcmd.ResolveActiveTaskProject(opts.card.Project),
			SchemaType: task.SchemaType(opts.plane), Title: title, Description: ir.Body,
			ScopePaths: ir.ScopePaths, ExcludeScopePaths: task.NormalizeScopePaths(opts.forbidPaths),
			Role: role, Obligations: ir.Obligations,
			AcceptanceCriteria: ir.AcceptanceCriteria, VerifyCmd: ir.VerifyCmd,
			Status: task.StatusTodo, Tier: task.Tier(opts.tier), Priority: opts.priority,
			TwinKey: twinOf, Dependencies: deps, Burden: ir.Burden,
		}
		err := store.CreateTask(t)
		if err == nil {
			return t, deps, nil
		}
		lastErr = err
		if opts.customKey != "" || !strings.Contains(strings.ToLower(err.Error()), "already exists") {
			return task.TaskRecord{}, nil, err
		}
	}
	return task.TaskRecord{}, nil, lastErr
}

func renderCreatedTaskSummary(key, plane, title, twinOf string, deps []string) {
	if twinOf != "" {
		fmt.Printf("✨ %s %s (%s) - %s (twinned with %s)\n",
			tui.UiSuccessStyle.Render("Created task:"), tui.StyleTaskKey(key), tui.StylePlane(plane),
			tui.UiBoldValueStyle.Render(title), tui.StyleTaskKey(twinOf))
	} else {
		fmt.Printf("✨ %s %s (%s) - %s\n",
			tui.UiSuccessStyle.Render("Created task:"), tui.StyleTaskKey(key), tui.StylePlane(plane),
			tui.UiBoldValueStyle.Render(title))
	}
	if len(deps) > 0 {
		fmt.Printf("  %s %s %s\n", tui.UiWarnStyle.Render("Blocked By:"),
			strings.Join(deps, ", "), tui.UiMutedStyle.Render("(auto-promotes to wavefront once DONE)"))
	} else {
		fmt.Printf("  %s %s\n", tui.UiLabelStyle.Render("Next:"),
			tui.UiCommandStyle.Render(fmt.Sprintf("nomos task start %s --edit", key)))
	}
}

func resolveOrAllocateCreateKey(store task.TaskStore, plane, customKey string) (string, error) {
	if customKey == "" {
		repoRoot, rErr := workspace.FindRepoRoot("")
		if rErr != nil {
			repoRoot = ""
		}
		return taskcmd.AllocateNextKeyDistributed(store, repoRoot, plane, false)
	}
	key := strings.ToUpper(strings.TrimSpace(customKey))
	if err := task.ValidateTaskKey(key); err != nil {
		return "", err
	}
	return key, nil
}

type taskStartOpts struct {
	autoEdit, forceProject, lockTests, offline, jsonOut bool
	forbidPaths                                         []string
	role                                                string
}

func newTaskStartCmd() *cobra.Command {
	var opts taskStartOpts
	cmd := &cobra.Command{
		Use:     "start <key>",
		Short:   "Provision transient worktree and CapBAC lease for task",
		Long:    tui.HelpTaskStartLong,
		Example: tui.HelpTaskStartExample,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTaskStartWithOptions(args[0], opts)
		},
	}
	cmd.Flags().BoolVarP(&opts.autoEdit, "edit", "e", false, "Immediately transition worktree into EDIT phase")
	cmd.Flags().BoolVar(&opts.forceProject, "force-project", false, "Allow starting a task stamped with a different repository project")
	cmd.Flags().BoolVar(&opts.lockTests, "lock-tests", false, "Freeze pre-existing committed verification suites during task execution")
	cmd.Flags().StringSliceVar(&opts.forbidPaths, "forbid-paths", nil, "Denied file/directory paths or globs for exclude_scope_paths")
	cmd.Flags().StringVar(&opts.role, "role", "", "Task write role boundary (implementer|tester|docs)")
	cmd.Flags().BoolVar(&opts.offline, "offline", false, "Bypass remote claim CAS sync when coordination.mode is distributed")
	cmd.Flags().BoolVar(&opts.jsonOut, tui.FlagNameJSON, false, "Emit structured JSON response")
	return cmd
}

func runTaskStart(rawKey string, autoEdit bool) error {
	return runTaskStartWithOptions(rawKey, taskStartOpts{autoEdit: autoEdit})
}

func runTaskStartWithOpts(rawKey string, autoEdit, forceProject bool) error {
	return runTaskStartWithOptions(rawKey, taskStartOpts{autoEdit: autoEdit, forceProject: forceProject})
}

func runTaskStartWithJSON(rawKey string, autoEdit, forceProject, jsonOut bool) error {
	return runTaskStartWithOptions(rawKey, taskStartOpts{autoEdit: autoEdit, forceProject: forceProject, jsonOut: jsonOut})
}

func runTaskStartWithOptions(rawKey string, opts taskStartOpts) error {
	key := strings.ToUpper(strings.TrimSpace(rawKey))
	if err := task.ValidateTaskKey(key); err != nil {
		return err
	}
	mgr, err := workspace.NewManager("")
	if err != nil {
		return err
	}
	return taskcmd.WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
		t, gErr := store.GetTask(key)
		if gErr != nil {
			return gErr
		}
		if vErr := validateStartProjectAndOverrides(key, t, mgr.RepoRoot, opts); vErr != nil {
			return vErr
		}
		if cErr := taskcmd.AutoAcquireDistributedClaim(mgr.RepoRoot, t, opts.offline); cErr != nil {
			return cErr
		}
		wtPath, cErr := mgr.CreateWorktree(key)
		if cErr != nil {
			return cErr
		}
		targetPhase, targetStatus := types.PhasePlan, task.StatusPlan
		if opts.autoEdit {
			targetPhase, targetStatus = types.PhaseEdit, task.StatusEdit
		}
		if lErr := taskcmd.PersistStartedLease(targetPhase, key, wtPath); lErr != nil {
			return lErr
		}
		taskcmd.AllocateWorktreeMTPO(mgr.RepoRoot, key, wtPath)
		t.Status = targetStatus
		if uErr := store.UpdateTask(*t); uErr != nil {
			return uErr
		}
		if opts.jsonOut {
			return taskcmd.EmitStructuredJSON(os.Stdout, task.BuildInspectionRecord(*t, t.Dependencies, nil, wtPath, mgr.BranchName(key)))
		}
		tui.RenderTaskStartedBanner(key, wtPath, string(targetPhase))
		taskcmd.RenderTurnZeroExecutionBrief(os.Stdout, t)
		taskcmd.RenderLearnedPitfallsBriefing(mgr.RepoRoot, t.Title, t.ScopePaths)
		tui.RenderPhaseTransitionNextActions(os.Stdout, targetPhase, key, wtPath, mgr.RepoRoot)
		return nil
	})
}

func validateStartProjectAndOverrides(key string, t *task.TaskRecord, repoRoot string, opts taskStartOpts) error {
	activeProj := taskcmd.ResolveRepoProjectName(repoRoot)
	if !opts.forceProject && !task.MatchesProject(t.Project, activeProj, true) {
		return types.NewNomosError(types.ErrCodeValidationFailed,
			"task %s belongs to project %q, cannot start inside repository %q", key, t.Project, activeProj).
			WithRemedy(fmt.Sprintf("switch to the %q repository, run 'nomos task dag' for %q tasks, or run 'nomos task project %s %s' to reassign",
				t.Project, activeProj, activeProj, key))
	}
	if opts.lockTests {
		t.LockTests = true
	}
	if len(opts.forbidPaths) > 0 {
		t.ExcludeScopePaths = task.NormalizeScopePaths(append(t.ExcludeScopePaths, opts.forbidPaths...))
	}
	if strings.TrimSpace(opts.role) != "" {
		role, err := task.ValidateTaskRole(opts.role)
		if err != nil {
			return err
		}
		t.Role = role
	}
	return nil
}

func newTaskEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "edit <key>",
		Short:   "Transition task to EDIT phase and enable code mutations",
		Long:    tui.HelpTaskEditLong,
		Example: tui.HelpTaskEditExample,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := strings.ToUpper(strings.TrimSpace(args[0]))
			if err := transitionStoredTaskPhase(key, task.StatusEdit, "EDIT"); err != nil {
				return err
			}
			fmt.Printf("✏️  Task %s transitioned to %s phase\n", tui.StyleTaskKey(key), tui.StyleSemanticBadge("EDIT"))
			tui.RenderPhaseTransitionNextActions(os.Stdout, types.PhaseEdit, key, "", "")
			return nil
		},
	}
}

func newTaskReviewCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "review <key>",
		Short:   "Transition task to REVIEW phase and evaluate DoD quality gates",
		Long:    tui.HelpTaskReviewLong,
		Example: tui.HelpTaskReviewExample,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := strings.ToUpper(strings.TrimSpace(args[0]))
			if err := transitionStoredTaskPhase(key, task.StatusReview, "REVIEW"); err != nil {
				return err
			}
			_, gateErr := executeGateCheckForTask(key)
			if gateErr == nil {
				tui.RenderPhaseTransitionNextActions(os.Stdout, types.PhaseReview, key, "", "")
			}
			return gateErr
		},
	}
}

func transitionStoredTaskPhase(key string, status task.Status, leasePhase string) error {
	err := taskcmd.WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
		t, gErr := store.GetTask(key)
		if gErr != nil {
			return gErr
		}
		t.Status = status
		return store.UpdateTask(*t)
	})
	if err == nil {
		taskcmd.UpdateActiveLeasePhase(key, leasePhase)
	}
	return err
}

func newTaskAbortCmd() *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:     "abort <key>",
		Short:   "Abort task execution, revoke capability lease, and remove worktree",
		Long:    tui.HelpTaskAbortLong,
		Example: tui.HelpTaskAbortExample,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := strings.ToUpper(strings.TrimSpace(args[0]))
			mgr, err := workspace.NewManager("")
			if err != nil {
				return err
			}
			if remErr := mgr.RemoveWorktree(key); remErr != nil {
				// non-fatal if worktree already removed
			}
			taskcmd.RevokeActiveLease(key)
			if cErr := taskcmd.AutoReleaseDistributedClaim(mgr.RepoRoot, key, offline); cErr != nil {
				fmt.Fprintf(os.Stderr, "⚠️  Warning: distributed claim release failed for %s: %v\n", key, cErr)
			}
			mem.RemoveTaskTrapBuffer(mgr.RepoRoot, key)
			if sErr := markTaskAbortedBestEffort(key); sErr != nil {
				return sErr
			}
			fmt.Printf("🛑 Task %s %s\n", tui.StyleTaskKey(key), tui.UiWarnStyle.Render("aborted and pruned"))
			tui.RenderPhaseTransitionNextActions(os.Stdout, types.PhaseIdle, "", "", mgr.RepoRoot)
			return nil
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "Release local claim ref without pushing deletion to remote")
	return cmd
}

func markTaskAbortedBestEffort(key string) error {
	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil {
		return nil
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			// closed
		}
	}()
	t, getErr := store.GetTask(key)
	if getErr != nil {
		return nil
	}
	t.Status = task.StatusAborted
	if err := store.UpdateTask(*t); err != nil {
		return err
	}
	if twinKey := strings.TrimSpace(t.TwinKey); twinKey != "" {
		if twin, tErr := store.GetTask(twinKey); tErr == nil && twin != nil && !task.IsTerminalStatus(twin.Status) {
			fmt.Fprintf(os.Stderr, "⚠️  Note: twin task %s remains %s; run 'nomos task abort %s' if superseded\n", twin.Key, twin.Status, twin.Key)
		}
	}
	return nil
}
