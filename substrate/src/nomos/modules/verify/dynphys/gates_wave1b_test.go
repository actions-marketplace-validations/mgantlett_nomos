package dynphys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// TestLoopAmplificationGate_StrictAndRatchet verifies direct/transitive loop amplification fail-closed and brownfield ratcheting (@verifies TC-DOD-12).
func TestLoopAmplificationGate_StrictAndRatchet(t *testing.T) {
	dir := t.TempDir()
	badGo := "package svc\nfunc run(ids []string) {\n\tfor _, id := range ids {\n\t\tloadOne(id)\n\t}\n}\nfunc loadOne(id string) { db.QueryRow(\"SELECT 1\", id) }\n"
	writeTestFile(t, filepath.Join(dir, "svc.go"), badGo)
	gate := &LoopAmplificationGate{}
	ctx := &vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true}
	res, err := gate.Evaluate(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Passed || res.ProbeID != "loop_amplification" || !strings.Contains(res.Remedy, "hoist invariant") {
		t.Fatalf("expected loop_amplification failure with remedy, got %+v", res)
	}

	// Clean workspace passes cleanly.
	cleanDir := t.TempDir()
	writeTestFile(t, filepath.Join(cleanDir, "clean.go"), "package clean\nfunc add(a, b int) int { return a + b }\n")
	cleanRes, cErr := gate.Evaluate(&vscope.VerifyContext{RepoRoot: cleanDir, WorktreePath: cleanDir, AllFiles: true})
	if cErr != nil || !cleanRes.Passed {
		t.Fatalf("expected clean pass, got res=%+v err=%v", cleanRes, cErr)
	}

	// Brownfield ratchet grandfathers legacy baseline finding while blocking net-new ones.
	ratchetDir := initBrownfieldGitRepo(t, "svc.go", badGo)
	writeTestFile(t, filepath.Join(ratchetDir, "svc.go"), badGo+"\nfunc ok() int { return 1 }\n")
	rCtx := &vscope.VerifyContext{RepoRoot: ratchetDir, WorktreePath: ratchetDir}
	rRes, rErr := gate.Evaluate(rCtx)
	if rErr != nil || !rRes.Passed {
		t.Fatalf("expected grandfathered legacy finding to pass under brownfield ratchet, got res=%+v err=%v", rRes, rErr)
	}
	writeTestFile(t, filepath.Join(ratchetDir, "svc.go"), badGo+"\nfunc netNew(xs []string) {\n\tfor _, x := range xs {\n\t\t_ = regexp.MustCompile(x)\n\t}\n}\n")
	nRes, nErr := gate.Evaluate(rCtx)
	if nErr != nil || nRes.Passed {
		t.Fatalf("expected net-new loop amplification to fail under brownfield ratchet, got res=%+v err=%v", nRes, nErr)
	}
}

// TestStateEntropyGate_StrictAndRatchet verifies lifecycle boolean clusters, nullable outcome soup, and brownfield ratcheting (@verifies TC-DOD-13).
func TestStateEntropyGate_StrictAndRatchet(t *testing.T) {
	dir := t.TempDir()
	badTS := "export interface FetchOptions {\n  data: string | null;\n  error: Error | null;\n  isLoading: boolean;\n}\n"
	writeTestFile(t, filepath.Join(dir, "state.ts"), badTS)
	gate := &StateEntropyGate{}
	res, err := gate.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Passed || res.ProbeID != "state_entropy" || !strings.Contains(res.Remedy, "discriminated state enum") {
		t.Fatalf("expected state_entropy failure with remedy, got %+v", res)
	}

	// Brownfield ratchet grandfathers existing state soup and catches net-new type.
	ratchetDir := initBrownfieldGitRepo(t, "state.ts", badTS)
	writeTestFile(t, filepath.Join(ratchetDir, "state.ts"), badTS+"\nexport const version = 1;\n")
	rCtx := &vscope.VerifyContext{RepoRoot: ratchetDir, WorktreePath: ratchetDir}
	if rRes, rErr := gate.Evaluate(rCtx); rErr != nil || !rRes.Passed {
		t.Fatalf("expected grandfathered state soup to pass, got res=%+v err=%v", rRes, rErr)
	}
	writeTestFile(t, filepath.Join(ratchetDir, "state.ts"), badTS+"\nexport interface JobConfig {\n  isPending: boolean;\n  isRunning: boolean;\n  isFailed: boolean;\n}\n")
	if nRes, nErr := gate.Evaluate(rCtx); nErr != nil || nRes.Passed {
		t.Fatalf("expected net-new state soup to fail, got res=%+v err=%v", nRes, nErr)
	}
}

// TestUnstuffedEvaluators_CleanPass verifies EvaluatePackageMass, EvaluateStructuralClones, and EvaluateDesignSlop helpers.
func TestUnstuffedEvaluators_CleanPass(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "ok.go"), "package ok\n// Add sums two integers.\nfunc Add(a, b int) int { return a + b }\n")
	ctx := &vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true}
	if r, err := EvaluatePackageMass(ctx, "Package Mass & Cohesion Invariant"); err != nil || !r.Passed {
		t.Fatalf("expected PackageMass pass, got r=%+v err=%v", r, err)
	}
	if r, err := EvaluateStructuralClones(ctx, "Structural Clone Singularity Invariant"); err != nil || !r.Passed {
		t.Fatalf("expected StructuralClones pass, got r=%+v err=%v", r, err)
	}
	if r, err := EvaluateDesignSlop(ctx, "Polyglot Design-Slop & Wrapper Invariant"); err != nil || !r.Passed {
		t.Fatalf("expected DesignSlop pass, got r=%+v err=%v", r, err)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func initBrownfieldGitRepo(t *testing.T, relFile, content string) string {
	t.Helper()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    strict_mode: false\n    ratchet_mode: standard\n    verify_scope: diff\n")
	writeTestFile(t, filepath.Join(dir, relFile), content)
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test User"},
		{"add", "."},
		{"commit", "-m", "baseline"},
	} {
		cmd := workspace.SafeGitCommand(dir, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	return dir
}
