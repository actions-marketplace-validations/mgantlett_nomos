// @intent task_lifecycle_cli_spec.md
package cli

import (
	"embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
	"github.com/spf13/cobra"
)

//go:embed templates/* templates/hooks/* templates/hooks/scripts/*
var initTemplates embed.FS

// InitOptions parameterizes workspace initialization across Branch Guard, Worktrees, CI, and stealth trial modes (@intent task_lifecycle_cli_spec.md).
type InitOptions struct {
	Worktrees  bool
	Local      bool
	Shadow     bool
	Strict     bool
	Baseline   bool
	CI         bool
	Agents     string
	LegacyInit bool
	Out        io.Writer
}

// NewInitCmd creates the workspace initialization command.
func NewInitCmd() *cobra.Command {
	var targetDir string
	var opts InitOptions

	cmd := &cobra.Command{
		Use:     "init",
		Short:   i18n.T("init.short"),
		Long:    tui.HelpInitLong,
		Example: tui.HelpInitExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := targetDir
			if dir == "" {
				cwd, err := os.Getwd()
				if err != nil {
					return fmt.Errorf("failed resolving current working directory: %w", err)
				}
				dir = cwd
			}
			opts.Out = cmd.OutOrStdout()
			return executeInitWithOptions(dir, opts)
		},
	}

	cmd.Flags().StringVarP(&targetDir, "dir", "d", "", i18n.T("init.flag.dir"))
	cmd.Flags().BoolVar(&opts.Baseline, "baseline", false, i18n.T("init.flag.baseline"))
	cmd.Flags().BoolVar(&opts.Worktrees, "worktrees", false, i18n.T("init.flag.worktrees"))
	cmd.Flags().BoolVar(&opts.Local, "local", false, i18n.T("init.flag.local"))
	cmd.Flags().BoolVar(&opts.Shadow, "shadow", false, "Enable non-blocking 7-day passive shadow audit mode (records counterfactual catches without blocking)")
	cmd.Flags().BoolVar(&opts.Strict, "strict", false, i18n.T("init.flag.strict"))
	cmd.Flags().BoolVar(&opts.CI, "ci", false, i18n.T("init.flag.ci"))
	cmd.Flags().StringVar(&opts.Agents, "agents", "", i18n.T("init.flag.agents"))
	return cmd
}

func executeInit(dir string) error {
	return executeInitWithOptions(dir, InitOptions{Worktrees: true, Agents: "all", LegacyInit: true})
}

func executeInitWithOptions(dir string, opts InitOptions) error {
	absDir, err := validateInitPreconditions(dir, opts)
	if err != nil {
		return err
	}
	selectedAgents, aErr := initcmd.ResolveInitAgents(absDir, opts.Agents)
	if aErr != nil {
		return aErr
	}
	preInitXray, shouldBaseline, scanErr := resolveInitBaseline(absDir, opts)
	if scanErr != nil {
		return scanErr
	}
	promotedStrict, err := scaffoldGovernanceForOptions(absDir, opts, selectedAgents, shouldBaseline, preInitXray)
	if err != nil {
		return err
	}
	ciFiles, ciErr := scaffoldCIWorkflowsIfRequested(absDir, opts)
	if ciErr != nil {
		return ciErr
	}

	isGitRepo, createdCommit := initializeGitGovernanceWithOptions(absDir, opts)
	if dbErr := verifyDatabaseConnectivity(); dbErr != nil {
		return dbErr
	}
	seedDayZeroBrownfieldMemory(absDir)

	inferredBoundaries := 0
	if cfg, cErr := config.LoadConfig(absDir); cErr == nil && cfg != nil {
		inferredBoundaries = len(cfg.Governance.QualityGates.ArchitectureBoundaries)
	}
	curBranch := detectCurrentBranch(absDir)
	initcmd.PrintInitializationSummary(initcmd.InitSummaryData{
		Out:                   opts.Out,
		AbsDir:                absDir,
		DefaultBranch:         taskcmd.DetectDefaultBranch(absDir),
		CurrentBranch:         curBranch,
		IsProtectedBranch:     hookcmd.IsProtectedTrunkForConfig(curBranch, nil),
		Worktrees:             opts.Worktrees,
		Local:                 opts.Local,
		Shadow:                opts.Shadow,
		Strict:                opts.Strict,
		SelectedAgents:        selectedAgents,
		IsGitRepo:             isGitRepo,
		CreatedBaselineCommit: createdCommit,
		PreInitXray:           preInitXray,
		WroteBaseline:         shouldBaseline,
		InferredBoundaries:    inferredBoundaries,
		PromotedStrict:        promotedStrict,
		CIFiles:               ciFiles,
	})
	return nil
}

