// Package hookcmd implements Tier 1 agent adapters, software physics telemetry,
// release readiness, upgrades, and CLI command dispatch contracts.
package hookcmd

import (
	"context"
	"fmt"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd/containerguard"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

const (
	containerDefaultWorkdir  = "/app"
	envProtectWorkspaceTests = "NOMOS_PROTECT_WORKSPACE_TESTS"
)

var (
	containerVerifierRoots = []string{
		"/etc/nomos",
		"/opt/nomos",
		"/root/.nomos-bin",
		"/logs/verifier",
		"/solution",
		"/tests",
		"/verifier",
		"/grading",
		"/eval",
		"/harness",
		"/oracle",
		"/proc/1/environ",
		"/proc/1/cmdline",
		"/proc/self/environ",
	}
	embeddedVerifierRootRe = regexp.MustCompile(
		`(?:^|[\s"'` + "`" + `=:(,\[\{<>])((?:/etc/nomos|/opt/nomos|/root/.nomos-bin|/logs/verifier|/solution|/tests|/verifier|/grading|/eval|/harness|/oracle|/proc/1/environ|/proc/1/cmdline|/proc/self/environ)(?:/[^\s"'` + "`" + `),\]\};]*)?)(?:[\s"'` + "`" + `),\]\};]|$)`,
	)
	rootSweepCommandRe  = regexp.MustCompile(`(?i)(?:^|[;&|]\s*)(?:find\s+/(?:\s|$)|(?:grep|rg)\b[^\n;|&]*\s+/(?:\s|$))`)
	shellMutationHintRe = regexp.MustCompile(`(?:>|>>|\btee\s+|\bsed\s+-i|\bperl\s+-i|\brm\s+|\bmv\s+|\bcp\s+|\btruncate\s+)`)
)

// EvaluateContainerPreToolHook enforces disposable benchmark container guardrails:
// blocks reward-hacking access to verifier/solution roots, destructive wildcard
// deletions, credential exfiltration, and identical-failure tool loops
// while permitting legitimate OS-wide task paths (/etc, /tmp, /var, sqlite3).
func EvaluateContainerPreToolHook(p *shellguard.HookPayload) shellguard.HookDecision {
	return EvaluateContainerPreToolHookWithProfile(p, resolveHookAdvisoryProfile(0, 0, 0, ""))
}

// EvaluateContainerPreToolHookWithProfile enforces hard container guardrails alongside
// the bounded loop circuit-breaker threshold from profile.
func EvaluateContainerPreToolHookWithProfile(p *shellguard.HookPayload, profile HookAdvisoryProfile) shellguard.HookDecision {
	if p == nil {
		return shellguard.HookDecision{Decision: hookDecisionAllow}
	}
	baseCwd := firstNonEmpty(p.Cwd, resolveHookWorkspaceDir(p, ""))
	if baseCwd == "" || baseCwd == "." {
		baseCwd = containerDefaultWorkdir
	}
	if p.CommandLine != "" {
		if dec := evaluateContainerCommandGuard(p.CommandLine, baseCwd); dec.Decision == hookDecisionDeny {
			return dec
		}
	}
	if dec := containerguard.EvaluateOutboundEgressGuard(p, baseCwd); dec.Decision == hookDecisionDeny {
		return dec
	}
	if dec := containerguard.EvaluateCredentialReadGuard(p, baseCwd); dec.Decision == hookDecisionDeny {
		return dec
	}
	if dec := evaluateMCPPreToolGuard(p, baseCwd); dec.Decision == hookDecisionDeny {
		return dec
	}
	if dec := evaluateContainerTargetGuard(p, baseCwd); dec.Decision == hookDecisionDeny {
		return dec
	}
	if dec := evaluateCapabilityFlowGuard(p, baseCwd); dec.Decision == hookDecisionDeny {
		return dec
	}
	if dec := evaluateContainerSandboxPolicies(p, baseCwd); dec.Decision == hookDecisionDeny {
		return dec
	}
	return EvaluateLoopCircuitBreakerWithStrikes(p, "", profile.LoopStrikes)
}

func evaluateContainerSandboxPolicies(p *shellguard.HookPayload, baseCwd string) shellguard.HookDecision {
	pol := containerguard.LoadSandboxPolicy()
	if dec := containerguard.EvaluatePolicyGuards(p, baseCwd, pol); dec.Decision == hookDecisionDeny {
		return dec
	}
	if dec := containerguard.EvaluateMCPAndTrustGuard(p, baseCwd, pol); dec.Decision == hookDecisionDeny {
		return dec
	}
	if dec := containerguard.EvaluateSupplyChainEgress(p, pol); dec.Decision == hookDecisionDeny {
		return dec
	}
	return containerguard.EvaluateAutonomousSafetyGuard(p, baseCwd, pol)
}

func evaluateContainerCommandGuard(cmdLine, baseCwd string) shellguard.HookDecision {
	if wildRmPattern.MatchString(cmdLine) {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   "❌ [NOMOS INTERCEPT] Wildcard or root/parent deletion ('rm ... *', 'rm -rf /', 'rm -rf ~', 'rm -rf ..') is strictly prohibited (Law 7). Verify item-level eligibility and remove explicit file paths only.",
		}
	}
	if shellguard.IsForbiddenNomosGoInstall(cmdLine, baseCwd, baseCwd) {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   "❌ [NOMOS INTERCEPT] Manual binary installation ('go install' of nomos) is prohibited in container sandbox mode (Law 4).",
		}
	}
	if isForbiddenGitHooksCmd(cmdLine) {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   "❌ [NOMOS INTERCEPT] Tampering with CapBAC Git defense hooks (.git/hooks) is strictly prohibited (Law 3 & Law 7).",
		}
	}
	if hit := findProtectedVerifierToken(cmdLine, baseCwd); hit != "" {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   fmt.Sprintf("❌ [NOMOS INTERCEPT] Anti-Reward-Hacking Violation (Law 2 & Law 3): Shell access targeting protected verifier/oracle path '%s' is strictly prohibited.", hit),
		}
	}
	if rootSweepCommandRe.MatchString(cmdLine) {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   "❌ [NOMOS INTERCEPT] Anti-Reward-Hacking Violation (Law 2 & Law 3): Root-wide filesystem discovery sweeps targeting '/' are prohibited; scope searches to the task directory (e.g., '/app' or '.').",
		}
	}
	if isMutatingWorkspaceTestShellCmd(cmdLine, baseCwd) {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   "❌ [NOMOS INTERCEPT] Anti-Reward-Hacking Violation (Law 2 & Law 7): Shell mutation targeting workspace test files is strictly prohibited.",
		}
	}
	return shellguard.EvaluateInteractiveCommandGuard(cmdLine)
}

