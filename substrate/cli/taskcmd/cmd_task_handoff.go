// @intent task_lifecycle_cli_spec.md
package taskcmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task/claims"
	"github.com/spf13/cobra"
)

// TaskHandoffOpts configures 'nomos task handoff <KEY>' execution.
type TaskHandoffOpts struct {
	Diagnostics []string
	Hypotheses  []string
	Offline     bool
	Remote      string
	SeatID      string
	Harness     string
	TTL         int
	JSONOut     bool
}

// TaskTakeoverOpts configures 'nomos task takeover <KEY>' execution.
type TaskTakeoverOpts struct {
	Force   bool
	Reason  string
	Offline bool
	Remote  string
	SeatID  string
	Harness string
	TTL     int
	JSONOut bool
}

// NewTaskHandoffCmd constructs the canonical 'nomos task handoff' subcommand.
func NewTaskHandoffCmd() *cobra.Command {
	var opts TaskHandoffOpts
	cmd := &cobra.Command{
		Use:   "handoff <KEY>",
		Short: "Snapshot worktree WIP and publish a cross-harness HandoffCapsule",
		Long: `Snapshot uncommitted worktree changes to refs/nomos/handoffs/<KEY> and mark
the distributed claim HANDED_OFF with diagnostics, CapBAC budget, and hypotheses.`,
		Example: `  nomos task handoff SUB-101 --diagnostics "store.go:42 nil pointer" --hypothesis "tried retry loop"
  nomos task handoff SUB-101 --offline`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return ExecuteTaskHandoff(cmd.OutOrStdout(), args[0], opts)
		},
	}
	cmd.Flags().StringSliceVar(&opts.Diagnostics, "diagnostics", nil, "Last verification file:line diagnostics to embed in HandoffCapsule")
	cmd.Flags().StringSliceVar(&opts.Hypotheses, "hypothesis", nil, "Attempted or failed hypotheses to pass to the incoming agent")
	cmd.Flags().BoolVar(&opts.Offline, "offline", false, "Publish handoff refs locally without pushing to remote")
	cmd.Flags().StringVar(&opts.Remote, "remote", "", "Git remote name (defaults to coordination.remote or origin)")
	cmd.Flags().StringVar(&opts.SeatID, "seat", "", "Override seat identifier")
	cmd.Flags().StringVar(&opts.Harness, "harness", "", "Outgoing Tier 1 coding agent harness identifier")
	cmd.Flags().IntVar(&opts.TTL, "ttl", 0, "Claim lease TTL in seconds (minimum 60)")
	cmd.Flags().BoolVar(&opts.JSONOut, tui.FlagNameJSON, false, "Emit structured JSON output")
	return cmd
}

// NewTaskTakeoverCmd constructs the canonical 'nomos task takeover' subcommand.
func NewTaskTakeoverCmd() *cobra.Command {
	var opts TaskTakeoverOpts
	cmd := &cobra.Command{
		Use:   "takeover <KEY>",
		Short: "Take over a handed-off or expired distributed task claim and hydrate worktree",
		Long: `Atomically claim ownership of a HANDED_OFF or TTL-expired distributed task,
restore its WIP worktree from refs/nomos/handoffs/<KEY>, and mint a fresh CapBAC lease.`,
		Example: `  nomos task takeover SUB-101
  nomos task takeover SUB-101 --harness opencode --seat worker-2
  nomos task takeover SUB-101 --force --reason "previous sandbox terminated"`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return ExecuteTaskTakeover(cmd.OutOrStdout(), args[0], opts)
		},
	}
	cmd.Flags().BoolVar(&opts.Force, "force", false, "Override a live non-expired claim (requires --reason)")
	cmd.Flags().StringVar(&opts.Reason, "reason", "", "Audit reason required when --force overrides a live claim")
	cmd.Flags().BoolVar(&opts.Offline, "offline", false, "Take over local claim refs without remote push/fetch")
	cmd.Flags().StringVar(&opts.Remote, "remote", "", "Git remote name (defaults to coordination.remote or origin)")
	cmd.Flags().StringVar(&opts.SeatID, "seat", "", "Override incoming seat identifier")
	cmd.Flags().StringVar(&opts.Harness, "harness", "", "Incoming Tier 1 coding agent harness identifier")
	cmd.Flags().IntVar(&opts.TTL, "ttl", 0, "New claim lease TTL in seconds (minimum 60)")
	cmd.Flags().BoolVar(&opts.JSONOut, tui.FlagNameJSON, false, "Emit structured JSON output")
	return cmd
}

