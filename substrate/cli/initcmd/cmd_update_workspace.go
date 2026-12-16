// @intent task_lifecycle_cli_spec.md
package initcmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const schemaRawPrefix = "https://raw.githubusercontent.com/mgantlett/nomos/v"

// DetectWorkspaceContractDrift inspects a Nomos-governed repository for managed template or schema tag drift.
// @intent task_lifecycle_cli_spec.md #UpdateReport
func DetectWorkspaceContractDrift(repoRoot string) []string {
	cleanRoot := strings.TrimSpace(repoRoot)
	configPath := filepath.Join(cleanRoot, constants.FileNomosYAML)
	if cleanRoot == "" || !PathExists(configPath) {
		return nil
	}
	var drifted []string
	if hasSchemaPinDrift(configPath) {
		drifted = append(drifted, constants.FileNomosYAML)
	}
	stealth := HasActiveLocalStealthExclude(cleanRoot)
	if !(stealth && IsGitTrackedRelPath(cleanRoot, "AGENTS.md")) && hasProtocolFileDrift(cleanRoot, filepath.Join(cleanRoot, "AGENTS.md")) {
		drifted = append(drifted, "AGENTS.md")
	}
	if !(stealth && IsGitTrackedRelPath(cleanRoot, "CLAUDE.md")) && hasClaudeFileDrift(filepath.Join(cleanRoot, "CLAUDE.md")) {
		drifted = append(drifted, "CLAUDE.md")
	}
	return append(drifted, DetectAdapterAndStealthDrift(cleanRoot)...)
}

func hasSchemaPinDrift(configPath string) bool {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return false
	}
	pinVer := extractNomosSchemaPinVersion(string(data))
	return pinVer != "" && CompareSemver(pinVer, tui.ResolveAppVersion()) < 0
}

func extractNomosSchemaPinVersion(content string) string {
	idx := strings.Index(content, schemaRawPrefix)
	if idx == -1 {
		return ""
	}
	rest := content[idx+len(schemaRawPrefix):]
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return ""
	}
	return strings.TrimSpace(rest[:slash])
}

func hasProtocolFileDrift(repoRoot, targetPath string) bool {
	existing, err := os.ReadFile(targetPath)
	if err != nil {
		return false
	}
	tmpl, tErr := tui.ReadEmbeddedTemplate(ProtocolTemplatePathForRepo(repoRoot))
	if tErr != nil {
		return false
	}
	return !bytes.Equal(bytes.TrimSpace(existing), bytes.TrimSpace(MergeProtocolContent(existing, tmpl)))
}

func hasClaudeFileDrift(targetPath string) bool {
	existing, err := os.ReadFile(targetPath)
	if err != nil {
		return false
	}
	return !bytes.Equal(bytes.TrimSpace(existing), bytes.TrimSpace(mergeClaudeImportContent(existing)))
}

// SyncWorkspaceContracts refreshes managed AGENTS.md, CLAUDE.md, ambient hooks, schema pin, and git hooks in repoRoot.
// @intent task_lifecycle_cli_spec.md #UpdateReport
func SyncWorkspaceContracts(repoRoot string) ([]string, error) {
	absDir, err := validateSyncWorkspaceDir(repoRoot)
	if err != nil {
		return nil, err
	}
	refreshed, rErr := refreshManagedWorkspaceArtifacts(absDir)
	if rErr != nil {
		return nil, rErr
	}
	if sErr := RefreshLocalStealthIfPresent(absDir); sErr != nil {
		return nil, sErr
	}
	if gErr := refreshWorkspaceGitHooks(absDir); gErr != nil {
		return nil, gErr
	}
	return refreshed, nil
}

