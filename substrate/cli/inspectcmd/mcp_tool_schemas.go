package inspectcmd

import (
	"fmt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
	"html"
	"os"
	"path/filepath"
	"strings"
)

func readOnlyToolAnnotations() map[string]any {
	return map[string]any{
		"readOnlyHint":    true,
		"destructiveHint": false,
		"idempotentHint":  true,
		"openWorldHint":   false,
	}
}

func directoryPropertySchema() map[string]any {
	return map[string]any{
		propTypeKey: schemaTypeString,
		propDescKey: "Target repository root or subdirectory path (defaults to current working directory).",
		"default":   ".",
		"minLength": 1,
		"examples":  []string{".", "./substrate"},
	}
}

func boundedLimitSchema(desc string, def, max int) map[string]any {
	return map[string]any{
		propTypeKey: schemaTypeInteger,
		propDescKey: desc,
		"default":   def,
		"minimum":   1,
		"maximum":   max,
		"examples":  []int{def},
	}
}

func arrayWrapperOutputSchema(itemDesc string) map[string]any {
	return map[string]any{
		propTypeKey: schemaTypeObject,
		keyProperties: map[string]any{
			"count": map[string]any{propTypeKey: schemaTypeInteger, propDescKey: "Number of returned records."},
			"items": map[string]any{
				propTypeKey: "array",
				propDescKey: itemDesc,
				"items":     map[string]any{propTypeKey: schemaTypeObject},
			},
		},
		"required": []string{"count", "items"},
	}
}

func buildSessionToolDescriptors(ro, dirProp map[string]any) []MCPToolDescriptor {
	return []MCPToolDescriptor{
		{
			Name:  "nomos_handshake",
			Title: "Synthesize JIT Session Orientation",
			Description: "Synthesize read-only Just-In-Time (JIT) session orientation, active task phase, and Next Actions for a repository without modifying files or Git hooks. " +
				"Use when starting an agent turn to discover the active worktree and allowed phase actions. Do NOT use when checking global daemon/DB health without JIT directives (use nomos_status instead) or listing backlog tasks (use nomos_task_dag instead).",
			InputSchema: objectSchema(map[string]any{"dir": dirProp}, nil),
			OutputSchema: objectSchema(map[string]any{
				"phase":        map[string]any{propTypeKey: schemaTypeString, propDescKey: "Active Nomos lifecycle phase."},
				"next_actions": map[string]any{propTypeKey: "array", propDescKey: "Deterministic phase affordances."},
			}, nil),
			Annotations: ro,
		},
		{
			Name:  "nomos_status",
			Title: "Inspect Workspace & Database Health Status",
			Description: "Return a concise snapshot of workspace lifecycle phase, active Git branch, SQLite ledger health, and aggregate task counts. " +
				"Use when checking overall host/database readiness or current branch state. Do NOT use when requesting full JIT phase playbooks (use nomos_handshake instead) or scanning code debt (use nomos_xray instead).",
			InputSchema: objectSchema(map[string]any{}, nil),
			OutputSchema: objectSchema(map[string]any{
				"phase":  map[string]any{propTypeKey: schemaTypeString, propDescKey: "Current workspace lifecycle phase."},
				"branch": map[string]any{propTypeKey: schemaTypeString, propDescKey: "Current Git branch name."},
			}, nil),
			Annotations: ro,
		},
	}
}

