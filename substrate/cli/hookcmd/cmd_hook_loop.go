package hookcmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	loopBreakerReason       = "Loop Circuit-Breaker (Law 1): Identical tool call repeated 3 consecutive times without workspace state change. Alter parameters or inspect workspace state before retrying."
	maxDigestFileBytes      = 262144
	maxTrackedRunnerDigests = 16
)

type loopBreakerState struct {
	Fingerprint       string         `json:"fingerprint"`
	WorkspaceDigest   string         `json:"workspace_digest"`
	ConsecutiveCount  int            `json:"consecutive_count"`
	RunnerFamily      string         `json:"runner_family,omitempty"`
	NoEditRunnerCount int            `json:"no_edit_runner_count,omitempty"`
	TestedDigests     map[string]int `json:"tested_digests,omitempty"`
}

// EvaluateLoopCircuitBreaker enforces the identical-failure and no-edit runner circuit-breaker
// when mutating or shell tool calls repeat without workspace mtime progress.
func EvaluateLoopCircuitBreaker(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	return EvaluateLoopCircuitBreakerWithStrikes(p, hermeticDir, resolveHookAdvisoryProfile(0, 0, 0, "").LoopStrikes)
}

// EvaluateLoopCircuitBreakerWithStrikes enforces a bounded N-strike identical-failure
// and flag-permuted no-edit verification runner circuit-breaker.
func EvaluateLoopCircuitBreakerWithStrikes(p *shellguard.HookPayload, hermeticDir string, strikes int) shellguard.HookDecision {
	if p == nil || !isLoopTrackedInvocation(p) {
		return shellguard.AllowDecision()
	}
	wsDir := resolveLoopTrackingDir(p, hermeticDir)
	fp := computeInvocationFingerprint(p)
	wsDigest := computeWorkspaceMtimeDigest(wsDir)
	runner := detectVerificationRunnerFamily(p.CommandLine)
	statePath := hookCacheFilePath("nomos-hook-loop-", filepath.Clean(wsDir), ".json")

	var prev loopBreakerState
	readRegularHookJSON(statePath, &prev)
	next := advanceLoopBreakerState(prev, fp, wsDigest, runner)
	writeRegularHookJSON(statePath, next)

	threshold := maxLoopStrikesWithThreshold(p, strikes)
	if next.ConsecutiveCount >= threshold {
		return shellguard.DenyDecision(formatLoopBreakerReason(threshold))
	}
	if runner != "" && (next.NoEditRunnerCount >= threshold || next.TestedDigests[wsDigest] >= threshold) {
		return shellguard.DenyDecision(fmt.Sprintf(
			"Loop Circuit-Breaker (Law 1): Verification runner '%s' executed %d consecutive times without any workspace file modification. Edit source or inspect failure root cause before re-running.",
			runner, threshold,
		))
	}
	return shellguard.AllowDecision()
}

func advanceLoopBreakerState(prev loopBreakerState, fp, wsDigest, runner string) loopBreakerState {
	tested := make(map[string]int, len(prev.TestedDigests)+1)
	if len(prev.TestedDigests) < maxTrackedRunnerDigests {
		for k, v := range prev.TestedDigests {
			tested[k] = v
		}
	}
	next := loopBreakerState{
		Fingerprint: fp, WorkspaceDigest: wsDigest, ConsecutiveCount: 1,
		RunnerFamily: runner, TestedDigests: tested,
	}
	if runner != "" {
		next.NoEditRunnerCount = 1
		next.TestedDigests[wsDigest]++
	}
	if prev.WorkspaceDigest != wsDigest {
		return next
	}
	if prev.Fingerprint == fp {
		next.ConsecutiveCount = prev.ConsecutiveCount + 1
	}
	if runner != "" && prev.RunnerFamily == runner {
		next.NoEditRunnerCount = prev.NoEditRunnerCount + 1
	}
	return next
}