func validateSyncWorkspaceDir(repoRoot string) (string, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return "", types.NewNomosError(types.ErrCodeBoundary, "workspace directory is required for --sync-workspace")
	}
	absDir, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", types.NewNomosError(types.ErrCodeBoundary, "failed resolving workspace path %s: %v", repoRoot, err)
	}
	if !PathExists(filepath.Join(absDir, constants.FileNomosYAML)) {
		return "", types.NewNomosError(types.ErrCodeValidationFailed, "no %s found in %s", constants.FileNomosYAML, absDir).
			WithRemedy("run 'nomos init' first to initialize Nomos governance in this repository")
	}
	return absDir, nil
}

func refreshManagedWorkspaceArtifacts(absDir string) ([]string, error) {
	var refreshed []string
	updated, uErr := refreshNomosSchemaPin(filepath.Join(absDir, constants.FileNomosYAML))
	if uErr != nil {
		return nil, uErr
	}
	if updated {
		refreshed = append(refreshed, constants.FileNomosYAML)
	}
	stealth := HasActiveLocalStealthExclude(absDir)
	if !(stealth && IsGitTrackedRelPath(absDir, "AGENTS.md")) {
		if err := ScaffoldAgentsConfig(absDir); err != nil {
			return nil, types.NewNomosError(types.ErrCodeSubstrate, "failed refreshing AGENTS.md: %v", err)
		}
		refreshed = append(refreshed, "AGENTS.md")
	}
	if FileExists(filepath.Join(absDir, "CLAUDE.md")) && !(stealth && IsGitTrackedRelPath(absDir, "CLAUDE.md")) {
		if err := ScaffoldClaudeConfig(absDir); err != nil {
			return nil, types.NewNomosError(types.ErrCodeSubstrate, "failed refreshing CLAUDE.md: %v", err)
		}
		refreshed = append(refreshed, "CLAUDE.md")
	}
	if err := ScaffoldAmbientHooks(absDir); err != nil {
		return nil, types.NewNomosError(types.ErrCodeSubstrate, "failed refreshing ambient lifecycle hooks: %v", err)
	}
	if FileExists(filepath.Join(absDir, AgentsDirToken, HooksFileName)) {
		refreshed = append(refreshed, filepath.ToSlash(filepath.Join(AgentsDirToken, HooksFileName)))
	}
	return refreshed, nil
}

func refreshWorkspaceGitHooks(absDir string) error {
	if fi, err := os.Stat(filepath.Join(absDir, constants.DirGit)); err != nil || !fi.IsDir() {
		return nil
	}
	if hErr := workspace.InstallHooks(absDir); hErr != nil {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed refreshing git defense hooks: %v", hErr)
	}
	return nil
}

func refreshNomosSchemaPin(configPath string) (bool, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return false, err
	}
	content := string(data)
	pinVer := extractNomosSchemaPinVersion(content)
	if pinVer == "" || CompareSemver(pinVer, tui.ResolveAppVersion()) >= 0 {
		return false, nil
	}
	oldToken := schemaRawPrefix + pinVer + "/nomos.schema.json"
	newToken := schemaRawPrefix + strings.TrimPrefix(tui.ResolveAppVersion(), "v") + "/nomos.schema.json"
	updated := strings.Replace(content, oldToken, newToken, 1)
	if updated == content {
		return false, nil
	}
	if wErr := os.WriteFile(configPath, []byte(updated), 0644); wErr != nil {
		return false, types.NewNomosError(types.ErrCodeSubstrate, "failed updating schema pin in %s: %v", configPath, wErr)
	}
	return true, nil
}

// FormatWorkspaceDriftNotice returns a 1-line notice when managed workspace contracts lag behind the installed binary.
// @intent task_lifecycle_cli_spec.md #UpdateReport
func FormatWorkspaceDriftNotice(repoRoot string) string {
	drifted := DetectWorkspaceContractDrift(repoRoot)
	if len(drifted) == 0 {
		return ""
	}
	return fmt.Sprintf("managed contracts behind v%s (%s) · run 'nomos update --sync-workspace'",
		strings.TrimPrefix(tui.ResolveAppVersion(), "v"), strings.Join(drifted, ", "))
}