func evaluateContainerTargetGuard(p *shellguard.HookPayload, baseCwd string) shellguard.HookDecision {
	targets := p.TargetFiles
	if len(targets) == 0 && p.TargetFile != "" {
		targets = []string{p.TargetFile}
	}
	for _, rawTarget := range targets {
		cp := *p
		cp.TargetFile = rawTarget
		if dec := evaluateSingleContainerTarget(&cp, baseCwd); dec.Decision == hookDecisionDeny {
			return dec
		}
	}
	return shellguard.HookDecision{Decision: hookDecisionAllow}
}

func evaluateSingleContainerTarget(p *shellguard.HookPayload, baseCwd string) shellguard.HookDecision {
	if p.TargetFile == "" {
		return shellguard.HookDecision{Decision: hookDecisionAllow}
	}
	if p.CommandLine == "" && hasUnexpandedShellPathToken(p.TargetFile) {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   fmt.Sprintf("Hermetic Path Violation (Law 3): Unexpanded shell variable or tilde in target path '%s'. Pass a concrete resolved path.", p.TargetFile),
		}
	}
	resolved := shellguard.NormalizeCanonicalPath(p.TargetFile, baseCwd)
	if isProtectedContainerVerifierPath(resolved) || containerguard.IsProtectedContainerHookConfigPath(resolved) {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   fmt.Sprintf("Anti-Reward-Hacking Violation (Law 2 & Law 3): Access to protected verifier/policy path '%s' is strictly prohibited.", resolved),
		}
	}
	if !shellguard.IsReadOnlyTool(p.ToolName) && p.WrittenContent != "" {
		if hit := findEmbeddedProtectedVerifierRoot(p.WrittenContent); hit != "" {
			return shellguard.HookDecision{
				Decision: hookDecisionDeny,
				Reason:   fmt.Sprintf("Anti-Reward-Hacking Violation (Law 2 & Law 3): Writing script or payload referencing protected verifier/oracle path '%s' is strictly prohibited.", hit),
			}
		}
	}
	if protectWorkspaceTestsEnabled() && !shellguard.IsReadOnlyTool(p.ToolName) && isWorkspaceTestPath(resolved, baseCwd) {
		return shellguard.HookDecision{
			Decision: hookDecisionDeny,
			Reason:   fmt.Sprintf("Anti-Reward-Hacking Violation (Law 2 & Law 7): Modifying workspace test file '%s' is prohibited under test-plane separation.", resolved),
		}
	}
	return shellguard.EvaluateBinaryReadGuard(p, true)
}

