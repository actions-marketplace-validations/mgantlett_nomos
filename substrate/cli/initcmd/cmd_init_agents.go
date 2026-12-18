// @intent task_lifecycle_cli_spec.md
package initcmd

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

var canonicalInitAgents = []string{
	AgentClaude, AgentCursor, AgentOpenCode, AgentGemini,
	AgentAgy, AgentVSCode, AgentCodex, AgentWindsurf,
}

// InitSummaryData carries Day-0 workspace initialization results for terminal summary rendering.
type InitSummaryData struct {
	Out                   io.Writer
	AbsDir                string
	DefaultBranch         string
	CurrentBranch         string
	IsProtectedBranch     bool
	Worktrees             bool
	Local                 bool
	Shadow                bool
	Strict                bool
	SelectedAgents        []string
	IsGitRepo             bool
	CreatedBaselineCommit bool
	PreInitXray           *xray.XrayReport
	WroteBaseline         bool
	InferredBoundaries    int
	PromotedStrict        bool
	CIFiles               []string
}

// CanonicalInitAgents returns the ordered list of all supported --agents target IDs.
func CanonicalInitAgents() []string {
	return append([]string(nil), canonicalInitAgents...)
}

// ResolveInitAgents parses an explicit --agents CSV or auto-detects installed agent environments.
func ResolveInitAgents(absDir, rawFlag string) ([]string, error) {
	if strings.TrimSpace(rawFlag) != "" {
		return ParseSelectedAgents(rawFlag)
	}
	return detectInstalledAgents(absDir), nil
}

// ParseSelectedAgents validates and deduplicates a comma-separated --agents filter.
func ParseSelectedAgents(raw string) ([]string, error) {
	seen := make(map[string]bool)
	var selected []string
	for _, part := range strings.Split(raw, ",") {
		tok := strings.ToLower(strings.TrimSpace(part))
		if tok == "" {
			continue
		}
		if tok == "all" {
			return append([]string(nil), canonicalInitAgents...), nil
		}
		if !slices.Contains(canonicalInitAgents, tok) {
			return nil, types.NewNomosError(types.ErrCodeValidationFailed, "unknown agent target %q", tok).
				WithRemedy("valid --agents targets: claude, cursor, opencode, gemini, agy, vscode, codex, windsurf, all")
		}
		if !seen[tok] {
			seen[tok] = true
			selected = append(selected, tok)
		}
	}
	if len(selected) == 0 {
		return nil, types.NewNomosError(types.ErrCodeValidationFailed, "empty --agents filter").
			WithRemedy("pass comma-separated values from: claude, cursor, opencode, gemini, agy, vscode, codex, windsurf, all")
	}
	return selected, nil
}

func detectInstalledAgents(absDir string) []string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}
	var detected []string
	for _, agent := range canonicalInitAgents {
		if hasAgentDirSignal(absDir, agent) || hasAgentBinaryOnPath(agent) || hasAgentHomeSignal(homeDir, agent) {
			detected = append(detected, agent)
		}
	}
	return detected
}

func anyRelPathExists(base string, rels ...string) bool {
	if strings.TrimSpace(base) == "" {
		return false
	}
	for _, r := range rels {
		if PathExists(filepath.Join(base, r)) {
			return true
		}
	}
	return false
}

func hasAgentHomeSignal(homeDir, agent string) bool {
	if strings.TrimSpace(homeDir) == "" {
		return false
	}
	switch agent {
	case AgentCodex:
		return PathExists(ResolveCodexHomeDir(homeDir))
	case AgentWindsurf:
		return PathExists(ResolveWindsurfHomeDir(homeDir)) || anyRelPathExists(homeDir, WindsurfDirToken)
	}
	homeRels := map[string][]string{
		AgentClaude: {ClaudeDirToken}, AgentCursor: {CursorDirToken},
		AgentOpenCode: {filepath.Join(".config", "opencode"), OpenCodeDirToken},
		AgentGemini:   {GeminiDirToken}, AgentAgy: {AgentsDirToken, filepath.Join(GeminiDirToken, "antigravity")},
		AgentVSCode: {CopilotDirToken},
	}
	return anyRelPathExists(homeDir, homeRels[agent]...)
}

