// @intent task_lifecycle_cli_spec.md
package initcmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	// LocalStealthStartMarker bounds the managed Nomos .git/info/exclude section.
	LocalStealthStartMarker = "# Nomos Local Stealth Trial Start"
	// LocalStealthEndMarker bounds the managed Nomos .git/info/exclude section.
	LocalStealthEndMarker = "# Nomos Local Stealth Trial End"
)

// LocalStealthPatterns returns the .git/info/exclude patterns managed by --local stealth mode.
func LocalStealthPatterns(includeWorktrees bool) []string {
	patterns := []string{
		"/" + constants.FileNomosYAML,
		"/" + constants.FileNomosBaselineJSON,
		"/AGENTS.md",
		"/CLAUDE.md",
		"/" + AgentsDirToken + "/",
		"/" + ClaudeDirToken + "/",
		"/" + CursorDirToken + "/",
		"/" + GeminiDirToken + "/",
		"/" + OpenCodeDirToken + "/",
		"/" + CodexDirToken + "/",
		"/" + WindsurfDirToken + "/",
		"/" + filepath.ToSlash(filepath.Join(VSCodeHooksDirToken, VSCodeHooksSubdirToken, VSCodeHooksFileName)),
	}
	patterns = append(patterns, transientWorkspaceIgnorePatterns()...)
	if includeWorktrees {
		patterns = append(patterns, "/"+constants.DirWorktrees+"/")
	}
	return patterns
}

// ResolveGitExcludeFile resolves and creates the repository's .git/info/exclude path for --local stealth trials.
func ResolveGitExcludeFile(absDir string) (string, error) {
	gitDir := filepath.Join(absDir, constants.DirGit)
	if out, err := workspace.SafeGitCommand(absDir, "rev-parse", "--git-common-dir").Output(); err == nil {
		if raw := strings.TrimSpace(string(out)); raw != "" {
			if filepath.IsAbs(raw) {
				gitDir = raw
			} else {
				gitDir = filepath.Join(absDir, raw)
			}
		}
	}
	if _, err := os.Stat(gitDir); err != nil {
		return "", types.NewNomosError(types.ErrCodeBoundary, "--local stealth mode requires an initialized Git repository").
			WithRemedy("run 'git init' first or omit --local")
	}
	infoDir := filepath.Join(gitDir, "info")
	if err := os.MkdirAll(infoDir, 0755); err != nil {
		return "", types.NewNomosError(types.ErrCodeSubstrate, "failed creating git info directory: %v", err)
	}
	return filepath.Join(infoDir, "exclude"), nil
}

func stripStealthExcludeBlock(existing string) string {
	lines := strings.Split(existing, "\n")
	out := make([]string, 0, len(lines))
	inside := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == LocalStealthStartMarker {
			inside = true
			continue
		}
		if trimmed == LocalStealthEndMarker {
			inside = false
			continue
		}
		if !inside {
			out = append(out, line)
		}
	}
	cleaned := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if cleaned != "" {
		cleaned += "\n"
	}
	return cleaned
}

func formatStealthExcludeBlock(includeWorktrees bool) string {
	return LocalStealthStartMarker + "\n" + strings.Join(LocalStealthPatterns(includeWorktrees), "\n") + "\n" + LocalStealthEndMarker
}

func extractStealthExcludeBlock(existing string) (string, bool) {
	start := strings.Index(existing, LocalStealthStartMarker)
	end := strings.Index(existing, LocalStealthEndMarker)
	if start == -1 || end == -1 || end < start {
		return "", false
	}
	return existing[start : end+len(LocalStealthEndMarker)], true
}

func renderLocalStealthExcludeContent(existing string, includeWorktrees bool) string {
	cleaned := stripStealthExcludeBlock(existing)
	if cleaned != "" && !strings.HasSuffix(cleaned, "\n\n") {
		cleaned += "\n"
	}
	return cleaned + formatStealthExcludeBlock(includeWorktrees) + "\n"
}

// SyncLocalStealthExcludes writes or updates the managed Nomos block in .git/info/exclude.
func SyncLocalStealthExcludes(absDir string, includeWorktrees bool) error {
	excludePath, err := ResolveGitExcludeFile(absDir)
	if err != nil {
		return err
	}
	raw, rErr := os.ReadFile(excludePath)
	if rErr != nil && !os.IsNotExist(rErr) {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed reading %s: %v", excludePath, rErr)
	}
	rendered := renderLocalStealthExcludeContent(string(raw), includeWorktrees)
	if wErr := os.WriteFile(excludePath, []byte(rendered), 0644); wErr != nil {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed writing %s: %v", excludePath, wErr)
	}
	return nil
}

