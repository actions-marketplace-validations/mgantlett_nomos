// Package config provides declarative configuration management, dynamic path discovery,
// and compiled Go Single Source of Truth (SSoT) structures reflected to nomos.schema.json.
// @intent go_ssot_and_json_schema_spec.md
package config

import (
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
)

const (
	// IntentTwinModeOff disables mandatory INT twin trailers on SUB commits (default).
	IntentTwinModeOff = "off"
	// IntentTwinModeFeat requires a Twin: INT-<N> trailer on SUB feat(...) commits.
	IntentTwinModeFeat = "feat"
	// IntentTwinModeStrict requires a Twin: INT-<N> trailer on all SUB commits.
	IntentTwinModeStrict = "strict"

	// EgressModeStandard allows outbound HTTP/HTTPS while enforcing SSRF, secret, and PII airlocks (default).
	EgressModeStandard = "standard"
	// EgressModeOffline denies all outbound agent HTTP/HTTPS egress on PreToolUse.
	EgressModeOffline = "offline"
	// EgressModeAllowlist restricts outbound agent HTTP/HTTPS egress to AllowedEgressDomains.
	EgressModeAllowlist = "allowlist"

	// ControlPlaneLockAsk requires operator approval before an agent mutates control-plane configs (default in Branch Guard).
	ControlPlaneLockAsk = "ask"
	// ControlPlaneLockDeny hard-denies agent mutations targeting control-plane configs (default in strict_mode and SUB-* worktrees).
	ControlPlaneLockDeny = "deny"
	// ControlPlaneLockOff disables the PreToolUse control-plane self-escalation lock.
	ControlPlaneLockOff = "off"

	// GitIngressModeWarn emits a terminal quarantine banner and ShieldEvent on poisoned git pull/checkout (default).
	GitIngressModeWarn = "warn"
	// GitIngressModeQuarantine neutralizes unpinned auto-exec manifests into .tmp/nomos-quarantine on pull/checkout.
	GitIngressModeQuarantine = "quarantine"
	// GitIngressModeOff disables post-merge and post-checkout git-ingress scans.
	GitIngressModeOff = "off"

	// PolyglotPresetOpenAPI verifies OpenAPI/Swagger routes and component schemas against TS, Go, and Python consumers.
	PolyglotPresetOpenAPI = "openapi-consumer"
	// PolyglotPresetSQLModel verifies SQL DDL table columns against Go, Python, and TypeScript models and queries.
	PolyglotPresetSQLModel = "sql-model"
	// PolyglotPresetProtobuf verifies Protobuf messages and RPCs against TypeScript, Go, and Python consumers.
	PolyglotPresetProtobuf = "protobuf-consumer"
	// PolyglotPresetBackendStruct verifies backend Go and Python DTO structs against TypeScript, Go, and Python consumers.
	PolyglotPresetBackendStruct = "backend-struct-consumer"
)

// IsValidPolyglotPreset reports whether preset matches one of the canonical Law 4 polyglot boundary presets (#PolyglotPresetRule).
func IsValidPolyglotPreset(preset string) bool {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case PolyglotPresetOpenAPI, PolyglotPresetSQLModel, PolyglotPresetProtobuf, PolyglotPresetBackendStruct:
		return true
	default:
		return false
	}
}

// DependencyPolicyConfig configures offline manifest diff budgets, pinning rules, slopsquatting defense, and license allowlists (#DependencyPolicyConfig).
type DependencyPolicyConfig struct {
	MaxNewDependencies *int     `yaml:"max_new_dependencies,omitempty" json:"max_new_dependencies,omitempty"`
	MaxLockfileChurn   int      `yaml:"max_lockfile_churn,omitempty" json:"max_lockfile_churn,omitempty"`
	RequirePinned      bool     `yaml:"require_pinned,omitempty" json:"require_pinned,omitempty"`
	GuardSlopsquatting *bool    `yaml:"guard_slopsquatting,omitempty" json:"guard_slopsquatting,omitempty"`
	TrustedPackages    []string `yaml:"trusted_packages,omitempty" json:"trusted_packages,omitempty"`
	AllowedLicenses    []string `yaml:"allowed_licenses,omitempty" json:"allowed_licenses,omitempty"`
}

