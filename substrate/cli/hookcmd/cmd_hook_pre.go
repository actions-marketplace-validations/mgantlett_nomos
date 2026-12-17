// @intent task_lifecycle_cli_spec.md
// @intent nomos_hermetic_worktree_spec.md
package hookcmd

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
)

var (
	systemRootPrefixes     = []string{"/etc", "/usr", "/bin", "/sbin", "/var", "/proc", "/sys", "/dev", "/boot"}
	worktreeTaskKeyTokenRe = regexp.MustCompile(`(?i)(?:^|-)((?:SUB|INT)-\d+)(?:$|-)`)
)

// EvaluatePreToolHook enforces Law 3 boundary isolation, Law 7 command safety,
// and Law 1 identical-failure loop circuit-breaking on PreToolUse events.
func EvaluatePreToolHook(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	return EvaluatePreToolHookWithProfile(p, hermeticDir, resolveHookAdvisoryProfile(0, 0, 0, ""))
}

// EvaluatePreToolHookWithProfile evaluates hard PreToolUse safety invariants alongside
// three-tier ask_first_paths approval checks and the bounded loop circuit-breaker.
func EvaluatePreToolHookWithProfile(p *shellguard.HookPayload, hermeticDir string, profile HookAdvisoryProfile) shellguard.HookDecision {
	if p == nil {
		return shellguard.AllowDecision()
	}
	cmdCwd := shellguard.FirstNonEmpty(p.Cwd, shellguard.ResolveWorkspaceDir(p, hermeticDir))
	wsRoot := resolveCanonicalHookWorkspace(p, hermeticDir)
	checks := []func() shellguard.HookDecision{
		func() shellguard.HookDecision {
			if p.CommandLine == "" {
				return shellguard.AllowDecision()
			}
			return evaluateCommandGuard(p.CommandLine, cmdCwd, hermeticDir)
		},
		func() shellguard.HookDecision {
			if p.CommandLine == "" || hermeticDir != "" {
				return shellguard.AllowDecision()
			}
			return evaluateShellWriteFenceGuard(p.CommandLine, cmdCwd)
		},
		func() shellguard.HookDecision { return shellguard.EvaluateOutboundEgressGuard(p, wsRoot) },
		func() shellguard.HookDecision { return shellguard.EvaluateCredentialReadGuard(p, wsRoot) },
		func() shellguard.HookDecision { return evaluateMCPPreToolGuard(p, hermeticDir) },
		func() shellguard.HookDecision { return evaluateTargetFilePreToolGuard(p, hermeticDir) },
		func() shellguard.HookDecision { return evaluateCapabilityFlowGuard(p, hermeticDir) },
		func() shellguard.HookDecision { return evaluatePeerClaimPreToolGuard(p, hermeticDir) },
		func() shellguard.HookDecision {
			return EvaluateLoopCircuitBreakerWithStrikes(p, hermeticDir, profile.LoopStrikes)
		},
	}
	return runPreToolCheckChain(checks)
}

