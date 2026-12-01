// Package containerguard enforces container-sandbox safety and wall-clock budget
// timeout guards on PreToolUse shell invocations.
package containerguard

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
)

const (
	minGuardedBashTimeoutSec = 120
	minSafeRemainingCapSec   = 60
)

var posixTimeoutCmdRe = regexp.MustCompile(`(?i)(?:^|[;&|]\s*)(?:sudo\s+)?timeout\s+(?:-[a-z]\s+\S+\s+|--[a-z-]+=\S+\s+)*([0-9]+(?:\.[0-9]+)?)([smhd]?)\b`)

// EvaluateBudgetTimeoutGuard denies runaway single Bash commands whose requested
// timeout exceeds safe remaining session wall-clock budget.
func EvaluateBudgetTimeoutGuard(p *shellguard.HookPayload, startedUnix int64, budgetSec int, nowUnix int64) shellguard.HookDecision {
	if p == nil || startedUnix <= 0 || budgetSec <= 0 || strings.TrimSpace(p.CommandLine) == "" {
		return shellguard.AllowDecision()
	}
	reqSec := extractRequestedBashTimeoutSec(p)
	if reqSec < minGuardedBashTimeoutSec {
		return shellguard.AllowDecision()
	}
	if nowUnix <= 0 {
		nowUnix = time.Now().Unix()
	}
	elapsed := int(nowUnix - startedUnix)
	remaining := budgetSec - elapsed
	if elapsed < 0 || remaining <= 0 {
		return shellguard.AllowDecision()
	}
	if safeCap, exceeded := checkBudgetTimeoutExceeded(elapsed, remaining, budgetSec, reqSec); exceeded {
		return shellguard.DenyDecision(fmt.Sprintf(
			"❌ [NOMOS INTERCEPT] Wall-Clock Budget Guard (Law 7): Requested Bash timeout (%ds) exceeds safe remaining session budget (%ds left of %ds). Reduce command timeout to <=%ds, skip redundant full-scale benchmarks, and flush/verify final deliverables before deadline.",
			reqSec, remaining, budgetSec, safeCap,
		))
	}
	return shellguard.AllowDecision()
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

func extractRequestedBashTimeoutSec(p *shellguard.HookPayload) int {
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
