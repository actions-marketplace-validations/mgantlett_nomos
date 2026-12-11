// @intent task_lifecycle_cli_spec.md
package taskcmd

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mtpo"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/spf13/cobra"
)

// TaskChoreOpts configures 1-turn 'nomos task chore' worktree provisioning.
type TaskChoreOpts struct {
	Plane       string
	Project     string
	Paths       []string
	ForbidPaths []string
	Role        string
	LockTests   bool
	Offline     bool
	Obligations []string
	JSONOut     bool
}

// NewTaskChoreCmd constructs the canonical 'nomos task chore' subcommand.
func NewTaskChoreCmd() *cobra.Command {
	var opts TaskChoreOpts
	cmd := &cobra.Command{
		Use:     "chore [title]",
		Short:   "Atomically provision a transient task worktree in EDIT phase (1-turn inception)",
		Long:    tui.HelpTaskChoreLong,
		Example: tui.HelpTaskChoreExample,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			title := "Maintenance chore"
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				title = strings.TrimSpace(args[0])
			}
			return ExecuteTaskChore(title, opts)
		},
	}
	cmd.Flags().StringVarP(&opts.Plane, tui.FlagNamePlane, "p", "substrate", "Target plane (intent|substrate)")
	cmd.Flags().StringVar(&opts.Project, tui.FlagNameProject, "", "Repository project identifier (defaults to active repository)")
	cmd.Flags().StringSliceVar(&opts.Paths, "paths", nil, "Target file/directory paths or globs for scope_paths")
	cmd.Flags().StringSliceVar(&opts.ForbidPaths, "forbid-paths", nil, "Denied file/directory paths or globs for exclude_scope_paths")
	cmd.Flags().StringVar(&opts.Role, "role", "", "Task write role boundary (implementer|tester|docs)")
	cmd.Flags().BoolVar(&opts.LockTests, "lock-tests", false, "Freeze pre-existing committed verification suites during chore execution")
	cmd.Flags().StringSliceVar(&opts.Obligations, "obligations", nil, "Required TC-* compliance vectors bound to this chore")
	cmd.Flags().BoolVar(&opts.Offline, "offline", false, "Bypass remote claim CAS sync when coordination.mode is distributed")
	cmd.Flags().BoolVar(&opts.JSONOut, tui.FlagNameJSON, false, "Emit structured JSON response")
	return cmd
}

// RunTaskChoreWithPlane provisions a 1-turn chore worktree in the specified plane.
func RunTaskChoreWithPlane(title, rawPlane string) error {
	return ExecuteTaskChore(title, TaskChoreOpts{Plane: rawPlane})
}

// ExecuteTaskChore allocates a chore task record, creates its worktree and CapBAC lease, and enters EDIT phase.
func ExecuteTaskChore(title string, opts TaskChoreOpts) error {
	return WithDefaultTaskStore(func(store *task.SQLiteTaskStore) error {
		t, err := createInitialChoreRecord(store, title, opts)
		if err != nil {
			return err
		}
		wtPath, repoRoot, err := provisionChoreWorktreeAndLease(t.Key)
		if err != nil {
			return err
		}
		t.Status = task.StatusEdit
		if uErr := store.UpdateTask(*t); uErr != nil {
			return uErr
		}
		if opts.JSONOut {
			return EmitStructuredJSON(os.Stdout, task.BuildInspectionRecord(*t, nil, nil, wtPath, "feature/"+t.Key))
		}
		tui.RenderTaskStartedBanner(t.Key, wtPath, "EDIT")
		RenderTurnZeroExecutionBrief(os.Stdout, t)
		RenderLearnedPitfallsBriefing(repoRoot, t.Title, t.ScopePaths)
		tui.RenderPhaseTransitionNextActions(os.Stdout, types.PhaseEdit, t.Key, wtPath, repoRoot)
		return nil
	})
}

func createInitialChoreRecord(store *task.SQLiteTaskStore, title string, opts TaskChoreOpts) (*task.TaskRecord, error) {
	plane := NormalizePlaneInput(opts.Plane, "")
	if plane != "intent" && plane != "substrate" {
		return nil, types.NewNomosError(types.ErrCodeValidationFailed, "invalid plane %q: must be intent or substrate", opts.Plane)
	}
	role, rErr := task.ValidateTaskRole(opts.Role)
	if rErr != nil {
		return nil, rErr
	}
	obligations, oErr := task.NormalizeObligations(opts.Obligations)
	if oErr != nil {
		return nil, oErr
	}
	repoRoot, rErr := workspace.FindRepoRoot("")
	if rErr != nil {
		repoRoot = ""
	}
	t := task.TaskRecord{
		Plane: plane, Project: ResolveActiveTaskProject(opts.Project),
		SchemaType: task.SchemaType(plane), Title: title, Description: "Atomic 1-turn chore worktree",
		ScopePaths: task.NormalizeScopePaths(opts.Paths), ExcludeScopePaths: task.NormalizeScopePaths(opts.ForbidPaths),
		Role: role, LockTests: opts.LockTests, Obligations: obligations, Status: task.StatusTodo,
		Tier: task.Tier("T1"), Priority: 50, Burden: 1,
	}
	return AutoAcquireChoreClaimWithRetry(store, repoRoot, t, opts.Offline)
}

