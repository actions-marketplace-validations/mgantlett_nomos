// @intent task_lifecycle_cli_spec.md
package initcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// HookEntryTypeCommand identifies command-style agent hook entries.
	HookEntryTypeCommand = "command"
	// AgentsDirToken names the shared multi-agent directory token (@intent task_lifecycle_cli_spec.md).
	AgentsDirToken = ".agents"
	// ClaudeDirToken names the Claude Code workspace/user config directory.
	ClaudeDirToken = ".claude"
	// GeminiDirToken names the Gemini CLI workspace/user config directory.
	GeminiDirToken = ".gemini"
	// OpenCodeDirToken names the OpenCode workspace/user config directory.
	OpenCodeDirToken = ".opencode"
	// CursorDirToken names the Cursor workspace/user config directory.
	CursorDirToken = ".cursor"
	// SettingsFileName names the JSON settings manifest filename used by Claude and Gemini.
	SettingsFileName = "settings.json"
	// HooksFileName names the canonical JSON hooks manifest filename (@intent task_lifecycle_cli_spec.md).
	HooksFileName = "hooks.json"
	// VSCodeHooksDirToken names the repository GitHub/VS Code metadata directory (@intent task_lifecycle_cli_spec.md).
	VSCodeHooksDirToken = ".github"
	// VSCodeHooksSubdirToken names the VS Code / Copilot hooks subdirectory (@intent task_lifecycle_cli_spec.md).
	VSCodeHooksSubdirToken = "hooks"
	// VSCodeHooksFileName names the canonical Nomos VS Code agent hooks manifest (@intent task_lifecycle_cli_spec.md).
	VSCodeHooksFileName = "nomos.json"
	// CopilotDirToken names the user-global VS Code / Copilot config directory (@intent task_lifecycle_cli_spec.md).
	CopilotDirToken = ".copilot"
	// CodexDirToken names the OpenAI Codex CLI config directory (@intent task_lifecycle_cli_spec.md).
	CodexDirToken = ".codex"
	// WindsurfDirToken names the Windsurf Cascade workspace hooks directory (@intent task_lifecycle_cli_spec.md).
	WindsurfDirToken = ".windsurf"
	// CodeiumDirToken names the user-global Windsurf parent directory (~/.codeium/windsurf) (@intent task_lifecycle_cli_spec.md).
	CodeiumDirToken = ".codeium"

	// Canonical agent target identifiers across 'nomos init --agents' and 'nomos hook install'.
	AgentClaude   = "claude"
	AgentCursor   = "cursor"
	AgentOpenCode = "opencode"
	AgentGemini   = "gemini"
	AgentAgy      = "agy"
	AgentVSCode   = "vscode"
	AgentCodex    = "codex"
	AgentWindsurf = "windsurf"

	hookSubcmdSessionStart = "session-start"
	hookSubcmdPreTool      = "pre-tool"
	hookSubcmdPostTool     = "post-tool"
	hookSubcmdStop         = "stop"
)

// AgentProviderSpec declaratively binds an agent provider ID to its manifest path resolver and JSON template (@intent task_lifecycle_cli_spec.md).
type AgentProviderSpec struct {
	ID          string
	ResolvePath func(userScope bool, baseDir string) string
	Template    func() []byte
}

// JSONAgentProviders returns the declarative table of JSON-manifest Tier 1 coding agent providers.
func JSONAgentProviders() []AgentProviderSpec {
	return []AgentProviderSpec{
		{ID: AgentClaude, ResolvePath: ResolveClaudeManifestPath, Template: DefaultClaudeSettingsHooksJSON},
		{ID: AgentGemini, ResolvePath: ResolveGeminiManifestPath, Template: DefaultGeminiSettingsHooksJSON},
		{ID: AgentCursor, ResolvePath: ResolveCursorManifestPath, Template: DefaultCursorHooksJSON},
		{ID: AgentVSCode, ResolvePath: ResolveVSCodeManifestPath, Template: DefaultVSCodeHooksJSON},
		{ID: AgentCodex, ResolvePath: ResolveCodexManifestPath, Template: DefaultCodexHooksJSON},
		{ID: AgentWindsurf, ResolvePath: ResolveWindsurfManifestPath, Template: DefaultWindsurfHooksJSON},
	}
}

