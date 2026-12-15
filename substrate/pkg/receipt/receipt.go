// Package receipt provides zero-dependency offline verification for Nomos PRProofReceipt payloads.
// @intent nomos_intent_traceability_spec.md
package receipt

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// ExpectedSchemaVersion identifies the supported PRProofReceipt wire schema version.
	ExpectedSchemaVersion = "1.0"
	// MaxReceiptPayloadBytes bounds offline receipt payload reads to 4 MiB.
	MaxReceiptPayloadBytes = 4 << 20

	fieldReceiptSHA256 = "receipt_sha256"
	fieldSchemaVersion = "schema_version"
	minCommitPrefixLen = 7
	sha256HexLen       = 64
)

// ReceiptVerifyOptions configures optional commit, project, and verdict assertions for downstream receipt verification.
// @intent nomos_intent_traceability_spec.md #ReceiptVerifyOptions
type ReceiptVerifyOptions struct {
	ExpectCommit  string `json:"expect_commit,omitempty"`
	ExpectProject string `json:"expect_project,omitempty"`
	AllowUnpassed bool   `json:"allow_unpassed,omitempty"`
}

// VerifiedReceipt summarizes an authenticated PRProofReceipt verified via canonical SHA-256 recomputation.
// @intent nomos_intent_traceability_spec.md #VerifiedReceipt
type VerifiedReceipt struct {
	SchemaVersion string `json:"schema_version"`
	ProjectName   string `json:"project_name"`
	BaseRef       string `json:"base_ref"`
	HeadCommit    string `json:"head_commit"`
	GatesPassed   int    `json:"gates_passed"`
	GatesTotal    int    `json:"gates_total"`
	PlaneSummary  string `json:"plane_summary"`
	Passed        bool   `json:"passed"`
	ReceiptSHA256 string `json:"receipt_sha256"`
	Verified      bool   `json:"verified"`
}

type orderedJSONField struct {
	key string
	raw json.RawMessage
}

// ExtractReceiptJSON extracts a PRProofReceipt JSON object from raw JSON bytes or Markdown fenced code blocks.
// @intent nomos_intent_traceability_spec.md #VerifiedReceipt
func ExtractReceiptJSON(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		return nil, errors.New("empty receipt payload")
	}
	if trimmed[0] == '{' {
		return trimmed, nil
	}
	if extracted, ok := extractReceiptFromMarkdownFences(string(trimmed)); ok {
		return []byte(extracted), nil
	}
	return nil, errors.New("no JSON receipt object or Markdown json code fence found")
}

func extractReceiptFromMarkdownFences(markdown string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	inFence := false
	var buf strings.Builder
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if !inFence {
			if isJSONFenceOpen(t) {
				inFence = true
				buf.Reset()
			}
			continue
		}
		if strings.HasPrefix(t, "```") {
			candidate := strings.TrimSpace(buf.String())
			inFence = false
			if looksLikeReceiptJSON(candidate) {
				return candidate, true
			}
			continue
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	return "", false
}

func isJSONFenceOpen(trimmedLine string) bool {
	if !strings.HasPrefix(trimmedLine, "```") {
		return false
	}
	lang := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmedLine, "```")))
	return lang == "" || lang == "json"
}

func looksLikeReceiptJSON(candidate string) bool {
	return strings.HasPrefix(candidate, "{") &&
		strings.Contains(candidate, `"`+fieldReceiptSHA256+`"`) &&
		strings.Contains(candidate, `"`+fieldSchemaVersion+`"`)
}

// ComputeCanonicalReceiptSHA256 recomputes the canonical compact-JSON SHA-256 digest with receipt_sha256 cleared.
// @intent nomos_intent_traceability_spec.md #VerifiedReceipt
func ComputeCanonicalReceiptSHA256(rawJSON []byte) (string, error) {
	fields, hasHash, err := parseOrderedTopLevelObject(rawJSON)
	if err != nil {
		return "", err
	}
	if !hasHash {
		return "", fmt.Errorf("receipt missing required %q field", fieldReceiptSHA256)
	}
	canonical, err := buildCanonicalBytes(fields)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func parseOrderedTopLevelObject(rawJSON []byte) ([]orderedJSONField, bool, error) {
	dec := json.NewDecoder(bytes.NewReader(rawJSON))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, false, fmt.Errorf("invalid receipt JSON: %w", err)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, false, errors.New("receipt JSON must be a top-level object")
	}
	fields, hasHash, err := decodeTopLevelFields(dec)
	if err != nil {
		return nil, false, err
	}
	if err := assertNoTrailingTokens(dec); err != nil {
		return nil, false, err
	}
	return fields, hasHash, nil
}

func decodeTopLevelFields(dec *json.Decoder) ([]orderedJSONField, bool, error) {
	seen := make(map[string]bool)
	var fields []orderedJSONField
	hasHash := false
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, false, fmt.Errorf("read JSON key: %w", err)
		}
		key, ok := kt.(string)
		if !ok {
			return nil, false, errors.New("expected string key in receipt JSON")
		}
		if seen[key] {
			return nil, false, fmt.Errorf("duplicate top-level JSON key %q", key)
		}
		seen[key] = true
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, false, fmt.Errorf("decode field %q: %w", key, err)
		}
		if key == fieldReceiptSHA256 {
			hasHash = true
		}
		fields = append(fields, orderedJSONField{key: key, raw: val})
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, false, fmt.Errorf("read closing brace: %w", err)
	}
	if delim, ok := endTok.(json.Delim); !ok || delim != '}' {
		return nil, false, errors.New("unterminated receipt JSON object")
	}
	return fields, hasHash, nil
}

func assertNoTrailingTokens(dec *json.Decoder) error {
	var extra any
	err := dec.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("invalid trailing content after receipt JSON: %w", err)
	}
	return errors.New("unexpected trailing tokens after receipt JSON")
}

