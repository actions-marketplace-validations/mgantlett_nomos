package containerguard

import (
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
)

// @verifies TC-BG-13
func TestEvaluateBudgetTimeoutGuard(t *testing.T) {
	const budgetSec = 1000
	const startUnix = int64(1_700_000_000)

	cases := []struct {
		name       string
		cmd        string
		argsDigest string
		elapsedSec int64
		wantDeny   bool
	}{
		{
			name:       "denies 900s Bash JSON timeout when 240s remain",
			cmd:        "python3 bench.py",
			argsDigest: `{"command":"python3 bench.py","timeout":900000}`,
			elapsedSec: 760,
			wantDeny:   true,
		},
		{
			name:       "denies 15m POSIX timeout prefix when 300s remain",
			cmd:        "timeout 15m python3 bench.py",
			argsDigest: `{"command":"timeout 15m python3 bench.py"}`,
			elapsedSec: 700,
			wantDeny:   true,
		},
		{
			name:       "denies 200s command at 75 pct elapsed when safeCap is 187s",
			cmd:        "python3 bench.py",
			argsDigest: `{"command":"python3 bench.py","timeout":200000}`,
			elapsedSec: 750,
			wantDeny:   true,
		},
		{
			name:       "allows 60s verification command even at 90 pct elapsed",
			cmd:        "timeout 60s pytest",
			argsDigest: `{"command":"timeout 60s pytest","timeout":60000}`,
			elapsedSec: 900,
			wantDeny:   false,
		},
		{
			name:       "allows 300s command early at 10 pct elapsed",
			cmd:        "python3 train.py",
			argsDigest: `{"command":"python3 train.py","timeout":300000}`,
			elapsedSec: 100,
			wantDeny:   false,
		},
		{
			name:       "allows unguarded quick command with no explicit timeout",
			cmd:        "ls -la /app",
			argsDigest: `{"command":"ls -la /app"}`,
			elapsedSec: 920,
			wantDeny:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &shellguard.HookPayload{
				SessionID:   "budget-guard-session",
				CommandLine: tc.cmd,
				ArgsDigest:  tc.argsDigest,
			}
			dec := EvaluateBudgetTimeoutGuard(p, startUnix, budgetSec, startUnix+tc.elapsedSec)
			gotDeny := dec.Decision == "deny"
			if gotDeny != tc.wantDeny {
				t.Fatalf("got decision=%q reason=%q, wantDeny=%v", dec.Decision, dec.Reason, tc.wantDeny)
			}
			if tc.wantDeny && !strings.Contains(dec.Reason, "Wall-Clock Budget Guard") {
				t.Fatalf("expected Wall-Clock Budget Guard reason, got %q", dec.Reason)
			}
		})
	}
}
