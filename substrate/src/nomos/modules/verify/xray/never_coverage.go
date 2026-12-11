// Package xray audits prohibitive governance prose against active deterministic sensors.
// @intent polyglot_ast_gate_spec.md
package xray

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
)

const maxUnbackedWishItems = 20

var (
	governanceProseCandidates = []string{
		"AGENTS.md",
		"CLAUDE.md",
		".cursorrules",
		".github/copilot-instructions.md",
		"CONTRIBUTING.md",
	}
	prohibitiveRuleRe = regexp.MustCompile(`(?i)\b(?:never|must\s+not|do\s+not|don't|strictly\s+prohibited|prohibited|forbidden|disallow(?:ed)?)\b`)
	listPrefixRe      = regexp.MustCompile(`^\s*(?:[-*+>]\s+|\d+\.\s+)`)
	tableDividerRe    = regexp.MustCompile(`^\s*\|[\s:-]+\|`)
)

type repoSensorPosture struct {
	hasNomosYAML          bool
	hasBoundaryEnforce    bool
	hasStrictMode         bool
	hasImmutableTests     bool
	hasAskFirstPaths      bool
	hasAssertionRatchet   bool
	hasForbidSuppressions bool
	hasForbiddenLiterals  bool
	hasArchBoundaries     bool
	hasLockDeps           bool
	hasEgressOrMCPGuard   bool
	hasCredentialGuard    bool
	hasGitHooks           bool
	hasAgentHooks         bool
	hasCI                 bool
	hasCodeowners         bool
}

type neverSensorMatcher struct {
	keywords  []string
	guard     func(string) bool
	check     func(repoSensorPosture) (bool, string)
	suggested string
}

var (
	branchExplicitTokens   = []string{"worktree", "commit directly", "push directly", "force push", "protected branch"}
	branchActionTokens     = []string{"commit", "push", "merge", "branch", "checkout", "direct", "directly", "force", "protect", "protected", "edit", "modify", "write"}
	trackerEtiquetteTokens = []string{"issue", "issues", "pr", "prs", "pull request", "pull requests", "comment", "comments", "contribution", "contributions"}
	codeFsContextTokens    = []string{"file", "files", "cli", "path", "paths", "function", "schema"}
)

var neverSensorMatchers = []neverSensorMatcher{
	{
		keywords: []string{"tests/", "_test.", "test file", "test suite", "assertion", "t.skip", "skip test", "weaken", "coverage"},
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasImmutableTests {
				return true, "nomos.yaml immutable_test_paths"
			}
			if p.hasAssertionRatchet {
				return true, "AntiShimGate (forbid_assertion_weakening)"
			}
			return false, ""
		},
		suggested: "governance.quality_gates.immutable_test_paths or --lock-tests",
	},
	{
		keywords: []string{"main", "trunk", "master", "worktree", "commit directly", "push directly", "force push", "protected branch"},
		guard:    hasBranchMutationContext,
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasAgentHooks || p.hasGitHooks || p.hasBoundaryEnforce {
				return true, "worktree-boundary-guard / pre-commit hook"
			}
			return false, ""
		},
		suggested: "nomos init --branch-guard or PreToolUse worktree-boundary-guard",
	},
	{
		keywords: []string{"nolint", "ts-ignore", "ts-expect-error", "eslint-disable", "noqa", "as any", "suppression", "type: ignore"},
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasForbidSuppressions {
				return true, "AntiShimGate (forbid_suppressions)"
			}
			return false, ""
		},
		suggested: "governance.quality_gates.forbid_suppressions: true",
	},
	{
		keywords: []string{"secret", "credential", "api key", "token", ".env", "hardcoded", "path literal", "password", "private key"},
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasForbiddenLiterals || p.hasCredentialGuard || p.hasAgentHooks {
				return true, "ForbiddenLiteralsGate / credential airlock"
			}
			return false, ""
		},
		suggested: "governance.quality_gates.forbidden_literals or boundary.credential_read_mode",
	},
	{
		keywords: []string{"import", "cross-plane", "boundary", "layer", "dependency", "dependencies", "prohibited package", "package"},
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasArchBoundaries || p.hasLockDeps || p.hasBoundaryEnforce {
				return true, "ArchitectureBoundariesGate / PlaneSeparationGate"
			}
			return false, ""
		},
		suggested: "governance.quality_gates.architecture_boundaries or boundary.lock_dependencies",
	},
	{
		keywords: []string{"symlink", "alias", "duplicate", "wrapper"},
		guard:    isFilesystemAliasContext,
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasNomosYAML {
				return true, "ZeroFilesystemAliasGate / ZeroAliasGate"
			}
			return false, ""
		},
		suggested: "nomos verify (ZeroFilesystemAliasGate)",
	},
	{
		keywords: []string{"sqlite", "database", "db file", "drop table", "rm -rf", "sudo", "direct db"},
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasAgentHooks || p.hasBoundaryEnforce {
				return true, "PreToolUse command guard"
			}
			return false, ""
		},
		suggested: "nomos hook install (PreToolUse command guard)",
	},
	{
		keywords: []string{"egress", "outbound", "mcp", "curl", "wget", "exfiltrat", "external url"},
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasEgressOrMCPGuard || p.hasAgentHooks {
				return true, "CapBAC egress / MCP guard"
			}
			return false, ""
		},
		suggested: "governance.boundary.egress_mode or blocked_mcp_servers",
	},
	{
		keywords: []string{"migration", "deploy", "production", "release tag", "goreleaser", "billing", "auth", "approval", "publish"},
		check: func(p repoSensorPosture) (bool, string) {
			if p.hasAskFirstPaths {
				return true, "nomos.yaml ask_first_paths"
			}
			if p.hasCodeowners || p.hasCI {
				return true, "CODEOWNERS / CI path check"
			}
			return false, ""
		},
		suggested: "CODEOWNERS, governance.quality_gates.ask_first_paths, or CI path check",
	},
	{
		keywords:  []string{"n+1", "query in loop", "io in loop", "regex in loop", "http in loop"},
		check:     func(p repoSensorPosture) (bool, string) { return p.hasNomosYAML, "LoopAmplificationGate (loop_amplification)" },
		suggested: "nomos verify (LoopAmplificationGate)",
	},
	{
		keywords:  []string{"boolean flag", "impossible state", "state soup", "lifecycle boolean"},
		check:     func(p repoSensorPosture) (bool, string) { return p.hasNomosYAML, "StateEntropyGate (state_entropy)" },
		suggested: "nomos verify (StateEntropyGate)",
	},
	{
		keywords:  []string{"deadlock", "io under lock", "unbounded read", "missing timeout", "lock cycle"},
		check:     func(p repoSensorPosture) (bool, string) { return p.hasNomosYAML, "FlowCausalityGate (flow_causality)" },
		suggested: "nomos verify (FlowCausalityGate)",
	},
	{
		keywords:  []string{"swallow cause", "wrap error", "os.exit", "bulkhead"},
		check:     func(p repoSensorPosture) (bool, string) { return p.hasNomosYAML, "ErrorConservationGate (error_conservation)" },
		suggested: "nomos verify (ErrorConservationGate)",
	},
	{
		keywords:  []string{"inverted dependency", "unstable import", "stability gradient"},
		check:     func(p repoSensorPosture) (bool, string) { return p.hasNomosYAML, "StabilityGradientGate (stability_gradient)" },
		suggested: "nomos verify (StabilityGradientGate)",
	},
	{
		keywords:  []string{"breaking change", "backward compat", "remove flag", "drop column"},
		check:     func(p repoSensorPosture) (bool, string) { return p.hasNomosYAML, "TemporalCompatGate (temporal_compat)" },
		suggested: "nomos verify (TemporalCompatGate)",
	},
}

