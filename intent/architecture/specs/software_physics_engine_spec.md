---
authors:
  - Mark Gantlett
  - Nomos Open-Core Substrate
classification: public
date: "2026-10-13"
plane: intent
ssot_repository: nomos
status: active
title: "Nomos Software Physics Engine - Kinematics, Continuous Collision Detection & Phase Ballistics Specification"
type: spec
---

# Nomos Software Physics Engine: Kinematics, Continuous Collision Detection & Phase Ballistics Specification

---

## 1. Executive Summary & Problem Statement

### 1.1 The Category Error: Code Is Machinery, Not Paint
*The Physics of Software: Why Code is Not Paint* grounds software engineering in computational physics rather than subjective canvas curation.

When autonomous coding agents operate under generative friction approaching zero, the cognitive cost of unverified code approaches infinity:

$$\lim_{\text{Friction}(\text{Generation}) \to 0} \text{CognitiveDebt}(\text{Verification}) = \infty$$

Without continuous physical constraints, agents drift into un-indexed loops, semantic signature collisions, and state-space combinatorial explosions. Post-hoc merge verification arrives too late - detecting catastrophic defects only after dissipating massive cognitive energy.

### 1.2 Separation of Substrate Physics from Ergonomic Telemetry
To maintain uncompromising realism and avoid metaphor degradation:
1. **The Software Physics Engine (Open-Core Substrate):** Pure Go telemetry structs calculate AST graph metrics, Shannon entropy, call-graph reachability, and capability leases.
2. **The Air Traffic Control Interface (HMI Projection):** `nomos physics` visualizes AST mass, worktree hulls, and collision threat levels for human architects. The visualization never replaces the math; it renders telemetry at human-perceptual speed.

---

## 2. Axiomatic Invariants & Governing Laws

| Law # | Law Name | Physical Counterpart | Substrate Mechanical Invariant |
| :---: | :--- | :--- | :--- |
| **1** | **The Dual-Core Inversion Law** | Aerodynamic Airframe vs. Pilot | Substrate Go core enforces flight laws over bounded Tier 1 agents. |
| **2** | **The Non-Verbal Proof Law** | Conservation of Mass & Momentum | AST and git invariants calculate mass, entropy, and collision vectors directly. |
| **3** | **The Hermetic Worktree Law** | Isolated Flight Corridors | Mutations occur strictly inside transient isolated worktrees; trunk `main` remains immutable. |
| **4** | **The Single Source of Truth Law** | Unified Spacetime Metric | All physics telemetry binds strictly to compiled Go structs in `substrate/cli/physics.go`. |
| **5** | **The Zero-Hardcoded-Path Law** | Relativistic Reference Frames | Symbol coordinates and paths resolve dynamically relative to transient worktree roots. |
| **6** | **The Canonical Singularity Law** | Conservation of Energy | One canonical tensor governs mass, drag, and collision without shadow state. |
| **7** | **The Fail-Closed Pre-Flight Law** | Atmospheric Re-entry Envelope | DoD gate defects trigger immediate wave-offs (`git checkout -- <file>`). |

---

## 3. Mathematical Formulations

```mermaid
flowchart TD
    Tensor["SOFTWARE PHYSICS TENSOR"] --> Mass["1. FILE MASS & INERTIA<br/>(McCabe / AST)"]
    Tensor --> Drag["2. VISCOSITY & DRAG<br/>(Shannon Information Entropy)"]
    Tensor --> CCD["3. CONTINUOUS COLLISION<br/>(CCD Worktree Graphs)"]
    Tensor --> Reentry["4. 2PC RE-ENTRY ENVELOPE<br/>(21-Cell DoD Gates)"]
```

### 3.1 Kinematics, File Mass & Inertia
Source files and packages acquire **Inertia** from AST cardinality, decision branching, and topological coupling rather than disk bytes.

#### Mass Metric:
For any source file $f \in \mathcal{F}$, the engine defines physical mass $M(f)$ as:

$$M(f) = \alpha \cdot \text{LOC}(f) + \beta \cdot v(G)_f + \gamma \cdot |\text{AST}_f| + \delta \cdot \left( \text{FanIn}(f) + \text{FanOut}(f) \right)$$

Where:
- $\text{LOC}(f) \in \mathbb{N}_0$: Physical non-blank lines of code.
- $v(G)_f \in \mathbb{N}_1$: Total McCabe Cyclomatic Complexity of all functions in $f$.
- $|\text{AST}_f| \in \mathbb{N}_0$: Total node cardinality in the language abstract syntax tree.
- $\text{FanIn}(f), \text{FanOut}(f) \in \mathbb{N}_0$: Number of external callers and external module dependencies.
- Standard default weighting coefficients: $\alpha = 0.1, \beta = 2.0, \gamma = 0.05, \delta = 1.5$.

#### Mutation Momentum & Kinetic Energy:
Let $v_{\text{edit}} = \frac{\Delta \text{AST}}{\Delta t}$ represent the editing velocity (AST mutations per second).
- **Momentum:** $p(f) = M(f) \cdot v_{\text{edit}}$
- **Kinetic Energy:** $E_k(f) = \frac{1}{2} M(f) \cdot v_{\text{edit}}^2$

