package verify

import (
	"fmt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/intentlint"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
)

const (
	remedyAmendCommit   = "re-commit via `nomos task commit` to enforce Golden Commit + Task trailer compliance"
	maxSubjectLineRunes = 110
	minBodyProseRunes   = 12
)

var (
	prefixKeyExtractRegex      = regexp.MustCompile(`^\[((?:INT|SUB)-[1-9][0-9]*(?:-[a-z0-9-]+)?)\]`)
	euphemisticBuzzwordRe      = regexp.MustCompile(`(?i)\bself[- ]healing\b`)
	trailingDupTaskKeyRegex    = regexp.MustCompile(`(?i)(\[(?:task\s+)?(?:int|sub|arc)-[0-9]+[a-z]?(?:-[a-z0-9-]+)?\]|\((?:int|sub|arc)-[0-9]+[a-z]?(?:-[a-z0-9-]+)?\))\s*$`)
	mailinfoScissorsLineRegex  = regexp.MustCompile(`(?m)^---\s*$`)
	legacyDualLayerHeaderRegex = regexp.MustCompile(`(?im)^\*\*(architectural rationale|blast radius & contracts|resolution mechanics):\*\*`)
	rawDiffDumpLineRegex       = regexp.MustCompile(`(?m)^[-*]\s+[MADRCU][0-9]*\s+\S+`)
	truncationFillerRegex      = regexp.MustCompile(`(?m)^[-*]\s+\.\.\.\s+\(\+[0-9]+\s+additional\s+`)
	cannedCommitShimRegex      = regexp.MustCompile(`(?i)(satisfy (int|sub)-[0-9]+ deterministic execution requirements|scoped strictly to (int|sub)-[0-9]+ implementation files|implemented and verified via deterministic quality gates for (int|sub)-[0-9]+)`)
)

// CommitSchemaGate enforces the Golden Conventional Commit schema ([KEY] subject prefix,
// flowing rationale prose, anti-dump hygiene, and RFC 822 Git Trailers) across branch commits.
// @intent nomos_hermetic_worktree_spec.md #CommitSchemaGate
type CommitSchemaGate struct{}

// Name returns the canonical name of the Commit Schema quality gate.
func (g *CommitSchemaGate) Name() string {
	return "Commit Schema Invariant Gate"
}

// Evaluate parses all active branch commits (or HEAD fallback) to ensure format and anti-shim compliance.
func (g *CommitSchemaGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	if ctx != nil && ctx.IsBaseline {
		return &vscope.GateResult{
			GateName: g.Name(),
			Passed:   true,
			Message:  "baseline trunk verification mode; historical commit schema check bypassed",
		}, nil
	}
	root := vscope.ResolveTargetRootOrDot(ctx)
	branchMode := isBranchIsolationConfig(ctx)
	if isPreCommitExempt(root) {
		return evaluateUncommittedWorktreeGate(g.Name(), ctx, root, branchMode), nil
	}

	mode := intentlint.ResolveIntentTwinMode(ctx)
	commits := collectBranchCommitsForSchemaAudit(root)
	if len(commits) == 0 {
		return evaluateSingleHeadCommitWithIsolation(g.Name(), root, mode, branchMode)
	}

	for _, entry := range commits {
		res, err := checkCommitComplianceWithIsolation(g.Name(), root, entry.body, mode, branchMode)
		if err != nil || !res.Passed {
			if res != nil && entry.shortSHA != "" {
				res.Message = fmt.Sprintf("commit %s: %s", entry.shortSHA, res.Message)
			}
			return res, err
		}
	}

	return &vscope.GateResult{
		GateName: g.Name(),
		Passed:   true,
		Message:  fmt.Sprintf("verified %d branch commit(s) against Commit Schema invariant", len(commits)),
	}, nil
}

// evaluateUncommittedWorktreeGate enforces fail-closed Intent Twin preflight on uncommitted SUB-* worktrees during nomos verify.
func evaluateUncommittedWorktreeGate(gateName string, ctx *vscope.VerifyContext, root string, branchMode bool) *vscope.GateResult {
	spec := vscope.GateIdentity{Name: gateName}
	if !branchMode && os.Getenv("NOMOS_COMMIT_IN_PROGRESS") != "1" {
		taskID := ""
		if ctx != nil {
			taskID = ctx.TaskID
		}
		if violation := intentlint.EvaluateWorktreeTwinPreflight(root, taskID); violation != "" {
			key := intentlint.ResolveSubTaskKeyForPreflight(root, taskID)
			return spec.Fail(violation, intentlint.IntentTwinModeRemedy(key))
		}
	}
	return spec.Pass("worktree branch has zero commits relative to trunk; exempt from HEAD commit schema gate")
}

func isBranchIsolationConfig(ctx *vscope.VerifyContext) bool {
	cfg := vscope.ResolveVerifyConfig(ctx)
	return cfg != nil && cfg.Governance.Boundary.EffectiveIsolationMode() == config.IsolationModeBranch
}

