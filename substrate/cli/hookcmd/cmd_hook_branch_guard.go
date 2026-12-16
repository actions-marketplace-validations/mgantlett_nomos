package hookcmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/spf13/cobra"
)

// evaluateTrunkShellRedirectGuard blocks unquoted shell output redirects ('>' / '>>')
// targeting files on a Nomos-governed protected trunk outside '/worktrees/' and '/.tmp/'.
func evaluateTrunkShellRedirectGuard(cmdLine, baseCwd, hermeticDir string) shellguard.HookDecision {
	if hermeticDir != "" {
		return shellguard.AllowDecision()
	}
	var pendingAsk shellguard.HookDecision
	for _, redir := range shellguard.ExtractTrackedShellRedirects(cmdLine, baseCwd) {
		dec := checkRedirectTargetAgainstTrunk(redir.Target, redir.Cwd)
		if dec.Decision == hookDecisionDeny {
			return dec
		}
		if dec.Decision == hookDecisionAsk && pendingAsk.Decision == "" {
			pendingAsk = dec
		}
	}
	if pendingAsk.Decision == hookDecisionAsk {
		return pendingAsk
	}
	return shellguard.AllowDecision()
}

func checkRedirectTargetAgainstTrunk(rawTarget, cwd string) shellguard.HookDecision {
	resolved := shellguard.NormalizeCanonicalPath(rawTarget, cwd)
	if isPermittedWorktreePath(resolved, cwd) {
		return shellguard.AllowDecision()
	}
	if repoRoot, cfg, branch, isBranch := ResolveBranchGuardContext(resolved); isBranch {
		return evaluateBranchGuardMutation(rawTarget, resolved, repoRoot, branch, cfg)
	}
	repoRoot := findRepoRootFast(filepath.Dir(resolved))
	if repoRoot == "" || !hasExplicitNomosConfig(resolved, repoRoot) {
		return shellguard.AllowDecision()
	}
	return shellguard.DenyDecision(fmt.Sprintf(
		"❌ [NOMOS INTERCEPT] Hermetic Worktree Violation (Law 3): Shell redirect targeting protected trunk path '%s' (resolved: '%s') is prohibited. Write temporary output to '.tmp/' or execute inside an isolated '/worktrees/' task directory.",
		rawTarget, resolved,
	))
}