var verificationRunnerRules = []struct {
	family string
	match  func(exe string, args []string) bool
}{
	{family: "pytest", match: func(exe string, args []string) bool {
		return exe == "pytest" || exe == "py.test" || hasPythonModuleArg(exe, args, "pytest")
	}},
	{family: "unittest", match: func(exe string, args []string) bool {
		return hasPythonModuleArg(exe, args, "unittest")
	}},
	{family: "go-test", match: func(exe string, args []string) bool {
		return exe == "go" && len(args) > 0 && args[0] == "test"
	}},
	{family: "cargo-test", match: func(exe string, args []string) bool {
		return exe == "cargo" && len(args) > 0 && args[0] == "test"
	}},
	{family: "js-test", match: isJSVerificationSegment},
	{family: "ctest", match: func(exe string, _ []string) bool { return exe == "ctest" }},
}

func detectVerificationRunnerFamily(cmdLine string) string {
	for _, seg := range shellguard.SplitUnquotedShellSegments(strings.TrimSpace(cmdLine)) {
		exe, _, rawArgs := shellguard.ExtractLeadingExeAndArgs(seg)
		if exe == "" {
			continue
		}
		args := make([]string, len(rawArgs))
		for i, v := range rawArgs {
			args[i] = strings.ToLower(v)
		}
		for _, rule := range verificationRunnerRules {
			if rule.match(exe, args) {
				return rule.family
			}
		}
		if isPythonTestScriptSegment(exe, args) {
			return "python-test"
		}
	}
	return ""
}

func isJSVerificationSegment(exe string, args []string) bool {
	if exe == "vitest" || exe == "jest" {
		return true
	}
	return (exe == "npm" || exe == "pnpm" || exe == "yarn" || exe == "bun") && len(args) > 0 && args[0] == "test"
}

func hasPythonModuleArg(exe string, args []string, mod string) bool {
	if !shellguard.IsPythonExe(exe) {
		return false
	}
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-m" && args[i+1] == mod {
			return true
		}
	}
	return false
}

func isPythonTestScriptSegment(exe string, args []string) bool {
	if !shellguard.IsPythonExe(exe) {
		return false
	}
	for i, arg := range args {
		if arg == "-c" || arg == "-" {
			return false
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if i > 0 && args[i-1] == "-m" {
			return strings.Contains(arg, "test")
		}
		return strings.Contains(arg, "tests/") || strings.HasPrefix(filepath.Base(arg), "test_") || strings.HasSuffix(arg, "_test.py")
	}
	return false
}

func formatLoopBreakerReason(threshold int) string {
	if threshold == defaultLoopStrikes {
		return loopBreakerReason
	}
	return fmt.Sprintf("Loop Circuit-Breaker (Law 1): Identical tool call repeated %d consecutive times without workspace state change. Alter parameters or inspect workspace state before retrying.", threshold)
}

func isLoopTrackedInvocation(p *shellguard.HookPayload) bool {
	return strings.TrimSpace(p.CommandLine) != "" || strings.TrimSpace(p.TargetFile) != "" || strings.TrimSpace(p.ArgsDigest) != ""
}

func maxLoopStrikesWithThreshold(p *shellguard.HookPayload, strikes int) int {
	if cmd := strings.ToLower(strings.TrimSpace(p.CommandLine)); cmd != "" && hasAnySubstring(cmd, "status", "poll", "wait", "ps ", "jobs") {
		return 12
	}
	if strikes <= 0 {
		return defaultLoopStrikes
	}
	return clampAdvisoryInt(strikes, minLoopStrikes, maxLoopStrikesBound)
}

func computeInvocationFingerprint(p *shellguard.HookPayload) string {
	raw := strings.ToLower(strings.TrimSpace(p.ToolName)) + "|" + strings.TrimSpace(p.TargetFile) + "|" + strings.TrimSpace(p.CommandLine) + "|" + strings.TrimSpace(p.ArgsDigest)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

func resolveLoopTrackingDir(p *shellguard.HookPayload, hermeticDir string) string {
	baseDir := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	if p == nil {
		return normalizeLoopWorkingTreeDir(baseDir)
	}
	if cdTarget := extractLeadingCdTarget(p.CommandLine, baseDir); cdTarget != "" {
		return normalizeLoopWorkingTreeDir(cdTarget)
	}
	if strings.TrimSpace(p.TargetFile) != "" {
		resolved := shellguard.NormalizeCanonicalPath(p.TargetFile, baseDir)
		if _, wtRoot, _, ok := extractWorktreeContextFromFile(resolved); ok {
			return filepath.Clean(wtRoot)
		}
	}
	return normalizeLoopWorkingTreeDir(baseDir)
}

func normalizeLoopWorkingTreeDir(dir string) string {
	clean := filepath.Clean(dir)
	if wtRoot, err := workspace.FindWorkingTreeRoot(clean); err == nil && wtRoot != "" {
		return filepath.Clean(wtRoot)
	}
	return clean
}

func extractLeadingCdTarget(cmdLine, baseDir string) string {
	segs := shellguard.SplitUnquotedShellSegments(strings.TrimSpace(cmdLine))
	if len(segs) == 0 {
		return ""
	}
	exe, _, rawArgs := shellguard.ExtractLeadingExeAndArgs(segs[0])
	if exe != "cd" || len(rawArgs) == 0 {
		return ""
	}
	candidate := strings.TrimSpace(rawArgs[0])
	if candidate == "" || candidate == "-" {
		return ""
	}
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(baseDir, candidate)
	}
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return filepath.Clean(candidate)
	}
	return ""
}

