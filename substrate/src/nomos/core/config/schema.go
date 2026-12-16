// Package config provides deterministic JSON Schema Draft 2020-12 synthesis
// and byte-parity verification derived directly from EcosystemConfig (Law 4).
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
)

const (
	// JSONSchemaDraft202012URI is the canonical JSON Schema Draft 2020-12 meta-schema identifier.
	JSONSchemaDraft202012URI = "https://json-schema.org/draft/2020-12/schema"
	// NomosConfigSchemaID is the canonical public schema identifier for nomos.yaml.
	NomosConfigSchemaID = "https://github.com/mgantlett/nomos/blob/main/nomos.schema.json"
)

// JSONSchemaNode models a deterministic JSON Schema Draft 2020-12 node.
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

var configFieldDescriptions = map[string]string{
	"project":                      "Canonical repository or project identifier.",
	"default_branch":               "Protected trunk branch name (default: main).",
	"locale":                       "Display language for human-facing CLI output: en (default), pl (Polish), or pt-br (Brazilian Portuguese).",
	"go_build_tags":                "Optional Go compiler build tags passed via -tags when nomos task sync recompiles substrate binaries into GOBIN.",
	"governance":                   "Boundary enforcement and Definition of Done quality gate policies.",
	"boundary":                     "Package import and CLI command boundary protections.",
	"enforce":                      "Enforce declared boundary constraints during verification.",
	"isolation_mode":               "Workspace mutation isolation policy: worktree (hermetic task worktrees under worktrees/, default when omitted) or branch (Branch Guard blocking edits/commits on default_branch while allowing normal feature-branch commits).",
	"shadow_mode":                  "Enable non-blocking 7-day passive shadow audit mode that records counterfactual shield_events without blocking edits or commits.",
	"prohibited_packages":          "Import path substrings disallowed inside this repository.",
	"prohibited_commands":          "CLI subcommands disallowed inside this repository.",
	"allowed_plugins":              "Explicit allowlist of permitted external nomos-plugin-<name> subcommands.",
	"lock_dependencies":            "Reject unapproved dependency graph mutations in worktrees.",
	"dependency_policy":            "Offline zero-LLM manifest diff budgets, version-pinning hygiene, slopsquatting defense, and SPDX license allowlists.",
	"max_new_dependencies":         "Maximum net-new direct dependencies permitted in a single diff (0 blocks new additions while permitting existing version updates).",
	"max_lockfile_churn":           "Maximum added or modified lockfile lines permitted in a single diff across Go, Node, Python, and Rust lockfiles.",
	"require_pinned":               "Reject wildcard (*, latest, main, HEAD), bare unpinned specifiers, and unhashed mutable VCS/HTTP/local dependency URLs.",
	"guard_slopsquatting":          "Reject net-new dependencies with edit-distance-1 typosquatting against canonical ecosystem packages, Unicode homoglyphs, or placeholder domains (default: true when dependency_policy is set).",
	"trusted_packages":             "Explicit allowlist of legitimate package names exempted from edit-distance slopsquatting heuristics.",
	"allowed_licenses":             "Explicit SPDX license identifier allowlist enforced offline against workspace and vendored dependency manifests.",
	"allowed_mcp_servers":          "Explicit allowlist of permitted MCP server identifiers on PreToolUse.",
	"blocked_mcp_servers":          "Explicit denylist of prohibited MCP server identifiers on PreToolUse.",
	"egress_mode":                  "Outbound agent HTTP/HTTPS egress policy on PreToolUse: standard (default), offline, or allowlist.",
	"allowed_egress_domains":       "Explicit allowlist of permitted outbound domains when egress_mode is allowlist.",
	"blocked_egress_domains":       "Explicit denylist of prohibited outbound domains blocked on PreToolUse.",
	"credential_read_mode":         "PreToolUse credential file read policy: host_deny (default), strict, or taint_only.",
	"blocked_read_paths":           "Explicit workspace-relative or host path globs denied for agent read access on PreToolUse.",
	"quality_gates":                "Static AST, test hygiene, and cross-plane verification settings.",
	"forbidden_literals":           "Hardcoded string or path literals rejected by Law 5.",
	"forbidden_shims":              "Stub or placeholder patterns rejected by the Anti-Shim Gate.",
	"strict_mode":                  "Enforce statutory baseline thresholds without relaxation.",
	"ratchet_mode":                 "Brownfield ratchet profile: standard (default hotspot burndown) or upstream (surgical external PR mode preventing collateral extractions).",
	"verify_scope":                 "Default verification scope inside task worktrees: diff (default, evaluate modified files and packages) or repo (scan full repository on every verification).",
	"intent_twin_mode":             "Cross-plane INT twin enforcement for SUB commits: off (default), feat (require INT twin on feat commits), or strict (require INT twin on all SUB commits).",
	"tdd_mode":                     "Paired unit test enforcement policy: strict (default when strict_mode=true), ratchet (default when strict_mode=false), diff (require paired or modified test on every touched file), or off.",
	"tdd_exclude":                  "Workspace-relative glob patterns excluded from paired unit test enforcement in TDDGate.",
	"coverage_mode":                "Statement coverage enforcement policy: live (default zero-dep live probes plus artifacts), artifact (on-disk coverage reports only), or off.",
	"corpus_command":               "Optional shell command executed during GoToolchainGate to assert zero regressions against a reference corpus.",
	"polyglot_toolchains":          "Enable automatic polyglot test/linter toolchain discovery.",
	"forbid_suppressions":          "Reject net-new linter suppression pragmas and type-escape hatches in modified non-test source files (default: true).",
	"forbid_assertion_weakening":   "Reject net assertion stripping, Fatal-to-Log downgrades, and test-case deletion in modified pre-existing test suites (default: true).",
	"approved_test_deletions":      "Explicit human-approved verification suite paths, globs, or path::TestSymbol entries permitted to be deleted from baseline.",
	"immutable_test_paths":         "Workspace-relative verification suite globs that remain write-protected across every SUB-* task.",
	"ask_first_paths":              "Workspace-relative path globs that emit a PreToolUse ask decision requiring operator approval before mutation.",
	"federated_consumers":          "Optional local sibling consumer repository paths scanned by nomos verify --impact for downstream breakage.",
	"benchmark_ratchet":            "Opt-in runtime benchmark regression gate enforcing bounded latency and allocation budgets.",
	"command":                      "Shell command executed to collect Go -bench or JSON runtime metrics.",
	"baseline_file":                "Workspace-relative JSON file recording pinned benchmark baseline metrics (default: nomos.bench.baseline.json).",
	"max_regression_pct":           "Maximum allowed percentage regression over baseline metrics before rejecting verification (default: 15).",
	"exclude":                      "Workspace-relative glob patterns excluded from AST gates.",
	"intent_source_roots":          "Directories classified under the Intent plane (Law 7).",
	"substrate_source_roots":       "Directories classified under the Substrate plane (Law 7).",
	"architecture_boundaries":      "Declarative directional package import rules enforced across Go AST and polyglot source files.",
	"name":                         "Optional human-readable identifier for an architecture boundary rule.",
	"from":                         "Workspace-relative source file glob governed by this boundary rule.",
	"forbid_imports":               "Import path patterns disallowed from matching source files.",
	"allow_only":                   "Exclusive allowlist of permitted import path patterns for matching source files.",
	"bulkhead":                     "Enforce fault-bulkhead process-exit and panic isolation across matching auxiliary leaf boundaries.",
	"contracts":                    "Contract schema parity, UI membrane, and ingress boundaries.",
	"spec_roots":                   "Intent specification directories audited for contract grounding.",
	"schema_files":                 "Generated JSON Schema artifacts verified for Go SSoT byte parity.",
	"backend_roots":                "Backend source directories verified against contract schemas.",
	"strict_types":                 "Require strict structural type alignment across boundaries.",
	"verify_obligations":           "Require executable test bindings (@verifies TC-*) for all specification TC-* vectors.",
	"fail_on_stale_obligations":    "Reject verification when an Intent specification changed after its latest SUB-* receipt.",
	"membrane":                     "Frontend-to-backend DTO boundary verification settings.",
	"frontend_roots":               "Frontend component directories audited for defensive masks.",
	"backend_dto_roots":            "Backend DTO directories paired with frontend roots.",
	"banish_defensive_masks":       "Reject silent fallback masks that conceal contract drift.",
	"fail_on_contract_drift":       "Fail verification when DTO shapes diverge across boundaries.",
	"infra":                        "Environment variable and port ingress parity configuration.",
	"ingress_configs":              "Infrastructure manifest paths audited for port collisions.",
	"env_declarations":             "Environment template files (for example .env.example).",
	"port_scan":                    "Audit declared service ports for multi-seat collisions.",
	"fail_on_orphan_env":           "Fail when code reads environment variables absent from templates.",
	"auto_promote":                 "Allow automatic graduation of recurring verified invariants.",
	"thresholds":                   "Numerical AST complexity, size, clone, and coverage bounds.",
	"max_cognitive_debt_score":     "Maximum allowable per-file Cognitive Debt Score (statutory: 45).",
	"max_cyclomatic_complexity":    "Maximum per-function cyclomatic complexity (statutory: 15).",
	"max_file_loc":                 "Maximum lines of code per source file (statutory: 400).",
	"max_func_loc":                 "Maximum lines of code per function (statutory: 60).",
	"min_comment_density_pct":      "Minimum comment density percentage (0-100).",
	"min_test_coverage_pct":        "Minimum statement test coverage percentage (statutory: 55).",
	"min_clone_lines":              "Minimum AST line span flagged as a structural Type-2 clone.",
	"max_func_params":              "Maximum parameter count per function signature (statutory: 8).",
	"max_magic_string_duplication": "Maximum repeated string literal occurrences per package.",
	"max_package_files":            "Maximum non-test source files per package directory (statutory: 40).",
	"max_package_loc":              "Maximum non-test source lines of code per package directory (statutory: 5000).",
	"threshold_overrides":          "Ordered path-scoped threshold overrides applied to files matching workspace-relative globs.",
	"paths":                        "Workspace-relative glob patterns governed by this threshold override rule.",
	"probe_severities":             "Per-probe advisory severity map (error or warn) for tunable structural and Software Physics probes when strict_mode is false.",
	"custom_gates":                 "Declarative organization verification commands with diff scoping and write-locked protected_paths.",
	"id":                           "Unique lowercase slug identifier for a custom verification gate.",
	"scope_paths":                  "Optional workspace-relative globs limiting when a custom gate runs under verify_scope: diff.",
	"protected_paths":              "Workspace-relative script or policy globs automatically write-locked on SUB-* worktrees.",
	"severity":                     "Custom gate enforcement severity: error (default) or warn (advisory when strict_mode is false).",
	"timeout_seconds":              "Maximum subprocess execution timeout in seconds for a custom gate (1-600, default: 60).",
	"remedy":                       "Actionable fix recipe emitted to the agent when a custom gate rejects verification.",
	"coordination":                 "Zero-SaaS multi-seat Git-ref task claim coordination settings.",
	"mode":                         "Distributed coordination mode: local (default single-workstation ledger) or distributed (refs/nomos/claims/* CAS sync).",
	"remote":                       "Git remote name used for distributed claim CAS synchronization (default: origin).",
	"claim_ttl_seconds":            "Lease expiration window in seconds for distributed task claims (minimum: 60, default: 1800).",
	"collision_policy":             "Peer-claim overlap reaction policy: advisory (default warnings) or block (fail-closed pre-tool lockout).",
}