High-mass files moving at high velocity carry high cognitive inertia; mutating them without braking controls risks structural defects.

### 3.2 Cognitive Drag, Viscosity & Shannon Information Entropy
When source code exhibits high disorder, scattered naming, or structural redundancy, it creates cognitive drag that degrades comprehension and attention allocation.

#### Shannon Token Entropy $H(X)$:
For a set of lexical tokens $T = \{t_1, t_2, \dots, t_n\}$ in file $f$:

$$H(f) = -\sum_{i=1}^n P(t_i) \log_2 P(t_i)$$

Where $P(t_i) = \frac{\text{count}(t_i)}{\sum_j \text{count}(t_j)}$ denotes the empirical probability of token $t_i$.

#### Structural Viscosity $\mu(f)$:
Code viscosity combines information entropy with sliding-window structural duplication:

$$\mu(f) = \frac{H(f)}{H_{\text{max}}} \cdot \left( 1 + \text{DuplicationRatio}(f) \right)$$

Rolling Rabin-Karp hashes over sliding token windows of size $w = 10$ compute $\text{DuplicationRatio}(f) \in [0.0, 1.0]$.

#### Aerodynamic Drag Force $F_{\text{drag}}$:
The drag force opposing clean cognitive traversal through the codebase equals:

$$F_{\text{drag}}(f) = \frac{1}{2} \cdot C_d \cdot \mu(f) \cdot v_{\text{edit}}^2$$

Files with $F_{\text{drag}} > \tau_{\text{drag}}$ trigger immediate refactoring advisories prior to task release.

### 3.3 Continuous Collision Detection (CCD) in Multi-Agent Topologies
Standard version control (Git) relies on **discrete, post-hoc line collision detection** at merge time. If two agents modify distinct files, Git reports zero conflicts even when Agent A alters a public API required by Agent B.

In game physics, **Continuous Collision Detection (CCD)** eliminates the tunneling problem by sweeping bounding volumes through time. In software physics, Nomos executes Continuous Collision Detection across concurrent agent worktrees.

#### The Worktree Mutation Hull:
For any active transient worktree $W_k$ executing task $T_k$, the engine maintains an active **Mutation Hull** $\mathcal{H}(W_k)$:

$$\mathcal{H}(W_k) = \left\langle \text{ExportsMutated}(W_k), \text{ImportsReferenced}(W_k), \text{FilesTouched}(W_k) \right\rangle$$

#### The Real-Time Collision Tensor $C(W_i, W_j)$:
Between any two concurrent worktrees $W_i$ and $W_j$:

$$C(W_i, W_j) = \left( \text{ExportsMutated}(W_i) \cap \text{ImportsReferenced}(W_j) \right) \cup \left( \text{ExportsMutated}(W_j) \cap \text{ImportsReferenced}(W_i) \right)$$

#### Collision Threat Levels:
```mermaid
flowchart TD
    Sweep["CCD Worktree Pair Sweep (W_i, W_j)"] -->|"C(W_i, W_j) = empty and FilesTouched disjoint"| Green["GREEN (Clear)<br/>Unconstrained parallel flight"]
    Sweep -->|"C(W_i, W_j) = empty and FilesTouched overlap"| Yellow["YELLOW (Advisory)<br/>Proximity warning to both agents"]
    Sweep -->|"C(W_i, W_j) non-empty (API export/import clash)"| Red["RED (Collision Imminent)<br/>Immediate TCAS alert & lock resolution"]
```

When CCD detects a RED collision during active editing, the substrate alerts the orchestrator before either agent commits.

#### Remote Peer Claim Hulls & Ambient Fleet Radar:
For any active peer task $T_k$ published under `refs/nomos/claims/*`, the physics engine constructs a remote peer hull $\mathcal{H}_{\text{peer}}(T_k)$:

$$\mathcal{H}_{\text{peer}}(T_k) = \left\langle \text{ScopeSymbols}(T_k), \text{ScopePaths}(T_k) \right\rangle$$

1. **Scope Enrichment:** `scope_paths` and `scope_symbols` initialize from the task card and enrich from touched AST on `nomos verify` and `nomos task commit`.
2. **Bounded Latency Reads:** `post-edit-ast-radar` reads the local `refs/nomos/claims/*` cache in 0ms without network I/O.
3. **Session Handshake & Physics Sweep:** `nomos handshake` and `nomos physics` perform a bounded remote ref fetch (`<= 1.5s`) with local-cache fallback.
4. **Ambient Threat Classification:** Peer path overlaps classify as `YELLOW` and exported symbol overlaps classify as `RED` in `nomos physics`, triggering `[Nomos Fleet Claim Advisory]` in `post-edit-ast-radar`.
5. **Opt-In Pre-Tool Lockout:** Setting `coordination.collision_policy: block` in `nomos.yaml` enables strict fail-closed `pre-tool` lockouts on active peer file-write overlaps.
6. **Peer Hull Representation:** Active remote claims project into `WorktreeHull` entries with phase `PEER_CLAIM` and match both exact files and directory prefixes.