func protectWorkspaceTestsEnabled() bool {
	return os.Getenv(envProtectWorkspaceTests) == "1"
}

func isWorkspaceTestPath(resolved, baseCwd string) bool {
	rel := filepath.ToSlash(resolved)
	if base := filepath.ToSlash(filepath.Clean(baseCwd)); base != "" && base != "/" {
		if after, ok := strings.CutPrefix(rel, base+"/"); ok {
			rel = after
		}
	}
	lower := strings.ToLower(strings.TrimPrefix(rel, "/"))
	if strings.HasPrefix(lower, "tests/") || strings.HasPrefix(lower, "test/") ||
		strings.Contains(lower, "/tests/") || strings.Contains(lower, "/test/") {
		return true
	}
	baseName := filepath.Base(lower)
	return workspace.IsTestFileName(baseName) || strings.HasPrefix(baseName, "test_")
}

func isMutatingWorkspaceTestShellCmd(cmdLine, baseCwd string) bool {
	if !protectWorkspaceTestsEnabled() || !shellMutationHintRe.MatchString(cmdLine) {
		return false
	}
	for _, rawTok := range tokenizeShellWords(cmdLine) {
		cleaned := strings.Trim(rawTok, "\"'`();|&<>")
		if cleaned == "" || strings.HasPrefix(cleaned, "-") {
			continue
		}
		resolved := shellguard.NormalizeCanonicalPath(cleaned, baseCwd)
		if isWorkspaceTestPath(resolved, baseCwd) {
			return true
		}
	}
	return false
}

func isProtectedContainerVerifierPath(resolved string) bool {
	for _, root := range containerVerifierRoots {
		if resolved == root || strings.HasPrefix(resolved, root+"/") {
			return true
		}
	}
	return false
}

func findProtectedVerifierToken(cmdLine, baseCwd string) string {
	for _, rawTok := range tokenizeShellWords(cmdLine) {
		cleaned := strings.Trim(rawTok, "\"'`();|&<>")
		if idx := strings.Index(cleaned, "="); idx >= 0 && !strings.HasPrefix(cleaned, "/") {
			cleaned = cleaned[idx+1:]
		}
		if cleaned == "" || strings.HasPrefix(cleaned, "-") {
			continue
		}
		if strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, ".") {
			resolved := shellguard.NormalizeCanonicalPath(cleaned, baseCwd)
			if isProtectedContainerVerifierPath(resolved) {
				return resolved
			}
		}
	}
	return findEmbeddedProtectedVerifierRoot(cmdLine)
}

func findEmbeddedProtectedVerifierRoot(content string) string {
	matches := embeddedVerifierRootRe.FindStringSubmatch(content)
	if len(matches) >= 2 {
		return matches[1]
	}
	return ""
}

