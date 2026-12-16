package dynphys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func TestInterprocGatesEvaluatePassAndFail(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	mustWrite("pkg/svc/leak.go", `package svc
import "os"
func BadOpen(p string) { f, _ := os.Open(p); _ = f }
`)
	mustWrite("pkg/svc/retry.go", `package svc
import "net/http"
func BadRetry(u string) {
	for attempt := 0; attempt < 4; attempt++ {
		resp, err := http.Get(u)
		if err == nil { _ = resp.Body.Close(); return }
	}
}
`)
	mustWrite("pkg/svc/race.go", `package svc
func BadRace() {
	m := map[string]int{}
	go func() { m["k"] = 1 }()
}
`)
	ctx := &vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, TaskID: "SUB-4433", Phase: "REVIEW", AllFiles: true}
	for _, tc := range []struct {
		gate    vscope.Gate
		wantID  string
		wantFai bool
	}{
		{&CallEffectCausalityGate{}, "call_effect_causality", false},
		{&ResourceLifecycleGate{}, "resource_lifecycle", true},
		{&RetryIdempotencyGate{}, "retry_idempotency", true},
		{&WireConservationGate{}, "wire_conservation", false},
		{&ClosureRaceSafetyGate{}, "closure_race_safety", true},
		{&TestOracleSignalGate{}, "test_oracle_signal", false},
	} {
		res, err := tc.gate.Evaluate(ctx)
		if err != nil {
			t.Fatalf("%s error: %v", tc.wantID, err)
		}
		if res.ProbeID != tc.wantID {
			t.Fatalf("expected ProbeID %s, got %s", tc.wantID, res.ProbeID)
		}
		if res.Passed == tc.wantFai {
			t.Fatalf("%s expected fail=%v, got passed=%v msg=%s", tc.wantID, tc.wantFai, res.Passed, res.Message)
		}
	}
}

func TestCallEffectCausalityGate_CalleeMutationFailsClosedOnUntouchedCaller(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    strict_mode: true\n    verify_scope: diff\n")
	writeTestFile(t, filepath.Join(dir, "pkg/caller/report.go"), "package caller\nimport \"demo/pkg/mem\"\nfunc ReportFailures(xs []string) {\n\tfor _, x := range xs {\n\t\tmem.RecordShieldEvent(x)\n\t}\n}\n")
	writeTestFile(t, filepath.Join(dir, "pkg/mem/shield.go"), "package mem\nfunc RecordShieldEvent(x string) { _ = x }\n")
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test User"},
		{"add", "."},
		{"commit", "-m", "baseline"},
	} {
		if out, err := workspace.SafeGitCommand(dir, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	// Mutate callee and add a brand-new SQL sink helper without touching pkg/caller/report.go.
	writeTestFile(t, filepath.Join(dir, "pkg/mem/shield.go"), "package mem\nfunc RecordShieldEvent(x string) { RecordShieldEventForAgent(x) }\n")
	writeTestFile(t, filepath.Join(dir, "pkg/mem/shield_agents.go"), "package mem\nimport \"database/sql\"\ntype Store struct { db *sql.DB }\nfunc RecordShieldEventForAgent(x string) { var s *Store; _, _ = s.db.Exec(\"INSERT INTO shield_events VALUES (?)\", x) }\n")

	ctx := &vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, TaskID: "SUB-99", Phase: "REVIEW"}
	scope, scoped := vscope.ResolveDiffScope(ctx, dir, dir)
	if !scoped || scope["pkg/caller/report.go"] || !scope["pkg/mem/shield.go"] || !scope["pkg/mem/shield_agents.go"] {
		t.Fatalf("unexpected diff scope: scoped=%v scope=%v", scoped, scope)
	}
	res, err := (&CallEffectCausalityGate{}).Evaluate(ctx)
	if err != nil {
		t.Fatalf("CallEffectCausalityGate error: %v", err)
	}
	if res.Passed || !strings.Contains(res.Message, "pkg/caller/report.go") || !strings.Contains(res.Message, "transitive_loop_io") {
		t.Fatalf("expected callee mutation to fail closed on untouched caller, got res=%+v", res)
	}

	// Brownfield ratchet still grandfathers pre-existing untouched findings when editing an unrelated file.
	legacySrc := "package legacy\nfunc OldLoop(xs []string) {\n\tfor _, x := range xs {\n\t\tstepOne(x)\n\t}\n}\nfunc stepOne(x string) { stepTwo(x) }\nfunc stepTwo(x string) { db.Exec(\"INSERT INTO t VALUES (?)\", x) }\n"
	bfDir := initBrownfieldGitRepo(t, "legacy/old.go", legacySrc)
	writeTestFile(t, filepath.Join(bfDir, "pkg/clean/ok.go"), "package clean\nfunc Ok() int { return 1 }\n")
	bfRes, bfErr := (&CallEffectCausalityGate{}).Evaluate(&vscope.VerifyContext{RepoRoot: bfDir, WorktreePath: bfDir, TaskID: "SUB-100", Phase: "REVIEW"})
	if bfErr != nil || !bfRes.Passed {
		t.Fatalf("expected pre-existing brownfield finding to stay grandfathered on unrelated edit, got res=%+v err=%v", bfRes, bfErr)
	}
}
