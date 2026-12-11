// @intent task_lifecycle_cli_spec.md
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/spf13/cobra"
)

// HookInstallReceipt summarizes additively installed or merged Tier 1 agent hook manifests.
type HookInstallReceipt struct {
	Scope   string   `json:"scope"`
	Targets []string `json:"targets"`
}

type hookInstallFlags struct {
	claude, gemini, opencode, cursor     bool
	antigravity, vscode, codex, windsurf bool
	userScope, jsonOutput                bool
	targetDir                            string
}

func newHookInstallCmd() *cobra.Command {
	var f hookInstallFlags
	cmd := &cobra.Command{
		Use:     "install",
		Short:   "Install or additively merge Nomos lifecycle hooks across Claude Code, Gemini CLI, OpenCode, Cursor, Antigravity, VS Code, Codex, and Windsurf",
		Long:    tui.HelpHookInstallLong,
		Example: tui.HelpHookInstallExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			receipt, err := executeHookInstall(f)
			if err != nil {
				return err
			}
			if f.jsonOutput {
				return taskcmd.EmitStructuredJSON(cmd.OutOrStdout(), receipt)
			}
			for _, t := range receipt.Targets {
				if _, wErr := fmt.Fprintf(cmd.OutOrStdout(), "✅ Installed Nomos hooks (%s): %s\n", receipt.Scope, t); wErr != nil {
					return wErr
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&f.claude, "claude", false, "Install or merge Claude Code hooks (SessionStart, PreToolUse, PostToolUse, Stop)")
	cmd.Flags().BoolVar(&f.gemini, "gemini", false, "Install or merge Gemini CLI hooks (SessionStart, BeforeTool, AfterTool, AfterAgent)")
	cmd.Flags().BoolVar(&f.opencode, "opencode", false, "Install or merge OpenCode governance plugin (nomos.ts)")
	cmd.Flags().BoolVar(&f.cursor, "cursor", false, "Install or merge Cursor hooks (sessionStart, preToolUse, beforeShellExecution, postToolUse, afterFileEdit, stop)")
	cmd.Flags().BoolVar(&f.antigravity, "antigravity", false, "Install or merge Antigravity 2.0 hooks (hooks.json and scripts)")
	cmd.Flags().BoolVar(&f.vscode, "vscode", false, "Install or merge VS Code / Copilot agent hooks (.github/hooks/nomos.json)")
	cmd.Flags().BoolVar(&f.codex, "codex", false, "Install or merge OpenAI Codex CLI hooks (.codex/hooks.json)")
	cmd.Flags().BoolVar(&f.windsurf, "windsurf", false, "Install or merge Windsurf Cascade hooks (.windsurf/hooks.json)")
	cmd.Flags().BoolVar(&f.userScope, "user", false, "Install into user-global agent configuration directories instead of project scope")
	cmd.Flags().StringVarP(&f.targetDir, "dir", "d", "", "Project directory when --user is false (defaults to current directory)")
	cmd.Flags().BoolVar(&f.jsonOutput, tui.FlagNameJSON, false, "Emit structured JSON installation receipt")
	return cmd
}

func resolveSelectedHookProviderMap(f hookInstallFlags) map[string]bool {
	explicit := map[string]bool{
		initcmd.AgentClaude: f.claude, initcmd.AgentGemini: f.gemini,
		initcmd.AgentOpenCode: f.opencode, initcmd.AgentCursor: f.cursor,
		initcmd.AgentAgy: f.antigravity, initcmd.AgentVSCode: f.vscode,
		initcmd.AgentCodex: f.codex, initcmd.AgentWindsurf: f.windsurf,
	}
	for _, enabled := range explicit {
		if enabled {
			return explicit
		}
	}
	for k := range explicit {
		explicit[k] = true
	}
	return explicit
}

func executeHookInstall(f hookInstallFlags) (*HookInstallReceipt, error) {
	enabled := resolveSelectedHookProviderMap(f)
	baseDir, scope, err := resolveHookInstallBase(f.userScope, f.targetDir)
	if err != nil {
		return nil, err
	}
	var installed []string
	for _, sp := range initcmd.JSONAgentProviders() {
		if !enabled[sp.ID] {
			continue
		}
		target := sp.ResolvePath(f.userScope, baseDir)
		if wErr := initcmd.WriteMergedJSONManifest(target, sp.Template()); wErr != nil {
			return nil, wErr
		}
		installed = append(installed, target)
	}
	if enabled[initcmd.AgentOpenCode] {
		p := initcmd.ResolveOpenCodePluginPath(f.userScope, baseDir)
		if wErr := initcmd.WriteMergedOpenCodePlugin(p); wErr != nil {
			return nil, wErr
		}
		installed = append(installed, p)
	}
	if enabled[initcmd.AgentAgy] {
		p, aErr := installAntigravityHooks(f.userScope, baseDir)
		if aErr != nil {
			return nil, aErr
		}
		installed = append(installed, p)
	}
	return &HookInstallReceipt{Scope: scope, Targets: installed}, nil
}

func installAntigravityHooks(userScope bool, baseDir string) (string, error) {
	rootDir := filepath.Join(baseDir, initcmd.AgentsDirToken)
	if userScope {
		rootDir = filepath.Join(baseDir, initcmd.GeminiDirToken, "config")
	}
	if err := initcmd.WriteAmbientHookBundle(rootDir); err != nil {
		return "", err
	}
	return filepath.Join(rootDir, initcmd.HooksFileName), nil
}

func resolveHookInstallBase(userScope bool, targetDir string) (string, string, error) {
	if userScope {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", fmt.Errorf("failed resolving user home directory: %w", err)
		}
		return home, "user", nil
	}
	dir := strings.TrimSpace(targetDir)
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", "", fmt.Errorf("failed resolving working directory: %w", err)
		}
		dir = wd
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	return absDir, "project", nil
}
