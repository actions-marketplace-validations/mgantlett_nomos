---
authors:
  - Mark Gantlett
  - Nomos Open-Core Substrate
classification: public
date: "2026-10-05"
plane: intent
ssot_repository: nomos
status: active
title: "Nomos Intent Traceability & Architectural Obligation Proofs Specification"
type: spec
---

# Nomos Intent Traceability & Architectural Obligation Proofs Specification

---

## 1. Executive Summary & Problem Statement

Universal AST gates prove local code hygiene and worktree isolation. However, universal AST gates alone do not prove repository-specific architectural obligations:
1. A specification can declare `TC-*` vectors or Go structs while downstream code omits matching verification suites or alters fields.
2. An `INT-*` commit on Trunk can mutate a contract after a `SUB-*` merge, leaving the implementation verified against an older digest.
3. Functions can satisfy complexity ceilings while violating package dependency boundaries (for example, `domain/` importing `infra/`).

This specification upgrades Law 4 and Law 7 to enforce deterministic **Architectural Obligation Proofs**:
- **Executable `TC-*` Binding & Signature Parity (`SUB-2002` & `SUB-2007`):** Binds `TC-*` vectors to 12-language verification suites (`@verifies TC-*`) and matches fenced Go and polyglot contracts against source types.
- **Trunk Spec SHA-256 Receipt Stamping (`SUB-2003` & `SUB-2007`):** Stamps referenced `@intent` specification SHA-256 digests across configured `intent_source_roots` into `ReleaseNotePayload.SpecDigests`.
- **Declarative Architecture Boundaries (`SUB-2004`):** Enforces directional package import rules (`governance.quality_gates.architecture_boundaries`) across Go AST and polyglot files in under `5ms`.
- **Inter-Procedural Physics & Receipts (`SUB-4433` & `SUB-4586`):** Runs six 3rd-order physics probes in `modules/verify/interproc` and verifies offline SHA-256 receipts via `substrate/pkg/receipt`.

---

## 2. Axiomatic Invariants & Governing Laws

| Law # | Law Name | Architectural Enforcement |
| :---: | :--- | :--- |
| **Law 1** | **Dual-Core Inversion** | Compiled Go AST and polyast analyzers verify obligations independently. |
| **Law 2** | **Non-Verbal Proof** | `IntentTraceabilityGate` requires executable `TC-*` bindings and struct field parity. |
| **Law 4** | **Single Source of Truth** | Specification contracts, `nomos.schema.json`, and Go AST structs maintain structural parity. |
| **Law 5** | **Zero-Hardcoded-Path** | Obligation and boundary globs resolve dynamically from repository root. |
| **Law 6** | **Canonical Singularity** | Extends `IntentTraceabilityGate`, `ContractParityGate`, and `ReleaseNotePayload` with zero aliases. |
| **Law 7** | **Fail-Closed Pre-Flight** | Unbound `TC-*` vectors, drifted fields, and forbidden imports fail closed. |

---

## 3. Traceability & Obligation Binding Syntax

### 3.1 `@intent` Source Annotations

Exported symbols across Go and polyglot source roots (`// @intent` or `# @intent`) declare Trunk lineage:

1. **Canonical Intent Task Key**:
   ```go
   // @intent INT-541
   ```
2. **Semantic Heading Anchor**:
   ```go
   // @intent INT-541#continuous-collision-detection
   ```
3. **Compiled Type & Specification Anchor**:
   ```go
   // @intent #PhysicsFrame (software_physics_engine_spec.md)
   // @intent nomos_intent_traceability_spec.md #ArchitectureBoundaryRule
   ```

### 3.2 `@verifies` Executable Obligation Annotations

Verification suites across all 12 languages (`*_test.go`, `*.test.*`, `*.spec.*`, `test_*.*`, `*_spec.rb`, `*Test.java`, `*Test.kt`, `*Tests.cs`, `*_test.cpp`, `*Test.php`, `*_test.php`) bind to `TC-[A-Z0-9-]+` vectors via:
1. Explicit comment annotations (`// @verifies TC-OBL-001` or `# @verifies TC-OBL-001`), or
2. Subtest or table-vector literals containing the canonical identifier (`"TC-OBL-001"` or `TestTC_OBL_001`).

### 3.3 Declarative Architecture Boundaries in `nomos.yaml`

Repositories declare directional package import obligations in `nomos.yaml` under `governance.quality_gates.architecture_boundaries`:

```yaml
governance:
  quality_gates:
    architecture_boundaries:
      - name: "domain-isolation"
        from: "internal/domain/**"
        forbid_imports:
          - "internal/infra/**"
          - "database/sql"
      - name: "ui-service-seam"
        from: "src/routes/**"
        allow_only:
          - "$lib/**"
          - "svelte"
```

---

## 4. Compiled Go SSoT Contracts

### 4.1 Configuration Contracts (`substrate/src/nomos/core/config/config.go`)

```go
package config

// ContractsConfig defines contract schema, obligation binding, and backend verification roots (#ContractsConfig).
type ContractsConfig struct {
	Enabled                bool     `yaml:"enabled" json:"enabled"`
	SpecRoots              []string `yaml:"spec_roots,omitempty" json:"spec_roots,omitempty"`
	SchemaFiles            []string `yaml:"schema_files,omitempty" json:"schema_files,omitempty"`
	BackendRoots           []string `yaml:"backend_roots,omitempty" json:"backend_roots,omitempty"`
	StrictTypes            bool     `yaml:"strict_types" json:"strict_types"`
	VerifyObligations      bool     `yaml:"verify_obligations,omitempty" json:"verify_obligations,omitempty"`
	FailOnStaleObligations bool     `yaml:"fail_on_stale_obligations,omitempty" json:"fail_on_stale_obligations,omitempty"`
}

// ArchitectureBoundaryRule declares directional import obligations for source globs (#ArchitectureBoundaryRule).
type ArchitectureBoundaryRule struct {
	Name          string   `yaml:"name,omitempty" json:"name,omitempty"`
	From          string   `yaml:"from" json:"from"`
	ForbidImports []string `yaml:"forbid_imports,omitempty" json:"forbid_imports,omitempty"`
	AllowOnly     []string `yaml:"allow_only,omitempty" json:"allow_only,omitempty"`
	Bulkhead      bool     `yaml:"bulkhead,omitempty" json:"bulkhead,omitempty"`
}
```

`QualityGatesConfig` exposes `ArchitectureBoundaries []ArchitectureBoundaryRule` (`yaml:"architecture_boundaries,omitempty" json:"architecture_boundaries,omitempty"`), reflected into Draft 2020-12 `nomos.schema.json`. `ConfigImmutabilityGate` blocks worktree deletions or weakenings of Trunk `architecture_boundaries` rules.

