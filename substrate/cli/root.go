// Package cli wires root Cobra command dispatch, verification caching, and Day-0 workspace initialization.
// @intent task_lifecycle_cli_spec.md
package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"github.com/mgantlett/nomos/substrate/cli/inspectcmd"
	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/telemetry"
	"github.com/spf13/cobra"
)

// RootCmdVersion defines the statutory release version of Nomos v4.
var RootCmdVersion = "4.48.0"

func init() {
	tui.ResolveAppVersion = func() string { return RootCmdVersion }
	tui.TemplatesFS = initTemplates
}

// NewRootCmd constructs the authoritative root Cobra command for Nomos.
func NewRootCmd() *cobra.Command {
	resolveAndActivateStartupLocale(os.Args[1:])
	var helpAgent bool
	var langFlag string
	rootCmd := &cobra.Command{
		Use:     "nomos",
		Version: RootCmdVersion,
		Short:   i18n.T("cli.root.short"),
		Long:    i18n.T("cli.root.long"),
		Example:       tui.HelpRootExample,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			if langFlag != "" {
				i18n.SetLocale(langFlag)
			}
			if shouldRecordCommandTelemetry(cmd) {
				telemetry.RecordInvocationSafe("", "cli-"+cmd.Name())
			}
		},
	}
	rootCmd.SetVersionTemplate(initcmd.FormatVersionOutput())
	rootCmd.Flags().BoolVar(&helpAgent, "help-agent", false, i18n.T("cli.root.flag.help_agent"))
	rootCmd.PersistentFlags().StringVar(&langFlag, "lang", "", i18n.T("cli.root.flag.lang"))

	agentGroup, hiddenAgentCmds := registerSubcommands(rootCmd)
	configureRootHelp(rootCmd, &helpAgent, &langFlag, agentGroup, hiddenAgentCmds)
	return rootCmd
}

func resolveAndActivateStartupLocale(args []string) {
	flagVal := i18n.ExtractLangFlagFromArgs(args)
	envVal := os.Getenv(i18n.EnvNomosLang)
	var cfgVal string
	if repoRoot, err := workspace.FindRepoRoot(""); err == nil && repoRoot != "" {
		if cfg, cErr := config.LoadConfig(repoRoot); cErr == nil && cfg != nil {
			cfgVal = cfg.Locale
		}
	}
	i18n.SetLocale(i18n.ResolveLocale(flagVal, envVal, cfgVal))
}

const groupAgent = "agent"

func applyLocalizedRootStrings(rootCmd *cobra.Command, agentGroup *cobra.Group, expandedAgent bool) {
	rootCmd.Short = i18n.T("cli.root.short")
	rootCmd.Long = i18n.T("cli.root.long")
	groupKeys := map[string]string{
		"quality":     "cli.root.group.quality",
		"lifecycle":   "cli.root.group.lifecycle",
		groupAgent:    "cli.root.group.agent",
		"worktrees":   "cli.root.group.worktrees",
		"diagnostics": "cli.root.group.diagnostics",
	}
	if expandedAgent {
		groupKeys[groupAgent] = "cli.root.group.agent_expanded"
	}
	for _, grp := range rootCmd.Groups() {
		if k, ok := groupKeys[grp.ID]; ok {
			grp.Title = i18n.T(k)
		}
	}
	if agentGroup != nil {
		agentGroup.Title = i18n.T(groupKeys[groupAgent])
	}
	if f := rootCmd.PersistentFlags().Lookup("lang"); f != nil {
		f.Usage = i18n.T("cli.root.flag.lang")
	}
	if f := rootCmd.Flags().Lookup("help-agent"); f != nil {
		f.Usage = i18n.T("cli.root.flag.help_agent")
	}
	subShortKeys := map[string]string{"init": "init.short", "xray": "xray.short", "handshake": "handshake.short"}
	for _, sub := range rootCmd.Commands() {
		if k, ok := subShortKeys[sub.Name()]; ok {
			sub.Short = i18n.T(k)
		}
	}
}

func configureRootHelp(rootCmd *cobra.Command, helpAgent *bool, langFlag *string, agentGroup *cobra.Group, hiddenAgentCmds []*cobra.Command) {
	bindHelpSubcommandAgentFlag(rootCmd, helpAgent)
	defaultHelp := rootCmd.HelpFunc()
	rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if langFlag != nil && *langFlag != "" {
			i18n.SetLocale(*langFlag)
		}
		applyLocalizedRootStrings(rootCmd, agentGroup, *helpAgent)
		if cmd != rootCmd {
			renderCobraHelpStyled(cmd, args, defaultHelp)
			return
		}
		if *helpAgent {
			setHiddenState(hiddenAgentCmds, false)
			renderCobraHelpStyled(cmd, args, defaultHelp)
			setHiddenState(hiddenAgentCmds, true)
			agentGroup.Title = i18n.T("cli.root.group.agent")
			return
		}
		renderCobraHelpStyled(cmd, args, defaultHelp)
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), "\n"+i18n.T("cli.root.help_agent_hint")); err != nil {
			return
		}
	})
}