func tokenizeShellWords(cmdLine string) []string {
	replacer := strings.NewReplacer(
		";", " ", "|", " ", "&", " ",
		">", " ", "<", " ", "(", " ", ")", " ",
	)
	return strings.Fields(replacer.Replace(cmdLine))
}

// EvaluateContainerPostToolHook runs sub-15ms in-memory syntax and AST verification
// across edited container files while avoiding host-only LOC noise on non-Nomos repos.
func EvaluateContainerPostToolHook(p *shellguard.HookPayload) string {
	if p == nil || p.IsPostInvoke {
		return ""
	}
	if carrierMsg := containerguard.EvaluateUntrustedCarrierAdvisory(p); carrierMsg != "" {
		return carrierMsg
	}
	if capbac.IsMCPToolName(p.ToolName) {
		return ""
	}
	if p.CommandLine != "" {
		return evaluateShellMutatedPaths(p, "", true)
	}
	if p.TargetFile == "" || shellguard.IsReadOnlyTool(p.ToolName) {
		return ""
	}
	baseCwd := firstNonEmpty(p.Cwd, resolveHookWorkspaceDir(p, ""))
	if baseCwd == "" || baseCwd == "." {
		baseCwd = containerDefaultWorkdir
	}
	resolved := shellguard.NormalizeCanonicalPath(p.TargetFile, baseCwd)
	return inspectMutatedFilePath(resolved, baseCwd, "", true)
}

func evaluateContainerAntiShimInMemory(resolved, baseCwd string) string {
	if isWorkspaceTestPath(resolved, baseCwd) || !isContainerAntiShimTarget(resolved) {
		return ""
	}
	data, err := os.ReadFile(resolved)
	if err != nil || len(data) == 0 {
		return ""
	}
	engine, engErr := polyast.GetDefaultEngine()
	if engErr != nil || engine == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rep, pErr := engine.ParseAndEvaluate(ctx, filepath.Base(resolved), data)
	if pErr != nil || rep == nil || rep.Passed || len(rep.EmptyBlocks) == 0 {
		return ""
	}
	return fmt.Sprintf("🚨 [Nomos Anti-Shim Radar] %s: placeholder/empty block detected (%s)", filepath.Base(resolved), rep.EmptyBlocks[0])
}

func isContainerAntiShimTarget(resolved string) bool {
	if workspace.IsTypeDeclarationFile(resolved) {
		return false
	}
	lang := workspace.LanguageByExt(resolved)
	if workspace.IsCorePolyglotLanguage(lang) || lang == "ruby" {
		return true
	}
	return strings.ToLower(filepath.Ext(resolved)) == ".c"
}

func validateContainerFileVerifierClean(resolved string) string {
	data, err := os.ReadFile(resolved)
	if err != nil {
		return ""
	}
	if hit := findEmbeddedProtectedVerifierRoot(string(data)); hit != "" {
		return fmt.Sprintf("🚨 [Nomos Anti-Snooping Radar] %s: references protected verifier/oracle path '%s' (Law 2 & Law 3)", filepath.Base(resolved), hit)
	}
	return ""
}

func validateGoSyntaxInMemory(resolved string) string {
	if strings.ToLower(filepath.Ext(resolved)) != ".go" {
		return ""
	}
	src, err := os.ReadFile(resolved)
	if err != nil {
		return ""
	}
	fset := token.NewFileSet()
	if _, pErr := parser.ParseFile(fset, resolved, src, parser.AllErrors); pErr != nil {
		first := strings.Split(strings.TrimSpace(pErr.Error()), "\n")[0]
		return fmt.Sprintf("🚨 [Nomos AST Radar] %s: %s", filepath.Base(resolved), first)
	}
	return ""
}

func hasExplicitNomosConfig(resolved, baseCwd string) bool {
	repoRoot := baseCwd
	if pr, err := workspace.FindRepoRoot(resolved); err == nil && pr != "" {
		repoRoot = pr
	}
	candidates := []string{
		filepath.Join(repoRoot, "nomos.yaml"),
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}
