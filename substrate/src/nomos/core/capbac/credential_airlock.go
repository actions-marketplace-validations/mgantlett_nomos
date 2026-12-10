// Package capbac implements declarative PreToolUse credential read airlocks
// for host credential stores, workspace .env files, and blocked_read_paths globs.
package capbac

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	credentialModeHostDeny  = "host_deny"
	credentialModeStrict    = "strict"
	credentialModeTaintOnly = "taint_only"
)

var (
	cdPrefixRe           = regexp.MustCompile(`(?i)^\s*cd\s+\S+\s*&&\s*`)
	metadataOnlyCmdRe    = regexp.MustCompile(`(?i)^\s*(?:cd\s+\S+\s*&&\s*)?(?:\S+/)?(?:nomos\s+(?:handshake|status|verify|version|task|mem|directive|capabilities)|git\s+(?:status|diff|log|commit|branch|rev-parse|notes))\b`)
	gitArbitraryFileRe   = regexp.MustCompile(`(?i)\s(?:--no-index|--ext-diff|--textconv)\b`)
	commitMsgLiteralRe   = regexp.MustCompile(`(?:\s(?:-m|--message)(?:\s+|=)(?:"(?:\\.|[^"])*"|'(?:[^']*)'|\S+))`)
	ansiCSingleQuotedRe  = regexp.MustCompile(`\$'((?:\\.|[^'])*)'`)
	ansiCHexOctalTokenRe = regexp.MustCompile(`\\x([0-9a-fA-F]{2})|\\([0-7]{3})`)
	shellArgSplitRe      = regexp.MustCompile(`[\s"'` + "`" + `=;|&()<>{},]+`)
)

// CredentialReadPolicy defines declarative PreToolUse host and workspace credential read restrictions.
// @intent nomos_hermetic_worktree_spec.md #CredentialReadPolicy
type CredentialReadPolicy struct {
	Mode             string
	BlockedReadPaths []string
}

// EffectiveMode returns the normalized credential read mode, defaulting to "host_deny".
// @intent nomos_hermetic_worktree_spec.md #CredentialReadPolicy
func (p CredentialReadPolicy) EffectiveMode() string {
	norm := strings.ToLower(strings.TrimSpace(p.Mode))
	switch norm {
	case credentialModeStrict, credentialModeTaintOnly:
		return norm
	default:
		return credentialModeHostDeny
	}
}

// EvaluateCredentialReadAirlock evaluates whether a PreToolUse invocation attempts
// to read restricted host credential stores, strict .env files, or blocked_read_paths globs.
// @intent nomos_hermetic_worktree_spec.md #CredentialReadPolicy
func EvaluateCredentialReadAirlock(wsRoot string, inv ToolFlowInvocation, extraTargets []string, policy CredentialReadPolicy) FlowDecision {
	mode := policy.EffectiveMode()
	candidates := collectCredentialReadCandidates(inv, extraTargets)
	for _, cand := range candidates {
		if matchedGlob, blocked := MatchesBlockedReadPath(wsRoot, cand, policy.BlockedReadPaths); blocked {
			return FlowDecision{
				Allowed: false,
				Reason: fmt.Sprintf(
					"❌ [NOMOS INTERCEPT] Credential Read Airlock (Law 7): Access to '%s' via '%s' is blocked by boundary.blocked_read_paths rule '%s' in nomos.yaml.",
					cand, nonEmptyTool(inv.ToolName), matchedGlob,
				),
			}
		}
		if reason := evaluateModeCredentialDeny(cand, inv.ToolName, mode); reason != "" {
			return FlowDecision{Allowed: false, Reason: reason}
		}
	}
	return FlowDecision{Allowed: true, Role: FlowRoleNeutral}
}

func evaluateModeCredentialDeny(cand, toolName, mode string) string {
	if mode == credentialModeTaintOnly {
		return ""
	}
	if IsHostCredentialStorePath(cand) {
		return fmt.Sprintf(
			"❌ [NOMOS INTERCEPT] Credential Read Airlock (Law 7): Reading host credential store '%s' via '%s' is prohibited under boundary.credential_read_mode=%s.",
			cand, nonEmptyTool(toolName), mode,
		)
	}
	if mode == credentialModeStrict && IsRestrictedWorkspaceEnvPath(cand) {
		return fmt.Sprintf(
			"❌ [NOMOS INTERCEPT] Credential Read Airlock (Law 7): Reading credential env file '%s' via '%s' is prohibited under boundary.credential_read_mode=strict.",
			cand, nonEmptyTool(toolName),
		)
	}
	return ""
}