// DetectExistingHookAgents returns the agent IDs with installed Nomos hook manifests in absDir.
func DetectExistingHookAgents(absDir string) []string {
	byID := map[string]string{
		AgentOpenCode: ResolveOpenCodePluginPath(false, absDir),
		AgentAgy:      filepath.Join(absDir, AgentsDirToken, HooksFileName),
	}
	for _, sp := range JSONAgentProviders() {
		byID[sp.ID] = sp.ResolvePath(false, absDir)
	}
	var existing []string
	for _, agent := range canonicalInitAgents {
		if FileExists(byID[agent]) {
			existing = append(existing, agent)
		}
	}
	return existing
}

func hasAgentDirSignal(absDir, agent string) bool {
	dirRels := map[string][]string{
		AgentClaude: {ClaudeDirToken, "CLAUDE.md"}, AgentCursor: {CursorDirToken},
		AgentOpenCode: {OpenCodeDirToken, "opencode.json"}, AgentGemini: {GeminiDirToken},
		AgentAgy: {AgentsDirToken}, AgentVSCode: {".vscode", filepath.Join(VSCodeHooksDirToken, VSCodeHooksSubdirToken)},
		AgentCodex: {CodexDirToken}, AgentWindsurf: {WindsurfDirToken},
	}
	return anyRelPathExists(absDir, dirRels[agent]...)
}

func hasAgentBinaryOnPath(agent string) bool {
	_, err := exec.LookPath(agent)
	return err == nil
}

// PathExists reports whether p exists on disk.
func PathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// FileExists reports whether p exists on disk as a non-directory file.
func FileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// ContainsAgent reports whether target appears in agents.
func ContainsAgent(agents []string, target string) bool {
	return slices.Contains(agents, target)
}

// ScaffoldAmbientHooks refreshes ambient lifecycle hooks for existing or detected workspace agents.
func ScaffoldAmbientHooks(dir string) error {
	existing := resolveExistingWorkspaceAgents(dir)
	if ContainsAgent(existing, AgentAgy) || PathExists(filepath.Join(dir, AgentsDirToken, "workflows")) {
		PruneLegacyWorkflows(dir)
	}
	return ScaffoldAmbientHooksForSelection(dir, existing)
}

func resolveExistingWorkspaceAgents(absDir string) []string {
	if existing := DetectExistingHookAgents(absDir); len(existing) > 0 {
		return existing
	}
	var signaled []string
	for _, agent := range canonicalInitAgents {
		if hasAgentDirSignal(absDir, agent) {
			signaled = append(signaled, agent)
		}
	}
	if len(signaled) > 0 {
		return signaled
	}
	return canonicalInitAgents
}

// ScaffoldAmbientHooksForSelection installs or merges hook manifests for the selected agent IDs.
func ScaffoldAmbientHooksForSelection(dir string, agents []string) error {
	for _, agent := range agents {
		if err := scaffoldSingleAgentHooks(dir, agent); err != nil {
			return err
		}
	}
	return nil
}

func scaffoldSingleAgentHooks(dir, agent string) error {
	if agent == AgentAgy {
		return WriteAmbientHookBundle(filepath.Join(dir, AgentsDirToken))
	}
	if agent == AgentOpenCode {
		return ScaffoldOpenCodePlugin(dir)
	}
	for _, sp := range JSONAgentProviders() {
		if sp.ID == agent {
			if err := WriteMergedJSONManifest(sp.ResolvePath(false, dir), sp.Template()); err != nil {
				return err
			}
			if sp.ID == AgentVSCode {
				if tErr := ensureCopilotTrustedFolder(dir); tErr != nil {
					// best-effort Copilot CLI trustedFolders registration
				}
			}
			return nil
		}
	}
	return nil
}