### 3.4 The 60Hz Telemetry Loop & Nyquist-Shannon Sampling
Under the Nyquist-Shannon sampling theorem, feedback loops must sample above twice the maximum disturbance frequency to prevent aliasing:

$$f_{\text{feedback}} > 2 \cdot f_{\text{mutation}}$$

When an agent streams AST mutations at 2Hz, the substrate evaluates AST, type, and boundary invariants at sub-second intervals. Sampling at $f \ge 4\text{Hz}$ (targeting 60Hz telemetry frames) maintains deterministic feedback within the **Controllable Basin of Attraction**.

### 3.5 Two-Phase Commit (2PC) Atmospheric Re-entry
Trunk branch `main` represents the pristine surface of production reality. The engine models transient worktree merges as an **atmospheric re-entry maneuver**:

1. **Pre-Flight Entry Vector:** Phase transitions from `EDIT` to `REVIEW`. CapBAC leases freeze further file mutations.
2. **The DoD Thermal Shield:** `nomos verify` runs all Definition of Done quality gates against the worktree AST.
3. **Aerodynamic Wave-Off (Revert Invariant):** Any gate defect ($exit \ne 0$) aborts the landing immediately. The worktree executes:
   ```bash
   git checkout -- <file>
   ```
   Zero damaged state touches `main`.
4. **Touchdown & Release Receipt:** Passing all DoD gates triggers atomic 2PC merge to `main` and records a receipt in `refs/notes/nomos/releases`.

### 3.6 Dynamical Software Physics Probes
Six open-core dynamical sensors bound asymptotic energy, invalid state volume, concurrency causality, fault isolation, architectural gravity, and temporal stability across every supported language:

1. **Loop Amplification (`Cell 1.1`, `loop_amplification`):** Traverses the intra-repo call graph from loop bodies to detect direct or multi-hop I/O amplification and $O(N^2)$ nested scans.
2. **State-Space Entropy (`Cell 4.1`, `state_entropy`):** Rejects $2^k$ boolean lifecycle clusters and un-discriminated parallel nullable outcome fields structurally without type-name suffix exemptions.
3. **Flow Causality (`Cell 7.2`, `flow_causality`):** Enforces bounded HTTP/stream capacities and timeouts while banning blocking external I/O under mutexes and AB/BA mutex cycles. It also enforces panic containment on spawned async tasks.
4. **Error Conservation & Bulkheads (`Cell 7.2`, `error_conservation`):** Preserves causal error context across boundaries and blocks process-terminating calls inside auxiliary bulkhead leaves.
5. **Stability Gradient & Dark Matter (`Cell 1.1`, `stability_gradient`):** Enforces directional dependency gravity ($\Delta I$) toward stable bedrock and surfaces Git co-change Dark Matter. Single-seat CapBAC hooks tighten unverified edit pacing to 15 steps on high-`FanIn` bedrock files. Lease accounting remains strictly 1:1.
6. **Temporal Compatibility (`Cell 4.2`, `temporal_compat`):** Enforces $t-1 \to t$ backward compatibility against local release tags or trunk. Covered contracts include wire DTOs, JSON Schemas, CLI flags, and SQLite tables.

---

## 4. Compiled Go SSoT Contracts & CLI Surface (`nomos physics`)

### 4.1 Compiled Go SSoT Telemetry Contracts (`substrate/cli/physics.go`)
`substrate/cli/physics.go` defines the authoritative kinematics and continuous collision structs:

```go
package cli

// ThreatLevel categorizes continuous collision proximity between concurrent worktrees (#ThreatLevel).
type ThreatLevel string

const (
	ThreatGreen  ThreatLevel = "GREEN"
	ThreatYellow ThreatLevel = "YELLOW"
	ThreatRed    ThreatLevel = "RED"
)

// FileMass asserts the structural mass and inertia of a source file (#FileMass).
type FileMass struct {
	Path                 string  `json:"path"`
	LOC                  int     `json:"loc"`
	CyclomaticComplexity int     `json:"cyclomatic_complexity"`
	ASTNodes             int     `json:"ast_nodes"`
	FanIn                int     `json:"fan_in"`
	FanOut               int     `json:"fan_out"`
	TotalMass            float64 `json:"total_mass"`
}

// CollisionVector defines real-time AST symbol or file intersection between two worktrees (#CollisionVector).
type CollisionVector struct {
	WorktreeA          string      `json:"worktree_a"`
	WorktreeB          string      `json:"worktree_b"`
	IntersectedSymbols []string    `json:"intersected_symbols"`
	IntersectedFiles   []string    `json:"intersected_files"`
	ThreatLevel        ThreatLevel `json:"threat_level"`
	TimestampEpochMs   int64       `json:"timestamp_epoch_ms"`
}

// WorktreeHull defines the bounding envelope and mutation surface of a worktree (#WorktreeHull).
type WorktreeHull struct {
	MTPOSeq           int64    `json:"mtpo_seq,omitempty"`
	TaskKey           string   `json:"task_key"`
	WorktreePath      string   `json:"worktree_path"`
	Seat              string   `json:"seat,omitempty"`
	Phase             string   `json:"phase"`
	MutatedExports    []string `json:"mutated_exports"`
	ReadSymbols       []string `json:"read_symbols,omitempty"`
	ReferencedImports []string `json:"referenced_imports"`
	TouchedFiles      []string `json:"touched_files"`
	TotalMass         float64  `json:"total_mass"`
	MeanEntropy       float64  `json:"mean_entropy"`
}

// DetectCollision evaluates two worktree hulls for mutated file and symbol collisions.
func DetectCollision(a, b *WorktreeHull) *CollisionVector
```

