// @intent task_lifecycle_cli_spec.md
package initcmd

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
)

const (
	protocolStartMarker = "<!-- NOMOS_OPEN_CORE_PROTOCOL_START -->"
	protocolEndMarker   = "<!-- NOMOS_OPEN_CORE_PROTOCOL_END -->"
	claudeAgentsImport  = "@AGENTS.md"
)

func writeOrMergeExistingFile(targetPath string, defaultBytes []byte, mergeFn func(existing []byte) ([]byte, error)) error {
	existingBytes, err := os.ReadFile(targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			return os.WriteFile(targetPath, defaultBytes, 0644)
		}
		return err
	}
	merged, mErr := mergeFn(existingBytes)
	if mErr != nil {
		return mErr
	}
	return os.WriteFile(targetPath, merged, 0644)
}

// ScaffoldClaudeConfig creates or normalizes CLAUDE.md with a canonical '@AGENTS.md' import.
func ScaffoldClaudeConfig(dir string) error {
	return writeOrMergeExistingFile(filepath.Join(dir, "CLAUDE.md"), []byte(claudeAgentsImport+"\n"), func(existing []byte) ([]byte, error) {
		return mergeClaudeImportContent(existing), nil
	})
}

// ProtocolTemplatePathForRepo returns the embedded AGENTS template path matching the repository isolation mode (@intent task_lifecycle_cli_spec.md).
func ProtocolTemplatePathForRepo(dir string) string {
	if cfg, err := config.LoadConfig(dir); err == nil && cfg != nil && cfg.Governance.Boundary.EffectiveIsolationMode() == config.IsolationModeBranch {
		return "templates/AGENTS_BRANCH.md"
	}
	return "templates/AGENTS.md"
}

// ScaffoldAgentsConfig refreshes AGENTS.md for the repository's configured isolation mode.
func ScaffoldAgentsConfig(dir string) error {
	return scaffoldOrMergeProtocolFile(filepath.Join(dir, "AGENTS.md"), ProtocolTemplatePathForRepo(dir))
}

// ScaffoldAgentsConfigForMode merges the Branch Guard or Worktree AGENTS protocol template into AGENTS.md (@intent task_lifecycle_cli_spec.md).
func ScaffoldAgentsConfigForMode(dir string, branchMode bool) error {
	tmplPath := "templates/AGENTS.md"
	if branchMode {
		tmplPath = "templates/AGENTS_BRANCH.md"
	}
	return scaffoldOrMergeProtocolFile(filepath.Join(dir, "AGENTS.md"), tmplPath)
}

func scaffoldOrMergeProtocolFile(targetPath, templatePath string) error {
	tmplBytes, err := tui.ReadEmbeddedTemplate(templatePath)
	if err != nil {
		return err
	}
	return writeOrMergeExistingFile(targetPath, tmplBytes, func(existing []byte) ([]byte, error) {
		return MergeProtocolContent(existing, tmplBytes), nil
	})
}

// MergeProtocolContent replaces or prepends the managed Nomos Open-Core Protocol section.
func MergeProtocolContent(existingBytes, templateBytes []byte) []byte {
	existing := string(existingBytes)
	template := strings.TrimSpace(string(templateBytes))
	if strings.TrimSpace(existing) == "" {
		return []byte(template + "\n")
	}
	startIdx := strings.Index(existing, protocolStartMarker)
	endIdx := strings.Index(existing, protocolEndMarker)
	if startIdx != -1 && endIdx != -1 && endIdx >= startIdx {
		endIdx += len(protocolEndMarker)
		return []byte(existing[:startIdx] + template + existing[endIdx:])
	}
	return []byte(template + "\n\n---\n\n" + strings.TrimSpace(existing) + "\n")
}

func mergeClaudeImportContent(existingBytes []byte) []byte {
	existing := strings.TrimSpace(string(existingBytes))
	if existing == "" {
		return []byte(claudeAgentsImport + "\n")
	}
	startIdx := strings.Index(existing, protocolStartMarker)
	endIdx := strings.Index(existing, protocolEndMarker)
	if startIdx != -1 && endIdx != -1 && endIdx >= startIdx {
		prefix := strings.TrimSpace(existing[:startIdx])
		suffix := stripLeadingHorizontalRule(existing[endIdx+len(protocolEndMarker):])
		return assembleClaudeSections(prefix, suffix)
	}
	if HasClaudeAgentsImportLine(existing) {
		return []byte(existing + "\n")
	}
	return []byte(claudeAgentsImport + "\n\n" + existing + "\n")
}

func assembleClaudeSections(prefix, suffix string) []byte {
	var parts []string
	if prefix != "" {
		parts = append(parts, prefix)
	}
	if !HasClaudeAgentsImportLine(prefix) && !HasClaudeAgentsImportLine(suffix) {
		parts = append(parts, claudeAgentsImport)
	}
	if suffix != "" {
		parts = append(parts, suffix)
	}
	if len(parts) == 0 {
		return []byte(claudeAgentsImport + "\n")
	}
	return []byte(strings.Join(parts, "\n\n") + "\n")
}

func stripLeadingHorizontalRule(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "---" {
		return ""
	}
	if strings.HasPrefix(trimmed, "---\n") {
		return strings.TrimSpace(strings.TrimPrefix(trimmed, "---\n"))
	}
	return trimmed
}

// HasClaudeAgentsImportLine reports whether content already includes a standalone '@AGENTS.md' import line.
func HasClaudeAgentsImportLine(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == claudeAgentsImport {
			return true
		}
	}
	return false
}
