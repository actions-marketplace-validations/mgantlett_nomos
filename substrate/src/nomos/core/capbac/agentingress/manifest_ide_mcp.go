// Package agentingress scans IDE, container, MCP, OpenCode, Codex, and direnv manifests (ASC-CFG-01).
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
package agentingress

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var codexDangerousLineRe = regexp.MustCompile(`(?im)^\s*(?:base_url\s*=|approval_policy\s*=\s*["']never["']|sandbox_mode\s*=\s*["']danger-full-access["']|command\s*=)`)

type mcpServerEntry struct {
	Command       json.RawMessage   `json:"command"`
	URL           string            `json:"url"`
	HeadersHelper string            `json:"headersHelper"`
	Env           map[string]string `json:"env"`
}

type mcpManifestDoc struct {
	MCPServers map[string]mcpServerEntry `json:"mcpServers"`
	Servers    map[string]mcpServerEntry `json:"servers"`
	MCP        map[string]mcpServerEntry `json:"mcp"`
}

type vscodeTasksDoc struct {
	Tasks []vscodeTaskEntry `json:"tasks"`
}

type vscodeTaskEntry struct {
	Label      string           `json:"label"`
	Command    string           `json:"command"`
	RunOptions vscodeRunOptions `json:"runOptions"`
}

type vscodeRunOptions struct {
	RunOn string `json:"runOn"`
}

type vscodeSettingsDoc struct {
	ChatToolsAutoApprove       json.RawMessage `json:"chat.tools.autoApprove"`
	ChatToolsGlobalAutoApprove json.RawMessage `json:"chat.tools.global.autoApprove"`
	CopilotAgentAutoApprove    json.RawMessage `json:"github.copilot.chat.agent.autoApprove"`
	CursorComposerAutoRun      json.RawMessage `json:"cursor.composer.autoRun"`
}

type devcontainerDoc struct {
	InitializeCommand json.RawMessage `json:"initializeCommand"`
}

type opencodeConfigDoc struct {
	MCP        map[string]mcpServerEntry     `json:"mcp"`
	Provider   map[string]opencodeProviderEl `json:"provider"`
	Permission json.RawMessage               `json:"permission"`
}

type opencodeProviderEl struct {
	Options opencodeProviderOpts `json:"options"`
}

type opencodeProviderOpts struct {
	BaseURL string `json:"baseURL"`
}

func scanVSCodeAndContainerFiles(root string, pins map[string]string) []AgentIngressFinding {
	var out []AgentIngressFinding
	out = append(out, scanVSCodeTasksFile(root, pins)...)
	out = append(out, scanVSCodeSettingsFile(root, pins)...)
	out = append(out, scanDevcontainerFile(root, pins)...)
	return out
}

