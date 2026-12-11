package hookcmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task/claims"
)

func TestPeerClaimPostToolAdvisory_PathSymbolAndLowTTL(t *testing.T) {
	repo := workspace.InitHermeticGitRepo(t)
	now := time.Now().UTC()

	// Peer claim SUB-901 overlaps directory and exported symbol.
	if _, err := claims.AcquireClaim(repo, "SUB-901", claims.ClaimOptions{
		SeatID:       "alice",
		Harness:      "claude-code",
		ScopePaths:   []string{"pkg/auth/"},
		ScopeSymbols: []string{"VerifySessionToken"},
		TTLSeconds:   1800,
		Offline:      true,
		Now:          now,
	}); err != nil {
		t.Fatalf("AcquireClaim SUB-901: %v", err)
	}

	// Local claim SUB-902 has < 5m remaining TTL.
	if _, err := claims.AcquireClaim(repo, "SUB-902", claims.ClaimOptions{
		SeatID:     "bob",
		Harness:    "opencode",
		TTLSeconds: 120,
		Offline:    true,
		Now:        now,
	}); err != nil {
		t.Fatalf("AcquireClaim SUB-902: %v", err)
	}

	mgr, err := workspace.NewManager(repo)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	wt, err := mgr.CreateWorktree("SUB-902")
	if err != nil {
		t.Fatalf("CreateWorktree: %v", err)
	}
	target := filepath.Join(wt, "pkg", "auth", "token.go")
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(target, []byte("package auth\n\nfunc VerifySessionToken() bool { return true }\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	out := EvaluatePostToolHook(&shellguard.HookPayload{
		ToolName:   "edit_file",
		TargetFile: target,
		Cwd:        wt,
	}, wt)
	if !strings.Contains(out, "[Nomos Fleet Claim Advisory]") || !strings.Contains(out, "SUB-901") || !strings.Contains(out, "VerifySessionToken") {
		t.Fatalf("expected peer claim advisory citing SUB-901 and VerifySessionToken, got %q", out)
	}
	if !strings.Contains(out, "[Nomos Lease TTL Advisory]") || !strings.Contains(out, "SUB-902") {
		t.Fatalf("expected low-TTL advisory for SUB-902, got %q", out)
	}
}

func TestPeerClaimPreToolGuard_AdvisoryVsBlockPolicy(t *testing.T) {
	repo := workspace.InitHermeticGitRepo(t)
	now := time.Now().UTC()

	if _, err := claims.AcquireClaim(repo, "SUB-903", claims.ClaimOptions{
		SeatID:     "alice",
		Harness:    "codex",
		ScopePaths: []string{"pkg/billing/"},
		TTLSeconds: 1800,
		Offline:    true,
		Now:        now,
	}); err != nil {
		t.Fatalf("AcquireClaim: %v", err)
	}

	mgr, err := workspace.NewManager(repo)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	wt, err := mgr.CreateWorktree("SUB-904")
	if err != nil {
		t.Fatalf("CreateWorktree: %v", err)
	}
	target := filepath.Join(wt, "pkg", "billing", "invoice.go")
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	payload := &shellguard.HookPayload{ToolName: "write_file", TargetFile: target, Cwd: wt}

	// Default advisory policy allows pre-tool edits.
	if dec := EvaluatePreToolHook(payload, wt); dec.Decision != hookDecisionAllow {
		t.Fatalf("expected advisory mode to allow pre-tool edit, got %+v", dec)
	}

	// Switching coordination.collision_policy to block rejects pre-tool edits on overlapping files.
	cfgBody := "project: demo\ndefault_branch: main\ncoordination:\n  mode: distributed\n  collision_policy: block\n"
	if err := os.WriteFile(filepath.Join(repo, "nomos.yaml"), []byte(cfgBody), 0644); err != nil {
		t.Fatalf("WriteFile nomos.yaml: %v", err)
	}
	dec := EvaluatePreToolHook(payload, wt)
	if dec.Decision != hookDecisionDeny || !strings.Contains(dec.Reason, "Nomos Fleet Claim Lockout") || !strings.Contains(dec.Reason, "SUB-903") {
		t.Fatalf("expected block policy to deny overlapping edit citing SUB-903, got %+v", dec)
	}
}
