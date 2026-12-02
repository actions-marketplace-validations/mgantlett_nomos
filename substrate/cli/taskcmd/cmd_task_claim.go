// @intent task_lifecycle_cli_spec.md
package taskcmd

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task/claims"
	"github.com/spf13/cobra"
)

// TaskClaimOpts configures 'nomos task claim' subcommand execution.
type TaskClaimOpts struct {
	List    bool
	Renew   bool
	Release bool
	Sync    bool
	Offline bool
	Remote  string
	SeatID  string
	Harness string
	Paths   []string
	Symbols []string
	TTL     int
	JSONOut bool
}

// NewTaskClaimCmd constructs the canonical 'nomos task claim' subcommand.
func NewTaskClaimCmd() *cobra.Command {
	var opts TaskClaimOpts
	cmd := &cobra.Command{
		Use:   "claim [KEY]",
		Short: "Acquire, inspect, renew, or release zero-SaaS Git-ref distributed task claims",
		Long: `Manage distributed zero-SaaS task claims stored under refs/nomos/claims/<KEY>.
Acquire, renew, list, or release claims using atomic Git compare-and-swap.`,
		Example: `  nomos task claim --list
  nomos task claim SUB-101 --paths substrate/cli/
  nomos task claim SUB-101 --renew
  nomos task claim SUB-101 --release`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return ExecuteTaskClaim(cmd.OutOrStdout(), args, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.List, "list", false, "List all distributed task claims")
	cmd.Flags().BoolVar(&opts.Renew, "renew", false, "Renew lease heartbeat for KEY")
	cmd.Flags().BoolVar(&opts.Release, "release", false, "Release distributed claim for KEY")
	cmd.Flags().BoolVar(&opts.Sync, "sync", true, "Synchronize claim refs with Git remote")
	cmd.Flags().BoolVar(&opts.Offline, "offline", false, "Operate on local claim refs without remote push/fetch")
	cmd.Flags().StringVar(&opts.Remote, "remote", "", "Git remote name (defaults to coordination.remote or origin)")
	cmd.Flags().StringVar(&opts.SeatID, "seat", "", "Override seat identifier")
	cmd.Flags().StringVar(&opts.Harness, "harness", "", "Tier 1 coding agent harness identifier")
	cmd.Flags().StringSliceVar(&opts.Paths, "paths", nil, "Target relative file paths claimed by this task")
	cmd.Flags().StringSliceVar(&opts.Symbols, "symbols", nil, "Target exported AST symbols claimed by this task")
	cmd.Flags().IntVar(&opts.TTL, "ttl", 0, "Claim lease TTL in seconds (minimum 60)")
	cmd.Flags().BoolVar(&opts.JSONOut, tui.FlagNameJSON, false, "Emit structured JSON output")
	return cmd
}

// ExecuteTaskClaim runs list, acquire, renew, or release claim operations against repoRoot.
func ExecuteTaskClaim(out io.Writer, args []string, opts TaskClaimOpts) error {
	repoRoot, err := workspace.FindRepoRoot("")
	if err != nil {
		return err
	}
	cfg, cfgErr := config.LoadConfig(repoRoot)
	if cfgErr != nil {
		cfg = nil
	}
	remote := resolveClaimRemote(cfg, opts.Remote)
	offline := opts.Offline || !opts.Sync
	if opts.List || len(args) == 0 {
		return runClaimList(out, repoRoot, remote, offline, opts.JSONOut)
	}
	key := strings.ToUpper(strings.TrimSpace(args[0]))
	if opts.Release {
		if rErr := claims.ReleaseClaim(repoRoot, key, remote, offline); rErr != nil {
			return rErr
		}
		if opts.JSONOut {
			return EmitStructuredJSON(out, map[string]any{"released": true, "task_key": key})
		}
		fmt.Fprintf(out, "🔓 Released distributed claim %s\n", tui.StyleTaskKey(key))
		return nil
	}
	cOpts := buildClaimOptionsFromCmd(key, cfg, remote, offline, opts)
	if opts.Renew {
		env, rErr := claims.RenewClaim(repoRoot, key, cOpts)
		if rErr != nil {
			return rErr
		}
		return renderClaimMutation(out, "Renewed", env, opts.JSONOut)
	}
	env, aErr := claims.AcquireClaim(repoRoot, key, cOpts)
	if aErr != nil {
		return aErr
	}
	return renderClaimMutation(out, "Acquired", env, opts.JSONOut)
}

func runClaimList(out io.Writer, repoRoot, remote string, offline, jsonOut bool) error {
	if !offline {
		if fErr := claims.FetchClaims(repoRoot, remote, claims.DefaultFetchTimeout); fErr != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Warning: remote claim fetch failed; showing local cache: %v\n", fErr)
		}
	}
	list, err := claims.ListLocalClaims(repoRoot)
	if err != nil {
		return err
	}
	if jsonOut {
		return EmitStructuredJSON(out, list)
	}
	renderClaimTable(out, list)
	return nil
}

