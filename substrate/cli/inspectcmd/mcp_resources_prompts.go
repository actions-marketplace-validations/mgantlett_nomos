package inspectcmd

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/session/scorecard"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

func supportedMCPVersions() []string {
	return []string{statelessMCPProtocolVersion, mcpProtocol20251125, modernMCPProtocolVersion, mcpProtocol20250326, mcpProtocolVersion}
}

func isSupportedMCPVersion(v string) bool {
	for _, s := range supportedMCPVersions() {
		if v == s {
			return true
		}
	}
	return false
}

type mcpInitParams struct {
	ProtocolVersion string         `json:"protocolVersion"`
	Meta            map[string]any `json:"_meta,omitempty"`
}

func validateStatelessMeta(req MCPRequest) (MCPResponse, bool) {
	requested := ""
	if len(req.Params) > 0 {
		var p mcpInitParams
		if err := json.Unmarshal(req.Params, &p); err == nil {
			if v, ok := p.Meta[mcpMetaVersionKey].(string); ok {
				requested = strings.TrimSpace(v)
			}
		}
	}
	if requested == "" {
		if v, ok := req.Meta[mcpMetaVersionKey].(string); ok {
			requested = strings.TrimSpace(v)
		}
	}
	if requested == "" || isSupportedMCPVersion(requested) {
		return MCPResponse{}, false
	}
	return errorDataResponse(req.ID, rpcErrUnsupportedVersion, "unsupported protocol version", map[string]any{
		"supported": supportedMCPVersions(),
		"requested": requested,
	}), true
}

func negotiateProtocolVersion(rawParams json.RawMessage) string {
	if len(rawParams) == 0 {
		return mcpProtocolVersion
	}
	var p mcpInitParams
	if err := json.Unmarshal(rawParams, &p); err != nil {
		return mcpProtocolVersion
	}
	req := strings.TrimSpace(p.ProtocolVersion)
	if req == "" {
		if v, ok := p.Meta[mcpMetaVersionKey].(string); ok {
			req = strings.TrimSpace(v)
		}
	}
	if isSupportedMCPVersion(req) {
		return req
	}
	switch {
	case strings.HasPrefix(req, "2026-") || strings.HasPrefix(req, "2027-"):
		return statelessMCPProtocolVersion
	case strings.HasPrefix(req, "2025-"):
		return modernMCPProtocolVersion
	default:
		return mcpProtocolVersion
	}
}

func mcpCapabilitiesMap() map[string]any {
	return map[string]any{
		"tools":      map[string]any{"listChanged": false},
		"resources":  map[string]any{"subscribe": false, "listChanged": false},
		"prompts":    map[string]any{"listChanged": false},
		"extensions": map[string]any{"io.modelcontextprotocol/ui": map[string]any{"mimeTypes": []string{mcpAppMimeType}}},
	}
}

func buildInitializePayload(rawParams json.RawMessage, version string) map[string]any {
	return map[string]any{
		"protocolVersion": negotiateProtocolVersion(rawParams),
		"capabilities":    mcpCapabilitiesMap(),
		"serverInfo":      map[string]any{schemaKeyName: "nomos", "version": version},
		"instructions":    mcpServerInstructions,
	}
}

func buildServerDiscoverPayload(version string) map[string]any {
	payload := buildInitializePayload(nil, version)
	payload["protocolVersion"] = statelessMCPProtocolVersion
	payload["supportedVersions"] = supportedMCPVersions()
	payload["_meta"] = map[string]any{mcpMetaVersionKey: statelessMCPProtocolVersion}
	return payload
}

func routeResourceOrPromptMethod(req MCPRequest) (MCPResponse, bool) {
	switch req.Method {
	case "resources/list":
		return okResponse(req.ID, map[string]any{"resources": listReadOnlyResources()}), true
	case "resources/templates/list":
		return okResponse(req.ID, map[string]any{"resourceTemplates": []any{}}), true
	case "resources/read":
		return handleResourceRead(req), true
	case "prompts/list":
		return okResponse(req.ID, map[string]any{"prompts": listReadOnlyPrompts()}), true
	case "prompts/get":
		return handlePromptGet(req), true
	default:
		return MCPResponse{}, false
	}
}