func bindHelpSubcommandAgentFlag(rootCmd *cobra.Command, helpAgent *bool) {
	rootCmd.InitDefaultHelpCmd()
	for _, sub := range rootCmd.Commands() {
		if sub.Name() == "help" && sub.Flags().Lookup("help-agent") == nil {
			sub.Flags().BoolVar(helpAgent, "help-agent", false, "Show internal agent lifecycle and RPC commands")
		}
	}
}

func setHiddenState(cmds []*cobra.Command, hidden bool) {
	for _, sub := range cmds {
		sub.Hidden = hidden
	}
}

func shouldRecordCommandTelemetry(cmd *cobra.Command) bool {
	if cmd == nil || cmd.Name() == "" {
		return false
	}
	if cmd.Name() == "version" || cmd.Name() == "hook" || cmd.Name() == "mcp" {
		return false
	}
	for parent := cmd.Parent(); parent != nil; parent = parent.Parent() {
		if parent.Name() == "hook" {
			return false
		}
	}
	return true
}

// Execute parses command-line arguments, recovers internal runtime panics into the local
// diagnostic ring buffer, and executes the authoritative root command.
func Execute() (execErr error) {
	repoRoot, rErr := workspace.FindRepoRoot("")
	if rErr != nil {
		repoRoot = "."
	}
	defer func() {
		if rec := recover(); rec != nil {
			inspectcmd.RecordSubstrateAnomaly(repoRoot, "", "nomos", inspectcmd.AnomalyKindPanic, "cli.Execute", fmt.Sprint(rec), 0)
			execErr = types.NewNomosError(types.ErrCodeCore, "recovered internal substrate panic: %v", rec).
				WithRemedy("run 'nomos issue' to inspect and export a scrubbed local diagnostic report")
		}
	}()

	rootCmd := NewRootCmd()
	execErr = EnrichMissingPluginError(rootCmd.Execute())
	recordRootExecutionAnomaly(repoRoot, execErr)
	return execErr
}

// EnrichMissingPluginError attaches an external plugin remedy when an unknown root subcommand is invoked.
func EnrichMissingPluginError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	const prefix = `unknown command "`
	if !strings.Contains(msg, prefix) || !strings.Contains(msg, `for "nomos"`) {
		return err
	}
	start := strings.Index(msg, prefix) + len(prefix)
	rest := msg[start:]
	end := strings.IndexByte(rest, '"')
	if end <= 0 {
		return err
	}
	sub := rest[:end]
	if isCommandSuppressedByBoundary(sub) {
		return types.NewNomosError(types.ErrCodeCore, "command %q is suppressed in this repository by nomos.yaml boundary policy", sub).
			WithRemedy(fmt.Sprintf("run 'nomos %s' outside this repository (or in a workspace where %q is permitted), or invoke 'nomos-plugin-%s' directly", sub, sub, sub))
	}
	return types.NewNomosError(types.ErrCodeCore, "%s", msg).
		WithRemedy(fmt.Sprintf("install external plugin 'nomos-plugin-%s' on PATH if required (extensions: https://sophialabs.ca/sovereign)", sub))
}

func recordRootExecutionAnomaly(repoRoot string, err error) {
	if err == nil {
		return
	}
	var nErr *types.NomosError
	if errors.As(err, &nErr) && (nErr.Code == types.ErrCodeCore || nErr.Code == types.ErrCodeSubstrate) {
		inspectcmd.RecordSubstrateAnomaly(repoRoot, "", "nomos", inspectcmd.AnomalyKindSubstrateError, nErr.Code, nErr.Description, 0)
	}
}

func registerSubcommands(root *cobra.Command) (*cobra.Group, []*cobra.Command) {
	agentGroup := &cobra.Group{ID: groupAgent, Title: i18n.T("cli.root.group.agent")}
	root.AddGroup(
		&cobra.Group{ID: "quality", Title: i18n.T("cli.root.group.quality")},
		&cobra.Group{ID: "lifecycle", Title: i18n.T("cli.root.group.lifecycle")},
		agentGroup,
		&cobra.Group{ID: "worktrees", Title: i18n.T("cli.root.group.worktrees")},
		&cobra.Group{ID: "diagnostics", Title: i18n.T("cli.root.group.diagnostics")},
	)

	addCommandWithGroup(root, NewXrayCmd(), "quality")
	addCommandWithGroup(root, NewVerifyCmd(), "quality")
	physicsCmd := NewPhysicsCmd()
	addHiddenCommandWithGroup(root, physicsCmd, "quality")

	addCommandWithGroup(root, NewInitCmd(), "lifecycle")
	addCommandWithGroup(root, inspectcmd.NewStatusCmd(), "lifecycle")

	handshakeCmd := NewHandshakeCmd()
	hookCmd := hookcmd.NewHookCmd(RootCmdVersion, newHookInstallCmd())
	directiveCmd := inspectcmd.NewDirectiveCmd()
	capabilitiesCmd := inspectcmd.NewCapabilitiesCmd()
	sessionCmd := inspectcmd.NewSessionCmd()
	mcpCmd := inspectcmd.NewMCPCmd(RootCmdVersion)

	addHiddenCommandWithGroup(root, handshakeCmd, groupAgent)
	addHiddenCommandWithGroup(root, hookCmd, groupAgent)
	addHiddenCommandWithGroup(root, directiveCmd, groupAgent)
	addHiddenCommandWithGroup(root, capabilitiesCmd, groupAgent)
	addCommandWithGroup(root, inspectcmd.NewMemCmd(), groupAgent)
	addHiddenCommandWithGroup(root, sessionCmd, groupAgent)
	addCommandWithGroup(root, mcpCmd, groupAgent)

	addCommandWithGroup(root, NewTaskCmd(), "worktrees")

	addCommandWithGroup(root, inspectcmd.NewIssueCmd(), "diagnostics")
	addCommandWithGroup(root, initcmd.NewUpdateCmd(), "diagnostics")
	addCommandWithGroup(root, initcmd.NewVersionCmd(), "diagnostics")

	prohibited, allowed := resolveActivePluginBoundaries()
	tui.DiscoverPluginsWithAllowlist(root, prohibited, allowed)
	return agentGroup, []*cobra.Command{physicsCmd, handshakeCmd, hookCmd, directiveCmd, capabilitiesCmd, sessionCmd}
}