// GenerateConfigJSONSchema synthesizes the deterministic Draft 2020-12 JSON Schema
// for nomos.yaml directly from EcosystemConfig and DefaultNomosConfig (@intent: #EcosystemConfig).
func GenerateConfigJSONSchema() ([]byte, error) {
	defaults := DefaultNomosConfig()
	rootNode := reflectStructSchema(reflect.TypeOf(*defaults), reflect.ValueOf(*defaults))
	rootNode.Schema = JSONSchemaDraft202012URI
	rootNode.ID = NomosConfigSchemaID
	rootNode.Title = "Nomos Ecosystem Configuration (nomos.yaml)"
	rootNode.Description = "Deterministic configuration schema synthesized via Go reflection from config.EcosystemConfig (Law 4 Single Source of Truth)."

	encoded, err := json.MarshalIndent(rootNode, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed marshaling EcosystemConfig JSON schema: %w", err)
	}
	return append(encoded, '\n'), nil
}

// VerifyConfigJSONSchemaParity asserts that the on-disk nomos.schema.json matches
// the compiled EcosystemConfig SSoT byte-for-byte (@intent: #EcosystemConfig).
func VerifyConfigJSONSchemaParity(onDisk []byte) error {
	expected, err := GenerateConfigJSONSchema()
	if err != nil {
		return err
	}
	if !bytes.Equal(bytes.TrimSpace(onDisk), bytes.TrimSpace(expected)) {
		return fmt.Errorf("nomos.schema.json has drifted from compiled config.EcosystemConfig SSoT (Law 4)")
	}
	return nil
}