```go
package mtpo

// MTPOLedgerEntry records the Monotonic Trajectory Pre-Order sequence and AST read/write sets (#MTPOLedgerEntry).
type MTPOLedgerEntry struct {
	Seq               int64    `json:"seq"`
	RepoRoot          string   `json:"repo_root"`
	TaskKey           string   `json:"task_key"`
	WorktreePath      string   `json:"worktree_path"`
	BaseCommit        string   `json:"base_commit"`
	Status            string   `json:"status"`
	WriteFiles        []string `json:"write_files"`
	WriteSymbols      []string `json:"write_symbols"`
	ReadSymbols       []string `json:"read_symbols"`
	ReferencedImports []string `json:"referenced_imports"`
	UpdatedAt         string   `json:"updated_at"`
}

// MTPOConflict describes an AST write-write or read-write hazard between ordered trajectories (#MTPOConflict).
type MTPOConflict struct {
	EarlierSeq         int64    `json:"earlier_seq"`
	EarlierTaskKey     string   `json:"earlier_task_key"`
	LaterSeq           int64    `json:"later_seq"`
	LaterTaskKey       string   `json:"later_task_key"`
	HazardKind         string   `json:"hazard_kind"`
	OverlappingFiles   []string `json:"overlapping_files,omitempty"`
	OverlappingSymbols []string `json:"overlapping_symbols,omitempty"`
	Advisory           string   `json:"advisory"`
}

// SerializabilityVerdict reports cross-worktree AST serializability before trunk fast-forward (#SerializabilityVerdict).
type SerializabilityVerdict struct {
	TaskKey        string         `json:"task_key"`
	Seq            int64          `json:"seq"`
	Passed         bool           `json:"passed"`
	MergedConflict []MTPOConflict `json:"merged_conflict,omitempty"`
	ActiveHazards  []MTPOConflict `json:"active_hazards,omitempty"`
	Remedy         string         `json:"remedy,omitempty"`
}

// AllocateSequence assigns the next monotonic MTPO sequence for an active worktree.
func AllocateSequence(dbPath, repoRoot, taskKey, worktreePath, baseCommit string) (*MTPOLedgerEntry, error)

// RecordFileMutation updates AST symbol and import sets and returns advisory MTPO conflicts.
func RecordFileMutation(dbPath, repoRoot, taskKey, worktreePath, editedFile string) ([]MTPOConflict, error)

// VerifySyncSerializability checks cross-worktree AST serializability against merged predecessors.
func VerifySyncSerializability(dbPath, repoRoot, taskKey, currentTrunkCommit string) (*SerializabilityVerdict, error)
```

### 4.2 Session Trajectory, Sentinel PRM & Capability Telemetry Contracts (`modules/session`, `modules/telemetry`)

```go
package session

import "time"

// AgentSession captures the live state, telemetry, and coordinates of an agent conversation arc (#AgentSession).
type AgentSession struct {
	ID               string         `json:"id"`
	Name             string         `json:"name,omitempty"`
	AgentType        string         `json:"agent_type"`
	TaskKey          string         `json:"task_key,omitempty"`
	TaskKeys         []string       `json:"task_keys,omitempty"`
	TaskTitle        string         `json:"task_title,omitempty"`
	WorktreePath     string         `json:"worktree_path,omitempty"`
	Repo             string         `json:"repo,omitempty"`
	Phase            string         `json:"phase"`
	TurnCount        int            `json:"turn_count"`
	ToolCallCount    int            `json:"tool_call_count"`
	LastActiveAt     time.Time      `json:"last_active_at"`
	Status           string         `json:"status"`
	TurnState        string         `json:"turn_state,omitempty"`
	RecentSummary    string         `json:"recent_summary,omitempty"`
	Pinned           bool           `json:"pinned,omitempty"`
	Archived         bool           `json:"archived,omitempty"`
	ParentSessionID  string         `json:"parent_session_id,omitempty"`
	SubagentRole     string         `json:"subagent_role,omitempty"`
	SubagentCount    int            `json:"subagent_count,omitempty"`
	ActiveSubagents  int            `json:"active_subagents,omitempty"`
	FilesEditedCount int            `json:"files_edited_count,omitempty"`
	AwaitingOperator bool           `json:"awaiting_operator,omitempty"`
	AwaitingQuestion bool           `json:"awaiting_question,omitempty"`
	GateBlocked      bool           `json:"gate_blocked,omitempty"`
	UnboundReads     int            `json:"unbound_reads,omitempty"`
	ChildSessions    []AgentSession `json:"child_sessions,omitempty"`
}

// SessionMetadata represents persistent, operator-assigned metadata stored in NOMOS_HOME (#SessionMetadata).
type SessionMetadata struct {
	ID        string    `json:"id"`
	Name      string    `json:"name,omitempty"`
	Pinned    bool      `json:"pinned,omitempty"`
	Archived  bool      `json:"archived,omitempty"`
	TaskKey   string    `json:"task_key,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SessionFileTouch summarizes read, edit, or write counts per workspace file (#SessionFileTouch).