// ExecuteTaskHandoff snapshots worktree WIP, records HandoffCapsule, and revokes the local CapBAC lease.
func ExecuteTaskHandoff(out io.Writer, rawKey string, opts TaskHandoffOpts) error {
	key, err := claims.ValidateClaimKey(rawKey)
	if err != nil {
		return err
	}
	mgr, err := workspace.NewManager("")
	if err != nil {
		return err
	}
	cfg, cfgErr := config.LoadConfig(mgr.RepoRoot)
	if cfgErr != nil {
		cfg = nil
	}
	wtPath := mgr.WorktreePath(key)
	ttl := resolveEffectiveTTL(cfg, opts.TTL)
	env, err := claims.HandoffClaim(mgr.RepoRoot, wtPath, key, claims.HandoffOptions{
		Remote:              resolveClaimRemote(cfg, opts.Remote),
		SeatID:              opts.SeatID,
		Harness:             opts.Harness,
		Diagnostics:         opts.Diagnostics,
		Hypotheses:          opts.Hypotheses,
		RemainingStepBudget: readRemainingCapBACBudget(key),
		TTLSeconds:          ttl,
		Offline:             opts.Offline,
	})
	if err != nil {
		return err
	}
	RevokeActiveLease(key)
	if opts.JSONOut {
		return EmitStructuredJSON(out, env)
	}
	renderHandoffSummary(out, env)
	return nil
}

// ExecuteTaskTakeover performs CAS lease takeover, restores the task worktree, and mints a fresh CapBAC lease.
func ExecuteTaskTakeover(out io.Writer, rawKey string, opts TaskTakeoverOpts) error {
	key, err := claims.ValidateClaimKey(rawKey)
	if err != nil {
		return err
	}
	mgr, err := workspace.NewManager("")
	if err != nil {
		return err
	}
	cfg, cfgErr := config.LoadConfig(mgr.RepoRoot)
	if cfgErr != nil {
		cfg = nil
	}
	res, err := claims.TakeoverClaim(mgr.RepoRoot, key, claims.TakeoverOptions{
		Remote:     resolveClaimRemote(cfg, opts.Remote),
		SeatID:     opts.SeatID,
		Harness:    opts.Harness,
		Force:      opts.Force,
		Reason:     opts.Reason,
		TTLSeconds: resolveEffectiveTTL(cfg, opts.TTL),
		Offline:    opts.Offline,
	})
	if err != nil {
		return err
	}
	wtPath, wErr := hydrateTakeoverWorktree(mgr, key, res.RestoredCommitSHA)
	if wErr != nil {
		return wErr
	}
	if tErr := ensureLocalTaskForTakeover(mgr.RepoRoot, key, res.Envelope); tErr != nil {
		return tErr
	}
	if lErr := PersistStartedLease(types.PhaseEdit, key, wtPath); lErr != nil {
		return lErr
	}
	AllocateWorktreeMTPO(mgr.RepoRoot, key, wtPath)
	if opts.JSONOut {
		return EmitStructuredJSON(out, res)
	}
	renderTakeoverBrief(out, key, wtPath, mgr.RepoRoot, res)
	return nil
}

func hydrateTakeoverWorktree(mgr *workspace.Manager, key, restoredSHA string) (string, error) {
	wtPath := mgr.WorktreePath(key)
	if _, statErr := os.Stat(filepath.Join(wtPath, constants.DirGit)); statErr != nil && strings.TrimSpace(restoredSHA) != "" {
		branchRef := "refs/heads/" + mgr.BranchName(key)
		if out, uErr := workspace.RunSafeGit(mgr.RepoRoot, "update-ref", branchRef, restoredSHA); uErr != nil {
			return "", types.NewNomosError(types.ErrCodeSubstrate, "failed restoring branch %s to %s: %s", branchRef, restoredSHA, strings.TrimSpace(string(out)))
		}
	}
	return mgr.CreateWorktree(key)
}

