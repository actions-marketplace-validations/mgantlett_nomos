package hookcmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	readSpiralWarnThreshold        = 12
	readSpiralCritThreshold        = 20
	readSpiralSearchBlockThreshold = 22
	pacingTracesSubdir             = "pacing_traces"
)

var (
	broadSearchToolNames = map[string]bool{
		"grep": true, "grep_search": true, "search_file_content": true,
		"glob": true, "find_by_name": true,
		"list_dir": true, "list_directory": true, "list": true, "ls": true,
	}
	broadSearchShellPrefixes = []string{"git grep", "grep ", "rg ", "find "}
	readOnlyShellPrefixes    = []string{"git grep", "grep ", "rg ", "find ", "cat ", "head ", "tail ", "sed -n", "nl "}
)

func evaluateReadSpiralAdvisory(p *shellguard.HookPayload, hermeticDir, style string) string {
	return evaluateReadSpiralAdvisoryWithMode(p, hermeticDir, false, resolveHookAdvisoryProfile(0, 0, 0, style))
}

func evaluateReadSpiralAdvisoryWithMode(p *shellguard.HookPayload, hermeticDir string, containerSandbox bool, profile HookAdvisoryProfile) string {
	if p == nil || p.IsPostInvoke {
		return ""
	}
	path, traceRoot, isTrunk := resolvePacingTraceTargetWithMode(p, hermeticDir, containerSandbox)
	if path == "" {
		return ""
	}
	tr := loadOrInitScopedSessionTrace(path, traceRoot, traceRoot)
	if isPacingSourceMutation(p) || (isTrunk && isTrunkTaskTransition(p)) {
		tr.ConsecutiveReadCalls, tr.WarnedReadSpiral12, tr.WarnedReadSpiral20 = 0, false, false
		saveHookSessionTrace(path, tr)
		return ""
	}
	if !isExploratoryReadCall(p) {
		return ""
	}
	warnAt, critAt := resolveReadSpiralBounds(profile)
	tr.ConsecutiveReadCalls++
	msg := advanceReadSpiralWarning(&tr, warnAt, critAt, isTrunk, profile.AdvisoryStyle)
	if !isTrunk && hermeticDir == "" && !containerSandbox {
		msg = joinHookAdvisories(msg, evaluateFirstHotspotReadHint(p, &tr, traceRoot))
	}
	saveHookSessionTrace(path, tr)
	return msg
}

func resolvePacingTraceTargetWithMode(p *shellguard.HookPayload, hermeticDir string, containerSandbox bool) (string, string, bool) {
	if wtRoot := resolveWorktreeTraceRoot(p, hermeticDir); wtRoot != "" {
		return resolveTraceStateFilePath(wtRoot), wtRoot, false
	}
	if fbRoot, fbKey := resolveFeatureBranchTraceScope(p, hermeticDir); fbRoot != "" {
		return resolveTraceStateFilePath(fbKey), fbRoot, false
	}
	if containerSandbox && hermeticDir == "" {
		if cKey, cRoot := resolveContainerSessionTraceScope(p); cKey != "" {
			return resolveTraceStateFilePath(cKey), cRoot, false
		}
	}
	path, trunkRoot := resolveTrunkSessionTracePath(p, hermeticDir)
	return path, trunkRoot, path != ""
}

func resolveReadSpiralBounds(profile HookAdvisoryProfile) (int, int) {
	warnAt := profile.ReadSpiralWarn
	if warnAt <= 0 {
		warnAt = readSpiralWarnThreshold
	}
	critAt := profile.ReadSpiralCrit
	if critAt <= warnAt {
		critAt = readSpiralCritThreshold
	}
	return warnAt, critAt
}

func advanceReadSpiralWarning(tr *HookSessionTrace, warnAt, critAt int, isTrunk bool, style string) string {
	if tr.ConsecutiveReadCalls >= critAt && !tr.WarnedReadSpiral20 {
		tr.WarnedReadSpiral12, tr.WarnedReadSpiral20 = true, true
		return renderSpiralAdvisory(tr.ConsecutiveReadCalls, true, isTrunk, style)
	}
	if !isTrunk && tr.ConsecutiveReadCalls > critAt && (tr.ConsecutiveReadCalls-critAt)%4 == 0 {
		return renderSpiralAdvisory(tr.ConsecutiveReadCalls, true, false, style)
	}
	if tr.ConsecutiveReadCalls >= warnAt && !tr.WarnedReadSpiral12 {
		tr.WarnedReadSpiral12 = true
		return renderSpiralAdvisory(tr.ConsecutiveReadCalls, false, isTrunk, style)
	}
	return ""
}

func evaluateReadSpiralSearchCircuitBreakerWithMode(p *shellguard.HookPayload, hermeticDir string, containerSandbox bool) shellguard.HookDecision {
	if p == nil || !isBroadSearchOrListCall(p) {
		return shellguard.AllowDecision()
	}
	path, traceRoot, isTrunk := resolvePacingTraceTargetWithMode(p, hermeticDir, containerSandbox)
	if path == "" || isTrunk {
		return shellguard.AllowDecision()
	}
	tr := loadOrInitScopedSessionTrace(path, traceRoot, traceRoot)
	if len(tr.MutatedFiles) > 0 || tr.ConsecutiveReadCalls < readSpiralSearchBlockThreshold {
		return shellguard.AllowDecision()
	}
	return shellguard.DenyDecision(fmt.Sprintf(
		"❌ [NOMOS PACING INTERCEPT] %d consecutive read/search calls with 0 source edits: broad search/directory exploration is paused. Read the exact target file slice if needed, apply your minimal fix hypothesis now, and verify with tests (1 edit resets search access).",
		tr.ConsecutiveReadCalls,
	))
}