func renderClaimMutation(out io.Writer, verb string, env *claims.ClaimEnvelope, jsonOut bool) error {
	if jsonOut {
		return EmitStructuredJSON(out, env)
	}
	rem := env.RemainingTTL(time.Now().UTC()).Round(time.Second)
	fmt.Fprintf(out, "🔒 %s distributed claim %s (seat: %s, harness: %s, TTL: %s)\n",
		verb, tui.StyleTaskKey(env.TaskKey), env.SeatID, env.Harness, rem)
	return nil
}

func renderClaimTable(out io.Writer, list []claims.ClaimEnvelope) {
	fmt.Fprintln(out, tui.RenderBrandTitle("🔒 Distributed Task Claims (refs/nomos/claims/*)"))
	fmt.Fprintln(out, tui.UiRule(tui.RuleStandard))
	if len(list) == 0 {
		fmt.Fprintf(out, "  %s\n", tui.UiMutedStyle.Render("(No active distributed claims)"))
		fmt.Fprintln(out, tui.UiRule(tui.RuleStandard))
		return
	}
	now := time.Now().UTC()
	for _, c := range list {
		state := c.Status
		if c.IsExpired(now) {
			state = "EXPIRED"
		}
		rem := c.RemainingTTL(now).Round(time.Second)
		fmt.Fprintf(out, "  %s  %-10s  %-22s  %-12s  TTL %s\n",
			tui.StyleTaskKeyWidth(c.TaskKey, 10), state, c.SeatID, c.Harness, rem)
	}
	fmt.Fprintln(out, tui.UiRule(tui.RuleStandard))
}

func buildClaimOptionsFromCmd(key string, cfg *config.EcosystemConfig, remote string, offline bool, opts TaskClaimOpts) claims.ClaimOptions {
	ttl := opts.TTL
	if ttl <= 0 && cfg != nil && cfg.Coordination != nil {
		ttl = cfg.Coordination.EffectiveClaimTTLSeconds()
	}
	paths := opts.Paths
	if len(paths) == 0 {
		if rec := lookupTaskRecordBestEffort(key); rec != nil {
			paths = rec.ScopePaths
		}
	}
	return claims.ClaimOptions{
		Remote:       remote,
		SeatID:       opts.SeatID,
		Harness:      opts.Harness,
		ScopePaths:   paths,
		ScopeSymbols: opts.Symbols,
		TTLSeconds:   ttl,
		Offline:      offline,
	}
}

func resolveClaimRemote(cfg *config.EcosystemConfig, explicit string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	if cfg != nil && cfg.Coordination != nil {
		return cfg.Coordination.EffectiveRemote()
	}
	return config.DefaultCoordinationRemote
}

func validateDistributedClaimPrereq(repoRoot string, cfg *config.EcosystemConfig) bool {
	return cfg != nil && cfg.Coordination != nil && cfg.Coordination.IsDistributed() && strings.TrimSpace(repoRoot) != ""
}
