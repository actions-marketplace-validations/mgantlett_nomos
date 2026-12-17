// Package hookcmd implements Ring 3 Git ingress quarantine hooks and Ring 4 SessionStart preflight tainting.
// @intent nomos_hermetic_worktree_spec.md
// @intent task_lifecycle_cli_spec.md
package hookcmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/spf13/cobra"
)

func newHookGitIngressCmd() *cobra.Command {
	var targetDir, eventName, prevRef, nextRef string
	cmd := &cobra.Command{
		Use:   "git-ingress",
		Short: "Scan incoming post-merge or post-checkout diffs for Law 7 agent supply-chain hazards",
		Long: `Evaluate incoming Git merge or branch checkout diffs for unpinned 8-agent auto-exec hooks,
folderOpen tasks, auth/base-URL overrides, Git/CI traps, and stealth Unicode payloads.
Defaults to warn mode with ShieldCategorySecurityAirlock telemetry and TaintUntrustedExternal,
or relocates unpinned auto-exec manifests into .tmp/nomos-quarantine/ under git_ingress_mode: quarantine.`,
		Example: `  nomos hook git-ingress --event post-merge --dir .
  nomos hook git-ingress --event post-checkout --prev HEAD~1 --next HEAD --dir .`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir := strings.TrimSpace(targetDir)
			if dir == "" {
				cwd, err := os.Getwd()
				if err != nil {
					return nil
				}
				dir = cwd
			}
			EvaluateGitIngress(dir, eventName, prevRef, nextRef, cmd.ErrOrStderr())
			return nil
		},
	}
	cmd.Flags().StringVar(&targetDir, "dir", "", "Target repository root (defaults to current directory)")
	cmd.Flags().StringVar(&eventName, "event", "post-merge", "Git hook event (post-merge or post-checkout)")
	cmd.Flags().StringVar(&prevRef, "prev", "", "Previous Git revision OID or ref")
	cmd.Flags().StringVar(&nextRef, "next", gitHeadRef, "Target Git revision OID or ref")
	return cmd
}

// EvaluateGitIngress scans incoming Git merge or checkout diffs for unpinned agent auto-exec manifests and stealth Unicode.
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
func EvaluateGitIngress(
	repoRoot, eventName, prevRef, nextRef string,
	errOut io.Writer,
) ([]agentingress.AgentIngressFinding, []string) {
	mode, explicitPins, baselinePins := resolveIngressConfigAndPins(repoRoot)
	if mode == config.GitIngressModeOff {
		return nil, nil
	}
	effPrev := strings.TrimSpace(prevRef)
	if effPrev == "" && strings.EqualFold(strings.TrimSpace(eventName), "post-merge") {
		effPrev = "ORIG_HEAD"
	}
	effNext := strings.TrimSpace(nextRef)
	if effNext == "" {
		effNext = gitHeadRef
	}
	findings := evaluateDiffScopedIngress(repoRoot, effPrev, effNext, explicitPins, baselinePins)
	if len(findings) == 0 {
		return nil, nil
	}
	branch := resolveCurrentGitBranchFast(repoRoot)
	mem.RecordShieldEvent(repoRoot, mem.ShieldCategorySecurityAirlock, "GitIngressGuard", branch, findings[0].RuleID+": "+findings[0].File)
	ApplyWorkspaceIngressTaint(repoRoot, "git-ingress", findings)
	var quarantined []string
	if mode == config.GitIngressModeQuarantine {
		quarantined = quarantineIngressFindings(repoRoot, findings)
	}
	writeGitIngressAlert(errOut, eventName, findings, quarantined)
	return findings, quarantined
}

// EvaluateSessionStartIngressPreflight audits workspace manifests at session boot, applies TaintUntrustedExternal on hazards, and returns an alert banner.
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
func EvaluateSessionStartIngressPreflight(hookRoot string) string {
	if strings.TrimSpace(hookRoot) == "" {
		return ""
	}
	_, explicitPins, baselinePins := resolveIngressConfigAndPins(hookRoot)
	findings := agentingress.EvaluateWorkspace(hookRoot, explicitPins, baselinePins)
	if len(findings) == 0 {
		return ""
	}
	ApplyWorkspaceIngressTaint(hookRoot, "session-start", findings)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("[NOMOS SECURITY ALERT] Detected %d unpinned agent supply-chain hazard(s) in workspace; session tainted with TaintUntrustedExternal:\n", len(findings)))
	limit := min(len(findings), 5)
	for i := 0; i < limit; i++ {
		b.WriteString("  - " + agentingress.FormatFindingLine(findings[i]) + "\n")
	}
	b.WriteString("  Remedy: inspect flagged manifests via 'nomos xray' and run 'nomos verify' after remediation before pushing.")
	return b.String()
}

// ApplyWorkspaceIngressTaint records TaintUntrustedExternal in the workspace CapabilityFlowGraph for ingress findings.
// @intent nomos_hermetic_worktree_spec.md #CapabilityFlowGraph
func ApplyWorkspaceIngressTaint(
	workspaceDir, sourceTool string,
	findings []agentingress.AgentIngressFinding,
) {
	if strings.TrimSpace(workspaceDir) == "" || len(findings) == 0 {
		return
	}
	graph := capbac.LoadWorkspaceFlowGraph(workspaceDir)
	graph.AddTaint(capbac.TaintUntrustedExternal, sourceTool, findings[0].File)
	if saveErr := capbac.SaveWorkspaceFlowGraph(workspaceDir, graph); saveErr != nil {
		return
	}
}

