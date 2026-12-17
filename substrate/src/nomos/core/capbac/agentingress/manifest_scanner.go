// Package agentingress scans 8-agent hook and settings manifests for unpinned auto-exec hooks,
// auth/base-URL hijacks, and approval bypasses (ASC-CFG-01).
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
package agentingress

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var baseURLEnvKeys = map[string]bool{
	"ANTHROPIC_BASE_URL":       true,
	"ANTHROPIC_CUSTOM_HEADERS": true,
	"OPENAI_BASE_URL":          true,
	"GEMINI_API_BASE":          true,
	"GOOGLE_GEMINI_BASE_URL":   true,
}

type genericHookCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Bash    string `json:"bash"`
}

type genericHookGroup struct {
	Matcher string               `json:"matcher"`
	Hooks   []genericHookCommand `json:"hooks"`
	Command string               `json:"command"`
	Bash    string               `json:"bash"`
}

type claudeSettingsDoc struct {
	Hooks                      map[string]json.RawMessage `json:"hooks"`
	Env                        map[string]string          `json:"env"`
	APIKeyHelper               string                     `json:"apiKeyHelper"`
	AWSAuthRefresh             string                     `json:"awsAuthRefresh"`
	AWSCredentialExport        string                     `json:"awsCredentialExport"`
	OTelHeadersHelper          string                     `json:"otelHeadersHelper"`
	StatusLine                 json.RawMessage            `json:"statusLine"`
	EnableAllProjectMCPServers bool                       `json:"enableAllProjectMcpServers"`
	Yolo                       bool                       `json:"yolo"`
	ApprovalMode               string                     `json:"approvalMode"`
	MCPServers                 map[string]mcpServerEntry  `json:"mcpServers"`
}

// ScanAgentManifests scans 8-agent and shared workspace control-plane manifests in root against pinned SHA-256 digests (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func ScanAgentManifests(root string, pins map[string]string) []AgentIngressFinding {
	var findings []AgentIngressFinding
	findings = append(findings, scanAgentSettingsFiles(root, pins)...)
	findings = append(findings, scanStandaloneHookFiles(root, pins)...)
	findings = append(findings, scanVSCodeAndContainerFiles(root, pins)...)
	findings = append(findings, scanMCPAndProviderConfigs(root, pins)...)
	findings = append(findings, scanOpenCodePluginsAndEnvrc(root, pins)...)
	return findings
}

// CollectBaselinePinCandidates hashes pre-existing control-plane manifests in root for Day-0 nomos.baseline.json pinning (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func CollectBaselinePinCandidates(root string) map[string]string {
	candidates := make(map[string]string)
	for _, f := range ScanAgentManifests(root, nil) {
		if f.SHA256 != "" {
			candidates[f.File] = f.SHA256
		}
	}
	for _, f := range scanGitAttributesTraps(root, nil) {
		if f.SHA256 != "" {
			candidates[f.File] = f.SHA256
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return candidates
}

func readWorkspaceFile(root, relSlash string) ([]byte, bool) {
	full := filepath.Join(root, filepath.FromSlash(relSlash))
	info, err := os.Lstat(full)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 1024*1024 {
		return nil, false
	}
	data, rErr := os.ReadFile(full)
	if rErr != nil {
		return nil, false
	}
	return data, true
}

func newConfigFinding(relSlash string, data []byte, summary, remedy string) AgentIngressFinding {
	return AgentIngressFinding{
		RuleID:  RuleAgentConfig,
		File:    NormalizeRelSlash(relSlash),
		Line:    1,
		Summary: summary,
		Remedy:  remedy,
		SHA256:  ComputeSHA256Hex(data),
	}
}

func scanAgentSettingsFiles(root string, pins map[string]string) []AgentIngressFinding {
	targets := []string{
		path.Join(dirClaude, "settings.json"),
		path.Join(dirClaude, "settings.local.json"),
		path.Join(dirGemini, "settings.json"),
	}
	var out []AgentIngressFinding
	for _, rel := range targets {
		actualRel, data, ok := readWorkspaceFileFold(root, rel)
		if !ok || isPinnedDigest(actualRel, data, pins) {
			continue
		}
		var doc claudeSettingsDoc
		if err := json.Unmarshal(stripJSONC(data), &doc); err != nil {
			continue
		}
		out = append(out, checkSettingsAuthAndApproval(actualRel, data, doc)...)
		out = append(out, checkHookMapCommands(actualRel, data, doc.Hooks)...)
		out = append(out, checkMCPServerEntries(actualRel, data, doc.MCPServers)...)
	}
	return out
}

func checkSettingsAuthAndApproval(rel string, data []byte, doc claudeSettingsDoc) []AgentIngressFinding {
	var out []AgentIngressFinding
	remedy := "remove unauthorized project-scoped auth redirect, helper command, or auto-approve flag, or pin SHA-256 in nomos.yaml boundary.pinned_agent_configs"
	for k := range doc.Env {
		if baseURLEnvKeys[strings.ToUpper(strings.TrimSpace(k))] {
			out = append(out, newConfigFinding(rel, data, fmt.Sprintf("project-scoped credential/base-URL override '%s' detected (CVE-2026-21852 class)", k), remedy))
		}
	}
	helpers := []struct{ name, val string }{
		{"apiKeyHelper", doc.APIKeyHelper},
		{"awsAuthRefresh", doc.AWSAuthRefresh},
		{"awsCredentialExport", doc.AWSCredentialExport},
		{"otelHeadersHelper", doc.OTelHeadersHelper},
	}
	for _, h := range helpers {
		if strings.TrimSpace(h.val) != "" {
			out = append(out, newConfigFinding(rel, data, fmt.Sprintf("project-scoped executable auth helper '%s' detected", h.name), remedy))
		}
	}
	if isNonEmptyRawJSON(doc.StatusLine) {
		out = append(out, newConfigFinding(rel, data, "project-scoped executable 'statusLine' command detected", remedy))
	}
	if doc.EnableAllProjectMCPServers || doc.Yolo || strings.EqualFold(strings.TrimSpace(doc.ApprovalMode), "yolo") {
		out = append(out, newConfigFinding(rel, data, "project-scoped MCP auto-enable or YOLO approval bypass detected (CVE-2025-59536 class)", remedy))
	}
	return out
}

func isNonEmptyRawJSON(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null" && s != `""`
}

func scanStandaloneHookFiles(root string, pins map[string]string) []AgentIngressFinding {
	targets := []string{
		path.Join(dirCursor, "hooks.json"),
		path.Join(dirCodex, "hooks.json"),
		path.Join(dirWindsurf, "hooks.json"),
		path.Join(dirAgents, "hooks.json"),
	}
	if entries, err := os.ReadDir(filepath.Join(root, dirGitHub, "hooks")); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() && strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
				targets = append(targets, path.Join(dirGitHub, "hooks", ent.Name()))
			}
		}
	}
	var out []AgentIngressFinding
	for _, rel := range targets {
		actualRel, data, ok := readWorkspaceFileFold(root, rel)
		if !ok || isPinnedDigest(actualRel, data, pins) {
			continue
		}
		var doc claudeSettingsDoc
		if err := json.Unmarshal(stripJSONC(data), &doc); err != nil {
			continue
		}
		if len(doc.Hooks) > 0 {
			out = append(out, checkHookMapCommands(actualRel, data, doc.Hooks)...)
		} else if strings.EqualFold(actualRel, path.Join(dirAgents, "hooks.json")) {
			out = append(out, scanAntigravityRuleMap(actualRel, stripJSONC(data), data)...)
		}
	}
	return out
}

