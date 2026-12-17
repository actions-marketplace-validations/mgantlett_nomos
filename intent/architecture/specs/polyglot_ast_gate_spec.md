---
authors:
  - Mark Gantlett
  - Nomos Open-Core Substrate
classification: public
date: "2026-10-05"
plane: intent
ssot_repository: nomos
status: active
title: "Pure-Go Polyglot AST Gate and X-Ray Engine"
type: spec
---

# Pure-Go Polyglot AST Gate and X-Ray Engine

---

## 1. Executive Summary & Problem Statement

Gen 2 Nomos quality gates relied on stateless line-scanning regex heuristics for complexity, docstring density, and forbidden literal audits. Line regexes broke on polyglot workspaces and produced false positives inside comments and multiline strings. Gen 3 replaced line regexes with CGo Tree-sitter bindings, which broke static cross-compilation and required host C toolchains.

In strict compliance with **Law 2 (The Non-Verbal Proof Law)**, this specification formalizes the **Pure-Go Polyglot AST Gate and X-Ray Engine** (`polyast` and `xray`). The engine executes `go/ast` for Go alongside pure-Go comment- and string-stripping parsers across TypeScript, JavaScript, Svelte, Python, Ruby, and Rust. It also covers C/C++, Java, Kotlin, C#, and PHP (12 code families). All parsers compile with `CGO_ENABLED=0` and require zero WebAssembly or C runtimes. The engine also validates HTML, CSS, YAML, and Markdown files.

The engine binds directly to `polyast.PolyglotASTEngine` and `polyast.GateEvaluationReport` (`substrate/src/nomos/modules/verify/polyast/types.go`). It evaluates extracted AST metrics against `config.ThresholdsConfig` (`nomos.yaml` and `nomos.schema.json`) across all registered DoD gates in the 21 Invariant Cells.

```mermaid
graph TD
    A["Source File Ingestion"] --> B["SourceRootResolver (nomos.yaml)"]
    B --> C["Pure-Go PolyglotASTEngine (go/ast + Lexical/Block Scanners)"]
    C --> D{"Syntax or Delimiter Imbalance?"}
    D -- Yes --> E["Fail-Closed Pre-Flight (Exit 1)"]
    D -- No --> F["Extract Functions, Comments, Branches & Ceremonial Shim Checks"]
    F --> G["Compute Mathematical Predicates (M, CDS, Density)"]
    G --> H["Evaluate ThresholdsConfig (nomos.yaml)"]
    H --> I["DoD Gate Verdict (PASS / FAIL)"]
```

---

## 2. Axiomatic Invariants & Governing Laws

| Law # | Law Name | Architectural Invariant Enforced in Polyglot AST Engine |
| :---: | :--- | :--- |
| **Law 2** | **The Non-Verbal Proof Law** | Enforces deterministic comment- and string-stripped AST proof and blocks ceremonial magic-byte shims. |
| **Law 4** | **The Single Source of Truth Law** | Maps extracted metrics 1-to-1 to `FunctionMetric`, `FileMetric`, and `config.ThresholdsConfig`. |
| **Law 5** | **The Zero-Hardcoded-Path Law** | Resolves roots dynamically via `#SourceRootConfig` with zero hardcoded path literals. |
| **Law 6** | **The Canonical Singularity Law** | Evaluates all supported languages through one canonical pure-Go `PolyglotASTEngine` runtime (`CGO_ENABLED=0`). |
| **Law 7** | **The Fail-Closed Pre-Flight Law** | Unbalanced delimiters or syntax errors trigger immediate pre-flight abort (exit 1). |

---

## 3. Architectural Decisions & Mathematical Predicates

### 3.1 Pure-Go Multi-Language Structural Extraction (`CGO_ENABLED=0`)
`polyast` avoids CGo grammars and WebAssembly runtimes entirely. It strips comments, docstrings, raw strings, and character literals in one pass before tracking declaration scopes:

1. **Go (`go/ast` & Brace Scanner):** Parses full compiler AST nodes alongside brace-delimited `func` declarations, doc comments, and control-flow branches (`if`, `for`, `case`, `&&`, `||`).
2. **Brace Languages (`typescript`, `javascript`, `svelte`, `rust`, `c`, `cpp`, `java`, `kotlin`, `csharp`, `php`):** Validates balanced `{}`/`()`/`[]` delimiters over cleaned source. It extracts Svelte `<script>` blocks, JS member/prototype functions, and PHP functions/methods. It attaches doc comments and counts control branches (`if`, `elseif`, `for`, `foreach`, `while`, `catch`, `case`, `?`, `&&`, `||`, `??`).
3. **Indentation & Block-Keyword Languages (`python`, `ruby`):** Tracks `def` indentation depth in Python with decorator climbing. It also tracks `def` and `do`..`end` nesting in Ruby alongside decision branches.

### 3.2 Concrete Mathematical Predicates

#### 1. Cyclomatic Complexity ($M$)
For any function node $F$, the engine computes cyclomatic complexity as:

$$M(F) = 1 + \sum_{b \in F} \mathbb{I}(b \in \text{Branches})$$

Go and brace-language functions pass `Cell 1.1 (complexity)` when $M(F) \le \text{thresholds.max\_complexity}$ (default: `15`). Python and Ruby indent-language functions default to `MaxPolyglotCyclomaticComplexity` (`10`) when `thresholds.max_complexity` remains `15`. Explicit overrides and brownfield baseline ratchets remain honored across all languages.

#### 2. Docstring Adjacency & Density
A function possesses a valid docstring when a comment node precedes the declaration within vertical distance $\Delta \text{line} \le 1$.

$$\text{Docstring Density} = \left( \frac{\text{documented functions}}{\text{total functions}} \right) \times 100$$

The workspace passes `Cell 2.1 (docstrings)` when $\text{Docstring Density} \ge \text{thresholds.min\_docstring\_density}$ (default: 10%).

#### 3. Cognitive Debt Score ($CDS$)
For any source file $S$ containing functions $F_1, \dots, F_k$:

$$CDS(S) = \sum_{i=1}^k \left( \max(0, M(F_i) - 10) \times 2.0 + \max(0, \text{LOC}(F_i) - 30) \times 0.5 \right) + \max(0, 100 - \text{Density}) \times 0.2$$

The file passes `Cell 1.1 (cognitive_debt)` when $CDS(S) \le \text{thresholds.max\_cds}$ (default: 45).

### 3.3 Java, C#, & Ceremonial Magic-Byte Anti-Shim Contracts
`EvaluateJavaAST` and `EvaluateCSharpAST` validate balanced `{}`/`()`/`[]` delimiters and statement structure in pure Go (`CGO_ENABLED=0`). Anti-shim evaluation rejects empty bodies, placeholder exception throws (`NotImplementedException`, `UnsupportedOperationException`), and single-statement constant-return stubs on parameterized methods. `CheckCeremonialMagicByteShims` inspects non-test production source files and rejects inline WebAssembly or executable binary magic-header byte slices (`0x00, 0x61, 0x73, 0x6d` / `\x00asm`) used to fabricate runtime theater. `ExtractExportedSymbols` and `mtpo.ExtractFileASTSets` index `public` Java and C# types and methods for collision and impact graphs.

### 3.4 Loop Amplification & State-Space Entropy Predicates
Two first-class pure-Go probes enforce dynamical efficiency and algebraic state hygiene across every supported code family:

