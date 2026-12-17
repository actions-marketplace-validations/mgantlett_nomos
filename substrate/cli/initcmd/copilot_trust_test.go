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