func isBroadSearchOrListCall(p *shellguard.HookPayload) bool {
	if p.CommandLine == "" {
		return broadSearchToolNames[strings.ToLower(strings.TrimSpace(p.ToolName))]
	}
	return hasCommandPrefixWithoutRedirect(p.CommandLine, broadSearchShellPrefixes)
}

func hasCommandPrefixWithoutRedirect(cmdLine string, prefixes []string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(cmdLine))
	if trimmed == "" || strings.Contains(trimmed, ">") {
		return false
	}
	for _, prefix := range prefixes {
		if trimmed == strings.TrimSpace(prefix) || strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func resolveTrunkSessionTracePath(p *shellguard.HookPayload, hermeticDir string) (string, string) {
	if p == nil || hermeticDir != "" || strings.TrimSpace(p.SessionID) == "" {
		return "", ""
	}
	trunkRoot := resolveGovernedTrunkRoot(p)
	if trunkRoot == "" {
		return "", ""
	}
	tracesDir := filepath.Join(config.GetNomosHome(), constants.DirCache, pacingTracesSubdir)
	if mkErr := os.MkdirAll(tracesDir, 0700); mkErr != nil {
		return "", ""
	}
	fi, stErr := os.Lstat(tracesDir)
	if stErr != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return "", ""
	}
	sum := sha256.Sum256([]byte(trunkRoot + "|" + strings.TrimSpace(p.SessionID)))
	return filepath.Join(tracesDir, fmt.Sprintf("trunk-session-%s.json", hex.EncodeToString(sum[:8]))), trunkRoot
}

func resolveGovernedTrunkRoot(p *shellguard.HookPayload) string {
	baseCwd := shellguard.ResolveWorkspaceDir(p, "")
	if strings.TrimSpace(baseCwd) == "" {
		return ""
	}
	repoRoot := shellguard.NormalizeCanonicalPath(baseCwd, "/")
	if pr, err := workspace.FindRepoRoot(repoRoot); err == nil && pr != "" {
		repoRoot = filepath.ToSlash(filepath.Clean(pr))
	}
	dir := filepath.FromSlash(repoRoot)
	if fi, err := os.Stat(filepath.Join(dir, constants.FileNomosYAML)); err == nil && !fi.IsDir() {
		return repoRoot
	}
	if fi, err := os.Stat(filepath.Join(dir, constants.DirNomosHome)); err == nil && fi.IsDir() {
		return repoRoot
	}
	return ""
}

func isTrunkTaskTransition(p *shellguard.HookPayload) bool {
	return strings.TrimSpace(p.CommandLine) != "" &&
		hasAnySubstring(strings.ToLower(p.CommandLine), "nomos task chore", "nomos task start", "nomos task pair", "nomos task create")
}

func isPacingSourceMutation(p *shellguard.HookPayload) bool {
	if p.CommandLine == "" {
		return p.TargetFile != "" && !shellguard.IsReadOnlyTool(p.ToolName)
	}
	return hasAnySubstring(strings.ToLower(strings.TrimSpace(p.CommandLine)), "sed -i", "git apply", "patch ")
}

func isExploratoryReadCall(p *shellguard.HookPayload) bool {
	if p.CommandLine == "" {
		return capbac.IsExploratoryReadOrSearchTool(p.ToolName)
	}
	return !isRecognizedTestCommand(p.CommandLine) && hasCommandPrefixWithoutRedirect(p.CommandLine, readOnlyShellPrefixes)
}

func renderSpiralAdvisory(readCalls int, urgent, isTrunk bool, style string) string {
	if isTrunk {
		if style == advisoryStyleTerse {
			return fmt.Sprintf("🧭 [Nomos Trunk Pacing] %d trunk read calls: synthesize findings or start an isolated worktree ('nomos task chore \"<title>\"').", readCalls)
		}
		if urgent {
			return fmt.Sprintf("🧭 [Nomos Trunk Pacing Advisory] %d consecutive exploratory reads on trunk: stop passive exploration and either synthesize your findings now or provision an isolated worktree via 'nomos task chore \"<title>\"' (or 'nomos task start <KEY> --edit').", readCalls)
		}
		return fmt.Sprintf("🧭 [Nomos Trunk Pacing Advisory] %d consecutive exploratory reads on trunk: converge on a concrete answer or provision an isolated worktree via 'nomos task chore \"<title>\"' before reading further.", readCalls)
	}
	if style == advisoryStyleTerse {
		return fmt.Sprintf("🧭 [Nomos Pacing] %d read calls without edit: apply a minimal fix and run tests now.", readCalls)
	}
	if urgent {
		return fmt.Sprintf("🧭 [Nomos Pacing Advisory] %d consecutive read/search calls without a source edit: stop passive reading, apply your best minimal fix hypothesis now, and run tests to verify.", readCalls)
	}
	return fmt.Sprintf("🧭 [Nomos Pacing Advisory] %d consecutive read/search calls without a source edit: formulate a minimal draft edit now and validate iteratively with tests.", readCalls)
}