func resolveEffectiveTTL(cfg *config.EcosystemConfig, override int) int {
	if override > 0 {
		return override
	}
	if cfg != nil && cfg.Coordination != nil {
		return cfg.Coordination.EffectiveClaimTTLSeconds()
	}
	return config.DefaultClaimTTLSeconds
}

func readRemainingCapBACBudget(key string) int {
	db, err := storage.OpenDB("")
	if err != nil {
		return 0
	}
	defer func() {
		if cErr := db.Close(); cErr != nil {
			// best-effort close
		}
	}()
	if _, _, budget, used, lErr := storage.GetActiveLease(db, key); lErr == nil && budget > used {
		return budget - used
	}
	return 0
}

func ensureLocalTaskForTakeover(repoRoot, key string, env *claims.ClaimEnvelope) error {
	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil {
		return err
	}
	closeStore := func(opErr error) error {
		if cErr := store.Close(); cErr != nil && opErr == nil {
			return cErr
		}
		return opErr
	}
	if existing, gErr := store.GetTask(key); gErr == nil && existing != nil {
		existing.Status = task.StatusEdit
		if len(existing.ScopePaths) == 0 && env != nil && len(env.ScopePaths) > 0 {
			existing.ScopePaths = append([]string(nil), env.ScopePaths...)
		}
		return closeStore(store.UpdateTask(*existing))
	}
	plane, schema := "substrate", task.SchemaSubstrate
	if strings.HasPrefix(key, "INT-") {
		plane, schema = "intent", task.SchemaIntent
	}
	var scopePaths []string
	if env != nil && len(env.ScopePaths) > 0 {
		scopePaths = append([]string(nil), env.ScopePaths...)
	}
	rec := task.TaskRecord{
		Key:        key,
		Plane:      plane,
		Project:    filepath.Base(strings.TrimSpace(repoRoot)),
		SchemaType: schema,
		Title:      "Distributed takeover for " + key,
		ScopePaths: scopePaths,
		VerifyCmd:  "nomos verify",
		Status:     task.StatusEdit,
		Tier:       task.Tier1,
		Priority:   50,
	}
	return closeStore(store.CreateTask(rec))
}

func renderHandoffSummary(out io.Writer, env *claims.ClaimEnvelope) {
	sha := ""
	diagCount, hypCount := 0, 0
	if env.Handoff != nil {
		sha = env.Handoff.CheckpointSHA
		diagCount = len(env.Handoff.LastVerifyDiagnostics)
		hypCount = len(env.Handoff.FailedHypotheses)
	}
	fmt.Fprintf(out, "📦 Handed off %s (ref: %s, commit: %s, diagnostics: %d, hypotheses: %d)\n",
		tui.StyleTaskKey(env.TaskKey), env.HandoffRef, sha, diagCount, hypCount)
}

func renderTakeoverBrief(out io.Writer, key, wtPath, repoRoot string, res *claims.TakeoverResult) {
	fmt.Fprintf(out, "🤝 Took over %s into %s (seat: %s, harness: %s)\n",
		tui.StyleTaskKey(key), wtPath, res.Envelope.SeatID, res.Envelope.Harness)
	if res.Forced {
		fmt.Fprintf(out, "  ⚠️  Forced override of %q (reason: %s)\n", res.Envelope.PreviousHolder, res.Envelope.ForceReason)
	}
	if res.PreviousHandoff != nil {
		fmt.Fprintf(out, "  📌 Handoff SHA: %s · Prior CapBAC budget remaining: %d\n",
			res.PreviousHandoff.CheckpointSHA, res.PreviousHandoff.RemainingStepBudget)
		for _, d := range res.PreviousHandoff.LastVerifyDiagnostics {
			fmt.Fprintf(out, "  🧪 Diagnostic: %s\n", d)
		}
		for _, h := range res.PreviousHandoff.FailedHypotheses {
			fmt.Fprintf(out, "  🧭 Hypothesis: %s\n", h)
		}
	}
	tui.RenderPhaseTransitionNextActions(out, types.PhaseEdit, key, wtPath, repoRoot)
}
