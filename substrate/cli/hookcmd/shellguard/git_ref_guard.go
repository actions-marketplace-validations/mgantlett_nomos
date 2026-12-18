// @intent nomos_hermetic_worktree_spec.md
package shellguard

import (
	"fmt"
	"strings"
)

var protectedGitBranchNames = map[string]bool{
	"main": true, "master": true, "trunk": true, "production": true, "release": true,
}

func inspectGitProtectedRefSubcommand(subcmd string, args []string) HookDecision {
	switch subcmd {
	case "branch":
		return inspectGitBranchSubcommand(args)
	case "checkout", "switch":
		return inspectGitCheckoutSwitchSubcommand(subcmd, args)
	case "fetch":
		return inspectGitFetchSubcommand(args)
	case "push":
		return inspectGitPushSubcommand(args)
	case "tag":
		return inspectGitTagSubcommand(args)
	default:
		return AllowDecision()
	}
}

func isProtectedGitRefName(raw string) bool {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "+"))
	s = strings.TrimPrefix(s, "refs/heads/")
	if after, ok := strings.CutPrefix(s, "refs/remotes/"); ok {
		if _, rest, hasSlash := strings.Cut(after, "/"); hasSlash {
			s = rest
		}
	}
	return protectedGitBranchNames[strings.ToLower(strings.TrimSpace(s))]
}

func refspecDestRef(tok string) (string, bool) {
	if strings.HasPrefix(tok, "-") || !strings.Contains(tok, ":") {
		return "", false
	}
	_, dst, ok := strings.Cut(tok, ":")
	return strings.TrimSpace(dst), ok && strings.TrimSpace(dst) != ""
}

func inspectGitBranchSubcommand(args []string) HookDecision {
	forceOrRename := false
	var pos []string
	for _, tok := range args {
		if strings.HasPrefix(tok, "-") {
			if tok == "-f" || tok == "--force" || tok == "-D" || tok == "-M" || tok == "-C" {
				forceOrRename = true
			}
			continue
		}
		pos = append(pos, tok)
	}
	if !forceOrRename {
		return AllowDecision()
	}
	for _, name := range pos {
		if isProtectedGitRefName(name) {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Forced 'git branch' mutation targeting protected branch '%s' is prohibited.", name))
		}
	}
	return AllowDecision()
}

func inspectGitCheckoutSwitchSubcommand(subcmd string, args []string) HookDecision {
	forceCreateFlag := "-B"
	if subcmd == "switch" {
		forceCreateFlag = "-C"
	}
	for i := 0; i < len(args); i++ {
		tok := args[i]
		var target string
		if tok == forceCreateFlag || (subcmd == "switch" && tok == "--force-create") {
			if i+1 < len(args) {
				target = args[i+1]
			}
		} else if subcmd == "switch" && strings.HasPrefix(tok, "--force-create=") {
			target = strings.TrimPrefix(tok, "--force-create=")
		}
		if target != "" && isProtectedGitRefName(target) {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("'git %s %s %s' rewriting protected branch is prohibited.", subcmd, tok, target))
		}
	}
	return AllowDecision()
}

func inspectGitFetchSubcommand(args []string) HookDecision {
	for _, tok := range args {
		if dst, ok := refspecDestRef(tok); ok && isProtectedGitRefName(dst) {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("'git fetch' refspec '%s' overwriting local protected branch is prohibited.", tok))
		}
	}
	return AllowDecision()
}

func inspectGitPushSubcommand(args []string) HookDecision {
	isForce := false
	var pos []string
	for _, tok := range args {
		if strings.HasPrefix(tok, "-") {
			if isPushForceOrDeleteFlag(tok) {
				isForce = true
			}
			continue
		}
		pos = append(pos, tok)
	}
	if len(pos) < 2 {
		return AllowDecision()
	}
	localTarget := isLocalGitRemote(pos[0])
	for _, ref := range pos[1:] {
		dst := ref
		if mapped, ok := refspecDestRef(ref); ok {
			dst = mapped
		}
		if !isProtectedGitRefName(dst) {
			continue
		}
		if localTarget {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Local 'git push %s %s' bypassing hooks on protected branch is prohibited.", pos[0], ref))
		}
		if isForce || strings.HasPrefix(ref, "+") {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Force/delete 'git push' targeting protected branch '%s' is prohibited.", dst))
		}
	}
	return AllowDecision()
}

func isPushForceOrDeleteFlag(tok string) bool {
	return tok == "-f" || tok == "--force" || tok == "-d" || tok == "--delete" ||
		strings.HasPrefix(tok, "--force-with-lease") || tok == "--force-if-includes"
}

func isLocalGitRemote(remote string) bool {
	return remote == "." || strings.HasPrefix(remote, "./") || strings.HasPrefix(remote, "../") ||
		strings.HasPrefix(remote, "/") || strings.HasPrefix(strings.ToLower(remote), "file://")
}

func inspectGitTagSubcommand(args []string) HookDecision {
	mutating := false
	var pos []string
	for _, tok := range args {
		if strings.HasPrefix(tok, "-") {
			if tok == "-d" || tok == "--delete" || tok == "-f" || tok == "--force" {
				mutating = true
			}
			continue
		}
		pos = append(pos, tok)
	}
	if !mutating {
		return AllowDecision()
	}
	for _, tag := range pos {
		clean := strings.TrimPrefix(strings.TrimSpace(tag), "refs/tags/")
		if len(clean) >= 2 && (clean[0] == 'v' || clean[0] == 'V') && clean[1] >= '0' && clean[1] <= '9' {
			return DenyDecision(gitTamperInterceptHead + fmt.Sprintf("Deleting or force-moving release tag '%s' is prohibited.", clean))
		}
	}
	return AllowDecision()
}