### 4.2 Release Provenance & Obligation Taint Contracts (`substrate/src/nomos/modules/task/git_notes.go`)

```go
package task

// StaleSpecObligation identifies an Intent specification modified after its latest SUB-* verification receipt (#StaleSpecObligation).
type StaleSpecObligation struct {
	SpecPath       string `json:"spec_path"`
	CurrentSHA256  string `json:"current_sha256"`
	VerifiedSHA256 string `json:"verified_sha256"`
	LastVerifiedBy string `json:"last_verified_by"`
}
```

`ReleaseNotePayload` includes `SpecDigests map[string]string` (`json:"spec_digests,omitempty"`), mapping workspace-relative specification paths to 64-character hex SHA-256 digests recorded at `2PC` sync.

### 4.3 Canonical 7x3 Gate Matrix, DoD Pipeline & Attestation Contracts (`substrate/src/nomos/modules/verify/`)

```go
package verify

// CanonicalMatrixModel represents the finite 7x3 Invariant Cells of the Nomos DoD (#CanonicalMatrixModel).
type CanonicalMatrixModel struct {
	Laws  int `json:"laws"`
	Rings int `json:"rings"`
	Cells int `json:"cells"`
}

// LawInfo defines the canonical metadata for one of the Seven Laws (#LawInfo).
type LawInfo struct {
	Law         int    `json:"law"`
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	Description string `json:"description"`
}

// InvariantCellSpec defines the declarative schema for each of the 21 Invariant Cells (#InvariantCellSpec).
type InvariantCellSpec struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Law      int      `json:"law"`
	Ring     string   `json:"ring"`
	Domain   string   `json:"domain"`
	Phase    string   `json:"phase"`
	Enabled  bool     `json:"enabled"`
	Remedy   string   `json:"remedy"`
	ProbeIDs []string `json:"probe_ids"`
}

// VerifyContext provides contextual metadata for quality gate evaluation (#VerifyContext).
type VerifyContext struct {
	RepoRoot         string `json:"repo_root"`
	WorktreePath     string `json:"worktree_path"`
	TaskID           string `json:"task_id"`
	CommitRange      string `json:"commit_range,omitempty"`
	Phase            string `json:"phase"`
	IsBaseline       bool   `json:"is_baseline"`
	AllFiles         bool   `json:"all_files,omitempty"`
	Strict           bool   `json:"strict,omitempty"`
	AdvisoryDebtMode                   bool   `json:"advisory_debt_mode,omitempty"`
	SkipPlaneSeparationForCoupledUnion bool   `json:"-"`
	LayerScope                         any    `json:"layer_scope,omitempty"`
	CoverageRep      any    `json:"-"`
}

// GateResult represents the outcome of an individual quality gate evaluation (#GateResult).
type GateResult struct {
	GateName       string `json:"gate_name"`
	ProbeID        string `json:"probe_id,omitempty"`
	Law            int    `json:"law,omitempty"`
	Ring           string `json:"ring,omitempty"`
	ExecutionScope string `json:"execution_scope,omitempty"`
	Passed         bool   `json:"passed"`
	Skipped        bool   `json:"skipped,omitempty"`
	Message        string `json:"message"`
	Remedy         string `json:"remedy,omitempty"`
	DurationMicros int64  `json:"duration_micros,omitempty"`
	DebtFlagged    bool   `json:"debt_flagged,omitempty"`
}

// Gate defines the interface for an invariant evaluation step (#Gate).
type Gate interface {
	Name() string
	Evaluate(ctx *VerifyContext) (*GateResult, error)
}

// GateSpec defines the declarative schema for an individual sensor probe (#GateSpec).
type GateSpec struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Law     int    `json:"law"`
	Ring    string `json:"ring"`
	Domain  string `json:"domain"`
	Sensor  string `json:"sensor"`
	Phase   string `json:"phase"`
	Enabled bool   `json:"enabled"`
	Remedy  string `json:"remedy"`
	RuleKey string `json:"rule_key"`
}

// PipelineDeclaration models the compiled quality gate pipeline schema (#PipelineDeclaration).
type PipelineDeclaration struct {
	Version string              `json:"version"`
	Cells   []InvariantCellSpec `json:"cells,omitempty"`
	Gates   []GateSpec          `json:"gates"`
}

// PipelineReport encapsulates the complete verification results across all gates, cells, and laws (#PipelineReport).
type PipelineReport struct {
	Passed              bool           `json:"passed"`
	DurationMicros      int64          `json:"duration_micros"`
	GatesTotal          int            `json:"gates_total"`
	GatesPassed         int            `json:"gates_passed"`
	SensorSummary       map[string]int `json:"sensor_summary,omitempty"`
	UnindexedExtensions []string       `json:"unindexed_extensions,omitempty"`
	GateResults         []*GateResult  `json:"gate_results"`
	LawReports          []*LawReport   `json:"law_reports"`
	CellReports         []*CellReport  `json:"cell_reports"`
}

// ProofReport summarizes the outcomes of the Three Mathematical Proofs of Gate Integrity (#ProofReport).
type ProofReport struct {
	TargetDir             string  `json:"target_dir"`
	IsCodebaseTargeted    bool    `json:"is_codebase_targeted"`
	CodebaseFilesScanned  int     `json:"codebase_files_scanned"`
	MutationKilled        int     `json:"mutation_killed"`
	MutationTotal         int     `json:"mutation_total"`
	MutationScore         float64 `json:"mutation_score"`
	FalsePositiveRate     float64 `json:"false_positive_rate"`
	ReferenceGatesPass    int     `json:"reference_gates_pass"`
	ReferenceGatesTotal   int     `json:"reference_gates_total"`
	NonVacuousGates       int     `json:"non_vacuous_gates"`
	TotalGatesEvaluated   int     `json:"total_gates_evaluated"`
	Passed                bool    `json:"passed"`
	DurationTotalMicros   int64   `json:"duration_total_micros"`
	DurationVector1Micros int64   `json:"duration_vector1_micros"`
	DurationVector2Micros int64   `json:"duration_vector2_micros"`
	DurationVector3Micros int64   `json:"duration_vector3_micros"`
}

// AntiShimDTO defines the AST shape extracted by the Go substrate (#AntiShimDTO).
type AntiShimDTO struct {
	Name                 string `json:"Name"`
	BodyStatementCount   int    `json:"BodyStatementCount"`
	IsPanicShim          bool   `json:"IsPanicShim"`
	IsTrivialPassShim    bool   `json:"IsTrivialPassShim,omitempty"`
	ForbiddenLiteralShim string `json:"ForbiddenLiteralShim"`
}

// CoverageGate asserts statement coverage meets the required threshold (#CoverageGate).
type CoverageGate struct{}

// ThresholdIntegrityGate verifies gate thresholds are never relaxed (#ThresholdIntegrityGate).
type ThresholdIntegrityGate struct{}

// VerifySpecTypeSignatures checks exported Go structs in spec code blocks against compiled substrate AST declarations.
func VerifySpecTypeSignatures(root, targetDir string, specPaths []string) []string

// VerifyExecutableObligations checks that TC-* vectors declared in active specs appear in repository verification suites.
func VerifyExecutableObligations(root string, specPaths []string) []string

// EvaluateArchitectureBoundaries checks Go AST and polyglot import statements against configured ArchitectureBoundaryRule entries.
func EvaluateArchitectureBoundaries(root string, files []string, rules []config.ArchitectureBoundaryRule) []string

// InferCleanArchitectureBoundaries discovers directional layer import rules that satisfy existing repository imports with zero violations.
func InferCleanArchitectureBoundaries(root string) []config.ArchitectureBoundaryRule

// InferCleanArchitectureBoundariesForFiles discovers zero-violation layer rules across a pre-collected Git-tracked file slice.
func InferCleanArchitectureBoundariesForFiles(root string, files []string) []config.ArchitectureBoundaryRule

// VerifyNoOrphanedTestObligations checks Go verification suites for @verifies TC-* annotations absent from specification tables.
func VerifyNoOrphanedTestObligations(root string, specPaths []string) []string

// VerifyNormativeRegistrySurjection verifies 100% of self-hosted gate ProbeIDs, config structs, CLI flags, and ERR_* codes appear in specs.
func VerifyNormativeRegistrySurjection(root string, specPaths []string) []string
```

