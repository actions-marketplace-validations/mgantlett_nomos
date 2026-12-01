package shellguard

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
)

const (
	minGuardedBashTimeoutSec = 120
	minSafeRemainingCapSec   = 60
)

var (
	posixTimeoutCmdRe = regexp.MustCompile(`(?i)(?:^|[;&|]\s*)(?:sudo\s+)?timeout\s+(?:-[a-z]\s+\S+\s+|--[a-z-]+=\S+\s+)*([0-9]+(?:\.[0-9]+)?)([smhd]?)\b`)
	stdoutRedirectRe  = regexp.MustCompile(`(?:^|[\s)])(?:1?>>?\s*[^\s&]|&>>?\s*\S+)`)
	stderrMergeRe     = regexp.MustCompile(`(?:2>&1|2>>?\s*\S+|&>>?\s*\S+)`)
	fdDupTokenRe      = regexp.MustCompile(`(?:[0-9]*>&[0-9]+|&>>?)`)
	trailingBgAmpRe   = regexp.MustCompile(`(?:^|[^&>|])&\s*$`)
	killCleanupRe     = regexp.MustCompile(`(?i)\b(?:kill|pkill|killall)\b`)
	exit137Re         = regexp.MustCompile(`(?i)(?:exit\s+(?:code|status):?\s+137\b|exited\s+with\s+(?:code|status):?\s+137\b|signal:\s*killed\b|\bsigkill\b)`)
	exit124Re         = regexp.MustCompile(`(?i)(?:exit\s+(?:code|status):?\s+124\b|exited\s+with\s+(?:code|status):?\s+124\b|command\s+timed\s+out\b|timed\s+out\s+after\b)`)
)

// EvaluateBudgetTimeoutGuard denies runaway single Bash commands whose requested
// timeout exceeds safe remaining session wall-clock budget.
func EvaluateBudgetTimeoutGuard(p *HookPayload, startedUnix int64, budgetSec int, nowUnix int64) HookDecision {
	if p == nil || startedUnix <= 0 || budgetSec <= 0 || strings.TrimSpace(p.CommandLine) == "" {
		return AllowDecision()
	}
	reqSec := extractRequestedBashTimeoutSec(p)
	if reqSec < minGuardedBashTimeoutSec {
		return AllowDecision()
	}
	if nowUnix <= 0 {
		nowUnix = time.Now().Unix()
	}
	elapsed := int(nowUnix - startedUnix)
	remaining := budgetSec - elapsed
	if elapsed < 0 || remaining <= 0 {
		return AllowDecision()
	}
	if safeCap, exceeded := checkBudgetTimeoutExceeded(elapsed, remaining, budgetSec, reqSec); exceeded {
		return DenyDecision(fmt.Sprintf(
			"❌ [NOMOS INTERCEPT] Wall-Clock Budget Guard (Law 7): Requested Bash timeout (%ds) exceeds safe remaining session budget (%ds left of %ds). Reduce command timeout to <=%ds, skip redundant full-scale benchmarks, and flush/verify final deliverables before deadline.",
			reqSec, remaining, budgetSec, safeCap,
		))
	}
	return AllowDecision()
}

func checkBudgetTimeoutExceeded(elapsed, remaining, budgetSec, reqSec int) (int, bool) {
	pct := (elapsed * 100) / budgetSec
	safeCap := (remaining * 3) / 4
	if safeCap < minSafeRemainingCapSec {
		safeCap = minSafeRemainingCapSec
	}
	exceeded := (pct >= 30 && reqSec > remaining) || (pct >= 65 && reqSec > safeCap)
	return safeCap, exceeded
}

func extractRequestedBashTimeoutSec(p *HookPayload) int {
	best := extractArgsDigestTimeoutSec(p.ArgsDigest)
	if shellSec := extractShellTimeoutPrefixSec(p.CommandLine); shellSec > best {
		best = shellSec
	}
	return best
}

func extractArgsDigestTimeoutSec(argsDigest string) int {
	trimmed := strings.TrimSpace(argsDigest)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return 0
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(trimmed), &m); err != nil {
		return 0
	}
	raw, ok := m["timeout"]
	if !ok || raw == nil {
		return 0
	}
	var ms float64
	switch v := raw.(type) {
	case float64:
		ms = v
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0
		}
		ms = parsed
	default:
		return 0
	}
	if ms < 1000 {
		return 0
	}
	return int(ms / 1000)
}