// PruneLegacyWorkflows deletes retired slash-workflow markdown files under .agents/workflows.
func PruneLegacyWorkflows(dir string) {
	wfDir := filepath.Join(dir, AgentsDirToken, "workflows")
	for _, name := range []string{"nomos-handshake.md", "nomos-idle.md", "nomos-review.md"} {
		if rErr := os.Remove(filepath.Join(wfDir, name)); rErr != nil && !os.IsNotExist(rErr) {
			// best-effort prune
		}
	}
	if entries, err := os.ReadDir(wfDir); err == nil && len(entries) == 0 {
		if rErr := os.Remove(wfDir); rErr != nil && !os.IsNotExist(rErr) {
			// best-effort directory prune
		}
	}
}

// PrintInitializationSummary renders the Day-0 workspace initialization receipt to info.Out.
func PrintInitializationSummary(info InitSummaryData) {
	out := info.Out
	if out == nil {
		out = os.Stdout
	}
	check := tui.UiSuccessStyle.Render("✓")
	modeLabel := resolveInitModeLabel(info.Worktrees, info.Local, info.Strict, info.Shadow)

	WriteSummaryLine(out, "%s %s\n", tui.RenderBrandTitle("Initialized Nomos workspace in"), tui.UiBoldValueStyle.Render(info.AbsDir))
	WriteSummaryLine(out, "  %s Governance mode: %s\n", check, tui.UiBoldValueStyle.Render(modeLabel))
	WriteSummaryLine(out, "  %s Configuration & protocol: %s\n", check, tui.UiCommandStyle.Render("nomos.yaml, AGENTS.md"))
	printInitAgentHooksLine(out, check, info.SelectedAgents)
	printInitRatchetAndBoundaryLines(out, check, info)
	if len(info.CIFiles) > 0 {
		WriteSummaryLine(out, "  %s CI workflows: %s\n", check, tui.UiCommandStyle.Render(strings.Join(info.CIFiles, ", ")))
		WriteSummaryLine(out, "  %s README badge: %s\n", check, tui.UiMutedStyle.Render(FormatReadmeBadgeSnippet(filepath.Base(info.AbsDir))))
	}
	if info.CreatedBaselineCommit {
		WriteSummaryLine(out, "  %s Created baseline governance commit on %s\n", check, tui.UiBoldValueStyle.Render(info.DefaultBranch))
	}
	printGitAndNextGuidance(out, check, info)
}

func printInitAgentHooksLine(out io.Writer, check string, agents []string) {
	if len(agents) > 0 {
		WriteSummaryLine(out, "  %s Agent hooks: %s %s\n", check,
			tui.UiMutedStyle.Render(strings.Join(agents, ", ")),
			tui.UiMutedStyle.Render("(reload open IDE/agent sessions so newly wired hooks activate)"))
		return
	}
	WriteSummaryLine(out, "  %s Agent hooks: %s\n", check,
		tui.UiMutedStyle.Render("none auto-detected (wire anytime: nomos init --agents claude|cursor|opencode|gemini|agy|vscode|codex|windsurf)"))
}

func printInitRatchetAndBoundaryLines(out io.Writer, check string, info InitSummaryData) {
	if info.Strict {
		label := "Strict mode active (full structural & test ceilings enforced)"
		if info.PromotedStrict {
			label = "Promoted existing nomos.yaml to strict_mode: true (historical baseline preserved)"
		}
		WriteSummaryLine(out, "  %s %s\n", check, tui.UiBoldValueStyle.Render(label))
	} else if info.WroteBaseline && info.PreInitXray != nil {
		hotspots := len(info.PreInitXray.Hotspots)
		WriteSummaryLine(out, "  %s Ratchet active: %s %s\n", check,
			tui.UiBoldValueStyle.Render(fmt.Sprintf("0 of %d existing hotspot(s) will fail; only net-new debt in touched files is gated", hotspots)),
			tui.UiCommandStyle.Render(fmt.Sprintf("(%s · score %d/100 · grade %s)", constants.FileNomosBaselineJSON, info.PreInitXray.HangoverScore, info.PreInitXray.Grade)))
	} else if !info.Worktrees {
		WriteSummaryLine(out, "  %s Ratchet active: %s\n", check,
			tui.UiMutedStyle.Render("anti-cheat & security gates live; pass --strict anytime for full ceilings"))
	}
	if info.InferredBoundaries > 0 {
		WriteSummaryLine(out, "  %s Auto-locked boundaries: %s\n", check,
			tui.UiSuccessStyle.Render(fmt.Sprintf("%d clean architecture rule(s)", info.InferredBoundaries)))
	}
}