// IsSlopsquattingGuardEnabled reports whether offline typosquatting and placeholder package defense is active (#DependencyPolicyConfig).
func (d *DependencyPolicyConfig) IsSlopsquattingGuardEnabled() bool {
	if d == nil {
		return false
	}
	return d.GuardSlopsquatting == nil || *d.GuardSlopsquatting
}

// BoundaryConfig declares architectural package and CLI command boundary protections.
type BoundaryConfig struct {
	Enforce              bool                    `yaml:"enforce" json:"enforce"`
	IsolationMode        string                  `yaml:"isolation_mode,omitempty" json:"isolation_mode,omitempty"`
	ShadowMode           bool                    `yaml:"shadow_mode,omitempty" json:"shadow_mode,omitempty"`
	ProhibitedPackages   []string                `yaml:"prohibited_packages,omitempty" json:"prohibited_packages,omitempty"`
	ProhibitedCommands   []string                `yaml:"prohibited_commands,omitempty" json:"prohibited_commands,omitempty"`
	AllowedPlugins       []string                `yaml:"allowed_plugins,omitempty" json:"allowed_plugins,omitempty"`
	LockDependencies     bool                    `yaml:"lock_dependencies,omitempty" json:"lock_dependencies,omitempty"`
	DependencyPolicy     *DependencyPolicyConfig `yaml:"dependency_policy,omitempty" json:"dependency_policy,omitempty"`
	AllowedMCPServers    []string                `yaml:"allowed_mcp_servers,omitempty" json:"allowed_mcp_servers,omitempty"`
	BlockedMCPServers    []string                `yaml:"blocked_mcp_servers,omitempty" json:"blocked_mcp_servers,omitempty"`
	EgressMode           string                  `yaml:"egress_mode,omitempty" json:"egress_mode,omitempty"`
	AllowedEgressDomains []string                `yaml:"allowed_egress_domains,omitempty" json:"allowed_egress_domains,omitempty"`
	BlockedEgressDomains []string                `yaml:"blocked_egress_domains,omitempty" json:"blocked_egress_domains,omitempty"`
	CredentialReadMode   string                  `yaml:"credential_read_mode,omitempty" json:"credential_read_mode,omitempty"`
	BlockedReadPaths     []string                `yaml:"blocked_read_paths,omitempty" json:"blocked_read_paths,omitempty"`
	ControlPlaneLock     string                  `yaml:"control_plane_lock,omitempty" json:"control_plane_lock,omitempty"`
	GitIngressMode       string                  `yaml:"git_ingress_mode,omitempty" json:"git_ingress_mode,omitempty"`
	PinnedAgentConfigs   map[string]string       `yaml:"pinned_agent_configs,omitempty" json:"pinned_agent_configs,omitempty"`
}

// EffectiveEgressMode returns normalized egress_mode, defaulting to "standard" (@intent: #BoundaryConfig).
func (b *BoundaryConfig) EffectiveEgressMode() string {
	if b == nil {
		return EgressModeStandard
	}
	norm := strings.ToLower(strings.TrimSpace(b.EgressMode))
	if norm == "" {
		return EgressModeStandard
	}
	return norm
}

// IsValidEgressMode reports whether mode is a valid BoundaryConfig.EgressMode setting (@intent: #BoundaryConfig).
func IsValidEgressMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", EgressModeStandard, EgressModeOffline, EgressModeAllowlist:
		return true
	default:
		return false
	}
}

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

// MembraneConfig defines membrane boundary verification.
type MembraneConfig struct {
	Enabled              bool     `yaml:"enabled" json:"enabled"`
	HasEnabledOverride   bool     `yaml:"-" json:"-"`
	FrontendRoots        []string `yaml:"frontend_roots,omitempty" json:"frontend_roots,omitempty"`
	BackendDTORoots      []string `yaml:"backend_dto_roots,omitempty" json:"backend_dto_roots,omitempty"`
	BanishDefensiveMasks bool     `yaml:"banish_defensive_masks,omitempty" json:"banish_defensive_masks,omitempty"`
	FailOnContractDrift  bool     `yaml:"fail_on_contract_drift,omitempty" json:"fail_on_contract_drift,omitempty"`
}