func evaluateSingleHeadCommit(gateName, root string) (*vscope.GateResult, error) {
	return evaluateSingleHeadCommitWithIsolation(gateName, root, "", false)
}

func evaluateSingleHeadCommitWithMode(gateName, root, mode string) (*vscope.GateResult, error) {
	return evaluateSingleHeadCommitWithIsolation(gateName, root, mode, false)
}

func evaluateSingleHeadCommitWithIsolation(gateName, root, mode string, branchMode bool) (*vscope.GateResult, error) {
	cmd := workspace.SafeGitCommand(root, "log", "-1", "--format=%B")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return &vscope.GateResult{GateName: gateName, Passed: true, Message: "no commit history to evaluate"}, nil
	}
	commitMsg := strings.TrimSpace(string(out))
	if commitMsg == "" {
		return &vscope.GateResult{GateName: gateName, Passed: false, Message: "HEAD commit message is empty", Remedy: remedyAmendCommit}, nil
	}
	return checkCommitComplianceWithIsolation(gateName, root, commitMsg, mode, branchMode)
}

type auditedCommitEntry struct {
	shortSHA string
	body     string
}

func collectBranchCommitsForSchemaAudit(worktreePath string) []auditedCommitEntry {
	if worktreePath == "" {
		return nil
	}
	branchOut, err := workspace.SafeGitCommand(worktreePath, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return nil
	}
	branchName := strings.TrimSpace(string(branchOut))
	if workspace.IsProtectedBranch(branchName) || branchName == "" || branchName == "HEAD" {
		return nil
	}
	shas := resolveClosestTrunkDivergenceSHAs(worktreePath)
	var entries []auditedCommitEntry
	for _, sha := range shas {
		out, lErr := workspace.SafeGitCommand(worktreePath, "log", "-1", "--format=%B", sha).Output()
		if lErr != nil {
			continue
		}
		short := sha
		if len(short) > 7 {
			short = short[:7]
		}
		entries = append(entries, auditedCommitEntry{shortSHA: short, body: strings.TrimSpace(string(out))})
	}
	return entries
}

func resolveClosestTrunkDivergenceSHAs(worktreePath string) []string {
	var best []string
	for _, trunk := range workspace.ProtectedTrunkBranches {
		if workspace.SafeGitCommand(worktreePath, "rev-parse", "--verify", trunk).Run() != nil {
			continue
		}
		revOut, err := workspace.SafeGitCommand(worktreePath, "rev-list", trunk+"..HEAD").Output()
		if err != nil {
			continue
		}
		shas := polygate.NonEmptyLines(string(revOut))
		if len(shas) > 0 && (best == nil || len(shas) < len(best)) {
			best = shas
		}
	}
	return best
}

func isPreCommitExempt(worktreePath string) bool {
	if worktreePath == "" {
		return false
	}
	branchOut, branchErr := workspace.SafeGitCommand(worktreePath, "rev-parse", "--abbrev-ref", "HEAD").CombinedOutput()
	if branchErr != nil {
		return false
	}
	branchName := strings.TrimSpace(string(branchOut))
	if workspace.IsProtectedBranch(branchName) || branchName == "" || branchName == "HEAD" {
		return false
	}
	for _, t := range workspace.ProtectedTrunkBranches {
		if workspace.SafeGitCommand(worktreePath, "rev-parse", "--verify", t).Run() != nil {
			continue
		}
		revOut, revErr := workspace.SafeGitCommand(worktreePath, "rev-list", t+"..HEAD").CombinedOutput()
		if revErr == nil && strings.TrimSpace(string(revOut)) == "" {
			return true
		}
	}
	return false
}

func checkCommitCompliance(gateName, commitMsg string) (*vscope.GateResult, error) {
	return checkCommitComplianceInWorktree(gateName, "", commitMsg, "")
}

func checkCommitComplianceWithMode(gateName, commitMsg, mode string) (*vscope.GateResult, error) {
	return checkCommitComplianceInWorktree(gateName, "", commitMsg, mode)
}

func checkCommitComplianceInWorktree(gateName, worktreeDir, commitMsg, mode string) (*vscope.GateResult, error) {
	return checkCommitComplianceWithIsolation(gateName, worktreeDir, commitMsg, mode, false)
}

