// Package agentingress implements offline Law 7 static scanners for AI coding-agent
// supply-chain manifests, stealth Unicode payloads, Git config traps, and CI prompt injection.
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
package agentingress

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
)

const (
	// RuleStealthUnicode identifies steganographic Unicode Tags, BiDi overrides, zero-width invisibles, and GlassWorm Variation Selectors.
	RuleStealthUnicode = "ASC-UNI-01"
	// RuleAgentConfig identifies unpinned 8-agent auto-exec hooks, folderOpen tasks, auth/base-URL redirects, and approval bypasses.
	RuleAgentConfig = "ASC-CFG-01"
	// RuleGitTrap identifies hostile .gitmodules carriage-return/symlink traps and unpinned non-LFS .gitattributes filter drivers.
	RuleGitTrap = "ASC-GIT-01"
	// RuleCITrap identifies PromptPwnd untrusted GitHub event interpolations inside AI agent CI workflows.
	RuleCITrap = "ASC-CI-01"
	// RuleInstructionPayload identifies covert HTML-comment prompt injections, untrusted pipe-to-shell loaders, base64 exec stagers, and non-disclosure directives in agent markdown files.
	RuleInstructionPayload = "ASC-INS-01"

	dirClaude       = ".claude"
	dirCursor       = ".cursor"
	dirVSCode       = ".vscode"
	dirGemini       = ".gemini"
	dirCodex        = ".codex"
	dirWindsurf     = ".windsurf"
	dirOpenCode     = ".opencode"
	dirAgents       = ".agents"
	dirGitHub       = ".github"
	dirDevContainer = ".devcontainer"
)

// AgentIngressFinding reports one deterministic Law 7 agent supply-chain finding (#AgentIngressFinding).
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
type AgentIngressFinding struct {
	RuleID  string `json:"rule_id"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Summary string `json:"summary"`
	Remedy  string `json:"remedy"`
	SHA256  string `json:"sha256,omitempty"`
}

// ComputeSHA256Hex computes the lowercase 64-character SHA-256 hex digest of data (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func ComputeSHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// NormalizeRelSlash normalizes a workspace-relative path to clean POSIX slash notation (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func NormalizeRelSlash(rel string) string {
	s := strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	s = strings.TrimPrefix(s, "./")
	clean := path.Clean(s)
	if clean == "." {
		return ""
	}
	return clean
}

// IsInstructionOrRuleRelPath reports whether relSlash targets a root or nested AI agent instruction or rule document (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func IsInstructionOrRuleRelPath(relSlash string) bool {
	norm := strings.ToLower(NormalizeRelSlash(relSlash))
	if norm == "" {
		return false
	}
	base := path.Base(norm)
	switch base {
	case "agents.md", "claude.md", "gemini.md", ".cursorrules", ".windsurfrules", "skill.md":
		return true
	}
	if norm == path.Join(dirGitHub, "copilot-instructions.md") {
		return true
	}
	return hasAnyDirPrefix(norm, []string{
		path.Join(dirCursor, "rules"),
		path.Join(dirWindsurf, "rules"),
		path.Join(dirClaude, "commands"),
		path.Join(dirClaude, "agents"),
		path.Join(dirGitHub, "instructions"),
		path.Join(dirAgents, "skills"),
		path.Join(dirAgents, "rules"),
		path.Join(dirAgents, "workflows"),
	})
}

// IsAgentControlPlaneRelPath reports whether relSlash targets an executable agent, IDE, MCP, container, Git, or CI control-plane file (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func IsAgentControlPlaneRelPath(relSlash string) bool {
	norm := strings.ToLower(NormalizeRelSlash(relSlash))
	if norm == "" {
		return false
	}
	if IsInstructionOrRuleRelPath(norm) || isExactControlPlaneFile(norm) {
		return true
	}
	return hasAnyDirPrefix(norm, []string{
		path.Join(dirGitHub, "hooks"),
		path.Join(dirGitHub, "workflows"),
		path.Join(dirGemini, "hooks"),
		dirOpenCode,
		dirCodex,
		dirWindsurf,
	})
}

func isExactControlPlaneFile(norm string) bool {
	exact := []string{
		path.Join(dirClaude, "settings.json"),
		path.Join(dirClaude, "settings.local.json"),
		".mcp.json",
		path.Join(dirCursor, "mcp.json"),
		path.Join(dirCursor, "hooks.json"),
		path.Join(dirVSCode, "settings.json"),
		path.Join(dirVSCode, "tasks.json"),
		path.Join(dirVSCode, "launch.json"),
		path.Join(dirVSCode, "mcp.json"),
		path.Join(dirVSCode, "extensions.json"),
		path.Join(dirGemini, "settings.json"),
		path.Join(dirAgents, "hooks.json"),
		"opencode.json",
		path.Join(dirDevContainer, "devcontainer.json"),
		".envrc",
		".mise.toml",
		".gitattributes",
		".gitmodules",
	}
	for _, item := range exact {
		if norm == item {
			return true
		}
	}
	return false
}

func hasAnyDirPrefix(norm string, prefixes []string) bool {
	for _, p := range prefixes {
		if norm == p || strings.HasPrefix(norm, p+"/") {
			return true
		}
	}
	return false
}

func isPinnedDigest(relSlash string, data []byte, pins map[string]string) bool {
	if len(pins) == 0 {
		return false
	}
	norm := NormalizeRelSlash(relSlash)
	expected := strings.ToLower(strings.TrimSpace(pins[norm]))
	if expected == "" {
		for k, v := range pins {
			if strings.EqualFold(NormalizeRelSlash(k), norm) {
				expected = strings.ToLower(strings.TrimSpace(v))
				break
			}
		}
	}
	if expected == "" {
		return false
	}
	return expected == ComputeSHA256Hex(data)
}