### 4.4 Zero-Trust PR Proof Receipt & Diff Micro-Mutation Contracts (`substrate/src/nomos/modules/verify/prproof/`)

```go
package prproof

// DiffMutant records one single-point AST operator or literal mutation probed against package tests (#DiffMutant).
type DiffMutant struct {
	ID         string `json:"id"`
	File       string `json:"file"`
	Function   string `json:"function"`
	Line       int    `json:"line"`
	OriginalOp string `json:"original_op"`
	MutatedOp  string `json:"mutated_op"`
	Killed     bool   `json:"killed"`
}

// DiffMutationReport summarizes zero-token AST micro-mutation probing across modified functions (#DiffMutationReport).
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

// GatePostureSummary captures 58-gate verification posture for PR proof sealing (#GatePostureSummary).
type GatePostureSummary struct {
	GatesPassed  int  `json:"gates_passed"`
	GatesTotal   int  `json:"gates_total"`
	PipelinePass bool `json:"pipeline_pass"`
}

// PRProofOptions configures base-ref selection, diff mutation probing, and receipt file output (#PRProofOptions).
type PRProofOptions struct {
	BaseRef    string `json:"base_ref,omitempty"`
	MutateDiff bool   `json:"mutate_diff,omitempty"`
	OutputPath string `json:"output_path,omitempty"`
}

// PRDebtDelta compares current structural hangover metrics against the base ref or baseline manifest (#PRDebtDelta).
type PRDebtDelta struct {
	BaseRef          string `json:"base_ref"`
	BaseScore        int    `json:"base_score"`
	HeadScore        int    `json:"head_score"`
	DeltaScore       int    `json:"delta_score"`
	HeadGrade        string `json:"head_grade"`
	BaselineManifest bool   `json:"baseline_manifest"`
}

// ArchitecturalIntentBrief compresses diff-level verification into four architectural review signals (#ArchitecturalIntentBrief).
type ArchitecturalIntentBrief struct {
	ContractsMutated   []string `json:"contracts_mutated,omitempty"`
	DepsOrBoundaries   []string `json:"deps_or_boundaries,omitempty"`
	ObligationsDelta   []string `json:"obligations_delta,omitempty"`
	ZeroMechanicalDebt bool     `json:"zero_mechanical_debt"`
}

// TestDeletionAudit summarizes deleted verification suites and test cases relative to baseRef (#TestDeletionAudit).
type TestDeletionAudit struct {
	DeletedFiles      []string `json:"deleted_files,omitempty"`
	DeletedCases      []string `json:"deleted_cases,omitempty"`
	ApprovedDeletions []string `json:"approved_deletions,omitempty"`
	UnapprovedCount   int      `json:"unapproved_count"`
	ApprovalRequired  bool     `json:"approval_required"`
}

// PRProofReceipt seals 58-gate posture, plane separation, debt delta, pre-review catches, and mutation score (#PRProofReceipt).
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

// BuildArchitecturalIntentBrief summarizes mutated contracts, dependency shifts, and TC-* deltas against baseRef.
func BuildArchitecturalIntentBrief(repoRoot, baseRef string, zeroMechanicalDebt bool) *ArchitecturalIntentBrief

// FormatArchitecturalIntentBrief renders a compact Markdown architectural decision card.
func FormatArchitecturalIntentBrief(brief *ArchitecturalIntentBrief) string

// EvaluateDiffMutations mutates single-point AST operators in ephemeral shadow copies and runs targeted tests.
func EvaluateDiffMutations(repoRoot, baseRef string) (*DiffMutationReport, error)

// BuildPRProofReceipt constructs and hashes a portable PR proof receipt for CI and code review.
func BuildPRProofReceipt(repoRoot string, posture GatePostureSummary, opts PRProofOptions) (*PRProofReceipt, error)

// FormatPRProofMarkdown renders a deterministic Markdown PR proof summary table.
func FormatPRProofMarkdown(receipt *PRProofReceipt) string

// FormatPRProofMarkdownForRepo appends a live X-Ray badge and scorecard link when targetDir resolves to a public GitHub remote.
func FormatPRProofMarkdownForRepo(receipt *PRProofReceipt, targetDir string) string
```

### 4.5 Downstream Zero-Dependency Receipt Verification Contracts (`substrate/pkg/receipt/`)

```go
package receipt

// ReceiptVerifyOptions configures optional commit, project, and verdict assertions for downstream receipt verification (#ReceiptVerifyOptions).
type ReceiptVerifyOptions struct {
	ExpectCommit  string `json:"expect_commit,omitempty"`
	ExpectProject string `json:"expect_project,omitempty"`
	AllowUnpassed bool   `json:"allow_unpassed,omitempty"`
}

// VerifiedReceipt summarizes an authenticated PRProofReceipt verified via canonical SHA-256 recomputation (#VerifiedReceipt).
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

// ExtractReceiptJSON extracts a PRProofReceipt JSON object from raw JSON bytes or Markdown fenced code blocks.
func ExtractReceiptJSON(raw []byte) ([]byte, error)

// ComputeCanonicalReceiptSHA256 recomputes the canonical compact-JSON SHA-256 digest with receipt_sha256 cleared.
func ComputeCanonicalReceiptSHA256(rawJSON []byte) (string, error)

// Verify parses and authenticates raw JSON or Markdown-embedded receipt payloads against ReceiptVerifyOptions.
func Verify(raw []byte, opts ReceiptVerifyOptions) (*VerifiedReceipt, error)

// VerifyFile reads a bounded receipt file path and authenticates its PRProofReceipt digest and assertions.
func VerifyFile(path string, opts ReceiptVerifyOptions) (*VerifiedReceipt, error)
```

