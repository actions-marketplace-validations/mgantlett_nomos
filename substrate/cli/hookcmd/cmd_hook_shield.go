// @intent mneme_memory_spec.md #ShieldSummary
// @intent task_lifecycle_cli_spec.md
package hookcmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
)

// ResolveTaskShieldBranch returns branch when set, or falls back to feature/<taskKey> for worktree shield attribution.
// @intent mneme_memory_spec.md #ShieldSummary
func ResolveTaskShieldBranch(branch, taskKey string) string {
	if clean := strings.TrimSpace(branch); clean != "" {
		return clean
	}
	if cleanKey := strings.TrimSpace(taskKey); cleanKey != "" {
		return "feature/" + cleanKey
	}
	return ""
}

// HandleShadowHookVerifyFailure allows Git hook verification to pass non-blockingly under shadow_mode: true while recording counterfactual catches.
// @intent task_lifecycle_cli_spec.md
func HandleShadowHookVerifyFailure(repoRoot, branch string, failCount int) bool {
	if os.Getenv("NOMOS_IN_GIT_HOOK") != "1" {
		return false
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || cfg == nil || !cfg.Governance.Boundary.ShadowMode {
		return false
	}
	curBranch := strings.TrimSpace(branch)
	if curBranch == "" {
		curBranch = resolveCurrentGitBranchFast(repoRoot)
	}
	if IsProtectedTrunkForConfig(curBranch, cfg) {
		mem.RecordShieldEvent(repoRoot, mem.ShieldCategoryTrunkGuard, "ShadowPreCommitTrunk", curBranch, "shadow: direct trunk commit observed")
		failCount++
	}
	fmt.Fprintf(os.Stderr, "👁️  [Nomos Shadow Audit] Recorded %d counterfactual issue(s) without blocking commit (run 'nomos status' for 7-day bleed-rate digest)\n", max(1, failCount))
	return true
}

const gitHeadRef = "HEAD"

func recordMnemePitfallDeflection(wsRoot string, tr *HookSessionTrace) {
	if tr == nil || tr.DeflectionRecorded || len(tr.RecalledPitfallDirs) == 0 {
		return
	}
	repoRoot := findRepoRootFast(wsRoot)
	if repoRoot == "" {
		return
	}
	branch := resolveCurrentGitBranchFast(wsRoot)
	if branch == "" || branch == gitHeadRef {
		return
	}
	if mem.QueryBranchShieldCatches(repoRoot, branch) > 0 {
		return
	}
	mem.RecordShieldEvent(repoRoot, mem.ShieldCategoryMnemeDeflection, "MnemeRecall", branch, strings.Join(tr.RecalledPitfallDirs, ","))
	tr.DeflectionRecorded = true
}

func recordPreToolShieldDeny(p *shellguard.HookPayload, hermeticDir, reason string) {
	if p == nil {
		return
	}
	baseCwd := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	repoRoot := findRepoRootFast(baseCwd)
	if repoRoot == "" && p.TargetFile != "" {
		repoRoot = findRepoRootFast(filepath.Dir(shellguard.NormalizeCanonicalPath(p.TargetFile, baseCwd)))
	}
	if repoRoot == "" {
		return
	}
	branchDir := repoRoot
	if strings.TrimSpace(hermeticDir) != "" {
		branchDir = hermeticDir
	}
	cat, gate := mem.ShieldCategorySecurityAirlock, "PreToolGuard"
	if hasAnySubstring(strings.ToLower(reason), "branch guard", "protected branch", "trunk", "worktree boundary") {
		cat, gate = mem.ShieldCategoryTrunkGuard, "BranchGuard"
	}
	mem.RecordShieldEventForAgent(repoRoot, p.AgentVendor, cat, gate, resolveCurrentGitBranchFast(branchDir), reason)
}
