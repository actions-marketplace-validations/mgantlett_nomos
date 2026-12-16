package inspectcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

func stringProp(desc string) map[string]any {
	return map[string]any{schemaKeyType: schemaTypeStr, schemaKeyDesc: desc}
}

func intProp(desc string) map[string]any {
	return map[string]any{schemaKeyType: schemaTypeInt, schemaKeyDesc: desc}
}

func boolProp(desc string) map[string]any {
	return map[string]any{schemaKeyType: schemaTypeBool, schemaKeyDesc: desc}
}

func arrayProp(desc, itemType string) map[string]any {
	p := map[string]any{schemaKeyType: schemaTypeArr, schemaKeyDesc: desc}
	if itemType != "" {
		p["items"] = map[string]any{schemaKeyType: itemType}
	}
	return p
}

func objectSchema(props map[string]any, required []string) map[string]any {
	schema := map[string]any{schemaKeyType: schemaTypeObj, schemaKeyProps: props}
	if len(required) > 0 {
		schema[schemaKeyReq] = required
	}
	return schema
}

func boundedLimitSchema(desc string, def, maxVal int) map[string]any {
	p := intProp(desc)
	p["default"] = def
	p["minimum"] = 1
	p["maximum"] = maxVal
	p["examples"] = []int{def}
	return p
}

func arrayWrapperOutputSchema(itemDesc string) map[string]any {
	return objectSchema(map[string]any{
		"count": intProp("Number of returned records."),
		"items": arrayProp(itemDesc, schemaTypeObj),
	}, []string{"count", "items"})
}

func newReadOnlyTool(name, title, desc string, inProps map[string]any, req []string, outSchema map[string]any) MCPToolDescriptor {
	return MCPToolDescriptor{
		Name: name, Title: title, Description: desc,
		InputSchema: objectSchema(inProps, req), OutputSchema: outSchema,
		Annotations: map[string]any{
			"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false,
		},
	}
}

// ReadOnlyTools returns the canonical descriptor catalog of non-mutating Nomos MCP tools.
func ReadOnlyTools() []MCPToolDescriptor {
	dirProp := stringProp("Target repository root or subdirectory path (defaults to current working directory).")
	dirProp["default"] = "."
	dirProp["minLength"] = 1
	dirProp["examples"] = []string{".", "./substrate"}

	out := make([]MCPToolDescriptor, 0, 7)
	out = append(out, buildCoreSessionToolDescriptors(dirProp)...)
	out = append(out,
		buildTaskDAGToolDescriptor(dirProp),
		buildMemRecallToolDescriptor(),
		buildVerifyImpactToolDescriptor(dirProp),
		buildXrayToolDescriptor(dirProp),
		buildCapabilitiesToolDescriptor(dirProp),
	)
	return out
}

func buildCoreSessionToolDescriptors(dirProp map[string]any) []MCPToolDescriptor {
	return []MCPToolDescriptor{
		newReadOnlyTool(
			"nomos_handshake",
			"Synthesize JIT Session Orientation",
			"Synthesize read-only Just-In-Time (JIT) session orientation, active task phase, and Next Actions for a repository without modifying files or Git hooks. "+
				"Use when starting an agent turn to discover the active worktree and allowed phase actions. Do NOT use when checking global daemon/DB health without JIT directives (use nomos_status instead) or listing backlog tasks (use nomos_task_dag instead).",
			map[string]any{"dir": dirProp}, nil,
			objectSchema(map[string]any{
				"phase":        stringProp("Active Nomos lifecycle phase."),
				"next_actions": arrayProp("Deterministic phase affordances.", ""),
			}, nil),
		),
		newReadOnlyTool(
			"nomos_status",
			"Inspect Workspace & Database Health Status",
			"Return a concise snapshot of workspace lifecycle phase, active Git branch, SQLite ledger health, Shield effectiveness counters, and aggregate task counts. "+
				"Use when checking overall host/database readiness, Shield saves, or current branch state. Do NOT use when requesting full JIT phase playbooks (use nomos_handshake instead) or scanning code debt (use nomos_xray instead).",
			map[string]any{}, nil,
			objectSchema(map[string]any{
				"phase":  stringProp("Current workspace lifecycle phase."),
				"branch": stringProp("Current Git branch name."),
				"shield": objectSchema(map[string]any{
					"shortcuts_blocked":    intProp("Lifetime pre-trunk shortcuts intercepted."),
					"blocked_last_7_days":  intProp("Shortcuts intercepted in the last 7 days."),
					"blocked_last_30_days": intProp("Shortcuts intercepted in the last 30 days."),
					"mneme_deflections":    intProp("First-pass clean verifications after recalled pitfalls."),
					"verified_commits":     intProp("Verified commits and task sync releases."),
					"distilled_lessons":    intProp("Active distilled Mneme pitfalls and patterns."),
				}, nil),
			}, nil),
		),
	}
}

