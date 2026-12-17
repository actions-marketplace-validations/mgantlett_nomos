---
authors:
  - Mark Gantlett
  - Nomos Open-Core Substrate
classification: public
date: "2026-11-03"
plane: intent
ssot_repository: nomos
status: active
title: "Compiled Go SSoT and Reflected Draft 2020-12 JSON Schema Architecture Specification"
type: spec
---

# Compiled Go SSoT and Reflected Draft 2020-12 JSON Schema Architecture Specification

---

## 1. Executive Summary & Problem Statement

Across three generations of the Nomos substrate, policy and contract validation converged toward zero-duplication static compilation:

1. **Generation 3 (`OPA + CUE`):** Maintained dual Rego policies and `.cue` schemas alongside Go structs. Cross-language synchronization required continuous manual parity maintenance.
2. **Generation 4.0 (`CUE-Only Bridge`):** Retired Open Policy Agent (`OPA`) in favor of `cuelang.org/go` (`intent/contracts/cue/*.cue`). Simultaneously, all runtime validation migrated into deterministic pure-Go `Validate()` methods, `yaml.v3` strict `KnownFields(true)` decoding, SQLite `CHECK` constraints, and compiled Go/WASM AST gates.
3. **Generation 4.3 (`Compiled Go AST + Reflected JSON Schema`):** Audits prior to open-core v4 stabilization confirmed that zero runtime CLI commands (`nomos task`, `nomos session`, `nomos issue`, `nomos mem`, `nomos hook`, `nomos status`, `nomos handshake`) evaluated `.cue` files. Maintaining 24 passive `.cue` files violated **Law 4** and **Law 6** by duplicating Go types while inflating binary weight by `32.8%`.

Nomos v4.3 establishes **Compiled Go Types** as the sole runtime SSoT, paired with Go-reflected Draft 2020-12 JSON Schema (`nomos.schema.json`) for IDE validation.

---

## 2. Axiomatic Invariants & Governing Laws

| Law # | Law Name | Architectural Invariant | Machine Enforcement Mechanism |
| :---: | :--- | :--- | :--- |
| **2** | **The Non-Verbal Proof Law** | Schema parity and bidirectional AST anchor resolution execute deterministically. | `Cell 4.1 (intent_traceability)`, `Cell 4.2 (contract_parity)` |
| **4** | **The Single Source of Truth Law** | `config.EcosystemConfig` owns schema definition; `nomos.schema.json` reflects with zero byte drift. | `VerifyConfigJSONSchemaParity` (`config/schema.go`) |
| **6** | **The Canonical Singularity Law** | Eliminates parallel policy VMs (`OPA`, `CUE`) for one compiled Go representation. | Zero secondary schema engines in `substrate/go.mod` |
| **7** | **The Fail-Closed Pre-Flight Law** | Unknown YAML keys, schema drift, or malformed Intent specs fail closed. | `yaml.v3` `KnownFields(true)`, `Cell 4.1 (intent_steelman)` |

---

## 3. Empirical Consolidation Receipts (`SUB-1672` / `INT-897`)

Removing `cuelang.org/go v0.17.1` and its transitive OCI registry, protobuf, decimal arithmetic, OAuth2, and TOML dependency graph produced immediate measurable improvements with `CGO_ENABLED=0`:

| Engineering Metric | Pre-Consolidation (`v4.2`) | Post-Consolidation (`v4.3`) | Measured Delta |
| :--- | :--- | :--- | :--- |
| **Static `nomos` Binary Size** | `41,604,360` bytes (`39.68 MiB`) | `27,974,300` bytes (`26.68 MiB`) | **`-13,630,060` B (`-13.00 MiB` / `-32.8%`)** |
| **`substrate/go.mod` Lines** | `51` lines (`133` `go.sum` lines) | `38` lines (`101` `go.sum` lines) | **`-13` modules pruned** |
| **Direct Runtime Dependencies** | `7` direct modules | `5` direct modules (`cobra`, `lipgloss`, `termenv`, `yaml.v3`, `modernc.org/sqlite`) | **Zero secondary policy or WASM VM** |
| **Duplicate Schema Files** | `24` manual `.cue` files | `1` Go-reflected `nomos.schema.json` (`281` lines) | **Zero manual dual-maintenance** |
| **Editor `nomos.yaml` UX** | Manual inspection | Instant `yaml-language-server` Draft 2020-12 hover & validation | **Universal VS Code / Neovim / JetBrains support** |

---

## 4. Law 4 Enforcement Architecture

Under **Law 4 (Single Source of Truth)**, three deterministic quality gates in `substrate/src/nomos/modules/verify/` enforce contract and specification integrity:

```mermaid
flowchart LR
    GoSSoT["config.EcosystemConfig<br/>(Compiled Go SSoT)"] -->|"Reflect & Marshal"| Schema["nomos.schema.json<br/>(Draft 2020-12)"]
    GoSSoT -->|"ContractParityGate (Cell 4.2)"| Parity["Byte-for-Byte Schema &<br/>Engine Grounding Proof"]
    Schema --> Parity
    Specs["intent/**/*.md<br/>(Architecture Specs)"] -->|"IntentSteelmanGate (Cell 4.1)"| Frontmatter["YAML Frontmatter &<br/>Balanced Fence Proof"]
    GoAST["substrate/**/*.go<br/>(@intent #<TypeName>)"] -->|"IntentTraceabilityGate (Cell 4.1)"| Trace["Compiled Go AST Type &<br/>Spec Anchor Resolution"]
    Specs --> Trace
```