func reflectStructSchema(t reflect.Type, defVal reflect.Value) *JSONSchemaNode {
	closed := false
	props := make(map[string]*JSONSchemaNode)

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name, skip := parseJSONTagName(field)
		if skip {
			continue
		}
		var fieldDef reflect.Value
		if defVal.IsValid() && defVal.Kind() == reflect.Struct {
			fieldDef = defVal.Field(i)
		}
		propNode := reflectFieldSchema(field.Type, fieldDef, name)
		if t.Name() == "ContractsBoundaryConfig" && name == "contracts" {
			propNode.Description = "Specification, JSON Schema, and backend source contract parity settings."
		} else if desc, ok := configFieldDescriptions[name]; ok && propNode.Description == "" {
			propNode.Description = desc
		}
		applyStringEnumMetadata(name, propNode)
		applyNumericBounds(name, propNode)
		props[name] = propNode
	}

	return &JSONSchemaNode{
		Type:                 "object",
		Properties:           props,
		AdditionalProperties: &closed,
	}
}

type stringEnumSpec struct {
	enum []string
	def  string
}

var stringEnumMetadata = map[string]stringEnumSpec{
	"ratchet_mode":         {enum: []string{RatchetModeStandard, RatchetModeUpstream}, def: RatchetModeStandard},
	"verify_scope":         {enum: []string{VerifyScopeDiff, VerifyScopeRepo}, def: VerifyScopeDiff},
	"intent_twin_mode":     {enum: []string{IntentTwinModeOff, IntentTwinModeFeat, IntentTwinModeStrict}, def: IntentTwinModeOff},
	"tdd_mode":             {enum: []string{TDDModeOff, TDDModeRatchet, TDDModeDiff, TDDModeStrict}, def: TDDModeStrict},
	"coverage_mode":        {enum: []string{CoverageModeOff, CoverageModeArtifact, CoverageModeLive}, def: CoverageModeLive},
	"egress_mode":          {enum: []string{EgressModeStandard, EgressModeOffline, EgressModeAllowlist}, def: EgressModeStandard},
	"credential_read_mode": {enum: []string{CredentialReadModeHostDeny, CredentialReadModeStrict, CredentialReadModeTaintOnly}, def: CredentialReadModeHostDeny},
	"isolation_mode":       {enum: []string{IsolationModeWorktree, IsolationModeBranch}, def: IsolationModeWorktree},
	"mode":                 {enum: []string{CoordinationModeLocal, CoordinationModeDistributed}, def: CoordinationModeLocal},
	"remote":               {def: DefaultCoordinationRemote},
	"collision_policy":     {enum: []string{CollisionPolicyAdvisory, CollisionPolicyBlock}, def: CollisionPolicyAdvisory},
	"locale":               {enum: []string{i18n.LocaleEN, i18n.LocalePL, i18n.LocalePTBR}, def: i18n.LocaleEN},
	"severity":             {enum: []string{ProbeSeverityError, ProbeSeverityWarn}, def: ProbeSeverityError},
}