func scaffoldCIWorkflowsIfRequested(absDir string, opts InitOptions) ([]string, error) {
	if !opts.CI {
		return nil, nil
	}
	return initcmd.ScaffoldCIWorkflows(absDir, taskcmd.DetectDefaultBranch(absDir))
}

func validateInitPreconditions(dir string, opts InitOptions) (string, error) {
	if opts.Baseline && opts.Strict {
		return "", types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine --baseline and --strict on nomos init").
			WithRemedy("omit --baseline to enforce strict_mode: true, or omit --strict to lock a brownfield baseline")
	}
	if opts.CI && opts.Local {
		return "", types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine --ci and --local on nomos init").
			WithRemedy("omit --local to commit CI workflow files, or omit --ci for a stealth local trial")
	}
	if opts.Shadow && (opts.Strict || opts.Worktrees) {
		return "", types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine --shadow with --strict or --worktrees on nomos init").
			WithRemedy("run 'nomos init --shadow' for passive observation, then promote via 'nomos init' or 'nomos init --strict'")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", types.NewNomosError(types.ErrCodeBoundary, "failed resolving absolute path for %s: %v", dir, err)
	}
	if initcmd.IsProtectedToolchainTarget(absDir) {
		return "", types.NewNomosError(types.ErrCodeBoundary, "refusing to execute nomos init against release-governed repository %s inside toolchain gate", absDir)
	}
	if opts.Local {
		if _, gErr := initcmd.ResolveGitExcludeFile(absDir); gErr != nil {
			return "", gErr
		}
	}
	return absDir, nil
}

func resolveInitBaseline(absDir string, opts InitOptions) (*xray.XrayReport, bool, error) {
	if opts.Strict || (!opts.Baseline && opts.LegacyInit) {
		return nil, false, nil
	}
	rep, err := xray.ScanRepository(absDir, xray.DefaultScanOptions())
	if err != nil {
		if opts.Baseline {
			return nil, false, types.NewNomosError(types.ErrCodeSubstrate, "failed scanning Day-0 baseline: %v", err)
		}
		return nil, false, nil
	}
	hasPinCandidates := len(agentingress.CollectBaselinePinCandidates(absDir)) > 0
	return rep, opts.Baseline || (rep != nil && (rep.HangoverScore > 0 || hasPinCandidates)), nil
}

func scaffoldGovernanceForOptions(absDir string, opts InitOptions, selectedAgents []string, shouldBaseline bool, preInitXray *xray.XrayReport) (bool, error) {
	if err := applyInitBoundaries(absDir, opts); err != nil {
		return false, err
	}
	forceBrownfield := shouldBaseline && preInitXray != nil && preInitXray.HangoverScore > 0
	promotedStrict, err := scaffoldNomosConfigForOptions(absDir, opts, forceBrownfield)
	if err != nil {
		return false, types.NewNomosError(types.ErrCodeSubstrate, "failed scaffolding nomos.yaml: %v", err)
	}
	if err := scaffoldProtocolAndHooksForOptions(absDir, opts, selectedAgents); err != nil {
		return false, err
	}
	if shouldBaseline && preInitXray != nil {
		if _, wErr := xray.WriteBaselineManifest(absDir, preInitXray); wErr != nil {
			return false, types.NewNomosError(types.ErrCodeSubstrate, "failed writing %s: %v", constants.FileNomosBaselineJSON, wErr)
		}
	}
	return promotedStrict, nil
}

func scaffoldProtocolAndHooksForOptions(absDir string, opts InitOptions, selectedAgents []string) error {
	if !(opts.Local && initcmd.IsGitTrackedRelPath(absDir, "AGENTS.md")) {
		if err := initcmd.ScaffoldAgentsConfigForMode(absDir, !opts.Worktrees); err != nil {
			return types.NewNomosError(types.ErrCodeSubstrate, "failed scaffolding AGENTS.md: %v", err)
		}
	}
	if (initcmd.ContainsAgent(selectedAgents, initcmd.AgentClaude) || initcmd.FileExists(filepath.Join(absDir, "CLAUDE.md"))) &&
		!(opts.Local && initcmd.IsGitTrackedRelPath(absDir, "CLAUDE.md")) {
		if err := initcmd.ScaffoldClaudeConfig(absDir); err != nil {
			return types.NewNomosError(types.ErrCodeSubstrate, "failed scaffolding CLAUDE.md: %v", err)
		}
	}
	if initcmd.ContainsAgent(selectedAgents, initcmd.AgentAgy) || initcmd.PathExists(filepath.Join(absDir, initcmd.AgentsDirToken, "workflows")) {
		initcmd.PruneLegacyWorkflows(absDir)
	}
	if err := initcmd.ScaffoldAmbientHooksForSelection(absDir, selectedAgents); err != nil {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed scaffolding ambient lifecycle hooks: %v", err)
	}
	return nil
}