func extractShellTimeoutPrefixSec(cmdLine string) int {
	best := 0
	for _, m := range posixTimeoutCmdRe.FindAllStringSubmatch(cmdLine, -1) {
		if len(m) < 3 {
			continue
		}
		val, err := strconv.ParseFloat(m[1], 64)
		if err != nil || val <= 0 {
			continue
		}
		sec := int(val * timeoutUnitMultiplier(m[2]))
		if sec > best {
			best = sec
		}
	}
	return best
}

func timeoutUnitMultiplier(unit string) float64 {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "m":
		return 60
	case "h":
		return 3600
	case "d":
		return 86400
	default:
		return 1
	}
}

// EvaluateUnredirectedBackgroundGuard denies background '&' spawns that keep stdout/stderr
// pipes open when the shell returns, unless stdio is redirected or child PIDs are killed.
func EvaluateUnredirectedBackgroundGuard(cmdLine string) HookDecision {
	trimmed := strings.TrimSpace(cmdLine)
	if trimmed == "" || !strings.Contains(trimmed, "&") || strings.Contains(trimmed, "<<") || killCleanupRe.MatchString(trimmed) {
		return AllowDecision()
	}
	for _, seg := range capbac.SplitUnquotedShellSegments(trimmed) {
		if isUnredirectedBackgroundClause(seg) {
			return DenyDecision(
				"❌ [NOMOS INTERCEPT] Background Pipe Hang Guard (Law 7): Background process ('&') without stdout/stderr redirection keeps tool pipes open until timeout. Redirect stdio explicitly (e.g., 'cmd >/tmp/bg.log 2>&1 </dev/null &') or terminate child PIDs before command exit.",
			)
		}
	}
	return AllowDecision()
}

func isUnredirectedBackgroundClause(seg string) bool {
	s := strings.TrimSpace(seg)
	if s == "" || strings.HasPrefix(s, "wait") || hasDetachedStdioRedirection(s) {
		return false
	}
	sanitized := fdDupTokenRe.ReplaceAllString(s, " ")
	if trailingBgAmpRe.MatchString(sanitized) && !hasQuotedTrailingAmpersand(sanitized) {
		return true
	}
	subSegs, subs := capbac.ParseShellCommandSegments(sanitized)
	if len(subSegs) > 1 {
		return true
	}
	return len(subs) > 0 && strings.Contains(subs[0], "&") && !hasDetachedStdioRedirection(subs[0])
}

func hasQuotedTrailingAmpersand(sanitized string) bool {
	words := capbac.TokenizeQuotedShellWords(sanitized)
	if len(words) == 0 {
		return true
	}
	last := words[len(words)-1]
	if last == "&" {
		return false
	}
	return !strings.HasSuffix(last, "&") || strings.Contains(sanitized, `"`+last+`"`) || strings.Contains(sanitized, `'`+last+`'`)
}

func hasDetachedStdioRedirection(seg string) bool {
	if strings.Contains(seg, "&>") {
		return true
	}
	return stdoutRedirectRe.MatchString(seg) && stderrMergeRe.MatchString(seg)
}

// EvaluateExitSignalDiagnostic emits deterministic 1-line PostToolUse guidance on
// container SIGKILL/OOM (Exit 137) and command timeout (Exit 124) failures.
func EvaluateExitSignalDiagnostic(cmdLine, respText string) string {
	if strings.TrimSpace(cmdLine) == "" || strings.TrimSpace(respText) == "" {
		return ""
	}
	sample := respText
	if len(sample) > 4096 {
		sample = sample[:2048] + "\n" + sample[len(sample)-2048:]
	}
	if exit137Re.MatchString(sample) {
		return "⚡ [Nomos Container Diagnostic] Command terminated with SIGKILL / Exit 137 (container OOM). Stream or chunk large inputs instead of buffering full datasets in memory."
	}
	if exit124Re.MatchString(sample) {
		return "⚡ [Nomos Container Diagnostic] Command timed out (Exit 124). Bound input batch size, inspect partial output logs, or tighten algorithmic complexity before retrying."
	}
	return ""
}
