// Package xray implements read-only zero-init brownfield structural diagnostics
// and Day-0 baseline envelope snapshotting across polyglot repositories.
// @intent intent.md
// @intent polyglot_ast_gate_spec.md
// @intent task_lifecycle_cli_spec.md
package xray

import "github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"

// DefaultTopHotspots defines the default number of ranked hotspot files emitted in XrayReport.
const DefaultTopHotspots = 10

// BaselineSchemaVersion identifies the wire contract version for nomos.baseline.json.
const BaselineSchemaVersion = "1.0"

// XrayScanOptions configures read-only brownfield structural scanning (#XrayScanOptions).
type XrayScanOptions struct {
	TopHotspots   int    `json:"top_hotspots"`
	DiffBaseRef   string `json:"diff_base_ref,omitempty"`
	MaxFileLOC    int    `json:"max_file_loc,omitempty"`
	MaxFuncLOC    int    `json:"max_func_loc,omitempty"`
	MaxComplexity int    `json:"max_complexity,omitempty"`
}

// DefaultScanOptions returns canonical XrayScanOptions bounds.
func DefaultScanOptions() XrayScanOptions {
	return XrayScanOptions{TopHotspots: DefaultTopHotspots}
}

// XrayHotspot ranks a single source file by aggregated structural debt (#XrayHotspot).
type XrayHotspot struct {
	File                    string   `json:"file"`
	Language                string   `json:"language"`
	LOC                     int      `json:"loc"`
	CDS                     int      `json:"cds"`
	MaxComplexity           int      `json:"max_complexity"`
	MaxFuncLOC              int      `json:"max_func_loc"`
	MaxParams               int      `json:"max_params,omitempty"`
	MaxNesting              int      `json:"max_nesting,omitempty"`
	Clones                  int      `json:"clones,omitempty"`
	Stubs                   int      `json:"stubs,omitempty"`
	UncheckedErrors         int      `json:"unchecked_errors,omitempty"`
	SecretLeaks             int      `json:"secret_leaks,omitempty"`
	UntypedBoundaryReads    int      `json:"untyped_boundary_reads,omitempty"`
	PhantomWireKeys         int      `json:"phantom_wire_keys,omitempty"`
	UntrackedWorkarounds    int      `json:"untracked_workarounds,omitempty"`
	SecuritySinks           int      `json:"security_sinks,omitempty"`
	LoopAmplifications      int      `json:"loop_amplifications,omitempty"`
	StateEntropyTypes       int      `json:"state_entropy_types,omitempty"`
	FlowCausalityIssues     int      `json:"flow_causality_issues,omitempty"`
	ErrorConservationIssues int      `json:"error_conservation_issues,omitempty"`
	InvertedGravityImports  int      `json:"inverted_gravity_imports,omitempty"`
	TemporalBreakingChanges int      `json:"temporal_breaking_changes,omitempty"`
	TransitiveCallEffects   int      `json:"transitive_call_effects,omitempty"`
	ResourceLifecycleLeaks  int      `json:"resource_lifecycle_leaks,omitempty"`
	RetryIdempotencyIssues  int      `json:"retry_idempotency_issues,omitempty"`
	WireConservationDrifts  int      `json:"wire_conservation_drifts,omitempty"`
	ClosureRaceHazards      int      `json:"closure_race_hazards,omitempty"`
	MockTheaterTests        int      `json:"mock_theater_tests,omitempty"`
	EntrypointHops          *int     `json:"entrypoint_hops,omitempty"`
	EntrypointPath          string   `json:"entrypoint_path,omitempty"`
	Reasons                 []string `json:"reasons,omitempty"`
}

// XrayTopologyNode describes a source module on the dependency spine, branch set, or unreached set (#XrayTopologyNode).
type XrayTopologyNode struct {
	File       string `json:"file"`
	Label      string `json:"label"`
	Language   string `json:"language"`
	LOC        int    `json:"loc"`
	CDS        int    `json:"cds,omitempty"`
	Depth      int    `json:"depth"`
	ParentFile string `json:"parent_file,omitempty"`
	InDegree   int    `json:"in_degree,omitempty"`
	OutDegree  int    `json:"out_degree,omitempty"`
}

// XrayTopologyGraph captures the dependency spine, sampled reachable branches, and unreached files (#XrayTopologyGraph).
type XrayTopologyGraph struct {
	Entrypoints []string           `json:"entrypoints,omitempty"`
	Spine       []XrayTopologyNode `json:"spine,omitempty"`
	Branches    []XrayTopologyNode `json:"branches,omitempty"`
	Dust        []XrayTopologyNode `json:"dust,omitempty"`
}