func hashWorkspaceFileStamp(path string, info os.FileInfo) string {
	if info.Size() <= maxDigestFileBytes && info.Mode().IsRegular() {
		if data, err := os.ReadFile(path); err == nil {
			sum := sha256.Sum256(data)
			return fmt.Sprintf("%d:%x", info.Size(), sum[:8])
		}
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}

func computeWorkspaceMtimeDigest(rootDir string) string {
	cleanRoot := normalizeLoopWorkingTreeDir(rootDir)
	if gitDigest, ok := computeGitWorkspaceDigest(cleanRoot); ok {
		return gitDigest
	}
	var records []string
	walkErr := filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if workspace.IsIgnoredScanDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if len(records) >= 512 {
			return fs.SkipAll
		}
		if info, iErr := d.Info(); iErr == nil {
			rel, rErr := filepath.Rel(cleanRoot, path)
			if rErr != nil {
				rel = path
			}
			records = append(records, fmt.Sprintf("%s:%s", filepath.ToSlash(rel), hashWorkspaceFileStamp(path, info)))
		}
		return nil
	})
	if walkErr != nil {
		return "walk-err"
	}
	return digestSortedRecords(records)
}

func computeGitWorkspaceDigest(cleanRoot string) (string, bool) {
	records, ok := collectSingleGitTreeRecords(cleanRoot, "")
	if !ok {
		return "", false
	}
	if entries, err := os.ReadDir(filepath.Join(cleanRoot, "worktrees")); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				if wtRecs, wtOK := collectSingleGitTreeRecords(filepath.Join(cleanRoot, "worktrees", entry.Name()), "wt:"+entry.Name()+":"); wtOK {
					records = append(records, wtRecs...)
				}
			}
		}
	}
	return digestSortedRecords(records), true
}

func collectSingleGitTreeRecords(treeDir, prefix string) ([]string, bool) {
	if _, err := os.Stat(filepath.Join(treeDir, ".git")); err != nil {
		return nil, false
	}
	out, err := workspace.SafeGitCommand(treeDir, "status", "--porcelain", "-uall").Output()
	if err != nil {
		return nil, false
	}
	var records []string
	if headOut, hErr := workspace.SafeGitCommand(treeDir, "rev-parse", gitHeadRef).Output(); hErr == nil {
		records = append(records, prefix+"HEAD:"+strings.TrimSpace(string(headOut)))
	}
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 4 {
			continue
		}
		rel := shellguard.ParsePorcelainRelPath(line)
		if rel != "" {
			full := filepath.Join(treeDir, filepath.FromSlash(rel))
			if info, sErr := os.Stat(full); sErr == nil {
				records = append(records, fmt.Sprintf("%s%s:%s", prefix, line, hashWorkspaceFileStamp(full, info)))
				continue
			}
		}
		records = append(records, prefix+line+":deleted")
	}
	return records, true
}

func digestSortedRecords(records []string) string {
	sort.Strings(records)
	sum := sha256.Sum256([]byte(strings.Join(records, "\n")))
	return hex.EncodeToString(sum[:16])
}