type SessionFileTouch struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	Count  int    `json:"count"`
}

// SessionVisualGraph represents the topological view of active agent sessions (#SessionVisualGraph).
type SessionVisualGraph struct {
	Mermaid  string         `json:"mermaid"`
	Sessions []AgentSession `json:"sessions"`
}

// TrajectoryStage models an individual causal milestone stage in an agent trajectory (#TrajectoryStage).
type TrajectoryStage struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
}

// SessionTrajectory models the complete 7-stage causal arc of a Tier 1 conversation session (#SessionTrajectory).
type SessionTrajectory struct {
	CurrentStage   string            `json:"current_stage"`
	CompletedCount int               `json:"completed_count"`
	TotalCount     int               `json:"total_count"`
	Stages         []TrajectoryStage `json:"stages"`
}

// SentinelScorecard summarizes process reward model integrity checks (#SentinelScorecard).
type SentinelScorecard struct {
	IntegrityStatus string            `json:"integrity_status"`
	OverallScore    int               `json:"overall_score"`
	Violations      []string          `json:"violations"`
	Invariants      []InvariantResult `json:"invariants"`
}

// DeliberationMetrics quantifies reasoning verbosity, read streaks, and deliberation-to-mutation ratios (#DeliberationMetrics).
type DeliberationMetrics struct {
	ThinkingBytes               int     `json:"thinking_bytes"`
	ThinkingStepCount           int     `json:"thinking_step_count"`
	MaxReadStreak               int     `json:"max_read_streak"`
	MutationCallCount           int     `json:"mutation_call_count"`
	DeliberationToMutationRatio float64 `json:"deliberation_to_mutation_ratio"`
}

// SessionDetail captures the deep causal inspection telemetry of an agent session (#SessionDetail).
type SessionDetail struct {
	AgentSession
	ToolsSummary    map[string]int       `json:"tools_summary"`
	FilesTouched    []SessionFileTouch   `json:"files_touched,omitempty"`
	Events          []SessionEvent       `json:"events"`
	TotalEvents     int                  `json:"total_events"`
	EventsTruncated bool                 `json:"events_truncated,omitempty"`
	RecentPrompts   []string             `json:"recent_prompts,omitempty"`
	Sentinel        *SentinelScorecard   `json:"sentinel,omitempty"`
	Trajectory      *SessionTrajectory   `json:"trajectory,omitempty"`
	Deliberation    *DeliberationMetrics `json:"deliberation,omitempty"`
	Persona         string               `json:"persona,omitempty"`
}

// SessionDatasetRecord joins session telemetry, Sentinel PRM scores, Git Note receipts, and Mneme learnings (#SessionDatasetRecord).
type SessionDatasetRecord struct {
	Session        AgentSession         `json:"session"`
	Sentinel       *SentinelScorecard   `json:"sentinel,omitempty"`
	Trajectory     *SessionTrajectory   `json:"trajectory,omitempty"`
	Deliberation   *DeliberationMetrics `json:"deliberation,omitempty"`
	ToolsSummary   map[string]int       `json:"tools_summary,omitempty"`
	ReleaseCommit  string               `json:"release_commit,omitempty"`
	DoDGatesPassed int                  `json:"dod_gates_passed,omitempty"`
	SHA256Receipt  string               `json:"sha256_receipt,omitempty"`
	PitfallsFixed  []string             `json:"pitfalls_fixed,omitempty"`
	PatternsMinted []string             `json:"patterns_minted,omitempty"`
}
```

```go
package scorecard

// AgentDisciplineRow summarizes repo-local verification yield and shortcut catches for one coding agent (#AgentDisciplineRow).
type AgentDisciplineRow struct {
	Agent             string  `json:"agent"`
	DisplayName       string  `json:"display_name"`
	Sessions          int     `json:"sessions"`
	VerifyRuns        int     `json:"verify_runs"`
	FirstPassVerifies int     `json:"first_pass_verifies"`
	FirstPassYieldPct float64 `json:"first_pass_yield_pct"`
	MeanCyclesToGreen float64 `json:"mean_cycles_to_green"`
	ShimInterceptions int     `json:"shim_interceptions"`
	ShortcutsBlocked  int     `json:"shortcuts_blocked"`
	VerifiedCommits   int     `json:"verified_commits"`
	MnemeDeflections  int     `json:"mneme_deflections"`
	DisciplineScore   int     `json:"discipline_score"`
}

