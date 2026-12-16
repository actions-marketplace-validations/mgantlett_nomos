package inspectcmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
)

// staleMinorActionTagRe rejects pinned minor GitHub Actions tags in CAPABILITIES.md.
var staleMinorActionTagRe = regexp.MustCompile(`mgantlett/nomos@v[0-9]+\.[0-9]+\.[0-9]+`)

// stalePackagingGateCountRe detects drifted 42/52 active gate claims across packaging, skills, and intent specs.
var stalePackagingGateCountRe = regexp.MustCompile(`\b(?:42|52)(?:/(?:42|52)|\s*-\s*gate|\s+(?:DoD|Polyglot|quality|gate\s+ProbeIDs))\b|` + "`(?:42|52)`\\s+Gate")

var deprecatedDocSurfaceTokens = []string{
	"tetratelabs/wazero",
	"Tree-sitter `.scm`, and WASM",
	"verify/treesitter",
	"verify/sarif",
	"verify/autofix",
	"verify/wiredrift",
	"verify/polyrun",
	"verify/ratchet",
	"cli/selfupdate",
	"cli/diag",
	"cli/mcpcmd",
	"cli/taskui",
	"cli/commitmsg",
	"cli/hookcmd/containerguard",
}

// RenderCapabilitiesSummaryLine synthesizes the canonical compiled count clause embedded in CAPABILITIES.md.
// @intent go_ssot_and_json_schema_spec.md
func RenderCapabilitiesSummaryLine(cat CapabilitiesCatalog) string {
	probes := verify.RegisteredGateCount()
	return fmt.Sprintf(
		"`%d` compiled capability descriptors: `%d` architectural engines, `%d` CLI root commands, `%d` ambient lifecycle hook interceptors, `%d` embedded Just-In-Time playbooks, and `7` Laws x `3` Defense Rings = `%d` Invariant Cells = `%d` deterministic quality gate probes",
		cat.TotalCount, cat.EnginesCount, cat.CLICount, cat.HooksCount, cat.DirectivesCount, cat.GatesCount, probes,
	)
}

// RenderCanonicalLLMsTxt synthesizes the canonical root llms.txt document from compiled CapabilitiesCatalog counts.
// @intent go_ssot_and_json_schema_spec.md
func RenderCanonicalLLMsTxt(cat CapabilitiesCatalog) string {
	probes := verify.RegisteredGateCount()
	if probes <= 0 {
		probes = cat.GatesCount * 2
	}
	return renderLLMsHeaderAndSetup(probes, cat.EnginesCount) + renderLLMsCapabilitiesAndCLI(probes)
}

func countProbeSensorBuckets() (astCount, structuralCount, runtimeCount, securityCount int) {
	for _, cell := range verify.DefaultBaselineCells() {
		for _, pid := range cell.ProbeIDs {
			switch sensorsummary.SensorForProbeID(pid, cell.Ring) {
			case "ast":
				astCount++
			case "test_coverage":
				runtimeCount++
			case "secret", "links":
				securityCount++
			default:
				structuralCount++
			}
		}
	}
	return astCount, structuralCount, runtimeCount, securityCount
}