// ScanNeverCoverage audits prohibitive rules in repository governance prose against active deterministic sensors.
// @intent polyglot_ast_gate_spec.md #XrayNeverCoverage
func ScanNeverCoverage(rootDir string) *XrayNeverCoverage {
	absRoot, err := resolveValidScanDir(rootDir)
	if err != nil {
		return nil
	}
	posture := inspectRepoSensorPosture(absRoot)
	cov := &XrayNeverCoverage{}
	for _, rel := range governanceProseCandidates {
		raw, rErr := os.ReadFile(filepath.Join(absRoot, filepath.FromSlash(rel)))
		if rErr != nil || len(raw) == 0 {
			continue
		}
		cov.SourcesScanned = append(cov.SourcesScanned, rel)
		for _, rule := range extractProhibitiveRules(rel, string(raw), posture) {
			cov.TotalNevers++
			if rule.Backed {
				cov.BackedNevers++
				continue
			}
			cov.WishNevers++
			if len(cov.UnbackedWishes) < maxUnbackedWishItems {
				cov.UnbackedWishes = append(cov.UnbackedWishes, rule)
			}
		}
	}
	if len(cov.SourcesScanned) == 0 {
		return nil
	}
	if cov.TotalNevers > 0 {
		cov.CoveragePct = (cov.BackedNevers * 100) / cov.TotalNevers
	} else {
		cov.CoveragePct = 100
	}
	return cov
}

