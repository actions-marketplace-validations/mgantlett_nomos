package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/pkg/receipt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/prproof"
)

func buildCLISampleReceipt(t *testing.T) ([]byte, *prproof.PRProofReceipt) {
	t.Helper()
	repoDir := t.TempDir()
	runGitOrFail(t, repoDir, "init", "-b", "main")
	runGitOrFail(t, repoDir, "config", "user.name", "Nomos Test")
	runGitOrFail(t, repoDir, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repoDir, "app.txt"), []byte("ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitOrFail(t, repoDir, "add", "app.txt")
	runGitOrFail(t, repoDir, "commit", "-m", "init")

	built, err := prproof.BuildPRProofReceipt(repoDir, prproof.GatePostureSummary{
		GatesPassed:  58,
		GatesTotal:   58,
		PipelinePass: true,
	}, prproof.PRProofOptions{BaseRef: "HEAD"})
	if err != nil {
		t.Fatalf("BuildPRProofReceipt: %v", err)
	}
	raw, err := json.MarshalIndent(built, "", "  ")
	if err != nil {
		t.Fatalf("marshal receipt: %v", err)
	}
	return raw, built
}

// @verifies TC-PR-05
// @verifies TC-PR-06
func TestVerifyCmd_CheckReceiptFileStdinAndTamperRejection(t *testing.T) {
	raw, built := buildCLISampleReceipt(t)
	rcptPath := filepath.Join(t.TempDir(), "proof.md")
	mdPayload := []byte("## Proof\n\n```json\n" + string(raw) + "\n```\n")
	if err := os.WriteFile(rcptPath, mdPayload, 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. File path with --expect-commit and terminal output.
	cmd := NewVerifyCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--check-receipt", rcptPath, "--expect-commit", built.HeadCommit[:7]})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected --check-receipt file to pass, got %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "PR Proof Receipt Verified") || !strings.Contains(out.String(), built.ReceiptSHA256) {
		t.Fatalf("unexpected terminal output: %s", out.String())
	}

	// 2. Stdin '-' with --json output.
	cmdJSON := NewVerifyCmd()
	var jsonOut bytes.Buffer
	cmdJSON.SetIn(bytes.NewReader(raw))
	cmdJSON.SetOut(&jsonOut)
	cmdJSON.SetErr(&jsonOut)
	cmdJSON.SetArgs([]string{"--check-receipt", "-", "--json"})
	if err := cmdJSON.Execute(); err != nil {
		t.Fatalf("expected --check-receipt - --json to pass, got %v\n%s", err, jsonOut.String())
	}
	var parsed receipt.VerifiedReceipt
	if err := json.Unmarshal(jsonOut.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal verified json: %v\n%s", err, jsonOut.String())
	}
	if !parsed.Verified || parsed.ReceiptSHA256 != built.ReceiptSHA256 {
		t.Fatalf("unexpected JSON receipt summary: %+v", parsed)
	}

	// 3. Tampered receipt fails closed.
	tampered := strings.Replace(string(raw), `"gates_passed": 58`, `"gates_passed": 12`, 1)
	cmdBad := NewVerifyCmd()
	var badOut bytes.Buffer
	cmdBad.SetIn(strings.NewReader(tampered))
	cmdBad.SetOut(&badOut)
	cmdBad.SetErr(&badOut)
	cmdBad.SetArgs([]string{"--check-receipt", "-"})
	if err := cmdBad.Execute(); err == nil || !strings.Contains(err.Error(), "receipt verification failed") {
		t.Fatalf("expected tampered receipt to fail closed, got %v", err)
	}

	// 4. Commit mismatch fails closed.
	cmdMismatch := NewVerifyCmd()
	cmdMismatch.SetIn(bytes.NewReader(raw))
	cmdMismatch.SetOut(&badOut)
	cmdMismatch.SetErr(&badOut)
	cmdMismatch.SetArgs([]string{"--check-receipt", "-", "--expect-commit", "deadbeef1234"})
	if err := cmdMismatch.Execute(); err == nil || !strings.Contains(err.Error(), "does not match expected commit") {
		t.Fatalf("expected commit mismatch to fail closed, got %v", err)
	}
}