func buildTaskDAGToolDescriptor(dirProp map[string]any) MCPToolDescriptor {
	return newReadOnlyTool(
		"nomos_task_dag",
		"List Unblocked Task DAG Wavefront",
		"Query unblocked causal DAG wavefront tasks (including Agent-to-Agent scope_paths, TC-* obligations, and active worktree MTPO overlap flags) ready for execution without mutating task ledger state. "+
			"Use when selecting the next unblocked INT-* or SUB-* task to start (to submit a new multi-node DAG subgraph, invoke CLI 'nomos task batch -F - --json'). Do NOT use when recalling past architectural decisions or lessons (use nomos_mem_recall instead).",
		map[string]any{"dir": dirProp, "limit": boundedLimitSchema("Maximum number of unblocked wavefront tasks to return.", 10, 100)}, nil,
		arrayWrapperOutputSchema("Unblocked wavefront task candidates with scope_paths, obligations, and overlaps_active."),
	)
}

func buildMemRecallToolDescriptor() MCPToolDescriptor {
	qProp := stringProp("Keyword or technical phrase to search in Nomos Mneme.")
	qProp["minLength"] = 1
	qProp["examples"] = []string{"worktree boundary", "plane separation"}
	return newReadOnlyTool(
		"nomos_mem_recall",
		"Search Nomos Mneme Episodic Memory",
		"Search Nomos Mneme institutional memory records (decisions, patterns, pitfalls, axioms) matching a keyword or semantic query. "+
			"Use when retrieving prior architectural rationale, learned pitfalls, or workspace conventions before editing code. Do NOT use when inspecting compiled quality gate rules (use nomos_capabilities instead) or listing open backlog tasks (use nomos_task_dag instead).",
		map[string]any{"query": qProp, "limit": boundedLimitSchema("Maximum number of matching memory records to return.", 5, 50)}, []string{"query"},
		arrayWrapperOutputSchema("Matching Nomos Mneme memory records."),
	)
}

func buildVerifyImpactToolDescriptor(dirProp map[string]any) MCPToolDescriptor {
	return newReadOnlyTool(
		"nomos_verify_impact",
		"Compute 1-Hop AST Reverse-Dependency Blast Radius",
		"Compute the deterministic 1-hop AST reverse-dependency blast radius of packages impacted by uncommitted or branch-modified files. "+
			"Use when assessing which downstream packages and test suites are affected by current edits. Do NOT use when auditing full-repository structural complexity or AI Hangover Score (use nomos_xray instead).",
		map[string]any{"dir": dirProp}, nil,
		objectSchema(map[string]any{
			"dir":                 stringProp("Resolved repository root path."),
			"modified_files":      arrayProp("Modified workspace-relative files.", schemaTypeStr),
			"impacted_packages":   arrayProp("Impacted package paths.", schemaTypeStr),
			"indirect_boundaries": arrayProp("Advisory runtime, SQL, wire-tag, CLI flag, and non-AST boundaries.", schemaTypeObj),
		}, []string{"dir", "impacted_packages"}),
	)
}