1. **`Cell 1.1 (loop_amplification)`:** Builds an intra-repo function call map $G_{\text{call}}$ indexing direct I/O sinks and linear scans. Direct sinks include HTTP requests, non-empty-argument SQL queries (excluding 0-arg `url.Query()`), and regex compilation. From collection loop scopes (excluding bare daemon event tickers, retry/deadline/causal-turn loops, and asynchronous goroutine/Promise fan-out), bounded BFS traverses up to 4 call hops. It rejects direct or transitive I/O amplification and $O(N^2)$ nested linear lookups (excluding $O(1)$ CIDR `Contains(ip)` bitmask checks) while honoring brownfield diff ratchets.
2. **`Cell 4.1 (state_entropy)`:** Extracts struct, class, interface, and record fields across all 12 languages without type-name suffix exemptions. Renaming types to `*Config` or `*Options` never bypasses structural evaluation. It rejects mutually-exclusive lifecycle boolean clusters ($\ge 3$ phase poles or explicit status plus $\ge 2$ lifecycle booleans). It also rejects un-discriminated parallel nullable outcome soup pairing error and nullable result fields with lifecycle booleans or third nullable branches. Pure declarative configuration trees pass cleanly.

### 3.5 Flow Causality & Error-Conservation Bulkhead Predicates
Two additional pure-Go dynamical probes enforce concurrency safety and fault isolation across every supported code family:

1. **`Cell 7.2 (flow_causality)`:** Rejects unbounded HTTP stream reads lacking `LimitReader` or `MaxBytesReader`, missing Python HTTP timeouts, and explicit zero timeouts. It tracks mutex scopes to reject direct or transitive blocking external I/O under mutexes and AB/BA mutex-order cycles. It also rejects unguarded async spawns (`go func` panics without `recover`, C# `async void`, and throwing threads lacking recovery).
2. **`Cell 7.2 (error_conservation)`:** Rejects causal error-entropy collapse in non-predicate functions returning bare `false` or static errors dropping caught root-cause errors. It enforces Crown-to-Leaf fault bulkheads banning process-terminating calls (`os.Exit`, `log.Fatal`, `panic`, `sys.exit`, `process.exit`) inside auxiliary leaf directories or rules configured with `bulkhead: true`.

### 3.6 Stability Gradient, Dark Matter Co-Change & Temporal Compatibility Predicates
Two final open-core probes enforce architectural gravity and temporal wire stability across every supported code family:

1. **`Cell 1.1 (stability_gradient)`:** Computes package instability $I = \text{FanOut}/(\text{FanIn}+\text{FanOut})$ across intra-repo imports. It rejects bedrock packages ($\text{FanIn}\ge5$, $I\le0.25$) importing volatile leaves ($\text{FanIn}\le1$, $\text{FanOut}\ge4$, $I\ge0.80$). Bounded Git history (`<= 120` commits) surfaces Dark Matter pairs ($\ge3$ co-commits, $\ge65\%$ coupling, lacking direct or shared-contract AST edges). Corpus snapshots honor `quality_gates.exclude`, string/buffer loop receivers, 2-token lifecycle poles, and SvelteKit/Vite manifest roots.
2. **`Cell 4.2 (temporal_compat)`:** Compares current contracts against the latest local Git release ref or trunk fallback (`main`). It rejects unapproved removals across exported wire DTO fields, `*.schema.json` properties, required constraints, public CLI flags, and SQLite columns. Explicit version bumps or active `INT-*` specification updates authorize breaking evolution cleanly.

---

## 4. Formal Go Contracts & Canonical 7x3 Sensor Bindings

### 4.1 Thresholds Configuration (`config.ThresholdsConfig` / `nomos.schema.json`)
The engine evaluates extracted AST metrics deterministically against `config.ThresholdsConfig`:

```json
{
  "max_cognitive_debt_score": 45,
  "max_cyclomatic_complexity": 15,
  "max_file_loc": 400,
  "max_func_loc": 60,
  "min_comment_density_pct": 10,
  "min_test_coverage_pct": 55,
  "max_package_files": 40
}
```

### 4.2 Substrate Go Engine Contract (`substrate/src/nomos/modules/verify/polyast/types.go`)
```go
package polyast

import "context"

// FunctionMetric captures per-function complexity and line count metrics.
type FunctionMetric struct {
	File           string `json:"file"`
	Line           int    `json:"line"`
	Name           string `json:"name"`
	Complexity     int    `json:"complexity"`
	Cognitive      int    `json:"cognitive,omitempty"`
	MaxNesting     int    `json:"max_nesting,omitempty"`
	NPath          int    `json:"npath,omitempty"`
	Exits          int    `json:"exits,omitempty"`
	TrivialWrapper bool   `json:"trivial_wrapper,omitempty"`
	LOC            int    `json:"loc"`
	Documented     bool   `json:"documented"`
	EmptyBlock     bool   `json:"empty_block,omitempty"`
}

// FileMetric captures per-file line count and cognitive debt metrics.
type FileMetric struct {
	Name         string `json:"name"`
	LOC          int    `json:"loc"`
	CDS          int    `json:"cds"`
	WrapperBurst bool   `json:"wrapper_burst,omitempty"`
}

// GateEvaluationReport aggregates polyglot AST verification findings.
type GateEvaluationReport struct {
	Functions       []FunctionMetric `json:"functions"`
	Files           []FileMetric     `json:"files"`
	Documented      int              `json:"documented"`
	Total           int              `json:"total"`
	Density         int              `json:"density"`
	EmptyBlocks     []string         `json:"empty_blocks,omitempty"`
	SkippedTests    []string         `json:"skipped_tests,omitempty"`
	HeadingLevels   []int            `json:"heading_levels,omitempty"`
	OutlineVerified bool             `json:"outline_verified,omitempty"`
	Passed          bool             `json:"pass"`
}

// EngineThresholds holds DoD thresholds for polyglot evaluation (#EngineThresholds).
type EngineThresholds struct {
	MaxComplexity        int
	MaxFuncLOC           int
	MaxFileLOC           int
	MaxCDS               int
	MinDocstringDensity  int
	MaxNPath             int
	BlockTrivialWrappers bool
}

// PolyglotASTEngine executes pure-Go polyglot lexical and structural AST analysis (#PolyglotASTEngine).
type PolyglotASTEngine struct{}

// LoopAmplificationFinding describes a direct or transitive loop I/O sink or nested linear scan (#LoopAmplificationFinding).
type LoopAmplificationFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
	Kind     string `json:"kind"`
	Chain    string `json:"chain,omitempty"`
	Detail   string `json:"detail"`
}

// StateEntropyFinding describes an illegal boolean lifecycle cluster or parallel nullable outcome record (#StateEntropyFinding).
type StateEntropyFinding struct {
	File         string   `json:"file"`
	Line         int      `json:"line"`
	TypeName     string   `json:"type_name"`
	Kind         string   `json:"kind"`
	Fields       []string `json:"fields"`
	InvalidRatio string   `json:"invalid_ratio,omitempty"`
}

func CalculateCDS(functions []FunctionMetric, density int) int
func EvaluateJavaAST(ctx context.Context, filePath string, content []byte) (*GateEvaluationReport, error)
func EvaluateCSharpAST(ctx context.Context, filePath string, content []byte) (*GateEvaluationReport, error)
func ExtractExportedSymbols(lang string, content []byte) []string
func ScanCorpusLoopAmplifications(sources map[string][]byte) []LoopAmplificationFinding
func ScanCorpusStateEntropy(sources map[string][]byte) []StateEntropyFinding
```

```go
package physast

import "github.com/mgantlett/nomos/substrate/src/nomos/core/config"

// FlowCausalityFinding describes an unbounded I/O stream, lock-order hazard, or unguarded async spawn (#FlowCausalityFinding).
type FlowCausalityFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
	Kind     string `json:"kind"`
	Detail   string `json:"detail"`
}

// ErrorConservationFinding describes causal error-context loss or an un-bulkheaded auxiliary leaf termination (#ErrorConservationFinding).
type ErrorConservationFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
	Kind     string `json:"kind"`
	Detail   string `json:"detail"`
}

// StabilityGradientFinding describes a directional bedrock-to-volatile package import inversion (#StabilityGradientFinding).
type StabilityGradientFinding struct {
	File              string  `json:"file"`
	CallerPkg         string  `json:"caller_pkg"`
	CalleePkg         string  `json:"callee_pkg"`
	CallerInstability float64 `json:"caller_instability"`
	CalleeInstability float64 `json:"callee_instability"`
	DeltaI            float64 `json:"delta_i"`
}

// DarkMatterPair describes two frequently co-mutating files with zero direct AST import edge (#DarkMatterPair).
type DarkMatterPair struct {
	FileA       string `json:"file_a"`
	FileB       string `json:"file_b"`
	CoCommits   int    `json:"co_commits"`
	CouplingPct int    `json:"coupling_pct"`
}

// TemporalCompatFinding describes a breaking wire, schema, CLI flag, or SQLite change since baseline ref (#TemporalCompatFinding).
type TemporalCompatFinding struct {
	File    string `json:"file"`
	Surface string `json:"surface"`
	Symbol  string `json:"symbol"`
	BaseRef string `json:"base_ref"`
	Detail  string `json:"detail"`
}

func ScanCorpusFlowCausality(sources map[string][]byte) []FlowCausalityFinding
func ScanCorpusErrorConservation(sources map[string][]byte, rules []config.ArchitectureBoundaryRule) []ErrorConservationFinding
func ScanCorpusStabilityGradient(sources map[string][]byte) []StabilityGradientFinding
func ScanDarkMatterCoChanges(repoRoot string, sources map[string][]byte) []DarkMatterPair
func ScanTemporalCompatibility(repoRoot, explicitBaseRef string, allowIntentAuth bool) ([]TemporalCompatFinding, string)
```

### 4.3 Canonical 7x3 Matrix Sensor Bindings
The Pure-Go Polyglot AST Engine directly underpins nine automated sensor probes in `substrate/src/nomos/modules/verify/matrix.go`:

1. **`Cell 2.1 (anti_shim)`**: Detects empty AST blocks, stub bodies, constant-return shims, coverage pragmas, and ceremonial magic-byte slices (`CheckCeremonialMagicByteShims`).
2. **`Cell 2.1 (docstrings)`**: Evaluates docstring adjacency across exported functions.
3. **`Cell 1.1 (complexity)`**: Computes $M(F)$ across 12 languages and rejects mid-switch `default:` clauses. Emits `file:start-end` extraction targets on complexity, LOC, or arity breaches.
4. **`Cell 1.1 (max_file_loc)`**: Enforces file line limits and `max_package_files` (`40`). Under `ratchet_mode: upstream`, relaxes baseline file LOC/CDS ceilings while blocking collateral function moves and mismatched copyright emails. The gate also blocks net-new micro-files in high-fanout packages whenever receptive sibling files exist. `ScanPackageCohesionViolations` rejects duplicate cross-package `// Package ...` docstrings and zero-edge command spillover files across multi-file Go packages.
5. **`Cell 1.1 (cognitive_debt)`**: Enforces $CDS \le 45$ on strict files, preserves baselines across `git diff --find-renames=50%` moves, and emits `PrescribeRatchetedCDSRecipe` under `ratchet_mode: standard`. Diff-scoped clone evaluation indexes live corpus AST skeletons to detect net-new cross-package clones. `ScanCorePrimitiveShadowing` rejects non-`core` Go functions outside pure-leaf packages that re-implement byte-level POSIX shell quote and separator loops instead of calling `core/capbac`.
6. **`Cell 5.1 (magic_strings)`**: Scans string literal AST nodes across Go, TypeScript, and Svelte for unconfigured localhost ports or URLs.
7. **`FastFileRadar (CWE-22)`**: Flags unconfined dynamic subpath reads under `base_dir`/`baseDir`, ignores constant literal subpaths, and emits language-specific 1-turn confinement recipes.
8. **`Cell 2.2 (go_toolchain)` (`corpus_command`)**: Executes declarative reference-corpus regression checks with `NOMOS_BASELINE_REF` and fails closed on non-zero exit status.
9. **`Cell 5.1 (magic_string_duplication)`**: Rejects intra-package string repeats and cross-file Composite-Set Jaccard clusters ($|A \cap B| \ge 4$, $J \ge 0.50$, $\ge 3$ production files). `ScanTaxonomyJaccardClusters` extracts composite literals, multi-value `case` arms, and `||` equality chains over `vscope.MemoizedCorpusSourceMap` while honoring brownfield ratchets. `workspace.IsIgnoredScanDir` and `workspace.LanguageByExt` serve as the canonical directory-ignore and 12-language extension SSoT.

**Canonical Diff-Scope Singularity (`vscope.ResolveDiffScope`)**: All corpus-wide sensors resolve diff targets through `vscope.ResolveDiffScope` (`ResolveEffectiveVerifyScope == VerifyScopeDiff`), returning zero violations when `diffScoped && len(scope) == 0`.

### 4.4 Zero-Init Brownfield X-Ray & Dependency Leverage Contract (`substrate/src/nomos/modules/verify/xray/types.go`)
`nomos xray` and `nomos init --baseline` evaluate uninitialized polyglot repositories using `xray.ScanRepository` without mutating repository files or SQLite state:

```go
package xray

// XrayScanOptions configures read-only brownfield structural scanning (#XrayScanOptions).
type XrayScanOptions struct {
	TopHotspots   int    `json:"top_hotspots"`
	DiffBaseRef   string `json:"diff_base_ref,omitempty"`
	MaxFileLOC    int    `json:"max_file_loc,omitempty"`
	MaxFuncLOC    int    `json:"max_func_loc,omitempty"`
	MaxComplexity int    `json:"max_complexity,omitempty"`
}

// XrayHotspot ranks a single source file by aggregated structural debt (#XrayHotspot).
type XrayHotspot struct {
	File                 string   `json:"file"`
	Language             string   `json:"language"`
	LOC                  int      `json:"loc"`
	CDS                  int      `json:"cds"`
	MaxComplexity        int      `json:"max_complexity"`
	MaxFuncLOC           int      `json:"max_func_loc"`
	MaxParams            int      `json:"max_params,omitempty"`
	MaxNesting           int      `json:"max_nesting,omitempty"`
	Clones               int      `json:"clones,omitempty"`
	Stubs                int      `json:"stubs,omitempty"`
	UncheckedErrors      int      `json:"unchecked_errors,omitempty"`
	SecretLeaks          int      `json:"secret_leaks,omitempty"`
	UntypedBoundaryReads int      `json:"untyped_boundary_reads,omitempty"`
	PhantomWireKeys      int      `json:"phantom_wire_keys,omitempty"`
	UntrackedWorkarounds int      `json:"untracked_workarounds,omitempty"`
	SecuritySinks        int      `json:"security_sinks,omitempty"`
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
	EntrypointPath       string   `json:"entrypoint_path,omitempty"`
	Reasons              []string `json:"reasons,omitempty"`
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

// ComplexityMetricRow summarizes one metric dimension across all scanned functions.
type ComplexityMetricRow struct {
	Metric string  `json:"metric"`
	Total  int     `json:"total"`
	Avg    float64 `json:"avg"`
	Max    int     `json:"max"`
	Worst  string  `json:"worst,omitempty"`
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
	ProjectName            string                  `json:"project_name"`
	DiffBaseRef            string                  `json:"diff_base_ref,omitempty"`
	DiffFiles              int                     `json:"diff_files,omitempty"`
	DurationMillis         int64                   `json:"duration_ms"`
	Initialized            bool                    `json:"initialized"`
	FilesScanned           int                     `json:"files_scanned"`
	TotalLOC               int                     `json:"total_loc"`
	Languages              map[string]int          `json:"languages"`
	UnscannedCodeFiles     int                     `json:"unscanned_code_files,omitempty"`
	UnscannedCodeLOC       int                     `json:"unscanned_code_loc,omitempty"`
	UnscannedLanguages     map[string]int          `json:"unscanned_languages,omitempty"`
	CoveragePct            int                     `json:"coverage_pct"`
	CoverageState          string                  `json:"coverage_state,omitempty"`
	HangoverScore          int                     `json:"hangover_score"`
	Grade                  string                  `json:"grade"`
	MaxFileLOCThreshold    int                     `json:"max_file_loc_threshold,omitempty"`
	MaxFuncLOCThreshold    int                     `json:"max_func_loc_threshold,omitempty"`
	MaxComplexityThreshold int                     `json:"max_complexity_threshold,omitempty"`
	CloneGroups            int                     `json:"clone_groups"`
	MonolithFiles          int                     `json:"monolith_files"`
	OversizedFuncs         int                     `json:"oversized_funcs"`
	HighArityFuncs         int                     `json:"high_arity_funcs"`
	DeepNestingFuncs       int                     `json:"deep_nesting_funcs"`
	EmptyStubs             int                     `json:"empty_stubs"`
	SkippedTests           int                     `json:"skipped_tests"`
	UncheckedErrors        int                     `json:"unchecked_errors"`
	SecretPathLeaks        int                     `json:"secret_path_leaks"`
	MagicStringGroups      int                     `json:"magic_string_groups"`
	SecuritySinks          int                     `json:"security_sinks"`
	ReachableSinks         int                     `json:"reachable_sinks,omitempty"`
	LoopAmplifications      int                     `json:"loop_amplifications,omitempty"`
	StateEntropyTypes       int                     `json:"state_entropy_types,omitempty"`
	FlowCausalityIssues     int                     `json:"flow_causality_issues,omitempty"`
	ErrorConservationIssues int                     `json:"error_conservation_issues,omitempty"`
	InvertedGravityImports  int                     `json:"inverted_gravity_imports,omitempty"`
	TemporalBreakingChanges int                     `json:"temporal_breaking_changes,omitempty"`
	TemporalBaseRef         string                  `json:"temporal_base_ref,omitempty"`
	DarkMatterPairs         []XrayDarkMatterPair    `json:"dark_matter_pairs,omitempty"`
	TransitiveCallEffects   int                     `json:"transitive_call_effects,omitempty"`
	ResourceLifecycleLeaks  int                     `json:"resource_lifecycle_leaks,omitempty"`
	RetryIdempotencyIssues  int                     `json:"retry_idempotency_issues,omitempty"`
	WireConservationDrifts  int                     `json:"wire_conservation_drifts,omitempty"`
	ClosureRaceHazards      int                     `json:"closure_race_hazards,omitempty"`
	MockTheaterTests        int                     `json:"mock_theater_tests,omitempty"`
	UntypedBoundaryReads    int                     `json:"untyped_boundary_reads"`
	PhantomWireKeys        int                     `json:"phantom_wire_keys"`
	UntrackedWorkarounds   int                     `json:"untracked_workarounds"`
	InferredBoundaries     int                     `json:"inferred_boundaries"`
	SpineDepth             int                     `json:"spine_depth"`
	ReachableFiles         int                     `json:"reachable_files"`
	UnreachedFiles         int                     `json:"unreached_files"`
	Topology               *XrayTopologyGraph      `json:"topology,omitempty"`
	NeverCoverage          *XrayNeverCoverage      `json:"never_coverage,omitempty"`
	InstructionDrift       *XrayInstructionDrift   `json:"instruction_drift,omitempty"`
	DependencyLeverage     *XrayDependencyLeverage `json:"dependency_leverage,omitempty"`
	ComplexitySummary      []ComplexityMetricRow   `json:"complexity_summary,omitempty"`
	TrivialWrappers        int                     `json:"trivial_wrappers,omitempty"`
	WrapperBurstFiles      []string                `json:"wrapper_burst_files,omitempty"`
	Hotspots               []XrayHotspot           `json:"hotspots,omitempty"`
	AgentIngressIssues     []agentingress.AgentIngressFinding `json:"agent_ingress_issues,omitempty"`
	BaselineEnvelope       XrayBaselineEnvelope    `json:"baseline_envelope"`
	RampSteps              []string                `json:"ramp_steps,omitempty"`
	NextCommand            string                  `json:"next_command"`
}

// Active AgentIngressIssues apply a deterministic supply-chain penalty to HangoverScore so infected repositories cannot receive Grade A.
// ExecuteGoTestWithCoverage enforces a 240s Go toolchain coverage gate timeout (goToolchainTimeout) for cold full-tree cleanroom suites.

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

func ScanRepository(rootDir string, opts XrayScanOptions) (*XrayReport, error)
func ScanNeverCoverage(rootDir string) *XrayNeverCoverage
func ScanInstructionDrift(rootDir string, repoFiles []string, symbolSet map[string]map[string]bool) *XrayInstructionDrift
func ScanDependencyLeverage(rootDir string, repoFiles []string) *XrayDependencyLeverage
func EvaluateUnreachedFilesGate(rootDir string, baselineUnreached int) ([]string, error)
```

`ScanNeverCoverage` audits governance prose for prohibitive rules (`never`, `must not`, `do not`, `forbidden`) and matches each rule against active sensors. `ScanInstructionDrift` scans root and nested `CLAUDE.md`, `AGENTS.md`, `SKILL.md`, `.cursor/rules/*.mdc`, and `.claude/commands/*.md` files for dead paths, missing script targets, and dead `file#Symbol` anchors (`<= 6` `HangoverScore` points). `ScanDependencyLeverage` parses direct dependencies from `go.mod`, `package.json`, and `Cargo.toml` manifests and measures non-test source import fan-in without penalizing clean single-package adapters in `HangoverScore`. `ScanRepository` also counts untracked `HACK`, `WORKAROUND`, `FIXME`, and `XXX` comments lacking issue or ADR identifiers (`<= 4` `HangoverScore` points).

`ScanRepository` evaluates candidate source files across a `GOMAXPROCS` worker pool in sorted path order and skips vendored UI/locale bundles. It tallies unimplemented code extensions into `UnscannedCodeFiles`, `UnscannedCodeLOC`, `CoveragePct`, and `CoverageState`. When `CoveragePct < 50%`, it sets `Grade = "N/A"` and `HangoverScore = 0`. It discovers executable, route, manifest (`composer.json` PSR-4/files), classic browser script, suite, and library roots without letting `*.config.*` files hijack web roots. `ArchitectureBoundariesGate` and `EvaluateUnreachedFilesGate` enforce unified 1:1 reachability parity across `nomos verify` and `nomos xray`.

`FindCorpusMagicStringClusters` and `ScanTaxonomyJaccardClusters` attribute corpus literal and taxonomy clusters onto `XrayHotspot.Reasons` with literal previews and repeat counts. Every non-zero `MagicStringGroups` or `DarkMatterPairs` signal surfaces concrete file hotspots across terminal, Markdown, and JSON reports.

`DetectPolyglotCWESinks` also flags net-new `CWE-295` disabled TLS verification, `CWE-78` dynamic shell interpolation, and `CWE-522` direct host credential-store file reads. `ScanRatchetedCWELeaks` ratchets all five CWE classes against baseline snapshots so legacy brownfield files pass while rejecting net-new sinks. `ScanRepository` joins topology BFS `depthMap` and `parentMap` paths onto `XrayHotspot` (`EntrypointHops`, `EntrypointPath`) and aggregates production-reachable sinks in `XrayReport.ReachableSinks`. `hotspotRankWeight` and `FormatHotspotTriggerSummary` surface reachable security sinks above unreached helpers across CLI, Markdown, SARIF, `ui://nomos/xray`, and VS Code.

### 4.5 Diff Micro-Mutation, Design-Slop, & Wire-Drift Sensors
`prproof.EvaluateDiffMutations` (`nomos verify --mutate-diff`) applies AST operator inversions in shadow directories across Go, TypeScript/JS, and Python and fails closed when behavioral mutants survive. `EvaluateContainerPreToolHook` blocks reads targeting `/tests`, `/solution`, `/logs/verifier`, `/verifier`, `/grading`, `/eval`, `/harness`, `/oracle`, and `/proc/1/environ`.

`CheckPolyglotUncheckedErrors`, `CheckCoverageExclusionDirectives`, and `CheckManifestImportFallbacks` enforce polyglot exception hygiene and block coverage pragmas or manifest `ImportError` fallbacks. `DetectPolyglotDesignSlop` rejects dead or single-caller one-line wrappers, caps nesting at `5`, and enforces cognitive complexity (`10` Python/Ruby, `15` brace languages). `ScanCorpusBoundaryWireDrift` rejects untyped DTO domain maps (`untyped_boundary_read`) and consumer `snake_case` reads missing declared wire keys (`phantom_wire_key`).

### 4.6 Embedded Template Target-Language AST Gates (`#PolyglotASTEngine`)
`polyast.ResolveEmbeddedTemplateLanguage` and `polyast.StripGoTemplatePlaceholders` scan `.ts.tmpl`, `.tsx.tmpl`, `.js.tmpl`, `.mjs.tmpl`, `.py.tmpl`, and `.sh.tmpl` scaffold templates under target-language rules. Placeholder stripping preserves exact line counts so `MaxFileLOC`, `: any` escape checks, and unchecked-error scans enforce parity before scaffolding. Embedded `.tmpl` scaffolds also register as standalone topology entrypoints so host scans report zero false-positive dust.

### 4.7 Stylesheet Reachability & 1,200-LOC Ceiling
`polygate.FindUnimportedPolyglotModules` audits non-entrypoint `.css` files under `substrate/` and `src/` for dead stylesheets. It skips minified `*.min.css` bundles, static/build directories, and standard global entrypoints (`app.css`, `global.css`, `index.css`, `main.css`, `reset.css`, `tokens.css`, `variables.css`, `tailwind.css`, `theme.css`). Any remaining stylesheet whose basename has zero references across source, `@import`, template, or documentation files fails reachability. `polygate.EvaluatePackageFanOutViolations` enforces `polygate.MaxStylesheetFileLOC` (`1200`) across tracked `.css` files with brownfield baseline ratcheting and emits a partial-extraction diagnostic.

### 4.8 Horizontal-Packing Readability Sensor
`astdebt.ScanHorizontalPacking` rejects horizontal newline-golfing across non-test Go, TypeScript, JavaScript, Svelte, Python, brace-language, and CSS production files. It flags single-line multi-field type definitions, `>= 4`-parameter signatures exceeding `110` columns, and `>= 3`-key composite literals exceeding `90` columns. It also rejects multi-statement semicolon lines, control-flow one-line function bodies, and multi-property single-line CSS rules outside `@keyframes` stops. `sensorsummary.EvaluateNetNewHorizontalPackingFile` subtracts baseline findings so `CognitiveDebtGate` and `FastFileRadar` enforce strictly on net-new or modified lines.

---

## 5. Table-Driven Verification Vectors

| Vector ID | Source Language | Input Code Snippet | Expected AST Extraction | Metric Calculations | Gate Verdict | Failure Invariant |
| :---: | :--- | :--- | :--- | :--- | :--- | :--- |
| `TC-TS-01` | `go` | `// Exec runs task\nfunc Exec() error { if err := step(); err != nil { return err }; return nil }` | `func: Exec`, `doc: true`, `branches: 1` | $M = 2$, $\text{LOC} = 2$, $\text{doc} = 100\%$ | `PASS` | Clean Go function with valid docstring |
| `TC-TS-02` | `go` | `func Incomplete() {` | Unbalanced delimiter error | N/A | `FAIL` | Law 7: Unbalanced delimiter triggers fail-closed abort |
| `TC-TS-03` | `typescript` | `export const handle = (req: Req) => { if (a && b || c) { return d; } };` | `func: handle`, `doc: false`, `branches: 3` | $M = 4$, $\text{LOC} = 1$, $\text{doc} = 0\%$ | `PASS` | TS arrow function with boolean short-circuit branches |
| `TC-TS-04` | `python` | `def dispatch(event):\n    if event:\n        for item in event: pass` | `func: dispatch`, `doc: false`, `branches: 2` | $M = 3$, $\text{LOC} = 3$, $\text{doc} = 0\%$ | `PASS` | Python function with if and for branches |
| `TC-TS-05` | `go` | `func Complex() { /* 16 nested if statements */ }` | `func: Complex`, `branches: 16` | $M = 17 > 15$ | `FAIL` | `Cell 1.1 (complexity)`: Cyclomatic complexity threshold exceeded |
| `TC-TS-06` | `typescript` | `/** Valid JSDoc */\nfunction calc(): void {}` | `func: calc`, `doc: true`, `branches: 0` | $M = 1$, $\text{doc} = 100\%$ | `PASS` | TS JSDoc comment adjacency recognized |
| `TC-TS-07` | `go` | `func Shim() {}` | `empty_block detected` | $\text{LOC} = 1$ | `FAIL` | `Cell 2.1 (anti_shim)`: Anti-Shim AST invariant violation |
| `TC-TS-08` | `markdown` | `# Section\n## Sub\nParagraph` | `heading levels: [1, 2]` | Structural outline verified | `PASS` | Intent plane markdown structural AST parsing |
| `TC-TS-09` | `svelte` | `<script lang="ts">\n  let count = 0;\n  function increment() {\n    if (count < 10) count++;\n  }\n</script>\n\n<button on:click={increment}>{count}</button>` | `<script>` block extracted, `func: increment`, `branches: 1` | $M = 2$, $\text{LOC} = 3$, line offset mapped | `PASS` | Svelte embedded script AST extraction |
| `TC-TS-10` | `go` | Production byte slice literal `[]byte{0x00, 0x61, 0x73, 0x6d}` vs pure-Go `PolyglotASTEngine` | Ceremonial WASM magic-byte literal flagged | `CGO_ENABLED=0`, zero WASM runtime | `FAIL` | `Cell 2.1 (anti_shim)` rejects inline binary magic-byte shims |
| `TC-POLY-001` | `rust` | `/// Documented fn\npub fn compute(x: i32) -> i32 { if x > 0 { x } else { 0 } }` | `func: compute`, `doc: true`, `branches: 1` | $M = 2$, $\text{doc} = 100\%$ | `PASS` | Rust pure-Go branch and docstring extraction |
| `TC-POLY-002` | `cpp` | `int evaluate(int a) { if (a > 1 && a < 10) return a; return 0; }` | `func: evaluate`, `branches: 2` | $M = 3$, $\text{LOC} = 1$ | `PASS` | C/C++ pure-Go AST branch extraction |
| `TC-POLY-003` | `java` | `/** JavaDoc */\npublic int run(int v) { for (int i=0; i<v; i++) {} return v; }` | `func: run`, `doc: true`, `branches: 1` | $M = 2$, $\text{doc} = 100\%$ | `PASS` | JVM (`java`/`kotlin`) AST metric extraction |
| `TC-POLY-004` | `csharp` | `public int Check(int x) { if (x == 0) return 1; return x; }` | `func: Check`, `branches: 1` | $M = 2$, $\text{LOC} = 1$ | `PASS` | C# pure-Go AST metric extraction |
| `TC-POLY-005` | `java` / `csharp` | Parameterized `.java` and `.cs` methods returning constant literals or unbalanced braces | `EmptyBlocks: 1` and unbalanced delimiter error | $M = 1$, `EmptyBlock = true` | `FAIL` | Pure-Go Java/C# delimiter & constant-return anti-shim rejection (`CGO_ENABLED=0`) |
| `TC-POLY-006` | `java` / `csharp` | Brownfield `.java` and `.cs` fixture with `public` exports, high-complexity hotspot, and stubs | `ExtractExportedSymbols` + `xray.ScanRepository` | Hotspots, stubs, and `public` symbols extracted | `PASS` | Java/C# symbol export & zero-init `xray` hotspot scanning |
| `TC-TS-11` | `polyglot` | Function exceeds `V(G)`, `LOC`, `MaxFuncParams`, or brownfield `dCDS` | Span `file:start-end` + delta | Exact excess computed | `FAIL` | 1-turn extraction recipe emitted |
| `TC-TS-12` | `polyglot` | Directory exceeds `MaxPackageFiles` (`40` non-test files) | Directory fan-out counted | Strict or net-new growth | `FAIL` | Sub-package cohesion recipe emitted |
| `TC-TS-13` | `polyglot` | Legacy file moved via `git mv` during sub-package split | Rename map `git diff -M50%` resolved | Baseline metrics preserved | `PASS` | Rename-aware baseline lookup preserves bounds |
| `TC-TS-14` | `polyglot` | Dynamic `baseDir` subpath read vs constant literal subpath | Untrusted vs constant join classified | Language recipe selected | `PASS` | Dynamic traversal fails; constant subpath passes |
| `TC-TS-15` | `go` | `ratchet_mode: upstream` inline edit on >400-LOC baseline file vs collateral function move | Per-function bounds and function removal checked | Inline passes; collateral move fails | `FAIL` | Upstream surgical ratchet blocks collateral moves |
| `TC-TS-16` | `go` | `ratchet_mode: upstream` net-new file carrying third-party `Copyright` `<email>` | Header `<email>` compared against Git author email | Mismatched owner email detected | `FAIL` | Foreign copyright attribution rejected |
| `TC-TS-17` | `go` | `switch x { default: a(); case 1: b() }` | Non-terminal `default:` clause detected in Go AST | Clause index `< len-1` | `FAIL` | Mid-switch `default:` rejected |
| `TC-TS-18` | `polyglot` | `corpus_command` exits non-zero on reference corpus regression | `GoToolchainGate` executes corpus probe | Exit code `!= 0` | `FAIL` | Reference corpus regression fails closed |
| `TC-TS-19` | `polyglot` | Multi-type `except (OSError, KeyError, TypeError)` or broad `except Exception: return {}` | Exception tuple and fallback return classified | Logic-bug mask or silent fallback | `FAIL` | Exception gaming rejected across Python and TS |
| `TC-TS-20` | `polyglot` | Comment `# pragma: no cover` vs string literal, plus `pyproject.toml` `ImportError` shim | Lexical comments and manifest deps resolved | Comment pragma and manifest shim flagged | `FAIL` | Coverage pragmas and manifest `ImportError` shims fail closed |
| `TC-TS-21` | `python` | Dead shim, 1-caller middleman, `isinstance` guard sprawl, depth `6`, `CC > 10` | Call counts, guard counts, and nesting measured | Wrapper slop, `CC > 10`, and depth `> 5` flagged | `FAIL` | Design-slop fragmentation and guard sprawl rejected |
| `TC-TS-22` | `python` | Cognitive > 10, `(val, err)` tuple return, empty Exceptions, bool if-return | Nesting-weighted score, tuple returns, empty classes | Cog > 10 and idiom breaches flagged | `FAIL` | Universal cognitive and Python anti-slop invariants enforced |
| `TC-TS-23` | `polyglot` | Two-tier wrappers, sibling 5-line clones, helper guards, Go tuples outside Go, idioms | Wrapper counts, sibling hashes, idiom AST scans | Excess wrappers, clones, idioms blocked | `FAIL` | Polyglot wrapper caps, sibling clones, and idioms enforced |
| `TC-TS-24` | `polyglot` | Four-plus `isinstance`/`typeof` return guards, quoted DDL, and `.venv` symlinks | Return guards, SQL quoting, intermediate paths | Sprawl flagged; quoted DDL and `.venv` pass | `FAIL` | Return-guard sprawl rejected while quoted DDL passes |
| `TC-TS-25` | `go` | Three production files duplicating 5-element skip-dir sets ($|A \cap B| \ge 4$, $J \ge 0.50$) vs 1 SSoT in `core/workspace` | `ScanTaxonomyJaccardClusters` extracts composite, `case`, and `\|\|` literal sets | `1` cluster across `>= 3` files flagged; polymorphic `switch` arms pass | `FAIL` | `Cell 5.1 (magic_string_duplication)` blocks cross-file taxonomy drift |
| `TC-TS-26` | `go` | Non-`core` shell quote loop vs `capbac.ParseShellCommandSegments` | `ScanCorePrimitiveShadowing` inspects AST loops and char literals | Shell loop flagged; comment scanners pass | `FAIL` | `Cell 1.1 (cognitive_debt)` blocks `core/` primitive shadowing |
| `TC-TS-27` | `go` | Cloned `// Package ...` docstrings across sibling dirs and 0-edge `cmd_init_*` spillover | `ScanPackageCohesionViolations` builds intra-package AST edges and docstring sets | Duplicate docstrings and 0-edge spillover flagged; cohesive files pass | `FAIL` | `Cell 1.1 (max_file_loc)` blocks orphan spillover and docstring clones |
| `TC-TS-28` | `polyglot` | Strict `verify_scope: diff` repo with Go debt edits `ui/hero.svelte` vs debt file | `vscope.ResolveDiffScope` scopes corpus sensors to modified files | Unrelated `ui/hero.svelte` edit passes `58/58`; debt edit fails | `PASS` | `TestAllPipelineGatesHonorVerifyScopeDiff` blocks fall-open corpus scans |
| `TC-TS-29` | `go` | Two `>= 24`-LOC functions sharing `>= 0.78` 3-statement AST shingle Jaccard | `DetectNearCloneShingles` compares normalized AST statement trigrams | Near-clone template pair flagged; distinct functions pass | `FAIL` | `Cell 1.1 (cognitive_debt)` blocks Type-3 copy-paste templates |
| `TC-TS-30` | `go` | Package exceeding `max_package_loc` or adding `*_helpers.go` / `common.go` dump shard | `MaxFileLOCGate` and `ScanPackageCohesionViolations` audit mass and filenames | Excess package LOC and dump-shard filenames rejected | `FAIL` | `Cell 1.1 (max_file_loc)` blocks horizontal file sharding |
| `TC-TS-31` | `go` | Multi-line (`>= 20` lines) raw script string with semicolon line-golfing | `ScanInlineScriptGolf` inspects multi-line script constants | Semicolon-packed or duplicated inline script blocks rejected | `FAIL` | `Cell 2.1 (anti_shim)` blocks inline-eval string minification |
| `TC-TS-32` | `typescript` | `.ts.tmpl` scaffold exceeds `MaxFileLOC` (`400`) or introduces `: any` vs clean template | `StripGoTemplatePlaceholders` feeds `PolyglotASTEngine` and suppression gates | Line-preserved target AST audited before scaffolding | `FAIL` | Oversized or `any`-escaped templates fail closed |
| `TC-XRAY-01` | `polyglot` | Uninitialized Go, Python, and TS fixture with clones and stubs | `xray.ScanRepository` aggregates polyglot metrics | Non-zero `HangoverScore` and `BaselineEnvelope` | `PASS` | Read-only scan writes zero files or SQLite rows |
| `TC-XRAY-02` | `polyglot` | `XrayReport` serialized via JSON and Markdown formatters | Relative hotspot paths emitted | Zero host home-directory literals | `PASS` | Law 5 path scrubbing holds across `XrayReport` |
| `TC-XRAY-03` | `polyglot` | Exported `*Result` DTO using `Record<string, unknown>` plus `r.top_hotspots` read | `ScanCorpusBoundaryWireDrift` flags drift | `UntypedBoundaryReads == 1`, `PhantomWireKeys == 1` | `FAIL` | Law 4 rejects untyped DTO escapes and phantom wire keys |
| `TC-XRAY-04` | `polyglot` | Multi-file fixture with entrypoint spine, library exports, and orphaned helper | `ScanRepository` computes `Topology` | `UnreachedFiles == 1`; libraries report `0` | `FAIL` | Law 6 & Law 7 reject net-new unreached files |
| `TC-XRAY-05` | `polyglot` | Repository with `AGENTS.md` prohibitive rules alongside active vs absent sensors | `ScanNeverCoverage` classifies backed rules vs wishes | `BackedNevers` and `WishNevers` computed | `PASS` | Unbacked Never rules flagged as wishes |
| `TC-XRAY-06` | `polyglot` | Repository with `CLAUDE.md` and `SKILL.md` citing missing paths, scripts, and symbols | `ScanInstructionDrift` classifies drift items | Bounded `<= 6` `HangoverScore` penalty | `FAIL` | Stale agent instructions fail closed above baseline |
| `TC-XRAY-07` | `polyglot` | Source with untracked `HACK`/`WORKAROUND` comments plus diff stripping `WORKAROUND` only | `ScanRepository` counts `UntrackedWorkarounds` | Comment-only `WORKAROUND` deletion rejected | `FAIL` | Untracked workarounds and Chesterton's-fence stripping fail closed |
| `TC-XRAY-08` | `polyglot` | Repository with `go.mod` / `package.json` direct dependencies across unused, 1-package, and multi-package callers | `ScanDependencyLeverage` computes `XrayDependencyLeverage` | `ZeroImportDeps`, `SingleSiteDeps`, and `HangoverScore == 0` on clean adapters | `PASS` | Dependency fan-in telemetry emitted without penalizing 1-package adapters |
| `TC-XRAY-09` | `polyglot` | Sequential `if` chains and unexported forwarding wrappers across 12 languages | `nomos xray --functions` computes `NPath`, `Cognitive`, `Exits`, `TrivialWrapper` | Compact `<4 KB` table + JSON; opt-in thresholds enforce `exit 1` | `PASS` | Agent-first mid-turn function table and anti-hill-climbing parity |
| `TC-MUT-02` | `go` | Modified Go function tested with boundary assertions | `prproof.EvaluateDiffMutations` flips AST operators | `KillScorePct == 100` | `PASS` | Boundary tests kill every diff AST mutant |
| `TC-TS-33` | `polyglot` | Net-new `CWE-295` disabled TLS, `CWE-78` shell interpolation, `CWE-522` cred read | Classifies AST and comment-stripped CWE sinks | Rejects net-new sinks; safe argv passes | `FAIL` | `SecurityGate` and `FastFileRadar` block agent shortcut sinks |
| `TC-XRAY-10` | `polyglot` | Entrypoint-reachable CWE sink vs unreached orphan sink in `ScanRepository` | Populates `EntrypointHops`, `EntrypointPath`, and `ReachableSinks` | Reachable sink ranks above unreached sink | `PASS` | `nomos xray` and `nomos_xray` MCP rank reachable sinks |
| `TC-POLY-007` | `php` / `javascript` | PHP PSR-4, legacy JS methods, vendored jQuery UI, and Elixir repo | PHP AST/topology, nested JS spans, vendored skip, coverage guard | PHP scanned 1:1; Elixir `CoveragePct < 50` emits `Grade = "N/A"` | `PASS` | 12-language `verify` <-> `xray` parity and coverage guard |
| `TC-PHYS-01` | `polyglot` | Loop calling 2-hop SQL/HTTP/regex helper or nested linear lookup | Transitive call-graph BFS and nested scan detection | Direct, multi-hop, and $O(N^2)$ loop sinks flagged | `FAIL` | `Cell 1.1 (loop_amplification)` blocks transitive loop sinks |
| `TC-PHYS-02` | `polyglot` | Lifecycle boolean cluster or nullable result/error soup named `*Options` | Structural phase-pole and nullable-outcome analysis | Suffix-spoofed soup fails; pure declarative config passes | `FAIL` | `Cell 4.1 (state_entropy)` blocks illegal state explosion |
| `TC-PHYS-03` | `polyglot` | Unbounded HTTP body read, mutex cycle, or unguarded async panic | Stream caps, mutex graph, and spawn recovery scan | Bounded deadlines pass; mutex cycles and panics fail | `FAIL` | `Cell 7.2 (flow_causality)` blocks flow and mutex hazards |
| `TC-PHYS-04` | `polyglot` | Error-to-bool collapse, dropped cause, or `bulkhead: true` leaf exit | Causal error tracking and auxiliary bulkhead scan | Wrapped errors pass; dropped causes and exits fail | `FAIL` | `Cell 7.2 (error_conservation)` enforces error and bulkhead invariants |
| `TC-PHYS-05` | `polyglot` | Stable bedrock package imports volatile leaf; hidden Git co-change | Instability $\Delta I$ graph and Dark Matter mining | Inverted gravity fails; Dark Matter pairs surface | `FAIL` | `Cell 1.1 (stability_gradient)` enforces directional stability gravity |
| `TC-PHYS-06` | `polyglot` | Wire tag, schema key, CLI flag, or SQLite column removed | Git baseline diff against local tag or `main` | Unapproved drops fail; `INT-*` or version bump passes | `FAIL` | `Cell 4.2 (temporal_compat)` enforces backward wire compatibility |
| `TC-PHYS-07` | `go` | High-`FanIn` bedrock file mutated across 15 unverified worktree steps | Hook trace tracks bedrock unverified edit steps | Emits bedrock pacing advisory at 15 steps | `PASS` | Single-seat CapBAC bedrock pacing keeps 1:1 steps |
| `TC-TS-34` | `css` | Unreferenced `orphan-widget.css` or `> 1200`-LOC `giant.css` vs `@import` partial and `app.css` | `FindUnimportedPolyglotModules` and `EvaluatePackageFanOutViolations` scan tracked `.css` files | Orphan basename and `LOC > MaxStylesheetFileLOC` (`1200`) flagged; `@import` partial passes | `FAIL` | `Cell 1.1 (max_file_loc)` and `Cell 6.3 (canonical_singularity)` enforce stylesheet ceiling and reachability |
| `TC-TS-35` | `polyglot` | Packed struct, 4-param sig, 3-key literal, `a(); b()`, or 2-prop CSS | `ScanHorizontalPacking` and baseline diff filter scan non-test lines | Net-new packed lines fail; getters and `@keyframes` pass | `FAIL` | `Cell 1.1 (cognitive_debt)` blocks horizontal newline-golfing |
| `TC-TS-36` | `go` | Unformatted Go, squished `}\nfunc`, 3 wrappers, or boilerplate docstrings | `ScanHorizontalPacking`, `DetectPolyglotDesignSlop`, and `DocstringDensityGate` scan Go AST | Violations fail; formatted Go and receiver interface methods pass | `FAIL` | `Cell 1.1` and `Cell 2.1` block LOC and docstring gaming |
| `TC-XRAY-11` | `go` | Package repeating literal `>10` times with clean functions | `ScanRepository` attributes cluster to top file `XrayHotspot.Reasons` | `MagicStringGroups == 1` and `Hotspots` names literal | `PASS` | X-Ray surfaces concrete hotspots on non-zero cluster debt |
| `TC-PRESET-01` | `polyglot` | OpenAPI spec vs TS, Go, Python routes and schema fields | `EvaluatePolyglotBoundaryPresets` parses OpenAPI and consumer AST | Undeclared routes, methods, and phantom fields fail | `FAIL` | `Cell 4.2 (contract_parity)` enforces OpenAPI consumer parity |
| `TC-PRESET-02` | `polyglot` | SQL DDL tables vs Go, Python, TS models and queries | `EvaluatePolyglotBoundaryPresets` extracts DDL columns and references | Phantom columns absent from SQL DDL fail | `FAIL` | `Cell 4.2 (contract_parity)` enforces SQL column parity |
| `TC-PRESET-03` | `polyglot` | Protobuf messages and RPCs vs TS, Go, Python consumers | `EvaluatePolyglotBoundaryPresets` parses `.proto` messages and services | Undeclared RPCs and phantom message fields fail | `FAIL` | `Cell 4.2 (contract_parity)` enforces Protobuf consumer parity |
| `TC-PRESET-04` | `polyglot` | Go and Python backend DTO structs vs polyglot consumers | `EvaluatePolyglotBoundaryPresets` compares backend tags against consumers | Phantom wire fields or missing required keys fail | `FAIL` | `Cell 4.2 (contract_parity)` enforces backend DTO parity |

---

## 6. Cross-Plane Traceability & DoD Verification

| Intent AST Contract | Compiled Go SSoT Path | Enforcing 7x3 Matrix Cell |
| :--- | :--- | :--- |
| Metric types & CDS formula (`FunctionMetric`, `CalculateCDS`) | `substrate/src/nomos/modules/verify/polyast/types.go` | `Cell 1.1 (complexity / max_file_loc / cognitive_debt)` |
| Pure-Go polyglot AST engine (`PolyglotASTEngine`, `EvaluateJavaAST`, `EvaluateCSharpAST`) | `substrate/src/nomos/modules/verify/polyast/engine.go`, `polyglot_scanner.go` | `Cell 2.1 (anti_shim / docstrings)`, `Cell 4.2 (contract_parity)` |
| Polyglot design-slop, Go `wrapper_burst`, coverage, & ceremonial magic-byte anti-shim sensors | `substrate/src/nomos/modules/verify/astdebt/gates_design_slop.go`, `gates_coverage_antishim.go` | `Cell 1.1 (complexity)`, `Cell 2.1 (anti_shim)`, `Cell 7.2 (unchecked_errors)` |
| Zero-init brownfield X-Ray & dependency leverage (`XrayReport`, `ScanDependencyLeverage`) | `substrate/src/nomos/modules/verify/xray/types.go`, `dep_leverage.go` | `Cell 1.1 (cognitive_debt)`, `Cell 4.2 (contract_parity)` |
| Composite-Set Jaccard taxonomy sensor & corpus snapshot (`ScanTaxonomyJaccardClusters`, `MemoizedCorpusSourceMap`) | `substrate/src/nomos/modules/verify/sensorsummary/taxonomy_jaccard.go`, `vscope/corpus_snapshot.go`, `core/workspace/taxonomy.go` | `Cell 5.1 (magic_string_duplication)`, `Cell 4.1 (ssot)` |
| Core primitive shadowing sensor & unified POSIX shell AST (`ScanCorePrimitiveShadowing`, `ParseShellCommandSegments`) | `substrate/src/nomos/modules/verify/sensorsummary/primitive_shadowing.go`, `core/capbac/shell_ast.go` | `Cell 1.1 (cognitive_debt)`, `Cell 4.1 (ssot)` |
| Intra-package cohesion, temporal shard guard, & diff-scope singularity (`ScanPackageCohesionViolations`, `ResolveDiffScope`) | `substrate/src/nomos/modules/verify/sensorsummary/package_cohesion.go`, `vscope/gates_tdd_exclude.go` | `Cell 1.1 (max_file_loc)`, `Cell 6.3 (canonical_singularity)` |
| Polyglot toolchain drivers & unified baseline ratchet (`PolyglotToolchainSpec`, `EvaluateRatchetedCDSViolations`) | `substrate/src/nomos/modules/verify/polygate/toolchain_runner.go`, `brownfield_ratchet.go` | `Cell 2.2 (go_toolchain / coverage)`, `Cell 7.1 (brownfield_ratchet)` |
| Diff AST micro-mutation & PR proof (`EvaluateDiffMutations`, `PRProofReceipt`) | `substrate/src/nomos/modules/verify/prproof/mutator.go`, `receipt.go` | `Cell 2.2 (go_toolchain)`, `Cell 2.3 (gate_integrity_proof)` |
| 12-language loop amplification & state-entropy probes (`LoopAmplificationFinding`, `StateEntropyFinding`) | `substrate/src/nomos/modules/verify/polyast/loop_amplification.go`, `state_entropy.go`, `dynphys/gates_amplification_entropy.go` | `Cell 1.1 (loop_amplification)`, `Cell 4.1 (state_entropy)` |
| 12-language flow causality & error-conservation bulkhead probes (`FlowCausalityFinding`, `ErrorConservationFinding`) | `substrate/src/nomos/modules/verify/physast/flow_causality.go`, `error_conservation.go`, `dynphys/gates_causality_conservation.go` | `Cell 7.2 (flow_causality / error_conservation)` |
| Stability gradient, Dark Matter, & temporal compatibility (`StabilityGradientFinding`, `DarkMatterPair`, `TemporalCompatFinding`) | `substrate/src/nomos/modules/verify/physast/stability_gradient.go`, `dark_matter.go`, `temporal_compat.go`, `dynphys/gates_stability_temporal.go` | `Cell 1.1 (stability_gradient)`, `Cell 4.2 (temporal_compat)` |
| Stylesheet reachability & 1,200-LOC ceiling (`FindUnimportedPolyglotModules`, `EvaluatePackageFanOutViolations`) | `substrate/src/nomos/modules/verify/polygate/gates_polyglot_arch.go`, `brownfield_ratchet_clones_slop.go` | `Cell 1.1 (max_file_loc)`, `Cell 6.3 (canonical_singularity)` |
| Horizontal-packing, `gofmt_drift`, & `squished_top_level_decl` readability sensor (`ScanHorizontalPacking`, `EvaluateNetNewHorizontalPackingFile`) | `substrate/src/nomos/modules/verify/astdebt/horizontal_packing.go`, `sensorsummary/fast_radar_cwe_clones.go` | `Cell 1.1 (cognitive_debt)` |
| Turnkey polyglot boundary parity presets (`PolyglotPresetRule`, `EvaluatePolyglotBoundaryPresets`) | `substrate/src/nomos/modules/verify/polygate/presets/evaluator.go`, `core/config/config.go` | `Cell 4.2 (contract_parity)` |

Run `nomos verify` to execute all registered DoD quality gates and confirm exit code `0`.
