package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCleanroomDownstreamVectors_GitRefCoordinationBatchDAGAndSessionExport verifies
// symbolic $ref task batch compilation, multi-seat Git-ref claim/handoff/takeover over
// a shared bare remote, and RLVR/DPO session export.
func TestCleanroomDownstreamVectors_GitRefCoordinationBatchDAGAndSessionExport(t *testing.T) {
	useCompiledNomosInPath(t)
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_IN_TOOLCHAIN_GATE", "")

	verifyTaskBatchRefDAGAndCycleRejection(t)
	verifyDistributedGitRefClaimHandoffTakeover(t)
	verifySessionExportRLVRDataset(t)
}

func verifyTaskBatchRefDAGAndCycleRejection(t *testing.T) {
	t.Helper()
	repoDir := filepath.Join(t.TempDir(), "batch-dag-repo")
	seedCleanroomDualPlaneRepo(t, repoDir)
	if out, err := runCleanroomNomos(repoDir, nil, "init", "--worktrees", "-d", repoDir); err != nil {
		t.Fatalf("CDV-CRD-01: nomos init --worktrees failed: %v\n%s", err, out)
	}

	validBatch := `{
  "tasks": [
    {
      "ref": "spec",
      "plane": "intent",
      "title": "Specify billing contract",
      "scope": "intent/specs/billing.md",
      "acceptance_criteria": ["NCTE-100 compliant spec"],
      "verify_cmd": "nomos verify"
    },
    {
      "ref": "impl",
      "plane": "substrate",
      "title": "Implement billing handler",
      "scope": "substrate/src/billing.py",
      "acceptance_criteria": ["Handler matches spec"],
      "verify_cmd": "nomos verify",
      "depends_on": ["$spec"],
      "twin_of": "$spec"
    }
  ]
}`
	batchPath := filepath.Join(t.TempDir(), "batch.json")
	writeRawFile(t, batchPath, validBatch)
	out, err := runCleanroomNomos(repoDir, nil, "task", "batch", "-F", batchPath, "--json")
	if err != nil || !strings.Contains(out, "INT-1") || !strings.Contains(out, "SUB-1") {
		t.Fatalf("CDV-CRD-01: nomos task batch failed: err=%v out=%s", err, out)
	}

	dagOut, dErr := runCleanroomNomos(repoDir, nil, "task", "dag", "--json")
	if dErr != nil || !strings.Contains(dagOut, "INT-1") {
		t.Fatalf("CDV-CRD-01: nomos task dag --json failed or omitted root INT-1: err=%v out=%s", dErr, dagOut)
	}

	cyclicBatch := `{
  "tasks": [
    {"ref": "a", "plane": "substrate", "title": "Cycle A", "scope": "a.py", "acceptance_criteria": ["a"], "verify_cmd": "nomos verify", "depends_on": ["$b"]},
    {"ref": "b", "plane": "substrate", "title": "Cycle B", "scope": "b.py", "acceptance_criteria": ["b"], "verify_cmd": "nomos verify", "depends_on": ["$a"]}
  ]
}`
	cyclicPath := filepath.Join(t.TempDir(), "cyclic.json")
	writeRawFile(t, cyclicPath, cyclicBatch)
	if cOut, cErr := runCleanroomNomos(repoDir, nil, "task", "batch", "-F", cyclicPath, "--json"); cErr == nil {
		t.Fatalf("CDV-CRD-01: expected cyclic batch manifest to fail closed, got: %s", cOut)
	}
}