func buildLedgerToolDescriptors(ro, dirProp map[string]any) []MCPToolDescriptor {
	return []MCPToolDescriptor{
		{
			Name:  "nomos_task_dag",
			Title: "List Unblocked Task DAG Wavefront",
			Description: "Query unblocked causal DAG wavefront tasks (including Agent-to-Agent scope_paths, TC-* obligations, and active worktree MTPO overlap flags) ready for execution without mutating task ledger state. " +
				"Use when selecting the next unblocked INT-* or SUB-* task to start (to submit a new multi-node DAG subgraph, invoke CLI 'nomos task batch -F - --json'). Do NOT use when recalling past architectural decisions or lessons (use nomos_mem_recall instead).",
			InputSchema: objectSchema(map[string]any{
				"dir":   dirProp,
				"limit": boundedLimitSchema("Maximum number of unblocked wavefront tasks to return.", 10, 100),
			}, nil),
			OutputSchema: arrayWrapperOutputSchema("Unblocked wavefront task candidates with scope_paths, obligations, and overlaps_active."),
			Annotations:  ro,
		},
		{
			Name:  "nomos_mem_recall",
			Title: "Search Nomos Mneme Episodic Memory",
			Description: "Search Nomos Mneme institutional memory records (decisions, patterns, pitfalls, axioms) matching a keyword or semantic query. " +
				"Use when retrieving prior architectural rationale, learned pitfalls, or workspace conventions before editing code. Do NOT use when inspecting compiled quality gate rules (use nomos_capabilities instead) or listing open backlog tasks (use nomos_task_dag instead).",
			InputSchema: objectSchema(map[string]any{
				"query": map[string]any{
					propTypeKey: schemaTypeString,
					propDescKey: "Keyword or technical phrase to search in Nomos Mneme.",
					"minLength": 1,
					"examples":  []string{"worktree boundary", "plane separation"},
				},
				"limit": boundedLimitSchema("Maximum number of matching memory records to return.", 5, 50),
			}, []string{"query"}),
			OutputSchema: arrayWrapperOutputSchema("Matching Nomos Mneme memory records."),
			Annotations:  ro,
		},
	}
}

func buildAnalysisToolDescriptors(ro, dirProp map[string]any) []MCPToolDescriptor {
	return []MCPToolDescriptor{
		{
			Name:  "nomos_verify_impact",
			Title: "Compute 1-Hop AST Reverse-Dependency Blast Radius",
			Description: "Compute the deterministic 1-hop AST reverse-dependency blast radius of packages impacted by uncommitted or branch-modified files. " +
				"Use when assessing which downstream packages and test suites are affected by current edits. Do NOT use when auditing full-repository structural complexity or AI Hangover Score (use nomos_xray instead).",
			InputSchema: objectSchema(map[string]any{"dir": dirProp}, nil),
			OutputSchema: map[string]any{
				propTypeKey: schemaTypeObject,
				keyProperties: map[string]any{
					"dir":                 map[string]any{propTypeKey: schemaTypeString, propDescKey: "Resolved repository root path."},
					"modified_files":      map[string]any{propTypeKey: "array", propDescKey: "Modified workspace-relative files.", "items": map[string]any{propTypeKey: schemaTypeString}},
					"impacted_packages":   map[string]any{propTypeKey: "array", propDescKey: "Impacted package paths.", "items": map[string]any{propTypeKey: schemaTypeString}},
					"indirect_boundaries": map[string]any{propTypeKey: "array", propDescKey: "Advisory runtime, SQL, wire-tag, CLI flag, and non-AST boundaries.", "items": map[string]any{propTypeKey: schemaTypeObject}},
				},
				"required": []string{"dir", "impacted_packages"},
			},
			Annotations: ro,
		},
		{
			Name:  "nomos_xray",
			Title: "Run Zero-Write Polyglot AST Repository X-Ray",
			Description: "Run a zero-write polyglot static AST structural X-Ray across a local repository directory to measure AI Hangover Score, cyclomatic/cognitive debt, and top hotspot files. " +
				"Use when auditing overall codebase health, complexity hotspots, or brownfield baseline posture. Do NOT use when computing only the diff-scoped blast radius of modified files (use nomos_verify_impact instead) or looking up a single gate definition (use nomos_capabilities instead).",
			InputSchema: objectSchema(map[string]any{
				"dir": dirProp,
				"top": boundedLimitSchema("Number of highest-debt hotspot files to return.", 10, 50),
			}, nil),
			OutputSchema: objectSchema(map[string]any{
				"hangover_score": map[string]any{propTypeKey: schemaTypeInteger, propDescKey: "Composite 0-100 structural debt score."},
				"grade":          map[string]any{propTypeKey: schemaTypeString, propDescKey: "Structural health letter grade."},
			}, nil),
			Annotations: ro,
			Meta: map[string]any{
				"ui": map[string]any{
					"resourceUri": mcpAppXrayURI,
				},
			},
		},
	}
}

