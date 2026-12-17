// Package hookcmd enforces PreToolUse, PostToolUse, SessionStart, and Stop agent lifecycle hooks.
// @intent task_lifecycle_cli_spec.md
// @intent nomos_hermetic_worktree_spec.md
package hookcmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/spf13/cobra"
)

// Canonical Cursor and agent hook manifest path tokens.
const (
	CursorDirToken = ".cursor"
	AgentsDirToken = ".agents"
	HooksFileName  = "hooks.json"
)

// NewHookCmd constructs the canonical 'nomos hook' command group.
// @intent task_lifecycle_cli_spec.md
func NewHookCmd(rootVersion string, installSubCmd *cobra.Command) *cobra.Command {
	var hermeticDir string
	var containerSandbox bool
	var budgetSec int
	var advFlags hookAdvisoryFlags

	cmd := &cobra.Command{
		Use:   "hook",
		Short: "Execute compiled zero-dependency agent lifecycle hooks (session-start, pre-tool, post-tool, stop, install)",
		Long: `Native compiled Go hook interceptors for Tier 1 coding agents (Claude Code, Codex CLI, Gemini CLI, OpenCode, Cursor, Windsurf, VS Code, Antigravity).
Reads JSON hook payloads from stdin with zero external jq/bash/python dependencies.`,
		Example: tui.HelpHookExample,
	}

	cmd.PersistentFlags().StringVar(&hermeticDir, "hermetic-dir", "", "Confine file mutations and shell paths to a container/sandbox root directory")
	cmd.PersistentFlags().BoolVar(&containerSandbox, "container-sandbox", false, "Enable disposable benchmark container governance (blocks verifier/solution tampering while permitting OS-wide task paths)")
	cmd.PersistentFlags().IntVar(&budgetSec, "budget-sec", 0, "Optional session wall-clock budget in seconds for PostToolUse checkpoint advisories")
	cmd.PersistentFlags().IntVar(&advFlags.warnPct, "budget-warn-pct", 0, "Bounded budget warning checkpoint percentage [25..90] (default 75, env NOMOS_BUDGET_WARN_PCT)")
	cmd.PersistentFlags().IntVar(&advFlags.critPct, "budget-crit-pct", 0, "Bounded budget critical checkpoint percentage [50..99] (default 90, env NOMOS_BUDGET_CRIT_PCT)")
	cmd.PersistentFlags().IntVar(&advFlags.loopStrikes, "loop-strikes", 0, "Bounded identical-failure loop circuit-breaker threshold [2..10] (default 3, env NOMOS_LOOP_STRIKES)")
	cmd.PersistentFlags().StringVar(&advFlags.advisoryStyle, "advisory-style", "", "PostToolUse advisory style: standard or terse (default standard, env NOMOS_ADVISORY_STYLE)")
	cmd.PersistentFlags().StringVar(&advFlags.advisoryProfile, "advisory-profile", "", "Model pacing preset: standard or carbon (default standard, env NOMOS_ADVISORY_PROFILE)")

	cmd.AddCommand(
		newHookSessionStartCmd(&hermeticDir, &containerSandbox, &budgetSec, rootVersion),
		newHookPreToolCmd(&hermeticDir, &containerSandbox, &budgetSec, &advFlags),
		newHookPostToolCmd(&hermeticDir, &containerSandbox, &budgetSec, &advFlags),
		newHookStopCmd(&hermeticDir, &containerSandbox, &budgetSec),
		newHookPostCommitCmd(),
		newHookPrePushCmd(),
		newHookGitIngressCmd(),
	)
	if installSubCmd != nil {
		cmd.AddCommand(installSubCmd)
	}
	return cmd
}

func newHookSessionStartCmd(hermeticDir *string, containerSandbox *bool, budgetSec *int, rootVersion string) *cobra.Command {
	return &cobra.Command{
		Use:     "session-start",
		Short:   "Execute SessionStart orientation handshake from JSON stdin payload",
		Long:    tui.HelpHookSessionStartLong,
		Example: tui.HelpHookSessionStartExample,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return shellguard.WriteEmptyJSON(cmd.OutOrStdout())
			}
			payload := shellguard.ParseHookPayload(raw)
			effContainer := resolveEffectiveContainerSandbox(*containerSandbox)
			effBudget := resolveEffectiveBudgetSeconds(*budgetSec)
			ensureSessionBudgetStamp(payload, *hermeticDir, effBudget)
			targetDir := shellguard.ResolveWorkspaceDir(payload, *hermeticDir)
			recordHookSessionEventWithMode(sessionHookStageStart, payload, *hermeticDir, effContainer, hookSessionOutcome{})
			banner := resolveSessionStartBanner(targetDir, *hermeticDir, effContainer, effBudget, rootVersion, cmd.ErrOrStderr())
			return shellguard.EncodeSessionStart(cmd.OutOrStdout(), payload, banner)
		},
	}
}