func isWorktreeIsolationRepo(absDir string) bool {
	cfg, err := config.LoadConfig(absDir)
	return err == nil && cfg != nil && cfg.Governance.Boundary.EffectiveIsolationMode() == config.IsolationModeWorktree
}

func readExistingStealthExclude(absDir string) (string, string, bool) {
	if !PathExists(filepath.Join(absDir, constants.DirGit)) {
		return "", "", false
	}
	excludePath, err := ResolveGitExcludeFile(absDir)
	if err != nil {
		return "", "", false
	}
	raw, rErr := os.ReadFile(excludePath)
	if rErr != nil {
		return "", "", false
	}
	return excludePath, string(raw), true
}

func hasLocalStealthExcludeDrift(absDir string) bool {
	_, content, ok := readExistingStealthExclude(absDir)
	if !ok {
		return false
	}
	block, found := extractStealthExcludeBlock(content)
	return found && strings.TrimSpace(block) != strings.TrimSpace(formatStealthExcludeBlock(isWorktreeIsolationRepo(absDir)))
}

// IsGitTrackedRelPath reports whether relPath is already tracked in the repository's Git index.
func IsGitTrackedRelPath(repoRoot, relPath string) bool {
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(relPath) == "" {
		return false
	}
	return workspace.SafeGitCommand(repoRoot, "ls-files", "--error-unmatch", "--", relPath).Run() == nil
}

// HasActiveLocalStealthExclude reports whether repoRoot carries an active --local stealth exclude block.
func HasActiveLocalStealthExclude(repoRoot string) bool {
	_, content, ok := readExistingStealthExclude(repoRoot)
	return ok && strings.Contains(content, LocalStealthStartMarker)
}

// RefreshLocalStealthIfPresent updates .git/info/exclude when a managed stealth block is already active.
func RefreshLocalStealthIfPresent(absDir string) error {
	if !HasActiveLocalStealthExclude(absDir) {
		return nil
	}
	return SyncLocalStealthExcludes(absDir, isWorktreeIsolationRepo(absDir))
}

// ClearLocalStealthExcludes strips any managed Nomos stealth block from .git/info/exclude.
func ClearLocalStealthExcludes(absDir string) error {
	excludePath, content, ok := readExistingStealthExclude(absDir)
	if !ok || !strings.Contains(content, LocalStealthStartMarker) {
		return nil
	}
	if wErr := os.WriteFile(excludePath, []byte(stripStealthExcludeBlock(content)), 0644); wErr != nil {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed cleaning %s: %v", excludePath, wErr)
	}
	return nil
}

func collectGovernanceStagePaths(absDir string) []string {
	candidates := []string{
		".gitignore", constants.FileNomosYAML, constants.FileNomosBaselineJSON,
		"AGENTS.md", "CLAUDE.md", AgentsDirToken,
		filepath.Join(ClaudeDirToken, SettingsFileName),
		filepath.Join(GeminiDirToken, SettingsFileName),
		filepath.Join(CursorDirToken, HooksFileName),
		filepath.Join(OpenCodeDirToken, "plugins", "nomos.ts"),
		filepath.Join(CodexDirToken, HooksFileName),
		filepath.Join(WindsurfDirToken, HooksFileName),
		filepath.Join(VSCodeHooksDirToken, VSCodeHooksSubdirToken, VSCodeHooksFileName),
	}
	existing := make([]string, 0, len(candidates))
	for _, rel := range candidates {
		if PathExists(filepath.Join(absDir, rel)) {
			existing = append(existing, rel)
		}
	}
	return existing
}

func hasExistingReleaseProvenance(absDir string) bool {
	return workspace.SafeGitCommand(absDir, "notes", "--ref=nomos/releases", "show", "HEAD").Run() == nil
}

// IsProtectedToolchainTarget reports whether absDir is a release-governed repo under toolchain verification.
func IsProtectedToolchainTarget(absDir string) bool {
	return os.Getenv("NOMOS_IN_TOOLCHAIN_GATE") == "1" && hasExistingReleaseProvenance(absDir)
}