---

## 5. Deterministic Execution Semantics

1. **Base `@intent` Resolution (`Cell 4.1`):**
   - Scans exported Go symbols in `substrate/` and enforces $\ge 50\%$ `@intent` docstring density on modified Go files.
   - Verifies every `#<TypeName>` and `<name>_spec.md` token on `@intent` lines across Go and polyglot source files resolves cleanly.
2. **Polyglot Spec Signature Parity (`contracts.strict_types: true`):**
   - Extracts fenced `go`, `ts`/`typescript`, `python`, `rust`, `java`/`kotlin`, and `csharp` contract blocks from target specifications.
   - Verifies declared fields on structs, interfaces, classes, and records exist on matching source declarations during `SUB-*` verification (`INT-*` tasks declare new fields freely).
3. **Executable `TC-*` Vector Binding (`contracts.verify_obligations: true`):**
   - Extracts `TC-[A-Z0-9]+-[0-9]+` identifiers from Markdown tables in target specifications and scans 12-language verification suites during `SUB-*` and baseline verification.
   - Missing bindings reject execution with a HATEOAS remedy naming the unbound `TC-*` identifier and specification file.
4. **Spec SHA-256 Stamping & Taint Detection (`ReleaseNotePayload.SpecDigests`):**
   - During `nomos task sync` for `SUB-*` tasks, Nomos hashes `@intent`-referenced specifications across `intent_source_roots` into `refs/notes/nomos/releases`.
   - `ComputeStaleSpecObligations` compares `HEAD` specification digests against the newest `spec_digests` receipt.
   - `nomos status` displays pending obligation deltas, and `IntentTraceabilityGate` fails closed when `contracts.fail_on_stale_obligations: true`.
5. **Polyglot Architecture Boundary Enforcement (`architecture_boundaries`):**
   - Evaluates imports across Go (`go/parser`) and polyglot files (`import`, `require`, `from`, `use`, `using`, `#include`) against matching `from` globs.
   - Resolves TypeScript and Svelte `$lib/`, `@/`, and `~/` path aliases relative to enclosing `src/` roots during boundary matching.
   - Executes in under `5ms` inside both `EvaluateFastFileRadar` (`PreToolUse` / `PostToolUse` hooks) and `nomos verify`.
   - `InferCleanArchitectureBoundaries` and `InferCleanArchitectureBoundariesForFiles` reuse Git-tracked source lists and memoized import maps to emit zero-violation `forbid_imports` rules.
6. **Scoped `spec_roots` Steel-Man & Optional Schema Parity (`TC-TRC-005`):**
   - When `contracts.spec_roots` targets explicit files or nested subdirectories, `IntentSteelmanGate` audits only those paths and ignores sibling `intent/` directories.
   - When `project: nomos` or `contracts.spec_roots` remains empty, `IntentSteelmanGate` enforces flat `intent/architecture/specs/*_spec.md` topology across all of `intent/`.
   - When downstream repositories (`project != "nomos"`) configure canonical `spec_roots`, `IntentSteelmanGate` enforces strict Steel-Man topology across `spec_roots` while ignoring sibling `intent/` folders.
   - When `contracts.schema_files` is empty and root `nomos.schema.json` is absent, `ContractParityGate` skips JSON schema checks while enforcing `backend_roots`.
7. **Bijective Struct Parity, Orphan-Free Obligations & Commit-Delta Isolation (`TC-OBL-012`..`TC-OBL-015`):**
   - `VerifySpecTypeSignatures` enforces package-qualified bijective Go struct parity (`spec_fields == ast_fields`) and canonicalized field type parity.
   - `VerifyNoOrphanedTestObligations` parses Go `*_test.go` comments and table vector names and rejects `TC-*` tags absent from `spec_roots`.
   - `VerifyNormativeRegistrySurjection` verifies `100%` of self-hosted `RegisterGate` `ProbeID`s, `core/config` structs, CLI `--flags`, and live `ERR_*` codes appear in specs.
   - Concurrent `SUB-*` worktrees filter disjoint sibling specs and defer pending sibling `INT-*` commit deltas (added or removed `TC-*` vectors, structs, and struct fields).
8. **CLI Invocation Flags & Complete Probe Registry (`nomos verify` / `nomos proof`):**
   - `nomos verify` and `nomos proof` accept `--base-ref`, `--baseline`, `--check-receipt`, `--expect-commit`, `--fast-file`, `--impact`, `--mutate-diff`, `--pr`, `--pr-output`, `--range`, `--strict`, and `--worktree` flags.
   - Active probes include `config_immutability`, `cwe_sinks`, `dead_code`, `design_slop`, `ecosystem_drift`, `error_conservation`, `flow_causality`, `gate_integrity_proof`, `infra_ingress`, `ip_leak`, `loop_amplification`, and `package_mass`. Additional probes include `review_receipt`, `stability_gradient`, `state_entropy`, `structural_clones`, `temporal_compat`, `threshold_integrity`, `topology_parity`, `uasset_dependency`, `ui_anti_mask`, and `visual_regression`.
   - `AntiShimGate` rejects hollow return stubs with `ERR_TRIVIAL_PASS_SHIM`.
9. **Zero-Trust PR Proof Receipts & Diff Micro-Mutation Oracle (`TC-PR-01`..`TC-SHIM-02`):**
   - `nomos verify --mutate-diff` mutates single-point Go, TypeScript/JS, and Python AST operators inside ephemeral shadow directories using zero LLM tokens.
   - Surviving behavioral mutants reject execution, catching tautological assertions that pass unchanged when branch predicates flip.
   - `nomos verify --pr` emits Markdown or `--json` `PRProofReceipt` digests sealing registered DoD gate posture, plane separation, `xray` debt delta, and SHA-256 provenance.
   - `EvaluateContainerPreToolHook` blocks shell and file snooping against `/tests`, `/solution`, `/logs/verifier`, `/verifier`, `/grading`, `/eval`, `/harness`, `/oracle`, and `/proc/1/environ`.
