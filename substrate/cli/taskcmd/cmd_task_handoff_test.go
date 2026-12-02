package taskcmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task/claims"
)

func TestTaskHandoffAndTakeoverCLI_CrossSeatHydration(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	bare, seatA := initDistributedTestRepos(t)
	root := filepath.Dir(seatA)
	seatB := filepath.Join(root, "seat-b")
	if out, err := workspace.RunSafeGit(root, "clone", "--branch", "main", bare, seatB); err != nil {
		t.Fatalf("clone seatB: %v\n%s", err, string(out))
	}
	if out, err := workspace.RunSafeGit(seatB, "config", "user.name", "seat-two"); err != nil {
		t.Fatalf("config user.name: %v\n%s", err, string(out))
	}
	if out, err := workspace.RunSafeGit(seatB, "config", "user.email", "seat2@example.com"); err != nil {
		t.Fatalf("config user.email: %v\n%s", err, string(out))
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origWD); chErr != nil {
			t.Errorf("restore cwd: %v", chErr)
		}
	}()

	// Seat A claims SUB-91, creates worktree + dirty WIP file, and hands off via CLI.
	if err := os.Chdir(seatA); err != nil {
		t.Fatalf("Chdir seatA: %v", err)
	}
	var buf bytes.Buffer
	if err := ExecuteTaskClaim(&buf, []string{"SUB-91"}, TaskClaimOpts{Sync: true, Harness: "claude-code"}); err != nil {
		t.Fatalf("seatA claim failed: %v", err)
	}
	mgrA, err := workspace.NewManager(seatA)
	if err != nil {
		t.Fatalf("NewManager seatA: %v", err)
	}
	wtA, err := mgrA.CreateWorktree("SUB-91")
	if err != nil {
		t.Fatalf("CreateWorktree seatA: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtA, "handoff_check.txt"), []byte("wip-payload\n"), 0644); err != nil {
		t.Fatalf("write WIP: %v", err)
	}

	buf.Reset()
	if err := ExecuteTaskHandoff(&buf, "SUB-91", TaskHandoffOpts{
		Diagnostics: []string{"claim_test.go:12 fail"},
		Hypotheses:  []string{"retry lease CAS"},
		Harness:     "claude-code",
		JSONOut:     true,
	}); err != nil {
		t.Fatalf("ExecuteTaskHandoff failed: %v", err)
	}
	var env claims.ClaimEnvelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil || env.Status != claims.ClaimStatusHandedOff {
		t.Fatalf("unexpected handoff JSON %q: err=%v", buf.String(), err)
	}

	// Seat B takes over SUB-91 via CLI and receives hydrated worktree with handoff_check.txt.
	if err := os.Chdir(seatB); err != nil {
		t.Fatalf("Chdir seatB: %v", err)
	}
	buf.Reset()
	if err := ExecuteTaskTakeover(&buf, "SUB-91", TaskTakeoverOpts{Harness: "opencode", JSONOut: true}); err != nil {
		t.Fatalf("ExecuteTaskTakeover failed: %v", err)
	}
	var res claims.TakeoverResult
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil || res.Envelope == nil || res.Envelope.Harness != "opencode" {
		t.Fatalf("unexpected takeover JSON %q: err=%v", buf.String(), err)
	}
	mgrB, err := workspace.NewManager(seatB)
	if err != nil {
		t.Fatalf("NewManager seatB: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(mgrB.WorktreePath("SUB-91"), "handoff_check.txt"))
	if err != nil || strings.TrimSpace(string(got)) != "wip-payload" {
		t.Fatalf("expected hydrated WIP file in seatB worktree, got %q err=%v", string(got), err)
	}
}