func renderLLMsHeaderAndSetup(probes, engines int) string {
	return fmt.Sprintf(`# Nomos Open-Core

> Agents guess; Git cannot. Apache 2.0 Go execution substrate beneath any coding agent (0 LLM tokens) - initialized once so ~4ms security hooks, %[1]d deterministic quality gates, and brownfield debt ratchets run invisibly underneath normal feature-branch workflows.

- **License:** Apache-2.0
- **Repository:** https://github.com/mgantlett/nomos
- **Agent Skill & Plugin Bootstrapper:** `+"`npx skills add mgantlett/nomos`"+` or `+"`npx skills add https://sophialabs.ca`"+` (`+"`skills/nomos/SKILL.md`"+`, `+"`.claude-plugin/plugin.json`"+`)
- **Zero-Install Remote MCP Server (Streamable HTTP):** `+"`https://sophialabs.ca/mcp`"+` (`+"`claude mcp add --transport http nomos https://sophialabs.ca/mcp`"+`)
- **Zero-Install Public GitHub X-Ray & OpenAPI 3.1:** https://sophialabs.ca/xray (`+"`https://sophialabs.ca/xray.md`"+`, `+"`https://sophialabs.ca/.well-known/openapi.json`"+`)
- **Documentation:** https://sophialabs.ca/docs/introduction
- **Declarative `+"`nomos.yaml`"+` & Plugin Protocol Guide:** https://sophialabs.ca/docs/configuration
- **Interactive `+"`nomos.yaml`"+` Policy Studio Lab:** https://sophialabs.ca/labs/policy-studio
- **Page 0 Complete Capabilities & Subsystem Map (SSoT):** https://sophialabs.ca/docs/specs/capabilities (`+"`https://sophialabs.ca/docs/specs/capabilities.md`"+`, `+"`CAPABILITIES.md`"+`)
- **Full Documentation Corpus:** https://sophialabs.ca/llms-full.txt
- **Engineering Handbook (12 Chapters):** https://sophialabs.ca/handbook
- **Architecture Specifications (Page 0 + %[2]d Domain Specs):** https://sophialabs.ca/docs/specs
- **Empirical Field Dispatches:** https://sophialabs.ca/dispatches

## Where Nomos Sits in the Stack

`+"```text"+`
Human Developer -> Same plain-English prompts, same IDE, normal feat/* PRs (0 new commands to learn)
  |
Coding Agent    -> Claude Code, Cursor, OpenCode, Codex, Gemini CLI, Antigravity, Windsurf, Aider
  |
Nomos Substrate -> Invisible ~4ms pre-tool airlock + %[1]d deterministic pre-commit gates + Day-0 debt ratchet
  |
Git Repository  -> main stays read-only & verified; broken shortcuts fail closed before commit
`+"```"+`

## Autonomous Agent Day-0 Setup Protocol (When Asked to Set Up Nomos)

When a developer asks an AI coding agent to install or configure Nomos in their repository, follow these 4 rules:

1. **Install or Invoke Static Binary:** Run `+"`npx @mgantlett/nomos xray .`"+` (zero-install Node wrapper), `+"`uvx nomos-cli xray .`"+` (zero-install Python wrapper), `+"`brew install --cask mgantlett/tap/nomos`"+` (macOS/Linux), `+"`GOTOOLCHAIN=auto CGO_ENABLED=0 go install github.com/mgantlett/nomos/substrate/cmd/nomos@latest`"+`, or connect the zero-install remote MCP at `+"`https://sophialabs.ca/mcp`"+` (or run `+"`curl -fsSL https://sophialabs.ca/install | bash`"+` in a human terminal when shell pipes are allowed).
2. **Audit Read-Only First (`+"`0`"+` Writes):** Run `+"`nomos xray .`"+` and report the Day-0 `+"`AI Hangover Score`"+` (`+"`0-100`"+`, `+"`Grade A-F`"+`) and top 3 structural hotspots to the user.
3. **Ask Before Initializing Non-Breaking Branch Guard (`+"`nomos init`"+`):** Ask for user confirmation after reporting `+"`nomos xray .`"+` findings, then run `+"`nomos init`"+` to enable `+"`isolation_mode: \"branch\"`"+`, auto-freeze existing legacy debt in `+"`nomos.baseline.json`"+` so zero untouched legacy files fail, and wire native hooks for installed agents (or `+"`nomos init --local`"+` if the user wants a stealth `+"`.git/info/exclude`"+` trial with untouched `+"`git status`"+`). **If the repo already runs an external PM agent or custom worktree orchestrator, use `+"`nomos init --local`"+` as a silent verifier only and never layer `+"`nomos init --worktrees`"+` on top. Never run `+"`nomos init --worktrees`"+` on Day 0 unless explicitly requested.**
4. **Operate Invisibly Afterward:** Tell the user setup is complete and their workflow stays unchanged on `+"`feat/*`"+` branches. Resolve any future `+"`nomos verify`"+` or hook rejections yourself without weakening tests (`+"`t.Skip`"+`, deleted assertions, `+"`// TODO`"+` stubs) and never ask the human to run `+"`nomos`"+` CLI commands manually.
`, probes, engines)
}