func applyStringEnumMetadata(name string, propNode *JSONSchemaNode) {
	spec, ok := stringEnumMetadata[name]
	if !ok {
		return
	}
	if len(spec.enum) > 0 {
		propNode.Enum = spec.enum
	}
	if spec.def != "" {
		propNode.Default = spec.def
	}
}

func reflectFieldSchema(ft reflect.Type, defVal reflect.Value, fieldName string) *JSONSchemaNode {
	if ft.Kind() == reflect.Ptr {
		var elemVal reflect.Value
		if defVal.IsValid() && !defVal.IsNil() {
			elemVal = defVal.Elem()
		}
		return reflectFieldSchema(ft.Elem(), elemVal, fieldName)
	}

	switch ft.Kind() {
	case reflect.Struct:
		return reflectStructSchema(ft, defVal)
	case reflect.Slice:
		elemNode := reflectFieldSchema(ft.Elem(), reflect.Value{}, "")
		return &JSONSchemaNode{Type: "array", Items: elemNode}
	case reflect.Map:
		return reflectMapSchema(ft, fieldName)
	default:
		return reflectScalarSchema(ft, defVal, fieldName)
	}
}

func reflectMapSchema(ft reflect.Type, fieldName string) *JSONSchemaNode {
	closed := false
	valNode := reflectFieldSchema(ft.Elem(), reflect.Value{}, "")
	pattern := "^[a-z0-9_]+$"
	if fieldName == "probe_severities" {
		valNode.Enum = []string{ProbeSeverityError, ProbeSeverityWarn}
	}
	return &JSONSchemaNode{
		Type:                 "object",
		PatternProperties:    map[string]*JSONSchemaNode{pattern: valNode},
		AdditionalProperties: &closed,
	}
}