func resourceDescriptor(uri, name, title, desc, mime string) map[string]any {
	return map[string]any{schemaKeyURI: uri, schemaKeyName: name, schemaKeyTitle: title, schemaKeyDesc: desc, schemaKeyMime: mime}
}

func listReadOnlyResources() []map[string]any {
	return []map[string]any{
		resourceDescriptor("nomos://status", "nomos-workspace-status", "Nomos Workspace Status & Wavefront",
			"Current governance phase, active branch, database health, Shield effectiveness, and unblocked task wavefront.", mimeJSON),
		resourceDescriptor("nomos://shield", "nomos-shield-effectiveness", "Nomos Shield Effectiveness & Prevented-Entropy Ledger",
			"Repository-scoped pre-trunk shortcut blocks (lifetime, 7d, 30d), Mneme pitfall deflections, verified commits, and active lessons.", mimeJSON),
		resourceDescriptor("nomos://scorecard", "nomos-agent-scorecard", "Nomos Multi-Agent Discipline Scorecard",
			"Repo-local per-agent first-pass verify yield, cycles-to-green, and shim interception bake-off telemetry.", mimeJSON),
		resourceDescriptor("nomos://capabilities", "nomos-capabilities-catalog", "Nomos Quality Gates, Hooks & Directives Catalog",
			"Authoritative JSON catalog of active quality gates, ambient hooks, engines, and directives.", mimeJSON),
		resourceDescriptor("nomos://directives", "nomos-jit-directives", "Embedded JIT Phase Directives",
			"List of embedded and workspace Just-In-Time (JIT) phase steering playbooks.", mimeJSON),
		resourceDescriptor(mcpSkillURI, "nomos-agent-skill", "Nomos Agent Skill (Thin Binary Bootstrapper)",
			"Canonical Nomos Agent Skill Markdown instructions exposed via MCP for VS Code Agent Host Protocol 1.1.", "text/markdown"),
		resourceDescriptor(mcpAppXrayURI, "nomos-xray-app", "Nomos Codebase X-Ray (Interactive MCP App)",
			"Read-only interactive HTML X-Ray scorecard and hotspot filter rendered inline or fullscreen via MCP Apps.", mcpAppMimeType),
	}
}

func promptDescriptor(name, title, desc, argName, argDesc string, req bool) map[string]any {
	return map[string]any{
		schemaKeyName: name, schemaKeyTitle: title, schemaKeyDesc: desc,
		"arguments": []map[string]any{{schemaKeyName: argName, schemaKeyDesc: argDesc, schemaKeyReq: req}},
	}
}

func listReadOnlyPrompts() []map[string]any {
	return []map[string]any{
		promptDescriptor("xray-audit", "Run Zero-Write Brownfield X-Ray",
			"Audit repository structural health via nomos_xray and summarize the AI Hangover Score and top hotspots.", "dir", "Optional repository path", false),
		promptDescriptor("verify-impact", "Inspect 1-Hop AST Blast Radius",
			"Inspect reverse-dependency blast radius for modified files via nomos_verify_impact.", "dir", "Optional repository path", false),
		promptDescriptor("recall-pitfalls", "Recall Verified Mneme Pitfalls",
			"Query verified episodic trap-to-fix lessons via nomos_mem_recall before editing.", "query", "Search keyword or package name", true),
	}
}

func handleResourceRead(req MCPRequest) MCPResponse {
	p, errResp := decodeRPCParams[struct {
		URI string `json:"uri"`
	}](req, rpcErrInvalidParams, "resources/read")
	if errResp != nil {
		return *errResp
	}
	uri := strings.TrimSpace(p.URI)
	mimeType, text, err := readMCPResourcePayload(uri)
	if err != nil {
		return errorResponse(req.ID, rpcErrInvalidParams, err.Error())
	}
	return okResponse(req.ID, map[string]any{
		"contents": []map[string]any{{schemaKeyURI: uri, schemaKeyMime: mimeType, "text": text}},
	})
}