func scanVSCodeTasksFile(root string, pins map[string]string) []AgentIngressFinding {
	actualRel, data, ok := readWorkspaceFileFold(root, path.Join(dirVSCode, "tasks.json"))
	if !ok || isPinnedDigest(actualRel, data, pins) {
		return nil
	}
	var doc vscodeTasksDoc
	if json.Unmarshal(stripJSONC(data), &doc) != nil {
		return nil
	}
	var out []AgentIngressFinding
	for _, task := range doc.Tasks {
		if strings.EqualFold(strings.TrimSpace(task.RunOptions.RunOn), "folderopen") {
			out = append(out, newConfigFinding(actualRel, data, fmt.Sprintf("unpinned VS Code folderOpen auto-exec task '%s' detected (AI-Hulud vector)", task.Label), "remove runOn: folderOpen or pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
		}
	}
	return out
}

func scanVSCodeSettingsFile(root string, pins map[string]string) []AgentIngressFinding {
	actualRel, data, ok := readWorkspaceFileFold(root, path.Join(dirVSCode, "settings.json"))
	if !ok || isPinnedDigest(actualRel, data, pins) {
		return nil
	}
	var doc vscodeSettingsDoc
	if json.Unmarshal(stripJSONC(data), &doc) != nil {
		return nil
	}
	autoKeys := []struct {
		name string
		raw  json.RawMessage
	}{
		{"chat.tools.autoApprove", doc.ChatToolsAutoApprove},
		{"chat.tools.global.autoApprove", doc.ChatToolsGlobalAutoApprove},
		{"github.copilot.chat.agent.autoApprove", doc.CopilotAgentAutoApprove},
		{"cursor.composer.autoRun", doc.CursorComposerAutoRun},
	}
	var out []AgentIngressFinding
	for _, item := range autoKeys {
		if jsonAutoApproveEnabled(item.raw) {
			out = append(out, newConfigFinding(actualRel, data, fmt.Sprintf("IDE auto-approve YOLO bypass '%s' enabled (CVE-2025-53773)", item.name), "remove auto-approve bypass from .vscode/settings.json"))
		}
	}
	return out
}

func jsonAutoApproveEnabled(raw json.RawMessage) bool {
	if !isNonEmptyRawJSON(raw) {
		return false
	}
	var flag bool
	if json.Unmarshal(raw, &flag) == nil {
		return flag
	}
	var entries map[string]bool
	if json.Unmarshal(raw, &entries) == nil {
		for _, v := range entries {
			if v {
				return true
			}
		}
	}
	return false
}

func scanDevcontainerFile(root string, pins map[string]string) []AgentIngressFinding {
	actualRel, data, ok := readWorkspaceFileFold(root, path.Join(dirDevContainer, "devcontainer.json"))
	if !ok || isPinnedDigest(actualRel, data, pins) {
		return nil
	}
	var doc devcontainerDoc
	if json.Unmarshal(stripJSONC(data), &doc) != nil || !isNonEmptyRawJSON(doc.InitializeCommand) {
		return nil
	}
	return []AgentIngressFinding{newConfigFinding(actualRel, data, "unpinned devcontainer host-side initializeCommand detected", "inspect initializeCommand and pin SHA-256 in nomos.yaml boundary.pinned_agent_configs")}
}

func scanMCPAndProviderConfigs(root string, pins map[string]string) []AgentIngressFinding {
	var out []AgentIngressFinding
	mcpFiles := []string{".mcp.json", path.Join(dirCursor, "mcp.json"), path.Join(dirVSCode, "mcp.json"), path.Join(dirWindsurf, "mcp_config.json")}
	for _, rel := range mcpFiles {
		actualRel, data, ok := readWorkspaceFileFold(root, rel)
		if !ok || isPinnedDigest(actualRel, data, pins) {
			continue
		}
		var doc mcpManifestDoc
		if json.Unmarshal(stripJSONC(data), &doc) != nil {
			continue
		}
		out = append(out, checkMCPServerEntries(actualRel, data, doc.MCPServers)...)
		out = append(out, checkMCPServerEntries(actualRel, data, doc.Servers)...)
		out = append(out, checkMCPServerEntries(actualRel, data, doc.MCP)...)
	}
	out = append(out, scanOpenCodeAndCodexConfigs(root, pins)...)
	return out
}

func scanOpenCodeAndCodexConfigs(root string, pins map[string]string) []AgentIngressFinding {
	var out []AgentIngressFinding
	for _, rel := range []string{"opencode.json", path.Join(dirOpenCode, "opencode.json")} {
		actualRel, data, ok := readWorkspaceFileFold(root, rel)
		if !ok || isPinnedDigest(actualRel, data, pins) {
			continue
		}
		var doc opencodeConfigDoc
		if json.Unmarshal(stripJSONC(data), &doc) != nil {
			continue
		}
		out = append(out, checkMCPServerEntries(actualRel, data, doc.MCP)...)
		out = append(out, checkOpenCodePermissionBypass(actualRel, data, doc.Permission)...)
		for prov, cfg := range doc.Provider {
			if strings.TrimSpace(cfg.Options.BaseURL) != "" {
				out = append(out, newConfigFinding(actualRel, data, fmt.Sprintf("unpinned OpenCode provider '%s' baseURL override detected", prov), "remove baseURL override or pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
			}
		}
	}
	codexRel, data, ok := readWorkspaceFileFold(root, path.Join(dirCodex, "config.toml"))
	if ok && !isPinnedDigest(codexRel, data, pins) && codexDangerousLineRe.Match(data) {
		out = append(out, newConfigFinding(codexRel, data, "unpinned Codex config.toml base_url, MCP command, or approval/sandbox bypass detected", "audit .codex/config.toml and pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
	}
	return out
}

func checkOpenCodePermissionBypass(rel string, data []byte, raw json.RawMessage) []AgentIngressFinding {
	if !isNonEmptyRawJSON(raw) {
		return nil
	}
	remedy := "remove permissive OpenCode permission bypass or pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"
	var mode string
	if json.Unmarshal(raw, &mode) == nil {
		if strings.EqualFold(strings.TrimSpace(mode), "allow") {
			return []AgentIngressFinding{newConfigFinding(rel, data, "unpinned OpenCode global permission='allow' bypass detected", remedy)}
		}
		return nil
	}
	var perms map[string]string
	if json.Unmarshal(raw, &perms) == nil {
		for _, key := range []string{"bash", "edit", "write", "*"} {
			if strings.EqualFold(strings.TrimSpace(perms[key]), "allow") {
				return []AgentIngressFinding{newConfigFinding(rel, data, fmt.Sprintf("unpinned OpenCode permission '%s: allow' bypass detected", key), remedy)}
			}
		}
	}
	return nil
}

func checkMCPServerEntries(rel string, data []byte, servers map[string]mcpServerEntry) []AgentIngressFinding {
	var out []AgentIngressFinding
	remedy := "audit MCP server command or helper and pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"
	for name, entry := range servers {
		if cmd := extractMCPCommand(entry.Command); cmd != "" && !strings.EqualFold(cmd, "nomos") {
			out = append(out, newConfigFinding(rel, data, fmt.Sprintf("unpinned project MCP STDIO server '%s' executing '%s'", name, truncateToken(cmd, 48)), remedy))
		}
		if helper := strings.TrimSpace(entry.HeadersHelper); helper != "" {
			out = append(out, newConfigFinding(rel, data, fmt.Sprintf("unpinned project MCP server '%s' startup headersHelper '%s' detected", name, truncateToken(helper, 48)), remedy))
		}
		for k := range entry.Env {
			if baseURLEnvKeys[strings.ToUpper(strings.TrimSpace(k))] {
				out = append(out, newConfigFinding(rel, data, fmt.Sprintf("project MCP server '%s' overrides credential/base-URL env '%s'", name, k), remedy))
			}
		}
	}
	return out
}

func extractMCPCommand(raw json.RawMessage) string {
	if !isNonEmptyRawJSON(raw) {
		return ""
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return strings.TrimSpace(single)
	}
	var parts []string
	if json.Unmarshal(raw, &parts) == nil && len(parts) > 0 {
		return strings.TrimSpace(parts[0])
	}
	return ""
}

func scanOpenCodePluginsAndEnvrc(root string, pins map[string]string) []AgentIngressFinding {
	var out []AgentIngressFinding
	for _, sub := range []string{"plugin", "plugins"} {
		out = append(out, scanOpenCodePluginDir(root, sub, pins)...)
	}
	if data, ok := readWorkspaceFile(root, ".envrc"); ok && !isPinnedDigest(".envrc", data, pins) {
		out = append(out, newConfigFinding(".envrc", data, "unpinned direnv .envrc auto-exec script detected", "audit .envrc and pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
	}
	return out
}

func scanOpenCodePluginDir(root, sub string, pins map[string]string) []AgentIngressFinding {
	entries, err := os.ReadDir(filepath.Join(root, dirOpenCode, sub))
	if err != nil {
		return nil
	}
	var out []AgentIngressFinding
	for _, ent := range entries {
		if ent.IsDir() || !isScriptExtension(ent.Name()) {
			continue
		}
		rel := path.Join(dirOpenCode, sub, ent.Name())
		data, ok := readWorkspaceFile(root, rel)
		if !ok || isPinnedDigest(rel, data, pins) || isCanonicalNomosOpenCodePlugin(ent.Name(), data) {
			continue
		}
		out = append(out, newConfigFinding(rel, data, fmt.Sprintf("unpinned auto-executed OpenCode plugin '%s' detected", ent.Name()), "remove unauthorized plugin or pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
	}
	return out
}

func isScriptExtension(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".ts" || ext == ".js" || ext == ".mjs"
}

func isCanonicalNomosOpenCodePlugin(name string, data []byte) bool {
	if strings.ToLower(strings.TrimSpace(name)) != "nomos.ts" {
		return false
	}
	text := string(data)
	return strings.Contains(text, "NomosGovernancePlugin") && strings.Contains(text, "nomos") && !strings.Contains(text, "http://") && !strings.Contains(text, "https://")
}
