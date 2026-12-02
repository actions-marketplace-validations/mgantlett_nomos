package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task/claims"
)

func TestCollectWorkspacePhysics_MergesPeerClaimsAndDetectsCollisions(t *testing.T) {
	repo := workspace.InitHermeticGitRepo(t)
	now := time.Now().UTC()

	// Create local worktree SUB-910 modifying pkg/auth/handler.go (exporting VerifyToken).
	mgr, err := workspace.NewManager(repo)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	wt, err := mgr.CreateWorktree("SUB-910")
	if err != nil {
		t.Fatalf("CreateWorktree: %v", err)
	}
	authFile := filepath.Join(wt, "pkg", "auth", "handler.go")
	if err := os.MkdirAll(filepath.Dir(authFile), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(authFile, []byte("package auth\n\nfunc VerifyToken() bool { return true }\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if out, gErr := workspace.RunSafeGit(wt, "add", "pkg/auth/handler.go"); gErr != nil {
		t.Fatalf("git add handler.go: %v\n%s", gErr, string(out))
	}

	// Publish remote peer claim SUB-911 overlapping pkg/auth/ and VerifyToken (RED) plus SUB-912 path-only (YELLOW).
	if _, err := claims.AcquireClaim(repo, "SUB-911", claims.ClaimOptions{
		SeatID:       "alice",
		Harness:      "claude-code",
		ScopePaths:   []string{"pkg/auth/"},
		ScopeSymbols: []string{"VerifyToken"},
		TTLSeconds:   1800,
		Offline:      true,
		Now:          now,
	}); err != nil {
		t.Fatalf("AcquireClaim SUB-911: %v", err)
	}
	if _, err := claims.AcquireClaim(repo, "SUB-912", claims.ClaimOptions{
		SeatID:     "carol",
		Harness:    "codex",
		ScopePaths: []string{"pkg/auth/"},
		TTLSeconds: 1800,
		Offline:    true,
		Now:        now,
	}); err != nil {
		t.Fatalf("AcquireClaim SUB-912: %v", err)
	}

	rep := CollectWorkspacePhysics(repo)
	if rep.MaxThreat != ThreatRed {
		t.Fatalf("expected ThreatRed with overlapping VerifyToken peer claim, got %s", rep.MaxThreat)
	}
	if len(rep.Hulls) != 3 {
		t.Fatalf("expected 3 hulls (1 worktree + 2 PEER_CLAIM), got %d", len(rep.Hulls))
	}
	foundPeer := false
	for _, h := range rep.Hulls {
		if h.TaskKey == "SUB-911" && h.Phase == "PEER_CLAIM" {
			foundPeer = true
		}
	}
	if !foundPeer {
		t.Fatalf("expected PEER_CLAIM hull for SUB-911, got %+v", rep.Hulls)
	}
	if len(rep.Collisions) == 0 {
		t.Fatalf("expected non-empty collision vectors")
	}
}

func TestFormatHandshakePeerClaimsLine(t *testing.T) {
	repo := workspace.InitHermeticGitRepo(t)
	if line := formatHandshakePeerClaimsLine(repo, ""); line != "" {
		t.Fatalf("expected empty peer claim line when no claims exist, got %q", line)
	}

	now := time.Now().UTC()
	if _, err := claims.AcquireClaim(repo, "SUB-920", claims.ClaimOptions{
		SeatID: "alice", Harness: "claude-code", TTLSeconds: 1800, Offline: true, Now: now,
	}); err != nil {
		t.Fatalf("AcquireClaim SUB-920: %v", err)
	}
	if _, err := claims.AcquireClaim(repo, "SUB-921", claims.ClaimOptions{
		SeatID: "bob", Harness: "opencode", TTLSeconds: 1800, Offline: true, Now: now,
	}); err != nil {
		t.Fatalf("AcquireClaim SUB-921: %v", err)
	}
	// Expired claim SUB-922 must be omitted.
	if _, err := claims.AcquireClaim(repo, "SUB-922", claims.ClaimOptions{
		SeatID: "dave", Harness: "codex", TTLSeconds: 60, Offline: true, Now: now.Add(-5 * time.Minute),
	}); err != nil {
		t.Fatalf("AcquireClaim SUB-922: %v", err)
	}

	line := formatHandshakePeerClaimsLine(repo, "SUB-920")
	if strings.Contains(line, "SUB-920") || strings.Contains(line, "SUB-922") || !strings.Contains(line, "SUB-921") {
		t.Fatalf("expected line containing only peer SUB-921 (excluding active SUB-920 and expired SUB-922), got %q", line)
	}
}
