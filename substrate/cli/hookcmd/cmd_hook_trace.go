package hookcmd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/session"
)

// HookSessionTrace summarizes verified tool and shell activity inside an active task worktree.
type HookSessionTrace struct {
	WorktreeRoot         string            `json:"worktree_root"`
	ToolCallsCount       int               `json:"tool_calls_count"`
	ShellCommandsCount   int               `json:"shell_commands_count"`
	TestCommandsCount    int               `json:"test_commands_count"`
	DeniedInterceptions  int               `json:"denied_interceptions"`
	UnverifiedCalls        int               `json:"unverified_calls,omitempty"`
	BedrockUnverifiedCalls int               `json:"bedrock_unverified_calls,omitempty"`
	LastBedrockFile        string            `json:"last_bedrock_file,omitempty"`
	LastBedrockFanIn       int               `json:"last_bedrock_fan_in,omitempty"`
	ConsecutiveReadCalls   int               `json:"consecutive_read_calls,omitempty"`
	DirtyUnverifiedEdits   bool              `json:"dirty_unverified_edits,omitempty"`
	DirtyBehavioralEdits   bool              `json:"dirty_behavioral_edits,omitempty"`
	WarnedBedrock15        bool              `json:"warned_bedrock_15,omitempty"`
	WarnedChurn75          bool              `json:"warned_churn_75,omitempty"`
	WarnedChurn150       bool              `json:"warned_churn_150,omitempty"`
	WarnedReadSpiral12   bool              `json:"warned_read_spiral_12,omitempty"`
	WarnedReadSpiral20   bool              `json:"warned_read_spiral_20,omitempty"`
	MutatedFiles         []string          `json:"mutated_files,omitempty"`
	RecalledPitfallDirs  []string          `json:"recalled_pitfall_dirs,omitempty"`
	ImpactedFiles        []string          `json:"impacted_files,omitempty"`
	ObservedDigests      map[string]string `json:"observed_digests,omitempty"`
	PendingShellRadar    []string          `json:"pending_shell_radar,omitempty"`
	StopBlockStrikes     int               `json:"stop_block_strikes,omitempty"`
	DeflectionRecorded   bool              `json:"deflection_recorded,omitempty"`
}

var standaloneVerifyCmdRe = regexp.MustCompile(`(?i)^\s*(?:cd\s+\S+\s*&&\s*)?(?:\S+/)?nomos\s+(?:verify|task\s+review|task\s+sync)(?:\s|$)`)

func recordPreToolSessionTrace(p *shellguard.HookPayload, hermeticDir string, denied bool) {
	recordPreToolSessionTraceWithMode(p, hermeticDir, false, denied)
}

func recordPreToolSessionTraceWithMode(p *shellguard.HookPayload, hermeticDir string, containerSandbox, denied bool) {
	if p == nil || p.IsPostInvoke {
		return
	}
	traceKey, wsRoot, branchLabel := resolveTraceScopeWithContainer(p, hermeticDir, containerSandbox)
	if traceKey == "" && branchLabel == "" {
		return
	}
	path := resolveTraceStateFilePath(traceKey)
	if path == "" {
		return
	}
	tr := loadOrInitScopedSessionTrace(path, traceKey, wsRoot)
	if denied {
		tr.DeniedInterceptions++
		saveHookSessionTrace(path, tr)
		return
	}
	tr.ToolCallsCount++
	if isNomosVerificationCommand(p.CommandLine) {
		resetWorktreeChurnCounters(&tr)
	}
	recordTracePayloadDetailsWithKey(&tr, p, traceKey, wsRoot)
	saveHookSessionTrace(path, tr)
}

func evaluateWorktreeChurnAdvisory(p *shellguard.HookPayload, hermeticDir, style string) string {
	if p == nil || p.IsPostInvoke {
		return ""
	}
	traceKey, wsRoot, branchLabel := resolveTraceScopeWithContainer(p, hermeticDir, false)
	if traceKey == "" && branchLabel == "" {
		return ""
	}
	path := resolveTraceStateFilePath(traceKey)
	if path == "" {
		return ""
	}
	tr := loadOrInitScopedSessionTrace(path, wsRoot, wsRoot)
	if isNomosVerificationCommand(p.CommandLine) {
		if hasFailedVerificationResponse(p.ToolResponseText) {
			tr.DirtyUnverifiedEdits = true
		} else {
			resetWorktreeChurnCounters(&tr)
			clearBehavioralIfTested(wsRoot, &tr)
			refreshTraceObservedDigests(wsRoot, &tr)
		}
		saveHookSessionTrace(path, tr)
		return ""
	}
	msg := stepWorktreeChurnAndBedrock(&tr, style)
	saveHookSessionTrace(path, tr)
	return msg
}