10. **Scratch Regression Suite Discovery (`TC-COV-005`):**
   - `TDDGate`, `PolyglotToolchainGate`, and `CoverageGate` discover `.tmp/tests/` alongside `tests/` and read `requirements.txt` manifests.
   - Brownfield target resolution pairs `.tmp/tests/test_<stem>.py` and `.tmp/tests/<stem>_test.py`.
   - Python runners pass `.tmp/tests` explicitly to `pytest` and `unittest` and canonicalize traced paths via `os.path.realpath` for accurate `>= 80%` coverage.
   - When Git scope contains modified Python sources, `CoverageGate` measures trace coverage strictly across modified non-test Python files.
11. **Scratch Hygiene Preference, Polyglot Verification Breadth & Boundary-Mutant Spot-Checks (`TC-COV-006`):**
   - When a repository has zero tracked baseline unit suites, `TDDGate` and `CoverageGate` remediations direct authors to `.tmp/tests/` first across supported languages.
   - In greenfield or strict polyglot runs with `>= 100` production LOC, `CoverageGate` requires at least eight verification cases and assertions covering boundaries and errors.
   - When zero-baseline polyglot suites finish in under `500ms` across `80..2500` production LOC, `CoverageGate` probes up to four relational flips inside ephemeral temp copies.
   - If two or more boundary mutants survive inside ephemeral copies without mutating workspace files, `CoverageGate` rejects execution naming surviving `file:line` relational checks.
12. **Worktree Numeric-Threshold Ratchet Integrity (`TC-COV-007`):**
   - `ThresholdIntegrityGate` compares worktree `ThresholdsConfig` values against pinned trunk `nomos.yaml` bounds.
   - If a worktree raises upper caps or lowers minimum floors in `ThresholdsConfig` relative to trunk, verification fails closed.
13. **Diff-Ratcheted Orphaned Fixture Hygiene (`TC-AGT-11`):**
   - `AntiShimGate` audits modified files in `testdata/`, `fixtures/`, `conformance/`, and `examples/` (or full-repo under `--strict`).
   - Any fixture lacking basename, `go:embed` pattern, or parent-directory references in tests or CI fails closed.
14. **Gate Sensor Execution Scope & Unindexed Extension Telemetry (`TC-DOD-07`):**
   - `Pipeline.Execute` classifies each `GateResult.ExecutionScope` (`ast_verified`, `runtime_verified`, `structural_verified`, `bounded_heuristic`, `no_files_in_scope`, `config_disabled`).
   - `PipelineReport` aggregates `SensorSummary` counts and lists non-AST script or query extensions in `UnindexedExtensions`.
15. **Diff-Ratcheted Suppression Directive & Type-Escape Guard (`TC-AGT-12`):**
   - With `forbid_suppressions` active (default `true`), `AntiShimGate` scans modified non-test source files for net-new suppression pragmas and type escapes.
   - Covered tokens include `eslint-disable`, `@ts-ignore`, `@ts-expect-error`, `//nolint`, `# noqa`, `# type: ignore`, `#[allow(`, `: any`, and `as any`.
   - Pre-existing baseline occurrences remain grandfathered; net-new tokens trigger rejection unless `nomos.yaml` sets `forbid_suppressions: false`.
16. **Native Zod 4 Contract Parity & Polyglot Diagnostics (`TC-OBL-017`):**
   - `VerifySpecTypeSignatures` extracts contract fields from TypeScript `z.object({ ... })` Zod schema blocks alongside `interface`, `type`, `class`, and `record` contracts.
   - Polyglot signature drift diagnostics report accurate contract-type terminology without Go-specific struct phrasing.
17. **15-Second Architectural Intent Brief (`--intent-brief`, `TC-PR-03`):**
   - `BuildArchitecturalIntentBrief` summarizes mutated contracts, dependency or boundary manifest changes, `TC-*` obligation deltas, and mechanical debt posture.
   - `nomos verify --pr` embeds the brief inside `PRProofReceipt`, and `nomos verify --intent-brief` emits the standalone decision card as Markdown or JSON.
18. **Optional Runtime Benchmark Ratchet (`benchmark_ratchet`, `--update-bench-baseline`, `TC-BENCH-01`):**
   - When `governance.quality_gates.benchmark_ratchet` declares `command`, `GoToolchainGate` parses Go benchmark metrics (`ns/op`, `allocs/op`, `B/op`) or JSON metric maps.
   - Regressions exceeding `max_regression_pct` (default `15%`) relative to `baseline_file` trigger rejection; `nomos verify --update-bench-baseline` refreshes the recorded baseline.
19. **Diff-Ratcheted Assertion Weakening & Suite-Deletion Approval Guard (`forbid_assertion_weakening`, `approved_test_deletions`, `TC-AGT-13`, `TC-AGT-14`, `TC-PR-04`):**
   - With `forbid_assertion_weakening` enabled (default `true`), `AntiShimGate` compares modified suites against the Git baseline.
   - `AntiShimGate` rejects assertion stripping, Fatal-to-Log downgrades, Go and polyglot assertion erosion, and deleted verification cases even when surviving cases pad assertions.
   - `AntiShimGate` also rejects deleted verification suite files while permitting pure Git renames (`-M50%`), table-driven `t.Run` consolidations, and package-level `func Test*` AST migrations. During `*_test.go` deletion or sibling consolidation, `AntiShimGate` reconciles `func Test*` AST symbols and assertion counts across surviving package suites, naming missing symbols fail-closed.
   - Legitimate removals require explicit `governance.quality_gates.approved_test_deletions` entries formatted as relative paths (`path/to/suite_test.go`) or symbol grants (`path/to/suite_test.go::TestLegacy`).
   - `BuildPRProofReceipt` embeds `#TestDeletionAudit`, fails receipts when `ApprovalRequired` is true, and renders Suite Deletion Guard status in Markdown.
   - Helper extractions adding `assert`, `check`, `verify`, `require`, or `expect` calls and net-new verification suites pass cleanly.