func resolveActivePluginBoundaries() ([]string, []string) {
	repoRoot, err := workspace.FindRepoRoot("")
	if err != nil || repoRoot == "" {
		return nil, nil
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || cfg == nil || !cfg.Governance.Boundary.Enforce {
		return nil, nil
	}
	return cfg.Governance.Boundary.ProhibitedCommands, cfg.Governance.Boundary.AllowedPlugins
}

func addCommandWithGroup(root *cobra.Command, cmd *cobra.Command, groupID string) {
	cmd.GroupID = groupID
	root.AddCommand(cmd)
}

func addHiddenCommandWithGroup(root *cobra.Command, cmd *cobra.Command, groupID string) {
	cmd.Hidden = true
	cmd.GroupID = groupID
	root.AddCommand(cmd)
}

const staleTrapSweepWindow = 7 * 24 * time.Hour

func runAutomaticSubstrateMaintenance(repoRoot string, force bool) {
	if iErr := initcmd.EnsureIDEBoundarySettings(repoRoot); iErr != nil {
		// best-effort IDE watcher boundary protection
	}
	if repoRoot != "" {
		if _, pErr := taskcmd.PruneWorkspaceOrphans(repoRoot, false); pErr != nil {
			// best-effort orphan worktree sweep
		}
	}
	if !storage.ShouldRunPeriodicMaintenance(force) {
		return
	}
	if _, err := storage.MaintainRuntimeStorage(true); err != nil {
		// best-effort background hygiene
	}
	store, err := mem.NewStore(config.ResolveMnemeDBPath())
	if err == nil {
		if repoRoot != "" {
			cleanRoot := filepath.Clean(repoRoot)
			mem.SweepRepoPitfallHygiene(store, cleanRoot, filepath.Base(cleanRoot), time.Now().UTC())
		}
		if _, mErr := store.Maintain(mem.MaintainOptions{RepoRoot: repoRoot}); mErr != nil {
			// best-effort Mneme compaction
		}
		if cErr := store.Close(); cErr != nil {
			// closed
		}
	}
	mem.SweepStaleTrapBuffers(repoRoot, staleTrapSweepWindow)
}

func distillAndMaintainOnSync(repoRoot, wtPath, key, walkthroughPath string, touchedFiles []string) {
	distillAndMaintainOnSyncContent(repoRoot, wtPath, key, readWalkthroughContent(walkthroughPath), touchedFiles)
}

func distillAndMaintainOnSyncContent(repoRoot, wtPath, key, wtContent string, touchedFiles []string) {
	if distilled, dErr := mem.DistillTaskLearnings(repoRoot, key, wtContent, touchedFiles); dErr == nil && distilled > 0 {
		printlnDistilledCount(distilled)
	}
	if tr := hookcmd.LoadHookSessionTrace(wtPath); tr != nil && len(tr.MutatedFiles) > 0 {
		if deadEnds, deErr := mem.RecordRolledBackDeadEnds(repoRoot, key, tr.MutatedFiles, touchedFiles, wtContent); deErr == nil && deadEnds > 0 {
			fmt.Printf("🧠 Nomos Learn: recorded %d rolled-back dead-end(s) into local Mneme\n", deadEnds)
		}
	}
	if patterns, pErr := mem.DistillVerifiedPattern(repoRoot, key, wtContent, touchedFiles); pErr == nil && patterns > 0 {
		fmt.Printf("🧠 Nomos Learn: distilled %d verified structural pattern(s) into local Mneme\n", patterns)
	}
	mem.RecordShieldEvent(repoRoot, mem.ShieldCategoryVerifiedCommit, "task-sync", hookcmd.ResolveTaskShieldBranch("", key), key)
	runAutomaticSubstrateMaintenance(repoRoot, true)
}

func printlnDistilledCount(distilled int) {
	fmt.Printf("🧠 Nomos Learn: distilled %d verified trap->fix pitfall(s) into local Mneme\n", distilled)
}
