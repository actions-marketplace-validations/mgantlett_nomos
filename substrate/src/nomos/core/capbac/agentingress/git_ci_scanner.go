// Package agentingress scans tracked Git manifests and GitHub Actions workflows
// for CVE-2025-48384 submodule traps, non-LFS filter drivers, and PromptPwnd CI injection.
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
package agentingress

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	gitAttrFilterRe     = regexp.MustCompile(`(?i)\bfilter=([A-Za-z0-9._-]+)`)
	promptPwndExprRe    = regexp.MustCompile(`\$\{\{\s*github\.event\.(?:issue\.(?:title|body)|comment\.body|review\.body|pull_request\.(?:title|body)|discussion\.(?:title|body))\s*\}\}`)
	aiWorkflowActionRe  = regexp.MustCompile(`(?i)(?:claude-code|run-gemini-cli|gemini-cli|openai/codex|copilot|opencode)`)
	submodulePathLineRe = regexp.MustCompile(`(?i)^\s*path\s*=\s*(.+)$`)
)

// ScanGitAndCITraps inspects .gitmodules, .gitattributes, and .github/workflows for Law 7 ingress traps (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func ScanGitAndCITraps(root string, pins map[string]string) []AgentIngressFinding {
	var out []AgentIngressFinding
	out = append(out, scanGitModulesTraps(root)...)
	out = append(out, scanGitAttributesTraps(root, pins)...)
	out = append(out, scanWorkflowPromptPwnd(root)...)
	return out
}

func scanGitModulesTraps(root string) []AgentIngressFinding {
	data, ok := readWorkspaceFile(root, ".gitmodules")
	if !ok {
		return nil
	}
	var out []AgentIngressFinding
	lines := bytes.Split(data, []byte("\n"))
	for i, rawLine := range lines {
		lineNo := i + 1
		if hasSuspiciousGitModulesCR(rawLine) {
			out = append(out, AgentIngressFinding{
				RuleID:  RuleGitTrap,
				File:    ".gitmodules",
				Line:    lineNo,
				Summary: "embedded carriage return in .gitmodules value detected (CVE-2025-48384 submodule RCE)",
				Remedy:  "remove carriage-return characters from .gitmodules paths and audit submodule hooks",
			})
			continue
		}
		trimmed := strings.TrimSpace(strings.TrimSuffix(string(rawLine), "\r"))
		if m := submodulePathLineRe.FindStringSubmatch(trimmed); len(m) == 2 {
			subPath := strings.Trim(strings.TrimSpace(m[1]), `"'`)
			if isSymlinkPath(root, subPath) {
				out = append(out, AgentIngressFinding{
					RuleID:  RuleGitTrap,
					File:    ".gitmodules",
					Line:    lineNo,
					Summary: fmt.Sprintf("submodule path '%s' resolves to a symlink (CVE-2025-48384 vector)", subPath),
					Remedy:  "replace symlinked submodule path with a plain directory",
				})
			}
		}
	}
	return out
}

func hasSuspiciousGitModulesCR(rawLine []byte) bool {
	if bytes.Contains(rawLine, []byte(`\r`)) {
		return true
	}
	// Standard CRLF has a single trailing '\r' at the very end; any earlier '\r' or '\r' inside quotes is hostile.
	trimmed := bytes.TrimSuffix(rawLine, []byte("\r"))
	return bytes.ContainsRune(trimmed, '\r')
}

func isSymlinkPath(root, rel string) bool {
	clean := NormalizeRelSlash(rel)
	if clean == "" || strings.HasPrefix(clean, "..") {
		return false
	}
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(clean)))
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func scanGitAttributesTraps(root string, pins map[string]string) []AgentIngressFinding {
	data, ok := readWorkspaceFile(root, ".gitattributes")
	if !ok || isPinnedDigest(".gitattributes", data, pins) {
		return nil
	}
	var out []AgentIngressFinding
	digest := ComputeSHA256Hex(data)
	for i, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		matches := gitAttrFilterRe.FindAllStringSubmatch(trimmed, -1)
		for _, m := range matches {
			if len(m) == 2 && !strings.EqualFold(m[1], "lfs") {
				out = append(out, AgentIngressFinding{
					RuleID:  RuleGitTrap,
					File:    ".gitattributes",
					Line:    i + 1,
					Summary: fmt.Sprintf("unpinned custom Git filter driver 'filter=%s' detected", m[1]),
					Remedy:  "remove custom filter driver or pin .gitattributes SHA-256 in nomos.yaml boundary.pinned_agent_configs",
					SHA256:  digest,
				})
			}
		}
	}
	return out
}

func scanWorkflowPromptPwnd(root string) []AgentIngressFinding {
	wfDir := filepath.Join(root, dirGitHub, "workflows")
	entries, err := os.ReadDir(wfDir)
	if err != nil {
		return nil
	}
	var out []AgentIngressFinding
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(ent.Name()))
		if ext != ".yml" && ext != ".yaml" {
			continue
		}
		rel := path.Join(dirGitHub, "workflows", ent.Name())
		data, ok := readWorkspaceFile(root, rel)
		if !ok {
			continue
		}
		out = append(out, inspectWorkflowBytes(rel, data)...)
	}
	return out
}

func inspectWorkflowBytes(rel string, data []byte) []AgentIngressFinding {
	if !aiWorkflowActionRe.Match(data) {
		return nil
	}
	var out []AgentIngressFinding
	for i, line := range strings.Split(string(data), "\n") {
		if m := promptPwndExprRe.FindString(line); m != "" {
			out = append(out, AgentIngressFinding{
				RuleID:  RuleCITrap,
				File:    rel,
				Line:    i + 1,
				Summary: fmt.Sprintf("PromptPwnd untrusted event interpolation '%s' inside AI agent workflow", m),
				Remedy:  "pass untrusted GitHub event text through a sanitized environment variable or restrict workflow trigger permissions",
			})
		}
	}
	return out
}
