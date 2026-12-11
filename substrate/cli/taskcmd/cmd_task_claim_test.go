package taskcmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task/claims"
)

func initDistributedTestRepos(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "remote.git")
	if out, err := workspace.RunSafeGit(root, "init", "--bare", bare); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, string(out))
	}
	seed := workspace.InitHermeticGitRepo(t)
	cfgYAML := "project: demo\ndefault_branch: main\ncoordination:\n  mode: distributed\n  remote: origin\n  claim_ttl_seconds: 900\n"
	if err := os.WriteFile(filepath.Join(seed, "nomos.yaml"), []byte(cfgYAML), 0644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	_, _ = workspace.RunSafeGit(seed, "add", "nomos.yaml")
	_, _ = workspace.RunSafeGit(seed, "commit", "-m", "chore: add distributed nomos.yaml")
	_, _ = workspace.RunSafeGit(seed, "remote", "add", "origin", bare)
	_, _ = workspace.RunSafeGit(seed, "push", "origin", "HEAD:main")

	seat := filepath.Join(root, "seat")
	if out, err := workspace.RunSafeGit(root, "clone", "--branch", "main", bare, seat); err != nil {
		t.Fatalf("clone: %v\n%s", err, string(out))
	}
	_, _ = workspace.RunSafeGit(seat, "config", "user.name", "seat-one")
	_, _ = workspace.RunSafeGit(seat, "config", "user.email", "seat1@example.com")
	return bare, seat
}

func TestTaskClaimCmd_AcquireListRenewRelease(t *testing.T) {
	_, seat := initDistributedTestRepos(t)
	origWD, _ := os.Getwd()
	if err := os.Chdir(seat); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var out bytes.Buffer
	if err := ExecuteTaskClaim(&out, []string{"SUB-77"}, TaskClaimOpts{
		Sync:    true,
		Paths:   []string{"substrate/cli/cmd_task.go"},
		Symbols: []string{"NewTaskCmd"},
		JSONOut: true,
	}); err != nil {
		t.Fatalf("acquire claim via CLI failed: %v", err)
	}
	var acquired claims.ClaimEnvelope
	if err := json.Unmarshal(out.Bytes(), &acquired); err != nil || acquired.TaskKey != "SUB-77" {
		t.Fatalf("unexpected JSON acquire output %q: err=%v", out.String(), err)
	}

	out.Reset()
	if err := ExecuteTaskClaim(&out, nil, TaskClaimOpts{List: true, Sync: true, JSONOut: true}); err != nil {
		t.Fatalf("list claims failed: %v", err)
	}
	var listed []claims.ClaimEnvelope
	if err := json.Unmarshal(out.Bytes(), &listed); err != nil || len(listed) != 1 || listed[0].TaskKey != "SUB-77" {
		t.Fatalf("unexpected list output %q: err=%v", out.String(), err)
	}

	out.Reset()
	if err := ExecuteTaskClaim(&out, []string{"SUB-77"}, TaskClaimOpts{Renew: true, Sync: true}); err != nil {
		t.Fatalf("renew claim failed: %v", err)
	}
	if !strings.Contains(out.String(), "Renewed") {
		t.Fatalf("expected Renewed output, got %q", out.String())
	}

	out.Reset()
	if err := ExecuteTaskClaim(&out, []string{"SUB-77"}, TaskClaimOpts{Release: true, Sync: true}); err != nil {
		t.Fatalf("release claim failed: %v", err)
	}
	if !strings.Contains(out.String(), "Released") {
		t.Fatalf("expected Released output, got %q", out.String())
	}
}

func TestAutoAcquireAndAllocateNextKeyDistributed(t *testing.T) {
	_, seat := initDistributedTestRepos(t)
	localRepo := workspace.InitHermeticGitRepo(t)
	rec := &task.TaskRecord{Key: "SUB-88", Plane: "substrate", ScopePaths: []string{"substrate/cli/"}}

	// Local mode is a strict no-op.
	if err := AutoAcquireDistributedClaim(localRepo, rec, false); err != nil {
		t.Fatalf("expected local mode AutoAcquireDistributedClaim no-op, got %v", err)
	}
	if env, _, _ := claims.ReadLocalClaim(localRepo, "SUB-88"); env != nil {
		t.Fatalf("expected zero claims created in local mode, got %+v", env)
	}

	// Distributed mode acquires CAS claim and raises AllocateNextKeyDistributed floor.
	if err := AutoAcquireDistributedClaim(seat, rec, false); err != nil {
		t.Fatalf("distributed AutoAcquireDistributedClaim failed: %v", err)
	}
	db, err := storage.OpenDB(filepath.Join(t.TempDir(), "tasks.db"))
	if err != nil {
		t.Fatalf("storage.OpenDB: %v", err)
	}
	defer db.Close()
	store := task.NewSQLiteTaskStore(db)

	nextKey, err := AllocateNextKeyDistributed(store, seat, "substrate", false)
	if err != nil || nextKey != "SUB-89" {
		t.Fatalf("expected SUB-89 above remote SUB-88 claim, got %q err=%v", nextKey, err)
	}
	AutoRenewDistributedClaim(seat, "SUB-88", []string{"substrate/cli/cmd_verify.go"})
	if err := AutoReleaseDistributedClaim(seat, "SUB-88", false); err != nil {
		t.Fatalf("AutoReleaseDistributedClaim failed: %v", err)
	}
}
