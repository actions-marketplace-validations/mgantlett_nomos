package verify

import (
	"fmt"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// Ring constants represent the three orthogonal defense rings of the Nomos DoD.
const (
	RingSyntactic     = "syntactic"
	RingDynamic       = "dynamic"
	RingCryptographic = "cryptographic"
)

// CanonicalMatrixModel represents the finite 7x3 Invariant Cells of the Nomos DoD (#CanonicalMatrix).
type CanonicalMatrixModel struct {
	Laws  int `json:"laws"`
	Rings int `json:"rings"`
	Cells int `json:"cells"`
}

// CanonicalMatrix is the singleton 7x3 Definition of Done matrix definition.
var CanonicalMatrix = CanonicalMatrixModel{Laws: 7, Rings: 3, Cells: 21}

// LawInfo defines the canonical metadata for one of the Seven Laws of Deterministic Engineering.
type LawInfo struct {
	Law         int    `json:"law"`
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	Description string `json:"description"`
}

// CanonicalLaws lists the Seven Laws of Nomos in statutory order.
var CanonicalLaws = [7]LawInfo{
	{1, "The Dual-Core Inversion Law", "Governance & Control", "Substrate Go core governs state & execution; Tier 1 agent operates as bounded co-processor."},
	{2, "The Non-Verbal Proof Law", "Epistemology & Verification", "Zero trust in conversational claims; correctness requires compilation exit 0 and AST proof."},
	{3, "The Hermetic Worktree Law", "State & Isolation", "Protected trunk branches are physically read-only; mutations occur strictly in isolated worktrees."},
	{4, "The Single Source of Truth Law", "Contracts & Schemas", "Every contract, schema, and config possesses exactly one compiled Go SSoT with byte parity."},
	{5, "The Zero-Hardcoded-Path Law", "Portability & Environment", "Path literals and repository structures strictly prohibited; paths resolve dynamically."},
	{6, "The Canonical Singularity Law", "Action Space & Surface", "Zero aliases, duplicates, or convenience wrappers tolerated in CLI engines or contract schemas."},
	{7, "The Fail-Closed Pre-Flight Law", "Safety & Budgets", "Mutations require explicit declarative configuration and pass mandatory DoD quality gates."},
}

// InvariantCellSpec defines the declarative schema for each of the 21 Invariant Cells in the 7x3 matrix.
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

// LawReport summarizes the verification outcome of a single Law.
type LawReport struct {
	Law            int           `json:"law"`
	Name           string        `json:"name"`
	Domain         string        `json:"domain"`
	Passed         bool          `json:"passed"`
	TotalCells     int           `json:"total_cells"`
	PassedCells    int           `json:"passed_cells"`
	Cells          []*CellReport `json:"cells"`
	DurationMicros int64         `json:"duration_micros"`
}

// CellReport summarizes the evaluation of one of the 21 Invariant Cells.
type CellReport struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Law            int                  `json:"law"`
	Ring           string               `json:"ring"`
	Domain         string               `json:"domain"`
	Passed         bool                 `json:"passed"`
	Remedy         string               `json:"remedy,omitempty"`
	ProbeCount     int                  `json:"probe_count"`
	PassedProbes   int                  `json:"passed_probes"`
	Probes         []*vscope.GateResult `json:"probes"`
	DurationMicros int64                `json:"duration_micros"`
}

func newCell(id, name string, law int, ring, remedy string, probes ...string) InvariantCellSpec {
	return InvariantCellSpec{
		ID:       id,
		Name:     name,
		Law:      law,
		Ring:     ring,
		Domain:   CanonicalLaws[law-1].Domain,
		Phase:    "REVIEW",
		Enabled:  true,
		Remedy:   remedy,
		ProbeIDs: probes,
	}
}