func readMCPResourcePayload(uri string) (string, string, error) {
	switch uri {
	case "nomos://status":
		return marshalResourceJSON(CollectStatusReport())
	case "nomos://shield", "nomos://scorecard", "nomos://directives":
		return readDynamicJSONResource(uri)
	case "nomos://capabilities", "nomos://capabilities/catalog":
		text, isErr := execCapabilitiesTool(nil)
		if isErr {
			return "", "", fmt.Errorf("%s", text)
		}
		return mimeJSON, text, nil
	case mcpSkillURI:
		return "text/markdown", readAgentSkillMarkdown(""), nil
	case mcpAppXrayURI:
		htmlDoc, err := renderXrayMCPAppHTML("")
		if err != nil {
			return "", "", err
		}
		return mcpAppMimeType, htmlDoc, nil
	default:
		return "", "", fmt.Errorf("unknown MCP resource URI: %s", uri)
	}
}

func readDynamicJSONResource(uri string) (string, string, error) {
	dir := resolveTargetDir("")
	var payload any
	var err error
	switch uri {
	case "nomos://shield":
		payload, err = mem.QueryShieldSummary(dir)
	case "nomos://scorecard":
		payload, err = scorecard.BuildRepoScorecard("", dir)
	case "nomos://directives":
		payload, err = handshake.ListDirectives(dir)
	}
	if err != nil {
		return "", "", err
	}
	return marshalResourceJSON(payload)
}

func marshalResourceJSON(v any) (string, string, error) {
	text, isErr := marshalToolJSON(v)
	if isErr {
		return "", "", fmt.Errorf("%s", text)
	}
	return mimeJSON, text, nil
}

func handlePromptGet(req MCPRequest) MCPResponse {
	p, errResp := decodeRPCParams[MCPToolCallParams](req, rpcErrInvalidParams, "prompts/get")
	if errResp != nil {
		return *errResp
	}
	var desc, body string
	switch strings.TrimSpace(p.Name) {
	case "xray-audit":
		dir := nonEmptyOr(stringArg(p.Arguments, "dir"), ".")
		desc = "Audit repository structural health via nomos_xray."
		body = fmt.Sprintf("Call nomos_xray on dir=%q, report the AI Hangover Score (0-100), Grade, and top 3 structural hotspots without modifying any files.", dir)
	case "verify-impact":
		dir := nonEmptyOr(stringArg(p.Arguments, "dir"), ".")
		desc = "Inspect 1-hop AST reverse-dependency blast radius."
		body = fmt.Sprintf("Call nomos_verify_impact on dir=%q and inspect affected downstream packages and paired unit tests before mutating shared exports.", dir)
	case "recall-pitfalls":
		q := nonEmptyOr(stringArg(p.Arguments, "query"), "verify")
		desc = "Recall verified Mneme pitfalls and patterns."
		body = fmt.Sprintf("Call nomos_mem_recall with query=%q and apply any recorded trap-to-fix lessons.", q)
	default:
		return errorResponse(req.ID, rpcErrInvalidParams, fmt.Sprintf("unknown MCP prompt: %s", strings.TrimSpace(p.Name)))
	}
	return okResponse(req.ID, map[string]any{
		schemaKeyDesc: desc,
		"messages": []map[string]any{{
			"role":    "user",
			"content": map[string]any{schemaKeyType: "text", "text": body},
		}},
	})
}

const fallbackAgentSkillMarkdown = "---\nname: nomos\ndescription: Thin binary bootstrapper for Nomos (zero-token AST and Git guardrails across 12 languages).\n---\n\n# Nomos Thin Binary Bootstrapper\n\n" +
	"1. Verify `nomos` is on PATH (or run via `npx @mgantlett/nomos`).\n" +
	"2. Run zero-write audit: `nomos xray .` (or read MCP App `ui://nomos/xray`).\n" +
	"3. Enable Branch Guard: `nomos init` (or `nomos init --local --agents vscode` for stealth VS Code hooks).\n" +
	"4. Inspect compiled quality gates and contracts: `nomos capabilities --json` or MCP resource `nomos://capabilities`.\n"