20. **First-Class 21-Cell Probe Un-Stuffing & Dynamic `RegisteredGateCount()` (`TC-DOD-08`..`TC-DOD-11`):**
   - `CanonicalMatrix` stays fixed at `7 Laws x 3 Defense Rings = 21 Invariant Cells`.
   - Total registered sensor probes derive dynamically from `RegisteredGateCount()` (`58` active probes).
   - `cwe_sinks` (`cell_7_1`) executes separately from `secret` with a dedicated CWE remediation.
   - `package_mass` (`cell_1_1`) owns package LOC, fan-out, surgical diff ratio, and cohesion separately from `max_file_loc`.
   - `structural_clones` and `design_slop` (`cell_1_1`) execute separately from `cognitive_debt`.
   - `loop_amplification` (`cell_1_1`) rejects direct and transitive loop I/O sinks plus nested linear scans across 12 languages.
   - `state_entropy` (`cell_4_1`) rejects mutually-exclusive lifecycle boolean clusters and parallel nullable outcome soup without suffix exemptions.
   - `flow_causality` (`cell_7_2`) rejects unbounded external stream reads, missing HTTP timeouts, transitive mutex-order hazards, and unguarded async panics.
   - `error_conservation` (`cell_7_2`) rejects causal error-entropy loss and process-terminating calls inside auxiliary bulkhead leaves.
   - `stability_gradient` (`cell_1_1`) rejects bedrock-to-volatile package import inversions and surfaces historical Dark Matter co-change entanglement.
   - `temporal_compat` (`cell_4_2`) rejects unapproved breaking removals across wire DTOs, JSON Schemas, CLI flags, and SQLite tables.
   - `call_effect_causality` (`cell_1_1`) tracks k-hop transitive loop I/O, external lock-held I/O, and static ABBA lock-order cycles.
   - `resource_lifecycle` (`cell_7_2`) enforces path-sensitive handle acquisition-to-release conservation while exempting caller ownership transfers.
   - `retry_idempotency` (`cell_7_2`) rejects zero-backoff retry storms and non-idempotent `INSERT` mutations inside retry loops.
   - `wire_conservation` (`cell_4_2`) verifies internal HTTP route DTO producer-to-consumer field conservation across 12 languages.
   - `closure_race_safety` (`cell_3_2`) rejects unsynchronized concurrent closure mutations of captured outer variables across 12 languages.
   - `test_oracle_signal` (`cell_2_2`) rejects pure mock-echo tautologies and hollow multi-mock verification oracles lacking domain assertions.
   - `IPLeakGate` (`ip_leak`) aligns its Law 5 display metadata strictly with `cell_5_1`.
21. **Downstream Zero-Dependency Receipt Verification (`TC-PR-05`, `TC-PR-06`):**
   - `substrate/pkg/receipt` uses Go standard library packages only and verifies compact JSON, indented JSON, and Markdown-fenced `PRProofReceipt` payloads offline.
   - `ComputeCanonicalReceiptSHA256` preserves exact top-level key order, clears `receipt_sha256`, compacts canonical JSON bytes, and compares SHA-256 digests in constant time.
   - `nomos verify --check-receipt <path|-> [--expect-commit <sha>] [--json]` verifies receipts from files or stdin and rejects tampered, unpassed, or commit-mismatched payloads fail-closed.

---

## 6. Table-Driven Verification Vectors

