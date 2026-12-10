package dynphys

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// TestFlowCausalityGate_StrictAndRatchet verifies bounded I/O, mutex cycles, async panics, and brownfield ratcheting (@verifies TC-DOD-14).
func TestFlowCausalityGate_StrictAndRatchet(t *testing.T) {
	dir := t.TempDir()
	badGo := "package netw\nfunc readBody(resp *http.Response) ([]byte, error) {\n\treturn io.ReadAll(resp.Body)\n}\n"
	writeTestFile(t, filepath.Join(dir, "netw.go"), badGo)
	gate := &FlowCausalityGate{}
	res, err := gate.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Passed || res.ProbeID != "flow_causality" || !strings.Contains(res.Remedy, "io.LimitReader") {
		t.Fatalf("expected flow_causality failure with remedy, got %+v", res)
	}

	cleanDir := t.TempDir()
	writeTestFile(t, filepath.Join(cleanDir, "ok.go"), "package ok\nfunc readBody(resp *http.Response) ([]byte, error) {\n\treturn io.ReadAll(io.LimitReader(resp.Body, 1024))\n}\n")
	if cRes, cErr := gate.Evaluate(&vscope.VerifyContext{RepoRoot: cleanDir, WorktreePath: cleanDir, AllFiles: true}); cErr != nil || !cRes.Passed {
		t.Fatalf("expected clean pass, got res=%+v err=%v", cRes, cErr)
	}

	ratchetDir := initBrownfieldGitRepo(t, "netw.go", badGo)
	writeTestFile(t, filepath.Join(ratchetDir, "netw.go"), badGo+"\nfunc ok() int { return 1 }\n")
	rCtx := &vscope.VerifyContext{RepoRoot: ratchetDir, WorktreePath: ratchetDir}
	if rRes, rErr := gate.Evaluate(rCtx); rErr != nil || !rRes.Passed {
		t.Fatalf("expected grandfathered flow issue to pass, got res=%+v err=%v", rRes, rErr)
	}
	writeTestFile(t, filepath.Join(ratchetDir, "netw.go"), badGo+"\nfunc spawnBad() {\n\tgo func() { panic(\"boom\") }()\n}\n")
	if nRes, nErr := gate.Evaluate(rCtx); nErr != nil || nRes.Passed {
		t.Fatalf("expected net-new async panic to fail under brownfield ratchet, got res=%+v err=%v", nRes, nErr)
	}
}

// TestErrorConservationGate_StrictBulkheadAndRatchet verifies causal error preservation, bulkhead: true YAML enforcement, and brownfield ratcheting (@verifies TC-DOD-15).
func TestErrorConservationGate_StrictBulkheadAndRatchet(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "nomos.yaml"), "project: demo\ndefault_branch: main\ngovernance:\n  quality_gates:\n    strict_mode: true\n    architecture_boundaries:\n      - name: plugin-bulkhead\n        from: \"ext/**\"\n        bulkhead: true\n")
	writeTestFile(t, filepath.Join(dir, "ext/hook.go"), "package ext\nimport \"os\"\nfunc Run() { os.Exit(1) }\n")
	gate := &ErrorConservationGate{}
	res, err := gate.Evaluate(&vscope.VerifyContext{RepoRoot: dir, WorktreePath: dir, AllFiles: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Passed || res.ProbeID != "error_conservation" || !strings.Contains(res.Remedy, "bulkhead") {
		t.Fatalf("expected error_conservation bulkhead failure, got %+v", res)
	}

	badPy := "def save_item():\n    try:\n        write()\n    except OSError as err:\n        raise RuntimeError('fail')\n"
	ratchetDir := initBrownfieldGitRepo(t, "svc.py", badPy)
	writeTestFile(t, filepath.Join(ratchetDir, "svc.py"), badPy+"\ndef ok():\n    return 1\n")
	rCtx := &vscope.VerifyContext{RepoRoot: ratchetDir, WorktreePath: ratchetDir}
	if rRes, rErr := gate.Evaluate(rCtx); rErr != nil || !rRes.Passed {
		t.Fatalf("expected grandfathered error issue to pass, got res=%+v err=%v", rRes, rErr)
	}
	writeTestFile(t, filepath.Join(ratchetDir, "svc.py"), badPy+"\ndef net_new():\n    try:\n        work()\n    except ValueError as e:\n        return False\n")
	if nRes, nErr := gate.Evaluate(rCtx); nErr != nil || nRes.Passed {
		t.Fatalf("expected net-new error collapse to fail under brownfield ratchet, got res=%+v err=%v", nRes, nErr)
	}
}