func renderLLMsCapabilitiesAndCLI(probes int) string {
	astCnt, structCnt, rtCnt, secCnt := countProbeSensorBuckets()
	return fmt.Sprintf(`
## Quickstart & Progressive Onboarding

`+"```bash"+`
# Zero-install (read-only): npx @mgantlett/nomos xray .  |  uvx nomos-cli xray .
brew install --cask mgantlett/tap/nomos   # Or: curl -fsSL https://sophialabs.ca/install | bash
nomos xray .              # 5-second read-only AI Hangover Score & structural hotspot audit across 12 languages
nomos init                # Default: Branch Guard + brownfield nomos.baseline.json ratchet + auto-detected agent hooks
nomos init --local        # Optional: zero-footprint stealth trial tracked only in .git/info/exclude
nomos init --ci           # Optional: scaffolds offline GitHub Actions (SARIF 2.1.0) & GitLab CI verification workflows
nomos init --worktrees    # Optional scale-up: isolated git worktrees & formal INT/SUB task lifecycle
`+"```"+`

## Core Capabilities (100%% Local Static Go Binary)

- **Default Invisible Branch Guard (`+"`isolation_mode: \"branch\"`"+`):** Blocks direct commits on `+"`main`"+` and config tampering while plain `+"`git commit`"+` on `+"`feat/*`"+` branches runs %[1]d deterministic gates and distills lessons automatically.
- **%[1]d Deterministic Anti-Reward-Hacking Quality Gates (`+"`nomos verify`"+`):** Evaluates %[1]d compiled pure-Go deterministic gates (%[2]d AST, %[3]d structural/Git, %[4]d runtime/toolchain, %[5]d security) across 12 languages (Go, TypeScript/JavaScript, Svelte, Python, Rust, Ruby, C/C++, Java, Kotlin, C#, PHP) in ~460ms (~24ms single-file) with zero LLM judge tokens.
- **~4ms Pre-Tool Security Airlock & Loop Breaker (`+"`nomos hook`"+`):** Blocks credential reads (`+"`~/.ssh`"+`, `+"`~/.aws`"+`, `+"`~/.kube`"+`), cloud metadata SSRF, unverified "tests pass" claims, and 3-strike tool loops.
- **Diff-Scoped Mutation Proofs (`+"`nomos verify --pr --mutate-diff`"+`):** Mutates newly added conditionals and return values across Go, TypeScript/JS, and Python to reject tautological unit tests before merge.
- **Receipt-Gated Episodic Memory (`+"`nomos mem`"+` / `+"`nomos mcp`"+`):** Persists verified `+"`pitfall`"+` and `+"`pattern`"+` lessons in pure-Go SQLite WAL (`+"`mneme.db`"+`) with `+"`<50ms`"+` recall and read-only JSON-RPC 2.0 MCP exposure.
- **Declarative Policy & Plugin Protocol v1 (`+"`nomos.yaml`"+`):** Human-tunable on `+"`main`"+` (`+"`threshold_overrides`"+`, `+"`probe_severities`"+`, tamper-locked `+"`custom_gates`"+` with `+"`protected_paths`"+`, `+"`allowed_plugins`"+`, and `+"`NOMOS_PLUGIN_PROTOCOL=1`"+`) while locked agent-immutable on `+"`feat/*`"+` and `+"`SUB-*`"+`.
- **Optional Hermetic Git Worktrees & Collision Radar (`+"`nomos init --worktrees`"+`):** Provisions isolated `+"`worktrees/<repo>-<task>`"+` sandboxes (`+"`nomos task chore | start | sync`"+`), SHA-256 Git Notes receipts, and exported AST symbol collision detection (`+"`MTPO`"+` / `+"`nomos physics`"+`).

## Canonical CLI Surface (5 Composable Building Blocks)

- **1. Scan & Verify (`+"`xray`"+`, `+"`verify`"+`):**
  - `+"`nomos xray [path] [--json] [--markdown] [--sarif]`"+` - Zero-init read-only structural complexity, clone, monolith, stub, CWE sink, and SARIF 2.1.0 health scan.
  - `+"`nomos verify [--pr --json] [--check-receipt <path|-> --expect-commit <sha>] [--fixes --json] [--sarif] [--impact]`"+` - Evaluates all %[1]d deterministic gates, seals or verifies offline SHA-256 PR receipts, emits SARIF 2.1.0, and maps 1-hop AST blast radius.
- **2. Branch & Agent Guard (`+"`init`"+`, `+"`status`"+`):**
  - `+"`nomos init [--local] [--shadow] [--ci] [--worktrees]`"+` - Scaffolds Branch Guard (`+"`nomos.yaml`"+`), passive 7-day shadow audits (`+"`--shadow`"+`), brownfield `+"`nomos.baseline.json`"+`, stealth `+"`.git/info/exclude`"+` trials, CI workflows, and agent hooks.
  - `+"`nomos status [--json] [--badge] [--badge-svg]`"+` - Displays Zero-Init, Branch Guard, or worktree posture, Prevented-Entropy Shield Scorecard (7d/30d catches, Mneme deflections, verified commits), shareable Shield badges, and next actions.
- **3. Memory & MCP Plug-In (`+"`mem`"+`, `+"`mcp`"+`):**
  - `+"`nomos mem recall \"<query>\" [-A]`"+` - Searches local or cross-repository verified SQLite lessons.
  - `+"`nomos mcp`"+` - Starts the read-only local Model Context Protocol (MCP) JSON-RPC 2.0 stdio server (`+"`nomos://status`"+`, `+"`nomos://shield`"+`, `+"`nomos://capabilities`"+`).
- **4. Optional Multi-Agent Worktrees (`+"`--worktrees`"+` Mode Only):**
  - `+"`nomos task chore \"<title>\"`"+` | `+"`nomos task start <KEY> --edit`"+` | `+"`nomos task sync <KEY> -m \"<summary>\"`"+`
- **5. Diagnostics & Internal Agent RPCs:**
  - `+"`nomos issue`"+` | `+"`nomos update`"+` | `+"`nomos version`"+`
  - `+"`nomos --help-agent`"+` - Reveals internal agent lifecycle RPCs (`+"`handshake`"+`, `+"`hook`"+`, `+"`directive`"+`, `+"`capabilities`"+`, `+"`physics`"+`, `+"`session`"+`).
`, probes, astCnt, structCnt, rtCnt, secCnt)
}