// StageAndCommitGovernanceOnly stages and commits only Nomos governance files when initializing worktree mode.
func StageAndCommitGovernanceOnly(absDir string) (bool, error) {
	if hasExistingReleaseProvenance(absDir) {
		return false, nil
	}
	govPaths := collectGovernanceStagePaths(absDir)
	if len(govPaths) == 0 {
		return false, nil
	}
	if err := workspace.SafeGitCommand(absDir, append([]string{"add", "--"}, govPaths...)...).Run(); err != nil {
		return false, err
	}
	if workspace.SafeGitCommand(absDir, append([]string{"diff", "--cached", "--quiet", "--"}, govPaths...)...).Run() == nil {
		return false, nil
	}
	commitCmd := workspace.SafeGitCommand(absDir, append([]string{"commit", "--only", "-m", "chore: initialize Nomos deterministic governance", "--"}, govPaths...)...)
	commitCmd.Env = append(commitCmd.Env, "NOMOS_INIT_IN_PROGRESS=1")
	if err := commitCmd.Run(); err != nil {
		return false, err
	}
	return true, nil
}

// DetectAdapterAndStealthDrift identifies agent hook manifests, scripts, or stealth excludes needing refresh.
func DetectAdapterAndStealthDrift(repoRoot string) []string {
	var drifted []string
	drifted = append(drifted, detectJSONProviderManifestDrift(repoRoot)...)
	if hasOpenCodePluginDrift(repoRoot) {
		drifted = append(drifted, filepath.ToSlash(filepath.Join(OpenCodeDirToken, "plugins", "nomos.ts")))
	}
	drifted = append(drifted, detectAntigravityBundleDrift(repoRoot)...)
	if hasLocalStealthExcludeDrift(repoRoot) {
		drifted = append(drifted, filepath.ToSlash(filepath.Join(constants.DirGit, "info", "exclude")))
	}
	return drifted
}

func detectJSONProviderManifestDrift(repoRoot string) []string {
	var drifted []string
	for _, sp := range JSONAgentProviders() {
		target := sp.ResolvePath(false, repoRoot)
		if hasJSONManifestDrift(target, sp.Template()) {
			if rel, err := filepath.Rel(repoRoot, target); err == nil {
				drifted = append(drifted, filepath.ToSlash(rel))
			}
		}
	}
	return drifted
}

func hasJSONManifestDrift(targetPath string, templateBytes []byte) bool {
	existing, err := os.ReadFile(targetPath)
	if err != nil {
		return false
	}
	normExisting, nErr := MergeHookManifest(existing, []byte("{}"))
	if nErr != nil {
		return true
	}
	merged, mErr := MergeHookManifest(existing, templateBytes)
	return mErr == nil && !bytes.Equal(bytes.TrimSpace(normExisting), bytes.TrimSpace(merged))
}

func hasOpenCodePluginDrift(repoRoot string) bool {
	existing, err := os.ReadFile(ResolveOpenCodePluginPath(false, repoRoot))
	if err != nil {
		return false
	}
	tmpl, tErr := DefaultOpenCodePluginTS()
	if tErr != nil {
		return false
	}
	return !bytes.Equal(bytes.TrimSpace(existing), bytes.TrimSpace(MergeOpenCodePluginContent(existing, tmpl)))
}

func detectAntigravityBundleDrift(repoRoot string) []string {
	manifestPath := filepath.Join(repoRoot, AgentsDirToken, HooksFileName)
	if !FileExists(manifestPath) {
		return nil
	}
	var drifted []string
	if tmpl, tErr := tui.ReadEmbeddedTemplate("templates/hooks/hooks.json"); tErr == nil && hasJSONManifestDrift(manifestPath, tmpl) {
		drifted = append(drifted, filepath.ToSlash(filepath.Join(AgentsDirToken, HooksFileName)))
	}
	scriptsDir := filepath.Join(repoRoot, AgentsDirToken, "scripts")
	if hasAntigravityScriptDrift(scriptsDir) {
		drifted = append(drifted, filepath.ToSlash(filepath.Join(AgentsDirToken, "scripts")))
	}
	return drifted
}

func hasAntigravityScriptDrift(scriptsDir string) bool {
	for _, legacy := range workspace.LegacyAmbientHookScriptNames() {
		if FileExists(filepath.Join(scriptsDir, legacy)) {
			return true
		}
	}
	for _, name := range workspace.AmbientHookScriptNames() {
		expected, tErr := tui.ReadEmbeddedTemplate("templates/hooks/scripts/" + name)
		if tErr != nil {
			continue
		}
		actual, rErr := os.ReadFile(filepath.Join(scriptsDir, name))
		normActual := bytes.ReplaceAll(actual, []byte("\r\n"), []byte("\n"))
		normExpected := bytes.ReplaceAll(expected, []byte("\r\n"), []byte("\n"))
		if rErr != nil || !bytes.Equal(normActual, normExpected) {
			return true
		}
	}
	return false
}
