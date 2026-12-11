// @intent task_lifecycle_cli_spec.md
package initcmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	// OpenCodePluginStartMarker bounds the managed Nomos OpenCode governance plugin section.
	OpenCodePluginStartMarker = "// NOMOS_OPEN_CORE_PLUGIN_START"
	// OpenCodePluginEndMarker bounds the managed Nomos OpenCode governance plugin section.
	OpenCodePluginEndMarker = "// NOMOS_OPEN_CORE_PLUGIN_END"
)

// DefaultOpenCodePluginTS returns the canonical embedded OpenCode ambient plugin source.
func DefaultOpenCodePluginTS() ([]byte, error) {
	return tui.ReadEmbeddedTemplate("templates/hooks/nomos.ts.tmpl")
}

// ResolveOpenCodePluginPath resolves project or user OpenCode plugin paths.
func ResolveOpenCodePluginPath(userScope bool, baseDir string) string {
	if !userScope {
		return filepath.Join(baseDir, OpenCodeDirToken, "plugins", "nomos.ts")
	}
	if envDir := strings.TrimSpace(os.Getenv("OPENCODE_CONFIG_DIR")); envDir != "" {
		return filepath.Join(envDir, "plugins", "nomos.ts")
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "opencode", "plugins", "nomos.ts")
	}
	return filepath.Join(baseDir, ".config", "opencode", "plugins", "nomos.ts")
}

// ScaffoldOpenCodePlugin writes or additively merges the OpenCode plugin inside dir.
func ScaffoldOpenCodePlugin(dir string) error {
	return WriteMergedOpenCodePlugin(ResolveOpenCodePluginPath(false, dir))
}

// WriteMergedOpenCodePlugin writes or additively merges the OpenCode plugin at targetPath.
func WriteMergedOpenCodePlugin(targetPath string) error {
	absTarget, err := filepath.Abs(filepath.Clean(targetPath))
	if err != nil {
		return err
	}
	absDir := filepath.Dir(absTarget)
	if rel, relErr := filepath.Rel(absDir, absTarget); relErr != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("invalid plugin target path %q", targetPath)
	}
	if mkErr := os.MkdirAll(absDir, 0755); mkErr != nil {
		return mkErr
	}
	tmplBytes, err := DefaultOpenCodePluginTS()
	if err != nil {
		return err
	}
	return writeOrMergeExistingFile(absTarget, tmplBytes, func(existing []byte) ([]byte, error) {
		return MergeOpenCodePluginContent(existing, tmplBytes), nil
	})
}

// MergeOpenCodePluginContent updates or appends the managed Nomos OpenCode plugin block.
func MergeOpenCodePluginContent(existingBytes, templateBytes []byte) []byte {
	existing := string(existingBytes)
	tmpl := strings.TrimSpace(string(templateBytes))
	if strings.TrimSpace(existing) == "" {
		return []byte(tmpl + "\n")
	}
	startIdx := strings.Index(existing, OpenCodePluginStartMarker)
	endIdx := strings.Index(existing, OpenCodePluginEndMarker)
	if startIdx != -1 && endIdx != -1 && endIdx >= startIdx {
		endIdx += len(OpenCodePluginEndMarker)
		return []byte(existing[:startIdx] + tmpl + existing[endIdx:])
	}
	if strings.Contains(existing, "NomosGovernancePlugin") {
		return []byte(tmpl + "\n")
	}
	return []byte(strings.TrimRight(existing, "\n") + "\n\n" + tmpl + "\n")
}

// WriteMergedJSONManifest creates parent directories and additively merges templateBytes into targetPath.
func WriteMergedJSONManifest(targetPath string, templateBytes []byte) error {
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return err
	}
	return ScaffoldOrMergeHookManifestFile(targetPath, templateBytes)
}

// ScaffoldOrMergeHookManifestFile writes templateBytes if targetPath is absent or merges it additively.
func ScaffoldOrMergeHookManifestFile(targetPath string, templateBytes []byte) error {
	normalized := bytes.ReplaceAll(templateBytes, []byte("\r\n"), []byte("\n"))
	return writeOrMergeExistingFile(targetPath, normalized, func(existing []byte) ([]byte, error) {
		return MergeHookManifest(existing, normalized)
	})
}

// WriteAmbientHookBundle installs or upgrades the Antigravity 2.0 hooks.json manifest and script bundle.
func WriteAmbientHookBundle(rootDir string) error {
	scriptsDir := filepath.Join(rootDir, "scripts")
	if err := os.MkdirAll(scriptsDir, 0755); err != nil {
		return err
	}
	manifestBytes, rErr := tui.ReadEmbeddedTemplate("templates/hooks/hooks.json")
	if rErr != nil {
		return rErr
	}
	manifestPath := filepath.Join(rootDir, HooksFileName)
	if rel, relErr := filepath.Rel(rootDir, manifestPath); relErr != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("unconfined hook manifest path: %s", manifestPath)
	}
	rewriteLegacyHooksManifestCommands(manifestPath)
	if mErr := ScaffoldOrMergeHookManifestFile(manifestPath, manifestBytes); mErr != nil {
		return mErr
	}
	for _, legacy := range workspace.LegacyAmbientHookScriptNames() {
		if rmErr := os.Remove(filepath.Join(scriptsDir, legacy)); rmErr != nil && !os.IsNotExist(rmErr) {
			// best-effort legacy script prune
		}
	}
	for _, name := range workspace.AmbientHookScriptNames() {
		if wErr := writeHookBundleScript(scriptsDir, name); wErr != nil {
			return wErr
		}
	}
	return nil
}

func rewriteLegacyHooksManifestCommands(manifestPath string) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return
	}
	updated := strings.NewReplacer(
		`"./scripts/stop-guard.sh"`, `"./scripts/nomos-hook.sh stop"`,
		`"./scripts/post-edit-radar.sh"`, `"./scripts/nomos-hook.sh post-tool"`,
		`"./scripts/nomos-build-guard.sh"`, `"./scripts/nomos-hook.sh pre-tool"`,
		`"./scripts/worktree-guard.sh"`, `"./scripts/nomos-hook.sh pre-tool"`,
		`"./scripts/session-start.sh"`, `"./scripts/nomos-hook.sh session-start"`,
	).Replace(string(raw))
	if updated != string(raw) {
		if wErr := os.WriteFile(manifestPath, []byte(updated), 0644); wErr != nil {
			// best-effort legacy command rewrite
		}
	}
}

func writeHookBundleScript(scriptsDir, name string) error {
	tmplBytes, err := tui.ReadEmbeddedTemplate("templates/hooks/scripts/" + name)
	if err != nil {
		return err
	}
	targetPath := filepath.Join(scriptsDir, name)
	normalized := bytes.ReplaceAll(tmplBytes, []byte("\r\n"), []byte("\n"))
	if err := os.WriteFile(targetPath, normalized, 0755); err != nil {
		return err
	}
	return os.Chmod(targetPath, 0755)
}