// AgentDisciplineScorecard aggregates repo-local per-agent discipline telemetry for bake-off cards (#AgentDisciplineScorecard).
type AgentDisciplineScorecard struct {
	RepoID              string               `json:"repo_id"`
	TotalSessions       int                  `json:"total_sessions"`
	TotalVerifyRuns     int                  `json:"total_verify_runs"`
	TotalShimCatches    int                  `json:"total_shim_catches"`
	TotalBlocked        int                  `json:"total_blocked"`
	OverallFirstPassPct float64              `json:"overall_first_pass_pct"`
	Agents              []AgentDisciplineRow `json:"agents"`
}
```

```go
package telemetry

// CapabilityMetrics represents the persisted invocation metrics for a capability (#CapabilityMetrics).
type CapabilityMetrics struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Plane           string `json:"plane"`
	Type            string `json:"type"`
	Enabled         bool   `json:"enabled"`
	InvocationCount int    `json:"invocation_count"`
	LastAccessedAt  string `json:"last_accessed_at"`
}
```

```go
package inspectcmd

// ContractSlice models a resolved specification contract, TC-* obligations, and reverse AST bindings (#ContractSlice).
type ContractSlice struct {
	Target         string   `json:"target"`
	SpecFile       string   `json:"spec_file"`
	SpecSHA256     string   `json:"spec_sha256"`
	SectionHeading string   `json:"section_heading,omitempty"`
	ContractBlock  string   `json:"contract_block,omitempty"`
	Obligations    []string `json:"obligations,omitempty"`
	SourceFiles    []string `json:"source_files,omitempty"`
	VerifyingTests []string `json:"verifying_tests,omitempty"`
}

// CapabilityDetail models single-item capability, gate, and contract drill-down (#CapabilityDetail).
type CapabilityDetail struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Plane       string         `json:"plane"`
	Status      string         `json:"status"`
	Law         int            `json:"law,omitempty"`
	Ring        string         `json:"ring,omitempty"`
	Domain      string         `json:"domain,omitempty"`
	Invocation  string         `json:"invocation"`
	Description string         `json:"description"`
	Remedy      string         `json:"remedy,omitempty"`
	ProbeIDs    []string       `json:"probe_ids,omitempty"`
	Contract    *ContractSlice `json:"contract,omitempty"`
}
```

```go
package impact

// IndirectBoundarySignal describes a runtime or wire coupling boundary in modified files (#IndirectBoundarySignal).
type IndirectBoundarySignal struct {
	Category string   `json:"category"`
	File     string   `json:"file"`
	Symbols  []string `json:"symbols,omitempty"`
	Summary  string   `json:"summary"`
}

// WorkspaceImpactReport pairs 1-hop AST reverse-dependency packages with indirect boundary signals (#WorkspaceImpactReport).
type WorkspaceImpactReport struct {
	ModifiedFiles      []string                  `json:"modified_files"`
	ImpactedPackages   []string                  `json:"impacted_packages"`
	IndirectBoundaries []IndirectBoundarySignal  `json:"indirect_boundaries,omitempty"`
	FederatedImpacts   []FederatedConsumerSignal `json:"federated_impacts,omitempty"`
}
```

### 4.3 Cross-Plane Transduction Matrix (`nomos physics`, `nomos session`, `nomos capabilities`)
The Open-Core Software Physics Engine exposes real-time worktree AST mass, inertia, and continuous collision detection through `nomos physics [--json]` under the `quality` CLI group. Operators query session arcs via `nomos session` (`--id`, `--root`, `--brain`, `--json`) and capability registries via `nomos capabilities` (`--type`, `--json`). Passing `#StructName`, `TC-*`, `ERR_*`, or a spec filename to `nomos capabilities <target>` (or `nomos_capabilities`) extracts the matching `ContractSlice`, reverse `@intent` sources, `@verifies` tests, and `SpecSHA256` digest. Running `nomos verify --impact` (or `nomos_verify_impact`) pairs static 1-hop `ImpactedPackages` with advisory `IndirectBoundaries` covering HTTP routes, SQL tables, JSON/YAML wire tags, CLI flags, and non-AST files. When `federated_consumers` or `NOMOS_FEDERATED_CONSUMERS` registers sibling repositories, `FederatedImpacts` scans consumer repositories under a `2s` deadline for exported symbol, template, or path references (`#FederatedConsumerSignal`).

```go
type FederatedConsumerSignal struct {
	ConsumerRepo    string `json:"consumer_repo"`
	ConsumerFile    string `json:"consumer_file"`
	ReferencedToken string `json:"referenced_token"`
	SourceFile      string `json:"source_file"`
	Summary         string `json:"summary"`
}
```