// VerifyDocSurfaceParity checks root llms.txt byte parity and CAPABILITIES.md count/ID parity against compiled catalog metadata.
// @intent go_ssot_and_json_schema_spec.md
func VerifyDocSurfaceParity(repoRoot string, cat CapabilitiesCatalog) error {
	llmsRaw, err := os.ReadFile(filepath.Join(repoRoot, "llms.txt"))
	if err != nil {
		return fmt.Errorf("read llms.txt: %w", err)
	}
	wantLLMs := RenderCanonicalLLMsTxt(cat)
	if strings.ReplaceAll(string(llmsRaw), "\r\n", "\n") != wantLLMs {
		return fmt.Errorf("llms.txt drifted from RenderCanonicalLLMsTxt(CapabilitiesCatalog)")
	}

	capRaw, err := os.ReadFile(filepath.Join(repoRoot, "CAPABILITIES.md"))
	if err != nil {
		return fmt.Errorf("read CAPABILITIES.md: %w", err)
	}
	capBody := string(capRaw)
	wantSummary := RenderCapabilitiesSummaryLine(cat)
	if !strings.Contains(capBody, wantSummary) {
		return fmt.Errorf("CAPABILITIES.md missing canonical summary clause %q", wantSummary)
	}
	if err := checkCapDocDeprecatedAndMissingIDs(capBody, string(llmsRaw), cat); err != nil {
		return err
	}
	return verifyPage0SchemaAndChannels(repoRoot, capBody)
}

