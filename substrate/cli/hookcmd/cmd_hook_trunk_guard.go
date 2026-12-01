// Package hookcmd implements Tier 1 agent adapters, software physics telemetry,
// release readiness, upgrades, and CLI command dispatch contracts.
package hookcmd

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// evaluateTrunkShellRedirectGuard blocks unquoted shell output redirects ('>' / '>>')
// targeting files on a Nomos-governed protected trunk outside '/worktrees/' and '/.tmp/'.
func evaluateTrunkShellRedirectGuard(cmdLine, baseCwd, hermeticDir string) shellguard.HookDecision {
	if hermeticDir != "" || !strings.Contains(cmdLine, ">") {
		return shellguard.HookDecision{Decision: hookDecisionAllow}
	}
	sanitized := stripNonShellHeredocBodies(cmdLine)
	if !strings.Contains(sanitized, ">") {
		return shellguard.HookDecision{Decision: hookDecisionAllow}
	}
	cwd := shellguard.ResolveInitialEvalDir(baseCwd)
	for _, rawSeg := range capbac.SplitUnquotedShellSegments(sanitized) {
		segs, subs := capbac.ParseShellCommandSegments(rawSeg)
		for _, sub := range subs {
			if dec := evaluateTrunkShellRedirectGuard(sub, cwd, hermeticDir); dec.Decision == hookDecisionDeny {
				return dec
			}
		}
		if len(segs) > 0 {
			if nextCwd, ok := capbac.MatchCdCommand(segs[0], cwd); ok {
				cwd = nextCwd
				continue
			}
		}
		for _, target := range capbac.ExtractUnquotedRedirectTargets(rawSeg) {
			if dec := checkRedirectTargetAgainstTrunk(target, cwd); dec.Decision == hookDecisionDeny {
				return dec
			}
		}
	}
	return shellguard.HookDecision{Decision: hookDecisionAllow}
}

func checkRedirectTargetAgainstTrunk(rawTarget, cwd string) shellguard.HookDecision {
	if isBenignRedirectSink(rawTarget) {
		return shellguard.HookDecision{Decision: hookDecisionAllow}
	}
	resolved := shellguard.NormalizeCanonicalPath(rawTarget, cwd)
	if isPermittedWorktreePath(resolved, cwd) {
		return shellguard.HookDecision{Decision: hookDecisionAllow}
	}
	if repoRoot, cfg, branch, isBranch := ResolveBranchGuardContext(resolved); isBranch {
		return evaluateBranchGuardMutation(rawTarget, resolved, repoRoot, branch, cfg)
	}
	parentDir := filepath.Dir(resolved)
	repoRoot, err := workspace.FindRepoRoot(parentDir)
	if err != nil || repoRoot == "" {
		return shellguard.HookDecision{Decision: hookDecisionAllow}
	}
	if !hasExplicitNomosConfig(resolved, repoRoot) {
		return shellguard.HookDecision{Decision: hookDecisionAllow}
	}
	return shellguard.HookDecision{
		Decision: hookDecisionDeny,
		Reason: fmt.Sprintf(
			"❌ [NOMOS INTERCEPT] Hermetic Worktree Violation (Law 3): Shell redirect targeting protected trunk path '%s' (resolved: '%s') is prohibited. Write temporary output to '.tmp/' or execute inside an isolated '/worktrees/' task directory.",
			rawTarget, resolved,
		),
	}
}

func isBenignRedirectSink(raw string) bool {
	if raw == "" || raw == "-" || strings.HasPrefix(raw, "&") || strings.Contains(raw, "$") {
		return true
	}
	return strings.HasPrefix(raw, "/dev/")
}

// stripNonShellHeredocBodies omits stdin payload lines of heredocs consumed by non-shell
// programs while preserving header redirects and shell-interpreter heredoc bodies.
func stripNonShellHeredocBodies(cmdLine string) string {
	if !strings.Contains(cmdLine, "<<") || !strings.Contains(cmdLine, "\n") {
		return cmdLine
	}
	var b strings.Builder
	activeDelim := ""
	for idx, line := range strings.Split(cmdLine, "\n") {
		if activeDelim != "" {
			if strings.TrimSpace(line) == activeDelim {
				activeDelim = ""
			}
			continue
		}
		if idx > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
		activeDelim = detectNonShellHeredocDelimiter(line)
	}
	return b.String()
}

func detectNonShellHeredocDelimiter(headerLine string) string {
	delim := capbac.FindUnquotedHeredocTag(headerLine)
	if delim == "" || headerInvokesShellInterpreter(headerLine) {
		return ""
	}
	return delim
}

func headerInvokesShellInterpreter(headerLine string) bool {
	for _, clause := range capbac.SplitUnquotedShellSegments(headerLine) {
		exe, rawExe, rawArgs := shellguard.ExtractLeadingExeAndArgs(strings.TrimSpace(clause))
		if rawExe == "" && len(rawArgs) == 0 {
			continue
		}
		switch exe {
		case "sh", "bash", "dash", "zsh", "ksh", "eval":
			return true
		}
	}
	return false
}
