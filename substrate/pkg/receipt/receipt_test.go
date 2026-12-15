package receipt_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/pkg/receipt"
)

type sampleReceiptPayload struct {
	SchemaVersion string             `json:"schema_version"`
	ProjectName   string             `json:"project_name"`
	BaseRef       string             `json:"base_ref"`
	HeadCommit    string             `json:"head_commit"`
	GatesPassed   int                `json:"gates_passed"`
	GatesTotal    int                `json:"gates_total"`
	PlaneSummary  string             `json:"plane_summary"`
	DebtDelta     sampleDebtDelta    `json:"debt_delta"`
	IntentBrief   *sampleIntentBrief `json:"intent_brief,omitempty"`
	Passed        bool               `json:"passed"`
	ReceiptSHA256 string             `json:"receipt_sha256"`
}

type sampleDebtDelta struct {
	BaseRef          string `json:"base_ref"`
	BaseScore        int    `json:"base_score"`
	HeadScore        int    `json:"head_score"`
	DeltaScore       int    `json:"delta_score"`
	HeadGrade        string `json:"head_grade"`
	BaselineManifest bool   `json:"baseline_manifest"`
}

type sampleIntentBrief struct {
	ContractsMutated   []string `json:"contracts_mutated,omitempty"`
	ZeroMechanicalDebt bool     `json:"zero_mechanical_debt"`
}

func makeSealedSample(t *testing.T, passed bool, headCommit string) []byte {
	t.Helper()
	p := sampleReceiptPayload{
		SchemaVersion: "1.0",
		ProjectName:   "plandillo",
		BaseRef:       "main",
		HeadCommit:    headCommit,
		GatesPassed:   58,
		GatesTotal:    58,
		PlaneSummary:  "substrate-only",
		DebtDelta: sampleDebtDelta{
			BaseRef:    "main",
			BaseScore:  12,
			HeadScore:  10,
			DeltaScore: -2,
			HeadGrade:  "A",
		},
		IntentBrief: &sampleIntentBrief{
			ContractsMutated:   []string{"pkg/receipt -> Verify<T> & sha256"},
			ZeroMechanicalDebt: true,
		},
		Passed: passed,
	}
	if !passed {
		p.GatesPassed = 57
	}
	unsigned, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal unsigned: %v", err)
	}
	sum := sha256.Sum256(unsigned)
	p.ReceiptSHA256 = hex.EncodeToString(sum[:])
	sealed, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		t.Fatalf("marshal sealed: %v", err)
	}
	return sealed
}

// @verifies TC-PR-05
func TestVerify_CompactIndentedAndMarkdownFencedReceipts(t *testing.T) {
	indented := makeSealedSample(t, true, "a1b2c3d4e5f6")
	var compact bytes.Buffer
	if err := json.Compact(&compact, indented); err != nil {
		t.Fatalf("compact: %v", err)
	}
	markdownNote := []byte("## Task Closure Note\n\nAll gates verified offline.\n\n```json\n" + string(indented) + "\n```\n")
	bomWrapped := append([]byte{0xEF, 0xBB, 0xBF}, compact.Bytes()...)

	cases := []struct {
		name string
		raw  []byte
		opts receipt.ReceiptVerifyOptions
	}{
		{name: "indented json", raw: indented},
		{name: "compact json", raw: compact.Bytes()},
		{name: "utf8 bom compact", raw: bomWrapped},
		{
			name: "markdown code block with commit prefix",
			raw:  markdownNote,
			opts: receipt.ReceiptVerifyOptions{ExpectCommit: "a1b2c3d4e5f60123456789abcdef", ExpectProject: "plandillo"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := receipt.Verify(tc.raw, tc.opts)
			if err != nil {
				t.Fatalf("Verify failed: %v", err)
			}
			if !got.Verified || !got.Passed || got.GatesPassed != 58 || got.GatesTotal != 58 {
				t.Fatalf("unexpected verified receipt: %+v", got)
			}
			if got.ProjectName != "plandillo" || got.HeadCommit != "a1b2c3d4e5f6" {
				t.Fatalf("unexpected metadata: %+v", got)
			}
		})
	}
}

