package claims

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func setupBareRemoteWithTwoSeats(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "remote.git")
	if out, err := workspace.RunSafeGit(root, "init", "--bare", bare); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
	}
	seed := workspace.InitHermeticGitRepo(t)
	if out, err := workspace.RunSafeGit(seed, "remote", "add", "origin", bare); err != nil {
		t.Fatalf("remote add failed: %v\n%s", err, string(out))
	}
	if out, err := workspace.RunSafeGit(seed, "push", "origin", "HEAD:main"); err != nil {
		t.Fatalf("initial push failed: %v\n%s", err, string(out))
	}

	seatA := filepath.Join(root, "seat-a")
	seatB := filepath.Join(root, "seat-b")
	for _, pair := range [][2]string{{seatA, "alice"}, {seatB, "bob"}} {
		if out, err := workspace.RunSafeGit(root, "clone", "--branch", "main", bare, pair[0]); err != nil {
			t.Fatalf("clone %s failed: %v\n%s", pair[1], err, string(out))
		}
		_, _ = workspace.RunSafeGit(pair[0], "config", "user.name", pair[1])
		_, _ = workspace.RunSafeGit(pair[0], "config", "user.email", pair[1]+"@example.com")
	}
	return bare, seatA, seatB
}

func TestClaimLifecycleAcquireRenewListRelease(t *testing.T) {
	_, seatA, seatB := setupBareRemoteWithTwoSeats(t)
	t0 := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

	env, err := AcquireClaim(seatA, "SUB-101", ClaimOptions{
		SeatID:       "alice",
		Harness:      "claude-code",
		ScopePaths:   []string{"substrate/cli/cmd_task.go"},
		ScopeSymbols: []string{"NewTaskCmd"},
		TTLSeconds:   1800,
		CapBACDigest: "cap_digest_abc",
		Now:          t0,
	})
	if err != nil {
		t.Fatalf("AcquireClaim failed: %v", err)
	}
	if env.TaskKey != "SUB-101" || env.Status != ClaimStatusActive || env.SeatID != "alice" {
		t.Fatalf("unexpected ClaimEnvelope: %+v", env)
	}

	if fErr := FetchClaims(seatB, "origin", DefaultFetchTimeout); fErr != nil {
		t.Fatalf("FetchClaims failed: %v", fErr)
	}
	listed, err := ListLocalClaims(seatB)
	if err != nil || len(listed) != 1 || listed[0].TaskKey != "SUB-101" {
		t.Fatalf("expected seatB to observe 1 claim for SUB-101, got %+v err=%v", listed, err)
	}

	t1 := t0.Add(5 * time.Minute)
	renewed, err := RenewClaim(seatA, "SUB-101", ClaimOptions{
		SeatID:       "alice",
		Harness:      "claude-code",
		ScopePaths:   []string{"substrate/cli/cmd_task_lifecycle.go"},
		ScopeSymbols: []string{"runTaskStartWithOptions"},
		Now:          t1,
	})
	if err != nil {
		t.Fatalf("RenewClaim failed: %v", err)
	}
	if renewed.HeartbeatAt != t1.Format(time.RFC3339) || len(renewed.ScopePaths) != 2 || len(renewed.ScopeSymbols) != 2 {
		t.Fatalf("unexpected renewed claim: %+v", renewed)
	}

	if err := ReleaseClaim(seatA, "SUB-101", "origin", false); err != nil {
		t.Fatalf("ReleaseClaim failed: %v", err)
	}
	if fErr := FetchClaims(seatB, "origin", DefaultFetchTimeout); fErr != nil {
		t.Fatalf("FetchClaims post-release failed: %v", fErr)
	}
	listedAfter, _ := ListLocalClaims(seatB)
	if len(listedAfter) != 0 {
		t.Fatalf("expected 0 claims after release, got %+v", listedAfter)
	}
}