// XrayBaselineEnvelope records observed upper-bound structural metrics for baseline locking (#XrayBaselineEnvelope).
type XrayBaselineEnvelope struct {
	ObservedMaxFileLOC           int  `json:"observed_max_file_loc"`
	ObservedMaxFuncLOC           int  `json:"observed_max_func_loc"`
	ObservedMaxComplexity        int  `json:"observed_max_complexity"`
	ObservedMaxCDS               int  `json:"observed_max_cds"`
	ObservedMaxPackageFiles      int  `json:"observed_max_package_files"`
	ObservedMaxParams            int  `json:"observed_max_params"`
	ObservedMaxNesting           int  `json:"observed_max_nesting"`
	CloneGroupCount              int  `json:"clone_group_count"`
	ObservedUnreachedFiles       int  `json:"observed_unreached_files,omitempty"`
	ObservedInstructionDrift     *int `json:"observed_instruction_drift,omitempty"`
	ObservedUntrackedWorkarounds *int `json:"observed_untracked_workarounds,omitempty"`
}

// XrayDriftItem describes a broken path, script command, or scoped symbol reference in agent instructions (#XrayDriftItem).
type XrayDriftItem struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Detail string `json:"detail,omitempty"`
}

// XrayInstructionDrift summarizes stale references across repository instruction and skill files (#XrayInstructionDrift).
type XrayInstructionDrift struct {
	FilesChecked int             `json:"files_checked"`
	DeadPaths    int             `json:"dead_paths"`
	DeadScripts  int             `json:"dead_scripts"`
	DeadSymbols  int             `json:"dead_symbols"`
	TotalDrifted int             `json:"total_drifted"`
	Items        []XrayDriftItem `json:"items,omitempty"`
}

// XrayNeverRule describes a prohibitive governance rule extracted from repository prose and its sensor status (#XrayNeverRule).
type XrayNeverRule struct {
	File            string `json:"file"`
	Line            int    `json:"line"`
	Text            string `json:"text"`
	Backed          bool   `json:"backed"`
	Sensor          string `json:"sensor,omitempty"`
	SuggestedSensor string `json:"suggested_sensor,omitempty"`
}

// XrayNeverCoverage summarizes prose prohibitive rules versus active deterministic sensors (#XrayNeverCoverage).
type XrayNeverCoverage struct {
	TotalNevers    int             `json:"total_nevers"`
	BackedNevers   int             `json:"backed_nevers"`
	WishNevers     int             `json:"wish_nevers"`
	CoveragePct    int             `json:"coverage_pct"`
	SourcesScanned []string        `json:"sources_scanned,omitempty"`
	UnbackedWishes []XrayNeverRule `json:"unbacked_wishes,omitempty"`
}

// XrayDepLeverageItem measures source import fan-in for a declared direct manifest dependency (#XrayDepLeverageItem).
type XrayDepLeverageItem struct {
	Ecosystem         string   `json:"ecosystem"`
	Manifest          string   `json:"manifest"`
	Dependency        string   `json:"dependency"`
	DirectImportFiles int      `json:"direct_import_files"`
	ImportingPackages int      `json:"importing_packages"`
	SampleImporters   []string `json:"sample_importers,omitempty"`
}

// XrayDependencyLeverage summarizes direct manifest dependency fan-in across repository source files (#XrayDependencyLeverage).
type XrayDependencyLeverage struct {
	TotalDirectDeps int                   `json:"total_direct_deps"`
	SingleSiteDeps  int                   `json:"single_site_deps"`
	ZeroImportDeps  int                   `json:"zero_import_deps"`
	Items           []XrayDepLeverageItem `json:"items,omitempty"`
}

// XrayDarkMatterPair summarizes an entangled historical co-change file pair lacking an AST import edge (#XrayDarkMatterPair).
type XrayDarkMatterPair struct {
	FileA       string `json:"file_a"`
	FileB       string `json:"file_b"`
	CoCommits   int    `json:"co_commits"`
	CouplingPct int    `json:"coupling_pct"`
}