func verifyDistributedGitRefClaimHandoffTakeover(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	originDir := filepath.Join(root, "origin.git")
	seatA := filepath.Join(root, "seat-a")
	seatB := filepath.Join(root, "seat-b")
	if err := os.MkdirAll(originDir, 0755); err != nil {
		t.Fatalf("mkdir origin: %v", err)
	}
	runCleanroomGit(t, originDir, "init", "--bare")

	seedCleanroomDualPlaneRepo(t, seatA)
	runCleanroomGit(t, seatA, "remote", "add", "origin", originDir)
	if out, err := runCleanroomNomos(seatA, nil, "init", "--worktrees", "-d", seatA); err != nil {
		t.Fatalf("CDV-CRD-02: seatA init failed: %v\n%s", err, out)
	}
	if st := strings.TrimSpace(runCleanroomGit(t, seatA, "status", "--porcelain")); st != "" {
		runCleanroomGit(t, seatA, "add", ".")
		runCleanroomGit(t, seatA, "commit", "--no-verify", "-m", "chore: commit nomos governance")
	}
	runCleanroomGit(t, seatA, "push", "-u", "origin", "main")
	runCleanroomGit(t, root, "clone", originDir, seatB)
	runCleanroomGit(t, seatB, "config", "user.email", "seatb@v448.local")
	runCleanroomGit(t, seatB, "config", "user.name", "Seat B")

	envA := map[string]string{"NOMOS_HOME": filepath.Join(root, "home-a")}
	envB := map[string]string{"NOMOS_HOME": filepath.Join(root, "home-b")}

	if out, err := runCleanroomNomos(seatA, envA, "task", "chore", "Distributed handoff task"); err != nil {
		t.Fatalf("CDV-CRD-02: seatA task chore failed: %v\n%s", err, out)
	}
	if out, err := runCleanroomNomos(seatA, envA, "task", "claim", "SUB-1", "--seat", "seat-a", "--harness", "claude", "--json"); err != nil {
		t.Fatalf("CDV-CRD-02: seatA task claim failed: %v\n%s", err, out)
	}

	wtA := filepath.Join(seatA, "worktrees", "seat-a-SUB-1")
	writeRawFile(t, filepath.Join(wtA, "substrate", "src", "handoff_wip.py"), "\"\"\"Handoff WIP.\"\"\"\n\ndef pending_val() -> int:\n    \"\"\"Return 7.\"\"\"\n    return 7\n")

	if out, err := runCleanroomNomos(seatA, envA, "task", "handoff", "SUB-1", "--seat", "seat-a", "--harness", "claude", "--diagnostics", "parser boundary check", "--hypothesis", "clamp index", "--json"); err != nil {
		t.Fatalf("CDV-CRD-02: seatA task handoff failed: %v\n%s", err, out)
	}
	refsOut := runCleanroomGit(t, originDir, "for-each-ref", "refs/nomos/")
	if !strings.Contains(refsOut, "refs/nomos/claims/SUB-1") || !strings.Contains(refsOut, "refs/nomos/handoffs/SUB-1") {
		t.Fatalf("CDV-CRD-02: origin missing refs/nomos claim/handoff refs:\n%s", refsOut)
	}

	if out, err := runCleanroomNomos(seatB, envB, "task", "takeover", "SUB-1", "--seat", "seat-b", "--harness", "codex", "--json"); err != nil {
		t.Fatalf("CDV-CRD-02: seatB task takeover failed: %v\n%s", err, out)
	}
	wtB := filepath.Join(seatB, "worktrees", "seat-b-SUB-1")
	if _, err := os.Stat(filepath.Join(wtB, "substrate", "src", "handoff_wip.py")); err != nil {
		t.Fatalf("CDV-CRD-02: seatB takeover failed to hydrate handoff_wip.py: %v", err)
	}

	// Verify live claim requires --force --reason to override from another seat.
	if out, err := runCleanroomNomos(seatA, envA, "task", "takeover", "SUB-1", "--seat", "seat-a", "--json"); err == nil {
		t.Fatalf("CDV-CRD-02: expected non-force takeover of live seat-b claim to fail closed: %s", out)
	}
	if out, err := runCleanroomNomos(seatA, envA, "task", "takeover", "SUB-1", "--seat", "seat-a", "--force", "--reason", "seat-b container recycled", "--json"); err != nil {
		t.Fatalf("CDV-CRD-02: --force --reason takeover failed: %v\n%s", err, out)
	}
}

func verifySessionExportRLVRDataset(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	brainDir := filepath.Join(root, "brain")
	convDir := filepath.Join(brainDir, "11111111-2222-3333-4444-555555555555")
	repoDir := filepath.Join(root, "session-export-repo")
	seedCleanroomDualPlaneRepo(t, repoDir)
	if out, err := runCleanroomNomos(repoDir, nil, "init", "--worktrees", "-d", repoDir); err != nil {
		t.Fatalf("CDV-CRD-03: init failed: %v\n%s", err, out)
	}

	meta := `{"summary":"Verify session export trajectory","createdAt":"2026-12-15T12:00:00Z","updatedAt":"2026-12-15T12:05:00Z","workspacePaths":[` + mustQuoteJSON(repoDir) + `]}`
	writeRawFile(t, filepath.Join(convDir, "metadata.json"), meta)
	logLine := `{"stepIdx":1,"type":"tool_call","toolCall":{"name":"run_command","args":{"CommandLine":"nomos verify"}}}` + "\n"
	writeRawFile(t, filepath.Join(convDir, "trajectory.jsonl"), logLine)

	out, err := runCleanroomNomos(repoDir, nil, "session", "export", "--brain", brainDir, "--root", repoDir, "--limit", "5", "--json")
	if err != nil {
		t.Fatalf("CDV-CRD-03: nomos session export --json failed: %v\n%s", err, out)
	}
	var parsed any
	if uErr := json.Unmarshal([]byte(out), &parsed); uErr != nil {
		t.Fatalf("CDV-CRD-03: session export emitted invalid JSON (%v):\n%s", uErr, out)
	}
}

func mustQuoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