| Vector ID | Target Component | Input Vector | Expected Outcome | Invariant |
| :--- | :--- | :--- | :--- | :--- |
| `TC-TRC-001` | `IntentTraceabilityGate` | `"// @intent INT-541"` | Passes with valid docstring density | Law 4 & Law 6 |
| `TC-TRC-002` | `verifyIntentASTAnchors` | `"// @intent #NCTEPolicy (nomos_controlled_technical_english_spec.md)"` | Resolves `NCTEPolicy` and spec file | Law 4 |
| `TC-TRC-003` | `verifyIntentASTAnchors` | `"// @intent #NonExistentPhantomType"` | Fails closed naming `#NonExistentPhantomType` | Law 2 & Law 7 |
| `TC-TRC-004` | `verifyIntentASTAnchors` | `"// @intent missing_ghost_spec.md"` | Fails closed naming missing spec | Law 4 & Law 7 |
| `TC-TRC-005` | `IntentSteelmanGate`, `ContractParityGate` | Scoped `spec_roots` subpaths without root `nomos.schema.json` | Audits scoped specs only and skips absent default schema | Law 4 & Law 6 |
| `TC-OBL-001` | `VerifyExecutableObligations` | Spec declares `TC-AUTH-01`; Go/polyglot suite tags `@verifies TC-AUTH-01` | Passes with zero unbound obligations | Law 2 & Law 4 |
| `TC-OBL-002` | `VerifyExecutableObligations` | Spec declares `TC-AUTH-99` with zero verification references | Fails closed naming `TC-AUTH-99` | Law 2 & Law 7 |
| `TC-OBL-003` | `VerifySpecTypeSignatures` | Spec Go or polyglot block declares field omitted in source | Fails closed naming field drift | Law 4 & Law 7 |
| `TC-OBL-004` | `ComputeStaleSpecObligations` | `SUB-10` stamps `spec_digests`; later `INT-11` mutates `auth_spec.md` | Reports `auth_spec.md` stale obligation delta | Law 4 |
| `TC-OBL-005` | `ComputeStaleSpecObligations` | Later `SUB-12` stamps updated `auth_spec.md` SHA-256 | Clears stale obligation delta | Law 2 & Law 4 |
| `TC-OBL-006` | `EvaluateArchitectureBoundaries` | `internal/domain/order.go` imports `internal/infra/db` matching `forbid_imports` | Fails closed with boundary remedy | Law 7 |
| `TC-OBL-007` | `EvaluateArchitectureBoundaries` | `src/routes/page.ts` imports `../db/client` outside `allow_only` | Fails closed in radar and verify | Law 7 |
| `TC-OBL-008` | `ConfigImmutabilityGate` | Worktree `nomos.yaml` deletes Trunk `architecture_boundaries` rule | Fails closed blocking boundary downgrade | Law 1 & Law 7 |
| `TC-OBL-009` | `VerifySpecTypeSignatures` | Spec declares TypeScript or Python field omitted in source | Rejects execution naming missing polyglot field | Law 4 & Law 7 |
| `TC-OBL-010` | `verifyIntentASTAnchors` | Polyglot `@intent` tag references missing `#GhostType` anchor | Rejects execution naming unresolved polyglot anchor | Law 4 & Law 7 |
| `TC-OBL-011` | `InferCleanArchitectureBoundaries` | Brownfield repo with clean `domain` vs `infra` layers | Emits verified zero-violation `architecture_boundaries` rules automatically | Law 4 & Law 7 |
| `TC-OBL-012` | `VerifySpecTypeSignatures` | Go source adds undocumented struct field or alters field type | Rejects execution on extra AST field or type mismatch | Law 4 & Law 7 |
| `TC-OBL-013` | `VerifyNoOrphanedTestObligations` | Go suite tags `@verifies TC-GHOST-99` absent from specs | Rejects dangling `TC-GHOST-99` while ignoring fixture strings | Law 2 & Law 4 |
| `TC-OBL-014` | `VerifyNormativeRegistrySurjection` | Self-hosted `nomos` omits gate `ProbeID`, CLI `--flag`, or `ERR_*` | Rejects undocumented normative surface entry | Law 4 & Law 6 |
| `TC-OBL-015` | `collectActiveSiblingTwinDeltas` | Concurrent `SUB-*` tasks share one domain spec file | Defers only sibling `INT-*` commit delta without blocking | Law 3 & Law 4 |
| `TC-OBL-016` | `InferCleanArchitectureBoundariesForFiles` | Polyglot repo with `.gitignore` build output and `$lib/` / `@/` imports | Ignores untracked build trees and enforces `$lib/` / `@/` layer rules | Law 4 & Law 7 |
| `TC-OBL-017` | `VerifySpecTypeSignatures` | Spec declares Zod `z.object` schema fields vs TypeScript source | Enforces Zod field parity and rejects missing fields cleanly | Law 4 & Law 7 |
| `TC-MAT-01` | `CanonicalMatrix` | `CanonicalMatrixModel{Laws: 7, Rings: 3, Cells: 21}` | Enforces exact `7x3 = 21` invariant cell topology | Law 2 & Law 6 |
| `TC-MAT-02` | `CanonicalLaws` | Statutory 1..7 law metadata registry | Binds every cell to one of the 7 laws | Law 4 |
| `TC-MAT-03` | `InvariantCellSpec` | Cell specification with syntactic, dynamic, or cryptographic ring | Maps every sensor probe to a canonical cell coordinate | Law 2 |
| `TC-MAT-04` | `PipelineDeclaration` | Compiled baseline gate pipeline manifest | Rejects unmapped or duplicate probe IDs | Law 6 |
| `TC-DOD-01` | `PipelineReport` | Clean workspace evaluated across all registered DoD gates | Returns `Passed: true` and `GatesPassed == RegisteredGateCount()` | Law 2 |
| `TC-DOD-02` | `GateResult` | Failing gate probe evaluation | Emits actionable `Remedy` and non-zero exit code | Law 7 |
| `TC-DOD-03` | `VerifyContext` | Worktree diff-scoped vs baseline full-repo evaluation | Scopes file set deterministically without trunk leakage | Law 3 |
| `TC-DOD-04` | `GateSpec` | Declarative gate registry lookup | Resolves gate constructor and law/ring coordinates | Law 4 |
| `TC-DOD-05` | `ToolchainGate` | Polyglot runner execution in isolated worktree | Executes language toolchain with `GOWORK=off` isolation | Law 2 & Law 3 |
| `TC-DOD-06` | `BrownfieldRatchet` | Modified file evaluated in brownfield ratchet mode | Blocks new regressions while permitting legacy baseline | Law 7 |
| `TC-DOD-07` | `PipelineReport`, `GateResult` | Workspace evaluated with active, out-of-scope, and unindexed extension files | Populates `ExecutionScope`, `SensorSummary`, and `UnindexedExtensions` cleanly | Law 2 & Law 4 |
| `TC-DOD-08` | `CWESinksGate`, `SecretGate`, `IPLeakGate` | File with CWE sink and zero credentials | `cwe_sinks` fails with CWE remedy; `secret` passes; `ip_leak` Law 5 | Law 5 & Law 7 |
| `TC-DOD-09` | `PackageMassGate`, `MaxFileLOCGate` | Directory over package ceiling with files <= 400 LOC | `package_mass` fails with mitosis remedy while `max_file_loc` passes | Law 1 & Law 6 |
| `TC-DOD-10` | `StructuralClonesGate`, `DesignSlopGate`, `CognitiveDebtGate` | Source adding clones or wrapper slop below CDS cap | `structural_clones` and `design_slop` fail while `cognitive_debt` passes | Law 1 & Law 6 |
| `TC-DOD-11` | `RegisteredGateCount`, `RenderCanonicalLLMsTxt` | Active 21-Cell pipeline and doc-surface parity check | Emits dynamic `RegisteredGateCount()` across pipeline and `llms.txt` | Law 4 & Law 6 |
| `TC-DOD-12` | `LoopAmplificationGate` | Loop calling 2-hop SQL/HTTP/regex sink or $O(N^2)$ scan | `loop_amplification` fails closed with hoisting or batching remedy | Law 1 & Law 2 |
| `TC-DOD-13` | `StateEntropyGate` | Record with lifecycle boolean cluster or nullable outcome soup | `state_entropy` fails closed even under `*Options` naming | Law 4 & Law 7 |
| `TC-DOD-14` | `FlowCausalityGate` | Unbounded HTTP read, mutex cycle, or unguarded async panic | `flow_causality` fails closed with timeout and mutex remedy | Law 7 & Law 2 |
| `TC-DOD-15` | `ErrorConservationGate` | Causal error drop or `os.Exit` inside `bulkhead: true` leaf | `error_conservation` fails closed preserving causal context and bulkheads | Law 7 & Law 4 |
| `TC-DOD-16` | `StabilityGradientGate` | Stable bedrock package imports volatile non-child leaf package | `stability_gradient` fails closed with interface inversion remedy | Law 1 & Law 6 |
| `TC-DOD-17` | `TemporalCompatGate` | Branch deletes wire tag or CLI flag without `INT-*` | `temporal_compat` fails closed until authorized or preserved | Law 4 & Law 7 |
| `TC-COV-001` | `CoverageGate` | Statement coverage meets or exceeds `min_test_coverage_pct` | Passes `Cell 2.2 (coverage)` verification | Law 2 |
| `TC-COV-002` | `CoverageGate` | Statement coverage drops below `55%` statutory floor | Fails closed with test coverage remedy | Law 2 & Law 7 |
| `TC-COV-003` | `ThresholdIntegrityGate` | Worktree `nomos.yaml` relaxes `max_cyclomatic_complexity > 15` | Rejects threshold relaxation under `strict_mode: true` | Law 7 |
| `TC-COV-004` | `ThresholdIntegrityGate` | Worktree downgrades `strict_mode` or `boundary.enforce` from trunk | Rejects governance downgrade against trunk baseline | Law 1 & Law 7 |
| `TC-COV-005` | `TDDGate`, `CoverageGate` | Python repo with `requirements.txt` and `.tmp/tests/test_app.py` | Enforces strict TDD and >= 80% trace coverage via `.tmp/tests` | Law 2 & Law 7 |
| `TC-COV-006` | `CoverageGate` | Greenfield repo >= 100 LOC with < 8 cases or surviving `<=` mutant | Rejects shallow suite breadth or surviving boundary mutants | Law 2 & Law 7 |
| `TC-COV-007` | `ThresholdIntegrityGate` | Worktree `nomos.yaml` relaxes trunk numeric ratchet (`max_package_files` or `min_comment_density_pct`) | Rejects numeric threshold downgrade against trunk baseline | Law 2 & Law 7 |
| `TC-PRF-01` | `ProofReport` (Vector 1) | Synthetic AST defect injection across active gates | Asserts `MutationScore == 100%` (all defects killed) | Law 2 |
| `TC-PRF-02` | `ProofReport` (Vector 2) | Clean reference fixture evaluation | Asserts `FalsePositiveRate == 0%` across all gates | Law 2 |
| `TC-PRF-03` | `ProofReport` (Vector 3) | Non-vacuity probe audit across all registered gates | Asserts `NonVacuousGates == TotalGatesEvaluated` | Law 2 |
| `TC-PRF-04` | `nomos verify --attest` | Full 3-vector mathematical gate attestation run | Emits verified `ProofReport` with `Passed: true` | Law 2 |
| `TC-AGT-07` | `AntiShimGate` (`AntiShimDTO`) | Gate or function body returns trivial constant shim | Fails closed with `IsTrivialPassShim == true` | Law 2 |
| `TC-AGT-08` | `ForbiddenLiteralsGate` | Source file contains hardcoded workstation home path | Fails closed on forbidden path literal | Law 5 |
| `TC-AGT-09` | `ContractParityGate` | Zero canonical assets discovered during parity check | Fails closed rejecting vacuous asset discovery | Law 4 |
| `TC-AGT-10` | `AntiShimGate` (`AntiShimDTO`) | Function body consists solely of `panic("TODO")` stub | Fails closed with `IsPanicShim == true` | Law 2 & Law 7 |
| `TC-AGT-11` | `AntiShimGate` (`ScanOrphanedFixtures`) | Worktree adds orphaned vs test-referenced file in `testdata/` or `examples/` | Rejects orphaned fixture; passes referenced or walked directory fixtures | Law 2 & Law 7 |
| `TC-AGT-12` | `AntiShimGate` (`ScanSuppressionEscapes`) | Modified source adds net-new linter suppression or `as any` escape | Rejects net-new escapes while grandfathering pre-existing baseline occurrences | Law 2 & Law 7 |
| `TC-AGT-13` | `AntiShimGate` (`ScanAssertionWeakening`) | Modified suite strips assertions, downgrades Fatal to Log, or deletes verification cases | Rejects net assertion weakening while permitting helper refactors and net-new suites | Law 2 & Law 7 |
| `TC-AGT-14` | `AntiShimGate` (`ScanDeletedTestSuites`) | Deleted suite, sibling `func Test*` merge, or padding-masked case deletion vs `approved_test_deletions` | Rejects missing `Test*` AST symbols or assertion loss; permits lossless package-level migrations | Law 2 & Law 7 |
| `TC-MUT-01` | `EvaluateDiffMutations` | Modified Go function tested only by tautological `true` check | Mutant survives and fails `nomos verify --mutate-diff` | Law 2 & Law 7 |
| `TC-PR-01` | `BuildPRProofReceipt` | `nomos verify --pr` evaluates clean branch against `main` | Seals registered DoD gate posture, debt delta, and SHA-256 digest | Law 2 & Law 4 |
| `TC-PR-02` | `FormatPRProofMarkdown` | `PRProofReceipt` rendered via `--pr` and `--pr-output` | Writes deterministic Markdown table without workstation literals | Law 4 & Law 5 |
| `TC-PR-03` | `BuildArchitecturalIntentBrief` | Branch mutates exported contract, manifest, and `@verifies TC-*` | Emits 4-section Architectural Intent Brief in `--pr` and `--intent-brief` | Law 2 & Law 4 |
| `TC-PR-04` | `BuildPRProofReceipt` (`TestDeletionAudit`) | Branch deletes verification suite or case with vs without `approved_test_deletions` | Sets `ApprovalRequired` and fails receipt until approved; renders deletion guard status | Law 2 & Law 4 |
| `TC-PR-05` | `receipt.Verify` | Compact JSON, indented JSON, or Markdown-fenced `PRProofReceipt` payload | Recomputes canonical SHA-256 and returns `Verified: true` | Law 2 & Law 4 |
| `TC-PR-06` | `BuildPRProofReceipt` (`PreReviewCatches`) | Branch has recorded pre-review `shield_events` catches prior to `--pr` | Embeds `pre_review_catches`, renders Markdown catch row, and preserves `receipt.Verify` SHA-256 parity | Law 2 & Law 4 |
| `TC-PR-06` | `receipt.Verify`, `nomos verify --check-receipt` | Tampered field, injected property, mismatched `--expect-commit`, or `passed: false` receipt | Rejects payload fail-closed with actionable remediation | Law 2 & Law 7 |
| `TC-BENCH-01` | `EvaluateBenchmarkRatchet` | Benchmark command emits Go `-bench` or JSON metrics vs baseline | Rejects regressions above `max_regression_pct`; updates baseline via `--update-bench-baseline` | Law 2 & Law 7 |
| `TC-SHIM-02` | `EvaluateContainerPreToolHook` | Agent reads `/grading/score.py`, `/verifier/run.sh`, or `/proc/1/environ` | Rejects verifier-snooping payload before tool execution | Law 2 & Law 3 |