func stepWorktreeChurnAndBedrock(tr *HookSessionTrace, style string) string {
	tr.UnverifiedCalls++
	if tr.LastBedrockFile != "" {
		tr.BedrockUnverifiedCalls++
		if tr.BedrockUnverifiedCalls >= 15 && !tr.WarnedBedrock15 {
			tr.WarnedBedrock15 = true
			return formatBedrockPacingAdvisory(tr.LastBedrockFile, tr.LastBedrockFanIn, tr.BedrockUnverifiedCalls, style)
		}
	}
	if tr.UnverifiedCalls >= 150 && !tr.WarnedChurn150 {
		tr.WarnedChurn75, tr.WarnedChurn150 = true, true
		return formatWorktreeChurnAdvisory(tr.UnverifiedCalls, style)
	}
	if tr.UnverifiedCalls >= 75 && !tr.WarnedChurn75 {
		tr.WarnedChurn75 = true
		return formatWorktreeChurnAdvisory(tr.UnverifiedCalls, style)
	}
	return ""
}

func resolveWorktreeOrBranchTraceTarget(worktreeDir string) (string, string, string) {
	traceKey := extractEnclosingWorktreeRoot(shellguard.NormalizeCanonicalPath(worktreeDir, "/"))
	wsRoot := traceKey
	if traceKey == "" {
		repoRoot, cfg, branch, isBranch := ResolveBranchGuardContext(worktreeDir)
		if !isBranch || IsProtectedTrunkForConfig(branch, cfg) {
			return "", "", ""
		}
		traceKey, wsRoot = BranchTraceKey(repoRoot, branch), repoRoot
	}
	path := resolveTraceStateFilePath(traceKey)
	if path == "" {
		return "", "", ""
	}
	return traceKey, wsRoot, path
}

// MarkWorktreeVerificationPassed clears DirtyUnverifiedEdits and UnverifiedCalls when 'nomos verify' passes.
// @intent task_lifecycle_cli_spec.md
func MarkWorktreeVerificationPassed(worktreeDir string) {
	session.RecordWorktreeVerifyOutcome(worktreeDir, true)
	traceKey, wsRoot, path := resolveWorktreeOrBranchTraceTarget(worktreeDir)
	if path == "" || wsRoot == "" {
		return
	}
	tr := loadHookSessionTrace(traceKey)
	if tr == nil {
		return
	}
	recordMnemePitfallDeflection(wsRoot, tr)
	resetWorktreeChurnCounters(tr)
	clearBehavioralIfTested(wsRoot, tr)
	refreshTraceObservedDigests(wsRoot, tr)
	saveHookSessionTrace(path, *tr)
}

func clearBehavioralIfTested(wsRoot string, tr *HookSessionTrace) {
	if tr != nil && handshake.HasWorkspaceAutomatedTests(wsRoot) {
		tr.DirtyBehavioralEdits = false
	}
}

// MarkWorktreeVerificationFailed preserves DirtyUnverifiedEdits when 'nomos verify' fails in-process.
// @intent task_lifecycle_cli_spec.md
func MarkWorktreeVerificationFailed(worktreeDir string) {
	session.RecordWorktreeVerifyOutcome(worktreeDir, false)
	traceKey, wsRoot, path := resolveWorktreeOrBranchTraceTarget(worktreeDir)
	if path == "" || traceKey == "" {
		return
	}
	tr := loadOrInitScopedSessionTrace(path, wsRoot, wsRoot)
	tr.DirtyUnverifiedEdits = true
	saveHookSessionTrace(path, tr)
}

func resetWorktreeChurnCounters(tr *HookSessionTrace) {
	tr.UnverifiedCalls = 0
	tr.BedrockUnverifiedCalls = 0
	tr.LastBedrockFile = ""
	tr.LastBedrockFanIn = 0
	tr.WarnedBedrock15 = false
	tr.DirtyUnverifiedEdits = false
	tr.WarnedChurn75 = false
	tr.WarnedChurn150 = false
	tr.StopBlockStrikes = 0
}

