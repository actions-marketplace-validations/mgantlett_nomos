// Package session implements polymorphic Tier 1 transcript discovery, Sentinel
// governance scoring, and RLVR/DPO dataset synthesis.
package session

import (
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
)

// hasUnscopedGitCommitInvocation inspects unquoted shell command segments to detect
// direct 'git commit' executions outside an isolated 'worktrees/' directory.
func hasUnscopedGitCommitInvocation(cmdLine, initialCwd string) bool {
	if strings.TrimSpace(cmdLine) == "" {
		return false
	}
	segments, subs := capbac.ParseShellCommandSegments(cmdLine)
	cwd := filepath.ToSlash(strings.TrimSpace(initialCwd))
	for _, seg := range segments {
		core := stripSentinelLeadingWrappers(seg)
		if len(core) == 0 {
			continue
		}
		exe := filepath.Base(filepath.ToSlash(core[0]))
		if exe == "cd" {
			cwd = resolveSentinelCdTarget(cwd, core[1:])
			continue
		}
		if exe != "git" {
			continue
		}
		subcmd, gitDir := parseGitSubcommandAndDir(core[1:], cwd)
		if subcmd == "commit" && !isWorktreeDirectoryPath(gitDir) {
			return true
		}
	}
	for _, sub := range subs {
		if hasUnscopedGitCommitInvocation(sub, cwd) {
			return true
		}
	}
	return false
}

func isWorktreeDirectoryPath(dir string) bool {
	norm := filepath.ToSlash(strings.TrimSpace(dir))
	return strings.Contains(norm, "worktrees/")
}

func stripSentinelLeadingWrappers(tokens []string) []string {
	idx := 0
	for idx < len(tokens) {
		tok := tokens[idx]
		if isSentinelEnvAssignment(tok) {
			idx++
			continue
		}
		if tok != "timeout" && capbac.IsShellWrapperBinary(tok) {
			idx++
			continue
		}
		break
	}
	return tokens[idx:]
}

func isSentinelEnvAssignment(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := tok[i]
		valid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || (i > 0 && c >= '0' && c <= '9')
		if !valid {
			return false
		}
	}
	return true
}

func resolveSentinelCdTarget(currentCwd string, args []string) string {
	for len(args) > 0 && (args[0] == "-L" || args[0] == "-P" || args[0] == "--") {
		args = args[1:]
	}
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return ""
	}
	target := filepath.ToSlash(strings.TrimSpace(args[0]))
	if strings.HasPrefix(target, "/") || strings.HasPrefix(target, "~/") || currentCwd == "" {
		return target
	}
	return filepath.ToSlash(filepath.Join(currentCwd, target))
}

func parseGitSubcommandAndDir(args []string, currentCwd string) (string, string) {
	effectiveDir := currentCwd
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-C" && i+1 < len(args) {
			effectiveDir = resolveSentinelCdTarget(effectiveDir, []string{args[i+1]})
			i++
			continue
		}
		if strings.HasPrefix(arg, "--work-tree=") {
			effectiveDir = resolveSentinelCdTarget(effectiveDir, []string{strings.TrimPrefix(arg, "--work-tree=")})
			continue
		}
		if (arg == "-c" || arg == "--git-dir" || arg == "--work-tree" || arg == "--namespace") && i+1 < len(args) {
			i++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg, effectiveDir
	}
	return "", effectiveDir
}