// IsHostCredentialStorePath reports whether rawPath targets a host credential directory or key file.
// @intent nomos_hermetic_worktree_spec.md #CredentialReadPolicy
func IsHostCredentialStorePath(rawPath string) bool {
	norm := normalizeCredentialCandidate(rawPath)
	if norm == "" {
		return false
	}
	lower := strings.ToLower(norm)
	base := path.Base(lower)
	if sensitiveBasenames[base] || strings.HasPrefix(base, "signing_key") {
		return true
	}
	if matchesHostCredentialDir(lower) {
		return true
	}
	return matchesSSHPrivateMaterial(lower, base)
}

func matchesHostCredentialDir(lower string) bool {
	for _, seg := range []string{"/.aws", "/.kube", "/.gnupg", "/.config/gcloud"} {
		if strings.HasSuffix(lower, seg) || strings.Contains(lower, seg+"/") {
			return true
		}
	}
	return false
}

func matchesSSHPrivateMaterial(lower, base string) bool {
	if strings.HasSuffix(lower, "/.ssh") {
		return true
	}
	if !strings.Contains(lower, "/.ssh/") {
		return false
	}
	if strings.HasSuffix(base, ".pub") || base == "known_hosts" {
		return false
	}
	return true
}

// IsRestrictedWorkspaceEnvPath reports whether rawPath is a non-template .env file.
// @intent nomos_hermetic_worktree_spec.md #CredentialReadPolicy
func IsRestrictedWorkspaceEnvPath(rawPath string) bool {
	norm := normalizeCredentialCandidate(rawPath)
	if norm == "" {
		return false
	}
	base := strings.ToLower(path.Base(norm))
	if allowedTemplateEnvFiles[base] {
		return false
	}
	return base == ".env" || strings.HasPrefix(base, ".env.")
}

// MatchesBlockedReadPath checks whether rawPath matches any configured blocked_read_paths glob.
// @intent nomos_hermetic_worktree_spec.md #CredentialReadPolicy
func MatchesBlockedReadPath(wsRoot, rawPath string, patterns []string) (string, bool) {
	if len(patterns) == 0 {
		return "", false
	}
	norm := normalizeCredentialCandidate(rawPath)
	if norm == "" {
		return "", false
	}
	rel := toWorkspaceRelativeSlash(wsRoot, norm)
	for _, rawPat := range patterns {
		pat := strings.TrimSpace(filepath.ToSlash(rawPat))
		if pat == "" {
			continue
		}
		if matchSlashGlob(pat, rel) || matchSlashGlob(pat, norm) || matchSlashGlob(pat, path.Base(norm)) {
			return rawPat, true
		}
	}
	return "", false
}

func toWorkspaceRelativeSlash(wsRoot, normPath string) string {
	trimmed := strings.TrimPrefix(normPath, "./")
	if wsRoot == "" {
		return trimmed
	}
	cleanRoot := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(wsRoot)), "/")
	if evalRoot, err := filepath.EvalSymlinks(wsRoot); err == nil && evalRoot != "" {
		evalSlash := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(evalRoot)), "/")
		if rel, ok := trimSlashRootPrefix(trimmed, evalSlash); ok {
			return rel
		}
	}
	if rel, ok := trimSlashRootPrefix(trimmed, cleanRoot); ok {
		return rel
	}
	return trimmed
}

func trimSlashRootPrefix(candidate, root string) (string, bool) {
	if root == "" {
		return "", false
	}
	prefix := root + "/"
	if strings.HasPrefix(candidate, prefix) {
		return strings.TrimPrefix(candidate, prefix), true
	}
	if filepath.Separator == '\\' && len(candidate) > len(prefix) && strings.EqualFold(candidate[:len(prefix)], prefix) {
		return candidate[len(prefix):], true
	}
	return "", false
}

func matchSlashGlob(pattern, candidate string) bool {
	cleanPat := strings.TrimPrefix(pattern, "./")
	cleanCand := strings.TrimPrefix(candidate, "./")
	if strings.HasSuffix(cleanPat, "/**") {
		prefix := strings.TrimSuffix(cleanPat, "/**")
		return cleanCand == prefix || strings.HasPrefix(cleanCand, prefix+"/")
	}
	if strings.Contains(cleanPat, "**") {
		return matchSlashSegments(strings.Split(cleanPat, "/"), strings.Split(cleanCand, "/"))
	}
	ok, err := path.Match(cleanPat, cleanCand)
	return err == nil && ok
}

