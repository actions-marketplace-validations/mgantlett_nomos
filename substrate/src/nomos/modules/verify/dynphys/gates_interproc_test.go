package dynphys

import (
	"os"
	"path/filepath"
	"testing"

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