### 4.1 `ContractParityGate` (`Cell 4.2 (contract_parity)` - `config/schema.go` & `gates_contracts_boundary.go`)
- `config.GenerateConfigJSONSchema()` reflects `config.EcosystemConfig` together with `config.DefaultNomosConfig()` into a canonical Draft 2020-12 JSON Schema (`additionalProperties: false`, field descriptions, numeric bounds, and default values).
- `config.VerifyConfigJSONSchemaParity(schemaPath)` recomputes the schema in memory and fails closed if `nomos.schema.json` drifts by a single byte from `config.EcosystemConfig`.
- `ArchitectureBoundaryRule.Bulkhead` (`bulkhead: true`) reflects into `nomos.schema.json` and activates fault-bulkhead isolation inside `ErrorConservationGate`.
- `i18n.VerifyRepoI18nCatalogs(root)` validates key parity, placeholder parity, Polish CLDR plural forms, protected identifiers, and dash hygiene across embedded and on-disk catalogs.
- `AuditArchitecturalEngines` verifies that required architectural invariants remain grounded across `substrate/` packages and `intent/` specifications.

### 4.2 `IntentSteelmanGate` (`Cell 4.1 (intent_steelman)` - `intent_steelman.go`)
- Walks `intent/**/*.md` and validates YAML frontmatter (`yaml.Unmarshal`) requiring `title`, `plane: intent`, and valid `status` whenever `contracts.enabled: true` or `---` delimiters exist.
- Verifies balanced and closed Markdown code fences (` ``` ` / `~~~`) to intercept truncated specification mutations deterministically.

### 4.3 `IntentTraceabilityGate` (`Cell 4.1 (intent_traceability)` - `intent_schema_helpers.go`)
- Enforces `@intent` docstring traceability across exported Go functions (`>= 50%` density on modified files).
- Resolves `@intent #<TypeName>` tokens against `substrate/` `type <TypeName>` AST declarations (`go/parser`) and `<name>_spec.md` references against `intent/` specs, rejecting dangling anchors.
- `RenderCanonicalLLMsTxt` and `VerifyDocSurfaceParity` verify `llms.txt` byte parity and `CAPABILITIES.md` count/ID parity against compiled `CapabilitiesCatalog` metadata.

### 4.4 `StateEntropyGate` (`Cell 4.1 (state_entropy)` - `polyast/state_entropy.go` & `dynphys/gates_amplification_entropy.go`)
- Enforces structural state-space orthogonality alongside `ssot` across all 12 supported code languages.
- Rejects mutually-exclusive lifecycle boolean clusters and un-discriminated parallel nullable outcome fields without `*Config` or `*Options` type-name exemptions.

---

## 5. Formal Go Schema Reflection & Core Type Contracts

Packages `substrate/src/nomos/core/config/` and `substrate/src/nomos/core/types/` define the compiled configuration, JSON Schema reflection, actionable error, HATEOAS affordance, and polyglot source-root contracts:

```go
package config

// EcosystemConfig defines the top-level nomos.yaml schema (#EcosystemConfig).
type EcosystemConfig struct {
	Project       string              `yaml:"project" json:"project"`
	DefaultBranch string              `yaml:"default_branch" json:"default_branch"`
	Locale        string              `yaml:"locale,omitempty" json:"locale,omitempty"`
	GoBuildTags   []string            `yaml:"go_build_tags,omitempty" json:"go_build_tags,omitempty"`
	Coordination  *CoordinationConfig `yaml:"coordination,omitempty" json:"coordination,omitempty"`
	Governance    GovernanceConfig    `yaml:"governance" json:"governance"`
}

// CoordinationConfig configures multi-seat Git-ref task claims, TTL heartbeats, and peer collision handling (#CoordinationConfig).
type CoordinationConfig struct {
	Mode            string `yaml:"mode,omitempty" json:"mode,omitempty"`
	Remote          string `yaml:"remote,omitempty" json:"remote,omitempty"`
	ClaimTTLSeconds int    `yaml:"claim_ttl_seconds,omitempty" json:"claim_ttl_seconds,omitempty"`
	CollisionPolicy string `yaml:"collision_policy,omitempty" json:"collision_policy,omitempty"`
}

// GovernanceConfig groups boundary and quality gate policies (#GovernanceConfig).
type GovernanceConfig struct {
	Boundary     BoundaryConfig     `yaml:"boundary" json:"boundary"`
	QualityGates QualityGatesConfig `yaml:"quality_gates" json:"quality_gates"`
}

// QualityGatesConfig configures deterministic AST, TDD, coverage, and contract gates (#QualityGatesConfig).
type QualityGatesConfig struct {
	ForbiddenLiterals            []string                   `yaml:"forbidden_literals,omitempty" json:"forbidden_literals,omitempty"`
	HasForbiddenLiteralsOverride bool                       `yaml:"-" json:"-"`
	ForbiddenShims               []string                   `yaml:"forbidden_shims,omitempty" json:"forbidden_shims,omitempty"`
	StrictMode                   bool                       `yaml:"strict_mode" json:"strict_mode"`
	RatchetMode                  string                     `yaml:"ratchet_mode,omitempty" json:"ratchet_mode,omitempty"`
	VerifyScope                  string                     `yaml:"verify_scope,omitempty" json:"verify_scope,omitempty"`
	IntentTwinMode               string                     `yaml:"intent_twin_mode,omitempty" json:"intent_twin_mode,omitempty"`
	TDDMode                      string                     `yaml:"tdd_mode,omitempty" json:"tdd_mode,omitempty"`
	TDDExclude                   []string                   `yaml:"tdd_exclude,omitempty" json:"tdd_exclude,omitempty"`
	CoverageMode                 string                     `yaml:"coverage_mode,omitempty" json:"coverage_mode,omitempty"`
	CorpusCommand                string                     `yaml:"corpus_command,omitempty" json:"corpus_command,omitempty"`
	PolyglotToolchains           *bool                      `yaml:"polyglot_toolchains,omitempty" json:"polyglot_toolchains,omitempty"`
	ForbidSuppressions           *bool                      `yaml:"forbid_suppressions,omitempty" json:"forbid_suppressions,omitempty"`
	ForbidAssertionWeakening     *bool                      `yaml:"forbid_assertion_weakening,omitempty" json:"forbid_assertion_weakening,omitempty"`
	ApprovedTestDeletions        []string                   `yaml:"approved_test_deletions,omitempty" json:"approved_test_deletions,omitempty"`
	ImmutableTestPaths           []string                   `yaml:"immutable_test_paths,omitempty" json:"immutable_test_paths,omitempty"`
	AskFirstPaths                []string                   `yaml:"ask_first_paths,omitempty" json:"ask_first_paths,omitempty"`
	FederatedConsumers           []string                   `yaml:"federated_consumers,omitempty" json:"federated_consumers,omitempty"`
	BenchmarkRatchet             *BenchmarkRatchetConfig    `yaml:"benchmark_ratchet,omitempty" json:"benchmark_ratchet,omitempty"`
	Exclude                      []string                   `yaml:"exclude,omitempty" json:"exclude,omitempty"`
	IntentSourceRoots            []string                   `yaml:"intent_source_roots,omitempty" json:"intent_source_roots,omitempty"`
	SubstrateSourceRoots         []string                   `yaml:"substrate_source_roots,omitempty" json:"substrate_source_roots,omitempty"`
	ArchitectureBoundaries       []ArchitectureBoundaryRule `yaml:"architecture_boundaries,omitempty" json:"architecture_boundaries,omitempty"`
	Contracts                    *ContractsBoundaryConfig   `yaml:"contracts,omitempty" json:"contracts,omitempty"`
	Thresholds                   ThresholdsConfig           `yaml:"thresholds" json:"thresholds"`
	ThresholdOverrides           []ThresholdOverrideRule    `yaml:"threshold_overrides,omitempty" json:"threshold_overrides,omitempty"`
	ProbeSeverities              map[string]string          `yaml:"probe_severities,omitempty" json:"probe_severities,omitempty"`
	CustomGates                  []CustomGateConfig         `yaml:"custom_gates,omitempty" json:"custom_gates,omitempty"`
}

// BenchmarkRatchetConfig defines opt-in runtime benchmark regression enforcement (#BenchmarkRatchetConfig).
type BenchmarkRatchetConfig struct {
	Command          string  `yaml:"command" json:"command"`
	BaselineFile     string  `yaml:"baseline_file,omitempty" json:"baseline_file,omitempty"`
	MaxRegressionPct float64 `yaml:"max_regression_pct,omitempty" json:"max_regression_pct,omitempty"`
}

// ThresholdOverrideRule declares path-scoped AST and coverage threshold overrides (#ThresholdOverrideRule).
type ThresholdOverrideRule struct {
	Name                      string   `yaml:"name,omitempty" json:"name,omitempty"`
	Paths                     []string `yaml:"paths" json:"paths"`
	MaxCognitiveDebtScore     int      `yaml:"max_cognitive_debt_score,omitempty" json:"max_cognitive_debt_score,omitempty"`
	MaxCyclomaticComplexity   int      `yaml:"max_cyclomatic_complexity,omitempty" json:"max_cyclomatic_complexity,omitempty"`
	MaxFileLOC                int      `yaml:"max_file_loc,omitempty" json:"max_file_loc,omitempty"`
	MaxFuncLOC                int      `yaml:"max_func_loc,omitempty" json:"max_func_loc,omitempty"`
	MinCommentDensityPct      *int     `yaml:"min_comment_density_pct,omitempty" json:"min_comment_density_pct,omitempty"`
	MinTestCoveragePct        *int     `yaml:"min_test_coverage_pct,omitempty" json:"min_test_coverage_pct,omitempty"`
	MinCloneLines             int      `yaml:"min_clone_lines,omitempty" json:"min_clone_lines,omitempty"`
	MaxFuncParams             int      `yaml:"max_func_params,omitempty" json:"max_func_params,omitempty"`
	MaxMagicStringDuplication int      `yaml:"max_magic_string_duplication,omitempty" json:"max_magic_string_duplication,omitempty"`
	MaxPackageFiles           int      `yaml:"max_package_files,omitempty" json:"max_package_files,omitempty"`
	MaxPackageLOC             int      `yaml:"max_package_loc,omitempty" json:"max_package_loc,omitempty"`
}

// CustomGateConfig declares a tamper-locked organization verification command (#CustomGateConfig).
type CustomGateConfig struct {
	ID             string   `yaml:"id" json:"id"`
	Name           string   `yaml:"name,omitempty" json:"name,omitempty"`
	Command        string   `yaml:"command" json:"command"`
	ScopePaths     []string `yaml:"scope_paths,omitempty" json:"scope_paths,omitempty"`
	ProtectedPaths []string `yaml:"protected_paths,omitempty" json:"protected_paths,omitempty"`
	Severity       string   `yaml:"severity,omitempty" json:"severity,omitempty"`
	TimeoutSeconds int      `yaml:"timeout_seconds,omitempty" json:"timeout_seconds,omitempty"`
	Remedy         string   `yaml:"remedy,omitempty" json:"remedy,omitempty"`
}

// PolyglotPresetRule configures a zero-LLM cross-language Law 4 boundary parity preset (#PolyglotPresetRule).
type PolyglotPresetRule struct {
	Name         string   `yaml:"name,omitempty" json:"name,omitempty"`
	Preset       string   `yaml:"preset" json:"preset"`
	Sources      []string `yaml:"sources,omitempty" json:"sources,omitempty"`
	Consumers    []string `yaml:"consumers,omitempty" json:"consumers,omitempty"`
	RoutePrefix  string   `yaml:"route_prefix,omitempty" json:"route_prefix,omitempty"`
	StrictFields bool     `yaml:"strict_fields,omitempty" json:"strict_fields,omitempty"`
}

// ContractsBoundaryConfig defines cross-plane contract and infrastructure verification boundaries (#ContractsBoundaryConfig).
type ContractsBoundaryConfig struct {
	Contracts   ContractsConfig      `yaml:"contracts" json:"contracts"`
	Membrane    *MembraneConfig      `yaml:"membrane,omitempty" json:"membrane,omitempty"`
	Infra       InfraConfig          `yaml:"infra" json:"infra"`
	Presets     []PolyglotPresetRule `yaml:"presets,omitempty" json:"presets,omitempty"`
	AutoPromote bool                 `yaml:"auto_promote,omitempty" json:"auto_promote,omitempty"`
}

// MembraneConfig defines frontend-to-backend DTO boundary verification (#MembraneConfig).
type MembraneConfig struct {
	Enabled              bool     `yaml:"enabled" json:"enabled"`
	HasEnabledOverride   bool     `yaml:"-" json:"-"`
	FrontendRoots        []string `yaml:"frontend_roots,omitempty" json:"frontend_roots,omitempty"`
	BackendDTORoots      []string `yaml:"backend_dto_roots,omitempty" json:"backend_dto_roots,omitempty"`
	BanishDefensiveMasks bool     `yaml:"banish_defensive_masks,omitempty" json:"banish_defensive_masks,omitempty"`
	FailOnContractDrift  bool     `yaml:"fail_on_contract_drift,omitempty" json:"fail_on_contract_drift,omitempty"`
}

// InfraConfig defines infrastructure and environment ingress verification (#InfraConfig).
type InfraConfig struct {
	Enabled            bool     `yaml:"enabled" json:"enabled"`
	HasEnabledOverride bool     `yaml:"-" json:"-"`
	IngressConfigs     []string `yaml:"ingress_configs,omitempty" json:"ingress_configs,omitempty"`
	EnvDeclarations    []string `yaml:"env_declarations,omitempty" json:"env_declarations,omitempty"`
	PortScan           bool     `yaml:"port_scan" json:"port_scan"`
	FailOnOrphanEnv    bool     `yaml:"fail_on_orphan_env" json:"fail_on_orphan_env"`
}

// ThresholdsConfig captures numerical AST and test hygiene quality bounds (#ThresholdsConfig).
type ThresholdsConfig struct {
	MaxCognitiveDebtScore     int `yaml:"max_cognitive_debt_score" json:"max_cognitive_debt_score"`
	MaxCyclomaticComplexity   int `yaml:"max_cyclomatic_complexity" json:"max_cyclomatic_complexity"`
	MaxFileLOC                int `yaml:"max_file_loc" json:"max_file_loc"`
	MaxFuncLOC                int `yaml:"max_func_loc" json:"max_func_loc"`
	MinCommentDensityPct      int `yaml:"min_comment_density_pct" json:"min_comment_density_pct"`
	MinTestCoveragePct        int `yaml:"min_test_coverage_pct" json:"min_test_coverage_pct"`
	MinCloneLines             int `yaml:"min_clone_lines,omitempty" json:"min_clone_lines,omitempty"`
	MaxFuncParams             int `yaml:"max_func_params,omitempty" json:"max_func_params,omitempty"`
	MaxMagicStringDuplication int `yaml:"max_magic_string_duplication,omitempty" json:"max_magic_string_duplication,omitempty"`
	MaxPackageFiles           int `yaml:"max_package_files,omitempty" json:"max_package_files,omitempty"`
	MaxPackageLOC             int `yaml:"max_package_loc,omitempty" json:"max_package_loc,omitempty"`
}

// JSONSchemaNode models a deterministic JSON Schema Draft 2020-12 node (#JSONSchemaNode).
type JSONSchemaNode struct {
	Schema               string                     `json:"$schema,omitempty"`
	ID                   string                     `json:"$id,omitempty"`
	Title                string                     `json:"title,omitempty"`
	Description          string                     `json:"description,omitempty"`
	Type                 string                     `json:"type,omitempty"`
	Enum                 []string                   `json:"enum,omitempty"`
	Default              any                        `json:"default,omitempty"`
	Minimum              *int                       `json:"minimum,omitempty"`
	Maximum              *int                       `json:"maximum,omitempty"`
	Items                *JSONSchemaNode            `json:"items,omitempty"`
	Properties           map[string]*JSONSchemaNode `json:"properties,omitempty"`
	PatternProperties    map[string]*JSONSchemaNode `json:"patternProperties,omitempty"`
	AdditionalProperties *bool                      `json:"additionalProperties,omitempty"`
}
```

```go
package types

import (
	"context"
	"time"
)

const (
	ErrIntent    = "ERR_INTENT"
	ErrSubstrate = "ERR_SUBSTRATE"
	ErrInvariant = "ERR_INVARIANT"
)

// NomosError encapsulates structured agent-focused context for invariant failures (#NomosError).
type NomosError struct {
	Code              string   `json:"code"`
	Description       string   `json:"description"`
	Remedy            string   `json:"remedy,omitempty"`
	ExplainCommand    string   `json:"explain_command,omitempty"`
	ContextFiles      []string `json:"context_files,omitempty"`
	Fatal             bool     `json:"fatal"`
	TriageHash        string   `json:"triage_hash,omitempty"`
	InteractivePrompt string   `json:"interactive_prompt,omitempty"`
}

// ActionAffordance defines a deterministic HATEOAS next-step hypermedia command (#ActionAffordance).
type ActionAffordance struct {
	Command string `json:"command"`
	Summary string `json:"summary"`
	Phase   Phase  `json:"phase"`
}

// PhaseState captures the active workspace lifecycle phase and CapBAC budget (#PhaseState).
type PhaseState struct {
	Phase       Phase              `json:"phase"`
	TaskID      string             `json:"task_id,omitempty"`
	Assignee    string             `json:"assignee"`
	Token       string             `json:"token,omitempty"`
	StepBudget  int                `json:"step_budget"`
	TokensUsed  int                `json:"tokens_used"`
	NextActions []ActionAffordance `json:"next_actions,omitempty"`
	UpdatedAt   time.Time          `json:"updated_at,omitempty"`
}

// SupportedLanguage defines languages supported by polyglot AST verification (#SupportedLanguage).
type SupportedLanguage string

// SourceRootConfig binds a directory path to a polyglot language scanner (#SourceRootConfig).
type SourceRootConfig struct {
	Path            string            `json:"path"`
	Language        SupportedLanguage `json:"language"`
	ExcludePatterns []string          `json:"exclude_patterns,omitempty"`
}

// PolyglotWorkspaceManifest declares workspace source roots and polyglot enforcement rules (#PolyglotWorkspaceManifest).
type PolyglotWorkspaceManifest struct {
	SourceRoots    []SourceRootConfig `json:"source_roots"`
	StrictPolyglot bool               `json:"strict_polyglot"`
}

// ResolvedFileContext binds a discovered file to its AST parser strategy (#ResolvedFileContext).
type ResolvedFileContext struct {
	RelativePath string
	MatchedRoot  SourceRootConfig
	Language     SupportedLanguage
	IsExcluded   bool
}

// SourceRootResolver defines the contract for dynamic root resolution (#SourceRootResolver).
type SourceRootResolver interface {
	Resolve(ctx context.Context, relPath string) (*ResolvedFileContext, error)
	ValidateManifest(ctx context.Context, roots []SourceRootConfig) error
}
```

### 5.1 Declarative Custom Policy, Path Overrides, Probe Severities, Custom Gates, and Subprocess Plugin Protocol v1

Nomos enforces an asymmetric governance contract between human architects on trunk (`main` / `INT-*`) and coding agents in worktrees (`feat/*` / `SUB-*`):

1. **Path-Scoped Threshold Overrides (`governance.quality_gates.threshold_overrides`):** Ordered rules declare `name`, non-empty `paths` globs, and optional threshold fields (`max_file_loc`, `max_func_loc`, `max_cyclomatic_complexity`, `max_cognitive_debt_score`, `max_func_params`). Rules also support `max_magic_string_duplication`, `max_package_files`, `max_package_loc`, `min_clone_lines`, `min_comment_density_pct`, and `min_test_coverage_pct`. Under `strict_mode: true`, `ThresholdIntegrityGate` rejects any override relaxing statutory bounds while allowing stricter bounds. Under `strict_mode: false`, brownfield relaxations apply on matching globs. Worktree edits weakening `threshold_overrides` against trunk `main` reject verification.
2. **Per-Probe Advisory Severities (`governance.quality_gates.probe_severities`):** Maps tunable structural or Software Physics `ProbeID` keys to `"error"` or `"warn"`. `ValidateConfig` rejects `"off"` and rejects `"warn"` on constitutional probes (`secret`, `cwe_sinks`, `config_immutability`, `plane_separation`, `threshold_integrity`, `anti_shim`, `worktree_boundary`, `protected_branch`, `commit_schema`, `go_toolchain`, `polyglot_toolchain`). `ValidateConfig` also rejects `"warn"` on `tdd`, `test_hygiene`, `dead_code`, `zero_alias`, `forbidden_literals`, `contract_parity`, `intent_traceability`, `intent_steelman`, `intent_parity`, and `capbac_release`. Under `strict_mode: true`, `"warn"` rejects `ThresholdIntegrityGate`. Under `strict_mode: false`, `ApplyProbeSeverities` converts tunable `"warn"` breaches into advisory passes (`Passed: true`, `DebtFlagged: true`) prefixed with `[ADVISORY warn]`.
3. **Tamper-Locked Custom Verification Gates (`governance.quality_gates.custom_gates`):** Declarative rules specify unique slug `id` (`^[a-z0-9][a-z0-9_-]*$`), optional `name`, required `command`, `scope_paths`, and `protected_paths`. Rules also accept `severity` (`"error"` or `"warn"`), `timeout_seconds` (`1..600`, default `60`), and optional `remedy`. Empty `custom_gates` keeps the canonical `58`-gate baseline unchanged. Configured gates run with `NOMOS_PLUGIN_PROTOCOL=1` and `NOMOS_REPO_ROOT` and parse optional JSON stdout (`passed`, `message`, `remedy`). Each gate emits `ProbeID: "custom:" + id`, write-locks `protected_paths` on `SUB-*` tasks via `PlaneSeparationGate`, and rejects worktree mutation in `ThresholdIntegrityGate`.
4. **Plugin Allowlist and Subprocess Plugin Protocol v1 (`governance.boundary.allowed_plugins`):** Optional allowlist restricts `nomos-plugin-<name>` discovery to permitted names absent from `prohibited_commands`. `DiscoverPlugins` preserves Law 6 non-shadowing, symlink rejection, and world-writable rejection. Plugin invocations inject `NOMOS_PLUGIN_PROTOCOL=1`, `NOMOS_REPO_ROOT`, and `NOMOS_CONFIG_PATH` dynamically under Law 5. Plugins communicate outcomes via exit codes `0` (success), `1` (breach), and `2` (usage or config error). Worktree mutations widening or clearing `allowed_plugins` reject verification.
5. **Offline Dependency Mass and Slopsquatting Gate (`governance.boundary.dependency_policy`):** Evaluates modified manifests (`go.mod`, `package.json`, `pyproject.toml`, `requirements*.txt`, `Cargo.toml`) and lockfiles offline with zero network calls. Enforces `max_new_dependencies` budgets, `max_lockfile_churn` ceilings, `require_pinned` specifier hygiene, `guard_slopsquatting` edit-distance and placeholder checks (exempting `trusted_packages`), and `allowed_licenses` SPDX allowlists. Worktree mutations removing or relaxing `dependency_policy` against trunk `main` reject verification.
6. **Turnkey Polyglot Boundary Parity Presets (`governance.quality_gates.contracts.presets`):** Declarative `PolyglotPresetRule` entries verify same-repo OpenAPI (`openapi-consumer`) and SQL DDL (`sql-model`) boundaries. Entries also verify Protobuf (`protobuf-consumer`) and backend DTO structs (`backend-struct-consumer`) against TypeScript, Go, and Python consumers with zero LLM tokens. Each rule accepts optional `name`, `sources`, `consumers`, `route_prefix`, and `strict_fields`, with turnkey path discovery when omitted. `ContractParityGate` evaluates configured presets even when legacy `contracts.contracts.enabled` is false. Worktree mutations removing presets, changing preset kinds, relaxing `strict_fields`, or dropping `sources`/`consumers` against trunk `main` reject verification in `ConfigImmutabilityGate`.
7. **Agent Supply-Chain Ingress and Control-Plane Pinning (`governance.boundary.control_plane_lock`, `git_ingress_mode`, `pinned_agent_configs`):** `BoundaryConfig` declares `control_plane_lock` (`"ask"`, `"deny"`, `"off"`), `git_ingress_mode` (`"warn"`, `"quarantine"`, `"off"`), and SHA-256 `pinned_agent_configs` digests. `ValidateConfig` rejects invalid modes, path traversal keys, and non-hex SHA-256 values. `ConfigImmutabilityGate` evaluates `ASC-UNI-01`, `ASC-CFG-01`, `ASC-GIT-01`, and `ASC-CI-01` across all `nomos verify` invocations while honoring trunk-pinned Day-0 `nomos.baseline.json` digests when `strict_mode` is false. Worktree mutations weakening `control_plane_lock`, weakening `git_ingress_mode`, or altering `pinned_agent_configs` against trunk `main` reject verification in `ThresholdIntegrityGate`.

---

## 6. Table-Driven Verification Vectors

| Vector ID | Target Gate / Helper | Input Condition | Expected Verdict |
| :--- | :--- | :--- | :--- |
| `TC-SSOT-01` | `VerifyConfigJSONSchemaParity` | `EcosystemConfig` field added without regenerating `nomos.schema.json` | **FAIL** (`nomos.schema.json` byte parity drift detected) |
| `TC-SSOT-02` | `GenerateConfigJSONSchema` | Clean `EcosystemConfig` reflection | **PASS** (Draft 2020-12 JSON with `additionalProperties: false`) |
| `TC-SSOT-03` | `IntentSteelmanGate` | Intent Markdown spec missing `title`/`plane`/`status` or unclosed ```` ``` ```` fence | **FAIL** (Malformed Intent document rejected) |
| `TC-SSOT-04` | `IntentTraceabilityGate` | `@intent #NonExistentStruct` or `@intent missing_spec.md` in Go docstring | **FAIL** (Unresolved AST type or spec anchor rejected) |
| `TC-SSOT-05` | `LoadConfig` (`yaml.v3`) | Unknown YAML key in `nomos.yaml` | **FAIL** (`KnownFields(true)` rejects unknown configuration key) |
| `TC-SSOT-06` | `GenerateConfigJSONSchema` | `ThresholdsConfig.MaxPackageFiles` reflection | **PASS** (Emits `max_package_files` default `40` with minimum `1`) |
| `TC-SSOT-07` | `GenerateConfigJSONSchema` | `QualityGatesConfig.RatchetMode` and `CorpusCommand` reflection | **PASS** (Emits `ratchet_mode` enum `standard`/`upstream` and `corpus_command`) |
| `TC-ERR-001` | `NewNomosError` | Error constructed with canonical `ERR_*` code and `WithRemedy` | **PASS** (`Validate()` passes and renders remedial CLI hint) |
| `TC-ERR-002` | `NomosError.Validate` | Error constructed without canonical `ERR_*` code prefix | **FAIL** (`Validate()` rejects unregistered error code) |
| `TC-ERR-003` | `WithExplainCommand` | Error enriched with `nomos task --help` inspection command | **PASS** (Preserves `ExplainCommand` in structured output) |
| `TC-ERR-004` | `WithContextFiles` | Error enriched with workspace-relative context file paths | **PASS** (Attaches affected file coordinates for triage) |
| `TC-HAT-01` | `BuildPhaseNextActions` | Workspace in `IDLE` phase with unblocked wavefront candidate | **PASS** (Emits `nomos task start` and `nomos task chore` affordances) |
| `TC-HAT-02` | `BuildPhaseNextActions` | Workspace in `EDIT` phase inside isolated worktree | **PASS** (Emits `nomos verify` and `nomos task commit` affordances) |
| `TC-HAT-03` | `BuildPhaseNextActions` | Workspace in `REVIEW` phase after verification | **PASS** (Emits `nomos task sync -F` 2PC release affordance) |
| `TC-HAT-04` | `PhaseState.Validate` | Default `PhaseState` initialized at session boot | **PASS** (`Validate()` confirms valid phase and step budget bounds) |
| `TC-ROOT-01` | `SourceRootResolver.Resolve` | File path `substrate/cli/root.go` under configured Go root | **PASS** (Resolves `LanguageGo` and `IsExcluded == false`) |
| `TC-ROOT-02` | `SourceRootResolver.Resolve` | File path matching `ExcludePatterns` (`vendor/**`) | **PASS** (Resolves `IsExcluded == true` for excluded tree) |
| `TC-ROOT-03` | `SourceRootConfig.Validate` | Source root configured with unsupported language identifier | **FAIL** (`Validate()` rejects unknown `SupportedLanguage`) |
| `TC-ROOT-04` | `PolyglotWorkspaceManifest` | Manifest with duplicate or escaping `../` root paths | **FAIL** (`Validate()` rejects path traversal and duplicate roots) |
| `TC-SSOT-08` | `VerifyDocSurfaceParity` | `llms.txt` or `CAPABILITIES.md` drifts from compiled `CapabilitiesCatalog` | **FAIL** (Rejects count, capability ID, or `llms.txt` parity drift) |
| `TC-I18N-01` | `i18n.ResolveLocale` | `--lang`, `NOMOS_LANG`, and `nomos.yaml` `locale` precedence evaluated | **PASS** (Resolves `flag > env > config > en` cleanly) |
| `TC-I18N-02` | `i18n.PluralCategory` & `Tn` | Polish CLDR cardinal counts across `0, 1, 2-4, 5-21, 22-24` | **PASS** (Selects `one`, `few`, `many` forms accurately) |
| `TC-I18N-03` | `ContractParityGate` & `VerifyCatalogParity` | Target catalog (`pl.json` or `pt-br.json`) drops key, plural, token, or uses em-dash | **FAIL** (Rejects catalog parity drift under Law 4) |
| `TC-I18N-04` | `NewRootCmd` & `RenderVerificationSummary` | `nomos --lang pl --help` or `nomos --lang pt-br --help` executed | **PASS** (Renders localized prose while keeping CLI verbs English) |
| `TC-SSOT-09` | `GenerateConfigJSONSchema` & `ValidateConfig` | New policy keys reflected; constitutional probe `"warn"` submitted | **PASS** on parity; **REJECT** invalid severity or constitutional `"warn"` |
| `TC-CST-01` | `EvaluateCustomGates`, `ApplyProbeSeverities`, `ThresholdIntegrityGate` | Custom gate runs; `protected_paths` mutated; worktree weakens config | **PASS** valid custom gate; **REJECT** tamper or downgrade |
| `TC-PLG-01` | `DiscoverPlugins` & `buildPluginCmd` | `allowed_plugins` filters binaries; protocol env injected | **PASS** allowlisted plugin with env; **REJECT** unlisted or shadowing |
| `TC-DEP-01` | `ScanDependencyPolicyViolations` | Net-new direct deps exceed `max_new_dependencies` across polyglot manifests | **FAIL** listing added packages and budget remedy |
| `TC-DEP-02` | `ScanDependencyPolicyViolations` | Unpinned wildcard/URL specifiers or lockfile churn exceeds ceiling | **FAIL** citing unpinned specifier or excessive lockfile churn |
| `TC-DEP-03` | `ScanDependencyPolicyViolations` | Edit-distance-1 typosquat, homoglyph, or placeholder package vs `trusted_packages` | **FAIL** suggesting canonical package; **PASS** when allowlisted |
| `TC-DEP-04` | `ScanDependencyPolicyViolations` & `ConfigImmutabilityGate` | Disallowed SPDX license or worktree relaxes `dependency_policy` | **FAIL** on disallowed license or worktree config downgrade |
| `TC-PRESET-01` | `EvaluatePolyglotBoundaryPresets` | OpenAPI route, method, or schema drifts from TS, Go, Python consumers | **FAIL** citing undeclared route, HTTP method, or schema field |
| `TC-PRESET-02` | `EvaluatePolyglotBoundaryPresets` | SQL DDL columns drift from Go, Python, TS models or queries | **FAIL** citing phantom table column absent from SQL DDL |
| `TC-PRESET-03` | `EvaluatePolyglotBoundaryPresets` | Protobuf message fields or service RPCs drift from polyglot consumers | **FAIL** citing undeclared RPC or phantom Protobuf field |
| `TC-PRESET-04` | `EvaluatePolyglotBoundaryPresets` & `ConfigImmutabilityGate` | Backend struct wire tags drift from consumers or worktree relaxes presets | **FAIL** on wire drift or worktree preset downgrade |
| `TC-ASC-01` | `agentingress.EvaluateWorkspace` & `BuildBaselineManifest` | Unpinned 8-agent hooks, `folderOpen`, `devcontainer`, or `.opencode` vs Day-0 pin | **FAIL** unpinned or mutated payload; **PASS** Nomos hooks and intact pins |
| `TC-ASC-02` | `agentingress.ScanAgentManifests` | Project `*_BASE_URL`, `apiKeyHelper`, `awsCredentialExport`, `otelHeadersHelper`, or `autoApprove` | **FAIL** citing `ASC-CFG-01`, file coordinate, and remediation |
| `TC-ASC-03` | `agentingress.ScanStealthUnicode` | Unicode Tags, BiDi overrides, zero-width invisibles, or GlassWorm Variation Selectors | **FAIL** stealth Unicode with `ASC-UNI-01`; **PASS** valid emoji sequences |
| `TC-ASC-04` | `agentingress.ScanGitAndCITraps` & `SarifFromXrayReport` | `.gitmodules` `\r` or symlink, non-LFS `.gitattributes`, or `PromptPwnd` workflow | **FAIL** with `ASC-GIT-01` / `ASC-CI-01` and SARIF; **PASS** Git LFS |

---

## 7. Cross-Plane Traceability & DoD Verification

- **Intent Lineage**: `INT-897`, `INT-2615`, `INT-2710`, `INT-2711`.
- **Substrate SSoT**: `SUB-1672`, `SUB-4487`, `SUB-4653`, `SUB-4654` (`substrate/src/nomos/core/config/config.go`, `substrate/src/nomos/core/config/custom_policy.go`, `substrate/src/nomos/core/config/schema.go`, `substrate/src/nomos/modules/verify/customgate/`, `substrate/src/nomos/modules/verify/impact/dependency_policy.go`, `substrate/src/nomos/modules/verify/polygate/presets/`, `substrate/cli/tui/plugin.go`, `nomos.schema.json`).
- **Declarative Inspection Surface**: `substrate/cli/inspectcmd/` consolidates read-only MCP tool schemas, resource descriptors, and `nomos capabilities` lookups onto declarative registry tables.
- **Canonical 7x3 Matrix Coordinates**: `Cell 4.1 (broken_wire)`, `Cell 4.1 (intent_traceability)`, `Cell 4.1 (intent_steelman)`, `Cell 4.2 (contract_parity)`, `Cell 4.3 (intent_parity)`.
- **Deterministic Verification**: `nomos verify` enforces byte-for-byte `nomos.schema.json` parity, strict YAML frontmatter validation, and bidirectional Go AST traceability with exit code `0`.
