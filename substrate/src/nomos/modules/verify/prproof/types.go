// Package prproof implements PR micro-mutation proof receipts, SARIF 2.1.0 export, and deterministic autofix plans.
// @intent nomos_intent_traceability_spec.md
// @intent polyglot_ast_gate_spec.md
package prproof

// PRProofSchemaVersion identifies the wire schema version for PRProofReceipt payloads.
const PRProofSchemaVersion = "1.0"

// DiffMutant records one single-point AST operator or literal mutation probed against package tests.
// @intent nomos_intent_traceability_spec.md #DiffMutant
type DiffMutant struct {
	ID         string `json:"id"`
	File       string `json:"file"`
	Function   string `json:"function"`
	Line       int    `json:"line"`
	OriginalOp string `json:"original_op"`
	MutatedOp  string `json:"mutated_op"`
	Killed     bool   `json:"killed"`
}

// DiffMutationReport summarizes zero-token AST micro-mutation probing across modified functions.
// @intent nomos_intent_traceability_spec.md #DiffMutationReport
type DiffMutationReport struct {
	BaseRef         string       `json:"base_ref"`
	MutantsTotal    int          `json:"mutants_total"`
	MutantsKilled   int          `json:"mutants_killed"`
	MutantsSurvived int          `json:"mutants_survived"`
	KillScorePct    float64      `json:"kill_score_pct"`
	Passed          bool         `json:"passed"`
	DurationMillis  int64        `json:"duration_ms"`
	Survivors       []DiffMutant `json:"survivors,omitempty"`
}

// GatePostureSummary captures 42-gate verification posture for PR proof sealing.
// @intent nomos_intent_traceability_spec.md #GatePostureSummary
type GatePostureSummary struct {
	GatesPassed  int  `json:"gates_passed"`
	GatesTotal   int  `json:"gates_total"`
	PipelinePass bool `json:"pipeline_pass"`
}

// PRProofOptions configures base-ref selection, diff mutation probing, and receipt file output.
// @intent nomos_intent_traceability_spec.md #PRProofOptions
type PRProofOptions struct {
	BaseRef    string `json:"base_ref,omitempty"`
	MutateDiff bool   `json:"mutate_diff,omitempty"`
	OutputPath string `json:"output_path,omitempty"`
}

// PRDebtDelta compares current structural hangover metrics against the base ref or baseline manifest.
// @intent nomos_intent_traceability_spec.md #PRDebtDelta
type PRDebtDelta struct {
	BaseRef          string `json:"base_ref"`
	BaseScore        int    `json:"base_score"`
	HeadScore        int    `json:"head_score"`
	DeltaScore       int    `json:"delta_score"`
	HeadGrade        string `json:"head_grade"`
	BaselineManifest bool   `json:"baseline_manifest"`
}

// ArchitecturalIntentBrief compresses diff-level verification into four architectural review signals.
// @intent nomos_intent_traceability_spec.md #ArchitecturalIntentBrief
type ArchitecturalIntentBrief struct {
	ContractsMutated   []string `json:"contracts_mutated,omitempty"`
	DepsOrBoundaries   []string `json:"deps_or_boundaries,omitempty"`
	ObligationsDelta   []string `json:"obligations_delta,omitempty"`
	ZeroMechanicalDebt bool     `json:"zero_mechanical_debt"`
}

// TestDeletionAudit summarizes deleted verification suites and test cases relative to baseRef.
// @intent nomos_intent_traceability_spec.md #TestDeletionAudit
type TestDeletionAudit struct {
	DeletedFiles      []string `json:"deleted_files,omitempty"`
	DeletedCases      []string `json:"deleted_cases,omitempty"`
	ApprovedDeletions []string `json:"approved_deletions,omitempty"`
	UnapprovedCount   int      `json:"unapproved_count"`
	ApprovalRequired  bool     `json:"approval_required"`
}

// PRProofReceipt seals 42-gate posture, plane separation, debt delta, and mutation score.
// @intent nomos_intent_traceability_spec.md #PRProofReceipt
type PRProofReceipt struct {
	SchemaVersion     string                    `json:"schema_version"`
	ProjectName       string                    `json:"project_name"`
	BaseRef           string                    `json:"base_ref"`
	HeadCommit        string                    `json:"head_commit"`
	GatesPassed       int                       `json:"gates_passed"`
	GatesTotal        int                       `json:"gates_total"`
	PlaneSummary      string                    `json:"plane_summary"`
	DebtDelta         PRDebtDelta               `json:"debt_delta"`
	IntentBrief       *ArchitecturalIntentBrief `json:"intent_brief,omitempty"`
	TestDeletionAudit *TestDeletionAudit        `json:"test_deletion_audit,omitempty"`
	MutationReport    *DiffMutationReport       `json:"mutation_report,omitempty"`
	PreReviewCatches  int                       `json:"pre_review_catches,omitempty"`
	Passed            bool                      `json:"passed"`
	ReceiptSHA256     string                    `json:"receipt_sha256"`
}
