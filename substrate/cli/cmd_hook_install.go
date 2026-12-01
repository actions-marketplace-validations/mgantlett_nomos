// Package cli implements Tier 1 agent adapters, software physics telemetry,
// release readiness, upgrades, and CLI command dispatch contracts.
package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/selfupdate"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

const (
	claudeDirToken   = ".claude"
	geminiDirToken   = ".gemini"
	openCodeDirToken = ".opencode"
	settingsFileName = "settings.json"
)

// HookInstallReceipt summarizes additively installed or merged Tier 1 agent hook manifests.
type HookInstallReceipt struct {
	Scope   string   `json:"scope"`
	Targets []string `json:"targets"`
}

// AgentProviderSpec declaratively binds an agent provider ID to its manifest path resolver and JSON template (@intent task_lifecycle_cli_spec.md).
type AgentProviderSpec struct {
	ID          string
	ResolvePath func(userScope bool, baseDir string) string
	Template    func() []byte
}

func jsonAgentProviders() []AgentProviderSpec {
	return []AgentProviderSpec{
		{ID: agentClaude, ResolvePath: resolveClaudeManifestPath, Template: tui.DefaultClaudeSettingsHooksJSON},
		{ID: agentGemini, ResolvePath: resolveGeminiManifestPath, Template: DefaultGeminiSettingsHooksJSON},
		{ID: agentCursor, ResolvePath: hookcmd.ResolveCursorManifestPath, Template: hookcmd.DefaultCursorHooksJSON},
		{ID: agentVSCode, ResolvePath: tui.ResolveVSCodeManifestPath, Template: tui.DefaultVSCodeHooksJSON},
		{ID: agentCodex, ResolvePath: tui.ResolveCodexManifestPath, Template: tui.DefaultCodexHooksJSON},
		{ID: agentWindsurf, ResolvePath: tui.ResolveWindsurfManifestPath, Template: tui.DefaultWindsurfHooksJSON},
	}
}

// DefaultGeminiSettingsHooksJSON returns the canonical Gemini CLI settings.json hook structure.
func DefaultGeminiSettingsHooksJSON() []byte {
	return tui.BuildAgentHookSettingsJSON([]tui.AgentHookEventSpec{
		{Event: "SessionStart", Subcmd: "session-start", Timeout: 10000},
		{Event: "BeforeTool", Matcher: ".*", Subcmd: "pre-tool", Timeout: 10000},
		{Event: "AfterTool", Matcher: ".*", Subcmd: "post-tool", Timeout: 5000},
		{Event: "AfterAgent", Subcmd: "stop", Timeout: 10000},
	})
}

type hookInstallFlags struct {
	claude      bool
	gemini      bool
	opencode    bool
	cursor      bool
	antigravity bool
	vscode      bool
	codex       bool
	windsurf    bool
	userScope   bool
	targetDir   string
	jsonOutput  bool
}