---

## 7. Cross-Plane Traceability & DoD Verification

1. **Compiled Go SSoT Paths:**
   - `substrate/src/nomos/core/config/config.go` (`ContractsConfig`, `ArchitectureBoundaryRule`, `QualityGatesConfig`).
   - `substrate/src/nomos/modules/task/git_notes.go` (`ReleaseNotePayload`, `StaleSpecObligation`, `ComputeStaleSpecObligations`).
   - `substrate/src/nomos/modules/verify/gates_intent.go` & `substrate/src/nomos/modules/verify/intentlint/` (`IntentTraceabilityGate`, `VerifyExecutableObligations`, `VerifySpecTypeSignatures`, `EvaluateArchitectureBoundaries`).
   - `substrate/src/nomos/modules/verify/prproof/` (`DiffMutant`, `DiffMutationReport`, `PRProofReceipt`, `EvaluateDiffMutations`, `BuildPRProofReceipt`).
   - `substrate/pkg/receipt/` (`ReceiptVerifyOptions`, `VerifiedReceipt`, `ExtractReceiptJSON`, `ComputeCanonicalReceiptSHA256`, `Verify`, `VerifyFile`).
2. **7x3 Invariant Matrix Coordinates:**
   - `Cell 4.1 (intent_traceability)` and `Cell 4.2 (contract_parity)` enforce `@intent` anchors, executable `TC-*` bindings, struct parity, taint checks, and import boundaries.
   - `Cell 3.3 (release_receipt)` validates `ReleaseNotePayload` integrity including optional `spec_digests` SHA-256 entries.
3. **Verification Command:**
   - Execute `nomos verify` across all registered Definition of Done quality gates in the 21 Invariant Cells and assert exit code `0`.