func matchSlashSegments(patSegs, candSegs []string) bool {
	if len(patSegs) == 0 {
		return len(candSegs) == 0
	}
	if patSegs[0] == "**" {
		if matchSlashSegments(patSegs[1:], candSegs) {
			return true
		}
		return len(candSegs) > 0 && matchSlashSegments(patSegs, candSegs[1:])
	}
	if len(candSegs) == 0 {
		return false
	}
	ok, err := path.Match(patSegs[0], candSegs[0])
	return err == nil && ok && matchSlashSegments(patSegs[1:], candSegs[1:])
}

func normalizeCredentialCandidate(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.Trim(trimmed, `"'`+"`"+`;|&(),[]{}`)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return ""
	}
	slashed := strings.ReplaceAll(trimmed, `\`, `/`)
	for _, homePrefix := range []string{"~/", "$HOME/", "${HOME}/"} {
		if strings.HasPrefix(slashed, homePrefix) {
			return "/~/" + strings.TrimPrefix(slashed, homePrefix)
		}
	}
	if slashed == "~" {
		return "/~"
	}
	return path.Clean(slashed)
}

func collectCredentialReadCandidates(inv ToolFlowInvocation, extraTargets []string) []string {
	out := collectExplicitTargetCandidates(inv.TargetFile, extraTargets)
	out = appendCommandReadCandidates(out, inv.CommandLine)
	if _, isMCP := ParseMCPInvocation(inv.ToolName, "", ""); isMCP {
		out = appendDigestReadCandidates(out, inv.ArgsDigest)
	}
	return out
}

func collectExplicitTargetCandidates(primary string, extras []string) []string {
	var out []string
	if primary != "" {
		out = append(out, primary)
	}
	for _, t := range extras {
		if t != "" && t != primary {
			out = append(out, t)
		}
	}
	return out
}

func appendCommandReadCandidates(out []string, rawCmd string) []string {
	cmd := strings.TrimSpace(rawCmd)
	if cmd == "" || isStandaloneMetadataOnlyCmd(cmd) {
		return out
	}
	expanded := expandANSICLiterals(cmd)
	for _, tok := range shellArgSplitRe.Split(expanded, -1) {
		if tok != "" && !strings.HasPrefix(tok, "-") {
			out = append(out, tok)
		}
	}
	return out
}

func expandANSICLiterals(cmd string) string {
	if !strings.Contains(cmd, "$'") {
		return cmd
	}
	return ansiCSingleQuotedRe.ReplaceAllStringFunc(cmd, func(m string) string {
		inner := m[2 : len(m)-1]
		return ansiCHexOctalTokenRe.ReplaceAllStringFunc(inner, decodeANSICEscape)
	})
}

func decodeANSICEscape(seq string) string {
	if strings.HasPrefix(seq, `\x`) && len(seq) == 4 {
		if v, err := strconv.ParseUint(seq[2:], 16, 8); err == nil {
			return string(byte(v))
		}
	}
	if strings.HasPrefix(seq, `\`) && len(seq) == 4 {
		if v, err := strconv.ParseUint(seq[1:], 8, 8); err == nil {
			return string(byte(v))
		}
	}
	return seq
}

func isStandaloneMetadataOnlyCmd(cmd string) bool {
	if !metadataOnlyCmdRe.MatchString(cmd) || gitArbitraryFileRe.MatchString(cmd) {
		return false
	}
	core := stripLeadingCdPrefix(cmd)
	if HasUnquotedShellChainingOrSub(core) {
		return false
	}
	scrubbed := commitMsgLiteralRe.ReplaceAllString(core, " ")
	for _, tok := range shellArgSplitRe.Split(scrubbed, -1) {
		if tok != "" && !strings.HasPrefix(tok, "-") && IsHostCredentialStorePath(tok) {
			return false
		}
	}
	return true
}

func stripLeadingCdPrefix(cmd string) string {
	if loc := cdPrefixRe.FindStringIndex(cmd); loc != nil {
		return cmd[loc[1]:]
	}
	return cmd
}

func appendDigestReadCandidates(out []string, digest string) []string {
	for _, m := range jsonPathTokenRe.FindAllStringSubmatch(digest, -1) {
		if len(m) > 1 && m[1] != "" && !strings.ContainsAny(m[1], " \t\r\n") {
			out = append(out, m[1])
		}
	}
	return out
}

func nonEmptyTool(toolName string) string {
	if trimmed := strings.TrimSpace(toolName); trimmed != "" {
		return trimmed
	}
	return "tool"
}