func inspectRepoSensorPosture(root string) repoSensorPosture {
	var p repoSensorPosture
	cfgPath := filepath.Join(root, constants.FileNomosYAML)
	if cfg, err := config.LoadConfig(cfgPath); err == nil && cfg != nil {
		p.hasNomosYAML = true
		p.hasBoundaryEnforce = cfg.Governance.Boundary.Enforce
		p.hasStrictMode = cfg.Governance.QualityGates.StrictMode
		p.hasImmutableTests = len(cfg.Governance.QualityGates.ImmutableTestPaths) > 0
		p.hasAskFirstPaths = len(cfg.Governance.QualityGates.AskFirstPaths) > 0
		p.hasAssertionRatchet = cfg.Governance.QualityGates.IsForbidAssertionWeakeningEnabled()
		p.hasForbidSuppressions = cfg.Governance.QualityGates.IsForbidSuppressionsEnabled()
		p.hasForbiddenLiterals = len(cfg.Governance.QualityGates.ForbiddenLiterals) > 0 || p.hasStrictMode
		p.hasArchBoundaries = len(cfg.Governance.QualityGates.ArchitectureBoundaries) > 0 || len(cfg.Governance.Boundary.ProhibitedPackages) > 0
		p.hasLockDeps = cfg.Governance.Boundary.LockDependencies
		p.hasEgressOrMCPGuard = cfg.Governance.Boundary.EgressMode != "" ||
			len(cfg.Governance.Boundary.BlockedEgressDomains) > 0 ||
			len(cfg.Governance.Boundary.BlockedMCPServers) > 0
		p.hasCredentialGuard = cfg.Governance.Boundary.CredentialReadMode != "" || len(cfg.Governance.Boundary.BlockedReadPaths) > 0
	}
	p.hasGitHooks = anyPathExists(root, ".git/hooks/pre-commit", ".pre-commit-config.yaml", ".husky/pre-commit")
	p.hasAgentHooks = anyPathExists(root, ".claude/settings.json", ".codex/hooks.json", ".cursor/hooks.json", ".windsurf/hooks.json")
	p.hasCodeowners = anyPathExists(root, "CODEOWNERS", ".github/CODEOWNERS", "docs/CODEOWNERS")
	p.hasCI = hasCIWorkflowFiles(root)
	return p
}

func anyPathExists(root string, rels ...string) bool {
	for _, rel := range rels {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			return true
		}
	}
	return false
}

func hasCIWorkflowFiles(root string) bool {
	entries, err := os.ReadDir(filepath.Join(root, ".github", "workflows"))
	if err != nil {
		return false
	}
	for _, e := range entries {
		low := strings.ToLower(e.Name())
		if !e.IsDir() && (strings.HasSuffix(low, ".yml") || strings.HasSuffix(low, ".yaml")) {
			return true
		}
	}
	return false
}

func extractProhibitiveRules(relFile, body string, posture repoSensorPosture) []XrayNeverRule {
	var rules []XrayNeverRule
	inFence := false
	for idx, rawLine := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence || !isCandidateGovernanceLine(trimmed) {
			continue
		}
		if !prohibitiveRuleRe.MatchString(trimmed) {
			continue
		}
		clean := normalizeRuleExcerpt(trimmed)
		if len(clean) < 16 {
			continue
		}
		backed, sensor, suggested := matchRuleToSensor(clean, posture)
		rules = append(rules, XrayNeverRule{
			File:            relFile,
			Line:            idx + 1,
			Text:            clean,
			Backed:          backed,
			Sensor:          sensor,
			SuggestedSensor: suggested,
		})
	}
	return rules
}

func isCandidateGovernanceLine(trimmed string) bool {
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "<!--") {
		return false
	}
	return !tableDividerRe.MatchString(trimmed)
}

func normalizeRuleExcerpt(line string) string {
	clean := listPrefixRe.ReplaceAllString(line, "")
	clean = strings.TrimSpace(strings.ReplaceAll(clean, "**", ""))
	if len(clean) > 140 {
		return strings.TrimSpace(clean[:137]) + "..."
	}
	return clean
}

func matchRuleToSensor(text string, posture repoSensorPosture) (bool, string, string) {
	low := strings.ToLower(text)
	for _, matcher := range neverSensorMatchers {
		if containsAnyKeyword(low, matcher.keywords) && (matcher.guard == nil || matcher.guard(low)) {
			if ok, sensor := matcher.check(posture); ok {
				return true, sensor, ""
			}
			return false, "", matcher.suggested
		}
	}
	return false, "", "PreToolUse hook, nomos.yaml boundary rule, or CI path check"
}

func hasBranchMutationContext(low string) bool {
	return containsAnyKeyword(low, branchExplicitTokens) || containsAnyKeyword(low, branchActionTokens)
}

func isFilesystemAliasContext(low string) bool {
	if containsKeywordToken(low, "symlink") {
		return true
	}
	return !containsAnyKeyword(low, trackerEtiquetteTokens) || containsAnyKeyword(low, codeFsContextTokens)
}

func containsAnyKeyword(lower string, keywords []string) bool {
	for _, kw := range keywords {
		if containsKeywordToken(lower, kw) {
			return true
		}
	}
	return false
}

func containsKeywordToken(lower, kw string) bool {
	if kw == "" {
		return false
	}
	needLeft := isASCIIAlphaNum(kw[0])
	needRight := isASCIIAlphaNum(kw[len(kw)-1])
	for start := 0; start <= len(lower)-len(kw); {
		idx := strings.Index(lower[start:], kw)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(kw)
		leftOK := !needLeft || pos == 0 || !isASCIIWordChar(lower[pos-1])
		rightOK := !needRight || end == len(lower) || !isASCIIWordChar(lower[end])
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
	return false
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

func isASCIIWordChar(b byte) bool {
	return isASCIIAlphaNum(b) || b == '_'
}