func provisionChoreWorktreeAndLease(key string) (string, string, error) {
	mgr, err := workspace.NewManager("")
	if err != nil {
		return "", "", err
	}
	wtPath, err := mgr.CreateWorktree(key)
	if err != nil {
		return "", "", err
	}
	if err := PersistStartedLease(types.PhaseEdit, key, wtPath); err != nil {
		return "", "", err
	}
	AllocateWorktreeMTPO(mgr.RepoRoot, key, wtPath)
	return wtPath, mgr.RepoRoot, nil
}

// PersistStartedLease mints a CapBAC capability token for phase and persists the lease record in SQLite.
func PersistStartedLease(phase types.Phase, key, wtPath string) error {
	tok, err := capbac.MintToken(phase, key, wtPath, 100, 24*time.Hour)
	if err != nil {
		return err
	}
	db, err := storage.OpenDB("")
	if err != nil {
		return nil
	}
	defer func() {
		if cErr := db.Close(); cErr != nil {
			// best-effort db close
		}
	}()
	return storage.SaveLease(db, tok.ID, key, string(phase), 100, 0)
}

// UpdateActiveLeasePhase updates the phase label on an active task lease if present.
func UpdateActiveLeasePhase(taskKey, phase string) {
	db, err := storage.OpenDB("")
	if err != nil {
		return
	}
	defer func() {
		if cErr := db.Close(); cErr != nil {
			// best-effort db close
		}
	}()
	if leaseID, _, budget, used, lErr := storage.GetActiveLease(db, taskKey); lErr == nil {
		if sErr := storage.SaveLease(db, leaseID, taskKey, phase, budget, used); sErr != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Warning: failed to update lease phase: %v\n", sErr)
		}
	}
}

// AllocateWorktreeMTPO records an MTPO trajectory sequence anchored at trunk HEAD.
func AllocateWorktreeMTPO(repoRoot, key, wtPath string) {
	if _, err := mtpo.AllocateSequence("", repoRoot, key, wtPath, ReadGitHeadSHA(repoRoot)); err != nil {
		return
	}
}

// ReadGitHeadSHA resolves the 40/64-hex HEAD commit OID for repoRoot, or empty string on error.
func ReadGitHeadSHA(repoRoot string) string {
	if repoRoot == "" {
		return ""
	}
	out, err := workspace.SafeGitCommand(repoRoot, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	sha := strings.TrimSpace(string(out))
	if len(sha) != 40 && len(sha) != 64 {
		return ""
	}
	return sha
}

// DetectDefaultBranch resolves the active or configured trunk branch name for dir.
func DetectDefaultBranch(dir string) string {
	if out, err := workspace.SafeGitCommand(dir, "branch", "--show-current").Output(); err == nil {
		if b := strings.TrimSpace(string(out)); b != "" && b != "HEAD" {
			return b
		}
	}
	for _, args := range [][]string{{"symbolic-ref", "--short", "HEAD"}, {"config", "--get", "init.defaultBranch"}} {
		if out, err := workspace.SafeGitCommand(dir, args...).Output(); err == nil {
			if b := strings.TrimSpace(string(out)); b != "" {
				return b
			}
		}
	}
	return constants.ValMain
}

// RenderLearnedPitfallsBriefing prints read-only axioms, learned pitfalls, and verified patterns from Mneme.
func RenderLearnedPitfallsBriefing(repoRoot, taskTitle string, scopePaths []string) {
	renderMemorySection("Repo Axioms", "🏛️ ", tui.UiHeaderStyle, tui.UiValueStyle, mem.RecallRepoAxiomsReadOnly(repoRoot, taskTitle, scopePaths, 2))
	renderMemorySection("Learned Pitfalls", "⚡", tui.UiWarnStyle, tui.UiValueStyle, mem.RecallRepoPitfallsReadOnly(repoRoot, scopePaths, 3))
	renderMemorySection("Verified Patterns", "🧩", tui.UiHeaderStyle, tui.UiMutedStyle, mem.RecallRepoPatternsReadOnly(repoRoot, taskTitle, scopePaths, 2))
}

func renderMemorySection(label, icon string, hdrStyle, itemStyle interface{ Render(...string) string }, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Printf("  %s\n", hdrStyle.Render(fmt.Sprintf("%s (%d active):", label, len(items))))
	for _, item := range items {
		fmt.Printf("    %s %s\n", icon, itemStyle.Render(item))
	}
}

// RecordFailedReportTraps captures failed DoD gate violations into the episodic Mneme trap buffer.
func RecordFailedReportTraps(repoRoot, worktreePath, taskKey string, report *verify.PipelineReport) {
	if report == nil || report.Passed || strings.TrimSpace(taskKey) == "" {
		return
	}
	modified := impact.ListModifiedWorktreeFiles(worktreePath, taskKey)
	var traps []mem.GateTrapEntry
	for _, res := range report.GateResults {
		if !res.Passed {
			traps = append(traps, mem.GateTrapEntry{
				GateName: res.GateName,
				Message:  res.Message,
				Scope:    mem.DeriveTrapScope(worktreePath, res.Message, modified),
			})
		}
	}
	if rErr := mem.RecordGateTrap(repoRoot, taskKey, modified, traps); rErr != nil {
		// non-blocking episodic capture
	}
}
