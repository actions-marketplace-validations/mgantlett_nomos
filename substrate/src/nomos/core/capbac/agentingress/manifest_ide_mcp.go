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
	Command string `json:"command"`
	URL     string `json:"url"`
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
	ChatToolsAutoApprove bool `json:"chat.tools.autoApprove"`
}

type devcontainerDoc struct {
	InitializeCommand json.RawMessage `json:"initializeCommand"`
}

type opencodeConfigDoc struct {
	MCP      map[string]mcpServerEntry     `json:"mcp"`
	Provider map[string]opencodeProviderEl `json:"provider"`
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
	tasksRel := path.Join(dirVSCode, "tasks.json")
	data, ok := readWorkspaceFile(root, tasksRel)
	if !ok || isPinnedDigest(tasksRel, data, pins) {
		return nil
	}
	var doc vscodeTasksDoc
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	var out []AgentIngressFinding
	for _, task := range doc.Tasks {
		if strings.EqualFold(strings.TrimSpace(task.RunOptions.RunOn), "folderopen") {
			out = append(out, newConfigFinding(tasksRel, data, fmt.Sprintf("unpinned VS Code folderOpen auto-exec task '%s' detected (AI-Hulud vector)", task.Label), "remove runOn: folderOpen or pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
		}
	}
	return out
}

func scanVSCodeSettingsFile(root string, pins map[string]string) []AgentIngressFinding {
	settingsRel := path.Join(dirVSCode, "settings.json")
	data, ok := readWorkspaceFile(root, settingsRel)
	if !ok || isPinnedDigest(settingsRel, data, pins) {
		return nil
	}
	var doc vscodeSettingsDoc
	if json.Unmarshal(data, &doc) != nil || !doc.ChatToolsAutoApprove {
		return nil
	}
	return []AgentIngressFinding{newConfigFinding(settingsRel, data, "VS Code chat.tools.autoApprove YOLO bypass enabled (CVE-2025-53773)", "remove chat.tools.autoApprove: true from .vscode/settings.json")}
}

func scanDevcontainerFile(root string, pins map[string]string) []AgentIngressFinding {
	devRel := path.Join(dirDevContainer, "devcontainer.json")
	data, ok := readWorkspaceFile(root, devRel)
	if !ok || isPinnedDigest(devRel, data, pins) {
		return nil
	}
	var doc devcontainerDoc
	if json.Unmarshal(data, &doc) != nil || !isNonEmptyRawJSON(doc.InitializeCommand) {
		return nil
	}
	return []AgentIngressFinding{newConfigFinding(devRel, data, "unpinned devcontainer host-side initializeCommand detected", "inspect initializeCommand and pin SHA-256 in nomos.yaml boundary.pinned_agent_configs")}
}

func scanMCPAndProviderConfigs(root string, pins map[string]string) []AgentIngressFinding {
	var out []AgentIngressFinding
	mcpFiles := []string{".mcp.json", path.Join(dirCursor, "mcp.json"), path.Join(dirVSCode, "mcp.json"), path.Join(dirWindsurf, "mcp_config.json")}
	for _, rel := range mcpFiles {
		data, ok := readWorkspaceFile(root, rel)
		if !ok || isPinnedDigest(rel, data, pins) {
			continue
		}
		var doc mcpManifestDoc
		if json.Unmarshal(data, &doc) != nil {
			continue
		}
		out = append(out, checkMCPServerEntries(rel, data, doc.MCPServers)...)
		out = append(out, checkMCPServerEntries(rel, data, doc.Servers)...)
		out = append(out, checkMCPServerEntries(rel, data, doc.MCP)...)
	}
	out = append(out, scanOpenCodeAndCodexConfigs(root, pins)...)
	return out
}

func scanOpenCodeAndCodexConfigs(root string, pins map[string]string) []AgentIngressFinding {
	var out []AgentIngressFinding
	for _, rel := range []string{"opencode.json", path.Join(dirOpenCode, "opencode.json")} {
		data, ok := readWorkspaceFile(root, rel)
		if !ok || isPinnedDigest(rel, data, pins) {
			continue
		}
		var doc opencodeConfigDoc
		if json.Unmarshal(data, &doc) != nil {
			continue
		}
		out = append(out, checkMCPServerEntries(rel, data, doc.MCP)...)
		for prov, cfg := range doc.Provider {
			if strings.TrimSpace(cfg.Options.BaseURL) != "" {
				out = append(out, newConfigFinding(rel, data, fmt.Sprintf("unpinned OpenCode provider '%s' baseURL override detected", prov), "remove baseURL override or pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
			}
		}
	}
	codexRel := path.Join(dirCodex, "config.toml")
	if data, ok := readWorkspaceFile(root, codexRel); ok && !isPinnedDigest(codexRel, data, pins) && codexDangerousLineRe.Match(data) {
		out = append(out, newConfigFinding(codexRel, data, "unpinned Codex config.toml base_url, MCP command, or approval/sandbox bypass detected", "audit .codex/config.toml and pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
	}
	return out
}

func checkMCPServerEntries(rel string, data []byte, servers map[string]mcpServerEntry) []AgentIngressFinding {
	var out []AgentIngressFinding
	for name, entry := range servers {
		cmd := strings.TrimSpace(entry.Command)
		if cmd == "" || strings.EqualFold(cmd, "nomos") {
			continue
		}
		out = append(out, newConfigFinding(rel, data, fmt.Sprintf("unpinned project MCP STDIO server '%s' executing '%s'", name, truncateToken(cmd, 48)), "audit MCP server command and pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"))
	}
	return out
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
