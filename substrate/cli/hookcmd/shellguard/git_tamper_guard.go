// @intent nomos_hermetic_worktree_spec.md
package shellguard

import (
	"fmt"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
)

const (
	dotGitSegmentName      = ".git"
	gitTamperInterceptHead = "❌ [NOMOS INTERCEPT] Git Metadata & Hook Tamper Guard (Law 3 & Law 7): "
)

var (
	// gitBlockedInlineEnvVars lists GIT_* env overrides forbidden in agent shell commands.
	gitBlockedInlineEnvVars = map[string]bool{
		"GIT_CONFIG_COUNT":      true,
		"GIT_CONFIG_PARAMETERS": true,
		"GIT_CONFIG_GLOBAL":     true,
		"GIT_CONFIG_SYSTEM":     true,
		"GIT_DIR":               true,
		"GIT_WORK_TREE":         true,
		"GIT_COMMON_DIR":        true,
		"GIT_INDEX_FILE":        true,
		"GIT_EXEC_PATH":         true,
		"GIT_EXTERNAL_DIFF":     true,
		"GIT_TEMPLATE_DIR":      true,
		"GIT_SSH_COMMAND":       true,
		"GIT_SSH":               true,
		"GIT_ASKPASS":           true,
	}

	// gitBlockedExecConfigKeys lists exact lowercased git config keys that execute commands or bypass hooks.
	gitBlockedExecConfigKeys = map[string]bool{
		"core.hookspath":     true,
		"core.fsmonitor":     true,
		"core.sshcommand":    true,
		"core.gitproxy":      true,
		"core.askpass":       true,
		"core.editor":        true,
		"core.pager":         true,
		"diff.external":      true,
		"protocol.ext.allow": true,
	}

	// gitBlockedExecConfigPrefixes lists lowercased git config key prefixes controlling drivers, aliases, or includes.
	gitBlockedExecConfigPrefixes = []string{
		"filter.", "diff.", "alias.", "include.", "includeif.", "credential.",
	}

	// gitConfigReadOnlyFlags lists git config query flags that do not mutate repository config.
	gitConfigReadOnlyFlags = map[string]bool{
		"--get": true, "--get-all": true, "--get-regexp": true,
		"--list": true, "-l": true, "-h": true, "--help": true,
	}

	// gitExtraMutatingBins lists file-mutating shell binaries inspected alongside ExtractShellMutationTargets.
	gitExtraMutatingBins = map[string]bool{
		"chmod": true, "ln": true, "unlink": true,
	}
)

// IsDotGitInternalPath reports whether rawPath or its canonical form targets a .git directory or file segment.
func IsDotGitInternalPath(rawPath, baseCwd string) bool {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return false
	}
	if hasDotGitPathSegment(trimmed) {
		return true
	}
	if baseCwd != "" {
		return hasDotGitPathSegment(NormalizeCanonicalPath(trimmed, baseCwd))
	}
	return false
}