func capabilitiesToolDescriptor(ro, dirProp map[string]any) MCPToolDescriptor {
	return MCPToolDescriptor{
		Name:  "nomos_capabilities",
		Title: "Inspect Compiled DoD Gates, Hooks, Directives & Intent Contracts",
		Description: "Inspect compiled Nomos Definition of Done quality gates, ambient Git/session hooks, embedded phase directives, or resolve a specific gate ID, #StructName contract, TC-* obligation, or ERR_* error code. " +
			"Use when looking up gate invariants, hook behavior, or slicing a bijective specification contract and its verifying tests. Do NOT use when searching project-specific historical decisions in Mneme (use nomos_mem_recall instead) or scanning live source files (use nomos_xray instead).",
		InputSchema: objectSchema(map[string]any{
			"dir": dirProp,
			"id": map[string]any{
				propTypeKey: schemaTypeString,
				propDescKey: "Optional capability, gate, #StructName contract, TC-* obligation, ERR_* code, or spec filename to inspect.",
				"examples":  []string{"plane_separation", "#GateResult", "TC-DOD-07"},
			},
			"type": map[string]any{
				propTypeKey: schemaTypeString,
				propDescKey: "Optional capability category filter.",
				"enum":      []string{"gate", "hook", "directive", "engine", "cli"},
				"examples":  []string{"gate"},
			},
		}, nil),
		OutputSchema: objectSchema(map[string]any{
			"gates_count": map[string]any{propTypeKey: schemaTypeInteger, propDescKey: "Total active quality gates."},
		}, nil),
		Annotations: ro,
	}
}

const (
	mcpSkillURI    = "nomos://skill"
	mcpAppXrayURI  = "ui://nomos/xray"
	mcpAppMimeType = "text/html;profile=mcp-app"
)

const fallbackAgentSkillMarkdown = `---
name: nomos
description: Thin binary bootstrapper for Nomos (zero-token AST and Git guardrails across 11 languages).
---

# Nomos Thin Binary Bootstrapper

1. Verify ` + "`nomos`" + ` is on PATH (or run via ` + "`npx --yes @mgantlett/nomos`" + `).
2. Run zero-write audit: ` + "`nomos xray .`" + ` (or read MCP App ` + "`ui://nomos/xray`" + `).
3. Enable Branch Guard: ` + "`nomos init`" + ` (or ` + "`nomos init --local --agents vscode`" + ` for stealth VS Code hooks).
4. Inspect compiled quality gates and contracts: ` + "`nomos capabilities --json`" + ` or MCP resource ` + "`nomos://capabilities`" + `.
`

func readAgentSkillMarkdown(repoDir string) string {
	target := resolveTargetDir(repoDir)
	skillPath := filepath.Join(target, "skills", "nomos", "SKILL.md")
	if raw, err := os.ReadFile(skillPath); err == nil && strings.TrimSpace(string(raw)) != "" {
		return string(raw)
	}
	return fallbackAgentSkillMarkdown
}

func renderXrayMCPAppHTML(repoDir string) (string, error) {
	target := resolveTargetDir(repoDir)
	report, err := xray.ScanRepository(target, xray.DefaultScanOptions())
	if err != nil {
		return "", err
	}
	return buildXrayMCPAppDocument(report), nil
}