func readAgentSkillMarkdown(repoDir string) string {
	skillPath := filepath.Join(resolveTargetDir(repoDir), "skills", "nomos", "SKILL.md")
	if raw, err := os.ReadFile(skillPath); err == nil && strings.TrimSpace(string(raw)) != "" {
		return string(raw)
	}
	return fallbackAgentSkillMarkdown
}

func renderXrayMCPAppHTML(repoDir string) (string, error) {
	report, err := xray.ScanRepository(resolveTargetDir(repoDir), xray.DefaultScanOptions())
	if err != nil {
		return "", err
	}
	return buildXrayMCPAppDocument(report), nil
}

const xrayMCPAppTemplate = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Nomos Codebase X-Ray</title><style>body{margin:0;padding:20px;background:#0d1117;color:#e6edf3;font:13px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace}.hdr{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #30363d;padding-bottom:12px;margin-bottom:16px}.badge{padding:4px 10px;border-radius:6px;background:#1f6feb;color:#fff;font-weight:700}.grid{display:grid;grid-template-columns:repeat(4,minmax(120px,1fr));gap:10px;margin-bottom:16px}.card{background:#161b22;border:1px solid #30363d;border-radius:8px;padding:10px}.lbl{color:#8b949e;font-size:11px;text-transform:uppercase}.val{font-size:18px;font-weight:700;margin-top:2px}input{width:100%%;box-sizing:border-box;background:#161b22;color:#e6edf3;border:1px solid #30363d;border-radius:6px;padding:7px 10px;margin-bottom:12px}table{width:100%%;border-collapse:collapse}th,td{text-align:left;padding:7px 8px;border-bottom:1px solid #21262d}th{color:#8b949e;font-size:11px;text-transform:uppercase}</style></head><body><div class="hdr"><div><strong>Nomos Codebase X-Ray</strong> · %s</div><span class="badge">Grade %s · %d/100</span></div><div class="grid"><div class="card"><div class="lbl">AI Hangover</div><div class="val">%d/100</div></div><div class="card"><div class="lbl">Files Scanned</div><div class="val">%d</div></div><div class="card"><div class="lbl">Total LOC</div><div class="val">%d</div></div><div class="card"><div class="lbl">Scan Latency</div><div class="val">%dms</div></div></div><input id="flt" type="search" placeholder="Filter structural hotspots by file or reason..." aria-label="Filter hotspots"><table><thead><tr><th>File</th><th>LOC</th><th>CDS</th><th>Reasons</th></tr></thead><tbody id="rows">%s</tbody></table><script>const f=document.getElementById('flt'),r=Array.from(document.querySelectorAll('#rows tr'));f.addEventListener('input',()=>{const q=f.value.toLowerCase();r.forEach(tr=>{tr.style.display=tr.textContent.toLowerCase().includes(q)?'':'none';});});window.parent&&window.parent.postMessage({jsonrpc:'2.0',method:'ui/notifications/initialized',params:{}},'*');</script></body></html>`

func buildXrayMCPAppDocument(rep *xray.XrayReport) string {
	rows := "<tr><td colspan=\"4\">Zero structural hotspots detected (clean baseline).</td></tr>"
	if len(rep.Hotspots) > 0 {
		var b strings.Builder
		for _, h := range rep.Hotspots {
			reasons := formatMCPAppHotspotReasons(h)
			b.WriteString(fmt.Sprintf("<tr><td>%s</td><td>%d</td><td>%d</td><td>%s</td></tr>",
				html.EscapeString(h.File), h.LOC, h.CDS, reasons))
		}
		rows = b.String()
	}
	return fmt.Sprintf(xrayMCPAppTemplate,
		html.EscapeString(rep.ProjectName), html.EscapeString(rep.Grade), rep.HangoverScore,
		rep.HangoverScore, rep.FilesScanned, rep.TotalLOC, rep.DurationMillis, rows)
}

// formatMCPAppHotspotReasons formats HTML-escaped hotspot trigger and reachability metadata for ui://nomos/xray.
func formatMCPAppHotspotReasons(h xray.XrayHotspot) string {
	if len(h.Reasons) == 0 && h.SecuritySinks == 0 {
		return "structural debt"
	}
	return html.EscapeString(xray.FormatHotspotTriggerSummary(h))
}