| Intent Physical Vector | Substrate Engine Package | CLI & Telemetry Projection |
| :--- | :--- | :--- |
| **AST Mass & Inertia (`#FileMass`)** | `substrate/cli/physics.go` | `nomos physics [--json]` worktree mass & file breakdown |
| **Worktree Mutation Hull (`#WorktreeHull`)** | `substrate/cli/physics.go` | Active `worktrees/*` AST export/import & touched-file hulls |
| **Continuous Collision (`#CollisionVector`)** | `substrate/cli/physics.go` (`DetectCollision`) | `GREEN` / `YELLOW` / `RED` pairwise collision alerts in `nomos physics` |
| **Gate Outcome SSoT (`#GateResult`)** | `substrate/src/nomos/modules/verify/vscope` | `ResolveTargetRoot` and `NewGateOutcome` across all registered DoD gates |
| **High-Frequency Phase Loop** | `substrate/src/nomos/modules/telemetry` | Structured JSON telemetry snapshots |
| **2PC Re-entry Touchdown** | `substrate/src/nomos/modules/task/git_notes.go` | Cryptographic release receipt in Git Notes (`refs/notes/nomos/releases`) |

### 4.4 Go Package Merkle Cache & Phase-Tiered Verification (`#GoPackageMerkleCache`)
Nomos computes deterministic bottom-up SHA-256 Merkle digests per Go package across Go toolchain version, module manifests, package sources, and transitive internal imports. Unchanged Go packages reuse verified full-run receipts under bounded cache storage during `REVIEW`, `SYNC`, and `EDIT`. When `Phase` equals `EDIT`, unmodified packages skip or run `-short` without overwriting full `REVIEW`/`SYNC` receipts. Passing `--all`, `--baseline`, or `NOMOS_NO_VERIFY_CACHE=1` bypasses package Merkle reuse fail-closed.

```go
type PackageTestReceipt struct {
	Pkg          string  `json:"pkg"`
	MerkleSHA    string  `json:"merkle_sha"`
	Passed       bool    `json:"passed"`
	CoveragePct  float64 `json:"coverage_pct"`
	TimestampUTC string  `json:"timestamp_utc"`
}
```

---

## 5. Table-Driven Verification Vectors