// InfraConfig defines infrastructure and environment ingress verification.
type InfraConfig struct {
	Enabled            bool     `yaml:"enabled" json:"enabled"`
	HasEnabledOverride bool     `yaml:"-" json:"-"`
	IngressConfigs     []string `yaml:"ingress_configs,omitempty" json:"ingress_configs,omitempty"`
	EnvDeclarations    []string `yaml:"env_declarations,omitempty" json:"env_declarations,omitempty"`
	PortScan           bool     `yaml:"port_scan" json:"port_scan"`
	FailOnOrphanEnv    bool     `yaml:"fail_on_orphan_env" json:"fail_on_orphan_env"`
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

// ThresholdsConfig captures numerical AST and test hygiene quality bounds.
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

// ArchitectureBoundaryRule declares directional import obligations for source globs (#ArchitectureBoundaryRule).
type ArchitectureBoundaryRule struct {
	Name          string   `yaml:"name,omitempty" json:"name,omitempty"`
	From          string   `yaml:"from" json:"from"`
	ForbidImports []string `yaml:"forbid_imports,omitempty" json:"forbid_imports,omitempty"`
	AllowOnly     []string `yaml:"allow_only,omitempty" json:"allow_only,omitempty"`
	Bulkhead      bool     `yaml:"bulkhead,omitempty" json:"bulkhead,omitempty"`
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

// QualityGatesConfig defines verification policies.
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

// GetContractsBoundary returns active contract boundary config.
func (q *QualityGatesConfig) GetContractsBoundary() ContractsBoundaryConfig {
	if q.Contracts != nil {
		return *q.Contracts
	}
	return ContractsBoundaryConfig{}
}

// GovernanceConfig aggregates governance boundaries and quality gates.
type GovernanceConfig struct {
	Boundary     BoundaryConfig     `yaml:"boundary" json:"boundary"`
	QualityGates QualityGatesConfig `yaml:"quality_gates" json:"quality_gates"`
}

// CoordinationConfig configures multi-seat Git-ref task claims, TTL heartbeats, and peer collision handling (#CoordinationConfig).
type CoordinationConfig struct {
	Mode            string `yaml:"mode,omitempty" json:"mode,omitempty"`
	Remote          string `yaml:"remote,omitempty" json:"remote,omitempty"`
	ClaimTTLSeconds int    `yaml:"claim_ttl_seconds,omitempty" json:"claim_ttl_seconds,omitempty"`
	CollisionPolicy string `yaml:"collision_policy,omitempty" json:"collision_policy,omitempty"`
}

// EcosystemConfig is the authoritative SSoT Go structure matching nomos.yaml.
type EcosystemConfig struct {
	Project       string              `yaml:"project" json:"project"`
	DefaultBranch string              `yaml:"default_branch" json:"default_branch"`
	Locale        string              `yaml:"locale,omitempty" json:"locale,omitempty"`
	GoBuildTags   []string            `yaml:"go_build_tags,omitempty" json:"go_build_tags,omitempty"`
	Coordination  *CoordinationConfig `yaml:"coordination,omitempty" json:"coordination,omitempty"`
	Governance    GovernanceConfig    `yaml:"governance" json:"governance"`
}

// DefaultNomosConfig returns a clean, downstream-safe baseline configuration (@intent intent.md go_ssot_and_json_schema_spec.md #EcosystemConfig).
func DefaultNomosConfig() *EcosystemConfig {
	polyglot := true
	forbidSuppressions := true
	forbidAssertionWeakening := true
	return &EcosystemConfig{
		Project:       constants.AppName,
		DefaultBranch: "main",
		Governance: GovernanceConfig{
			Boundary: BoundaryConfig{
				Enforce: true,
			},
			QualityGates: QualityGatesConfig{
				StrictMode:               true,
				PolyglotToolchains:       &polyglot,
				ForbidSuppressions:       &forbidSuppressions,
				ForbidAssertionWeakening: &forbidAssertionWeakening,
				Thresholds: ThresholdsConfig{
					MaxCognitiveDebtScore:     45,
					MaxCyclomaticComplexity:   15,
					MaxFileLOC:                400,
					MaxFuncLOC:                60,
					MinCommentDensityPct:      10,
					MinTestCoveragePct:        55,
					MinCloneLines:             18,
					MaxFuncParams:             8,
					MaxMagicStringDuplication: 10,
					MaxPackageFiles:           40,
					MaxPackageLOC:             5000,
				},
			},
		},
	}
}