func buildXrayToolDescriptor(dirProp map[string]any) MCPToolDescriptor {
	td := newReadOnlyTool(
		"nomos_xray",
		"Run Zero-Write Polyglot AST Repository X-Ray",
		"Run a zero-write polyglot static AST structural X-Ray across a local repository directory to measure AI Hangover Score, cyclomatic/cognitive debt, entrypoint-to-sink reachability (`reachable_sinks`, `entrypoint_hops`, `entrypoint_path`), and top hotspot files. "+
			"Use when auditing overall codebase health, complexity hotspots, or brownfield baseline posture. Do NOT use when computing only the diff-scoped blast radius of modified files (use nomos_verify_impact instead) or looking up a single gate definition (use nomos_capabilities instead).",
		map[string]any{"dir": dirProp, "top": boundedLimitSchema("Number of highest-debt hotspot files to return.", 10, 50)}, nil,
		objectSchema(map[string]any{
			"hangover_score": intProp("Composite 0-100 structural debt score."),
			"grade":          stringProp("Structural health letter grade."),
		}, nil),
	)
	td.Meta = map[string]any{"ui": map[string]any{"resourceUri": mcpAppXrayURI}}
	return td
}

func buildCapabilitiesToolDescriptor(dirProp map[string]any) MCPToolDescriptor {
	idProp := stringProp("Optional capability, gate, #StructName contract, TC-* obligation, ERR_* code, or spec filename to inspect.")
	idProp["examples"] = []string{"plane_separation", "#GateResult", "TC-DOD-07"}
	typeProp := stringProp("Optional capability category filter.")
	typeProp["enum"] = []string{capTypeGate, capTypeHook, capTypeDirective, capTypeEngine, capTypeCLI}
	typeProp["examples"] = []string{capTypeGate}
	return newReadOnlyTool(
		"nomos_capabilities",
		"Inspect Compiled DoD Gates, Hooks, Directives & Intent Contracts",
		"Inspect compiled Nomos Definition of Done quality gates, ambient Git/session hooks, embedded phase directives, or resolve a specific gate ID, #StructName contract, TC-* obligation, or ERR_* error code. "+
			"Use when looking up gate invariants, hook behavior, or slicing a bijective specification contract and its verifying tests. Do NOT use when searching project-specific historical decisions in Mneme (use nomos_mem_recall instead) or scanning live source files (use nomos_xray instead).",
		map[string]any{"dir": dirProp, "id": idProp, schemaKeyType: typeProp}, nil,
		objectSchema(map[string]any{
			"gates_count": intProp("Total active quality gates."),
			"strict":      boolProp("Optional strict posture flag."),
		}, nil),
	)
}

// CallReadOnlyTool dispatches strictly read-only MCP tool invocations and rejects mutating names.
func CallReadOnlyTool(name string, args map[string]any) (string, bool) {
	switch name {
	case "nomos_handshake":
		ev, err := handshake.SynthesizeDynamicHandshake(resolveTargetDir(stringArg(args, "dir")))
		if err != nil {
			return err.Error(), true
		}
		return marshalToolJSON(ev)
	case "nomos_status":
		return marshalToolJSON(CollectStatusReport())
	case "nomos_task_dag":
		return execTaskDAGTool(args)
	case "nomos_mem_recall":
		return execMemRecallTool(args)
	case "nomos_verify_impact":
		return execVerifyImpactTool(args)
	case "nomos_xray":
		return execXrayTool(args)
	case "nomos_capabilities":
		return execCapabilitiesTool(args)
	default:
		return fmt.Sprintf("ERR_MCP_READ_ONLY: tool %q is unknown or mutating; only read-only orientation tools are exposed", name), true
	}
}

