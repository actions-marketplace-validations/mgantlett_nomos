package initcmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureCopilotTrustedFolder_MergesIdempotentlyAndPreservesKeys(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("COPILOT_CONFIG_DIR", cfgDir)
	cfgPath := filepath.Join(cfgDir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"banner":"never","trustedFolders":["/existing/repo"]}`+"\n"), 0600); err != nil {
		t.Fatalf("seed copilot config: %v", err)
	}

	repoDir := t.TempDir()
	if err := ScaffoldAmbientHooksForSelection(repoDir, []string{AgentVSCode}); err != nil {
		t.Fatalf("ScaffoldAmbientHooksForSelection(vscode): %v", err)
	}
	if err := ensureCopilotTrustedFolder(repoDir); err != nil {
		t.Fatalf("second ensureCopilotTrustedFolder: %v", err)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read copilot config: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse copilot config: %v", err)
	}
	if parsed["banner"] != "never" {
		t.Fatalf("expected existing key banner=never preserved, got %#v", parsed["banner"])
	}
	folders, ok := parsed["trustedFolders"].([]any)
	if !ok || len(folders) != 2 {
		t.Fatalf("expected 2 deduplicated trustedFolders entries, got %#v", parsed["trustedFolders"])
	}
	absRepo, _ := filepath.Abs(repoDir)
	if folders[0] != "/existing/repo" || folders[1] != filepath.Clean(absRepo) {
		t.Fatalf("unexpected trustedFolders order/content: %#v", folders)
	}
}

func TestEnsureIDEBoundarySettings_TrustsClonedCopilotRepoWithoutMutatingTrackedSettings(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("COPILOT_CONFIG_DIR", cfgDir)
	repoDir := t.TempDir()

	hooksDir := filepath.Join(repoDir, ".github", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		t.Fatalf("mkdir hooks: %v", err)
	}
	if err := os.WriteFile(filepath.Join(hooksDir, "nomos.json"), DefaultVSCodeHooksJSON(), 0644); err != nil {
		t.Fatalf("write nomos.json: %v", err)
	}
	if err := EnsureIDEBoundarySettings(repoDir); err != nil {
		t.Fatalf("EnsureIDEBoundarySettings: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, "config.json"))
	if err != nil {
		t.Fatalf("expected copilot config.json created for cloned repo: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse config.json: %v", err)
	}
	absRepo, _ := filepath.Abs(repoDir)
	if !copilotHasTrustedFolder(parsed, filepath.Clean(absRepo)) {
		t.Fatalf("expected cloned repo %s in trustedFolders, got %#v", absRepo, parsed)
	}
}

func TestEnsureCopilotTrustedFolder_SkipsPhantomCreationWhenCopilotAbsent(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("COPILOT_CONFIG_DIR", "")
	t.Setenv("PATH", t.TempDir())

	repoDir := t.TempDir()
	if err := ScaffoldAmbientHooksForSelection(repoDir, []string{AgentVSCode}); err != nil {
		t.Fatalf("ScaffoldAmbientHooksForSelection(vscode): %v", err)
	}
	cfgDir := filepath.Join(homeDir, CopilotDirToken)
	if PathExists(cfgDir) {
		t.Fatalf("expected ~/.copilot not to be created when Copilot CLI is absent, found %s", cfgDir)
	}

	if err := os.MkdirAll(cfgDir, 0700); err != nil {
		t.Fatalf("mkdir ~/.copilot: %v", err)
	}
	if err := ensureCopilotTrustedFolder(repoDir); err != nil {
		t.Fatalf("ensureCopilotTrustedFolder with existing ~/.copilot: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, copilotConfigFileName))
	if err != nil {
		t.Fatalf("expected ~/.copilot/config.json once ~/.copilot exists: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse config.json: %v", err)
	}
	absRepo, _ := filepath.Abs(repoDir)
	if !copilotHasTrustedFolder(parsed, filepath.Clean(absRepo)) {
		t.Fatalf("expected repo %s in trustedFolders, got %#v", absRepo, parsed)
	}
}