// @verifies TC-PR-06
func TestVerify_RejectsTamperingCommitMismatchAndUnpassedReceipts(t *testing.T) {
	valid := string(makeSealedSample(t, true, "a1b2c3d4e5f6"))
	unpassed := makeSealedSample(t, false, "a1b2c3d4e5f6")
	uncommitted := makeSealedSample(t, true, "uncommitted")

	tamperedGates := strings.Replace(valid, `"gates_passed": 58`, `"gates_passed": 57`, 1)
	injectedKey := strings.Replace(valid, `"passed": true`, `"passed": true, "bypass": true`, 1)
	badHash := strings.Replace(valid, `"receipt_sha256": "`, `"receipt_sha256": "0`, 1)
	reordered := `{"passed":true,"schema_version":"1.0","receipt_sha256":"` + strings.Repeat("a", 64) + `","gates_passed":58,"gates_total":58}`

	cases := []struct {
		name    string
		raw     []byte
		opts    receipt.ReceiptVerifyOptions
		wantErr string
	}{
		{name: "tampered gates_passed", raw: []byte(tamperedGates), wantErr: "receipt_sha256 mismatch"},
		{name: "injected extra field", raw: []byte(injectedKey), wantErr: "receipt_sha256 mismatch"},
		{name: "invalid digest length", raw: []byte(badHash), wantErr: "invalid receipt_sha256 length"},
		{name: "reordered keys", raw: []byte(reordered), wantErr: "receipt_sha256 mismatch"},
		{name: "unpassed rejected by default", raw: unpassed, wantErr: "receipt verdict is FAIL"},
		{name: "commit mismatch", raw: []byte(valid), opts: receipt.ReceiptVerifyOptions{ExpectCommit: "deadbeef1234"}, wantErr: "does not match expected commit"},
		{name: "uncommitted rejected when commit expected", raw: uncommitted, opts: receipt.ReceiptVerifyOptions{ExpectCommit: "a1b2c3d4e5f6"}, wantErr: "does not match expected commit"},
		{name: "project mismatch", raw: []byte(valid), opts: receipt.ReceiptVerifyOptions{ExpectProject: "other"}, wantErr: "does not match expected project"},
		{name: "empty payload", raw: []byte("   "), wantErr: "empty receipt payload"},
		{name: "markdown without json fence", raw: []byte("# Plain note\nNo receipt here."), wantErr: "no JSON receipt"},
		{name: "duplicate top-level key", raw: []byte(`{"schema_version":"1.0","schema_version":"1.0","gates_passed":1,"gates_total":1,"receipt_sha256":"` + strings.Repeat("a", 64) + `"}`), wantErr: "duplicate top-level JSON key"},
		{name: "trailing garbage", raw: append([]byte(valid), []byte(" {}")...), wantErr: "after top-level value"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := receipt.Verify(tc.raw, tc.opts); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}

	got, err := receipt.Verify(unpassed, receipt.ReceiptVerifyOptions{AllowUnpassed: true})
	if err != nil || !got.Verified || got.Passed {
		t.Fatalf("expected AllowUnpassed to authenticate failing receipt, got %+v err=%v", got, err)
	}
}

// @verifies TC-PR-05
func TestVerifyFileAndReaderBounds(t *testing.T) {
	sealed := makeSealedSample(t, true, "deadbeef1234")
	filePath := filepath.Join(t.TempDir(), "receipt.json")
	if err := os.WriteFile(filePath, sealed, 0o600); err != nil {
		t.Fatalf("write receipt: %v", err)
	}
	got, err := receipt.VerifyFile(filePath, receipt.ReceiptVerifyOptions{ExpectCommit: "deadbeef"})
	if err != nil {
		t.Fatalf("VerifyFile failed: %v", err)
	}
	if !got.Verified || got.HeadCommit != "deadbeef1234" {
		t.Fatalf("unexpected VerifyFile output: %+v", got)
	}
	oversized := bytes.Repeat([]byte(" "), receipt.MaxReceiptPayloadBytes+8)
	if _, err := receipt.VerifyReader(bytes.NewReader(oversized), receipt.ReceiptVerifyOptions{}); err == nil {
		t.Fatal("expected oversized reader payload to fail closed")
	}
}

// @verifies TC-PR-05
func TestPackageReceiptImportsPureStdlibOnly(t *testing.T) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "receipt.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse receipt.go: %v", err)
	}
	for _, imp := range node.Imports {
		pkgPath := strings.Trim(imp.Path.Value, `"`)
		if strings.Contains(pkgPath, ".") {
			t.Fatalf("substrate/pkg/receipt must import pure Go stdlib only, found %q", pkgPath)
		}
	}
}
