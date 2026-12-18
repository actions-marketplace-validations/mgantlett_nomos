# Changelog

All notable changes to the **Nomos** deterministic engineering substrate (Apache 2.0) are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Precompiled static binaries (`CGO_ENABLED=0`) and SHA-256 `checksums.txt` manifests are published on [GitHub Releases](https://github.com/mgantlett/nomos/releases).

---

## [v4.50.1] - 2026-12-17
> Copilot trustedFolders, tracked `settings.json` handshake guard, OpenCode cwd, and ShellGuard git plumbing; Gofmt, vertical spacing, wrapper-burst, and anti-boilerplate docstrings with greybeard refactoring pass; Polyast delimiter body walker for semicolon-free JS/TS and hoist hookcmd HEAD constant; Calibrate wild-OSS AST gates for Go comma-ok assertions, verification-fixture ASC-UNI-01, OnceLock loop amplification, typing/example stubs, and benign magic strings (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --check --json` (inspect `upgrade_command`, upgrade binary, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx @mgantlett/nomos@4.50.1 xray . --json` or `uvx nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify`, `nomos mem`.

### Verification & Quality Gates (`nomos verify`, `nomos mem`)
- **Enforce gofmt, vertical spacing, wrapper-burst, and anti-boilerplate docstrings with greybeard refactoring pass (`INT-2750`, `SUB-4725`)**: Enforce gofmt, vertical decl spacing, Go wrapper-burst, and anti-boilerplate docstrings with greybeard cleanup.
- **Harden polyast delimiter body walker for semicolon-free JS/TS and hoist hookcmd HEAD constant (`SUB-4709`)**: Parse semicolon-free JS/TS and default-object signatures via body delimiter walker and hoist hookcmd HEAD constant.
- **Calibrate wild-OSS AST gates for Go comma-ok assertions, verification-fixture ASC-UNI-01, OnceLock loop amplification, typing/example stubs, and benign magic strings (`SUB-4715`)**: Calibrate Go comma-ok assertions, verification-fixture ASC-UNI-01, OnceLock regex amplification, typing/example stubs, and benign magic strings.
- **Close WalkTargetFiles container fail-open and AntiShim test-file gap, fix Day-0 Go/JVM/C++ toolchains, and calibrate Kotlin/Java/C++ AST sensors (`SUB-4723`)**.
- **Polish Ruby single-line method AST, Java SuppressWarnings magic strings, and Windows JAVA_HOME detection (`SUB-4724`)**: Recognize single-line parenthesized Ruby methods, ignore Java SuppressWarnings magic strings, and check Windows java.exe in JAVA_HOME.

### Release & Packaging (`nomos verify`)
- **Skip ~/.copilot creation when Copilot CLI is absent and set USERPROFILE in CLI tests (`SUB-4727`)**: Skip ~/.copilot creation when Copilot CLI is absent and isolate USERPROFILE in CLI tests.
- **Harden Copilot trustedFolders, tracked `settings.json` handshake guard, OpenCode cwd, and ShellGuard git plumbing (`INT-2747`, `SUB-4713`)**: Register Copilot trustedFolders, guard tracked `settings.json` on handshake, reject root cwd fallback, and block git plumbing ref forging.
- **Retry concurrent auto-key collisions, trust Copilot on handshake, block git ref-rewrite bypasses, and refine string-find loop checks (`SUB-4718`)**.

---

## [v4.50.0] - 2026-12-16

> Ring 1 AgentIngressSafetyGate across all 8 coding agents with Day-0 SHA-256 baseline pinning; Ring 2 PreToolUse Control-Plane Self-Escalation Lock across Branch Guard and Worktrees; Ring 3 git-ingress post-merge/post-checkout quarantine hook and Ring 4 SessionStart IFC taint; ASC-INS-01 covert markdown loader scanner and non-Grade-A X-Ray supply-chain score weighting (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --check --json` (inspect `upgrade_command`, upgrade binary, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx @mgantlett/nomos@4.50.0 xray . --json` or `uvx nomos-cli xray . --json`.
- **Active Surfaces**: `nomos cli`, `nomos verify`, `capbac`, `workspace`, `nomos task`.

### Verification & Quality Gates (`nomos verify`, `nomos cli`, `capbac`)
- **Implement Ring 1 AgentIngressSafetyGate in `xray`/`verify` and Day-0 baseline SHA-256 pinning (`INT-2726`, `SUB-4683`)**: Detect unpinned 8-agent hooks, `folderOpen` tasks, devcontainer `initializeCommand`, OpenCode plugins, `BASE_URL`/`apiKeyHelper` redirects, `autoApprove` bypasses, `.gitmodules` CR traps, `PromptPwnd` workflows, and BiDi/Tag/GlassWorm Unicode stealth.
- **Add `ASC-INS-01` covert instruction payload scanner, `xray` ingress score weighting, and Windows red-team path fix (`INT-2731`, `SUB-4693`)**: `ASC-INS-01` catches visible and HTML-comment covert shell loaders in agent instruction files, `AgentIngressIssues` penalizes `XrayReport` `HangoverScore`, and Windows CI test compilation passes.
- **Harden 4-ring supply-chain evasions, D-14 symlink root anchor, and 19-vector cleanroom red-team suite (`SUB-4688`)**: Added pure-Go JSONC comment stripping, `.mcp.json` `headersHelper` inspection, workspace-root symlink scan anchoring, mixed-case/inline-interpreter control-plane shell locks, and `GIT_DIR` scrubbing in Git ingress hooks.
- **Refine UTR-51 emoji sequences and bundled-asset exclusions (`SUB-4687`)**: Refine UTR-51 emoji sequences and bundled-asset exclusions in `ASC-UNI-01`.
- **Raise Go toolchain coverage timeout to 240s and parallelize 19-vector red-team suite (`INT-2733`, `SUB-4695`)**.

### Configuration & Workspace (`workspace`, `nomos task`)
- **Implement Ring 2 PreToolUse Control-Plane Self-Escalation Lock across Branch Guard and Worktrees (`INT-2727`, `SUB-4684`)**: Default to `ask` in Branch Guard mode (`strict_mode: false`) and hard `deny` in `strict_mode: true` and `SUB-*` worktrees across native file tools and shell redirects.
- **Implement Ring 3 `git-ingress` `post-merge`/`post-checkout` quarantine hook and Ring 4 `SessionStart` taint (`INT-2728`, `SUB-4685`)**: Install `.user`-preserving `post-merge` and `post-checkout` hooks in `nomos init` / `EnsureHooksInstalled` and execute diff-scoped `git-ingress` checks with opt-in quarantine mode.
- **Skip POSIX exec-bit check in `hookMatches` on Windows and harden `feat` commit-prefix classification (`SUB-4702`)**: Keep `EnsureHooksInstalled` idempotent on Windows NTFS and auto-downgrade mislabeled `feat(...)` prefixes on test-only or timeout-maintenance diffs.

### CLI, Distribution & Hooks (`nomos cli`)
- **Auto-write `nomos.baseline.json` on Day-0 init when pre-existing agent configs need SHA-256 pinning (`SUB-4690`)**: Auto-write Day-0 `nomos.baseline.json` when pre-existing agent manifests require SHA-256 pinning.
- **Use non-piped download fallback in `skills/nomos/SKILL.md` and remove Foundry domain literal from core scanner (`INT-2735`, `SUB-4698`)**.

---

## [v4.49.1] - 2026-12-16

> Stage nomos.exe binary for Windows parallel cleanroom tests (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --check --json` (inspect `upgrade_command`, upgrade binary, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx @mgantlett/nomos@4.49.1 xray . --json` or `uvx nomos-cli xray . --json`.
- **Active Surfaces**: `nomos cli`.

### CLI, Distribution & Hooks (`nomos cli`)
- **Stage nomos.exe binary for Windows parallel cleanroom tests (`SUB-4678`)**.

---

## [v4.49.0] - 2026-12-16

> Local Multi-Agent Discipline Scorecard, Shareable Bake-Off Card, and Marketplace Action Packaging; Turnkey Polyglot Schema and Route Boundary Parity Presets (Law 4 Out-of-the-Box); Zero-LLM Dependency Mass and Slopsquatting Supply-Chain Gate; 7-Day Passive Shadow Audit Mode (nomos init --shadow) and Bleed-Rate Digest (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --check --json` (inspect `upgrade_command`, upgrade binary, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx @mgantlett/nomos@4.49.0 xray . --json` or `uvx nomos-cli xray . --json`.
- **Active Surfaces**: `intent/architecture/specs/`, `nomos cli`, `nomos handshake`, `.github/workflows/ci.yaml`, `nomos verify`.

### Intent & Specifications (`README.md`, `intent/architecture/specs/`)
- **Canonicalize versionless blueprint SSoT and surface Architecture Blueprint in README (`INT-2703`)**: Replace versioned `nomos_hero_blueprint_v1_5`.jpg with canonical v1.6 versionless intent/assets/nomos_hero_blueprint.jpg, pull the embedded blueprint diagram out of the collapsed details block under an Architecture Blueprint heading, and link line 83 directly to #architecture-blueprint.
- **Align remaining 42-gate prose in worktree, lifecycle, and polyglot specs to 58 gates (`INT-2694`)**: Aligned remaining 42-gate prose across `nomos_hermetic_worktree_spec.md`, `task_lifecycle_cli_spec.md`, and `polyglot_ast_gate_spec.md` to 58 gates.

### CLI, Distribution & Hooks (`nomos cli`, `nomos handshake`, `.github/workflows/ci.yaml`)
- **Harden Day-0 onboarding hooks, stealth tracking, trunk bootstrap, and forge-aware CI (`INT-2720`, `SUB-4665`)**: Harden Day-0 onboarding: honor repo-local core.hooksPath and chain pre-existing .user hooks, preserve Git-tracked `AGENTS.md` and `CLAUDE.md` cleanly in --local stealth mode, allow one-time Day-0 Branch Guard governance bootstrap commits on trunk, auto-detect GitHub vs GitLab remotes in nomos init --ci using mgantlett/nomos@v4, and surface 8-agent hook wiring plus open-IDE reload guidance.
- **Surface Governance Effectiveness across Handshake, Task Sync Git Notes, MCP, GitHub Action Outputs, Shield Badges, and Docs (`INT-2715`, `SUB-4658`)**: Surface Governance Effectiveness across Handshake, Task Sync Git Notes, MCP, GitHub Action outputs, Shield badges, and docs. Populated HandshakeEvent.Shield and rendered Shield Posture in nomos handshake and compact SessionStart banner; sealed PreTrunkCatches and MnemeDeflections into ReleaseNotePayload Git Notes on nomos task sync with pre-trunk save banner and stateless CI Git Note fallback in BuildPRProofReceipt; exposed nomos://shield MCP resource and `nomos_status` shield schema; added --badge and --badge-svg to nomos status; exported verdict, gates-passed, gates-total, debt-delta, pre-review-catches, and receipt-sha256 in `action.yml`; synced RenderCanonicalLLMsTxt, llms.txt, and `README.md`.
- **Fix relative FindRepoRoot resolution and auto-promote unblocked BLOCKED tasks on sync (`SUB-4633`)**: Fix relative FindRepoRoot resolution, ResolveRepoProject parent-dir handling, auto-promote unblocked BLOCKED tasks on task sync, and warn on non-terminal twins during task abort.
- **Add v4.48 cleanroom downstream E2E suites and packaging parity guards (`SUB-4628`)**: Close downstream E2E coverage gaps for v4.48 receipt checks, fast flags, extensibility, IFC, i18n, HotScopeReflex, git-ref coordination, batch DAG, session export, and packaging parity.
- **Align Layer 0 Law 3 Branch Guard, bijective package table, and interproc spec mapping (`INT-2696`, `SUB-4625`)**: Add TestLayer0CharterMapsAllCompiledPackages so newly created substrate packages fail closed until mapped in `intent/intent.md` and refresh INT-2696 SpecDigests.

### Verification & Quality Gates (`nomos verify`)
- **Enforce callee-to-caller net-new blast radius across inter-procedural physics gates (`SUB-4674`)**.
- **Turnkey Polyglot Schema and Route Boundary Parity Presets (Law 4 Out-of-the-Box) (`INT-2711`, `SUB-4654`)**: Support declarative polyglot boundary presets in `nomos.yaml` and `nomos.schema.json`.

### Configuration & Workspace (`nomos.yaml`, `nomos verify`)
- **Zero-LLM Dependency Mass and Slopsquatting Supply-Chain Gate (`INT-2710`, `SUB-4653`)**: Implement Zero-LLM Dependency Mass and Slopsquatting Supply-Chain Gate (governance.boundary.dependency_policy). Added DependencyPolicyConfig SSoT with `nomos.schema.json` and `CAPABILITIES.md` parity; wired offline polyglot manifest diff parsers (go.mod, `package.json`, pyproject.toml, requirements*.txt, Cargo.toml), net-new dependency budgets, version-pinning checks, lockfile churn ceilings, Damerau-Levenshtein slopsquatting and placeholder radar with `trusted_packages` exemptions, offline SPDX license allowlists, and worktree config downgrade tamper protection with `TC-DEP-01..04` tests.

### Task, Memory & Session (`nomos mem`, `nomos cli`, `session`)
- **Batch failed gate shield telemetry inserts via `json_each` SQL (`INT-2719`, `SUB-4663`)**: Batch failed gate shield telemetry inserts in one `json_each` SQL statement outside the gate result loop.
- **Local Multi-Agent Discipline Scorecard, Shareable Bake-Off Card, and Marketplace Action Packaging (`INT-2712`, `SUB-4655`)**: Emit deterministic per-agent first-pass yield and shim interception scorecards in terminal, JSON, and SVG formats.
- **Governance Effectiveness and Prevented-Entropy Ledger across Status and PR Proofs (`INT-2708`, `SUB-4651`)**: Surface Governance Effectiveness and Prevented-Entropy Ledger across worktrees and PR proofs. Extended ShieldSummary in `substrate/src/nomos/modules/mem/shield.go` with BlockedLast30Days, MnemeDeflections, ShieldCategoryMnemeDeflection, and ClassifyGateShieldCategory; wired worktree hook denies, Mneme first-pass pitfall deflections, verify branch attribution, and task-sync verified release recording across hookcmd, `cmd_verify.go`, and `root.go`; populated and rendered Shield Score in worktree nomos status (inspectcmd); added PreReviewCatches to PRProofReceipt, FormatPRProofMarkdown, and RenderPRProofTerminal with offline receipt.Verify SHA-256 parity.

### Release & Packaging (`nomos init`, `nomos hook`, `README.md`)
- **Format scaffolded `.opencode/plugins/nomos.ts` template to satisfy `horizontal_packing` gate (`INT-2724`, `SUB-4672`)**: Format scaffolded `.opencode/plugins/nomos.ts` to pass `horizontal_packing` gate.
- **Check .github/workflows in CI forge detection so Copilot hooks do not trigger GitHub Actions on GitLab repos (`SUB-4671`)**: Check .github/workflows in CI forge auto-detection.
- **Align 8-agent --agents i18n help and `CAPABILITIES.md` Day-0 init docs (`SUB-4667`)**: Align 8-agent --agents i18n catalog descriptions and update `CAPABILITIES.md` for Day-0 onboarding hooks, stealth tracked-file safety, forge-aware CI, and status badge flags.
- **7-Day Passive Shadow Audit Mode (nomos init --shadow) and Bleed-Rate Digest (`INT-2709`, `SUB-4652`)**: Implement 7-Day Passive Shadow Audit Mode (nomos init --shadow) and 7-Day Bleed-Rate Digest. Added BoundaryConfig.ShadowMode and `nomos.schema.json` / `CAPABILITIES.md` / llms.txt parity; wired --shadow scaffolding, validation, and 1-command promotion via plain nomos init; added non-blocking counterfactual `shield_events` recording across PreToolUse Branch Guard, Stop hook, and Git pre-commit hooks while preserving fail-closed tamper and credential airlocks; added ShadowMode and 7-Day Bleed Rate digest in nomos status with `TC-SHADOW-01..03` unit tests.
- **Parse Copilot CLI `tool_result` and file_text/new_str hook payloads (`SUB-4645`)**: Parse Copilot CLI `tool_result`.text_result_for_llm, `file_text`, and `new_str` payloads.
- **Canonicalize symlinks and Windows 8.3 paths in runbook confinement (`SUB-4637`)**: Resolve macOS /var -> /private/var symlink and Windows 8.3 short-path mismatches against git top-level roots in readConfinedRunbook while blocking internal symlink escapes.
- **Align VS Code, AUR, npm, PyPI, and `SKILL.md` (`INT-2692`, `SUB-4623`)**: Update 42-gate labels across VS Code extension, AUR PKGBUILD, npm/PyPI READMEs, and `SKILL.md` to 58 gates and enforce packaging/charter gate-count parity in VerifyDocSurfaceParity.
- **Align Page 0 `CAPABILITIES.md` with v4.48.0 and enforce live CLI/schema/channel parity (`SUB-4621`)**: Aligned Page 0 `CAPABILITIES.md` with v4.48.0 (5-block 10/6 CLI split, 18 task subcommands, verify/xray flags, 8 hook harnesses, full `nomos.schema.json` keys, 13 distribution channels) and added live Cobra/schema/channel parity tests.
- **Align 58-gate count across root manifests (`SUB-4613`)**: Align stale 42-gate counts to 58 across root `action.yml`, CITATION.cff, `context7.json`, and flake.nix.

---

## [v4.48.0] - 2026-12-15

> Organize 5-block root help with visible mcp, Zero-Init status card, task hint, and llms.txt parity; Add zero-dep substrate/pkg/receipt verifier and verify --check-receipt; Add diff-ratcheted horizontal-packing readability sensor to `cognitive_debt` and FastFileRadar; Reframe README (en/pl/pt-BR) around 5 composable building blocks and downstream plug-in contracts (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --check --json` (inspect `upgrade_command`, upgrade binary, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx @mgantlett/nomos@4.48.0 xray . --json` or `uvx nomos-cli xray . --json`.
- **Active Surfaces**: `nomos cli`, `nomos verify`, `nomos mem`, `session`.

### Intent & Specifications (`README.md`)
- **Reframe README (en/pl/pt-BR) around 5 composable building blocks and downstream plug-in contracts (`INT-2678`)**: `README.md`, `README.pl.md`, and `README.pt-BR.md` present the 5 building blocks, downstream JSON/MCP/pkg/receipt contracts, 58-gate parity, and pass `TC-REL-012` and nomos verify 58/58.
- **Document portable nomos verify --pr [--json] external task-board receipts in README (`INT-2675`)**: Surface portable nomos verify --pr [--json] external task-board receipts.

### CLI, Distribution & Hooks (`nomos cli`, `README.md`)
- **Set local git author config in `cmd_verify_receipt_test` for CI runners (`SUB-4596`)**: Set repo-local git author identity in `cmd_verify_receipt_test`.
- **Harden open-core agent setup prompts and remove npx auto-confirm flags (`SUB-4592`)**: Align open-core READMEs, llms.txt SSoT, `CAPABILITIES.md`, `SKILL.md`, and npm wrapper docs with security-conscious agent onboarding by removing auto-confirm npx --yes flags and requiring human approval before nomos init mutates repository hooks.
- **Organize 5-block root help with visible mcp, Zero-Init status card, task hint, and llms.txt parity (`INT-2677`, `SUB-4587`)**: 5-block nomos --help with visible mcp, Zero-Init status card, non-worktree task hint, 3-locale i18n & llms.txt parity.

### Verification & Quality Gates (`nomos verify`)
- **Add diff-ratcheted horizontal-packing readability sensor to `cognitive_debt` and FastFileRadar (`INT-2674`, `SUB-4584`)**: Enforce 5 horizontal-packing rules on net-new/modified non-test lines across Go, polyglot code, Svelte, and CSS in CognitiveDebtGate and FastFileRadar.

### Task, Memory & Session (`nomos mem`, `nomos verify`)
- **Deduplicate open-core hotspot helpers for package headroom (`SUB-4571`)**.

### Release & Packaging (`session`)
- **Surface magic-string and taxonomy debt in X-Ray hotspots and deduplicate session literals to 0 debt (`INT-2681`, `SUB-4597`)**: Attach magic-string and taxonomy clusters to XrayHotspot.Reasons and deduplicate session literals so nomos xray scores 0/100.
- **Add zero-dep substrate/pkg/receipt verifier and verify --check-receipt (`INT-2676`, `SUB-4586`)**: Pure-stdlib substrate/pkg/receipt verifier and nomos verify --check-receipt [--expect-commit].
- **Enforce orphan CSS reachability and 1200-LOC stylesheet ceiling in polygate (`INT-2669`, `SUB-4578`)**: Enforce orphan CSS reachability and 1200-LOC stylesheet ceiling.

---

## [v4.47.0] - 2026-12-14

> Open-Core executable runbook drift verifier and Pareto autotuning ratchet; Chronological session dialogue, subagent role linking, tool outputs, and configurable event limit; Add `threshold_overrides`, `probe_severities`, `custom_gates`, and plugin protocol v1; Align README Hero Terminal SVG with Austere CLI Typography (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `intent/`, `intent/architecture/specs/`, `nomos cli`, `nomos verify`, `nomos.yaml`.

### Intent & Specifications (`intent/`, `README.md`, `intent/architecture/specs/`)
- **Align README Hero Terminal SVG with Austere CLI Typography (`INT-2666`)**: Removed the 5-stop hot-pink `#f472b6` title gradient (`brandTitleGrad`), 4-stop purple `horizonRule` gradients, and `#c084fc` radial glow.
- **Promote animated blinking Nomos owl emblem to README masthead (`INT-2652`)**: Adopt the 24fps 8-bit alpha animated Nomos cybernetic owl emblem on the README masthead for crisp light and dark theme rendering while retaining `nomos_logo`.png.
- **Document ERR_DRIFTED_REFERENCE, ERR_CORRECTNESS_GATE_FAILED, and ERR_NO_PARETO_GAIN in Section 4.23 (`INT-2640`)**: Section 4.23 cites ERR_DRIFTED_REFERENCE, ERR_CORRECTNESS_GATE_FAILED, and ERR_NO_PARETO_GAIN; `NCTE-100` lint and 58/58 gates pass.
- **Replace merged README crest with Z2 Nomos icon and transparent SophiaLabs footer glyph (`INT-2630`)**.
- **Add ThresholdOverrideRule and CustomGateConfig Go struct blocks to SSoT spec (`INT-2618`)**: Add ThresholdOverrideRule and CustomGateConfig Go SSoT struct blocks.
- **Mirror ThresholdOverrides, ProbeSeverities, CustomGates, AllowedPlugins, and PatternProperties in SSoT specs (`INT-2616`)**.

### CLI, Distribution & Hooks (`nomos cli`)
- **Report Boundary-Suppressed Plugins Clearly in EnrichMissingPluginError (`SUB-4565`)**: Improved `EnrichMissingPluginError` in `substrate/cli/root.go` and `substrate/cli/help_render.go` so invoking an external plugin command suppressed by the active repository's `nomos.yaml` (`governance.boundary.prohibited_commands` or `allowed_plugins`) reports the boundary policy suppression explicitly instead of suggesting the plugin binary is missing from `PATH`.
- **Refine CLI Lipgloss Theme to Austere Systems Typography (`SUB-4563`)**: Replaced per-character RGB hero and divider gradients in `RenderBrandTitle` and `UiRule` with flat bold high-contrast headers (`UiHeaderStyle`) and a single muted slate hairline (`UiRuleStyle`).
- **Filter Windows plugins to executable extensions and fix cross-OS plugin shims (`SUB-4545`)**: Windows plugin discovery restricts to .exe/.cmd/.bat and TestPluginDiscoveryWithAllowlistAndProtocolEnv passes on Windows and Unix.

### Verification & Quality Gates (`nomos verify`)
- **Implement Open-Core executable runbook drift verifier and Pareto autotuning ratchet (`INT-2639`, `SUB-4525`)**: Go test ./src/nomos/modules/empiricallab/... ./cli/... passes, `TC-LAB-RUNBOOK-01` and `TC-LAB-AUTOTUNE-01` are verified, and 58/58 Open-Core gates pass.

### Configuration & Workspace (`nomos.yaml`, `README.md`)
- **Add `threshold_overrides`, `probe_severities`, `custom_gates`, and plugin protocol v1 (`INT-2615`, `SUB-4487`)**.

### Task, Memory & Session (`session`)
- **Chronological session dialogue, subagent role linking, tool outputs, and configurable event limit (`INT-2625`, `SUB-4501`)**: Sort session events chronologically including MODEL_REPLY and tool outputs, link `invoke_subagent` conversationId+Role deterministically, align turn counts, and expose GetSessionDetailWithOptions.

### Release & Packaging
- **Align Official MCP Registry `server.json` description with 58 DoD gates (`SUB-4519`)**.
- **Update VS Code extension icon to Z2 macro visor N1 owl (`SUB-4508`)**.

---

## [v4.46.1] - 2026-12-11

> Parallelize polyglot Software Physics corpus passes and add O(1) regex pre-guards; Use standalone high-contrast N1 owl head for VS Code extension icon; Size up merged SophiaLabs-Nomos crest header in README; Revert unpushed v4.46.1 pin prep and scope SinkEffect union to equal-hop ties (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify`.

### Intent & Specifications (`README.md`)
- **Size up merged SophiaLabs-Nomos crest header in README (`INT-2603`)**: Size up merged SophiaLabs-Nomos crest header to 56px.
- **Promote merged SophiaLabs-Nomos crest to `nomos_logo`.png and README header (`INT-2600`)**: Restore merged SophiaLabs-Nomos crest at top of README and `nomos_logo`.png.

### Verification & Quality Gates (`nomos verify`, `CHANGELOG.md`, `README.md`)
- **Revert unpushed v4.46.1 pin prep and scope SinkEffect union to equal-hop ties (`INT-2611`, `SUB-4481`)**: Scope SinkEffect union to equal-hop ties and restore v4.46.0 pin baseline.
- **Make interproc call-effect propagation deterministic and cap partial X-Ray coverage at 99% (`SUB-4476`)**.
- **Parallelize polyglot Software Physics corpus passes and add O(1) regex pre-guards (`SUB-4475`)**.

### Release & Packaging
- **Use standalone high-contrast N1 owl head for VS Code extension icon (`SUB-4456`)**: Use standalone high-contrast N1 owl head for VS Code icon.
- **Sync merged SophiaLabs-Nomos crest into VS Code extension icon (`SUB-4453`)**.

---

## [v4.46.0] - 2026-12-11

> Promote 52 -> 58 pure-Go probes with 6 12-language 3rd-order inter-procedural physics engines; Sync machined owl icon into VS Code extension media; Align machined owl brand mark and 58-probe v1.5 hero blueprint in intent assets; Exempt async fan-out, deadline/turn loops, and CIDR checks in `loop_amplification` (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify`.

### Intent & Specifications
- **Align machined owl brand mark and 58-probe v1.5 hero blueprint in intent assets (`INT-2598`)**: Align machined owl brand mark, unified emblem, and 58-probe hero blueprint.

### Verification & Quality Gates (`nomos verify`, `README.md`)
- **Promote 52 -> 58 pure-Go probes with 6 12-language 3rd-order inter-procedural physics engines (`INT-2591`, `SUB-4433`)**: Implement verify/interproc 6 probes across 12 languages, register 58/58 gates, wire xray + baseline, pass 58/58 DoD gates and 0/100 Grade A.
- **Exempt async fan-out, deadline/turn loops, and CIDR checks in `loop_amplification` (`INT-2579`, `SUB-4413`)**: ScanCorpusLoopAmplifications exempts goroutine/Promise fan-out, Go deadline and causal turn loops, and O(1) CIDR Contains(ip).
- **Require non-empty SQL args on Query() and exempt daemon ticker and retry loops in `loop_amplification` (`INT-2578`, `SUB-4411`)**: 0-arg url.Query() and daemon/retry loops exempt while preserving all 12-language SQL/HTTP/regex/quadratic tests and 52/52 gates.
- **Refine JS/TS string lookup, toggle-flag state entropy, baseline exclude, SvelteKit/Vite roots, and hexagonal dark-matter mediation (`INT-2574`, `SUB-4406`)**: Refine loop string receivers, 2-token lifecycle poles, baseline exclude, SvelteKit/Vite roots, and hexagonal dark-matter mediation.

### Release & Packaging
- **Sync machined owl icon into VS Code extension media (`SUB-4448`)**: Sync machined owl icon into VS Code extension packaging.
- **Recognize custom WebSocket frame reader loops as event pumps (`SUB-4442`)**.
- **Calibrate WaitGroup disjoint slots, URL.Query args, and select event loops (`SUB-4439`)**: Calibrate WaitGroup disjoint slots, Query handles, polyglot callback depth, and read-vs-webhook loop I/O.
- **Preserve `temporal_compat` contracts across subpackage mitosis and subdir xray (`SUB-4425`)**: Subpackage relocation of `wire_dto`, `cli_flag`, and `sqlite_schema` contracts produces 0 false positives and subdir xray resolves git root cleanly while genuine removals still fail closed.

---

## [v4.45.0] - 2026-12-10

> `stability_gradient`, local Git-tag `temporal_compat`, Dark Matter X-Ray, CapBAC pacing, and Mneme pruning; Align `README.md` to 52 probes and Software Physics X-Ray signals; Add PHP test suffixes to scope oracle and deterministic 12-language doc parity guard; Align 12-language PHP parity and pure-Go polyast across specs and open-core docs (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `intent/`, `nomos verify`, `nomos task`, `nomos cli`.

### Intent & Specifications (`intent/`, `README.md`)
- **Align 12-language PHP parity and pure-Go polyast across specs and open-core docs (`INT-2530`)**: All nomos intent specs and root open-core docs reflect 12-language PHP parity and pure-Go polyast with zero 11-language or Tree-sitter drift.

### Verification & Quality Gates (`nomos verify`, `README.md`)
- **Fix verify --range trunk diff scoping and diff-scoped net-new physics ratchet (`INT-2570`, `SUB-4397`)**: Honors CommitRange in ResolveDiffScope on trunk baseline, ratchets pre-existing physics findings on diff-scoped runs, renames all 16 wave/unstuffed/v424 files to permanent domain names, and detects temporal plan-wave/part/ext shard filenames across 12 languages.
- **Implement `stability_gradient`, local Git-tag `temporal_compat`, Dark Matter X-Ray, CapBAC pacing, and Mneme pruning (`INT-2554`, `SUB-4369`)**: Completes Open-Core Software Physics Wave 2B by adding 12-language `stability_gradient` and local Git `temporal_compat` gates (52 total probes), <2s historical Git co-change Dark Matter in xray/physics/radar, single-seat CapBAC high-FanIn bedrock verification pacing, open-core Mneme dead-path axiom auto-pruning, and fixing the `flow_causality` stdout.write false positive across npm/pypi wrappers.
- **Implement 12-language `flow_causality` and `error_conservation` bulkhead gates (`INT-2553`, `SUB-4368`)**: Implement first-class 12-language `flow_causality` and `error_conservation` gates in polyast, astdebt, xray, and `gates_architecture.go` (50 clean 1:1 probes across the 21 Cells), plus automatic Crown-to-Leaf Spine-vs-Leaf bulkhead verification and optional bulkhead: true schema parity in `nomos.yaml` and `nomos.schema.json`.
- **Implement 12-language `loop_amplification` and `state_entropy` gates across polyast and xray (`INT-2552`, `SUB-4367`)**: Implement first-class `loop_amplification` (`cell_1_1`) and `state_entropy` (`cell_4_1`) gates across all 12 supported polyast languages with transitive call-graph loop sink resolution, structural boolean+nullable state-soup analysis, Day-0 brownfield ratchets, fast-file radar integration, and <2s nomos xray diagnostics.
- **Un-stuff `cwe_sinks`, `package_mass`, `structural_clones`, and `design_slop` into first-class probes (`INT-2551`, `SUB-4366`)**: Promote `cwe_sinks`, `package_mass`, `structural_clones`, and `design_slop` out of secret, `max_file_loc`, and `cognitive_debt` into first-class registered gates inside `matrix.go` and `pipeline.go` (46 clean 1:1 probes across the 21 Cells), align IPLeakGate Law 5 metadata, and replace hardcoded 42-gate count strings across CLI/TUI/templates/docs with dynamic RegisteredGateCount().

### Task, Memory & Session (`nomos task`, `nomos cli`, `nomos verify`)
- **Add PHP test suffixes to scope oracle and deterministic 12-language doc parity guard (`SUB-4339`)**: Scope_oracle recognizes *Test.php and *_test.php, substrate comments reflect 12 languages, and contract tests fail closed on 11-language or Tree-sitter doc drift.

### Release & Packaging (`README.md`)
- **Align `README.md` to 52 probes and Software Physics X-Ray signals (`SUB-4384`)**: Updates `README.md` 21-cell probe matrix and active DoD gate counts from 42 to 52 and documents Software Physics X-Ray signals while preserving historical benchmark citations.
- **Render Physics Signals in Gen2 CLI xray terminal output (`SUB-4375`)**: Aligns Gen2 Lipgloss CLI xray output with xray.FormatTerminal so loop amplification, state entropy, flow causality, error conservation, inverted gravity, temporal drift, and dark matter signals appear directly in terminal runs.
- **Refine Go hybrid topology, documented error discards, and never-coverage precision (`SUB-4352`)**.

---

## [v4.44.0] - 2026-12-08

> 12-language PHP parity, JS AST spans, unified reachability, and X-Ray coverage guard; SafeGitCommand and PreToolUse git boundaries; Guard container-sandbox PreToolUse against prompt-argv self-SIGKILL; Add ratcheted CWE backdoor sinks and entrypoint reachability (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify`, `workspace`, `nomos cli`.

### Verification & Quality Gates (`nomos verify`)
- **12-language PHP parity, JS AST spans, unified reachability, and X-Ray coverage guard (`INT-2527`, `SUB-4329`)**: 42/42 nomos verify gates pass and PHP+JS Roundcube-shaped + Elixir unsupported-primary parity tests pass.
- **Honor governance excludes for CWE sink checks in SecretGate (`SUB-4322`)**: Skip ScanRatchetedCWELeaks on governance.quality_gates.exclude paths and compiled static bundles in SecretGate while preserving full-tree credential token scanning.
- **Add ratcheted CWE backdoor sinks and entrypoint reachability (`INT-2522`, `SUB-4317`)**: DetectPolyglotCWESinks and ScanRatchetedCWELeaks flag net-new CWE-295 disabled TLS, CWE-78 dynamic shell interpolation, and CWE-522 direct host credential-store reads across Go, Python, JS/TS, and Rust with 0 false positives on Nomos itself.

### Configuration & Workspace (`workspace`)
- **Allow actions/checkout v6 /github/runner_temp credential include (`SUB-4323`)**: Permit actions/checkout@v6 Linux container mount alias /github/runner_temp/git-credentials-*.config when RUNNER_TEMP is active while keeping external git config includes fail-closed.
- **Validate bare git repos via structure and core.bare config (`SUB-4321`)**: Allow SafeGitCommand bare-repo queries on non-*.git directories initialized via git init --bare when objects/pack, refs/heads, refs/tags, and core.bare=true are verified without core.worktree, while rejecting planted worktree traps.
- **Allow runner temp git credentials include and align xray UI (`INT-2523`, `SUB-4319`)**: Permit actions/checkout RUNNER_TEMP git-credentials-*.config includes while keeping external include confinement fail-closed, and surface Xray entrypoint-to-sink reachability across TUI, MCP App, SARIF, and VS Code.
- **Harden SafeGitCommand and PreToolUse git boundaries (`INT-2521`, `SUB-4316`)**: SafeGitCommand pins core.fsmonitor=false and diff.external=, pins core.hooksPath=/dev/null on non-lifecycle subcommands, neutralizes repo-local filter.*/diff.*/sshCommand/gitProxy/credential.helper across confined [include] files up to depth 4, and appends --no-ext-diff --no-textconv on diff/diff-tree/log/show.

### Release & Packaging (`nomos cli`, `README.md`)
- **Guard container-sandbox PreToolUse against prompt-argv self-SIGKILL (`INT-2526`, `SUB-4326`)**.
- **Clear magic-string clusters and embedded .tmpl dust false positive (`INT-2520`, `SUB-4313`)**: Extract subTaskKeyPrefix in intentlint, add isStr type guard in `nomos.ts.tmpl`, ignore JS typeof primitives in magic-string scan, and treat embedded .tmpl scaffolds as standalone entrypoints.
- **Replace Shields.io pills with repo-local SVG badges (`SUB-4311`)**: Replace all 4 Shields.io pills in `README.md` with repo-local .github/badges/*.svg files to eliminate GitHub Camo and Shields.io outages.

---

## [v4.43.0] - 2026-12-07
> Add Brazilian Portuguese (pt-br) open-core localization; Fix polyast TS/Svelte wrapped header statement bleed, non-Go range verify skip, and EDIT verify receipt caching; Switch Page 0 Mermaid topology to 4-row flowchart TB with subgraph-level links; Open-core i18n substrate, locale config, I18nParity check, and Polish (pl) Day-0 localization (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify`, `nomos cli`, `nomos.yaml`.

### Intent & Specifications
- **Switch Page 0 Mermaid topology to 4-row flowchart TB with subgraph-level links (`INT-2510`)**.
- **Redesign Page 0 Mermaid topology into aligned 4-column flowchart LR (`INT-2508`)**.
- **Define open-core multi-language i18n contract and Polish technical glossary (`INT-2482`)**: Define open-core locale contract and Polish technical glossary SSoT.

### Verification & Quality Gates (`nomos verify`, `nomos cli`)
- **Fix polyast TS/Svelte wrapped header statement bleed, non-Go range verify skip, and EDIT verify receipt caching (`SUB-4295`)**: Fix polyast TS/Svelte statement bleed into JSDoc headers, skip Go suite on non-Go/attested --range pushes, and persist passing EDIT-phase verify receipts.
- **Add `single_line_boolean_golf` anti-Goodhart delta check (`INT-2495`, `SUB-4261`)**.
- **Surface net-new cross-file `phantom_wire_key` collisions introduced by new Go JSON tags in diff scope (`SUB-4219`)**: Surface cross-file `phantom_wire_key` collisions from new Go JSON tags and isolate NOMOS_PLUGINS_ROOT in doc parity test.

### Release & Packaging (`README.md`, `nomos.yaml`, `nomos cli`)
- **Decompose resolveLocalBinary in packaging/vscode/lib/binary.js below max cyclomatic complexity (`SUB-4299`)**: Decompose resolveLocalBinary into focused helpers so full-repo release verification passes 42/42.
- **Add accountability-over-turn-1-speed trade-off note to README (`SUB-4294`)**: Add accountability-over-turn-1-speed trade-off callout under 3-Step Tonight Ramp in README.
- **Lead agent setup with zero-pipe launchers and document PM-fleet local verifier mode (`SUB-4285`)**: Prioritize zero-pipe agent launchers in README, `SKILL.md`, and llms.txt SSoT and document silent-verifier mode for external PM/worktree fleets.
- **Tighten open-core README for austere developer-first posture (`SUB-4281`)**.
- **Add Brazilian Portuguese (pt-br) open-core localization (`INT-2488`, `SUB-4240`)**: `Intent/i18n/glossary.pt-br.yaml` defines cleanroom Brazilian Portuguese glossary and plural rules.
- **Implement open-core i18n substrate, locale config, I18nParity check, and Polish (pl) Day-0 localization (`INT-2483`, `SUB-4222`)**: Implement open-core multi-language core/i18n, locale schema parity, ContractParityGate i18n check, Day-0 Polish CLI, and `README.pl.md`.

---

## [v4.42.0] - 2026-12-03

> Zero-SaaS Git-Ref Distributed Task Claims, Cross-Harness HandoffCapsule & Lease Takeover, and Ambient Peer-Claim Radar; CoordinationConfig SSoT & SafeGitCommandContext; Universal 8-Agent Hook Session Ledger & Subagent Rollup; Managed Launcher /dl Distribution Routing (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `intent/architecture/specs/`, `nomos cli`, `nomos.yaml`, `workspace`, `session`.

### Intent & Specifications (`README.md`, `intent/architecture/specs/`)
- **Document distributed task claims, handoff, and takeover CLI surface (`INT-2466`)**: Document distributed task claim, handoff, and takeover CLI commands.
- **Open-Core Git-Ref Claims, HandoffCapsule Takeover, and Peer Radar (`INT-2449`, `SUB-4183`)**: Updated `intent/architecture/specs/task_lifecycle_cli_spec.md` with `INV-TSK-007` (zero-SaaS `refs/nomos/claims/<KEY>` atomic CAS transport, automatic `start`/`chore`/`sync`/`abort` claim lifecycle in distributed mode, explicit `nomos task claim`, `handoff`, and `takeover` verbs, multi-seat key allocation, fail-closed write policy with `--offline` bypass, and `ClaimEnvelope` wire schema) and `INV-TSK-008` (auto-checkpoint WIP commits to non-branch `refs/nomos/handoffs/<KEY>`, `HandoffCapsule` state, 1800s TTL auto-renewals on `verify`/`commit`/`claim --renew`, zero-network `post-tool` budget, and `--force --reason` takeover audit trail), plus Section 3 state transition rows.

### CLI, Distribution & Hooks (`nomos cli`)
- **Avoid dumping raw walkthrough markdown into sync commit rationale (`SUB-4189`)**: Prevent nomos task sync -F from dumping raw walkthrough markdown or duplicating bullets in commit bodies.
- **Ambient Peer-Claim Radar in Handshake, Physics, and Hooks (`INT-2461`, `SUB-4168`)**: Implemented 0ms local-cache peer-claim and low-TTL advisories in `substrate/cli/hookcmd/peer_claim_radar.go` and `peer_claim_radar_test.go`, wired into `EvaluatePostToolHook` (`[Nomos Fleet Claim Advisory]` and `[Nomos Lease TTL Advisory]` in `cmd_hook_post.go`) and opt-in fail-closed `EvaluatePreToolHookWithProfile` lockouts when `coordination.collision_policy: block` (`cmd_hook_pre.go`).
- **Fault-Tolerant Cross-Harness HandoffCapsule and Lease Takeover (`INT-2460`, `SUB-4167`)**: Implemented `substrate/src/nomos/modules/task/claims/handoff.go` and `handoff_test.go` providing `HandoffClaim` (WIP snapshotting via `git write-tree` + `git commit-tree` pushed to non-branch `refs/nomos/handoffs/<KEY>`, publishing `HandoffCapsule` with diagnostics, remaining CapBAC budget, and failed hypotheses inside `refs/nomos/claims/<KEY>` with status `HANDED_OFF`) and `TakeoverClaim` (fail-closed `ERR_CLAIM_ACTIVE` rejection on live leases unless handed off, TTL expired, or `--force --reason "<why>"` recorded in audit fields, fetching `refs/nomos/handoffs/<KEY>`).
- **Zero-SaaS Git-Ref Distributed Task Claims & TTL Heartbeats (`INT-2459`, `SUB-4166`)**: Implemented `substrate/src/nomos/modules/task/claims/` (`types.go`, `store.go`, `claims_test.go`) providing zero-SaaS distributed task claims stored under `refs/nomos/claims/<KEY>` with atomic `git push --force-with-lease` CAS, Law 5 path scrubbing (`ScrubScopePaths`), TTL heartbeat expiration/renewal (`ClaimEnvelope`, `AcquireClaim`, `RenewClaim`, `ReleaseClaim`), and distributed `max + 1` key allocation (`AllocateDistributedNextKey`).

### Configuration & Workspace (`nomos.yaml`, `workspace`)
- **Add CoordinationConfig SSoT, `nomos.schema.json` parity, and SafeGitCommandContext (`INT-2458`, `SUB-4183`)**: CoordinationConfig defaults, validation, and JSON Schema Draft 2020-12 parity verified.

### Task, Memory & Session (`session`)
- **Guard live hook session ledger from unisolated temp test runs (`SUB-4187`)**.
- **Resolve relative worktrees/ paths in hook session ledger (`SUB-4186`)**: Resolve relative worktrees/ paths emitted by Codex `apply_patch` hooks.
- **Universal Hook Session Ledger, Subagent Rollup, and Nomos-Owned Metadata (`INT-2454`, `SUB-4180`)**: All 8 frontier coding agents record canonical hook session heartbeats, bounded event ring buffers, and verify-backed GateBlocked state.

### Release & Packaging
- **Register missing remote task record locally before minting takeover CapBAC lease (`SUB-4191`)**: Register missing remote task record locally before minting takeover CapBAC lease.
- **Remove tracked Python bytecode caches and ignore __pycache__ (`SUB-4185`)**.
- **Route managed launcher archive downloads through sophialabs.ca/dl with GitHub checksums and fallback (`INT-2456`, `SUB-4182`)**: Route managed launcher archives via sophialabs.ca/dl with direct GitHub checksums and fallback.

---

## [v4.41.0] - 2026-12-02

> Auto-arm surface gates, n/a telemetry, handshake graduation ladder, and trunk IFC sanitization; Align README, llms.txt, CLI help, and packaging copy from 42 AST gates to 42 deterministic quality gates; Replace stale Nomos hook matchers on sync while preserving custom hooks; Skip go/build constraint-excluded packages in Go Merkle cache expansion (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify`.

### Verification & Quality Gates (`nomos verify`)
- **Auto-arm surface gates, n/a telemetry, handshake graduation ladder, and trunk IFC sanitization (`INT-2453`, `SUB-4174`)**: Auto-arm `infra_ingress` and real `ui_anti_mask` gates, split n/a vs disabled sensor telemetry, add handshake graduation ladder, and sanitize trunk IFC taint on sync.

### Release & Packaging (`README.md`, `.goreleaser.yaml`)
- **Align README, llms.txt, CLI help, and packaging copy from 42 AST gates to 42 deterministic quality gates (`SUB-4173`)**: Align README, llms.txt, CLI help, doc parity SSoT, and packaging descriptions from 42 AST gates to 42 deterministic/DoD gates.
- **Replace stale Nomos hook matchers on sync while preserving custom hooks (`SUB-4164`)**.
- **Skip go/build constraint-excluded packages in Go Merkle cache expansion (`SUB-4158`)**: Skip go/build constraint-excluded packages in Go Merkle cache expansion.

---

## [v4.40.0] - 2026-12-02

> Support atomic coupled two-plane sync via nomos task sync --pair; Add federated sibling-consumer impact radar and ghost worktree auto-pruning; Target-language AST gates on embedded templates and AST-symbol test migration audit; Document VerifyContext.SkipPlaneSeparationForCoupledUnion in traceability spec (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `intent/architecture/specs/`, `nomos cli`, `nomos verify`, `nomos handshake`, `nomos.yaml`.

### Intent & Specifications (`intent/architecture/specs/`)
- **Document VerifyContext.SkipPlaneSeparationForCoupledUnion in traceability spec (`INT-2442`)**: Document VerifyContext.SkipPlaneSeparationForCoupledUnion in `nomos_intent_traceability_spec.md` (#VerifyContext).
- **Align HandshakeEvent and WorkspaceImpactReport struct fields in specs (`INT-2441`)**: Align HandshakeEvent GhostWorktrees and WorkspaceImpactReport FederatedImpacts structs.
- **Add FederatedConsumers field to `go_ssot_and_json_schema_spec.md` (`INT-2440`)**: Add FederatedConsumers field to QualityGatesConfig SSoT in `go_ssot_and_json_schema_spec.md`.

### CLI, Distribution & Hooks (`nomos cli`, `nomos verify`)
- **Support atomic coupled two-plane sync via nomos task sync --pair (`INT-2430`, `SUB-4118`)**: Coupled `nomos.yaml` + Go SSoT threshold additions land in one atomic --pair sync without 3-step chicken-and-egg tasks.
- **Carry forward verified Git tree receipts across nomos task sync (`INT-2426`, `SUB-4114`)**: Zero duplicate 42-gate re-execution during nomos task sync when working tree matches pre-verified receipt.

### Verification & Quality Gates (`nomos verify`, `nomos cli`)
- **Enforce target-language AST gates on embedded templates and AST-symbol test migration audit (`INT-2428`, `SUB-4116`)**: Oversized (>400 LOC) or any-typed .ts.tmpl/.py.tmpl/.sh.tmpl templates fail nomos verify pre-commit before scaffolding.
- **Add per-package Merkle test cache and EDIT vs SYNC suite tiering in GoToolchainGate (`INT-2427`, `SUB-4115`)**: Unchanged Go packages reuse verified Merkle test receipts in under 4s during EDIT phase.

### Release & Packaging (`nomos handshake`, `nomos.yaml`)
- **Add federated sibling-consumer impact radar and ghost worktree auto-pruning (`INT-2429`, `SUB-4117`)**: Nomos verify --impact flags downstream consumer breakage when exported paths, templates, or Go symbols move.

---

## [v4.39.4] - 2026-12-01

> Attach ComplexitySummary, TrivialWrappers, and WrapperBurstFiles to XrayReport for CLI/JSON/Web X-Ray parity; Add 11-language NPath, cognitive/nesting/exit metrics, anti-hill-climbing wrapper detection, and fast xray --functions readout (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify`, `nomos cli`.

### Verification & Quality Gates (`nomos verify`, `nomos cli`)
- **Add 11-language NPath, cognitive/nesting/exit metrics, anti-hill-climbing wrapper detection, and fast xray --functions readout (`INT-2435`, `SUB-4143`)**: Polyast computes Cognitive, MaxNesting, NPath, Exits, and TrivialWrapper across 11 languages; nomos xray --functions [paths...] emits compact <4KB table + JSON; opt-in max_npath/block_trivial_wrappers in `nomos.yaml` and PostToolUse radar.

### Release & Packaging
- **Attach ComplexitySummary, TrivialWrappers, and WrapperBurstFiles to XrayReport for CLI/JSON/Web X-Ray parity (`INT-2436`, `SUB-4144`)**: XrayReport includes ComplexitySummary, TrivialWrappers, and WrapperBurstFiles populated in ScanRepository with zero extra file reads and rendered in CLI/JSON output.

---

## [v4.39.3] - 2026-12-01

> Resolve Python, Ruby, JVM, C#, and C/C++ polyglot topology and test-project precision across all 11 languages (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.

### Release & Packaging
- **Resolve Python, Ruby, JVM, C#, and C/C++ polyglot topology and test-project precision across all 11 languages (`SUB-4137`)**: Resolve Python, Ruby/Rails, JVM/Spring, C#, and C/C++ polyglot topology and test-project precision across all 11 languages.

---

## [v4.39.2] - 2026-12-01

> Resolve JS/TS workspace package imports and add deterministic precision and parity tests (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.

### Release & Packaging
- **Resolve JS/TS workspace package imports and add deterministic precision and parity tests (`SUB-4131`)**: Resolve JS/TS workspace package imports, align vscope dir exclusions, and add precision/parity test suite.

---

## [v4.39.1] - 2026-12-01

> Scope container shell mutation tracking to current command diff and handle heredoc behavioral runs; Filter generated files, stories/fixtures/tests dust, and calibrate monorepo hangover score (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos hook`.

### CLI, Distribution & Hooks (`nomos hook`)
- **Scope container shell mutation tracking to current command diff and handle heredoc behavioral runs (`SUB-4126`)**.

### Release & Packaging
- **Filter generated files, stories/fixtures/tests dust, and calibrate monorepo hangover score (`SUB-4122`)**: Filter generated files, stories/fixtures/tests dust, script/ roots, and calibrate monorepo hangover score.

---

## [v4.39.0] - 2026-12-01

> Refactor astdebt below 4.7k LOC, eliminate all *_helpers.go shards, and arm MaxPackageLOC + Type-3 shingle + inline-eval gates; Add first-class OpenCode v2 plugin support with context, tool, and idle synthetic hooks; Deduplicate gate-classifier; Add intra-package cohesion and docstring singularity gate and re-home CLI and verify splinters (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `intent/`, `nomos hook`, `nomos verify`, `nomos cli`, `capbac`.

### Intent & Specifications (`nomos.yaml`, `intent/`)
- **Lock `max_package_loc` to 5000 in root `nomos.yaml` (`INT-2424`)**.
- **Restore --codex and --windsurf CLI flag tokens in `task_lifecycle_cli_spec.md` (`INT-2410`)**: Retain --vscode, --codex, and --windsurf CLI flag tokens in `task_lifecycle_cli_spec.md`.

### CLI, Distribution & Hooks (`nomos hook`)
- **Dynamically resolve plain object default export under OpenCode v2 runtime while preserving v1 function exports (`INT-2432`, `SUB-4120`)**: Detect `@opencode/plugin` host module at load time so OpenCode v2 receives a plain {id, setup} object default export (passing Effect Schema) while OpenCode 1.x sees only callable function exports.
- **Attach OpenCode v2 id and setup onto callable NomosGovernancePlugin default export (`INT-2425`, `SUB-4113`)**: Export only callable function exports from `nomos.ts` with attached v2 id and setup so OpenCode 1.19.6 and v2 both pass cleanroom probes.
- **Replace any type-escapes and compress `nomos.ts.tmpl` under 385 LOC (`INT-2423`, `SUB-4112`)**: Eliminate TypeScript any escapes in `nomos.ts.tmpl` and keep rendered `.opencode/plugins/nomos.ts` under 385 LOC.
- **Add first-class OpenCode v2 plugin support with context, tool, and idle synthetic hooks (`INT-2423`, `SUB-4110`)**.

### Verification & Quality Gates (`nomos verify`, `nomos cli`, `capbac`)
- **Centralize vscope gate outcome helpers and consolidate verify and cli below 5k LOC (`INT-2417`, `SUB-4102`)**: Consolidate verify and cli packages below 5,000 LOC with shared vscope gate helpers and unified verify receipt caching.
- **Add canonical vscope.ResolveDiffScope SSoT, migrate repo-wide sensors, and enforce 42-gate `verify_scope=diff` meta-test (`INT-2415`, `SUB-4097`)**: Add vscope.ResolveDiffScope, migrate taxonomy_jaccard/orphan_fixtures/primitive_shadowing/package_cohesion/boundary_wire_drift and any fall-open gates, and verify TestAllPipelineGatesHonorVerifyScopeDiff (`TC-TS-28`).
- **Add intra-package cohesion and docstring singularity gate and re-home CLI and verify splinters (`INT-2411`, `SUB-4091`)**: Implement ScanPackageCohesionViolations in verify/sensorsummary wired into MaxFileLOCGate, fold 11 splinter packages into cohesive domain packages (cli/initcmd, cli/taskcmd, cli/inspectcmd, cli/hookcmd/shellguard, verify/polygate, verify/prproof, verify/sensorsummary), unify verify receipt caches, and deduplicate all package docstrings.
- **Add ScanCorePrimitiveShadowing gate (`INT-2409`, `SUB-4090`)**: Add ScanCorePrimitiveShadowing gate, unify 5 POSIX shell lexers into core/capbac, and collapse IDE hook installers + 5 .sh scripts into AgentProviderSpec + `nomos-hook.sh`.
- **Add Composite-Set Jaccard taxonomy sensor and unify workspace skip-dir and corpus cache (`INT-2408`, `SUB-4089`)**: Composite-Set Jaccard sensor detects >=3 production files sharing >=4 domain literals with Jaccard >= 0.50 and supports brownfield ratcheting.
- **Support JS and TS regex literals in polyast delimiter stripping (`SUB-4086`)**: Strip JS and TS regex literals before delimiter balance scanning.
- **Migrate treesitter to pure-Go polyast and add (`INT-2406`, `SUB-4083`)**: Github.com/tetratelabs/wazero and synthetic WASM/.scm files are completely removed and verify/treesitter is migrated to verify/polyast.

### Task, Memory & Session (`nomos mem`, `session`)
- **Deduplicate gate-classifier (`INT-2413`, `SUB-4094`)**: Compress intent/assets raster weight by ~90%, archive pre-v4.30 CHANGELOG entries, refresh `llms.txt/CAPABILITIES.md`, consolidate mem/session boilerplate, and enforce compiled doc-surface parity.

### Release & Packaging (`nomos verify`, `nomos.yaml`, `session`)
- **Refactor astdebt below 4.7k LOC, eliminate all *_helpers.go shards, and arm MaxPackageLOC + Type-3 shingle + inline-eval gates (`INT-2422`, `SUB-4109`)**: Refactor astdebt below 4,700 LOC and <= 14 files, eliminate all 6 remaining *_helpers.go files, and ship MaxPackageLOC, DetectNearCloneShingles (`TC-TS-29`), dump-shard ban (`TC-TS-30`), and ScanInlineScriptGolf (`TC-TS-31`) with 0 full-repo violations.
- **Consolidate MCP/capabilities descriptors below 4.5k LOC and eliminate `brain_common.go` (`INT-2421`, `SUB-4108`)**: Consolidate inspectcmd MCP and capabilities files onto declarative tables below 4,500 LOC and <= 14 files, and rename/fold `session/brain_common.go`.
- **Collapse polyglot toolchain runners, coverage evaluators, and ratchet helpers below 5k LOC (`INT-2420`, `SUB-4106`)**: Unify polyglot runner, coverage, and ratchet files onto PolyglotToolchainSpec, eliminate `brownfield_ratchet_helpers.go` and `common.go`, and drive polygate below 4,700 LOC and <= 14 files.
- **Unify 8-vendor HookProtocolCodec, eliminate `cmd_hook_helpers.go`, and consolidate hookcmd below 5k LOC (`INT-2419`, `SUB-4105`)**: Unify 8-vendor hook envelope/response codec in shellguard, move hull helpers to handshake, eliminate `cmd_hook_helpers.go`, and drive hookcmd below 4,800 LOC and <= 15 files.
- **Add NOMOS_CONTAINER_SANDBOX parity (`INT-2416`, `SUB-4101`)**: Declarative SandboxPolicy.DeniedPackages replaces hardcoded game-solver list; NOMOS_CONTAINER_SANDBOX=1 env parity across hooks and OpenCode plugin; <5ms pure-Go Container Runtime Handshake on uninitialized containers; container-scoped HookSessionTrace, 12/20/22 Read-Spiral, unredirected & guard, Exit 137/124 diagnostics, and 2-strike Stop gate with <45s/>=90% budget safety valve.
- **Block external game solver installs (`INT-2412`, `SUB-4092`)**: Block external game solver installs and cap runaway Bash timeouts against remaining budget.
- **Prune unused wazero dependency from substrate go.mod and go.sum (`SUB-4085`)**: Prune unused tetratelabs/wazero module from substrate go.mod.

---

## [v4.38.0] - 2026-11-30

> Add Instruction/Skill Drift Scanner, Workaround & Chesterton's-Fence Comment Hygiene, and 3-Step Tonight Ramp; Honor `go_build_tags` during substrate binary recompile; Add fail-closed test-deletion approval gate and PR Proof surfacing; Auto-seal touched `spec_digests` on late-arriving INT twin sync when SUB twin is already DONE (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos cli`, `nomos verify`, `nomos.yaml`.

### CLI, Distribution & Hooks (`nomos cli`)
- **Auto-seal touched `spec_digests` on late-arriving INT twin sync when SUB twin is already DONE (`SUB-4055`)**: Auto-seal touched `spec_digests` on late-arriving INT twin sync when SUB twin is already DONE without poisoning sibling specs.

### Verification & Quality Gates (`nomos verify`, `nomos.yaml`)
- **Add fail-closed test-deletion approval gate and PR Proof surfacing (`INT-2394`, `SUB-4044`)**: Add fail-closed test-deletion approval gate, whole-suite and padding-proof case deletion guards, polyglot assertion erosion parity, and PR Proof TestDeletionAudit surfacing (`TC-AGT-14`, `TC-PR-04`).

### Configuration & Workspace (`nomos.yaml`)
- **Honor `go_build_tags` during substrate binary recompile (`INT-2396`, `SUB-4048`)**: Honor `go_build_tags` during substrate binary recompile and export NOMOS_RECOMPILED_TARGETS/NOMOS_RECOMPILED_BUILD_TAGS to post-sync scripts (`TC-SYNC-026`).

### Release & Packaging (`nomos verify`)
- **Render Instruction Drift, Untracked Workarounds, and 3-Step Tonight Ramp in TUI xray card (`SUB-4074`)**: Render Instruction Drift, Untracked Workarounds, and 3-Step Tonight Ramp in interactive xray card.
- **Add Instruction/Skill Drift Scanner, Workaround & Chesterton's-Fence Comment Hygiene, and 3-Step Tonight Ramp (`INT-2404`, `SUB-4073`)**: Nomos xray scans `CLAUDE.md`, `AGENTS.md`, `SKILL.md`, .cursor/rules/*.mdc, and .claude/commands/*.md for dead paths, missing scripts, and dead file#Symbol refs (<=6 HangoverScore pts).
- **Fix Rust workspace topology resolution (pub(crate) mod, 2018+ stem subdirs, path/include, super/crate symbols, tests/ classification) (`SUB-4071`)**: Resolve Rust pub(crate) mod, 2018+ stem subdirs, path/include, Cargo workspaces, examples, and tests/ classification.

---

## [v4.37.0] - 2026-11-29

> Add three-tier `ask_first_paths`, negative forbid-paths denylist, task write roles, chore lock-tests, and pre-tool shell write parity; Add Never-to-sensor coverage audit in xray and diff-ratcheted test assertion weakening guard; Add read-time stale and drifted file-reference grounding and dated recall to Nomos Mneme; Auto-squash multi-commit task branches into 1 atomic commit before 2PC receipt (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `intent/architecture/specs/`, `nomos cli`, `nomos verify`, `nomos mem`, `.github/workflows/ci.yaml`.

### Intent & Specifications (`intent/architecture/specs/`)
- **Document --codex and --windsurf CLI flags in `task_lifecycle_cli_spec` (`INT-2381`)**: Document --codex and --windsurf CLI flags on nomos hook install.

### CLI, Distribution & Hooks (`nomos cli`, `.github/workflows/ci.yaml`, `README.md`)
- **Honor inline conventional sync prefix and default (`SUB-4037`)**: Honor inline conventional sync prefix and default untwinned chores to chore.
- **Bump SQLite schema `user_version` to 6 and render Never Coverage in xray TUI (`INT-2389`, `SUB-4034`)**: Bump SQLite schema `user_version` to 6 for exclude_scope_paths/role migration and render Never Coverage in xray TUI.
- **Add three-tier `ask_first_paths`, negative forbid-paths denylist, task write roles, chore lock-tests, and pre-tool shell write parity (`INT-2388`, `SUB-4033`)**: Ask_first_paths emits PreToolUse ask decisions, `exclude_scope_paths` and task roles enforce write boundaries, chore supports --lock-tests, and shell write commands enforce worktree fences with `TC-TSK-25`, `TC-TSK-26`, and `TC-TSK-27` verified.
- **Fix Codex `apply_patch` `tool_input`.command parsing and SessionStart hookSpecificOutput.additionalContext across Claude, Codex, Gemini, and VS Code (`SUB-4024`)**: Parse Codex `apply_patch` `tool_input`.command and emit hookSpecificOutput.additionalContext on SessionStart for Claude, Codex, Gemini, and VS Code.
- **Fix Windows 4KB os.Pipe deadlock in captureStdoutRun and pipe PowerShell stdin in VS Code hook (`SUB-4020`)**: Drain os.Pipe concurrently in captureStdoutRun and forward PowerShell stdin into VS Code hook.
- **Fix final 6 macOS and Windows cross-OS CI regressions (XDG_CACHE_HOME, canonical hygiene root, Windows containerguard, CRLF script drift) (`SUB-4018`)**: Honor XDG_CACHE_HOME in capbac/diag/treesitter caches, canonicalize hygiene root, support Windows backslash paths in containerguard, and normalize CRLF script drift.
- **Fix macOS and Windows cross-OS hook, path, SQLite, and CI smoke matrix regressions (`SUB-4013`)**: Resolve macOS /var/folders, symlink, Windows backslash, SQLite handle leak, and CI cross-platform smoke regressions.
- **Add Codex CLI and Windsurf Cascade native hooks plus multi-OS CI matrix (`INT-2380`, `SUB-4011`)**: Native codex (`.codex/hooks.json`) and windsurf (`.windsurf/hooks.json` + exit code 2 deny) adapters wired into init, hook install, stealth, and drift plus macOS/Windows CI smoke and PR extension tests.

### Verification & Quality Gates (`nomos verify`)
- **Add Never-to-sensor coverage audit in xray and diff-ratcheted test assertion weakening guard (`INT-2387`, `SUB-4032`)**: Xray.ScanNeverCoverage audits prose Never rules against active sensors and AntiShimGate rejects net test assertion weakening with `TC-XRAY-05` and `TC-AGT-13` verified.

### Task, Memory & Session (`nomos mem`)
- **Add read-time stale and drifted file-reference grounding and dated recall to Nomos Mneme (`INT-2378`, `SUB-4009`)**: Add read-time `stale_reference` and `drifted_reference` file grounding, 0.5x all-absent ranking demotion, handshake dead-path axiom annotation, and dated nomos mem recall output (`TC-MEM-22`, `TC-MEM-23`).

### Release & Packaging (`.github/workflows/ci.yaml`)
- **Auto-squash multi-commit task branches into 1 atomic commit before 2PC receipt (`SUB-4029`)**: Auto-squash multi-commit and merge-containing task branches into a single linear Golden Conventional Commit inside nomos task sync (preserving primary conventional subjects and unioning Twin trailers across squashed commits) with fail-closed rollback and 4 regression tests in `cmd_task_sync_test.go` so every merged trunk commit receives a 1:1 2PC Git Notes receipt.
- **Treat vsce/ovsx already-exists during Marketplace scan window as idempotent (`SUB-4002`)**: Treat vsce/ovsx already-exists during Marketplace verification scan window as idempotent skip while preserving real publish failures.

---

## [v4.36.2] - 2026-11-28

> Add Windows PowerShell hook field to `.github/hooks/nomos.json` and instant MCP provider refresh in packaging/vscode; Make CI VS Code Marketplace and Open VSX publish steps idempotent on already-published versions (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos hook`, `.github/workflows/ci.yaml`.

### Release & Packaging (`nomos hook`, `.github/workflows/ci.yaml`)
- **Add Windows PowerShell hook field to `.github/hooks/nomos.json` and instant MCP provider refresh in packaging/vscode (`SUB-3996`)**: Add native Windows powershell hook field (with PATH, Scoop, go/bin, .local/bin, and VS Code globalStorage fallback) to `.github/hooks/nomos.json` and fire onDidChangeMcpServerDefinitions after binary provisioning or nomos.binaryPath change.
- **Make CI VS Code Marketplace and Open VSX publish steps idempotent on already-published versions (`SUB-3992`)**: Make VS Code Marketplace and Open VSX publish steps idempotent on non-release main pushes.

---

## [v4.36.1] - 2026-11-28

> Rename VS Code and Open VSX extension slug to sophialabs.nomos-cli (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.

### Release & Packaging (`.github/workflows/ci.yaml`)
- **Rename VS Code and Open VSX extension slug to sophialabs.nomos-cli (`INT-2367`, `SUB-3987`)**: Update `packaging/vscode/package.json` name to nomos-cli, update `packaging/vscode/CHANGELOG.md`, test/extension.test.js, and `.github/workflows/ci.yaml` VSIX artifact naming to sophialabs.nomos-cli.

---

## [v4.36.0] - 2026-11-28

> Add `context7.json` indexing config for Context7 MCP doc retrieval; VS Code 1.148 native hooks, MCP Skills & X-Ray App, and extension MCP provider; Update VS Code extension `CHANGELOG.md` for 4.36.0 release; CapBAC IFC: exit-0-only taint clearing, shell-token release sink parser, and pre-push IFC check (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos cli`.

### CLI, Distribution & Hooks (`nomos cli`)
- **Harden CapBAC IFC: exit-0-only taint clearing, shell-token release sink parser, and pre-push IFC check (`INT-2363`, `SUB-3977`)**: Clear untrusted taints only on verified exit-0, parse git flags/prefixes without quoted false positives, and enforce IFC taint in pre-push.
- **Implement VS Code 1.148 native hooks, MCP Skills & X-Ray App, and extension MCP provider (`INT-2355`, `SUB-3966`)**: Nomos init --agents vscode and nomos hook install --vscode scaffold and merge `.github/hooks/nomos.json` cleanly with stealth --local exclude and toolArgs parsing.

### Release & Packaging (`README.md`, `CHANGELOG.md`)
- **Update VS Code extension `CHANGELOG.md` for 4.36.0 release (`SUB-3984`)**: Add 4.36.0 release notes to `packaging/vscode/CHANGELOG.md`.
- **Add `context7.json` indexing config for Context7 MCP doc retrieval (`INT-2362`, `SUB-3974`)**: Add `context7.json` indexing manifest and contract parity test.
- **Polish `README.md` into crisp Anglo-Canadian Hoodie voice (`SUB-3967`)**.
- **Make Agent Upgrade Brief commands host-adaptive in `CHANGELOG.md` (`SUB-3963`)**: Align `CHANGELOG.md` Agent Upgrade & New Surfaces blocks (v4.31.0-v4.35.0) with host-adaptive nomos update --check/--sync-workspace guidance and separate Zero-Install Scan commands so portal sync-releases stays in parity.
- **Detect Scoop, Winget, and mise installs in nomos update (`SUB-3962`)**: Protect Scoop, Winget, and mise package-manager binaries from self-overwrite in DetectInstallMethodForHost and emit exact `upgrade_command` remedies with cross-platform unit tests.

---

## [v4.35.0] - 2026-11-28

> Add `nomos.yaml` threshold loading and CLI overrides (--max-file-loc, --max-func-loc, --max-complexity) to nomos xray; Add machine-actionable verify --fixes repair recipes and deterministic safe --fix auto-remediation; Add Linux deb, rpm, and apk nfpms packages to GoReleaser configuration; Refresh MTPO base commit after verified sync even when worktree was manually rebased (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos cli`, `nomos verify`, `.goreleaser.yaml`.

### CLI, Distribution & Hooks (`nomos cli`)
- **Add machine-actionable verify --fixes repair recipes and deterministic safe --fix auto-remediation (`INT-2340`, `SUB-3942`)**: Support nomos verify --fixes (terminal and --json VerifyFixPlan) and --fix deterministic safe auto-remediation (gofmt on modified Go files and `nomos.schema.json` regeneration inside worktrees) with re-verification proof.
- **Refresh MTPO base commit after verified sync even when worktree was manually rebased (`INT-2341`, `SUB-3943`)**: Refresh MTPO base commit after verified sync even when manually rebased.
- **Add nfpms schema to GoReleaser v2 strict contract test (`INT-2337`, `SUB-3940`)**: Add strict nfpms schema to GoReleaser v2 contract test.

### Verification & Quality Gates (`nomos verify`)
- **Add `nomos.yaml` threshold loading and CLI overrides (--max-file-loc, --max-func-loc, --max-complexity) to nomos xray (`INT-2343`, `SUB-3945`)**: Respect `nomos.yaml` governance.quality_gates.thresholds in nomos xray and support --max-file-loc, --max-func-loc, and --max-complexity CLI overrides with dynamic rendered labels.
- **Add PR-scoped xray --diff and shareable --badge/--badge-svg outputs (`INT-2339`, `SUB-3941`)**: Support nomos xray --diff <base-ref> PR delta scanning and --badge / --badge-svg shareable README outputs across terminal, markdown, json, and sarif.
- **Allow zero-dependency packaging/*/package.json under boundary.lock_dependencies (`INT-2334`, `SUB-3937`)**: Allow new zero-dependency zero-script packaging/*/package.json manifests under `lock_dependencies`.

### Release & Packaging (`.goreleaser.yaml`, `.github/workflows/ci.yaml`)
- **Add Linux deb, rpm, and apk nfpms packages to GoReleaser configuration (`INT-2336`, `SUB-3939`)**: Add Linux deb, rpm, and apk nfpms packages to GoReleaser.
- **Add Apache-2.0 VS Code and Open VSX extension (sophialabs.nomos) with release packaging (`INT-2332`, `SUB-3935`)**: Add Apache-2.0 VS Code and Open VSX extension (sophialabs.nomos) with SHA-256 binary provisioning and CI VSIX release sync.

---

## [v4.34.1] - 2026-11-27

> Fix budget critical and final-deadline deliverable flush advisories (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos cli`.

### CLI, Distribution & Hooks (`nomos cli`)
- **Fix budget critical and final-deadline deliverable flush advisories (`INT-2330`, `SUB-3928`)**: Strengthen critical budget deliverable-flush and add final-deadline checkpoint.

---

## [v4.34.0] - 2026-11-26
> Suppression & Type-Escape Diff-Ratchet, Native Zod 4 Contract Parity, Held-Out Test Oracle Lock (`--lock-tests`), Hard `--scope` Write Fence, 15-Second Architectural Intent Brief (`--intent-brief`), Optional Runtime `benchmark_ratchet`, and Polyglot `SiblingDelta` Multi-Agent Isolation (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify --intent-brief`, `nomos verify --update-bench-baseline`, `nomos task start --lock-tests`, `nomos task pair --lock-tests`, `nomos.yaml` (`forbid_suppressions`, `immutable_test_paths`, `benchmark_ratchet`).

### Static Escape & Polyglot Contract Hardening (`INT-2305`, `SUB-3875`, `SUB-3878`)
- **Diff-Ratcheted Suppression & Type-Escape Guard (`SUB-3878`)**: `AntiShimGate` rejects net-new linter suppression pragmas and TypeScript type escapes (`//nolint`, `eslint-disable`, `@ts-ignore`, `@ts-expect-error`, `# noqa`, `# type: ignore`, `#[allow(`, `: any`, `as any`) by default while grandfathering pre-existing baseline occurrences (`forbid_suppressions: false` opt-out; `TC-AGT-12`).
- **Native Zod 4 Contract Parity & Polyglot `SiblingDelta` Isolation (`SUB-3875`, `SUB-3878`)**: Extracts contract field shapes from TypeScript `z.object` / `z.strictObject` / `z.looseObject` schemas (`TC-OBL-017`), extends `SiblingDelta` deferral to polyglot contract blocks and bidirectional multi-`INT-*` twins, and bounds trunk deferral strictly to non-terminal sibling `SUB-*` worktrees present on disk.

### Pre-Tool Hook & Verification Oracle Boundaries (`INT-2307`, `SUB-3879`)
- **Held-Out Test Oracle Lock (`--lock-tests`, `immutable_test_paths`)**: Persists `LockTests` in SQLite schema v5 and blocks edits to pre-existing committed verification suites while allowing net-new test files; `immutable_test_paths` globs remain write-protected across every `SUB-*` task in both 4ms Pre-Tool Hooks and `PlaneSeparationGate` (`TC-TSK-23`).
- **Hard `--scope` Write Fence**: Enforces declared `scope_paths` in both 4ms Pre-Tool Hooks and `nomos verify` while automatically permitting paired unit test files so TDD never deadlocks (`TC-TSK-24`).

### Review Compression & Runtime Ratchet (`INT-2308`, `SUB-3880`)
- **15-Second Architectural Intent Brief (`--pr`, `--intent-brief`)**: Embeds `#ArchitecturalIntentBrief` (mutated contracts, dependency/boundary manifests, `TC-*` obligation deltas, and mechanical debt seal) directly into `PRProofReceipt` Markdown and exposes standalone `nomos verify --intent-brief` output (`TC-PR-03`).
- **Optional Runtime Benchmark Ratchet (`benchmark_ratchet`, `--update-bench-baseline`)**: Runs opt-in Go `-bench` (`ns/op`, `allocs/op`, `B/op`) or generic JSON metric commands inside `GoToolchainGate`, rejects regressions exceeding `max_regression_pct` (default `15%`), pins `benchmark_ratchet.command` to trunk in `ConfigImmutabilityGate`, and refreshes baselines via `nomos verify --update-bench-baseline` (`TC-BENCH-01`).

### Release & Packaging (`README.md`, `CHANGELOG.md`)
- **Prepare v4.34.0 Open-Core milestone release and align version pins (`INT-2308`, `SUB-3883`)**: Bump all statutory version pins to v4.34.0 and record v4.34.0 `CHANGELOG.md` section.

---

## [v4.33.0] - 2026-11-25

> Ratchet-by-Default Compact Init, Repo-Scoped Shield Scorecard Telemetry, Smart Home Agent Detection, and Branch-Guard 4-Rung Graduation Ladder (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos init`, `nomos status`, `nomos hook post-commit`, `mneme.db` (`shield_events`).

### Intent & Specifications (`intent/architecture/specs/`)
- **Specify Shield telemetry, ratchet-by-default init, and Branch-Guard status ladder (`INT-2294`)**: Add `shield_events` SQLite table, `#ShieldSummary` Go SSoT, compact `templates/nomos_branch.yaml`, smart agent detection without 5-folder fallback, Branch-Guard `nomos status` 4-rung graduation ladder, quiet post-commit Shield Receipts, and compliance vectors `TC-SHIELD-01..03`, `TC-INIT-08..10`, and `TC-STATUS-BG-01..02`.

### CLI, Onboarding & Cognitive Memory (`nomos init`, `nomos status`, `mneme.db`)
- **Add Ratchet-by-default compact init, smart `$HOME` agent detection, and idempotent `--strict` promotion (`SUB-3851`)**: Plain `nomos init` always starts in safe Ratchet posture (`strict_mode: false`) with compact `~18`-line `nomos.yaml`, checks repo -> `$PATH` -> `$HOME` agent config directories without dumping unused IDE folders, prints plain-English ratchet guarantees and auto-locked boundaries, and promotes existing `nomos.yaml` cleanly via `nomos init --strict` while preserving historical `nomos.baseline.json`.
- **Add Shield Scorecard telemetry, Branch-Guard `nomos status`, and quiet 1-line post-commit receipts (`SUB-3851`, `SUB-3853`)**: Record `PreToolUse` denies, `Stop` blocks, verification gate catches, and verified commits into repo-scoped `shield_events` in `mneme.db` (`0ms` cost on clean allows), render the Branch Guard Status Card with a 4-rung graduation ladder (`Stealth` -> `Branch Guard` -> `CI PR Proofs` -> `Strict/Worktrees`), and emit a 1-line `post-commit` Shield Receipt only on first commit, branch catches, or pitfall distillation.

---

## [v4.32.1] - 2026-11-25

> Wrap `@verifies` and #StructName in backticks in v4.32.0 changelog (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.

### Release & Packaging (`CHANGELOG.md`)
- **Wrap `@verifies` and #StructName in backticks in v4.32.0 changelog (`SUB-3711`)**.

---

## [v4.32.0] - 2026-11-24

> Add polyglot dependency spine, reachable branch, and unreached file topology to xray and verify; Add intent contract lookup, impact boundary hints, and Mneme lineage recall; Add Windows Scoop, Winget, Devcontainer, and mise distribution manifests; Specify GateResult sensor scopes and orphan fixture checks (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `intent/architecture/specs/`, `nomos cli`, `nomos verify`, `capbac`.

### Intent & Specifications (`intent/architecture/specs/`)
- **Specify GateResult sensor scopes and orphan fixture checks (`INT-2258`, `SUB-3527`)**: Specify diff-ratcheted orphan fixture detection in AntiShimGate and sensor execution summaries across GateResult, PipelineReport, SARIF, and ReleaseNotePayload.
- **Remove closed Smithery reference from distribution manifest spec (`INT-2253`)**.

### CLI, Distribution & Hooks (`nomos cli`)
- **Add intent contract lookup, impact boundary hints, and Mneme lineage recall (`INT-2260`, `SUB-3533`)**: Nomos capabilities and `nomos_capabilities` resolve `#StructName`, `TC-*`, `ERR_*`, and spec filenames with zero-markup extraction, reverse `@intent`/`@verifies` links, and `sha256` digest.

### Verification & Quality Gates (`nomos verify`, `capbac`)
- **Add polyglot dependency spine, reachable branch, and unreached file topology to xray and verify (`INT-2272`, `SUB-3608`)**: XrayReport emits SpineDepth, ReachableFiles, UnreachedFiles, and XrayTopologyGraph with zero false positives on library exemplars.
- **Harden shell lexer near-misses, place-scoped container guards, and config/symlink preflight (`SUB-3529`)**: Harden shell lexer near-misses, dangling escaping symlinks, and `corpus_command` trunk pin.
- **Propagate gate sensor execution summaries and orphan fixture checks (`INT-2259`, `SUB-3527`)**: Enforce diff-ratcheted ScanOrphanedFixtures in AntiShimGate and emit ExecutionScope, SensorSummary, and UnindexedExtensions across GateResult, PipelineReport, SARIF, CLI verify output, and ReleaseNotePayload.

### Release & Packaging (`README.md`, `.goreleaser.yaml`, `.github/workflows/ci.yaml`)
- **Align Open-Core boundary row with Sovereign Pro, Squad, SLSA DSSE audit, and Air-Gap editions (`SUB-3666`)**: Align Open-Core boundary row with Sovereign Pro, Squad, SLSA DSSE, and Air-Gap editions.
- **Add Glama remote MCP connector backlink in collapsed MCP details (`SUB-3658`)**.
- **Surface Topology Spine and Unreached Dust row in TUI xray card (`SUB-3614`)**: Surface Topology Spine and Unreached Dust row in CLI xray summary.
- **Close cp/subshell binary-copy TOCTOU on workspace escaping symlinks (`SUB-3531`)**: Close cp/subshell binary-copy TOCTOU and derive escaping symlink parent roots.
- **Add Windows Scoop, Winget, Devcontainer, and mise distribution manifests (`INT-2256`, `SUB-3523`)**: Goreleaser check and strict KnownFields tests validate scoops and winget targets.
- **Assert closed Smithery manifest remains absent (`SUB-3519`)**: Assert Marketplace shield branding in distribution manifest suite.
- **Add pre-commit hooks, Nix flake, and multi-arch GHCR OCI container distribution (`INT-2252`, `SUB-3517`)**: Pre-commit hooks manifest, Nix flake, multi-arch GHCR OCI container config, and GoReleaser contract tests pass all 42 DoD gates.

---

## [v4.31.0] - 2026-11-23

> Catch silent JSON `snake_case` wire drift and untyped DTO escapes across Go, TypeScript, and Python; expose Page 0 capability discovery across stdio MCP, npm, PyPI, and `llms.txt` (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos verify`, `nomos xray`, `nomos mcp` (`nomos://capabilities/catalog`), `CAPABILITIES.md`.

### CLI, Distribution & Hooks (`nomos cli`, `README.md`)
- **Align two-tier root help, plugin boundary checks, and README CLI parity (`INT-2242`, `SUB-3483`)**: Default `nomos --help` renders Core Lifecycle and Cognitive Memory commands cleanly with full `README.md` flag parity.

### Verification & Quality Gates (`nomos verify`, `nomos xray`)
- **Catch untyped DTO boundary reads and phantom wire keys in X-Ray and Law 4 verify (`INT-2248`, `SUB-3493`)**: `XrayReport` and `XrayHotspot` surface `untyped_boundary_reads` (`Record<string, any|unknown>`, `dict[str, Any]`, `map[string]any`) and `phantom_wire_keys` (unmatched `snake_case` consumer reads) with JSON Schema parity.
- **Scope Law 4 wire-boundary gate to modified worktree files in brownfield repos (`SUB-3495`)**: Diff-scoped ratcheting prevents legacy brownfield files outside the active diff from blocking unrelated PRs.
- **Emit canonical `probe_id`, `law`, and `ring` metadata across all 42 `GateResults` and 21 `CellReports` (`SUB-3509`)**: Enables deterministic coding-agent self-repair directly from `nomos verify --json` output.

### Release & Packaging (`CAPABILITIES.md`, `nomos mcp`, `llms.txt`)
- **Publish Page 0 `CAPABILITIES.md` with 8 skimmable Architectural Engine breakdowns (`SUB-3499`, `SUB-3505`)**: Documents Purpose, Mechanics, Formulas, Connections, and bijective TOC anchors across `CAPABILITIES.md`, `README.md`, and `llms.txt`.
- **Expose `nomos://capabilities/catalog` across stdio MCP, npm, PyPI, and `SKILL.md` (`SUB-3502`)**: Coding agents discover all 42 AST sensor probes and CLI surfaces in a single MCP resource read.

---

## [v4.30.0] - 2026-11-22

> Upgrade Living Ledger DAG and 4-Layer Compiler to Agent-to-Agent Handoff IR; Scope subdir git ls-files, target Go reverse imports, and emit 1-hop seam hints; Scope IntentTraceability, IPLeak, and brownfield env secret checks to O(diff); Add hotspot AST symbol outlines and 22-read search circuit breaker (Apache 2.0)

### CLI, Distribution & Hooks (`nomos cli`, `nomos hook`)
- **Upgrade Living Ledger DAG and 4-Layer Compiler to Agent-to-Agent Handoff IR (`INT-2226`, `SUB-3456`)**: Structured TaskRecord IR fields (`scope_paths`, obligations, `acceptance_criteria`, `verify_cmd`) persist in SQLite while auto-rendering read-only Markdown Description.
- **Add hotspot AST symbol outlines and 22-read search circuit breaker (`INT-2218`, `SUB-3433`)**: Append Tree-sitter function line-range outlines on >=500-LOC hotspot reads and pause broad Grep/Glob/list_dir calls at >=22 consecutive zero-edit reads in active worktrees/branches.

### Verification & Quality Gates (`nomos verify`)
- **Scope IntentTraceability, IPLeak, and brownfield env secret checks to O(diff) (`SUB-3428`)**: Scope IntentTraceability, IPLeak, and brownfield env secret checks to O(diff).
- **Parallelize xray scanner, eliminate O(repo) diff walks, and surface 1-hop seam radar for 1M+ LOC monorepos (`INT-2214`, `SUB-3424`)**: Parallelize multi-million-LOC AST scanning, index git 1-hop impact lookups, and enable branch-mode seam radar.

### Release & Packaging (`README.md`, `nomos hook`, `.github/workflows/ci.yaml`)
- **Align Sovereign table row in `README.md` with Sophia & Nomos and Sophia Flight Deck (`SUB-3462`)**: Align Sovereign table with Sophia & Nomos and Sophia Flight Deck.
- **Lead with text pitch and quickstart above split-terminal graphic (`SUB-3443`)**: Lead with text pitch and quickstart above split-terminal graphic.
- **Add 3.6M-LOC monorepo scaling & 24-episode benchmark receipts (`SUB-3431`)**: Add 3.6M-LOC monorepo scaling & 30-episode benchmark receipts.
- **Scope subdir git ls-files, target Go reverse imports, and emit monorepo 1-hop seam read hints (`INT-2216`, `SUB-3430`)**: Scope subdir git ls-files, target Go reverse imports, and emit monorepo 1-hop seam read hints.
- **Harmonize README 6-badge hero Title Case and high-contrast #0284C7 palette (`SUB-3427`)**: Harmonize 6-badge hero Title Case and high-contrast #0284C7 palette.
- **Swap static Web X-Ray shield in `README.md` to live self-scanning Nomos X-Ray SVG badge (`SUB-3425`)**: Swap static Web X-Ray shield to live self-scanning Nomos X-Ray SVG badge.
- **Tighten README hero badges to single-row high-signal bar and relocate Marketplace and DOI links (`SUB-3423`)**: Tighten hero badges to single-row bar and relocate Marketplace and DOI links.
- **Link sophialabs.ca/system/analytics badge and dogfooding velocity row in `README.md` (`SUB-3421`)**: Link sophialabs.ca/system/analytics badge and dogfooding velocity row.
- **Fix npm publish working directory in CI `sync_registries` job (`SUB-3414`)**: Cd into packaging/npm before npm publish in `sync_registries`.

---

---

## Historical Releases (`v4.0.0` - `v4.29.0`)

- Full release history for `v4.0.0` through `v4.29.0` is preserved in [`docs/CHANGELOG_ARCHIVE.md`](docs/CHANGELOG_ARCHIVE.md).