func newHookPreToolCmd(hermeticDir *string, containerSandbox *bool, budgetSec *int, advFlags *hookAdvisoryFlags) *cobra.Command {
	return &cobra.Command{
		Use:     "pre-tool",
		Short:   "Evaluate Law 3 boundary isolation and Law 7 command safety on PreToolUse payload",
		Long:    tui.HelpHookPreToolLong,
		Example: tui.HelpHookPreToolExample,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return shellguard.EncodePreToolDecision(cmd.OutOrStdout(), nil, shellguard.AllowDecision())
			}
			payload := shellguard.ParseHookPayload(raw)
			effContainer := resolveEffectiveContainerSandbox(*containerSandbox)
			effBudget := resolveEffectiveBudgetSeconds(*budgetSec)
			ensureSessionBudgetStamp(payload, *hermeticDir, effBudget)
			dec := dispatchPreToolHook(payload, *hermeticDir, effContainer, advFlags.resolve())
			if dec.Decision != hookDecisionDeny && dec.Decision != hookDecisionAsk && effContainer && *hermeticDir == "" && effBudget > 0 {
				dec = evaluatePreToolBudgetTimeoutGuard(payload, *hermeticDir, effBudget, 0)
			}
			recordPreToolSessionTraceWithMode(payload, *hermeticDir, effContainer, dec.Decision == hookDecisionDeny)
			recordHookSessionEventWithMode(sessionHookStagePreTool, payload, *hermeticDir, effContainer, hookSessionOutcome{reason: dec.Reason, denied: dec.Decision == hookDecisionDeny})
			if dec.Decision == hookDecisionDeny {
				recordPreToolShieldDeny(payload, *hermeticDir, dec.Reason)
			}
			return shellguard.EncodePreToolDecision(cmd.OutOrStdout(), payload, dec)
		},
	}
}

func newHookPostToolCmd(hermeticDir *string, containerSandbox *bool, budgetSec *int, advFlags *hookAdvisoryFlags) *cobra.Command {
	return &cobra.Command{
		Use:     "post-tool",
		Short:   "Evaluate Law 4 zero-footprint in-memory AST and syntax radar on PostToolUse payload",
		Long:    tui.HelpHookPostToolLong,
		Example: tui.HelpHookPostToolExample,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return shellguard.WriteEmptyJSON(cmd.OutOrStdout())
			}
			payload := shellguard.ParseHookPayload(raw)
			if payload.IsPostInvoke {
				return shellguard.EncodeSessionStart(cmd.OutOrStdout(), payload, popAntigravityAdvisory(payload, *hermeticDir))
			}
			effContainer := resolveEffectiveContainerSandbox(*containerSandbox)
			msg := dispatchPostToolHook(payload, *hermeticDir, effContainer, resolveEffectiveBudgetSeconds(*budgetSec), advFlags.resolve())
			if payload.IsAntigravityEvent && payload.SessionID != "" {
				queueAntigravityAdvisory(payload, *hermeticDir, msg)
				return shellguard.WriteEmptyJSON(cmd.OutOrStdout())
			}
			return shellguard.EncodePostToolAdvisory(cmd.OutOrStdout(), payload, msg)
		},
	}
}

func dispatchPreToolHook(payload *shellguard.HookPayload, hermeticDir string, containerSandbox bool, profile HookAdvisoryProfile) shellguard.HookDecision {
	var dec shellguard.HookDecision
	if containerSandbox && hermeticDir == "" {
		dec = EvaluateContainerPreToolHookWithProfile(payload, profile)
	} else {
		dec = EvaluatePreToolHookWithProfile(payload, hermeticDir, profile)
	}
	if dec.Decision == hookDecisionDeny || dec.Decision == hookDecisionAsk {
		return dec
	}
	return evaluateReadSpiralSearchCircuitBreakerWithMode(payload, hermeticDir, containerSandbox)
}