// DefaultBaselineCells returns the canonical 21 Invariant Cells mapping the subordinate sensor probes.
func DefaultBaselineCells() []InvariantCellSpec {
	return []InvariantCellSpec{
		newCell("cell_1_1", "Syntactic Cognitive Budget Invariant", 1, RingSyntactic, "reduce cyclomatic complexity, file length, cognitive debt, and eliminate UI anti-mask shims (Law 1)", "complexity", "max_file_loc", "package_mass", "cognitive_debt", "structural_clones", "design_slop", "loop_amplification", "call_effect_causality", "stability_gradient", "boundary", "ui_anti_mask"),
		newCell("cell_1_2", "Phase Discipline State Machine Invariant", 1, RingDynamic, "verify phase state transitions adhere to IDLE->PLAN->EDIT->REVIEW->SYNC (Law 1)", "phase_discipline"),
		newCell("cell_1_3", "CapBAC Task Lease Authorization Invariant", 1, RingCryptographic, "ensure mutations possess a cryptographically valid active task lease (Law 1/7)", "capbac_lease"),
		newCell("cell_2_1", "AST Code Veracity Invariant", 2, RingSyntactic, "author TDD test pairs, eliminate placeholder shims, document exported symbols, prune dead code, and verify binary asset references (Law 2)", "tdd", "anti_shim", "docstrings", "dead_code", "uasset_dependency"),
		newCell("cell_2_2", "Polyglot Test Execution & Coverage Invariant", 2, RingDynamic, "all unit tests must pass with exit code 0, meet statement coverage thresholds, and satisfy perceptual visual fidelity (Law 2)", "go_toolchain", "coverage", "visual_regression", "test_oracle_signal"),
		newCell("cell_2_3", "Gate Mathematical Integrity & 2PC Receipt Invariant", 2, RingCryptographic, "verify mathematical gate mutation integrity (100% mutant kill, 0% FPR) and 2PC walkthrough receipt (Law 2)", "review_receipt", "gate_integrity_proof"),
		newCell("cell_3_1", "Worktree Boundaries Invariant", 3, RingSyntactic, "unstage files outside active task worktree boundary (Law 3)", "staged_boundaries"),
		newCell("cell_3_2", "Hermetic Worktree & Git Subprocess Invariant", 3, RingDynamic, "execute mutations strictly in isolated worktrees and route git commands through SafeGitCommand (Law 3)", "hermetic_worktree", "git_hygiene", "ecosystem_drift", "closure_race_safety"),
		newCell("cell_3_3", "Two-Phase Commit Release Receipt Invariant", 3, RingCryptographic, "release commits must be attested in Git Notes (refs/notes/nomos/releases) via 2PC sync (Law 3)", "release_receipt"),
		newCell("cell_4_1", "SSoT Broken Link & Traceability Invariant", 4, RingSyntactic, "fix broken links, validate Intent frontmatter, and tag exported symbols with valid Go AST/spec anchors (Law 4)", "broken_wire", "intent_traceability", "intent_steelman", "state_entropy"),
		newCell("cell_4_2", "Contract Schema Integrity Invariant", 4, RingDynamic, "synchronize frontend TypeScript DTOs and Zod schemas with compiled Go structs (Law 4)", "contract_parity", "temporal_compat", "wire_conservation"),
		newCell("cell_4_3", "Intent Substrate Byte Parity Invariant", 4, RingCryptographic, "ensure perfect byte parity between intent schemas, rules, directives, and embedded Go assets (Law 4)", "intent_parity"),
		newCell("cell_5_1", "Portability & Forbidden Literals Invariant", 5, RingSyntactic, "eliminate hardcoded workstation paths, proprietary IP leaks, and duplicate magic strings (Law 5)", "forbidden_literals", "ip_leak", "magic_strings", "magic_string_duplication"),
		newCell("cell_5_2", "Dynamic Ingress & Port Ingress Invariant", 5, RingDynamic, "declare all environment variables in .env.example and synchronize reverse proxy ingress routes (Law 5)", "infra_ingress"),
		newCell("cell_5_3", "Multi-Seat Topology Parity Invariant", 5, RingCryptographic, "synchronize multi-seat environment configuration and daemon port topology (Law 5)", "topology_parity"),
		newCell("cell_6_1", "Commit Schema Invariant", 6, RingSyntactic, "format commit messages as [<KEY>] <type>(<scope>): <summary> with flowing rationale prose and Task: <KEY> trailer (Law 6)", "commit_schema"),
		newCell("cell_6_2", "CLI Zero-Alias & Deprecation Invariant", 6, RingDynamic, "eliminate command aliases, convenience wrappers, and deprecated command invocations (Law 6)", "zero_alias", "zero_filesystem_alias"),
		newCell("cell_6_3", "Canonical Key Singularity Invariant", 6, RingCryptographic, "ensure all task keys strictly adhere to INT-<N> or SUB-<N> without custom prefixes (Law 6)", "canonical_singularity"),
		newCell("cell_7_1", "Configuration Immutability & Secret Leak Invariant", 7, RingSyntactic, "keep nomos.yaml immutable under substrate tasks and eliminate committed credentials or keys (Law 7)", "secret", "cwe_sinks", "config_immutability", "plane_separation"),
		newCell("cell_7_2", "Unchecked Error Hygiene Invariant", 7, RingDynamic, "explicitly handle and propagate all returned errors fail-closed (Law 7)", "unchecked_errors", "flow_causality", "error_conservation", "resource_lifecycle", "retry_idempotency"),
		newCell("cell_7_3", "Threshold Integrity Invariant", 7, RingCryptographic, "do not tamper with or lower gate verification thresholds in configuration (Law 7)", "threshold_integrity"),
	}
}