// MergeHookManifest additively merges Nomos hook definitions into an existing JSON hook manifest.
func MergeHookManifest(existingJSON, incomingJSON []byte) ([]byte, error) {
	trimmedExisting := bytes.TrimSpace(existingJSON)
	if len(trimmedExisting) == 0 {
		return formatManifestJSON(incomingJSON)
	}
	var existingMap map[string]any
	if err := json.Unmarshal(trimmedExisting, &existingMap); err != nil {
		return nil, fmt.Errorf("failed parsing existing hook manifest: %w", err)
	}
	var incomingMap map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(incomingJSON), &incomingMap); err != nil {
		return nil, fmt.Errorf("failed parsing incoming hook manifest: %w", err)
	}
	mergeHookObjectMaps(existingMap, incomingMap)
	return MarshalManifestNoHTML(existingMap)
}

func formatManifestJSON(raw []byte) ([]byte, error) {
	var m map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(raw), &m); err != nil {
		return nil, err
	}
	return MarshalManifestNoHTML(m)
}

// MarshalManifestNoHTML encodes v as 2-space indented JSON without HTML character escaping.
func MarshalManifestNoHTML(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func mergeHookObjectMaps(dst, src map[string]any) {
	for k, srcVal := range src {
		dstVal, exists := dst[k]
		if !exists {
			dst[k] = srcVal
			continue
		}
		if dstSub, ok := dstVal.(map[string]any); ok {
			if srcSub, sOk := srcVal.(map[string]any); sOk {
				mergeHookObjectMaps(dstSub, srcSub)
				continue
			}
		}
		if dstSlice, ok := dstVal.([]any); ok {
			if srcSlice, sOk := srcVal.([]any); sOk {
				dst[k] = mergeHookSlices(dstSlice, srcSlice)
			}
		}
	}
}

func mergeHookSlices(existing, incoming []any) []any {
	hasIncomingNomos := slices.ContainsFunc(incoming, isNomosManagedHookEntry)
	seen := make(map[string]bool, len(existing)+len(incoming))
	out := appendUniqueHookEntries(make([]any, 0, len(existing)+len(incoming)), existing, seen, hasIncomingNomos)
	return appendUniqueHookEntries(out, incoming, seen, false)
}

func appendUniqueHookEntries(out, items []any, seen map[string]bool, pruneNomos bool) []any {
	for _, item := range items {
		if pruneNomos && isNomosManagedHookEntry(item) {
			continue
		}
		if sig := canonicalHookSignature(item); !seen[sig] {
			seen[sig] = true
			out = append(out, item)
		}
	}
	return out
}

func isNomosManagedHookEntry(item any) bool {
	m, ok := item.(map[string]any)
	if !ok {
		return false
	}
	for _, key := range []string{"command", "bash", "powershell"} {
		if cmd, cOk := m[key].(string); cOk && (strings.Contains(cmd, "nomos-hook.sh") || strings.Contains(cmd, "nomos hook ") || strings.Contains(cmd, "sophialabs.nomos-cli")) {
			return true
		}
	}
	hooks, hOk := m["hooks"].([]any)
	return hOk && len(hooks) > 0 && !slices.ContainsFunc(hooks, func(h any) bool { return !isNomosManagedHookEntry(h) })
}

func canonicalHookSignature(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(raw)
}

// AgentHookEventSpec describes one lifecycle hook binding in a provider JSON manifest.
type AgentHookEventSpec struct {
	Event   string
	Matcher string
	Subcmd  string
	Timeout int
}

// PosixHookShellCommand builds a POSIX shell invocation resolving nomos with silent '{}' fallback.
func PosixHookShellCommand(subcmd string) string {
	return fmt.Sprintf(
		`export PATH="$PATH:${GOBIN:+$GOBIN:}$HOME/go/bin:$HOME/.local/bin:$HOME/bin"; if command -v nomos >/dev/null 2>&1; then exec nomos hook %s; fi; printf '{}'`,
		subcmd,
	)
}

// BuildAgentHookSettingsJSON serializes nested Claude/Gemini/Codex settings hook arrays.
func BuildAgentHookSettingsJSON(specs []AgentHookEventSpec) []byte {
	hooksMap := make(map[string]any, len(specs))
	for _, sp := range specs {
		inner := map[string]any{
			"type":               HookEntryTypeCommand,
			HookEntryTypeCommand: PosixHookShellCommand(sp.Subcmd),
			"timeout":            sp.Timeout,
		}
		entry := map[string]any{"hooks": []any{inner}}
		if sp.Matcher != "" {
			entry["matcher"] = sp.Matcher
		}
		hooksMap[sp.Event] = []any{entry}
	}
	out, err := MarshalManifestNoHTML(map[string]any{"hooks": hooksMap})
	if err != nil {
		return nil
	}
	return out
}

// DefaultClaudeSettingsHooksJSON returns the canonical Claude Code settings.json hook structure.
func DefaultClaudeSettingsHooksJSON() []byte {
	return BuildAgentHookSettingsJSON([]AgentHookEventSpec{
		{Event: "SessionStart", Subcmd: hookSubcmdSessionStart, Timeout: 10},
		{Event: "PreToolUse", Matcher: "Bash|Read|Write|Edit|MultiEdit|NotebookEdit|Glob|Grep|WebFetch|WebSearch|Task.*|mcp__.*", Subcmd: hookSubcmdPreTool, Timeout: 10},
		{Event: "PostToolUse", Matcher: "Bash|Read|Write|Edit|MultiEdit|NotebookEdit|Glob|Grep", Subcmd: hookSubcmdPostTool, Timeout: 5},
		{Event: "Stop", Subcmd: hookSubcmdStop, Timeout: 10},
	})
}

// DefaultGeminiSettingsHooksJSON returns the canonical Gemini CLI settings.json hook structure.
func DefaultGeminiSettingsHooksJSON() []byte {
	return BuildAgentHookSettingsJSON([]AgentHookEventSpec{
		{Event: "SessionStart", Subcmd: hookSubcmdSessionStart, Timeout: 10000},
		{Event: "BeforeTool", Matcher: ".*", Subcmd: hookSubcmdPreTool, Timeout: 10000},
		{Event: "AfterTool", Matcher: ".*", Subcmd: hookSubcmdPostTool, Timeout: 5000},
		{Event: "AfterAgent", Subcmd: hookSubcmdStop, Timeout: 10000},
	})
}

func buildFlatEventHooksJSON(specs []AgentHookEventSpec, includeVersion bool, buildEntry func(AgentHookEventSpec) map[string]any) []byte {
	hooksMap := make(map[string]any, len(specs))
	for _, sp := range specs {
		hooksMap[sp.Event] = []any{buildEntry(sp)}
	}
	envelope := map[string]any{"hooks": hooksMap}
	if includeVersion {
		envelope["version"] = 1
	}
	out, err := MarshalManifestNoHTML(envelope)
	if err != nil {
		return nil
	}
	return out
}

// DefaultCursorHooksJSON returns the canonical Cursor .cursor/hooks.json (version 1) hook manifest.
func DefaultCursorHooksJSON() []byte {
	specs := []AgentHookEventSpec{
		{Event: "sessionStart", Subcmd: hookSubcmdSessionStart, Timeout: 10},
		{Event: "preToolUse", Subcmd: hookSubcmdPreTool, Timeout: 10},
		{Event: "beforeShellExecution", Subcmd: hookSubcmdPreTool, Timeout: 10},
		{Event: "postToolUse", Subcmd: hookSubcmdPostTool, Timeout: 5},
		{Event: "afterFileEdit", Subcmd: hookSubcmdPostTool, Timeout: 5},
		{Event: "stop", Subcmd: hookSubcmdStop, Timeout: 10},
	}
	return buildFlatEventHooksJSON(specs, true, func(sp AgentHookEventSpec) map[string]any {
		return map[string]any{"type": HookEntryTypeCommand, HookEntryTypeCommand: PosixHookShellCommand(sp.Subcmd), "timeout": sp.Timeout}
	})
}

func powerShellHookCommand(subcmd string) string {
	return fmt.Sprintf(
		`$c = Get-Command nomos -ErrorAction SilentlyContinue; $b = if ($c) { $c.Source } elseif ($env:USERPROFILE) { @((Join-Path $env:USERPROFILE 'scoop\shims\nomos.exe'),(Join-Path $env:USERPROFILE 'go\bin\nomos.exe'),(Join-Path $env:USERPROFILE '.local\bin\nomos.exe')) | Where-Object { Test-Path $_ } | Select-Object -First 1 }; if (-not $b -and $env:APPDATA) { $b = Get-ChildItem (Join-Path $env:APPDATA '*\User\globalStorage\sophialabs.nomos-cli\bin\*\nomos.exe') -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending | Select-Object -ExpandProperty FullName -First 1 }; if ($b) { $input | & $b hook %s } else { '{}' }`,
		subcmd,
	)
}

// DefaultVSCodeHooksJSON returns the canonical VS Code / Copilot .github/hooks/nomos.json manifest.
func DefaultVSCodeHooksJSON() []byte {
	specs := []AgentHookEventSpec{
		{Event: "SessionStart", Subcmd: hookSubcmdSessionStart, Timeout: 10},
		{Event: "PreToolUse", Subcmd: hookSubcmdPreTool, Timeout: 10},
		{Event: "PostToolUse", Subcmd: hookSubcmdPostTool, Timeout: 5},
		{Event: "Stop", Subcmd: hookSubcmdStop, Timeout: 10},
	}
	return buildFlatEventHooksJSON(specs, true, func(sp AgentHookEventSpec) map[string]any {
		cmdStr := PosixHookShellCommand(sp.Subcmd)
		return map[string]any{
			"type": HookEntryTypeCommand, HookEntryTypeCommand: cmdStr,
			"bash": cmdStr, "powershell": powerShellHookCommand(sp.Subcmd), "timeoutSec": sp.Timeout,
		}
	})
}

// DefaultCodexHooksJSON returns the canonical OpenAI Codex CLI .codex/hooks.json manifest.
func DefaultCodexHooksJSON() []byte {
	return BuildAgentHookSettingsJSON([]AgentHookEventSpec{
		{Event: "SessionStart", Subcmd: hookSubcmdSessionStart, Timeout: 10},
		{Event: "PreToolUse", Matcher: ".*", Subcmd: hookSubcmdPreTool, Timeout: 10},
		{Event: "PostToolUse", Matcher: ".*", Subcmd: hookSubcmdPostTool, Timeout: 5},
		{Event: "Stop", Subcmd: hookSubcmdStop, Timeout: 10},
	})
}

// DefaultWindsurfHooksJSON returns the canonical Windsurf Cascade .windsurf/hooks.json manifest.
func DefaultWindsurfHooksJSON() []byte {
	specs := []AgentHookEventSpec{
		{Event: "pre_write_code", Subcmd: hookSubcmdPreTool},
		{Event: "pre_run_command", Subcmd: hookSubcmdPreTool},
		{Event: "pre_mcp_tool_use", Subcmd: hookSubcmdPreTool},
		{Event: "post_write_code", Subcmd: hookSubcmdPostTool},
		{Event: "post_run_command", Subcmd: hookSubcmdPostTool},
		{Event: "post_cascade_response", Subcmd: hookSubcmdStop},
	}
	return buildFlatEventHooksJSON(specs, false, func(sp AgentHookEventSpec) map[string]any {
		return map[string]any{HookEntryTypeCommand: PosixHookShellCommand(sp.Subcmd), "show_output": true}
	})
}

func resolveEnvOrBaseManifest(userScope bool, envKey, baseDir, subDir, fileName string) string {
	if userScope {
		if envDir := strings.TrimSpace(os.Getenv(envKey)); envDir != "" {
			return filepath.Join(envDir, fileName)
		}
	}
	return filepath.Join(baseDir, subDir, fileName)
}

// ResolveClaudeManifestPath resolves project or user Claude settings.json paths.
func ResolveClaudeManifestPath(userScope bool, baseDir string) string {
	return resolveEnvOrBaseManifest(userScope, "CLAUDE_CONFIG_DIR", baseDir, ClaudeDirToken, SettingsFileName)
}

// ResolveGeminiManifestPath resolves project or user Gemini settings.json paths.
func ResolveGeminiManifestPath(userScope bool, baseDir string) string {
	return resolveEnvOrBaseManifest(userScope, "GEMINI_CONFIG_DIR", baseDir, GeminiDirToken, SettingsFileName)
}

// ResolveCursorManifestPath resolves project (.cursor/hooks.json) or user (~/.cursor/hooks.json) paths.
func ResolveCursorManifestPath(userScope bool, baseDir string) string {
	return resolveEnvOrBaseManifest(userScope, "CURSOR_CONFIG_DIR", baseDir, CursorDirToken, HooksFileName)
}

// ResolveVSCodeManifestPath resolves project (.github/hooks/nomos.json) or user (~/.copilot/hooks/nomos.json) paths.
func ResolveVSCodeManifestPath(userScope bool, baseDir string) string {
	if userScope {
		if envDir := strings.TrimSpace(os.Getenv("COPILOT_CONFIG_DIR")); envDir != "" {
			return filepath.Join(envDir, VSCodeHooksSubdirToken, VSCodeHooksFileName)
		}
		return filepath.Join(baseDir, CopilotDirToken, VSCodeHooksSubdirToken, VSCodeHooksFileName)
	}
	return filepath.Join(baseDir, VSCodeHooksDirToken, VSCodeHooksSubdirToken, VSCodeHooksFileName)
}

// ResolveCodexHomeDir resolves CODEX_HOME or ~/.codex for OpenAI Codex CLI user-scope detection.
func ResolveCodexHomeDir(homeDir string) string {
	if envDir := strings.TrimSpace(os.Getenv("CODEX_HOME")); envDir != "" {
		return envDir
	}
	return filepath.Join(homeDir, CodexDirToken)
}

// ResolveCodexManifestPath resolves project (.codex/hooks.json) or user (~/.codex/hooks.json) paths.
func ResolveCodexManifestPath(userScope bool, baseDir string) string {
	if userScope {
		return filepath.Join(ResolveCodexHomeDir(baseDir), HooksFileName)
	}
	return filepath.Join(baseDir, CodexDirToken, HooksFileName)
}

// ResolveWindsurfHomeDir resolves WINDSURF_CONFIG_DIR or ~/.codeium/windsurf for Windsurf user-scope detection.
func ResolveWindsurfHomeDir(homeDir string) string {
	if envDir := strings.TrimSpace(os.Getenv("WINDSURF_CONFIG_DIR")); envDir != "" {
		return envDir
	}
	return filepath.Join(homeDir, CodeiumDirToken, "windsurf")
}

// ResolveWindsurfManifestPath resolves project (.windsurf/hooks.json) or user (~/.codeium/windsurf/hooks.json) paths.
func ResolveWindsurfManifestPath(userScope bool, baseDir string) string {
	if userScope {
		return filepath.Join(ResolveWindsurfHomeDir(baseDir), HooksFileName)
	}
	return filepath.Join(baseDir, WindsurfDirToken, HooksFileName)
}