func dispatchPostToolHook(payload *shellguard.HookPayload, hermeticDir string, containerSandbox bool, budgetSec int, profile HookAdvisoryProfile) string {
	recordPostToolSessionTraceWithMode(payload, hermeticDir, containerSandbox)
	recordHookSessionEventWithMode(sessionHookStagePostTool, payload, hermeticDir, containerSandbox, hookSessionOutcome{})
	budgetMsg := evaluateSessionBudgetRadarWithProfile(payload, hermeticDir, budgetSec, profile)
	wsDir := shellguard.ResolveWorkspaceDir(payload, hermeticDir)
	var churnMsg string
	if !containerSandbox || hasExplicitNomosConfig(wsDir, wsDir) {
		churnMsg = evaluateWorktreeChurnAdvisory(payload, hermeticDir, profile.AdvisoryStyle)
	}
	pacingMsg := evaluateReadSpiralAdvisoryWithMode(payload, hermeticDir, containerSandbox, profile)
	healthMsg := evaluateVerifiedHostHealthWithStyle(payload, hermeticDir, profile.AdvisoryStyle)
	var syntaxMsg string
	if containerSandbox && hermeticDir == "" {
		syntaxMsg = EvaluateContainerPostToolHook(payload)
	} else {
		syntaxMsg = EvaluatePostToolHook(payload, hermeticDir)
	}
	return joinHookAdvisories(joinHookAdvisories(joinHookAdvisories(joinHookAdvisories(budgetMsg, churnMsg), pacingMsg), healthMsg), syntaxMsg)
}

func resolveAntigravityPendingPath(p *shellguard.HookPayload, hermeticDir string) string {
	if p == nil {
		return ""
	}
	seed := shellguard.FirstNonEmpty(strings.TrimSpace(p.SessionID), filepath.Clean(shellguard.ResolveWorkspaceDir(p, hermeticDir)))
	return hookCacheFilePath("nomos-hook-agy-adv-", seed, ".txt")
}

func queueAntigravityAdvisory(p *shellguard.HookPayload, hermeticDir, msg string) {
	trimmed, path := strings.TrimSpace(msg), resolveAntigravityPendingPath(p, hermeticDir)
	if trimmed == "" || path == "" {
		return
	}
	existing := readRegularTrimmed(path)
	combined := trimmed
	if existing != "" {
		if strings.Contains(existing, trimmed) {
			combined = existing
		} else {
			combined = existing + "\n" + trimmed
		}
	}
	if wErr := os.WriteFile(path, []byte(combined), 0600); wErr != nil {
		return
	}
}

func readRegularTrimmed(path string) string {
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() {
		if raw, rErr := os.ReadFile(path); rErr == nil {
			return strings.TrimSpace(string(raw))
		}
	}
	return ""
}

func popAntigravityAdvisory(p *shellguard.HookPayload, hermeticDir string) string {
	path := resolveAntigravityPendingPath(p, hermeticDir)
	if path == "" {
		return ""
	}
	content := readRegularTrimmed(path)
	if rmErr := os.Remove(path); rmErr != nil && content == "" {
		return ""
	}
	return content
}

func resolveSessionStartBanner(targetDir, hermeticDir string, effContainer bool, effBudget int, rootVersion string, errOut io.Writer) string {
	hookRoot, foundRepo := resolveSessionHookRoot(targetDir)
	if effContainer && hermeticDir == "" && !hasExplicitNomosConfig(hookRoot, hookRoot) {
		return shellguard.FormatContainerRuntimeBrief(targetDir, effBudget, rootVersion)
	}
	if isFilesystemRootPath(hookRoot) {
		return ""
	}
	prepareSessionHookWorkspace(hookRoot, errOut)
	ingressAlert := ""
	if foundRepo || hasExplicitNomosConfig(hookRoot, hookRoot) {
		ingressAlert = EvaluateSessionStartIngressPreflight(hookRoot)
	}
	ev, sErr := handshake.SynthesizeDynamicHandshake(hookRoot)
	if sErr != nil || ev == nil {
		return ingressAlert
	}
	return joinHookAdvisories(ingressAlert, formatHandshakeBanner(ev, hookRoot, hermeticDir == "" && !effContainer, effContainer, rootVersion))
}

func resolveSessionHookRoot(targetDir string) (string, bool) {
	if pr, pErr := workspace.FindRepoRoot(targetDir); pErr == nil && !isFilesystemRootPath(pr) {
		return pr, true
	}
	return targetDir, false
}

func prepareSessionHookWorkspace(hookRoot string, errOut io.Writer) {
	if _, hErr := workspace.EnsureHooksInstalled(hookRoot); hErr != nil && errOut != nil {
		// non-fatal in read-only containers
	}
	if rErr := capbac.ResetWorkspaceFlowState(hookRoot); rErr != nil && errOut != nil {
		// non-fatal in read-only containers
	}
}

func isFilesystemRootPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	clean := filepath.Clean(trimmed)
	return trimmed == "" || clean == filepath.Dir(clean)
}

// FormatPlainHandshakeBanner renders a plain-text SessionStart handshake banner without update checks.
// @intent task_lifecycle_cli_spec.md
func FormatPlainHandshakeBanner(ev *handshake.HandshakeEvent) string {
	return FormatPlainHandshakeBannerWithRoot(ev, "", false, "")
}

