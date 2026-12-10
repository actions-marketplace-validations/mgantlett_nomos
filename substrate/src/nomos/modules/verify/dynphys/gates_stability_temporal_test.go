package dynphys

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// TestStabilityGradientGate_StrictCleanAndRatchet verifies directional stability-gradient enforcement and brownfield ratcheting (@verifies TC-DOD-16).
func TestStabilityGradientGate_StrictCleanAndRatchet(t *testing.T) {
	dir := t.TempDir()
	seedInvertedStabilityRepo(t, dir, true)
	gate := &StabilityGradientGate{}
	res, err := gate.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Passed || res.ProbeID != "stability_gradient" || !strings.Contains(res.Remedy, "interface") {
		t.Fatalf("expected stability_gradient failure with remedy, got %+v", res)
	}

	cleanDir := t.TempDir()
	seedInvertedStabilityRepo(t, cleanDir, false)
	if cRes, cErr := gate.Evaluate(&vscope.VerifyContext{RepoRoot: cleanDir, WorktreePath: cleanDir, AllFiles: true}); cErr != nil || !cRes.Passed {
		t.Fatalf("expected clean stability graph to pass, got res=%+v err=%v", cRes, cErr)
	}

	ratchetDir := t.TempDir()
	writeTestFile(t, filepath.Join(ratchetDir, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    strict_mode: false\n    ratchet_mode: standard\n    verify_scope: diff\n")
	seedInvertedStabilityRepo(t, ratchetDir, true)
	initGitCommitAll(t, ratchetDir, "seed baseline")
	writeTestFile(t, filepath.Join(ratchetDir, "core/extra.go"), "package core\nfunc Helper() int { return 1 }\n")
	if rRes, rErr := gate.Evaluate(&vscope.VerifyContext{RepoRoot: ratchetDir, WorktreePath: ratchetDir}); rErr != nil || !rRes.Passed {
		t.Fatalf("expected grandfathered stability inversion to pass brownfield ratchet, got res=%+v err=%v", rRes, rErr)
	}
}

// TestTemporalCompatGate_BreakingRemovalAndSpecApproval verifies local Git t-1 -> t wire compatibility and INT-* spec authorization (@verifies TC-DOD-17).
func TestTemporalCompatGate_BreakingRemovalAndSpecApproval(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "api/dto.go"), "package api\ntype Receipt struct {\n\tID string `json:\"id\"`\n\tToken string `json:\"token\"`\n}\n")
	initGitCommitAll(t, dir, "base api")

	writeTestFile(t, filepath.Join(dir, "api/dto.go"), "package api\ntype Receipt struct {\n\tID string `json:\"id\"`\n}\n")
	gate := &TemporalCompatGate{}
	res, err := gate.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Passed || res.ProbeID != "temporal_compat" || !strings.Contains(res.Message, "token") {
		t.Fatalf("expected temporal_compat failure on unapproved JSON key removal, got %+v", res)
	}

	if bRes, bErr := gate.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, IsBaseline: true}); bErr != nil || !bRes.Passed {
		t.Fatalf("expected baseline mode to pass cleanly, got res=%+v err=%v", bRes, bErr)
	}

	writeTestFile(t, filepath.Join(dir, "intent/api_spec.md"), "# API Spec\nRemoved legacy token wire key.\n")
	if out, aErr := workspace.SafeGitCommand(dir, "add", "intent/api_spec.md").CombinedOutput(); aErr != nil {
		t.Fatalf("git add intent/api_spec.md failed: %v (%s)", aErr, string(out))
	}
	if sRes, sErr := gate.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true}); sErr != nil || !sRes.Passed {
		t.Fatalf("expected INT-* spec update to authorize breaking change, got res=%+v err=%v", sRes, sErr)
	}
}

func seedInvertedStabilityRepo(t *testing.T, dir string, invert bool) {
	t.Helper()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module example.com/demo\n\ngo 1.24\n")
	coreSrc := "package core\nfunc Base() int { return 1 }\n"
	if invert {
		coreSrc = "package core\nimport \"example.com/demo/leaf\"\nfunc Base() int { return leaf.Run() }\n"
	}
	writeTestFile(t, filepath.Join(dir, "core/core.go"), coreSrc)
	for _, caller := range []string{"c1", "c2", "c3", "c4", "c5"} {
		writeTestFile(t, filepath.Join(dir, caller, caller+".go"), "package "+caller+"\nimport \"example.com/demo/core\"\nfunc Use() int { return core.Base() }\n")
	}
	for _, dep := range []string{"d1", "d2", "d3", "d4"} {
		writeTestFile(t, filepath.Join(dir, dep, dep+".go"), "package "+dep+"\nfunc Val() int { return 1 }\n")
	}
	writeTestFile(t, filepath.Join(dir, "leaf/leaf.go"), "package leaf\nimport (\n\t\"example.com/demo/d1\"\n\t\"example.com/demo/d2\"\n\t\"example.com/demo/d3\"\n\t\"example.com/demo/d4\"\n)\nfunc Run() int { return d1.Val() + d2.Val() + d3.Val() + d4.Val() }\n")
}

func initGitCommitAll(t *testing.T, dir, msg string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@nomos.local"},
		{"config", "user.name", "Nomos Test"},
		{"add", "."},
		{"commit", "-m", msg},
	} {
		cmd := workspace.SafeGitCommand(dir, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
}
