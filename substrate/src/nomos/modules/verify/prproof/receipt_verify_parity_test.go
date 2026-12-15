package prproof_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/pkg/receipt"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/prproof"
)

// @verifies TC-PR-05
func TestBuildPRProofReceipt_MatchesPkgReceiptVerifyParity(t *testing.T) {
	repoDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := workspace.SafeGitCommand(repoDir, args...)
		cmd.Env = append(cmd.Env,
			"GIT_AUTHOR_NAME=Nomos Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Nomos Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# Demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "initial commit")

	built, err := prproof.BuildPRProofReceipt(repoDir, prproof.GatePostureSummary{
		GatesPassed:  58,
		GatesTotal:   58,
		PipelinePass: true,
	}, prproof.PRProofOptions{BaseRef: "HEAD"})
	if err != nil {
		t.Fatalf("BuildPRProofReceipt failed: %v", err)
	}
	compactBytes, err := json.Marshal(built)
	if err != nil {
		t.Fatalf("marshal compact: %v", err)
	}
	indentedBytes, err := json.MarshalIndent(built, "", "  ")
	if err != nil {
		t.Fatalf("marshal indented: %v", err)
	}
	mdNote := []byte("PR check evidence:\n\n```json\n" + string(indentedBytes) + "\n```\n")

	for name, raw := range map[string][]byte{
		"compact":  compactBytes,
		"indented": indentedBytes,
		"markdown": mdNote,
	} {
		verified, vErr := receipt.Verify(raw, receipt.ReceiptVerifyOptions{
			ExpectCommit:  built.HeadCommit,
			ExpectProject: built.ProjectName,
		})
		if vErr != nil {
			t.Fatalf("%s parity check failed: %v", name, vErr)
		}
		if verified.ReceiptSHA256 != built.ReceiptSHA256 || !verified.Verified {
			t.Fatalf("%s SHA mismatch: got %+v want %s", name, verified, built.ReceiptSHA256)
		}
	}
}