// ResolveBranchGuardContext resolves repo root, config, active branch, and whether isolation_mode is branch.
// @intent nomos_hermetic_worktree_spec.md
func ResolveBranchGuardContext(dirOrPath string) (string, *config.EcosystemConfig, string, bool) {
	start := strings.TrimSpace(dirOrPath)
	if start == "" {
		return "", nil, "", false
	}
	if info, err := os.Stat(start); (err == nil && !info.IsDir()) || os.IsNotExist(err) {
		start = filepath.Dir(start)
	}
	repoRoot := findRepoRootFast(start)
	if repoRoot == "" {
		return "", nil, "", false
	}
	slashRoot := filepath.ToSlash(filepath.Clean(repoRoot))
	if _, cfgErr := os.Stat(filepath.Join(repoRoot, constants.FileNomosYAML)); cfgErr != nil {
		return slashRoot, nil, "", false
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || cfg == nil || cfg.Governance.Boundary.EffectiveIsolationMode() != config.IsolationModeBranch {
		return slashRoot, cfg, "", false
	}
	return slashRoot, cfg, resolveCurrentGitBranchFast(repoRoot), true
}

func findRepoRootFast(start string) string {
	cur := filepath.Clean(start)
	if cur == "" || cur == "." {
		cwd, err := os.Getwd()
		if err != nil {
			return ""
		}
		cur = cwd
	}
	for {
		if _, err := os.Stat(filepath.Join(cur, constants.DirGit)); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func resolveGitDirFast(repoRoot string) string {
	dotGit := filepath.Join(repoRoot, constants.DirGit)
	info, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		return dotGit
	}
	raw, rErr := os.ReadFile(dotGit)
	if rErr != nil {
		return ""
	}
	after, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
	if !ok {
		return ""
	}
	gitDir := strings.TrimSpace(after)
	if gitDir == "" {
		return ""
	}
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(repoRoot, gitDir)
	}
	return filepath.Clean(gitDir)
}

func resolveCurrentGitBranchFast(repoRoot string) string {
	if gitDir := resolveGitDirFast(repoRoot); gitDir != "" {
		if headRaw, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err == nil {
			line := strings.TrimSpace(string(headRaw))
			if ref, ok := strings.CutPrefix(line, "ref: "); ok {
				if br, brOK := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/"); brOK {
					return br
				}
				return "HEAD"
			}
			if line != "" {
				return "HEAD"
			}
		}
	}
	out, err := workspace.SafeGitCommand(repoRoot, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// IsProtectedTrunkForConfig reports whether branch is protected in Branch Guard mode.
// @intent nomos_hermetic_worktree_spec.md
func IsProtectedTrunkForConfig(branch string, cfg *config.EcosystemConfig) bool {
	trimmed := strings.TrimSpace(branch)
	if trimmed == "" || trimmed == "HEAD" || workspace.IsProtectedBranch(trimmed) {
		return true
	}
	return cfg != nil && strings.TrimSpace(cfg.DefaultBranch) != "" && strings.EqualFold(trimmed, strings.TrimSpace(cfg.DefaultBranch))
}

// SanitizeBranchSlug converts a git branch name into a deterministic uppercase trace/trap slug.
// @intent task_lifecycle_cli_spec.md
func SanitizeBranchSlug(branch string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToUpper(strings.TrimSpace(branch)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// BranchTraceKey returns the canonical synthetic trace key for a feature branch in Branch Guard mode.
// @intent nomos_hermetic_worktree_spec.md
func BranchTraceKey(repoRoot, branch string) string {
	return filepath.ToSlash(filepath.Clean(repoRoot)) + "#branch:" + SanitizeBranchSlug(branch)
}

// ClearBranchSessionTrace deletes transient hook session trace state for repoRoot and branch.
// @intent task_lifecycle_cli_spec.md
func ClearBranchSessionTrace(repoRoot, branch string) {
	if strings.TrimSpace(repoRoot) != "" && strings.TrimSpace(branch) != "" {
		ClearHookSessionTrace(BranchTraceKey(repoRoot, branch))
	}
}

func isProtectedGovernanceTarget(resolved, repoRoot string) bool {
	canonRoot := filepath.ToSlash(filepath.Clean(repoRoot))
	rel, ok := strings.CutPrefix(filepath.ToSlash(filepath.Clean(resolved)), canonRoot+"/")
	if !ok {
		return false
	}
	switch rel {
	case constants.FileNomosYAML, constants.FileNomosBaselineJSON, ".git/info/exclude":
		return true
	}
	return shellguard.IsDotGitInternalPath(rel, "")
}

func evaluateBranchGuardMutation(rawTarget, resolved, repoRoot, branch string, cfg *config.EcosystemConfig) shellguard.HookDecision {
	if isProtectedGovernanceTarget(resolved, repoRoot) {
		return shellguard.DenyDecision(fmt.Sprintf("Governance Tamper Guard: Direct agent mutation of '%s' (resolved: '%s') is prohibited in Branch Guard mode.", rawTarget, resolved))
	}
	if !strings.HasPrefix(resolved, repoRoot+"/") {
		return shellguard.AllowDecision()
	}
	if !IsProtectedTrunkForConfig(branch, cfg) {
		return evaluateBranchGuardControlPlaneLock(rawTarget, strings.TrimPrefix(resolved, repoRoot+"/"), branch, cfg)
	}
	label := shellguard.FirstNonEmpty(branch, "main")
	if cfg != nil && cfg.Governance.Boundary.ShadowMode {
		mem.RecordShieldEvent(repoRoot, mem.ShieldCategoryTrunkGuard, "ShadowBranchGuard", label,
			fmt.Sprintf("shadow: unblocked direct trunk edit on %s (%s)", label, filepath.Base(resolved)))
		return shellguard.AllowDecision()
	}
	return shellguard.DenyDecision(fmt.Sprintf(
		"Branch Guard: Direct mutation of '%s' on protected branch '%s' is prohibited. Create or switch to a feature branch via 'git switch -c feat/<slug>' (or 'fix/<slug>'), then edit files normally.",
		rawTarget, label,
	))
}

func evaluateBranchGuardControlPlaneLock(
	rawTarget, relSlash, branch string,
	cfg *config.EcosystemConfig,
) shellguard.HookDecision {
	if !agentingress.IsAgentControlPlaneRelPath(relSlash) {
		return shellguard.AllowDecision()
	}
	strictMode := cfg != nil && cfg.Governance.QualityGates.StrictMode
	mode := config.ControlPlaneLockAsk
	if cfg != nil {
		mode = cfg.Governance.Boundary.EffectiveControlPlaneLock(strictMode)
	}
	switch mode {
	case config.ControlPlaneLockOff:
		return shellguard.AllowDecision()
	case config.ControlPlaneLockDeny:
		return shellguard.DenyDecision(fmt.Sprintf(
			"❌ [NOMOS INTERCEPT] Control-Plane Self-Escalation Lock (ASC-LOCK-01, Law 7): Agent mutation of '%s' is prohibited under control_plane_lock=deny or strict_mode=true.",
			rawTarget,
		))
	default:
		return shellguard.AskDecision(fmt.Sprintf(
			"Operator Approval Required (ASC-LOCK-01, Law 7): Agent wants to modify control-plane manifest '%s' on branch '%s'.",
			relSlash, branch,
		))
	}
}

func resolveBranchGuardScopeFromPayload(p *shellguard.HookPayload, hermeticDir string) (string, string, string) {
	if p == nil || hermeticDir != "" {
		return "", "", ""
	}
	baseCwd := shellguard.ResolveWorkspaceDir(p, "")
	candidates := append([]string{p.TargetFile, p.Cwd, baseCwd}, p.WorkspacePaths...)
	seen := make(map[string]bool, len(candidates))
	for _, raw := range candidates {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		norm := shellguard.NormalizeCanonicalPath(raw, baseCwd)
		if seen[norm] {
			continue
		}
		seen[norm] = true
		if repoRoot, cfg, branch, isBranch := ResolveBranchGuardContext(norm); isBranch && !IsProtectedTrunkForConfig(branch, cfg) {
			return BranchTraceKey(repoRoot, branch), repoRoot, branch
		}
	}
	return "", "", ""
}

func newHookPostCommitCmd() *cobra.Command {
	var targetDir string
	cmd := &cobra.Command{
		Use:     "post-commit",
		Short:   "Distill verified Branch Guard trap-to-fix lessons into Mneme after git commit",
		Long:    tui.HelpHookPostCommitLong,
		Example: tui.HelpHookPostCommitExample,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir := strings.TrimSpace(targetDir)
			if dir == "" {
				cwd, err := os.Getwd()
				if err != nil {
					return nil
				}
				dir = cwd
			}
			RunPostCommitDistillationWithWriter(dir, cmd.OutOrStdout())
			return nil
		},
	}
	cmd.Flags().StringVarP(&targetDir, "dir", "d", "", "Target repository directory (defaults to current working directory)")
	return cmd
}

// RunPostCommitDistillation distills resolved BRANCH-* traps and commit patterns in Branch Guard mode.
// @intent task_lifecycle_cli_spec.md
func RunPostCommitDistillation(targetDir string) {
	RunPostCommitDistillationWithWriter(targetDir, os.Stdout)
}

// RunPostCommitDistillationWithWriter distills lessons, records a verified commit shield event, and prints a 1-line receipt on milestone commits.
// @intent task_lifecycle_cli_spec.md
func RunPostCommitDistillationWithWriter(targetDir string, out io.Writer) {
	repoRoot, cfg, branch, isBranch := ResolveBranchGuardContext(targetDir)
	if !isBranch || IsProtectedTrunkForConfig(branch, cfg) {
		return
	}
	commitMsgOut, mErr := workspace.SafeGitCommand(repoRoot, "log", "-1", "--format=%B").Output()
	if mErr != nil {
		return
	}
	commitMsg := strings.TrimSpace(string(commitMsgOut))
	shortSHA, touched := readHeadCommitMetadata(repoRoot)
	branchCatches := mem.QueryBranchShieldCatches(repoRoot, branch)
	isFirstCommit := true
	if summaryBefore, sErr := mem.QueryShieldSummary(repoRoot); sErr == nil && summaryBefore != nil {
		isFirstCommit = summaryBefore.VerifiedCommits == 0
	}
	distilledPitfalls := 0
	if count, dErr := mem.DistillTaskLearnings(repoRoot, "BRANCH-"+SanitizeBranchSlug(branch), commitMsg, touched); dErr == nil {
		distilledPitfalls = count
	}
	if shortSHA != "" {
		if _, err := mem.DistillVerifiedPattern(repoRoot, "COMMIT-"+shortSHA, commitMsg, touched); err != nil {
			// non-blocking post-commit Mneme capture
		}
	}
	if cfg != nil && cfg.Governance.Boundary.ShadowMode && branchCatches > 0 {
		ClearBranchSessionTrace(repoRoot, branch)
		return
	}
	mem.RecordShieldEvent(repoRoot, mem.ShieldCategoryVerifiedCommit, "post-commit", branch, commitMsg)
	ClearBranchSessionTrace(repoRoot, branch)
	emitPostCommitShieldReceipt(out, branch, branchCatches, distilledPitfalls, isFirstCommit)
}

func readHeadCommitMetadata(repoRoot string) (string, []string) {
	var shortSHA string
	if shortOut, sErr := workspace.SafeGitCommand(repoRoot, "log", "-1", "--format=%h").Output(); sErr == nil {
		shortSHA = strings.ToUpper(strings.TrimSpace(string(shortOut)))
	}
	var touched []string
	if filesOut, fErr := workspace.SafeGitCommand(repoRoot, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD").Output(); fErr == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(filesOut)), "\n") {
			if clean := strings.TrimSpace(line); clean != "" {
				touched = append(touched, clean)
			}
		}
	}
	return shortSHA, touched
}

func emitPostCommitShieldReceipt(out io.Writer, branch string, branchCatches, distilledPitfalls int, isFirstCommit bool) {
	if out == nil || (branchCatches == 0 && distilledPitfalls == 0 && !isFirstCommit) {
		return
	}
	if branchCatches == 0 && distilledPitfalls == 0 && isFirstCommit {
		if _, err := fmt.Fprintf(out, "🛡️  Nomos: first verified commit on %s · run 'nomos status' anytime to view your Shield Scorecard\n", branch); err != nil {
			return
		}
		return
	}
	var parts []string
	if branchCatches > 0 {
		parts = append(parts, fmt.Sprintf("%d shortcut(s) caught before commit", branchCatches))
	}
	if distilledPitfalls > 0 {
		parts = append(parts, fmt.Sprintf("%d lesson(s) saved to memory", distilledPitfalls))
	}
	if _, err := fmt.Fprintf(out, "🛡️  Nomos: verified commit on %s · %s (run 'nomos status' for Shield Scorecard)\n", branch, strings.Join(parts, " · ")); err != nil {
		return
	}
}
