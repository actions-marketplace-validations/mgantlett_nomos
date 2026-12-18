// @intent task_lifecycle_cli_spec.md
package initcmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const copilotConfigFileName = "config.json"

// resolveCopilotConfigDir resolves COPILOT_CONFIG_DIR or ~/.copilot for GitHub Copilot CLI configuration.
func resolveCopilotConfigDir() (string, bool) {
	if envDir := strings.TrimSpace(os.Getenv("COPILOT_CONFIG_DIR")); envDir != "" {
		return filepath.Clean(envDir), true
	}
	homeDir, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(homeDir) == "" {
		return "", false
	}
	return filepath.Join(homeDir, CopilotDirToken), false
}

// ensureCopilotTrustedFolder non-destructively adds repoRoot to ~/.copilot/config.json trustedFolders
// so GitHub Copilot CLI loads project-level .github/hooks/nomos.json hooks on Day 0.
func ensureCopilotTrustedFolder(repoRoot string) error {
	cleanRoot := canonicalRepoTrustPath(repoRoot)
	cfgDir, explicit := resolveCopilotConfigDir()
	if cleanRoot == "" || cfgDir == "" {
		return nil
	}
	if !explicit && !PathExists(cfgDir) && !hasAgentBinaryOnPath("copilot") {
		return nil
	}
	cfgPath, ok := confinedCopilotConfigPath(cfgDir)
	if !ok {
		return nil
	}
	rootMap, readable, err := loadCopilotConfigMap(cfgPath)
	if err != nil || !readable || copilotHasTrustedFolder(rootMap, cleanRoot) {
		return err
	}
	var folders []any
	if existing, okSlice := rootMap["trustedFolders"].([]any); okSlice {
		folders = existing
	}
	rootMap["trustedFolders"] = append(folders, cleanRoot)
	if mkErr := os.MkdirAll(cfgDir, 0700); mkErr != nil {
		return mkErr
	}
	out, mErr := MarshalManifestNoHTML(rootMap)
	if mErr != nil {
		return mErr
	}
	return os.WriteFile(cfgPath, out, 0600)
}

func canonicalRepoTrustPath(repoRoot string) string {
	trimmed := strings.TrimSpace(repoRoot)
	if trimmed == "" || trimmed == "." {
		return ""
	}
	if abs, err := filepath.Abs(trimmed); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(trimmed)
}

func confinedCopilotConfigPath(cfgDir string) (string, bool) {
	absBase, err := filepath.Abs(cfgDir)
	if err != nil {
		return "", false
	}
	absTarget, err := filepath.Abs(filepath.Join(absBase, copilotConfigFileName))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return absTarget, true
}

func loadCopilotConfigMap(cfgPath string) (map[string]any, bool, error) {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return make(map[string]any), true, nil
		}
		return nil, false, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return make(map[string]any), true, nil
	}
	var parsed map[string]any
	if uErr := json.Unmarshal(raw, &parsed); uErr != nil {
		return nil, false, nil
	}
	if parsed == nil {
		parsed = make(map[string]any)
	}
	return parsed, true, nil
}

func copilotHasTrustedFolder(rootMap map[string]any, cleanRoot string) bool {
	existing, ok := rootMap["trustedFolders"].([]any)
	if !ok {
		return false
	}
	for _, item := range existing {
		if s, sOK := item.(string); sOK && filepath.Clean(s) == cleanRoot {
			return true
		}
	}
	return false
}