func checkCommitComplianceWithIsolation(gateName, worktreeDir, commitMsg, mode string, branchMode bool) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: gateName}
	trimmedMsg := strings.TrimSpace(commitMsg)
	if trimmedMsg == "" {
		return spec.Fail("commit message is empty", remedyAmendCommit), nil
	}
	lines := strings.Split(strings.ReplaceAll(trimmedMsg, "\r\n", "\n"), "\n")
	firstLine := strings.TrimSpace(lines[0])
	if intentlint.IsMergeCommit(firstLine) {
		return spec.Pass("merge commit is exempt from Golden Commit trailer invariant"), nil
	}
	if violation := validateAntiShimAndAntiDump(trimmedMsg); violation != "" {
		return spec.Fail(violation, remedyAmendCommit), nil
	}
	if branchMode {
		return spec.Pass("Branch Guard commit satisfies non-empty and anti-shim invariants"), nil
	}
	subjectKey, violation := validateSubjectLine(firstLine)
	if violation != "" {
		return spec.Fail(violation, remedyAmendCommit), nil
	}
	if violation := validateBodyAndTrailers(lines[1:], subjectKey); violation != "" {
		return spec.Fail(violation, remedyAmendCommit), nil
	}
	if violation := intentlint.ValidateWorktreeIntentTwin(worktreeDir, trimmedMsg, mode); violation != "" {
		return spec.Fail(violation, intentlint.IntentTwinModeRemedy(subjectKey)), nil
	}
	return spec.Pass("HEAD commit schema satisfies Golden Commit + Task trailer invariant"), nil
}

func validateSubjectLine(firstLine string) (string, string) {
	m := prefixKeyExtractRegex.FindStringSubmatch(firstLine)
	if m == nil {
		return "", fmt.Sprintf("commit subject missing canonical [INT-N] or [SUB-N] prefix on first line: %q", firstLine)
	}
	if trailingDupTaskKeyRegex.MatchString(firstLine) {
		return "", fmt.Sprintf("commit subject contains duplicate trailing task key token: %q", firstLine)
	}
	if !intentlint.GoldenSubjectSchema.MatchString(firstLine) {
		return "", fmt.Sprintf("commit subject must match '[<INT|SUB-N>] <feat|perf|fix|docs|chore|refactor|test>(<scope>): <summary>': %q", firstLine)
	}
	if euphemisticBuzzwordRe.MatchString(firstLine) {
		return "", fmt.Sprintf("commit subject contains marketing euphemism in %q; use engineering framing: Parity (feat), Throughput (perf), Hardening/Calibration (refactor), or Defect (fix)", firstLine)
	}
	if n := utf8.RuneCountInString(firstLine); n > maxSubjectLineRunes {
		return "", fmt.Sprintf("commit subject exceeds %d-rune ceiling (%d runes); target <= 80 runes: %q", maxSubjectLineRunes, n, firstLine)
	}
	return m[1], ""
}

func validateAntiShimAndAntiDump(commitMsg string) string {
	if cannedCommitShimRegex.MatchString(commitMsg) {
		return "commit message contains prohibited canned boilerplate shim (Law 2 Anti-Shim)"
	}
	if mailinfoScissorsLineRegex.MatchString(commitMsg) {
		return "commit message uses '---' patch-scissors line which truncates git interpret-trailers; use '___' divider instead"
	}
	if legacyDualLayerHeaderRegex.MatchString(commitMsg) {
		return "commit message contains legacy Dual-Layer bold header; write flowing plain-text rationale prose"
	}
	if rawDiffDumpLineRegex.MatchString(commitMsg) || truncationFillerRegex.MatchString(commitMsg) {
		return "commit message contains raw git diff file-list dump or truncation filler (Law 4 SSoT: Git tree diff owns file manifests)"
	}
	return ""
}

func validateBodyAndTrailers(rest []string, subjectKey string) string {
	if len(rest) == 0 || strings.TrimSpace(rest[0]) != "" {
		return "commit message requires a blank line after subject followed by rationale prose and Git trailers"
	}
	prose, trailers, errMsg := intentlint.SplitBodyAndGitTrailers(rest[1:])
	if errMsg != "" {
		return errMsg
	}
	if utf8.RuneCountInString(prose) < minBodyProseRunes {
		return "commit message requires substantive rationale prose (>= 12 chars) above the Git trailer block"
	}
	return validateRequiredTrailers(trailers, subjectKey)
}

func validateRequiredTrailers(trailers map[string][]string, subjectKey string) string {
	tasks := trailers["Task"]
	if len(tasks) == 0 {
		return "commit message missing mandatory 'Task: <INT|SUB-N>' Git trailer"
	}
	if len(tasks) > 1 {
		return "commit message must contain exactly one 'Task:' Git trailer"
	}
	if !intentlint.CanonicalTaskTrailerValRe.MatchString(tasks[0]) {
		return fmt.Sprintf("invalid 'Task:' trailer %q; must match ^(INT|SUB)-[1-9][0-9]*(-[a-z0-9-]+)?$", tasks[0])
	}
	if subjectKey != "" && tasks[0] != subjectKey {
		return fmt.Sprintf("subject key [%s] does not match 'Task: %s' trailer", subjectKey, tasks[0])
	}
	for _, twin := range trailers["Twin"] {
		if !intentlint.CanonicalTaskTrailerValRe.MatchString(twin) {
			return fmt.Sprintf("invalid 'Twin:' trailer %q; must match ^(INT|SUB)-[1-9][0-9]*(-[a-z0-9-]+)?$", twin)
		}
	}
	return ""
}