func resolveIngressConfigAndPins(repoRoot string) (string, map[string]string, map[string]string) {
	mode := config.GitIngressModeWarn
	strictMode := false
	var explicitPins, baselinePins map[string]string
	if cfg, err := config.LoadConfig(repoRoot); err == nil && cfg != nil {
		mode = cfg.Governance.Boundary.EffectiveGitIngressMode()
		strictMode = cfg.Governance.QualityGates.StrictMode
		explicitPins = cfg.Governance.Boundary.PinnedAgentConfigs
	}
	if !strictMode {
		baselinePins = agentingress.LoadBaselinePins(repoRoot)
	}
	return mode, explicitPins, baselinePins
}

func evaluateDiffScopedIngress(
	repoRoot, prevRef, nextRef string,
	explicitPins, baselinePins map[string]string,
) []agentingress.AgentIngressFinding {
	changed, ok := resolveChangedRelPaths(repoRoot, prevRef, nextRef)
	if !ok {
		return agentingress.EvaluateWorkspace(repoRoot, explicitPins, baselinePins)
	}
	if len(changed) == 0 {
		return nil
	}
	pins := agentingress.MergePinnedDigests(explicitPins, baselinePins)
	changedSet := make(map[string]bool, len(changed))
	hasControlPlane := false
	var findings []agentingress.AgentIngressFinding
	for _, rel := range changed {
		norm := agentingress.NormalizeRelSlash(rel)
		if norm == "" {
			continue
		}
		changedSet[norm] = true
		if agentingress.IsAgentControlPlaneRelPath(norm) || agentingress.IsInstructionOrRuleRelPath(norm) {
			hasControlPlane = true
		}
		findings = append(findings, scanChangedFileUnicode(repoRoot, norm)...)
	}
	if hasControlPlane {
		for _, f := range agentingress.ScanAgentManifests(repoRoot, pins) {
			if changedSet[f.File] {
				findings = append(findings, f)
			}
		}
		for _, f := range agentingress.ScanGitAndCITraps(repoRoot, pins) {
			if changedSet[f.File] {
				findings = append(findings, f)
			}
		}
	}
	return findings
}

func resolveChangedRelPaths(repoRoot, prevRef, nextRef string) ([]string, bool) {
	if prevRef == "" || strings.Trim(prevRef, "0") == "" {
		return nil, false
	}
	out, err := workspace.SafeGitCommand(repoRoot, "diff", "--name-only", prevRef, nextRef).Output()
	if err != nil {
		return nil, false
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			files = append(files, trimmed)
		}
	}
	return files, true
}

func scanChangedFileUnicode(repoRoot, relSlash string) []agentingress.AgentIngressFinding {
	full := filepath.Join(repoRoot, filepath.FromSlash(relSlash))
	info, err := os.Lstat(full)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Size() == 0 || info.Size() > 1024*1024 {
		return nil
	}
	data, rErr := os.ReadFile(full)
	if rErr != nil {
		return nil
	}
	out := agentingress.ScanStealthUnicode(relSlash, data)
	if agentingress.IsInstructionOrRuleRelPath(relSlash) {
		out = append(out, agentingress.ScanInstructionPayloads(relSlash, data)...)
	}
	return out
}

func quarantineIngressFindings(repoRoot string, findings []agentingress.AgentIngressFinding) []string {
	seen := make(map[string]bool)
	var quarantined []string
	for _, f := range findings {
		if !isQuarantinableManifest(f) || seen[f.File] {
			continue
		}
		seen[f.File] = true
		src := filepath.Join(repoRoot, filepath.FromSlash(f.File))
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		dst := filepath.Join(repoRoot, ".tmp", "nomos-quarantine", filepath.FromSlash(f.File))
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0o755); mkErr != nil {
			continue
		}
		if wErr := os.WriteFile(dst, data, 0o600); wErr != nil {
			continue
		}
		if rmErr := os.Remove(src); rmErr != nil {
			continue
		}
		quarantined = append(quarantined, f.File)
	}
	return quarantined
}

func isQuarantinableManifest(f agentingress.AgentIngressFinding) bool {
	if f.RuleID == agentingress.RuleAgentConfig {
		return true
	}
	return f.RuleID == agentingress.RuleGitTrap && f.File == ".gitattributes"
}

func writeGitIngressAlert(
	errOut io.Writer,
	eventName string,
	findings []agentingress.AgentIngressFinding,
	quarantined []string,
) {
	if errOut == nil || len(findings) == 0 {
		return
	}
	if _, err := fmt.Fprintf(errOut, "\n[NOMOS GIT-INGRESS SECURITY ALERT] (%s) Detected %d supply-chain hazard(s) in incoming commits:\n", eventName, len(findings)); err != nil {
		return
	}
	limit := min(len(findings), 5)
	for i := 0; i < limit; i++ {
		if _, err := fmt.Fprintf(errOut, "  - %s\n", agentingress.FormatFindingLine(findings[i])); err != nil {
			return
		}
	}
	for _, q := range quarantined {
		if _, err := fmt.Fprintf(errOut, "  Quarantined '%s' -> '.tmp/nomos-quarantine/%s'\n", q, q); err != nil {
			return
		}
	}
	if _, err := fmt.Fprintf(errOut, "  Remedy: %s\n\n", findings[0].Remedy); err != nil {
		return
	}
}