// hasDotGitPathSegment reports whether any slash-delimited segment equals .git case-insensitively.
func hasDotGitPathSegment(pathStr string) bool {
	norm := strings.ReplaceAll(strings.TrimSpace(pathStr), `\`, `/`)
	for _, seg := range strings.Split(norm, "/") {
		if strings.EqualFold(seg, dotGitSegmentName) {
			return true
		}
	}
	return false
}

// EvaluateGitTamperCommandGuard blocks shell mutations targeting .git/**, git -c/config execution overrides, and GIT_* env spoofing.
func EvaluateGitTamperCommandGuard(cmdLine, baseCwd string) HookDecision {
	cleaned := StripSafeFileWriteHeredocBodies(cmdLine)
	if strings.TrimSpace(cleaned) == "" {
		return AllowDecision()
	}
	if dec := evaluateDotGitShellMutationGuard(cleaned, baseCwd); dec.Decision == DecisionDeny {
		return dec
	}
	if dec := evaluateInlineGitEnvOverrideGuard(cleaned); dec.Decision == DecisionDeny {
		return dec
	}
	return evaluateGitInvocationTamperGuard(cleaned, baseCwd)
}

// evaluateDotGitShellMutationGuard blocks redirects and file-mutating shell invocations targeting .git paths.
func evaluateDotGitShellMutationGuard(cleaned, baseCwd string) HookDecision {
	for _, redir := range ExtractTrackedShellRedirects(cleaned, baseCwd) {
		if IsDotGitInternalPath(redir.Target, redir.Cwd) {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Shell redirection targeting '%s' is prohibited.", redir.Target))
		}
	}
	for _, target := range ExtractShellMutationTargets(cleaned) {
		if IsDotGitInternalPath(target, baseCwd) {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Shell mutation targeting '%s' is prohibited.", target))
		}
	}
	for _, inv := range ExtractAllContainerCommandInvocations(cleaned) {
		if !gitExtraMutatingBins[inv.Exe] {
			continue
		}
		for _, arg := range inv.Args {
			if !strings.HasPrefix(arg, "-") && IsDotGitInternalPath(arg, baseCwd) {
				return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("'%s' targeting '%s' is prohibited.", inv.Exe, arg))
			}
		}
	}
	return AllowDecision()
}

// evaluateInlineGitEnvOverrideGuard blocks dangerous leading GIT_* environment overrides on shell segments.
func evaluateInlineGitEnvOverrideGuard(cleaned string) HookDecision {
	for _, seg := range capbac.SplitUnquotedShellSegments(cleaned) {
		for _, tok := range TokenizeQuotedShellWords(seg) {
			if tok == "env" || strings.HasPrefix(tok, "-") {
				continue
			}
			eq := strings.IndexByte(tok, '=')
			if eq <= 0 || strings.Contains(tok[:eq], "/") {
				break
			}
			name := strings.ToUpper(tok[:eq])
			if isBlockedInlineGitEnvVar(name) {
				return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Inline '%s' override is prohibited.", name))
			}
		}
	}
	return AllowDecision()
}

// isBlockedInlineGitEnvVar reports whether envName can override git config, hooks, or repository pointers.
func isBlockedInlineGitEnvVar(envName string) bool {
	return gitBlockedInlineEnvVars[envName] ||
		strings.HasPrefix(envName, "GIT_CONFIG_KEY_") ||
		strings.HasPrefix(envName, "GIT_CONFIG_VALUE_")
}

// evaluateGitInvocationTamperGuard inspects git CLI global flags and git config mutations.
func evaluateGitInvocationTamperGuard(cleaned, baseCwd string) HookDecision {
	for _, inv := range ExtractAllContainerCommandInvocations(cleaned) {
		if inv.Exe != "git" {
			continue
		}
		if dec := inspectGitInvocationArgs(inv.Args, baseCwd); dec.Decision == DecisionDeny {
			return dec
		}
	}
	return AllowDecision()
}

// inspectGitInvocationArgs evaluates global git flags and delegates git config mutations.
func inspectGitInvocationArgs(args []string, baseCwd string) HookDecision {
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if dec := inspectDangerousGitGlobalFlag(tok, args, &i); dec.Decision == DecisionDeny {
			return dec
		}
		if strings.HasPrefix(tok, "-") {
			continue
		}
		switch tok {
		case "config":
			return inspectGitConfigSubcommand(args[i+1:], baseCwd)
		case "update-ref":
			return DenyDecision(gitTamperInterceptHead + "'git update-ref' is prohibited; use canonical branch/worktree commands or 'nomos task sync'.")
		case "commit-tree":
			return DenyDecision(gitTamperInterceptHead + "'git commit-tree' object forging is prohibited; commit through verified git workflows.")
		case "symbolic-ref":
			return inspectGitSymbolicRefSubcommand(args[i+1:])
		case "replace":
			return inspectGitReplaceSubcommand(args[i+1:])
		case "branch", "checkout", "switch", "fetch", "push", "tag":
			return inspectGitProtectedRefSubcommand(tok, args[i+1:])
		}
		return AllowDecision()
	}
	return AllowDecision()
}

// inspectGitSymbolicRefSubcommand allows read-only queries (e.g. git symbolic-ref --short HEAD)
// while denying ref deletion or mutation targeting refs/branches.
func inspectGitSymbolicRefSubcommand(args []string) HookDecision {
	var pos int
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "-d" || tok == "--delete" {
			return DenyDecision(gitTamperInterceptHead + "'git symbolic-ref --delete' is prohibited.")
		}
		if tok == "-m" {
			i++
			continue
		}
		if strings.HasPrefix(tok, "-") {
			continue
		}
		pos++
	}
	if pos >= 2 {
		return DenyDecision(gitTamperInterceptHead + "Mutating 'git symbolic-ref' is prohibited; use canonical branch/worktree commands.")
	}
	return AllowDecision()
}

// inspectGitReplaceSubcommand allows read-only listing while blocking git replace object forgery.
func inspectGitReplaceSubcommand(args []string) HookDecision {
	if len(args) == 0 {
		return AllowDecision()
	}
	for _, tok := range args {
		if tok == "-l" || tok == "--list" || tok == "-h" || tok == "--help" {
			return AllowDecision()
		}
	}
	return DenyDecision(gitTamperInterceptHead + "Mutating 'git replace' object forging is prohibited.")
}

// inspectDangerousGitGlobalFlag rejects --exec-path, --config-env, --git-dir, and execution-key -c flags.
func inspectDangerousGitGlobalFlag(tok string, args []string, idx *int) HookDecision {
	switch {
	case tok == "--exec-path" || strings.HasPrefix(tok, "--exec-path="),
		tok == "--config-env" || strings.HasPrefix(tok, "--config-env="),
		tok == "--git-dir" || strings.HasPrefix(tok, "--git-dir="):
		return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Git flag '%s' is prohibited.", tok))
	case tok == "-C" || tok == "--work-tree" || tok == "--namespace":
		if *idx+1 < len(args) {
			*idx++
		}
		return AllowDecision()
	case tok == "-c":
		if *idx+1 < len(args) {
			*idx++
			return inspectGitConfigKeyValue(args[*idx])
		}
		return AllowDecision()
	case strings.HasPrefix(tok, "-c") && len(tok) > 2:
		return inspectGitConfigKeyValue(tok[2:])
	default:
		return AllowDecision()
	}
}

// inspectGitConfigKeyValue denies -c key=value assignments targeting execution or hook keys.
func inspectGitConfigKeyValue(kv string) HookDecision {
	key, _, _ := strings.Cut(kv, "=")
	if isBlockedGitExecConfigKey(key) {
		return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Git '-c %s' execution or hook override is prohibited.", strings.TrimSpace(key)))
	}
	return AllowDecision()
}

// inspectGitConfigSubcommand allows read-only queries and benign identity writes while denying execution-key writes.
func inspectGitConfigSubcommand(args []string, baseCwd string) HookDecision {
	var pos []string
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if gitConfigReadOnlyFlags[tok] {
			return AllowDecision()
		}
		if tok == "--edit" || tok == "-e" {
			return DenyDecision(gitTamperInterceptHead + "'git config --edit' is prohibited.")
		}
		if tok == "--file" || tok == "-f" {
			if i+1 < len(args) {
				i++
				if IsDotGitInternalPath(args[i], baseCwd) {
					return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("'git config --file %s' is prohibited.", args[i]))
				}
			}
			continue
		}
		if strings.HasPrefix(tok, "--file=") && IsDotGitInternalPath(strings.TrimPrefix(tok, "--file="), baseCwd) {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("'git config %s' is prohibited.", tok))
		}
		if !strings.HasPrefix(tok, "-") {
			pos = append(pos, tok)
		}
	}
	if len(pos) > 0 && isBlockedGitExecConfigKey(pos[0]) {
		return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Mutating git config key '%s' is prohibited.", pos[0]))
	}
	return AllowDecision()
}

// isBlockedGitExecConfigKey reports whether key controls git hooks, fsmonitor, drivers, aliases, or includes.
func isBlockedGitExecConfigKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if gitBlockedExecConfigKeys[lower] {
		return true
	}
	for _, prefix := range gitBlockedExecConfigPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