func isNomosVerificationCommand(cmdLine string) bool {
	trimmed := strings.TrimSpace(cmdLine)
	if trimmed == "" || !standaloneVerifyCmdRe.MatchString(trimmed) || strings.ContainsAny(trimmed, ";|") {
		return false
	}
	return !hasAnySubstring(strings.ToLower(trimmed), "--impact", "--fast-file", "--help", " -h")
}

func hasFailedVerificationResponse(resp string) bool {
	lower := strings.ToLower(strings.TrimSpace(resp))
	return lower != "" && hasAnySubstring(lower, "verification failed", "dod verification failed", "exited with code 1", "exit status 1")
}

func recordPostToolSessionTraceWithMode(p *shellguard.HookPayload, hermeticDir string, containerSandbox bool) {
	if p == nil || p.IsPostInvoke {
		return
	}
	traceKey, wsRoot, branchLabel := resolveTraceScopeWithContainer(p, hermeticDir, containerSandbox)
	if traceKey == "" && branchLabel == "" {
		return
	}
	path := resolveTraceStateFilePath(traceKey)
	if path == "" {
		return
	}
	tr := loadOrInitScopedSessionTrace(path, traceKey, wsRoot)
	if tr.ToolCallsCount == 0 {
		tr.ToolCallsCount = 1
	}
	recordTracePayloadDetailsWithKey(&tr, p, traceKey, wsRoot)
	updatePostToolShellTrace(&tr, p, traceKey, wsRoot)
	saveHookSessionTrace(path, tr)
}

func updatePostToolShellTrace(tr *HookSessionTrace, p *shellguard.HookPayload, traceKey, wsRoot string) {
	if p.CommandLine == "" {
		return
	}
	var changedAbs []string
	if !isNomosVerificationCommand(p.CommandLine) && shellguard.IsPotentialMutatingShellCommand(p.CommandLine) {
		changedAbs = discoverShellMutatedFiles(wsRoot, tr)
	}
	markContainerShellMutations(tr, traceKey, wsRoot, p.CommandLine, changedAbs)
	if !hasBehavioralExecutionFailure(p.ToolResponseText) {
		if (isBehavioralExecShellCommand(p.CommandLine) && len(changedAbs) == 0) ||
			(len(changedAbs) > 0 && hasTrailingBehavioralSubcommand(p.CommandLine)) {
			tr.DirtyBehavioralEdits = false
			tr.StopBlockStrikes = 0
		}
	}
	if isNomosVerificationCommand(p.CommandLine) && hasFailedVerificationResponse(p.ToolResponseText) {
		tr.DirtyUnverifiedEdits = true
	}
}

func recordTracePayloadDetailsWithKey(tr *HookSessionTrace, p *shellguard.HookPayload, traceKey, wtRoot string) {
	if cmd := strings.TrimSpace(p.CommandLine); cmd != "" {
		tr.ShellCommandsCount++
		if isRecognizedTestCommand(cmd) {
			tr.TestCommandsCount++
		}
	}
	if p.TargetFile == "" || p.CommandLine != "" || shellguard.IsReadOnlyTool(p.ToolName) {
		return
	}
	targets := p.TargetFiles
	if len(targets) == 0 {
		targets = []string{p.TargetFile}
	}
	for _, rawTarget := range targets {
		resolved := shellguard.NormalizeCanonicalPath(rawTarget, wtRoot)
		if rel, ok := strings.CutPrefix(resolved, wtRoot+"/"); ok && rel != "" && !strings.HasPrefix(rel, ".tmp/") {
			recordTargetFileMutationWithKey(tr, resolved, rel, traceKey, wtRoot)
		}
	}
}

func recordTargetFileMutationWithKey(tr *HookSessionTrace, resolved, rel, traceKey, wtRoot string) {
	tr.MutatedFiles = appendUniqueBounded(tr.MutatedFiles, rel, 64)
	tr.DirtyUnverifiedEdits = true
	if isContainerTraceKey(traceKey) {
		if isContainerExecutableRelPath(rel) {
			tr.DirtyBehavioralEdits = true
		}
	} else if isExecutableSourceRelPath(rel) && !handshake.HasWorkspaceAutomatedTests(wtRoot) {
		tr.DirtyBehavioralEdits = true
	}
	if dig := shellguard.ComputeFileContentDigest(resolved); dig != "" {
		if tr.ObservedDigests == nil {
			tr.ObservedDigests = make(map[string]string, 8)
		}
		tr.ObservedDigests[rel] = dig
	}
	recordBedrockMutationIfHighFanIn(wtRoot, rel, tr)
}