type selectedHookProviders struct {
	claude      bool
	gemini      bool
	opencode    bool
	cursor      bool
	antigravity bool
	vscode      bool
	codex       bool
	windsurf    bool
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
				enc, mErr := json.MarshalIndent(receipt, "", "  ")
				if mErr != nil {
					return mErr
				}
				_, wErr := fmt.Fprintln(cmd.OutOrStdout(), string(enc))
				return wErr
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

func resolveSelectedHookProviders(f hookInstallFlags) selectedHookProviders {
	flags := []bool{f.claude, f.gemini, f.opencode, f.cursor, f.antigravity, f.vscode, f.codex, f.windsurf}
	allProviders := true
	for _, set := range flags {
		if set {
			allProviders = false
			break
		}
	}
	if allProviders {
		return selectedHookProviders{claude: true, gemini: true, opencode: true, cursor: true, antigravity: true, vscode: true, codex: true, windsurf: true}
	}
	return selectedHookProviders{
		claude: f.claude, gemini: f.gemini, opencode: f.opencode, cursor: f.cursor,
		antigravity: f.antigravity, vscode: f.vscode, codex: f.codex, windsurf: f.windsurf,
	}
}

func executeHookInstall(f hookInstallFlags) (*HookInstallReceipt, error) {
	sel := resolveSelectedHookProviders(f)

	baseDir, scope, err := resolveHookInstallBase(f.userScope, f.targetDir)
	if err != nil {
		return nil, err
	}
	installed, err := installCoreHookProviders(f.userScope, baseDir, sel)
	if err != nil {
		return nil, err
	}
	if sel.antigravity {
		p, aErr := installAntigravityHooks(f.userScope, baseDir)
		if aErr != nil {
			return nil, aErr
		}
		installed = append(installed, p)
	}
	return &HookInstallReceipt{Scope: scope, Targets: installed}, nil
}

func installCoreHookProviders(userScope bool, baseDir string, sel selectedHookProviders) ([]string, error) {
	enabledByID := map[string]bool{
		agentClaude: sel.claude, agentGemini: sel.gemini, agentCursor: sel.cursor,
		agentVSCode: sel.vscode, agentCodex: sel.codex, agentWindsurf: sel.windsurf,
	}
	var installed []string
	for _, sp := range jsonAgentProviders() {
		if !enabledByID[sp.ID] {
			continue
		}
		target := sp.ResolvePath(userScope, baseDir)
		if err := writeMergedJSONManifest(target, sp.Template()); err != nil {
			return nil, err
		}
		installed = append(installed, target)
	}
	if sel.opencode {
		p := resolveOpenCodePluginPath(userScope, baseDir)
		if err := writeMergedOpenCodePlugin(p); err != nil {
			return nil, err
		}
		installed = append(installed, p)
	}
	return installed, nil
}

func installAntigravityHooks(userScope bool, baseDir string) (string, error) {
	rootDir := filepath.Join(baseDir, hookcmd.AgentsDirToken)
	if userScope {
		rootDir = filepath.Join(baseDir, geminiDirToken, "config")
	}
	if err := writeAmbientHookBundle(rootDir); err != nil {
		return "", err
	}
	return filepath.Join(rootDir, hookcmd.HooksFileName), nil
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

func resolveClaudeManifestPath(userScope bool, baseDir string) string {
	if userScope {
		if envDir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); envDir != "" {
			return filepath.Join(envDir, settingsFileName)
		}
	}
	return filepath.Join(baseDir, claudeDirToken, settingsFileName)
}

func resolveGeminiManifestPath(userScope bool, baseDir string) string {
	if userScope {
		if envDir := strings.TrimSpace(os.Getenv("GEMINI_CONFIG_DIR")); envDir != "" {
			return filepath.Join(envDir, settingsFileName)
		}
	}
	return filepath.Join(baseDir, geminiDirToken, settingsFileName)
}

func resolveOpenCodePluginPath(userScope bool, baseDir string) string {
	if !userScope {
		return filepath.Join(baseDir, openCodeDirToken, "plugins", "nomos.ts")
	}
	if envDir := strings.TrimSpace(os.Getenv("OPENCODE_CONFIG_DIR")); envDir != "" {
		return filepath.Join(envDir, "plugins", "nomos.ts")
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "opencode", "plugins", "nomos.ts")
	}
	return filepath.Join(baseDir, ".config", "opencode", "plugins", "nomos.ts")
}

func writeMergedJSONManifest(targetPath string, templateBytes []byte) error {
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return err
	}
	return scaffoldOrMergeHookManifestFile(targetPath, templateBytes)
}