| Vector ID | Physical Invariant | Input Workspace State | Expected Verdict |
| :--- | :--- | :--- | :--- |
| `TC-PHY-01` | AST Mass & Complexity | File LOC `> 400` or function cyclomatic complexity `> 15` | `FAIL` (Mass budget exceeded) |
| `TC-PHY-02` | Continuous Collision (CCD) | Disjoint file sets across parallel worktrees ($C(W_i, W_j) = \emptyset$) | `PASS` (`GREEN` clear parallel flight) |
| `TC-PHY-03` | Continuous Collision (CCD) | Overlapping symbol/file mutation ($C(W_i, W_j) \ne \emptyset$) | `WARN/BLOCK` (`RED` collision alert) |
| `TC-PHY-04` | 2PC Atmospheric Re-entry | Any registered DoD gate exits non-zero during `nomos task sync` | `FAIL` (Wave-off; trunk `main` untouched) |
| `TC-SES-01` | Multi-Agent Session Discovery | `nomos session list` across active workstation seats | `PASS` (Enumerates `AgentSession` records and worktree bindings) |
| `TC-SES-02` | 7-Stage Causal Trajectory | `InferTrajectory` over transcript tool invocations (`SessionTrajectory`) | `PASS` (Resolves `BOOT` through `RELEASE` milestone stages) |
| `TC-SES-03` | Sentinel PRM Integrity Audit | `SentinelScorecard` evaluation over session transcript | `PASS` (Scores process invariant compliance in $[0, 100]$) |
| `TC-SES-04` | Deep Session Detail Inspection | `nomos session show <id>` (`SessionDetail`) | `PASS` (Surfaces tool summary, events, and Sentinel scorecard) |
| `TC-SES-05` | Topological Session Graph | `SessionVisualGraph` Mermaid synthesis | `PASS` (Emits valid Mermaid graph of active agent sessions) |
| `TC-SES-06` | JSONL Trajectory Dataset Export | `nomos session export` (`SessionDatasetRecord`) | `PASS` (Joins session, Sentinel PRM, 2PC receipt, and Mneme learnings) |
| `TC-SES-07` | Deliberation Verbosity Telemetry | `DeliberationMetrics` over full session transcript | `PASS` (Measures thinking bytes, read streaks, and mutation ratios) |
| `TC-SES-08` | Universal Hook Session Ledger | `RecordHookLifecycleEvent` across 8 Tier 1 agent harnesses | `PASS` (Persists heartbeat, bounded events, `TurnState`, and `GateBlocked`) |
| `TC-SES-09` | Subagent & Worktree Rollup | Parent delegates subagent or shares `worktrees/<repo>-<KEY>` | `PASS` (Rolls child `LastActiveAt` and `RUNNING_SUBAGENTS` into parent) |
| `TC-SES-10` | Nomos-Owned Metadata Isolation | `SaveSessionMetadata` / `SaveSessionName` across all providers | `PASS` (Writes strictly under `NOMOS_HOME` without vendor writes) |
| `TC-SES-11` | Chronological Dialogue & Subagent Roles | `GetSessionDetailWithOptions` over prompts, replies, outputs, and `invoke_subagent` | `PASS` (Sorts timeline, attaches outputs, links subagent roles, supports full limit) |
| `TC-LAUNCH-001` | Capability Invocation Telemetry | `RecordInvocationWithDetails` on CLI execution (`CapabilityMetrics`) | `PASS` (Increments `InvocationCount` and updates `LastAccessedAt`) |
| `TC-LAUNCH-002` | Fail-Safe Telemetry Recording | `RecordInvocationSafe` with unavailable database path | `PASS` (Degrades silently with zero panic or CLI disruption) |
| `TC-LAUNCH-003` | Capability Matrix Inspection | `nomos capabilities --json` | `PASS` (Emits structured capability and 7x3 gate registry JSON) |
| `TC-LAUNCH-004` | Single-Capability Deep Dive | `nomos capabilities <probe_id>` | `PASS` (Renders law, ring, threshold, and remedy contract) |
| `TC-LAUNCH-005` | Intent Contract Slice Lookup | `nomos capabilities "#GateResult"` and `TC-DOD-07` | `PASS` (Extracts `ContractSlice`, `Obligations`, `SourceFiles`, `VerifyingTests`, and `SpecSHA256`) |
| `TC-PHY-05` | Brownfield dCDS Recipe | Positive `dCDS` over Git baseline (`PrescribeRatchetedCDSRecipe`) | Emits `file:start-end`, baseline ceiling, and top function `dCDS` delta |
| `TC-PHY-06` | Complexity & Arity Recipe | Function exceeds `V(G)`, `LOC`, or `MaxFuncParams` | Emits `file:start-end`, numeric excess, and 1-step helper/struct target |
| `TC-PHY-07` | Indirect Blast-Radius Boundaries | `ComputeWorkspaceImpactReport` over HTTP, SQL, wire-tag, CLI flag, and `.sh` edits | `PASS` (Emits static `ImpactedPackages` plus advisory `IndirectBoundaries`) |
| `TC-MTPO-01` | Monotonic Trajectory Pre-Order | `nomos task start` and `nomos task chore` across concurrent worktrees | Allocates ascending `Seq` values in `worktree_mtpo` ledger |
| `TC-MTPO-02` | Write-Time AST Mediation | `RecordFileMutation` on later trajectory touching earlier active symbol | Persists AST sets under `25ms` and emits advisory `MTPOConflict` |
| `TC-MTPO-03` | 2PC AST Serializability | `VerifySyncSerializability` when predecessor merges overlapping symbol to `main` | Rejects stale base commit with rebase and verify remedy |
| `TC-PHY-08` | Package Merkle Test Cache | Upstream internal import mutated while leaf package stays untouched | Recomputes downstream importer and skips unrelated packages |
| `TC-PHY-09` | Phase-Tiered Suite Execution | `EDIT`-phase `-short` run vs `REVIEW`/`SYNC` full run | `EDIT` short runs never write full Merkle receipts |
| `TC-PHY-10` | Federated Sibling Consumer Radar | Exported Go package, script, or template path changed with `federated_consumers` active | Emits `#FederatedConsumerSignal` warnings within `2s` deadline |
| `TC-SCORE-01` | Per-Agent Discipline Aggregation | `BuildRepoScorecard` across `claude`, `agy`, `cursor`, `opencode`, `gemini`, `codex` | `PASS` (Computes first-pass yield, cycles-to-green, shim catches, and rank) |
| `TC-SCORE-02` | Shield & Session Telemetry Join | Hook ledger sessions merged with `shield_events` per-agent breakdown | `PASS` (Combines verify cycles, anti-cheat shims, and verified commits) |
| `TC-SCORE-03` | Bake-Off Card Renderers | `FormatTerminal`, `FormatSVG`, and `nomos session scorecard` flags | `PASS` (Emits aligned table, JSON, and standalone dark-slate SVG card) |

---

## 6. Cross-Plane Traceability & DoD Verification

1. **Compiled Physics SSoT**: `substrate/cli/physics.go`, `substrate/src/nomos/modules/mtpo/`, and `substrate/src/nomos/modules/session/scorecard/` enforce `WorktreeHull`, `CollisionVector`, `MTPOLedgerEntry`, `VerifySyncSerializability`, `AgentDisciplineRow`, and `AgentDisciplineScorecard` (`INT-2712` / `SUB-4655`).
2. **Cohesive Verify & CLI Boundaries**: `vscope` centralizes `ResolveTargetRoot` and `NewGateOutcome`, `intentlint` owns twin-surface and obligation checks, `sensorsummary` hosts `EvaluateFastFileRadar`, and `taskcmd`/`initcmd` encapsulate subcommand execution.
3. **Enforcing 7x3 Matrix Cells**: Verified continuously by `Cell 1.1 (complexity / max_file_loc / package_mass / cognitive_debt / structural_clones / design_slop)`, `Cell 3.2 (hermetic_worktree)`, `Cell 3.3 (release_receipt)`, and `Cell 4.2 (contract_parity)`.
4. **Deterministic Gate Execution**: Run `nomos verify` to pass all registered Definition of Done quality gates across the 21 Invariant Cells with exit code `0`.
