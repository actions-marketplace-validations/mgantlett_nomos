// @intent task_lifecycle_cli_spec.md
package inspectcmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/empiricallab"
	"github.com/spf13/cobra"
)

// @verifies TC-LAB-RUNBOOK-01
func TestMaybeRunEmpiricalLabVerifyRunbook(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "docs"), 0o755); err != nil {
		t.Fatalf("mkdir docs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "docs", "guide.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("write guide.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "docs", "run.md"), []byte("See `docs/guide.txt`.\n```sh runnable\necho ok\n```\n"), 0o644); err != nil {
		t.Fatalf("write run.md: %v", err)
	}

	cmd := &cobra.Command{Use: "verify"}
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	handled, err := MaybeRunEmpiricalLabVerify(cmd, tmp, VerifyLabFlags{RunbookPath: "docs/run.md"}, true)
	if !handled || err != nil {
		t.Fatalf("expected handled pass, got handled=%v err=%v", handled, err)
	}
	var rep empiricallab.RunbookVerifyReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if !rep.Passed || rep.BlocksPassed != 1 {
		t.Fatalf("unexpected runbook report: %+v", rep)
	}

	if err := os.WriteFile(filepath.Join(tmp, "docs", "drift.md"), []byte("Missing `docs/nope.txt`.\n"), 0o644); err != nil {
		t.Fatalf("write drift.md: %v", err)
	}
	cmd.SetOut(&bytes.Buffer{})
	if handled, err := MaybeRunEmpiricalLabVerify(cmd, tmp, VerifyLabFlags{RunbookPath: "docs/drift.md", SkipRunbookExec: true}, false); !handled || err == nil {
		t.Fatalf("expected fail-closed drift error, got handled=%v err=%v", handled, err)
	}
}

// @verifies TC-LAB-AUTOTUNE-01
func TestMaybeRunEmpiricalLabVerifyAutotune(t *testing.T) {
	payload := AutotuneVerifyPayload{
		BenchmarkID: "bench-verify", SpecTaskKey: "INT-2639",
		Baseline:  empiricallab.AutotuneSample{Label: "base", LatencyMs: 460, AllocBytes: 8000, CostUSD: 0.01, VerifyPassed: true},
		Candidate: empiricallab.AutotuneSample{Label: "cand", LatencyMs: 380, AllocBytes: 7900, CostUSD: 0.01, VerifyPassed: true},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	cmd := &cobra.Command{Use: "verify"}
	var stdout bytes.Buffer
	cmd.SetIn(bytes.NewReader(raw))
	cmd.SetOut(&stdout)
	handled, err := MaybeRunEmpiricalLabVerify(cmd, ".", VerifyLabFlags{AutotuneInputPath: "-"}, true)
	if !handled || err != nil {
		t.Fatalf("expected autotune pass, got handled=%v err=%v", handled, err)
	}
	var rep empiricallab.AutotuneRatchetReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("decode autotune json: %v", err)
	}
	if !rep.Accepted || !rep.ParetoImproved {
		t.Fatalf("expected accepted Pareto report, got %+v", rep)
	}

	payload.Candidate.LatencyMs = 620
	badRaw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal bad payload: %v", err)
	}
	cmd.SetIn(bytes.NewReader(badRaw))
	cmd.SetOut(&bytes.Buffer{})
	if handled, err := MaybeRunEmpiricalLabVerify(cmd, ".", VerifyLabFlags{AutotuneInputPath: "-"}, false); !handled || err == nil {
		t.Fatalf("expected regression rejection, got handled=%v err=%v", handled, err)
	}
}

// @verifies TC-PR-05
// @verifies TC-PR-06
func TestMaybeRunEmpiricalLabVerifyCheckReceipt(t *testing.T) {
	unsigned := `{"schema_version":"1.0","project_name":"demo","base_ref":"main","head_commit":"abcdef123456","gates_passed":58,"gates_total":58,"plane_summary":"clean","passed":true,"receipt_sha256":""}`
	sum := sha256.Sum256([]byte(unsigned))
	digest := hex.EncodeToString(sum[:])
	sealed := strings.Replace(unsigned, `"receipt_sha256":""`, `"receipt_sha256":"`+digest+`"`, 1)

	cmd := &cobra.Command{Use: "verify"}
	var flags VerifyLabFlags
	BindVerifyLabFlags(cmd, &flags)
	if cmd.Flags().Lookup("check-receipt") == nil || cmd.Flags().Lookup("expect-commit") == nil {
		t.Fatal("expected --check-receipt and --expect-commit flags to be bound")
	}

	var out bytes.Buffer
	cmd.SetIn(strings.NewReader(sealed))
	cmd.SetOut(&out)
	handled, err := MaybeRunEmpiricalLabVerify(cmd, ".", VerifyLabFlags{CheckReceiptPath: "-", ExpectCommit: "abcdef1"}, false)
	if !handled || err != nil {
		t.Fatalf("expected check-receipt pass, got handled=%v err=%v", handled, err)
	}
	if !strings.Contains(out.String(), digest) {
		t.Fatalf("expected digest in output, got %q", out.String())
	}

	filePath := filepath.Join(t.TempDir(), "receipt.json")
	if err := os.WriteFile(filePath, []byte(sealed), 0o600); err != nil {
		t.Fatal(err)
	}
	var jsonOut bytes.Buffer
	cmd.SetOut(&jsonOut)
	handled, err = MaybeRunEmpiricalLabVerify(cmd, ".", VerifyLabFlags{CheckReceiptPath: filePath}, true)
	if !handled || err != nil || !strings.Contains(jsonOut.String(), `"verified": true`) {
		t.Fatalf("expected JSON file check pass, got handled=%v err=%v out=%s", handled, err, jsonOut.String())
	}

	if handled, err := MaybeRunEmpiricalLabVerify(cmd, ".", VerifyLabFlags{CheckReceiptPath: filePath, ExpectCommit: "1111111"}, false); !handled || err == nil {
		t.Fatalf("expected commit mismatch error, got handled=%v err=%v", handled, err)
	}
}