func TestClaimConcurrentCASConflictFailsClosed(t *testing.T) {
	bare, seatA, seatB := setupBareRemoteWithTwoSeats(t)
	seatC := filepath.Join(filepath.Dir(seatA), "seat-c")
	if out, err := workspace.RunSafeGit(filepath.Dir(seatA), "clone", "--branch", "main", bare, seatC); err != nil {
		t.Fatalf("clone seatC failed: %v\n%s", err, string(out))
	}
	t0 := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

	if _, err := AcquireClaim(seatA, "SUB-202", ClaimOptions{SeatID: "alice", Now: t0}); err != nil {
		t.Fatalf("seatA AcquireClaim failed: %v", err)
	}

	// Seat B attempts online claim after Seat A already holds active lease -> fails closed.
	if _, err := AcquireClaim(seatB, "SUB-202", ClaimOptions{SeatID: "bob", Now: t0.Add(1 * time.Minute)}); err == nil || !strings.Contains(err.Error(), "ERR_CLAIM_ACTIVE") {
		t.Fatalf("expected ERR_CLAIM_ACTIVE conflict for seatB, got %v", err)
	}

	// Simulate true concurrent CAS race on Seat C (stale local view before Seat A's push).
	raceEnv := buildClaimEnvelope(seatC, "SUB-202", "charlie", nil, ClaimOptions{SeatID: "charlie", Now: t0}, t0)
	if err := persistClaimCAS(seatC, ClaimRefName("SUB-202"), raceEnv, "", ClaimOptions{Remote: "origin"}); err == nil || !strings.Contains(err.Error(), "ERR_CLAIM_CONFLICT: remote CAS") {
		t.Fatalf("expected ERR_CLAIM_CONFLICT: remote CAS on concurrent CAS push, got %v", err)
	}
	if localAfter, oidAfter, _ := ReadLocalClaim(seatC, "SUB-202"); localAfter != nil || oidAfter != "" {
		t.Fatalf("expected clean local ref rollback on CAS failure, got env=%+v oid=%q", localAfter, oidAfter)
	}
}

func TestClaimPathScrubbingLaw5(t *testing.T) {
	repoRoot := t.TempDir()
	externalRoot := t.TempDir()
	insideAbs := filepath.Join(repoRoot, "substrate", "cli", "cmd_task.go")
	outsideAbs := filepath.Join(externalRoot, "secret", "private.go")

	scrubbed := ScrubScopePaths(repoRoot, []string{
		insideAbs,
		"./substrate/cli/cmd_task.go",
		outsideAbs,
		"../escape/file.go",
		"intent/architecture/specs/task_lifecycle_cli_spec.md",
	})
	if len(scrubbed) != 2 {
		t.Fatalf("expected 2 scrubbed paths, got %v", scrubbed)
	}
	for _, p := range scrubbed {
		if filepath.IsAbs(p) || strings.Contains(p, externalRoot) || strings.Contains(p, repoRoot) {
			t.Fatalf("Law 5 leak detected in scrubbed path: %q", p)
		}
	}
}

func TestClaimTTLExpiryAndOfflineMode(t *testing.T) {
	repo := workspace.InitHermeticGitRepo(t)
	t0 := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

	env, err := AcquireClaim(repo, "SUB-303", ClaimOptions{
		SeatID:     "alice",
		TTLSeconds: 120,
		Offline:    true,
		Now:        t0,
	})
	if err != nil {
		t.Fatalf("offline AcquireClaim failed: %v", err)
	}
	if env.IsExpired(t0.Add(60 * time.Second)) {
		t.Fatalf("expected claim to still be active at +60s")
	}
	if !env.IsExpired(t0.Add(180 * time.Second)) {
		t.Fatalf("expected claim to be expired at +180s")
	}

	// Expired claim can be reclaimed by bob offline.
	reclaimed, err := AcquireClaim(repo, "SUB-303", ClaimOptions{
		SeatID:     "bob",
		TTLSeconds: 120,
		Offline:    true,
		Now:        t0.Add(180 * time.Second),
	})
	if err != nil || reclaimed.SeatID != "bob" {
		t.Fatalf("expected expired claim reclaim by bob, got env=%+v err=%v", reclaimed, err)
	}
}

func TestAllocateDistributedNextKey(t *testing.T) {
	_, seatA, seatB := setupBareRemoteWithTwoSeats(t)
	t0 := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

	if _, err := AcquireClaim(seatA, "SUB-500", ClaimOptions{SeatID: "alice", Now: t0}); err != nil {
		t.Fatalf("AcquireClaim SUB-500 failed: %v", err)
	}
	nextKey, err := AllocateDistributedNextKey(seatB, "substrate", 10, "origin", false)
	if err != nil {
		t.Fatalf("AllocateDistributedNextKey failed: %v", err)
	}
	if nextKey != "SUB-501" {
		t.Fatalf("expected SUB-501 skipping remote SUB-500 claim, got %q", nextKey)
	}

	_ = os.Setenv("NOMOS_HARNESS", "opencode")
	defer os.Unsetenv("NOMOS_HARNESS")
	if got := ResolveHarnessIdentity(""); got != "opencode" {
		t.Fatalf("expected opencode harness identity, got %q", got)
	}
}