func reflectScalarSchema(ft reflect.Type, defVal reflect.Value, fieldName string) *JSONSchemaNode {
	switch ft.Kind() {
	case reflect.Bool:
		node := &JSONSchemaNode{Type: "boolean"}
		if defVal.IsValid() && defVal.Bool() {
			node.Default = true
		}
		return node
	case reflect.Int, reflect.Int64:
		node := &JSONSchemaNode{Type: "integer"}
		if defVal.IsValid() && defVal.Int() != 0 {
			node.Default = defVal.Int()
		}
		return node
	default:
		node := &JSONSchemaNode{Type: "string"}
		if isNonEmptyDefaultString(defVal, fieldName) {
			node.Default = defVal.String()
		}
		return node
	}
}

func isNonEmptyDefaultString(defVal reflect.Value, fieldName string) bool {
	if !defVal.IsValid() || defVal.Kind() != reflect.String {
		return false
	}
	return defVal.String() != "" && fieldName != "project"
}

func parseJSONTagName(field reflect.StructField) (string, bool) {
	raw := field.Tag.Get("json")
	if raw == "-" {
		return "", true
	}
	if raw == "" {
		raw = field.Tag.Get("yaml")
	}
	if raw == "-" || raw == "" {
		return strings.ToLower(field.Name), raw == "-"
	}
	parts := strings.Split(raw, ",")
	name := strings.TrimSpace(parts[0])
	if name == "" || name == "-" {
		return "", true
	}
	return name, false
}

func applyNumericBounds(fieldName string, node *JSONSchemaNode) {
	if node == nil || node.Type != "integer" {
		return
	}
	zero := 0
	one := 1
	hundred := 100
	if strings.HasSuffix(fieldName, "_pct") {
		node.Minimum = &zero
		node.Maximum = &hundred
		return
	}
	if strings.HasPrefix(fieldName, "max_") || strings.HasPrefix(fieldName, "min_") {
		node.Minimum = &one
		return
	}
	if fieldName == "claim_ttl_seconds" {
		minTTL := MinClaimTTLSeconds
		node.Minimum = &minTTL
		node.Default = DefaultClaimTTLSeconds
		return
	}
	if fieldName == "timeout_seconds" {
		maxTimeout := MaxCustomGateTimeoutSeconds
		node.Minimum = &one
		node.Maximum = &maxTimeout
		node.Default = DefaultCustomGateTimeoutSeconds
	}
}