func checkCapDocDeprecatedAndMissingIDs(capBody, llmsBody string, cat CapabilitiesCatalog) error {
	for _, bad := range deprecatedDocSurfaceTokens {
		if strings.Contains(capBody, bad) || strings.Contains(llmsBody, bad) {
			return fmt.Errorf("doc surface contains deprecated token %q", bad)
		}
	}
	for _, item := range cat.Items {
		if item.Type == "engine" || item.Type == "hook" {
			continue
		}
		token := strings.TrimPrefix(strings.TrimPrefix(item.ID, "cli-"), "dir-")
		if !strings.Contains(capBody, token) {
			return fmt.Errorf("CAPABILITIES.md missing compiled %s capability %q", item.Type, item.ID)
		}
	}
	return nil
}

// verifyPage0SchemaAndChannels enforces CAPABILITIES.md parity against nomos.schema.json, ThresholdsConfig, and packaging manifests.
func verifyPage0SchemaAndChannels(repoRoot, capBody string) error {
	if match := staleMinorActionTagRe.FindString(capBody); match != "" {
		return fmt.Errorf("CAPABILITIES.md pins stale action version %q; use floating major tag (e.g. @v4)", match)
	}
	schemaPath := filepath.Join(repoRoot, "nomos.schema.json")
	schemaRaw, err := os.ReadFile(schemaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read nomos.schema.json: %w", err)
	}
	if err := verifyPage0ThresholdCount(capBody); err != nil {
		return err
	}
	if err := verifyPage0SchemaProps(schemaRaw, capBody); err != nil {
		return err
	}
	if err := verifyPage0PackagingManifests(repoRoot, capBody); err != nil {
		return err
	}
	return verifyPackagingAndIntentGateCounts(repoRoot)
}

// verifyPackagingAndIntentGateCounts enforces compiled RegisteredGateCount parity across skills, packaging, and intent specs.
func verifyPackagingAndIntentGateCounts(repoRoot string) error {
	probes := verify.RegisteredGateCount()
	if probes == 42 || probes == 52 {
		return nil
	}
	targets := []string{
		".pre-commit-hooks.yaml",
		"intent/intent.md",
		"skills/nomos/SKILL.md",
		"packaging/vscode/package.json",
		"packaging/vscode/extension.js",
		"packaging/vscode/README.md",
		"packaging/aur/PKGBUILD",
		"packaging/npm/README.md",
		"packaging/pypi/README.md",
	}
	if specPaths, err := filepath.Glob(filepath.Join(repoRoot, "intent", "architecture", "specs", "*.md")); err == nil {
		for _, sp := range specPaths {
			if rel, rErr := filepath.Rel(repoRoot, sp); rErr == nil {
				targets = append(targets, filepath.ToSlash(rel))
			}
		}
	}
	for _, rel := range targets {
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		if m := stalePackagingGateCountRe.FindString(string(raw)); m != "" {
			return fmt.Errorf("%s contains stale gate count %q (compiled=%d)", rel, m, probes)
		}
		if rel == ".pre-commit-hooks.yaml" {
			want := fmt.Sprintf("(%d Gates)", probes)
			if !strings.Contains(string(raw), want) {
				return fmt.Errorf("%s missing compiled gate label %q", rel, want)
			}
		}
		if rel == "packaging/vscode/package.json" {
			want := fmt.Sprintf("(%d DoD Gates)", probes)
			if !strings.Contains(string(raw), want) {
				return fmt.Errorf("%s missing compiled gate label %q", rel, want)
			}
		}
	}
	return verifyPyPILauncherVersionParity(repoRoot)
}

var (
	pyprojectVersionRe = regexp.MustCompile(`(?m)^version\s*=\s*"([^"]+)"`)
	pypiFallbackVerRe  = regexp.MustCompile(`(?m)^FALLBACK_VERSION\s*=\s*"([^"]+)"`)
)