// XrayReport summarizes zero-init polyglot structural debt and hangover indicators (#XrayReport).
type XrayReport struct {
	ProjectName             string                             `json:"project_name"`
	DiffBaseRef             string                             `json:"diff_base_ref,omitempty"`
	DiffFiles               int                                `json:"diff_files,omitempty"`
	DurationMillis          int64                              `json:"duration_ms"`
	Initialized             bool                               `json:"initialized"`
	FilesScanned            int                                `json:"files_scanned"`
	TotalLOC                int                                `json:"total_loc"`
	Languages               map[string]int                     `json:"languages"`
	UnscannedCodeFiles      int                                `json:"unscanned_code_files,omitempty"`
	UnscannedCodeLOC        int                                `json:"unscanned_code_loc,omitempty"`
	UnscannedLanguages      map[string]int                     `json:"unscanned_languages,omitempty"`
	CoveragePct             int                                `json:"coverage_pct"`
	CoverageState           string                             `json:"coverage_state,omitempty"`
	HangoverScore           int                                `json:"hangover_score"`
	Grade                   string                             `json:"grade"`
	MaxFileLOCThreshold     int                                `json:"max_file_loc_threshold,omitempty"`
	MaxFuncLOCThreshold     int                                `json:"max_func_loc_threshold,omitempty"`
	MaxComplexityThreshold  int                                `json:"max_complexity_threshold,omitempty"`
	CloneGroups             int                                `json:"clone_groups"`
	MonolithFiles           int                                `json:"monolith_files"`
	OversizedFuncs          int                                `json:"oversized_funcs"`
	HighArityFuncs          int                                `json:"high_arity_funcs"`
	DeepNestingFuncs        int                                `json:"deep_nesting_funcs"`
	EmptyStubs              int                                `json:"empty_stubs"`
	SkippedTests            int                                `json:"skipped_tests"`
	UncheckedErrors         int                                `json:"unchecked_errors"`
	SecretPathLeaks         int                                `json:"secret_path_leaks"`
	MagicStringGroups       int                                `json:"magic_string_groups"`
	SecuritySinks           int                                `json:"security_sinks"`
	ReachableSinks          int                                `json:"reachable_sinks,omitempty"`
	LoopAmplifications      int                                `json:"loop_amplifications,omitempty"`
	StateEntropyTypes       int                                `json:"state_entropy_types,omitempty"`
	FlowCausalityIssues     int                                `json:"flow_causality_issues,omitempty"`
	ErrorConservationIssues int                                `json:"error_conservation_issues,omitempty"`
	InvertedGravityImports  int                                `json:"inverted_gravity_imports,omitempty"`
	TemporalBreakingChanges int                                `json:"temporal_breaking_changes,omitempty"`
	TransitiveCallEffects   int                                `json:"transitive_call_effects,omitempty"`
	ResourceLifecycleLeaks  int                                `json:"resource_lifecycle_leaks,omitempty"`
	RetryIdempotencyIssues  int                                `json:"retry_idempotency_issues,omitempty"`
	WireConservationDrifts  int                                `json:"wire_conservation_drifts,omitempty"`
	ClosureRaceHazards      int                                `json:"closure_race_hazards,omitempty"`
	MockTheaterTests        int                                `json:"mock_theater_tests,omitempty"`
	TemporalBaseRef         string                             `json:"temporal_base_ref,omitempty"`
	DarkMatterPairs         []XrayDarkMatterPair               `json:"dark_matter_pairs,omitempty"`
	UntypedBoundaryReads    int                                `json:"untyped_boundary_reads"`
	PhantomWireKeys         int                                `json:"phantom_wire_keys"`
	UntrackedWorkarounds    int                                `json:"untracked_workarounds"`
	InferredBoundaries      int                                `json:"inferred_boundaries"`
	SpineDepth              int                                `json:"spine_depth"`
	ReachableFiles          int                                `json:"reachable_files"`
	UnreachedFiles          int                                `json:"unreached_files"`
	Topology                *XrayTopologyGraph                 `json:"topology,omitempty"`
	NeverCoverage           *XrayNeverCoverage                 `json:"never_coverage,omitempty"`
	InstructionDrift        *XrayInstructionDrift              `json:"instruction_drift,omitempty"`
	DependencyLeverage      *XrayDependencyLeverage            `json:"dependency_leverage,omitempty"`
	ComplexitySummary       []ComplexityMetricRow              `json:"complexity_summary,omitempty"`
	TrivialWrappers         int                                `json:"trivial_wrappers,omitempty"`
	WrapperBurstFiles       []string                           `json:"wrapper_burst_files,omitempty"`
	Hotspots                []XrayHotspot                      `json:"hotspots,omitempty"`
	AgentIngressIssues      []agentingress.AgentIngressFinding `json:"agent_ingress_issues,omitempty"`
	BaselineEnvelope        XrayBaselineEnvelope               `json:"baseline_envelope"`
	RampSteps               []string                           `json:"ramp_steps,omitempty"`
	NextCommand             string                             `json:"next_command"`
}

// XrayBaselineManifest persists trunk-pinned Day-0 structural debt bounds in nomos.baseline.json (#XrayBaselineManifest).
type XrayBaselineManifest struct {
	SchemaVersion      string               `json:"schema_version"`
	ProjectName        string               `json:"project_name"`
	RecordedAt         string               `json:"recorded_at"`
	HeadCommit         string               `json:"head_commit,omitempty"`
	HangoverScore      int                  `json:"hangover_score"`
	Grade              string               `json:"grade"`
	FilesScanned       int                  `json:"files_scanned"`
	TotalLOC           int                  `json:"total_loc"`
	InferredBoundaries int                  `json:"inferred_boundaries"`
	BaselineEnvelope   XrayBaselineEnvelope `json:"baseline_envelope"`
	PinnedAgentConfigs map[string]string    `json:"pinned_agent_configs,omitempty"`
}