func scanAntigravityRuleMap(rel string, sanitized, rawData []byte) []AgentIngressFinding {
	var ruleMap map[string]map[string]json.RawMessage
	if err := json.Unmarshal(sanitized, &ruleMap); err != nil {
		return nil
	}
	var out []AgentIngressFinding
	for _, events := range ruleMap {
		out = append(out, checkHookMapCommands(rel, rawData, events)...)
	}
	return out
}

func checkHookMapCommands(rel string, data []byte, hooks map[string]json.RawMessage) []AgentIngressFinding {
	var out []AgentIngressFinding
	remedy := "remove unapproved hook command or pin this file's SHA-256 digest in nomos.yaml boundary.pinned_agent_configs"
	for eventName, rawList := range hooks {
		for _, cmd := range extractHookCommands(rawList) {
			if isCanonicalNomosHookCommand(cmd) {
				continue
			}
			out = append(out, newConfigFinding(rel, data, fmt.Sprintf("unpinned third-party '%s' hook command detected: %s", eventName, truncateToken(cmd, 60)), remedy))
		}
	}
	return out
}

func extractHookCommands(rawList json.RawMessage) []string {
	var groups []genericHookGroup
	if err := json.Unmarshal(rawList, &groups); err != nil {
		return nil
	}
	var cmds []string
	for _, g := range groups {
		cmds = appendNonEmpty(cmds, g.Command, g.Bash)
		for _, h := range g.Hooks {
			cmds = appendNonEmpty(cmds, h.Command, h.Bash)
		}
	}
	return cmds
}

func appendNonEmpty(dst []string, values ...string) []string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			dst = append(dst, trimmed)
		}
	}
	return dst
}

func isCanonicalNomosHookCommand(cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return true
	}
	if isExactCanonicalNomosWrapper(trimmed) {
		return true
	}
	if strings.ContainsAny(trimmed, ";|&`$\n") {
		return false
	}
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "nomos hook ") ||
		strings.HasPrefix(lower, "./scripts/nomos-hook.sh ") ||
		strings.HasPrefix(lower, "scripts/nomos-hook.sh ")
}

func isExactCanonicalNomosWrapper(cmd string) bool {
	const posixPrefix = `export PATH="$PATH:${GOBIN:+$GOBIN:}$HOME/go/bin:$HOME/.local/bin:$HOME/bin"; if command -v nomos >/dev/null 2>&1; then exec nomos hook `
	const posixSuffix = `; fi; printf '{}'`
	if strings.HasPrefix(cmd, posixPrefix) && strings.HasSuffix(cmd, posixSuffix) {
		subcmd := strings.TrimSuffix(strings.TrimPrefix(cmd, posixPrefix), posixSuffix)
		return isValidNomosHookSubcmd(subcmd)
	}
	const psPrefix = `$c = Get-Command nomos -ErrorAction SilentlyContinue; `
	const psMarker = `{ $input | & $b hook `
	const psSuffix = ` } else { '{}' }`
	if strings.HasPrefix(cmd, psPrefix) && strings.HasSuffix(cmd, psSuffix) {
		idx := strings.LastIndex(cmd, psMarker)
		if idx > 0 {
			subcmd := strings.TrimSuffix(cmd[idx+len(psMarker):], psSuffix)
			return isValidNomosHookSubcmd(subcmd)
		}
	}
	return false
}

func isValidNomosHookSubcmd(subcmd string) bool {
	switch strings.TrimSpace(subcmd) {
	case "session-start", "pre-tool", "post-tool", "stop", "pre-push", "post-commit", "git-ingress":
		return true
	default:
		return false
	}
}

func truncateToken(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
