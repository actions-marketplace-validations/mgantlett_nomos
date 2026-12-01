# Changelog

All notable changes to the **Nomos** deterministic engineering substrate (Apache 2.0) are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Precompiled static binaries (`CGO_ENABLED=0`) and SHA-256 `checksums.txt` manifests are published on [GitHub Releases](https://github.com/mgantlett/nomos/releases).

---

## [v4.38.0] - 2026-11-30

> Add Instruction/Skill Drift Scanner, Workaround & Chesterton's-Fence Comment Hygiene, and 3-Step Tonight Ramp; Honor `go_build_tags` during substrate binary; Add fail-closed test-deletion approval gate and PR Proof surfacing; Auto-seal touched `spec_digests` on late-arriving INT twin sync when SUB twin is already DONE (Apache 2.0)

### Agent Upgrade & New Surfaces
- **Upgrade**: `nomos update --sync-workspace` (package-manager installs: check `nomos update --check --json` for `upgrade_command`, then run `nomos update --sync-workspace`).
- **Zero-Install Scan**: `npx -y @mgantlett/nomos@latest xray . --json` or `uvx --refresh nomos-cli xray . --json`.
- **Active Surfaces**: `nomos cli`, `nomos verify`, `nomos.yaml`.

### CLI, Distribution & Hooks (`nomos cli`)
- **Auto-seal touched `spec_digests` on late-arriving INT twin sync when SUB twin is already DONE (`SUB-4055`)**: Auto-seal touched `spec_digests` on late-arriving INT twin sync when SUB twin is already DONE without poisoning sibling specs.

### Verification & Quality Gates (`nomos verify`, `nomos.yaml`)
- **Add fail-closed test-deletion approval gate and PR Proof surfacing (`INT-2394`, `SUB-4044`)**: Add fail-closed test-deletion approval gate, whole-suite and padding-proof case deletion guards, polyglot assertion erosion parity, and PR Proof TestDeletionAudit surfacing (`TC-AGT-14`, `TC-PR-04`).

### Configuration & Workspace (`nomos.yaml`)
- **Honor `go_build_tags` during substrate binary (`INT-2396`, `SUB-4048`)**: Honor `go_build_tags` during substrate binary recompile and export NOMOS_RECOMPILED_TARGETS/NOMOS_RECOMPILED_BUILD_TAGS to post-sync scripts (`TC-SYNC-026`).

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

> Upgrade Living Ledger DAG and 4-Layer Compiler to Agent-to-Agent Handoff IR; Scope subdir git ls-files, target Go; Scope IntentTraceability, IPLeak, and brownfield; Add hotspot AST symbol outlines and 22-read search circuit breaker (Apache 2.0)

### CLI, Distribution & Hooks (`nomos cli`, `nomos hook`)
- **Upgrade Living Ledger DAG and 4-Layer Compiler to Agent-to-Agent Handoff IR (`INT-2226`, `SUB-3456`)**: Structured TaskRecord IR fields (`scope_paths`, obligations, `acceptance_criteria`, `verify_cmd`) persist in SQLite while auto-rendering read-only Markdown Description.
- **Add hotspot AST symbol outlines and 22-read search circuit breaker (`INT-2218`, `SUB-3433`)**: Append Tree-sitter function line-range outlines on >=500-LOC hotspot reads and pause broad Grep/Glob/list_dir calls at >=22 consecutive zero-edit reads in active worktrees/branches.

### Verification & Quality Gates (`nomos verify`)
- **Scope IntentTraceability, IPLeak, and brownfield (`SUB-3428`)**: Scope IntentTraceability, IPLeak, and brownfield env secret checks to O(diff).
- **Parallelize xray scanner, eliminate O(repo) diff walks, and surface 1-hop seam radar for 1M+ LOC monorepos (`INT-2214`, `SUB-3424`)**: Parallelize multi-million-LOC AST scanning, index git 1-hop impact lookups, and enable branch-mode seam radar.

### Release & Packaging (`README.md`, `nomos hook`, `.github/workflows/ci.yaml`)
- **Align Sovereign table row in `README.md` with Sophia & Nomos and Sophia Flight Deck (`SUB-3462`)**: Align Sovereign table with Sophia & Nomos and Sophia Flight Deck.
- **Lead with text pitch and quickstart above split-terminal graphic (`SUB-3443`)**: Lead with text pitch and quickstart above split-terminal graphic.
- **Add 3.6M-LOC monorepo scaling & 24-episode benchmark receipts (`SUB-3431`)**: Add 3.6M-LOC monorepo scaling & 30-episode benchmark receipts.
- **Scope subdir git ls-files, target Go (`INT-2216`, `SUB-3430`)**: Scope subdir git ls-files, target Go reverse imports, and emit monorepo 1-hop seam read hints.
- **Harmonize README 6-badge hero Title Case and high-contrast #0284C7 palette (`SUB-3427`)**: Harmonize 6-badge hero Title Case and high-contrast #0284C7 palette.
- **Swap static Web X-Ray shield in `README.md` to live self-scanning Nomos X-Ray SVG badge (`SUB-3425`)**: Swap static Web X-Ray shield to live self-scanning Nomos X-Ray SVG badge.
- **Tighten README hero badges to single-row high-signal bar and relocate Marketplace and DOI links (`SUB-3423`)**: Tighten hero badges to single-row bar and relocate Marketplace and DOI links.
- **Link sophialabs.ca/system/analytics badge and dogfooding velocity row in `README.md` (`SUB-3421`)**: Link sophialabs.ca/system/analytics badge and dogfooding velocity row.
- **Fix npm publish working directory in CI `sync_registries` job (`SUB-3414`)**: Cd into packaging/npm before npm publish in `sync_registries`.

---

---

## Historical Releases (`v4.0.0` - `v4.29.0`)

- Full release history for `v4.0.0` through `v4.29.0` is preserved in [`docs/CHANGELOG_ARCHIVE.md`](docs/CHANGELOG_ARCHIVE.md).