func buildXrayMCPAppDocument(rep *xray.XrayReport) string {
	project := html.EscapeString(rep.ProjectName)
	grade := html.EscapeString(rep.Grade)
	rows := buildXrayHotspotRowsHTML(rep.Hotspots)
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"en\"><head><meta charset=\"utf-8\">")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">")
	b.WriteString("<title>Nomos Codebase X-Ray</title>")
	b.WriteString("<style>")
	b.WriteString("body{margin:0;padding:20px;background:#0d1117;color:#e6edf3;font:13px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace}")
	b.WriteString(".hdr{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #30363d;padding-bottom:12px;margin-bottom:16px}")
	b.WriteString(".badge{padding:4px 10px;border-radius:6px;background:#1f6feb;color:#fff;font-weight:700}")
	b.WriteString(".grid{display:grid;grid-template-columns:repeat(4,minmax(120px,1fr));gap:10px;margin-bottom:16px}")
	b.WriteString(".card{background:#161b22;border:1px solid #30363d;border-radius:8px;padding:10px}")
	b.WriteString(".lbl{color:#8b949e;font-size:11px;text-transform:uppercase}.val{font-size:18px;font-weight:700;margin-top:2px}")
	b.WriteString("input{width:100%;box-sizing:border-box;background:#161b22;color:#e6edf3;border:1px solid #30363d;border-radius:6px;padding:7px 10px;margin-bottom:12px}")
	b.WriteString("table{width:100%;border-collapse:collapse}th,td{text-align:left;padding:7px 8px;border-bottom:1px solid #21262d}")
	b.WriteString("th{color:#8b949e;font-size:11px;text-transform:uppercase}")
	b.WriteString("</style></head><body>")
	b.WriteString(fmt.Sprintf("<div class=\"hdr\"><div><strong>Nomos Codebase X-Ray</strong> · %s</div><span class=\"badge\">Grade %s · %d/100</span></div>", project, grade, rep.HangoverScore))
	b.WriteString("<div class=\"grid\">")
	b.WriteString(fmt.Sprintf("<div class=\"card\"><div class=\"lbl\">AI Hangover</div><div class=\"val\">%d/100</div></div>", rep.HangoverScore))
	b.WriteString(fmt.Sprintf("<div class=\"card\"><div class=\"lbl\">Files Scanned</div><div class=\"val\">%d</div></div>", rep.FilesScanned))
	b.WriteString(fmt.Sprintf("<div class=\"card\"><div class=\"lbl\">Total LOC</div><div class=\"val\">%d</div></div>", rep.TotalLOC))
	b.WriteString(fmt.Sprintf("<div class=\"card\"><div class=\"lbl\">Scan Latency</div><div class=\"val\">%dms</div></div>", rep.DurationMillis))
	b.WriteString("</div>")
	b.WriteString("<input id=\"flt\" type=\"search\" placeholder=\"Filter structural hotspots by file or reason...\" aria-label=\"Filter hotspots\">")
	b.WriteString("<table><thead><tr><th>File</th><th>LOC</th><th>CDS</th><th>Reasons</th></tr></thead><tbody id=\"rows\">")
	b.WriteString(rows)
	b.WriteString("</tbody></table>")
	b.WriteString("<script>const f=document.getElementById('flt'),r=Array.from(document.querySelectorAll('#rows tr'));")
	b.WriteString("f.addEventListener('input',()=>{const q=f.value.toLowerCase();r.forEach(tr=>{tr.style.display=tr.textContent.toLowerCase().includes(q)?'':'none';});});")
	b.WriteString("window.parent&&window.parent.postMessage({jsonrpc:'2.0',method:'ui/notifications/initialized',params:{}},'*');")
	b.WriteString("</script></body></html>")
	return b.String()
}

func buildXrayHotspotRowsHTML(hotspots []xray.XrayHotspot) string {
	if len(hotspots) == 0 {
		return "<tr><td colspan=\"4\">Zero structural hotspots detected (clean baseline).</td></tr>"
	}
	var b strings.Builder
	for _, h := range hotspots {
		reasons := html.EscapeString(strings.Join(h.Reasons, "; "))
		if reasons == "" {
			reasons = "structural debt"
		}
		b.WriteString(fmt.Sprintf("<tr><td>%s</td><td>%d</td><td>%d</td><td>%s</td></tr>",
			html.EscapeString(h.File), h.LOC, h.CDS, reasons))
	}
	return b.String()
}