// verifyPyPILauncherVersionParity ensures packaging/pypi FALLBACK_VERSION matches pyproject.toml version.
func verifyPyPILauncherVersionParity(repoRoot string) error {
	pyproj, err := os.ReadFile(filepath.Join(repoRoot, "packaging", "pypi", "pyproject.toml"))
	if err != nil {
		return nil
	}
	initPy, err := os.ReadFile(filepath.Join(repoRoot, "packaging", "pypi", "src", "nomos_cli", "__init__.py"))
	if err != nil {
		return fmt.Errorf("read packaging/pypi/src/nomos_cli/__init__.py: %w", err)
	}
	pm, fm := pyprojectVersionRe.FindSubmatch(pyproj), pypiFallbackVerRe.FindSubmatch(initPy)
	if len(pm) < 2 || len(fm) < 2 || string(pm[1]) != string(fm[1]) {
		return fmt.Errorf("packaging/pypi FALLBACK_VERSION drifted from pyproject.toml version")
	}
	return nil
}

// verifyPage0ThresholdCount checks that CAPABILITIES.md matches the compiled ThresholdsConfig field count.
func verifyPage0ThresholdCount(capBody string) error {
	t := reflect.TypeFor[config.ThresholdsConfig]()
	count := 0
	for i := range t.NumField() {
		if tag := t.Field(i).Tag.Get("yaml"); tag != "" && tag != "-" {
			count++
		}
	}
	want := fmt.Sprintf("%d Statutory Thresholds", count)
	if !strings.Contains(capBody, want) {
		return fmt.Errorf("CAPABILITIES.md missing threshold count phrase %q", want)
	}
	return nil
}

// verifyPage0SchemaProps checks that every object property declared in nomos.schema.json appears in CAPABILITIES.md.
func verifyPage0SchemaProps(schemaRaw []byte, capBody string) error {
	var root map[string]any
	if err := json.Unmarshal(schemaRaw, &root); err != nil {
		return fmt.Errorf("parse nomos.schema.json: %w", err)
	}
	props := make(map[string]struct{})
	collectSchemaPropertyNames(root, props)
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !strings.Contains(capBody, "`"+name+"`") && !strings.Contains(capBody, "."+name+"`") && !strings.Contains(capBody, "`"+name+":") {
			return fmt.Errorf("CAPABILITIES.md missing nomos.schema.json property `%s`", name)
		}
	}
	return nil
}

// collectSchemaPropertyNames recursively extracts property keys from top-level and nested JSON schema objects.
func collectSchemaPropertyNames(node map[string]any, out map[string]struct{}) {
	rawProps, ok := node["properties"].(map[string]any)
	if !ok {
		return
	}
	for name, child := range rawProps {
		out[name] = struct{}{}
		if childMap, ok := child.(map[string]any); ok {
			collectSchemaPropertyNames(childMap, out)
		}
	}
}

// verifyPage0PackagingManifests checks that every packaging channel directory and root distribution manifest is listed in CAPABILITIES.md.
func verifyPage0PackagingManifests(repoRoot, capBody string) error {
	entries, err := os.ReadDir(filepath.Join(repoRoot, "packaging"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read packaging dir: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		token := "packaging/" + entry.Name()
		if !strings.Contains(capBody, token) {
			return fmt.Errorf("CAPABILITIES.md missing packaging channel %q", token)
		}
	}
	manifests := []string{
		"install.sh",
		".goreleaser.yaml",
		"action.yml",
		"skills/nomos/SKILL.md",
		".claude-plugin/plugin.json",
		"server.json",
		"flake.nix",
		"Dockerfile",
		".pre-commit-hooks.yaml",
	}
	for _, rel := range manifests {
		if _, statErr := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(rel))); statErr == nil {
			if !strings.Contains(capBody, rel) {
				return fmt.Errorf("CAPABILITIES.md missing distribution manifest %q", rel)
			}
		}
	}
	return nil
}