func buildCanonicalBytes(fields []orderedJSONField) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(f.key)
		if err != nil {
			return nil, fmt.Errorf("encode key %q: %w", f.key, err)
		}
		buf.Write(kb)
		buf.WriteByte(':')
		if f.key == fieldReceiptSHA256 {
			buf.WriteString(`""`)
			continue
		}
		if err := json.Compact(&buf, f.raw); err != nil {
			return nil, fmt.Errorf("compact field %q: %w", f.key, err)
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// Verify parses and authenticates raw JSON or Markdown-embedded receipt payloads against ReceiptVerifyOptions.
// @intent nomos_intent_traceability_spec.md #VerifiedReceipt
func Verify(raw []byte, opts ReceiptVerifyOptions) (*VerifiedReceipt, error) {
	if len(raw) > MaxReceiptPayloadBytes {
		return nil, fmt.Errorf("receipt payload exceeds %d byte limit", MaxReceiptPayloadBytes)
	}
	jsonBytes, err := ExtractReceiptJSON(raw)
	if err != nil {
		return nil, err
	}
	var summary VerifiedReceipt
	if err := json.Unmarshal(jsonBytes, &summary); err != nil {
		return nil, fmt.Errorf("parse receipt JSON: %w", err)
	}
	if err := validateReceiptFields(&summary); err != nil {
		return nil, err
	}
	wantSHA, err := ComputeCanonicalReceiptSHA256(jsonBytes)
	if err != nil {
		return nil, err
	}
	gotSHA := strings.ToLower(strings.TrimSpace(summary.ReceiptSHA256))
	if subtle.ConstantTimeCompare([]byte(wantSHA), []byte(gotSHA)) != 1 {
		return nil, fmt.Errorf("receipt_sha256 mismatch: expected %s, got %s", wantSHA, gotSHA)
	}
	if err := validateReceiptAssertions(&summary, opts); err != nil {
		return nil, err
	}
	summary.ReceiptSHA256 = gotSHA
	summary.Verified = true
	return &summary, nil
}

func validateReceiptFields(r *VerifiedReceipt) error {
	if r.SchemaVersion != ExpectedSchemaVersion {
		return fmt.Errorf("unsupported schema_version %q (expected %q)", r.SchemaVersion, ExpectedSchemaVersion)
	}
	gotHex := strings.ToLower(strings.TrimSpace(r.ReceiptSHA256))
	if len(gotHex) != sha256HexLen {
		return fmt.Errorf("invalid receipt_sha256 length %d (expected %d hex chars)", len(gotHex), sha256HexLen)
	}
	if _, err := hex.DecodeString(gotHex); err != nil {
		return fmt.Errorf("receipt_sha256 is not valid hex: %w", err)
	}
	if r.GatesTotal <= 0 || r.GatesPassed < 0 || r.GatesPassed > r.GatesTotal {
		return fmt.Errorf("invalid gate posture %d/%d", r.GatesPassed, r.GatesTotal)
	}
	return nil
}

func validateReceiptAssertions(r *VerifiedReceipt, opts ReceiptVerifyOptions) error {
	if !opts.AllowUnpassed && !r.Passed {
		return fmt.Errorf("receipt verdict is FAIL (%d/%d gates passed)", r.GatesPassed, r.GatesTotal)
	}
	if wantCommit := strings.TrimSpace(opts.ExpectCommit); wantCommit != "" {
		if !commitMatches(r.HeadCommit, wantCommit) {
			return fmt.Errorf("head_commit %q does not match expected commit %q", r.HeadCommit, wantCommit)
		}
	}
	if wantProject := strings.TrimSpace(opts.ExpectProject); wantProject != "" {
		if r.ProjectName != wantProject {
			return fmt.Errorf("project_name %q does not match expected project %q", r.ProjectName, wantProject)
		}
	}
	return nil
}

func commitMatches(actual, expected string) bool {
	a := strings.ToLower(strings.TrimSpace(actual))
	e := strings.ToLower(strings.TrimSpace(expected))
	if a == "" || e == "" || a == "uncommitted" {
		return false
	}
	if a == e {
		return true
	}
	if !isHexString(a) || !isHexString(e) {
		return false
	}
	if len(a) >= minCommitPrefixLen && len(e) >= minCommitPrefixLen {
		return strings.HasPrefix(a, e) || strings.HasPrefix(e, a)
	}
	return false
}

func isHexString(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return len(s) > 0
}

// VerifyReader reads a bounded receipt stream up to MaxReceiptPayloadBytes and verifies it.
// @intent nomos_intent_traceability_spec.md #VerifiedReceipt
func VerifyReader(r io.Reader, opts ReceiptVerifyOptions) (*VerifiedReceipt, error) {
	if r == nil {
		return nil, errors.New("nil receipt reader")
	}
	raw, err := io.ReadAll(io.LimitReader(r, MaxReceiptPayloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read receipt stream: %w", err)
	}
	if len(raw) > MaxReceiptPayloadBytes {
		return nil, fmt.Errorf("receipt stream exceeds %d byte limit", MaxReceiptPayloadBytes)
	}
	return Verify(raw, opts)
}

// VerifyFile reads a bounded receipt file path and authenticates its PRProofReceipt digest and assertions.
// @intent nomos_intent_traceability_spec.md #VerifiedReceipt
func VerifyFile(path string, opts ReceiptVerifyOptions) (*VerifiedReceipt, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open receipt file %q: %w", path, err)
	}
	verified, vErr := VerifyReader(f, opts)
	if cErr := f.Close(); cErr != nil && vErr == nil {
		return nil, fmt.Errorf("close receipt file %q: %w", path, cErr)
	}
	return verified, vErr
}