func checkRankedModeDowngrade(field, wtRaw, trunkEff, wtEff string, rankFn func(string) (int, bool)) string {
	if _, ok := rankFn(wtRaw); !ok {
		return fmt.Sprintf("worktree nomos.yaml contains invalid governance.quality_gates.%s %q", field, wtRaw)
	}
	tRank, tOK := rankFn(trunkEff)
	wRank, wOK := rankFn(wtEff)
	if tOK && wOK && wRank < tRank {
		return fmt.Sprintf("worktree nomos.yaml illegally downgrades governance.quality_gates.%s from trunk baseline (%s -> %s)", field, trunkEff, wtEff)
	}
	return ""
}

func checkIntentTwinModeDowngrade(trunkCfg, wtCfg *config.EcosystemConfig) string {
	if trunkCfg == nil || wtCfg == nil {
		return ""
	}
	tq := trunkCfg.Governance.QualityGates
	wq := wtCfg.Governance.QualityGates
	if _, ok := config.IntentTwinModeRank(wq.IntentTwinMode); !ok {
		return fmt.Sprintf("worktree nomos.yaml contains invalid governance.quality_gates.intent_twin_mode %q (expected off, feat, or strict)", wq.IntentTwinMode)
	}
	trunkMode := tq.EffectiveIntentTwinMode()
	if _, ok := config.IntentTwinModeRank(trunkMode); !ok {
		return fmt.Sprintf("trunk nomos.yaml contains invalid governance.quality_gates.intent_twin_mode %q", trunkMode)
	}
	return checkRankedModeDowngrade("intent_twin_mode", wq.IntentTwinMode, trunkMode, wq.EffectiveIntentTwinMode(), config.IntentTwinModeRank)
}

func checkTestGateModeDowngrade(trunkCfg, wtCfg *config.EcosystemConfig) string {
	if trunkCfg == nil || wtCfg == nil {
		return ""
	}
	tq := trunkCfg.Governance.QualityGates
	wq := wtCfg.Governance.QualityGates
	if msg := checkRankedModeDowngrade("tdd_mode", wq.TDDMode, tq.EffectiveTDDMode(), wq.EffectiveTDDMode(), config.TDDModeRank); msg != "" {
		return msg
	}
	if msg := checkRankedModeDowngrade("coverage_mode", wq.CoverageMode, tq.EffectiveCoverageMode(), wq.EffectiveCoverageMode(), config.CoverageModeRank); msg != "" {
		return msg
	}
	return checkVerifyScopeAndTDDExcludeDowngrade(trunkCfg, wtCfg)
}

func checkVerifyScopeAndTDDExcludeDowngrade(trunkCfg, wtCfg *config.EcosystemConfig) string {
	tq := trunkCfg.Governance.QualityGates
	wq := wtCfg.Governance.QualityGates
	if msg := checkRankedModeDowngrade("verify_scope", wq.VerifyScope, tq.EffectiveVerifyScope(), wq.EffectiveVerifyScope(), config.VerifyScopeRank); msg != "" {
		return msg
	}
	if !tq.StrictMode {
		return ""
	}
	allowed := make(map[string]struct{}, len(tq.TDDExclude))
	for _, ex := range tq.TDDExclude {
		allowed[vscope.NormalizeSlashPath(ex)] = struct{}{}
	}
	for _, ex := range wq.TDDExclude {
		if norm := vscope.NormalizeSlashPath(ex); norm != "" {
			if _, exists := allowed[norm]; !exists {
				return fmt.Sprintf("worktree nomos.yaml illegally expands governance.quality_gates.tdd_exclude beyond trunk baseline (%s)", ex)
			}
		}
	}
	return ""
}