// FormatPlainHandshakeBannerWithRoot renders a plain-text SessionStart handshake banner with optional drift/update checks.
// @intent task_lifecycle_cli_spec.md
func FormatPlainHandshakeBannerWithRoot(ev *handshake.HandshakeEvent, hookRoot string, allowUpdateCheck bool, rootVersion string) string {
	return formatHandshakeBanner(ev, hookRoot, allowUpdateCheck, false, rootVersion)
}

func formatHandshakeBanner(ev *handshake.HandshakeEvent, hookRoot string, allowUpdateCheck, containerSandbox bool, rootVersion string) string {
	var b strings.Builder
	b.WriteString("Nomos JIT Session Handshake\n")
	b.WriteString(fmt.Sprintf("  Active Repository : %s\n", ev.Repository))
	if ev.ActiveTask != "" {
		b.WriteString(fmt.Sprintf("  Workspace Phase   : %s (Task: %s)\n", ev.Phase, ev.ActiveTask))
	} else {
		b.WriteString(fmt.Sprintf("  Workspace Phase   : %s (Trunk baseline)\n", ev.Phase))
	}
	if len(ev.ActiveWorktrees) > 0 {
		b.WriteString(fmt.Sprintf("  Active Worktrees  : [%s] (isolated - safe to run parallel tasks)\n", strings.Join(ev.ActiveWorktrees, ", ")))
	}
	b.WriteString(fmt.Sprintf("  DoD Quality Gates : %d deterministic gates active\n", ev.GateCount))
	handshake.AppendPlainBrownfieldTopology(&b, ev)
	if len(ev.ReadyWavefront) > 0 {
		b.WriteString(fmt.Sprintf("  Ready Wavefront   : [%s]\n", strings.Join(ev.ReadyWavefront, ", ")))
	}
	appendPlainUpdateAndDriftAdvisories(&b, hookRoot, allowUpdateCheck, rootVersion)
	handshake.AppendPlainWorkspaceHull(&b, hookRoot, containerSandbox)
	handshake.AppendPlainTurnZeroTelemetry(&b, ev, containerSandbox)
	return b.String()
}

func appendPlainUpdateAndDriftAdvisories(b *strings.Builder, hookRoot string, allowUpdateCheck bool, rootVersion string) {
	if allowUpdateCheck && rootVersion != "" {
		binPath, _ := initcmd.ResolveCurrentBinaryPath() // best-effort binary path lookup
		if updNotice := initcmd.RefreshAndFormatUpdateNotice(rootVersion, binPath, time.Now()); updNotice != "" {
			b.WriteString(fmt.Sprintf("  Update Available  : %s\n", updNotice))
		}
	}
	if hookRoot != "" {
		if driftNotice := initcmd.FormatWorkspaceDriftNotice(hookRoot); driftNotice != "" {
			b.WriteString(fmt.Sprintf("  Contract Sync     : %s\n", driftNotice))
		}
	}
}

func resolveDirOrCwd(targetDir string) (string, bool) {
	if dir := strings.TrimSpace(targetDir); dir != "" {
		return dir, true
	}
	cwd, err := os.Getwd()
	return cwd, err == nil
}

func newHookPrePushCmd() *cobra.Command {
	var targetDir string
	cmd := &cobra.Command{
		Use: "pre-push", Short: "Enforce CapBAC IFC release-sink taint check during Git pre-push hooks",
		Long: tui.HelpHookPrePushLong, Example: tui.HelpHookPrePushExample,
		RunE: func(_ *cobra.Command, _ []string) error {
			if dir, ok := resolveDirOrCwd(targetDir); ok {
				return EvaluatePrePushIFCGate(dir)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&targetDir, "dir", "d", "", "Target repository directory (defaults to current working directory)")
	return cmd
}

// EvaluatePrePushIFCGate enforces active CapBAC untrusted external and MCP taints for Git pre-push hooks.
// @intent nomos_hermetic_worktree_spec.md #CapabilityFlowGraph
func EvaluatePrePushIFCGate(targetDir string) error {
	cleanDir := filepath.Clean(strings.TrimSpace(targetDir))
	repoRoot := cleanDir
	if discovered, err := workspace.FindRepoRoot(cleanDir); err == nil && discovered != "" {
		repoRoot = discovered
	}
	for _, candidate := range []string{repoRoot, cleanDir} {
		if candidate != "" {
			if dec := capbac.CheckWorkspaceReleaseTaint(candidate); !dec.Allowed {
				return types.NewNomosError(types.ErrCodeBoundary, "%s", dec.Reason)
			}
		}
	}
	return nil
}