func writeMergedOpenCodePlugin(targetPath string) error {
	absTarget, aErr := filepath.Abs(filepath.Clean(targetPath))
	if aErr != nil {
		return aErr
	}
	absDir := filepath.Dir(absTarget)
	if rel, relErr := filepath.Rel(absDir, absTarget); relErr != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("invalid plugin target path %q", targetPath)
	}
	if err := os.MkdirAll(absDir, 0755); err != nil {
		return err
	}
	tmplBytes, err := selfupdate.DefaultOpenCodePluginTS()
	if err != nil {
		return err
	}
	existingBytes, rErr := os.ReadFile(absTarget)
	if rErr != nil {
		if os.IsNotExist(rErr) {
			return os.WriteFile(absTarget, tmplBytes, 0644)
		}
		return rErr
	}
	merged := selfupdate.MergeOpenCodePluginContent(existingBytes, tmplBytes)
	return os.WriteFile(absTarget, merged, 0644)
}

func writeAmbientHookBundle(rootDir string) error {
	scriptsDir := filepath.Join(rootDir, "scripts")
	if err := os.MkdirAll(scriptsDir, 0755); err != nil {
		return err
	}
	manifestBytes, rErr := initTemplates.ReadFile("templates/hooks/hooks.json")
	if rErr != nil {
		return rErr
	}
	manifestPath := filepath.Join(rootDir, "hooks.json")
	if rel, relErr := filepath.Rel(rootDir, manifestPath); relErr != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("unconfined hook manifest path: %s", manifestPath)
	}
	rewriteLegacyHooksManifestCommands(manifestPath)
	if mErr := scaffoldOrMergeHookManifestFile(manifestPath, manifestBytes); mErr != nil {
		return mErr
	}
	pruneLegacyAmbientScripts(scriptsDir)
	for _, name := range workspace.AmbientHookScriptNames() {
		if wErr := writeHookBundleScript(scriptsDir, name); wErr != nil {
			return wErr
		}
	}
	return nil
}

func pruneLegacyAmbientScripts(scriptsDir string) {
	for _, legacy := range workspace.LegacyAmbientHookScriptNames() {
		if err := os.Remove(filepath.Join(scriptsDir, legacy)); err != nil && !os.IsNotExist(err) {
			// best-effort legacy script prune
		}
	}
}

func rewriteLegacyHooksManifestCommands(manifestPath string) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return
	}
	updated := strings.NewReplacer(
		`"./scripts/stop-guard.sh"`, `"./scripts/nomos-hook.sh stop"`,
		`"./scripts/post-edit-radar.sh"`, `"./scripts/nomos-hook.sh post-tool"`,
		`"./scripts/nomos-build-guard.sh"`, `"./scripts/nomos-hook.sh pre-tool"`,
		`"./scripts/worktree-guard.sh"`, `"./scripts/nomos-hook.sh pre-tool"`,
		`"./scripts/session-start.sh"`, `"./scripts/nomos-hook.sh session-start"`,
	).Replace(string(raw))
	if updated != string(raw) {
		if wErr := os.WriteFile(manifestPath, []byte(updated), 0644); wErr != nil {
			// best-effort legacy command rewrite
		}
	}
}

func writeHookBundleScript(scriptsDir, name string) error {
	targetPath := filepath.Join(scriptsDir, name)
	tmplBytes, err := initTemplates.ReadFile("templates/hooks/scripts/" + name)
	if err != nil {
		return err
	}
	normalized := bytes.ReplaceAll(tmplBytes, []byte("\r\n"), []byte("\n"))
	if err := os.WriteFile(targetPath, normalized, 0755); err != nil {
		return err
	}
	return os.Chmod(targetPath, 0755)
}

func scaffoldOrMergeHookManifestFile(targetPath string, templateBytes []byte) error {
	normalizedTemplate := bytes.ReplaceAll(templateBytes, []byte("\r\n"), []byte("\n"))
	existingBytes, err := os.ReadFile(targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			return os.WriteFile(targetPath, normalizedTemplate, 0644)
		}
		return err
	}
	mergedBytes, mErr := tui.MergeHookManifest(existingBytes, normalizedTemplate)
	if mErr != nil {
		return mErr
	}
	return os.WriteFile(targetPath, mergedBytes, 0644)
}
