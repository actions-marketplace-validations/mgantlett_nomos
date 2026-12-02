package claims

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func TestHandoffAndRemoteTakeoverHydratesWIP(t *testing.T) {
	bare, seatA, seatB := setupBareRemoteWithTwoSeats(t)
	t0 := time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC)

	if _, err := AcquireClaim(seatA, "SUB-601", ClaimOptions{SeatID: "alice", Harness: "claude-code", Now: t0}); err != nil {
		t.Fatalf("seatA AcquireClaim failed: %v", err)
	}

	// Create a worktree on seatA with dirty WIP state.
	mgrA, err := workspace.NewManager(seatA)
	if err != nil {
		t.Fatalf("NewManager seatA: %v", err)
	}
	wtA, err := mgrA.CreateWorktree("SUB-601")
	if err != nil {
		t.Fatalf("CreateWorktree seatA: %v", err)
	}
	wipContent := "package wip\n// partial work handed off\n"
	if wErr := os.WriteFile(filepath.Join(wtA, "wip_notes.go"), []byte(wipContent), 0644); wErr != nil {
		t.Fatalf("write WIP: %v", wErr)
	}

	handed, err := HandoffClaim(seatA, wtA, "SUB-601", HandoffOptions{
		SeatID:              "alice",
		Harness:             "claude-code",
		Diagnostics:         []string{"store.go:42 missing nil guard"},
		Hypotheses:          []string{"tried inline cache; failed CAS race"},
		RemainingStepBudget: 37,
		Now:                 t0.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("HandoffClaim failed: %v", err)
	}
	if handed.Status != ClaimStatusHandedOff || handed.Handoff == nil || handed.Handoff.RemainingStepBudget != 37 {
		t.Fatalf("unexpected handed envelope: %+v", handed)
	}

	// Ensure feature/SUB-601 branch was NOT pushed to bare remote (only refs/nomos/handoffs/*).
	remoteHeads, _ := workspace.SafeGitCommand(bare, "for-each-ref", "refs/heads/").Output()
	if strings.Contains(string(remoteHeads), "feature/SUB-601") {
		t.Fatalf("expected feature/SUB-601 NOT to be pushed to bare remote, got %s", string(remoteHeads))
	}

	// Seat B takes over from a separate clone/harness and receives restored WIP commit SHA + capsule.
	res, err := TakeoverClaim(seatB, "SUB-601", TakeoverOptions{
		SeatID:  "bob",
		Harness: "opencode",
		Now:     t0.Add(3 * time.Minute),
	})
	if err != nil {
		t.Fatalf("TakeoverClaim failed: %v", err)
	}
	if res.Forced || res.Envelope.SeatID != "bob" || res.Envelope.Harness != "opencode" || res.RestoredCommitSHA == "" {
		t.Fatalf("unexpected TakeoverResult: %+v", res)
	}
	if res.PreviousHandoff == nil || len(res.PreviousHandoff.LastVerifyDiagnostics) != 1 {
		t.Fatalf("expected PreviousHandoff diagnostics, got %+v", res.PreviousHandoff)
	}
	blobOut, err := workspace.SafeGitCommand(seatB, "show", res.RestoredCommitSHA+":wip_notes.go").Output()
	if err != nil || string(blobOut) != wipContent {
		t.Fatalf("expected restored WIP file on seatB, got %q err=%v", string(blobOut), err)
	}
}

func TestTakeoverRejectsLiveLeaseAndAuditsForce(t *testing.T) {
	_, seatA, seatB := setupBareRemoteWithTwoSeats(t)
	t0 := time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC)

	if _, err := AcquireClaim(seatA, "SUB-602", ClaimOptions{SeatID: "alice", TTLSeconds: 1800, Now: t0}); err != nil {
		t.Fatalf("AcquireClaim failed: %v", err)
	}
	if _, err := TakeoverClaim(seatB, "SUB-602", TakeoverOptions{SeatID: "bob", Now: t0.Add(1 * time.Minute)}); err == nil || !strings.Contains(err.Error(), "ERR_CLAIM_ACTIVE") {
		t.Fatalf("expected ERR_CLAIM_ACTIVE on live lease takeover, got %v", err)
	}
	if _, err := TakeoverClaim(seatB, "SUB-602", TakeoverOptions{SeatID: "bob", Force: true, Now: t0.Add(1 * time.Minute)}); err == nil {
		t.Fatalf("expected --force without --reason to fail closed")
	}
	res, err := TakeoverClaim(seatB, "SUB-602", TakeoverOptions{
		SeatID:  "bob",
		Harness: "codex",
		Force:   true,
		Reason:  "sandbox crashed",
		Now:     t0.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("forced TakeoverClaim failed: %v", err)
	}
	if !res.Forced || res.Envelope.ForcedBy != "bob" || res.Envelope.PreviousHolder != "alice" || res.Envelope.ForceReason != "sandbox crashed" {
		t.Fatalf("expected forced audit metadata, got %+v", res.Envelope)
	}
}

func TestTakeoverAllowsExpiredLeaseAndOffline(t *testing.T) {
	repo := workspace.InitHermeticGitRepo(t)
	t0 := time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC)

	if _, err := AcquireClaim(repo, "SUB-603", ClaimOptions{SeatID: "alice", TTLSeconds: 120, Offline: true, Now: t0}); err != nil {
		t.Fatalf("offline AcquireClaim failed: %v", err)
	}
	res, err := TakeoverClaim(repo, "SUB-603", TakeoverOptions{
		SeatID:  "bob",
		Harness: "agy-ide",
		Offline: true,
		Now:     t0.Add(180 * time.Second),
	})
	if err != nil || res.Forced || res.Envelope.SeatID != "bob" {
		t.Fatalf("expected expired offline takeover to succeed, got res=%+v err=%v", res, err)
	}
	if _, err := HandoffClaim(repo, repo, "SUB-603", HandoffOptions{SeatID: "bob", Offline: true, Now: t0.Add(200 * time.Second)}); err != nil {
		t.Fatalf("offline HandoffClaim failed: %v", err)
	}
}