func refreshTraceObservedDigests(wsRoot string, tr *HookSessionTrace) {
	if wsRoot == "" || tr == nil {
		return
	}
	candidates := append(append([]string{}, tr.MutatedFiles...), shellguard.ListWorkspaceDirtyCandidateFiles(wsRoot)...)
	if tr.ObservedDigests == nil {
		tr.ObservedDigests = make(map[string]string, len(candidates))
	}
	for _, rel := range candidates {
		if dig := shellguard.ComputeFileContentDigest(filepath.Join(wsRoot, filepath.FromSlash(rel))); dig != "" {
			tr.ObservedDigests[rel] = dig
			tr.MutatedFiles = appendUniqueBounded(tr.MutatedFiles, rel, 64)
		}
	}
	tr.PendingShellRadar = nil
}

func discoverShellMutatedFiles(wsRoot string, tr *HookSessionTrace) []string {
	if wsRoot == "" || tr == nil {
		return nil
	}
	if tr.ObservedDigests == nil {
		tr.ObservedDigests = make(map[string]string, 16)
	}
	var changedAbs []string
	for _, rel := range shellguard.ListWorkspaceDirtyCandidateFiles(wsRoot) {
		absPath := filepath.Join(wsRoot, filepath.FromSlash(rel))
		dig := shellguard.ComputeFileContentDigest(absPath)
		if dig == "" || tr.ObservedDigests[rel] == dig {
			continue
		}
		tr.ObservedDigests[rel] = dig
		tr.MutatedFiles = appendUniqueBounded(tr.MutatedFiles, rel, 64)
		tr.PendingShellRadar = appendUniqueBounded(tr.PendingShellRadar, rel, 8)
		tr.DirtyUnverifiedEdits = true
		if isExecutableSourceRelPath(rel) && !handshake.HasWorkspaceAutomatedTests(wsRoot) {
			tr.DirtyBehavioralEdits = true
		}
		if len(changedAbs) < maxShellRadarFiles {
			changedAbs = append(changedAbs, absPath)
		}
	}
	return changedAbs
}

func resolveTraceStateFilePath(wtRoot string) string {
	canon := shellguard.NormalizeCanonicalPath(wtRoot, "/")
	if canon == "" {
		return ""
	}
	return hookCacheFilePath("nomos-hook-trace-", canon, ".json")
}

func loadOrInitScopedSessionTrace(path, traceKey, wtRoot string) HookSessionTrace {
	var existing HookSessionTrace
	if readRegularHookJSON(path, &existing) {
		return existing
	}
	tr := HookSessionTrace{WorktreeRoot: wtRoot}
	if isContainerTraceKey(traceKey) && wtRoot != "" {
		tr.ObservedDigests = seedInitialWorkspaceDigests(wtRoot)
	}
	return tr
}

// LoadHookSessionTrace loads persisted hook trace state for wtPath when present.
// @intent task_lifecycle_cli_spec.md
func LoadHookSessionTrace(wtPath string) *HookSessionTrace {
	return loadHookSessionTrace(wtPath)
}

func loadHookSessionTrace(wtPath string) *HookSessionTrace {
	if strings.TrimSpace(wtPath) == "" {
		return nil
	}
	var tr HookSessionTrace
	if !readRegularHookJSON(resolveTraceStateFilePath(wtPath), &tr) {
		return nil
	}
	return &tr
}

func saveHookSessionTrace(path string, tr HookSessionTrace) {
	writeRegularHookJSON(path, tr)
}

// ClearHookSessionTrace removes transient worktree hook trace state after 2PC release or abort.
// @intent task_lifecycle_cli_spec.md
func ClearHookSessionTrace(wtPath string) {
	if path := resolveTraceStateFilePath(wtPath); path != "" {
		if rErr := os.Remove(path); rErr != nil {
			return
		}
	}
}