func resolveInitModeLabel(worktrees, local, strict, shadow bool) string {
	if worktrees && local {
		return "Hermetic Worktrees (Local Stealth)"
	}
	if worktrees {
		return "Hermetic Worktrees"
	}
	posture := "Ratchet"
	if shadow {
		posture = "Passive Shadow Audit"
	} else if strict {
		posture = "Strict"
	}
	if local {
		return fmt.Sprintf("Branch Guard (Local Stealth · %s)", posture)
	}
	return fmt.Sprintf("Branch Guard (%s)", posture)
}

func printGitAndNextGuidance(out io.Writer, check string, info InitSummaryData) {
	if info.IsGitRepo {
		WriteSummaryLine(out, "  %s Installed git defense hooks %s\n", check, tui.UiMutedStyle.Render("(pre-commit, commit-msg, post-commit, pre-push)"))
	} else {
		WriteSummaryLine(out, "  %s\n", tui.UiWarnStyle.Render("! Git defense hooks not installed (run 'git init' to enable)"))
	}
	if !info.Worktrees {
		WriteSummaryLine(out, "  %s Verified local memory connected\n", check)
	} else {
		WriteSummaryLine(out, "  %s Living Ledger & Mneme storage connected\n", check)
	}
	if !info.Worktrees {
		if info.Shadow {
			WriteSummaryLine(out, "\n  %s\n", tui.UiSuccessStyle.Render("Passive 7-day shadow audit active (0 blocks). Keep coding normally; run 'nomos status' for your 7-day bleed-rate digest or 'nomos init' to enforce."))
			return
		}
		if info.CurrentBranch != "" && info.CurrentBranch != info.DefaultBranch && !info.IsProtectedBranch {
			WriteSummaryLine(out, "\n  %s\n", tui.UiSuccessStyle.Render(fmt.Sprintf("Ready on branch %s. Keep coding with your agent; run 'nomos status' anytime to view catches.", info.CurrentBranch)))
			return
		}
		if info.Local {
			WriteSummaryLine(out, "\n  %s\n", tui.UiSuccessStyle.Render("Ready on normal branches. Switch to a feature branch: git switch -c feat/<topic> (run 'nomos status' anytime to view catches)."))
			return
		}
		WriteSummaryLine(out, "\n  %s\n", tui.UiSuccessStyle.Render("Ready on normal branches. Commit Day-0 setup (git add . && git commit -m \"chore: init nomos\") or switch to a feature branch: git switch -c feat/<topic> (run 'nomos status' anytime to view catches)."))
		return
	}
	if info.CreatedBaselineCommit {
		WriteSummaryLine(out, "\n  %s\n", tui.UiSuccessStyle.Render("Workspace ready for Tier 1 agent indirect control."))
		return
	}
	WriteSummaryLine(out, "  %s\n", tui.UiSuccessStyle.Render("✨ Workspace ready. Provision an isolated task via nomos task chore \"<title>\"."))
}

// WriteSummaryLine prints formatted initialization status output while ignoring non-fatal writer errors.
func WriteSummaryLine(out io.Writer, format string, args ...any) {
	if _, err := fmt.Fprintf(out, format, args...); err != nil {
		// non-fatal output write failure
	}
}