func execTaskDAGTool(args map[string]any) (string, bool) {
	dbPath := config.ResolveGlobalDBPath()
	if _, err := os.Stat(dbPath); err != nil {
		return "[]", false
	}
	db, err := storage.OpenDB(dbPath)
	if err != nil {
		return err.Error(), true
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			// Best-effort close on read-only query path.
		}
	}()
	candidates, err := task.NewSQLiteTaskStore(db).GetWavefront()
	if err != nil {
		return err.Error(), true
	}
	project := task.ResolveRepoProject(resolveTargetDir(stringArg(args, "dir")))
	filtered := make([]task.WavefrontCandidate, 0, len(candidates))
	for _, c := range candidates {
		if task.MatchesProject(c.Project, project, true) {
			filtered = append(filtered, c)
		}
	}
	if limit := intArg(args, "limit", 0); limit > 0 && len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return marshalToolJSON(filtered)
}

func execMemRecallTool(args map[string]any) (string, bool) {
	query := strings.TrimSpace(stringArg(args, "query"))
	if query == "" {
		return "invalid arguments: query is required", true
	}
	if _, err := os.Stat(config.ResolveMnemeDBPath()); err != nil {
		return "[]", false
	}
	var results []*mem.SearchResult
	if err := withMnemeStore(func(store *mem.Store) error {
		var sErr error
		results, sErr = store.Search(query, max(1, intArg(args, "limit", 5)), "", "")
		return sErr
	}); err != nil {
		return err.Error(), true
	}
	return marshalToolJSON(results)
}

func execVerifyImpactTool(args map[string]any) (string, bool) {
	targetDir := resolveTargetDir(stringArg(args, "dir"))
	rep := impact.ComputeWorkspaceImpactReport(targetDir, nil)
	boundaries := rep.IndirectBoundaries
	if boundaries == nil {
		boundaries = []impact.IndirectBoundarySignal{}
	}
	return marshalToolJSON(map[string]any{
		"dir": targetDir, "modified_files": rep.ModifiedFiles,
		"impacted_packages": rep.ImpactedPackages, "indirect_boundaries": boundaries,
	})
}

func execXrayTool(args map[string]any) (string, bool) {
	opts := xray.DefaultScanOptions()
	if top := intArg(args, "top", 0); top > 0 {
		opts.TopHotspots = top
	}
	report, err := xray.ScanRepository(resolveTargetDir(stringArg(args, "dir")), opts)
	if err != nil {
		return err.Error(), true
	}
	return marshalToolJSON(report)
}

func execCapabilitiesTool(args map[string]any) (string, bool) {
	if id := strings.TrimSpace(stringArg(args, "id")); id != "" {
		detail, err := ResolveCapabilityDetailInDir(resolveTargetDir(stringArg(args, "dir")), id)
		if err != nil {
			return err.Error(), true
		}
		return marshalToolJSON(detail)
	}
	cmd := NewCapabilitiesCmd()
	var outBuf, errBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	cliArgs := []string{"--json"}
	if fType := strings.TrimSpace(stringArg(args, schemaKeyType)); fType != "" {
		cliArgs = []string{"--type", fType, "--json"}
	}
	cmd.SetArgs(cliArgs)
	if err := cmd.Execute(); err != nil {
		return err.Error(), true
	}
	return strings.TrimSpace(outBuf.String()), false
}

func resolveTargetDir(raw string) string {
	dir := strings.TrimSpace(raw)
	if dir == "" {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		} else {
			dir = "."
		}
	}
	if root, err := workspace.FindRepoRoot(dir); err == nil && strings.TrimSpace(root) != "" {
		return root
	}
	return dir
}

func stringArg(args map[string]any, key string) string {
	if s, ok := args[key].(string); ok {
		return s
	}
	return ""
}

func intArg(args map[string]any, key string, fallback int) int {
	switch n := args[key].(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return fallback
	}
}

func marshalToolJSON(v any) (string, bool) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("marshal error: %v", err), true
	}
	return string(data), false
}