func foldHookDecisions(n int, evalAt func(int) shellguard.HookDecision) shellguard.HookDecision {
	var pendingAsk shellguard.HookDecision
	for i := 0; i < n; i++ {
		dec := evalAt(i)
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

func runPreToolCheckChain(checks []func() shellguard.HookDecision) shellguard.HookDecision {
	return foldHookDecisions(len(checks), func(i int) shellguard.HookDecision {
		return checks[i]()
	})
}

func evaluateShellWriteFenceGuard(cmdLine, baseCwd string) shellguard.HookDecision {
	targets := shellguard.ExtractShellMutationTargets(cmdLine)
	return foldHookDecisions(len(targets), func(i int) shellguard.HookDecision {
		rawTarget := targets[i]
		resolved := shellguard.NormalizeCanonicalPath(rawTarget, baseCwd)
		if isPermittedWorktreePath(resolved, baseCwd) {
			return evaluateWorktreeTaskWriteFence(resolved)
		}
		if repoRoot, cfg, branch, isBranch := ResolveBranchGuardContext(resolved); isBranch {
			return evaluateBranchGuardMutation(rawTarget, resolved, repoRoot, branch, cfg)
		}
		if repoRoot := findRepoRootFast(filepath.Dir(resolved)); repoRoot != "" && hasExplicitNomosConfig(resolved, repoRoot) {
			return evaluateTrunkShellControlPlaneLock(rawTarget, resolved, repoRoot)
		}
		return shellguard.AllowDecision()
	})
}

func evaluateTrunkShellControlPlaneLock(rawTarget, resolved, repoRoot string) shellguard.HookDecision {
	canonRoot := filepath.ToSlash(filepath.Clean(repoRoot))
	rel, ok := strings.CutPrefix(resolved, canonRoot+"/")
	if !ok {
		return shellguard.AllowDecision()
	}
	if isProtectedGovernanceTarget(resolved, repoRoot) || agentingress.IsAgentControlPlaneRelPath(rel) {
		return shellguard.DenyDecision(fmt.Sprintf(
			"Control-Plane Self-Escalation Lock (ASC-LOCK-01, Law 3 & Law 7): Shell mutation targeting protected trunk path '%s' is prohibited outside an approved INT-* worktree.",
			rawTarget,
		))
	}
	return shellguard.AllowDecision()
}

func evaluateTargetFilePreToolGuard(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	targets := p.TargetFiles
	if len(targets) == 0 && p.TargetFile != "" {
		targets = []string{p.TargetFile}
	}
	return foldHookDecisions(len(targets), func(i int) shellguard.HookDecision {
		cp := *p
		cp.TargetFile = targets[i]
		if cp.CommandLine == "" && hasUnexpandedShellPathToken(cp.TargetFile) {
			return shellguard.DenyDecision(fmt.Sprintf("Hermetic Path Violation (Law 3): Unexpanded shell variable or tilde in target path '%s'. Native file tools do not expand shell syntax; pass a concrete relative or resolved path.", cp.TargetFile))
		}
		return evaluateSinglePreToolTarget(&cp, hermeticDir)
	})
}

func evaluateSinglePreToolTarget(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	if !shellguard.IsReadOnlyTool(p.ToolName) {
		return evaluateFileMutationGuard(p, hermeticDir)
	}
	return evaluateReadToolBoundaryAndBinary(p, hermeticDir)
}

func evaluateMCPPreToolGuard(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	mcpInv, ok := capbac.ParseMCPInvocation(p.ToolName, p.TargetFile, p.ArgsDigest)
	if !ok {
		return shellguard.AllowDecision()
	}
	wsRoot := resolveCanonicalHookWorkspace(p, hermeticDir)
	var policy capbac.MCPBoundaryPolicy
	if cfg, err := config.LoadConfig(wsRoot); err == nil && cfg != nil {
		policy = capbac.MCPBoundaryPolicy{
			AllowedServers: cfg.Governance.Boundary.AllowedMCPServers,
			BlockedServers: cfg.Governance.Boundary.BlockedMCPServers,
		}
	}
	if dec := capbac.EvaluateMCPBoundary(wsRoot, mcpInv, policy); !dec.Allowed {
		return shellguard.DenyDecision(dec.Reason)
	}
	return shellguard.AllowDecision()
}

func evaluateCapabilityFlowGuard(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	wsRoot := resolveCanonicalHookWorkspace(p, hermeticDir)
	flowDec := capbac.EvaluateWorkspaceToolFlow(wsRoot, capbac.ToolFlowInvocation{
		ToolName: p.ToolName, TargetFile: p.TargetFile, CommandLine: p.CommandLine, ArgsDigest: p.ArgsDigest,
	})
	if !flowDec.Allowed {
		return shellguard.DenyDecision(flowDec.Reason)
	}
	return shellguard.AllowDecision()
}

func resolveCanonicalHookWorkspace(p *shellguard.HookPayload, hermeticDir string) string {
	if hermeticDir != "" {
		return filepath.Clean(hermeticDir)
	}
	base := shellguard.ResolveWorkspaceDir(p, "")
	if pr := findRepoRootFast(base); pr != "" {
		return filepath.Clean(pr)
	}
	return filepath.Clean(base)
}

func hasUnexpandedShellPathToken(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return strings.HasPrefix(trimmed, "~") || strings.Contains(trimmed, "$")
}

func evaluateFileMutationGuard(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	if hasUnexpandedShellPathToken(p.TargetFile) {
		return shellguard.DenyDecision(fmt.Sprintf("Hermetic Path Violation (Law 3): Unexpanded shell variable or tilde in target path '%s'. Pass a canonical resolved path.", p.TargetFile))
	}
	baseCwd := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	if shellguard.IsDotGitInternalPath(p.TargetFile, baseCwd) {
		return shellguard.DenyDecision(fmt.Sprintf("❌ [NOMOS INTERCEPT] Git Metadata Tamper Guard (Law 3 & Law 7): Direct file mutation targeting '.git' metadata ('%s') is strictly prohibited.", p.TargetFile))
	}
	resolved := shellguard.NormalizeCanonicalPath(p.TargetFile, baseCwd)
	if isSystemRootPath(resolved) {
		return shellguard.DenyDecision(fmt.Sprintf("Hermetic Boundary Violation (Law 3): System path mutation '%s' is strictly prohibited.", resolved))
	}
	if hermeticDir != "" {
		return evaluateHermeticDirBoundary(p.TargetFile, resolved, hermeticDir)
	}
	return evaluateWorktreeBoundary(p.TargetFile, resolved, baseCwd, p.ToolName)
}

func evaluateHermeticDirBoundary(rawTarget, resolved, hermeticDir string) shellguard.HookDecision {
	canonRoot := shellguard.NormalizeCanonicalPath(hermeticDir, "/")
	if resolved == canonRoot || strings.HasPrefix(resolved, canonRoot+"/") {
		return shellguard.AllowDecision()
	}
	return shellguard.DenyDecision(fmt.Sprintf("Hermetic Container Violation (Law 3): Target '%s' (resolved: '%s') escapes hermetic root '%s'.", rawTarget, resolved, canonRoot))
}

func evaluateWorktreeBoundary(rawTarget, resolved, baseCwd, toolName string) shellguard.HookDecision {
	if isPermittedWorktreePath(resolved, baseCwd) {
		return evaluateWorktreeTaskWriteFence(resolved)
	}
	if repoRoot, cfg, branch, isBranch := ResolveBranchGuardContext(resolved); isBranch {
		return evaluateBranchGuardMutation(rawTarget, resolved, repoRoot, branch, cfg)
	}
	if repoRoot, cfg, branch, isBranch := ResolveBranchGuardContext(baseCwd); isBranch && strings.HasPrefix(resolved, repoRoot+"/") {
		return evaluateBranchGuardMutation(rawTarget, resolved, repoRoot, branch, cfg)
	}
	toolName = shellguard.FirstNonEmpty(toolName, "file_mutation")
	choreHint := `nomos task chore "<title>"`
	if strings.Contains(resolved, "/intent/") || strings.HasSuffix(resolved, "/nomos.yaml") {
		choreHint = `nomos task chore "<title>" --plane intent`
	}
	return shellguard.DenyDecision(fmt.Sprintf(
		"Hermetic Worktree Violation (Law 3): Direct trunk mutation of '%s' (resolved: '%s') via '%s' is prohibited. Provision an isolated EDIT worktree in 1 turn via '%s' (or 'nomos task start <KEY> --edit'), then edit strictly inside '/worktrees/'.",
		rawTarget, resolved, toolName, choreHint,
	))
}

func evaluateWorktreeTaskWriteFence(resolved string) shellguard.HookDecision {
	wtRoot := extractEnclosingWorktreeRoot(resolved)
	if wtRoot == "" {
		return shellguard.AllowDecision()
	}
	relPath := strings.TrimPrefix(strings.TrimPrefix(resolved, wtRoot), "/")
	taskKey := ExtractTaskKeyFromDirName(filepath.Base(filepath.Clean(wtRoot)))
	if relPath == "" || strings.HasPrefix(relPath, ".tmp/") || taskKey == "" {
		return shellguard.AllowDecision()
	}
	var immutablePaths, askFirstPaths []string
	if cfg, err := config.LoadConfig(wtRoot); err == nil && cfg != nil {
		immutablePaths = cfg.Governance.QualityGates.ImmutableTestPaths
		askFirstPaths = cfg.Governance.QualityGates.AskFirstPaths
	}
	verdict := task.EvaluateTaskWritePolicy(wtRoot, taskKey, relPath, loadTaskRecordForHook(taskKey), immutablePaths, askFirstPaths)
	switch verdict.Decision {
	case task.WriteDecisionDeny:
		return shellguard.DenyDecision(verdict.Reason)
	case task.WriteDecisionAsk:
		return shellguard.AskDecision(verdict.Reason)
	default:
		return shellguard.AllowDecision()
	}
}

func loadTaskRecordForHook(taskKey string) *task.TaskRecord {
	store, err := task.NewDefaultSQLiteTaskStore()
	if err != nil || store == nil {
		return nil
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			// best-effort read-only close
		}
	}()
	rec, gErr := store.GetTask(taskKey)
	if gErr != nil {
		return nil
	}
	return rec
}

func isPermittedWorktreePath(resolved, baseCwd string) bool {
	if strings.Contains(resolved, "/worktrees/") || strings.Contains(resolved, "/.tmp/") {
		return true
	}
	if !strings.Contains(resolved, "/brain/") || isInsideWorkspaceRoot(resolved, baseCwd) {
		return false
	}
	segs := strings.Split(resolved, "/")
	for i := 1; i < len(segs)-1; i++ {
		if segs[i] == "brain" {
			p := segs[i-1]
			if p == "antigravity" || p == "antigravity-ide" || p == "antigravity-cli" || (len(p) > 1 && strings.HasPrefix(p, ".")) {
				return true
			}
		}
	}
	return false
}

func isInsideWorkspaceRoot(resolved, baseCwd string) bool {
	if baseCwd == "" {
		return false
	}
	canonBase := shellguard.NormalizeCanonicalPath(baseCwd, "/")
	if pr, err := workspace.FindRepoRoot(canonBase); err == nil && pr != "" {
		canonBase = filepath.ToSlash(filepath.Clean(pr))
	}
	return resolved == canonBase || strings.HasPrefix(resolved, canonBase+"/")
}

func isSystemRootPath(resolved string) bool {
	for _, exempt := range []string{"/var/folders/", "/private/var/folders/", "/var/tmp/", "/private/var/tmp/"} {
		if strings.HasPrefix(resolved, exempt) {
			return false
		}
	}
	for _, sys := range systemRootPrefixes {
		if resolved == sys || strings.HasPrefix(resolved, sys+"/") {
			return true
		}
	}
	return resolved == "/"
}

// ExtractTaskKeyFromDirName extracts a canonical INT-N or SUB-N task key from a directory basename.
// @intent task_lifecycle_cli_spec.md
func ExtractTaskKeyFromDirName(base string) string {
	matches := worktreeTaskKeyTokenRe.FindAllStringSubmatch(strings.TrimSpace(base), -1)
	if len(matches) == 0 {
		return ""
	}
	cand := strings.ToUpper(matches[len(matches)-1][1])
	if err := task.ValidateTaskKey(cand); err != nil {
		return ""
	}
	return cand
}