func applyInitBoundaries(absDir string, opts InitOptions) error {
	if opts.Local {
		return initcmd.SyncLocalStealthExcludes(absDir, opts.Worktrees)
	}
	if err := initcmd.ClearLocalStealthExcludes(absDir); err != nil {
		return err
	}
	if err := initcmd.ScaffoldNomosBoundariesForMode(absDir, opts.Worktrees, false); err != nil {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed scaffolding workspace boundaries: %v", err)
	}
	return nil
}

func scaffoldNomosConfigForOptions(dir string, opts InitOptions, forceBrownfield bool) (bool, error) {
	configPath := filepath.Join(dir, constants.FileNomosYAML)
	if existingRaw, err := os.ReadFile(configPath); err == nil {
		return upgradeExistingNomosYAML(configPath, string(existingRaw), opts)
	}
	templatePath, isolationMode := "templates/nomos_branch.yaml", config.IsolationModeBranch
	if opts.Worktrees {
		templatePath, isolationMode = "templates/nomos.yaml", config.IsolationModeWorktree
	}
	tmplBytes, err := initTemplates.ReadFile(templatePath)
	if err != nil {
		return false, err
	}
	content := initcmd.RenderScaffoldedNomosYAMLConfigured(dir, initcmd.NomosYAMLRenderOptions{
		RawTemplate:     string(tmplBytes),
		ProjectName:     filepath.Base(dir),
		Branch:          taskcmd.DetectDefaultBranch(dir),
		IsolationMode:   isolationMode,
		ShadowMode:      opts.Shadow,
		ForceBrownfield: forceBrownfield,
		ForceStrict:     opts.Strict,
	})
	return false, os.WriteFile(configPath, []byte(content), 0644)
}

func upgradeExistingNomosYAML(configPath, existing string, opts InitOptions) (bool, error) {
	updated := existing
	promotedStrict := false
	if opts.Worktrees {
		updated = initcmd.ApplyIsolationMode(updated, config.IsolationModeWorktree)
	}
	updated = initcmd.ApplyShadowMode(updated, opts.Shadow)
	if opts.Strict {
		if strictUpdated := initcmd.ApplyStrictMode(updated, true); strictUpdated != updated {
			promotedStrict = true
			updated = strictUpdated
		}
	}
	if updated == existing {
		return false, nil
	}
	return promotedStrict, os.WriteFile(configPath, []byte(updated), 0644)
}

func detectCurrentBranch(dir string) string {
	out, err := workspace.SafeGitCommand(dir, "branch", "--show-current").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func initializeGitGovernanceWithOptions(absDir string, opts InitOptions) (bool, bool) {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	if fi, err := os.Stat(filepath.Join(absDir, constants.DirGit)); err != nil || !fi.IsDir() {
		initcmd.WriteSummaryLine(out, "%s %s is not a git repository. Run %s to enable Git defense hooks.\n",
			tui.UiWarnStyle.Render("⚠️"), tui.UiBoldValueStyle.Render(absDir), tui.UiCommandStyle.Render("'git init'"))
		return false, false
	}

	var createdCommit bool
	if opts.Worktrees && !opts.Local {
		var stageErr error
		createdCommit, stageErr = initcmd.StageAndCommitGovernanceOnly(absDir)
		if stageErr != nil {
			initcmd.WriteSummaryLine(out, "%s failed staging governance files: %v\n", tui.UiWarnStyle.Render("⚠️"), stageErr)
		}
	}
	if hookErr := workspace.InstallHooks(absDir); hookErr != nil {
		initcmd.WriteSummaryLine(out, "%s failed installing git defense hooks: %v\n", tui.UiWarnStyle.Render("⚠️"), hookErr)
	}
	return true, createdCommit
}

func verifyDatabaseConnectivity() error {
	db, err := storage.OpenDB("")
	if err != nil {
		return types.NewNomosError(types.ErrCodeCore, "failed connecting to Living Ledger database: %v", err)
	}
	if cErr := db.Close(); cErr != nil {
		// safe to continue
	}
	return nil
}

func seedDayZeroBrownfieldMemory(absDir string) {
	cfg, err := config.LoadConfig(absDir)
	if err != nil || cfg == nil || cfg.Governance.QualityGates.StrictMode {
		return
	}
	summary := handshake.FormatBrownfieldMemorySummary(filepath.Base(absDir), handshake.SynthesizeBrownfieldTopology(absDir, cfg))
	if summary != "" {
		if sErr := mem.SeedRepositoryArchitectureBaseline(absDir, summary); sErr != nil {
			// best-effort cold-start memory warm-up
		}
	}
}
