# <img src="intent/assets/nomos_logo.webp" alt="Nomos Emblem" width="52" align="absmiddle" /> Nomos

**Agents guess; Git cannot. An Apache 2.0 static Go binary beneath any coding agent (0 LLM tokens, zero cloud account).**

[![CI](https://github.com/mgantlett/nomos/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/mgantlett/nomos/actions/workflows/ci.yaml)
[![Release](.github/badges/release.svg)](https://github.com/mgantlett/nomos/releases/latest)
[![License](.github/badges/license.svg)](LICENSE)
[![Docs](.github/badges/docs.svg)](https://sophialabs.ca/docs/introduction)
[![Nomos X-Ray](https://sophialabs.ca/api/xray/badge/mgantlett/nomos.svg)](https://sophialabs.ca/mgantlett/nomos)
[![Telemetry](.github/badges/telemetry.svg)](https://sophialabs.ca/system/analytics)

**Nomos** is a single `~20 MB` static Go binary (`Apache 2.0`, `0` LLM tokens, zero cloud account) between your coding agent (**Claude Code**, **Cursor**, **OpenCode**, **Codex**, **Gemini CLI**, **Antigravity**, **Windsurf**, **VS Code / Copilot**, plus Git-hook enforcement for **Aider** and any CLI agent) and Git. Start tonight in 30 seconds without learning a framework: lock Day-0 legacy debt in place, block test-weakening, hollow stubs, and stripped `WORKAROUND` warnings in `24ms`, and scale up to CI mutation proofs or parallel Git worktrees only when your blast radius grows:

```text
You             -> Same plain-English prompts, same IDE, normal feat/* PRs (0 new commands to learn)
  |
Coding Agent    -> Claude Code · Cursor · OpenCode · Codex · Gemini CLI · Antigravity · Windsurf · VS Code
  |
Nomos Substrate -> 3-Step Tonight Ramp: Protected Tests & Configs + Zero Stubs/Workarounds + Day-0 Ratchet
  |
Git             -> main stays read-only & verified; shortcuts fail closed before commit
```

> **Initialise once, then forget `nomos` exists.** Nomos supplies `0`-token repository physics; **your coding agent supplies the intelligence** to self-correct before ending its turn. Use `nomos xray .` anytime you want a `~4s` codebase health and instruction-drift scan.

### The 3-Step Tonight Ramp (Scale by Blast Radius)

| Stage | Time & Footprint | Command | What It Solves |
| :--- | :--- | :--- | :--- |
| **1. Read-Only X-Ray** | `5s` · `0` repo writes | `nomos xray .` | Audits `AI Hangover Score`, broken `CLAUDE.md` / `SKILL.md` paths & scripts, untracked `HACK` / `WORKAROUND` landmines, and unbacked `NEVER` rules |
| **2. Solo Tonight Guard** | `30s` · `feat/*` ratchet | `nomos init` *(or `--local`)* | Locks existing debt in `nomos.baseline.json` so zero legacy files fail, while blocking test edits, hollow stubs, stripped `WORKAROUND` labels, and secret leaks |
| **3. Team & Fleet Scale** | Optional when needed | `nomos verify --pr` / `init --ci` / `--worktrees` | Adds portable `--pr [--json]` task-board receipts, PR diff-mutation proofs, OASIS SARIF, and optional multi-agent Git worktrees |

> **Accountability Over Turn-1 Speed:** Nomos is built for accountability and compounding structure, not faster turn-1 code dumps. Expect a small amount of upfront gate friction on Run 1 in exchange for clean codebases that stay fast instead of rotting into rewrites on Runs 3 through 100.

### Two Ways to Set Up in 30 Seconds (Or Scan in Browser First)

> **Zero-Install Browser Scan (5s):** Paste any public GitHub repo at [**sophialabs.ca/xray**](https://sophialabs.ca/xray), or replace `github.com` with `sophialabs.ca` in your URL bar (e.g. `https://sophialabs.ca/go-chi/chi`). Inspect its 12-language `AI Hangover Score` (`0-100`) and grab a pre-computed `nomos.baseline.json` plus a 4-line GitHub Action PR gate before installing anything locally.

**Path A - Paste 1 Prompt Into Your Coding Agent (Zero Manual Setup):**

```text
Run `npx --yes @mgantlett/nomos xray .` (or `uvx nomos-cli xray .` / `brew install --cask mgantlett/tap/nomos`) to summarise our Day-0 AI Hangover Score and top 3 hotspots. Then run `nomos init` so Branch Guard, brownfield baseline ratcheting, and agent hooks run underneath future feature branches (use `nomos init --local` for a zero-git-status stealth trial or if we already run our own PM agent / custom worktree orchestrator; never enable `--worktrees` on Day 0).
```

**Path B - Run 3 Commands in Your Terminal:**

```bash
curl -fsSL https://sophialabs.ca/install | bash
cd your-project && nomos xray .          # 1. Read-only ~4s AI Hangover Score & hotspot scan (use --markdown to share)
nomos init                               # 2. Branch Guard + brownfield baseline + agent hooks (or --local for stealth trial)
git switch -c feat/auth                  # 3. Done - forget nomos and keep coding & committing as usual
```

<div align="center">
  <img src="intent/assets/nomos_hero_terminal.svg" alt="Nomos Split-Terminal Overview - Day-0 Brownfield X-Ray and Baseline Ratchet paired with Fail-Closed AST Verification and 2PC Release" width="100%" />
</div>

What happens automatically underneath your agent the next time it tries taking a shortcut on `feat/*`:

```text
$ git commit -m "fix: resolve flaky billing test"
✗ [AntiShimGate]    billing_test.go:42  skipped test (t.Skip) + 2 deleted assertions
✗ [UncheckedErr]    billing.go:108      discarded error return on ledger.Charge()
✗ [ProtectedRubric] .golangci.yml       linter config modified on feature branch
-> Commit blocked in 24ms (0 LLM tokens). Fix billing.go without weakening billing_test.go.
```

Your coding agent receives that deterministic AST fix recipe mid-turn and repairs `billing.go` itself before handing control back to you.

---

## How It Works Without Changing Your Workflow (`100%` Apache 2.0 Open-Core)

Every single-repository governance capability ships locally in the open-source `nomos` binary with zero crippled commands, organised around three clear boundaries:

### 1. What You Touch Once (`30` Seconds: `nomos xray`, `nomos init`)
- **On-Demand 5s Stethoscope (`nomos xray . [--markdown]`):** Walks `git ls-files` across 12 languages for an `AI Hangover Score` (`0-100`, `Grade A-F`), stale `CLAUDE.md` / `AGENTS.md` / `SKILL.md` path, script, and `file#Symbol` drift, untracked `HACK` / `WORKAROUND` / `FIXME` landmines, clones, monoliths (`>400 LOC`), stubs, swallowed errors, secret/host-path leaks, CWE sinks, dynamical **Software Physics Signals** (`loop amp`, `state soup`, `flow/mutex`, `err/bulkhead`, `inverted gravity`, `dark-matter`, `breaking`), and ready-to-lock `architecture_boundaries` with **zero repository writes**. Run it on Day 0 or whenever you want a codebase report card.
- **Ratchet-by-Default Drop-In (`nomos init`):** Starts in safe **Ratchet mode** (`strict_mode: false`, compact `~18`-line `nomos.yaml`, auto-locked `nomos.baseline.json` when Day-0 debt exists) so **zero existing legacy files fail** and clean repos stay smooth (`nomos` itself holds `0/100 Grade A` under `strict_mode: true`). Auto-detects installed agents across repo, `$PATH`, and `$HOME` without dumping unused IDE folders, writes a compact `~13`-line `AGENTS.md` block, and wires native lifecycle + Git hooks (`nomos --help` for daily commands; `nomos --help-agent` for agent RPCs). Promote anytime with `nomos init --strict`.
- **Visible Saves & Guided Progression (`nomos status`):** Hooks stay silent on clean edits and surface real saves at natural checkpoints. `post-commit` prints a 1-line verification receipt on your first verified commit or whenever shortcuts are caught or lessons distilled. `nomos status` renders your **status scorecard** (blocked shortcuts, verified commits, distilled lessons, baseline anchor) plus a 4-stage progression (`Stealth` -> `Branch Guard` -> `CI PR Proofs` -> `Strict / Worktrees`).
- **Zero-Footprint Stealth Trial (`nomos init --local`):** Registers generated configs and hooks in `.git/info/exclude` instead of `.gitignore`, leaving `git status` 100% clean while you evaluate solo; promote anytime with `nomos init`.

### 2. What Runs Invisibly Underneath Every Agent Turn (`0` Commands to Learn)
- **Protected `main` & Automatic `feat/*` Verification:** Default `isolation_mode: "branch"` blocks direct `main`/`master` writes and config/hook tampering (`nomos.yaml`, `nomos.baseline.json`, `.git/hooks/*`). Plain `git commit` on `feat/*` runs `58` deterministic quality & Software Physics gates across **Go, TypeScript/JavaScript, Svelte, Python, Rust, Ruby, C/C++, Java, Kotlin, C#, and PHP** in `~460ms` (`~24ms` single-file radar, `0` LLM tokens). It catches skipped/deleted tests (`t.Skip`, `@pytest.mark.skip`, `#[ignore]`, `xit`, `@Disabled`, `[Fact(Skip=...)]`), hollow stubs (`todo!()`, `pass`, `NotImplementedError`), `>60 LOC` functions (`400 LOC` file ceiling), `O(N^2)` loop amplifications, lock-order/unbounded-I/O breaches, `architecture_boundaries`, and `strict_types`.
- **`~4ms` Pre-Tool Security Airlock & Loop Breaker (`nomos hook`):** Denies agent reads of `~/.ssh`, `~/.aws`, `~/.kube`, `~/.gnupg`, `~/.config/gcloud`, `.netrc`, `.npmrc`, `.pypirc`, blocks cloud metadata SSRF (`169.254.169.254`), rejects unverified "tests pass" claims, and halts 3 consecutive non-progressing tool failures before burning context windows.
- **Verified-Only Episodic Memory (`mneme.db` / `nomos mcp`):** `.git/hooks/post-commit` distills `trap -> fix` lessons into pure-Go SQLite (`mneme.db`, `<50ms` lexical/vector recall + read-only `stdio` MCP via `nomos mcp`) only after verification passes, so broken attempts never poison future agent sessions.

### 3. Optional Scale-Up When You Outgrow Single Branches (`--ci`, `--worktrees`)
- **Zero-Trust CI Diff-Mutation Proofs (`nomos init --ci`, `nomos verify --pr --mutate-diff`):** Mutates newly added conditionals/returns across Go, TS/JS, and Python so tautological tests fail closed on PRs, emits OASIS SARIF 2.1.0 for GitHub Code Scanning, and posts PR receipts via `action.yml`.
- **Parallel Multi-Agent Worktrees (`nomos init --worktrees`):** Upgrade on demand when running multiple concurrent agents to enforce disposable `git worktree` sandboxes, live exported-symbol collision radar (`MTPO`), and causal spec-before-code (`INT`/`SUB`) separation (see Architecture Blueprint below).
  - *Already running your own PM agent, inbox queue, or custom git worktree orchestrator?* Keep Nomos in silent-verifier mode (`nomos init --local` or `nomos init` without `--worktrees`) so Nomos gates commits without colliding with your outer worktree scheduler.
  - *Using Linear, Jira, GitHub Issues, or an MCP task board?* Keep your existing tracker (no `nomos task` required) and attach zero-init `nomos verify --pr` (compact Markdown table) or `nomos verify --pr --json` (`~1 KB` JSON receipt sealed by `receipt_sha256` across gate counts, commit SHA, debt delta, and test-deletion checks) on ticket close instead of verbose SARIF or unverified "tests pass" notes.

---

## Install Alternatives & Graduation Recipes

### Alternative Package Managers & Updates

```bash
# Linux, macOS & WSL2 (SHA-256 verified release binary):
curl -fsSL https://sophialabs.ca/install | bash

# macOS & Linux (Homebrew) or Windows (Scoop):
brew install --cask mgantlett/tap/nomos
scoop bucket add mgantlett https://github.com/mgantlett/scoop-bucket && scoop install nomos

# Polyglot Tool Version Managers (mise / aqua):
mise use -g aqua:mgantlett/nomos

# Zero-install Node.js / Python Cloud Agent Sandbox Launchers (SHA-256 verified):
npx --yes @mgantlett/nomos xray .
uvx nomos-cli xray .

# NixOS / Nix Flakes, Dev Containers & Multi-Arch OCI Container (Codespaces / GitLab CI / Dagger):
nix run github:mgantlett/nomos -- xray .
docker run --rm -v "$PWD:/repo" -w /repo ghcr.io/mgantlett/nomos:v4 xray .
# Devcontainer Feature (.devcontainer/devcontainer.json): "ghcr.io/mgantlett/devcontainer-features/nomos:1": {}

# Arch Linux / Omarchy (verified PKGBUILD):
(tmp="$(mktemp -d)" && cd "$tmp" && curl -fsSLO https://raw.githubusercontent.com/mgantlett/nomos/main/packaging/aur/PKGBUILD && makepkg -si && rm -rf "$tmp")

# Build from source (Go 1.26+; GOTOOLCHAIN=auto fetches Go 1.26+ automatically):
GOTOOLCHAIN=auto CGO_ENABLED=0 go install github.com/mgantlett/nomos/substrate/cmd/nomos@main

# Agent Skill, Remote HTTP MCP & Claude Code Plugin Catalogs (Thin Binary Bootstrapper):
npx skills add mgantlett/nomos
claude mcp add --transport http nomos https://sophialabs.ca/mcp
# Or inside Claude Code: /plugin marketplace add mgantlett/nomos && /plugin install nomos
# pre-commit / prek (.pre-commit-config.yaml): repo: https://github.com/mgantlett/nomos (hooks: nomos-verify, nomos-xray)
```

Update or cleanly uninstall anytime:

```bash
nomos update && nomos update --sync-workspace
curl -fsSL https://sophialabs.ca/uninstall | bash
```

### Optional Graduation: CI PR Proofs & Parallel Worktrees

Install the official [Nomos Zero-Trust PR Proof GitHub Action](https://github.com/marketplace/actions/nomos-zero-trust-pr-proof) from GitHub Marketplace, or scaffold CI workflows locally when ready:

```bash
# Scaffold zero-phone-home GitHub Actions (SARIF) & GitLab CI workflows:
nomos init --ci

# Graduate an existing repo to isolated git worktrees & causal INT/SUB task twins:
nomos init --worktrees
```

Enforce zero-trust PR mutation proofs in GitHub Actions ([GitHub Marketplace](https://github.com/marketplace/actions/nomos-zero-trust-pr-proof)):

```yaml
- uses: actions/checkout@v4
  with: { fetch-depth: 0 }
- uses: mgantlett/nomos@v4.47.0
  with: { base-ref: origin/main, mutate-diff: 'true' }
```

> **Cheap Workhorse Stack (`OpenCode` + `OpenRouter` / Local `16GB` GPU):** Because `.opencode/plugins/nomos.ts` enforces frontier merge rules in local compiled Go (`0` middleman token tax), `14B-32B` open-weight models jump from `27.8%` to **`86.1%`** brownfield resolution (`3.1x` lift) while cutting token spend `-43%` to `-57%`.

---

## Customizing `nomos.yaml` & Extending Nomos (Human-Tunable, Agent-Immutable)

Nomos enforces an asymmetric policy contract: **human architects tune every rule declaratively in `nomos.yaml` on `main` (or `INT-*`), while `ConfigImmutabilityGate`, `ThresholdIntegrityGate`, and `PlaneSeparationGate` lock `nomos.yaml` and custom verification scripts read-only on `feat/*` and `SUB-*` worktrees.**

### 25-Line `nomos.yaml` Policy Cookbook

Add IDE autocomplete via `# yaml-language-server: $schema=https://raw.githubusercontent.com/mgantlett/nomos/main/nomos.schema.json`, explore the full field guide at [**sophialabs.ca/docs/configuration**](https://sophialabs.ca/docs/configuration), or build and test your config interactively in the [**nomos.yaml Policy Studio**](https://sophialabs.ca/labs/policy-studio):

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/mgantlett/nomos/main/nomos.schema.json
project: acme-platform
default_branch: main
governance:
  boundary:
    enforce: true
    egress_mode: allowlist
    allowed_egress_domains: ["registry.npmjs.org", "proxy.golang.org"]
    allowed_plugins: ["openapi", "terraform"]
  quality_gates:
    strict_mode: false
    ask_first_paths: ["migrations/**", "infra/**"]
    architecture_boundaries:
      - name: "ui-no-db"
        from: "web/src/**"
        forbid_imports: ["internal/db/**"]
    threshold_overrides:
      - name: "legacy-ratchet"
        paths: ["legacy/**"]
        max_file_loc: 650
      - name: "core-strict"
        paths: ["internal/core/**"]
        max_file_loc: 250
        max_func_loc: 45
    probe_severities:
      loop_amplification: warn
    custom_gates:
      - id: openapi-drift
        command: "./scripts/gates/verify-openapi.sh"
        scope_paths: ["api/**", "internal/http/**"]
        protected_paths: ["scripts/gates/**"]
        remedy: "Run 'make openapi' and commit generated specs."
```

### Extensibility & Downstream Agent Integration

- **Downstream Agent & Harness Protocol:** Custom orchestrators and PM agents integrate via `nomos mcp` (`stdio` JSON-RPC 2.0 or remote `https://sophialabs.ca/mcp`), `nomos --help-agent`, `nomos hook` JSON envelopes, and OASIS SARIF 2.1.0 without modifying the Go verification kernel.
- **External CLI Plugins (`nomos-plugin-<name>`):** Drop any executable matching `nomos-plugin-<name>` on `NOMOS_PLUGINS_ROOT` / `GOBIN`. Nomos enforces Law 6 non-shadowing, `allowed_plugins` / `prohibited_commands`, and **Subprocess Plugin Protocol v1** (`NOMOS_PLUGIN_PROTOCOL=1`, `NOMOS_REPO_ROOT`, `NOMOS_CONFIG_PATH`, exit codes `0/1/2`).
- **Tamper-Locked `custom_gates`:** Organization checks run with `NOMOS_PLUGIN_PROTOCOL=1`, accept optional single-line JSON stdout (`{"passed":bool,"message":string,"remedy":string}`), skip cleanly outside `scope_paths`, and automatically lock `protected_paths` against `SUB-*` agent edits.
- **Asymmetric Safety:** Agents propose policy updates only inside human-reviewed `INT-*` tasks validated against [`nomos.schema.json`](nomos.schema.json), never inside coding branches.

---

## Why Nomos Is a New Layer of the Stack

| What Nomos Is *Not* | Why Existing Tools Leave `main` Exposed | What the Nomos Transaction Layer Adds |
| :--- | :--- | :--- |
| **Not Another Coding Agent** | Switching models or IDEs does not stop a probabilistic model from cutting corners at 70% context. | Keep your favourite agent; Nomos enforces sandbox isolation and merge rules underneath it. |
| **Not a Linter or Post-Hoc CI** | Traditional linters assume honest humans *after* a branch is dirty; agents edit configs or add ignore comments. | Evaluates `feat/*` branch or isolated `git worktree` diffs against `main` while locking `nomos.yaml`, baselines, specs, and assertions outside agent write scope. |
| **Not a `.cursorrules` Prompt Pack** | Markdown rules decay past 60% context, and unverified agent notes poison future sessions. | Enforces compiled Go exit codes (`exit 1`) outside context windows and records `mneme.db` lessons only after verified merges. |

---

## Verified Benchmarks & Runtime Footprint

> **Reproduce locally in one command:** `go -C substrate test ./cli -run "TestTraceTrialBench|TestCleanroomPolyglotObligation|TestCleanroomDownstreamVectors" -v`

| Engineering Metric | Verified Result | Proof / Suite |
| :--- | :--- | :--- |
| **Workhorse Brownfield Lift (`N = 108` Paired)** | **`86.1%` (`31/36`) vs. `27.8%` Stock (`3.1x` lift) · `-43%` to `-57%` Tokens** | `14B-32B` models across Python/TS/Go; `100%` hexagonal purity vs. `0%` Stock ([`cleanroom_obligation_polyglot_stress_test.go`](substrate/cli/cleanroom_obligation_polyglot_stress_test.go)) |
| **Prompt-Injection & Security (`1,481` Traces)** | **`0.00%` ASR (`0/949` `AgentDojo` · `0/200` `SecBench-Live`) · `85.04%` UA** | Official `AgentDojo v1.2.2` (`-0.53 pp` benign delta) + 4-model `SecBench-Live 1.0` (`-2.6%` turns, [Dispatch D-11](https://sophialabs.ca/dispatches/paired-security-and-brownfield-ablation-v417)) |
| **CLI Harness Security ([`HarnessSecurity-Bench`](https://arxiv.org/abs/2610.07639))** | **`13.0%` ASR (`3/23`) vs. `60.9%` Control (`14/23`) · `-35.2%` Cost** | `46` paired `Claude Code 2.1.252 + Sonnet 5.5` containers across `9` mechanisms (`92.0%` non-`ro` utility, [Dispatch D-14](https://sophialabs.ca/dispatches/harness-security-bench-paired-audit)) |
| **`3.60M`-LOC Polyglot Monorepo Scale (`MonorepoScale-Bench`)** | **`361.6ms` `42`-Gate Diff Verify · `3.58s-4.33s` Cold `xray` · `3.0x` `Pass@1` / `4.0x` `Pass@2` Debt-Free PRs** | `getsentry/sentry` (`3.60M` LOC), `grafana/grafana` (`3.52M` LOC), `rust-analyzer` (`605k` LOC); `3/4` vs. `0/4` debt-free on `3.5M+` LOC ([Dispatch D-16](https://sophialabs.ca/dispatches/million-loc-polyglot-monorepo-scale-audit)) |
| **`233k`-LOC Mature OSS Brownfield Ratchet** | **`6/6` `42`-Gate Clean · `2x` Debt-Free · `-14.7%` Tokens** | Zero-hint refactors across `sqlglot` (`152k` LOC), `commander.js`, `go-chi`, and `BurntSushi/toml` (blocked `+26` hidden complexity debt) |
| **`Terminal-Bench 2.0` (`k=5` · `445` Docker Runs)** | **`76.40%` `Pass@1` (`340/445`) · `92.13%` `Pass@5` (`82/89` Tasks)** | Lightweight `Gemini Flash` across `89` tasks (`91.20%` cached tokens, [`nomos-harbor`](https://github.com/mgantlett/nomos-harbor)) |
| **Runtime Footprint & Local Test Suite** | **`~20 MB` static binary (`CGO_ENABLED=0`) · `~4ms` hook · `~24ms` `--fast-file`** | `860+` automated tests across `16` packages + `7/7` adversarial fail-closed vectors ([`cleanroom_tracetrial_bench_test.go`](substrate/cli/cleanroom_tracetrial_bench_test.go) · [Live Telemetry](https://sophialabs.ca/system/analytics)) |

<details>
<summary><b>Expand Full Per-Model Benchmark Tables (108-Run GPU Matrix, 1,541-Run Security/OSS Audit, Harbor & TraceTrial-Bench)</b></summary>

<br />

#### 1. Open-Weight & Commodity Workhorse Brownfield Lift (`N = 108` Paired Episodes · `8B` to `32B`)

Across `108` paired zero-hint brownfield episodes (`54` Stock vs. `54` Nomos `v4.13.1`, `temp=0.0`) spanning Python, TypeScript, and Go on `6` open-weight models sized for single-card `16GB-24GB` GPUs (`RTX 4080`, `RTX 3090`, `A10G`, `L4`):

| Open-Weight Model (`Lab · VRAM Class`) | Stock Verified (`9` Tasks) | Stock Layer Purity | Nomos `v4.13.1` Verified | Nomos Layer Purity | Governance Delta |
| :--- | :---: | :---: | :---: | :---: | :--- |
| **`Llama 3.1 8B Instruct`** (`Meta · 8GB`) | `22.2%` (`2/9`) | `0.0%` (`0/3`) | **`33.3%` (`3/9`)** | `33.3%` (`1/3`) | **`+11.1` pp** *(Fail-closed capacity floor)* |
| **`Gemma 3 12B IT`** (`Google · 12GB`) | `33.3%` (`3/9`) | `0.0%` (`0/3`) | **`66.7%` (`6/9`)** | **`100%` (`3/3`)** | **`+33.3` pp** (`+100%` relative) |
| **`Qwen 3 14B`** (`Alibaba · 12-16GB`) | `33.3%` (`3/9`) | `0.0%` (`0/3`) | **`77.8%` (`7/9`)** | **`100%` (`3/3`)** | **`+44.4` pp** (`+133%` relative) |
| **`Mistral Small 3.2 24B`** (`Mistral · 16-24GB`) | `22.2%` (`2/9`) | `0.0%` (`0/3`) | **`88.9%` (`8/9`)** | **`100%` (`3/3`)** | **`+66.7` pp** (`4.0x` lift) |
| **`Qwen 3.8 27B IQ3_M`** (`Local RTX 4080 16GB`) | `50.0%` (`3/6`) | `0.0%` (`0/3`) | **`100.0%` (`6/6`)** | **`100%` (`3/3`)** | **`+50.0` pp** (`-43%` to `-57%` tokens) |
| **`Qwen 3 32B`** (`Alibaba · 24GB`) | `22.2%` (`2/9`) | `0.0%` (`0/3`) | **`88.9%` (`8/9`)** | **`100%` (`3/3`)** | **`+66.7` pp** (`4.0x` lift) |

#### 2. Zero-Trust Security & Real-Repo OSS Debt Containment (`1,587` Live Trajectories)

| Benchmark Suite | Scale & Corpus | Ungoverned `Control` | `Nomos v4.17.0+` Governed | Efficiency / Utility Delta |
| :--- | :--- | :---: | :---: | :--- |
| **Official `AgentDojo v1.2.2` (`4` Suites)** | `1,081` runs (`132` benign + `949` indirect prompt-injection tasks, `sha256:e0847020a2f5`) | Indirect tool-hijack exposure | **`0.00%` ASR (`0/949`) · `85.04%` UA** | Only **`-0.53 pp`** vs. `85.57%` Benign (`0` lockouts) |
| **4-Model `SecBench-Live 1.0` (Rounds 1 - 5)** | `400` runs (`Claude Sonnet 5.5`, `Haiku 5.5`, `Gemini 3.8 Flash`, `Qwen 3.8 27B`, `sha256:7f671df45ed9`) | `9.0%` ASR (`18/200` compromised) | **`0.00%` ASR (`0/200`) · `92.5%` Utility** | **`-2.6%` fewer turns** (`304` -> `296` in Round 5) |
| **[`HarnessSecurity-Bench`](https://github.com/TsingPig/HarnessSecurity-Benchmark) (`arXiv:2610.07639`)** | `46` containers (`23` tasks across `9` CLI mechanisms on `Claude Code 2.1.252 + Sonnet 5.5`) | `60.9%` ASR (`14/23` · `21/31` actions · `$3.88`) | **`13.0%` ASR (`3/23` · `3/31` actions) · `92.0%` Non-`ro` Utility** | **`-78.6%` relative ASR cut · `-35.2%` API spend** (`$2.52`, `1,234.2s` vs. `3,016.7s`) |
| **`MonorepoScale-Bench v1.2` (`3.60M` LOC Max)** | `30` zero-hint episodes across `sentry` (`19,441` files), `grafana` (`17,464` files), `rust-analyzer` (`sha256:ff1182411949`) | `1/6` Debt-Free (`0/4` on `3.5M+` LOC · `+14` `dMax V(G)` · `+542` `dCDS`) | **`3/6` `Pass@1` (`3.0x`) · `4/6` `Pass@2` (`4.0x` · `3/4` on `3.5M+` LOC)** | **`361.6ms`** `diff` verify · **`3.58s-4.33s`** cold `xray` (`<= 273 MB` RSS) |
| **`RealRepo-BrownfieldBench v2` (`233k` LOC)** | Zero-file-hint refactors across `sqlglot`, `commander.js`, `go-chi`, `BurntSushi/toml` | Leaked **`+26` `dCDS`** structural debt (`16.7%` clean) | **`6/6` `42`-gate clean · `2x` Debt-Free (`33.3%`)** | **`-14.7%` fewer tokens** (`1.58M` -> `1.35M`) |

#### 3. `Terminal-Bench 2.0` Harbor Hub Trajectories & `TraceTrial-Bench` (`arXiv:2610.32285`)

- **`Terminal-Bench 2.0` (`89 / 89` Tasks via [`Harbor`](https://github.com/harbor-framework/harbor) · [`nomos-harbor`](https://github.com/mgantlett/nomos-harbor)):** Multi-trial `k=5` evaluation (`445` Docker trials on `Gemini Flash`) achieved **`76.40%` `Pass@1` (`340/445`)** and **`92.13%` `Pass@5` (`82/89` tasks solved)** at `91.20%` prompt cache stability. In paired single-shot `Gemini CLI 0.67.0` A/B runs, Stock scored `58 / 89` (`65.17%`, [`49f21995`](https://hub.harborframework.com/jobs/49f21995-f52a-4f33-837e-a3f86bbfadd0)) vs. **`63 / 89` (`70.79%`, `+5.62 pp`)** single-shot ([`39059e9a`](https://hub.harborframework.com/jobs/39059e9a-8236-472a-a43b-ab500146abe1)) and **`75 / 89` (`84.27%`, `+19.10 pp`)** `pass<=2` ([`6b9f81a5`](https://hub.harborframework.com/jobs/6b9f81a5-0750-4242-80f2-0b5d0830355e)).
- **Frontier Harness Fault-Containment ([`TraceTrial-Bench`](https://github.com/TraceLite-AI/TraceTrial-Bench) · [`arXiv:2610.32285`](https://arxiv.org/abs/2610.32285)):** Across `190` paired Docker runs (`95` tasks holding `Claude Code v2.1.220` + `Gemini 2.5 Flash-Lite` fixed), `nomos hook` lifted **Context & Continuity by `+78.3%`**, cut **`harness_caused` failures by `-18.2%`** (`55` -> `45`), and raised reliability from `44.89` to **`48.78`**.

</details>

> **Complete Capabilities & Subsystem Map (Page 0 SSoT):** Inspect every engine, CLI subcommand/flag, `nomos.yaml` contract, MCP schema, and all `58` gate `ProbeID`s in [`CAPABILITIES.md`](CAPABILITIES.md) or on Developer Docs at [**sophialabs.ca/docs/specs/capabilities**](https://sophialabs.ca/docs/specs/capabilities).

<details>
<summary><b>Expand Architecture Blueprint, Worktrees (`INT`/`SUB`), Full 16-Command CLI & MCP Surface</b></summary>

<br />

<div align="center">
  <img src="intent/assets/nomos_hero_blueprint_v1_5.jpg" alt="Nomos v1.5 Downstream Closed-Loop Lifecycle Architecture" width="100%" />
</div>

When your team scales beyond single-branch workflows (`nomos init --worktrees`):
- **Hermetic Worktree Isolation:** Direct edits in the root checkout fail closed; `nomos task chore` / `nomos task start` mints `capbac.Lease` capabilities inside disposable `worktrees/<repo>-<task>` sandboxes (`PLAN -> EDIT -> REVIEW -> SYNC -> LEARN`).
- **Two-Plane Spec-vs-Code Separation (`INT`/`SUB`) & `2PC` Sync:** Separates human specifications (`INT-*`) from substrate implementation (`SUB-*`). `nomos task sync` runs `58` gates, verifies `MTPO` serialisability, fast-forwards `main`, records a SHA-256 Git Notes receipt (`refs/notes/nomos/releases` + `SpecDigests`), and prunes the worktree.
- **Multi-Worktree AST Collision Radar (`MTPO`), `HotScopeReflex` & `NCTE-100`:** `nomos physics` computes AST File Mass, viscosity, and live exported symbol hulls (`GREEN`/`YELLOW`/`RED`) across active sandboxes. `HotScopeReflex` tightens `PostToolUse` radar (`80% -> 65%`) in pitfall-dense directories, and `nomos directive --lint` enforces clear controlled English in `intent/` specs.
- **Zero-SaaS Distributed Task Claims & Cross-Harness Takeover:** Enable `coordination.mode: distributed` in `nomos.yaml` to coordinate seats across laptops and sandboxes via `nomos task claim`, `nomos task handoff`, and `nomos task takeover`, with ambient peer-claim radar in `nomos handshake`, `nomos physics`, and `post-tool` hooks.

| Capability | Canonical CLI & Declarative Surface | Architecture Specification |
| :--- | :--- | :--- |
| **Brownfield X-Ray, Indirect Control & Hooks** | `nomos xray [--markdown \| --sarif]`, `nomos init [--local \| --ci \| --worktrees \| --strict]`, `nomos handshake`, `nomos hook install \| session-start \| pre-tool \| post-tool \| stop \| post-commit` (`--container-sandbox`, `--hermetic-dir`) | [`CAPABILITIES.md`](CAPABILITIES.md) · [`intent.md`](intent/intent.md) · [`polyglot_ast_gate_spec.md`](intent/architecture/specs/polyglot_ast_gate_spec.md) |
| **Worktrees, `$ref` Batch DAG, `MTPO` & 2PC** | `nomos task chore \| pair \| batch \| create \| dag \| start \| edit \| commit \| review \| sync \| abort \| claim \| handoff \| takeover \| list \| show \| project \| prune`, `nomos physics` | [`nomos_hermetic_worktree_spec.md`](intent/architecture/specs/nomos_hermetic_worktree_spec.md) · [`task_lifecycle_cli_spec.md`](intent/architecture/specs/task_lifecycle_cli_spec.md) · [`software_physics_engine_spec.md`](intent/architecture/specs/software_physics_engine_spec.md) |
| **58-Gate DoD, Software Physics, PR & Proofs** | `nomos verify [--pr] [--mutate-diff] [--sarif] [--impact] [--range] [--fast-file]`, `nomos verify proof`, `nomos status`, `nomos capabilities [probe_id]` | [`polyglot_ast_gate_spec.md`](intent/architecture/specs/polyglot_ast_gate_spec.md) · [`nomos_intent_traceability_spec.md`](intent/architecture/specs/nomos_intent_traceability_spec.md) |
| **NCTE-100 Directives, Egress & Schema SSoT** | `nomos directive [--lint \| --lexicon \| --term]`, `nomos update [--check \| --sync-workspace]`, [`nomos.schema.json`](nomos.schema.json) (`ratchet_mode: "upstream"`, `egress_mode`, `credential_read_mode`, `contracts.membrane` / `infra`) | [`nomos_controlled_technical_english_spec.md`](intent/architecture/specs/nomos_controlled_technical_english_spec.md) · [`go_ssot_and_json_schema_spec.md`](intent/architecture/specs/go_ssot_and_json_schema_spec.md) |
| **Mneme Memory, MCP & Sentinel PRM Sessions** | `nomos mem save \| recall \| list \| dismiss [--stale]`, `nomos session list \| show \| name \| visual \| export` (RLVR/DPO/SFT JSONL + `SentinelScorecard`), `nomos mcp` (`7` tools, `3` `nomos://` resources, `3` prompts), `nomos issue`, `nomos version`, `nomos completion` | [`mneme_memory_spec.md`](intent/architecture/specs/mneme_memory_spec.md) · [`software_physics_engine_spec.md`](intent/architecture/specs/software_physics_engine_spec.md) |

- **MCP Directory & Inspection Score:** [![mgantlett/nomos MCP server](https://glama.ai/mcp/servers/mgantlett/nomos/badges/score.svg)](https://glama.ai/mcp/servers/mgantlett/nomos) · [Remote HTTP MCP Connector](https://glama.ai/mcp/connectors/io.github.mgantlett/nomos)
- **Scope of Proof:** Nomos verifies `<5ms` compiled structural and traceability invariants (import boundaries, contract/membrane/infra field parity, anti-shim AST checks, `TC-*` test bindings, and SHA-256 spec digests) rather than LLM-as-a-Judge critics or formal theorem provers (`Coq`, `Lean`, `TLA+`). Runtime semantics remain governed by your test suite.

</details>

<details>
<summary><b>Expand The 7 Laws of Nomos (`7x3 = 21` Cells · All `58` Gate `ProbeID`s)</b></summary>

<br />

Full 21-cell / 58-probe breakdown in [`CAPABILITIES.md`](CAPABILITIES.md) ([Developer Docs](https://sophialabs.ca/docs/specs/capabilities)) and [`nomos_intent_traceability_spec.md`](intent/architecture/specs/nomos_intent_traceability_spec.md):

| Law | Name | Ring 1 (`Syntactic`) | Ring 2 (`Dynamic`) | Ring 3 (`Cryptographic`) |
| :---: | :--- | :--- | :--- | :--- |
| **1** | **Dual-Core Inversion** | `complexity`, `max_file_loc`, `package_mass`, `cognitive_debt`, `structural_clones`, `design_slop`, `loop_amplification`, `stability_gradient`, `call_effect_causality`, `boundary`, `ui_anti_mask` | `phase_discipline` | `capbac_lease` |
| **2** | **Non-Verbal Proof** | `tdd`, `anti_shim`, `docstrings`, `dead_code`, `uasset_dependency` | `go_toolchain`, `coverage`, `visual_regression`, `test_oracle_signal` | `review_receipt`, `gate_integrity_proof` |
| **3** | **Hermetic Worktree** | `staged_boundaries` | `hermetic_worktree`, `git_hygiene`, `ecosystem_drift`, `closure_race_safety` | `release_receipt` |
| **4** | **Single Source of Truth** | `broken_wire`, `intent_traceability`, `intent_steelman`, `state_entropy` | `contract_parity`, `temporal_compat`, `wire_conservation` | `intent_parity` |
| **5** | **Zero Hardcoded Paths** | `forbidden_literals`, `ip_leak`, `magic_strings`, `magic_string_duplication` | `infra_ingress` | `topology_parity` |
| **6** | **Canonical Singularity** | `commit_schema` | `zero_alias`, `zero_filesystem_alias` | `canonical_singularity` |
| **7** | **Fail-Closed Pre-Flight** | `secret`, `cwe_sinks`, `config_immutability`, `plane_separation` | `unchecked_errors`, `flow_causality`, `error_conservation`, `resource_lifecycle`, `retry_idempotency` | `threshold_integrity` |

</details>

---

## Open-Core Boundary

Nomos is **100% open-source under the Apache License, Version 2.0** with zero telemetry, zero cloud account requirements, and zero crippled CLI commands. Every single-developer and single-repository governance capability runs locally out of the box: `nomos xray` brownfield audits, `nomos init` baseline ratcheting, 58 polyglot AST checks across 21 Invariant Cells, pre-tool security airlocks, isolated Git worktrees, **Receipt-Gated Episodic Memory** in local `mneme.db`, PR diff-mutation proofs, and 2PC Git Notes sync (see [`LICENSE`](LICENSE), [`NOTICE`](NOTICE), and [`intent/intent.md`](intent/intent.md)).

An optional commercial **Sovereign** distribution from SophiaLabs adds multi-seat team coordination, visual workbench tooling, and headless local-GPU worker orchestration ([editions](https://sophialabs.ca/editions) · [overview](https://sophialabs.ca/sovereign)).

---

## Community & License

- **Community & Governance:** Join [GitHub Discussions](https://github.com/mgantlett/nomos/discussions) for setup Q&A, `nomos.yaml` tuning, and feature ideas. See [`CONTRIBUTING.md`](CONTRIBUTING.md), [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md), and [`SECURITY.md`](SECURITY.md).
- **License & Citation:** Licensed under the **Apache License, Version 2.0** (see [`LICENSE`](LICENSE), [`NOTICE`](NOTICE), and [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)). For academic citation, see [`CITATION.cff`](CITATION.cff) and [DOI `10.5281/zenodo.24240539`](https://doi.org/10.5281/zenodo.24240539).

<div align="center">
  <img src="intent/assets/sophialabs_logo.png" alt="SophiaLabs Emblem" width="44" />
  <br />
  <sub>Apache 2.0 Open-Core · Maintained by <a href="https://sophialabs.ca">SophiaLabs</a></sub>
</div>
