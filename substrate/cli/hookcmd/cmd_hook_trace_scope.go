package hookcmd

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
)

var nonZeroExitCodeRe = regexp.MustCompile(`(?i)(?:exited\s+with\s+(?:code|status)\s+[1-9][0-9]*|exit\s+(?:code|status)\s+[1-9][0-9]*)`)

func isBehavioralExecExt(pathOrExt string) bool {
	ext := strings.ToLower(filepath.Ext(pathOrExt))
	if ext == "" && strings.HasPrefix(pathOrExt, ".") {
		ext = strings.ToLower(pathOrExt)
	}
	if ext == ".rake" {
		return true
	}
	lang := workspace.LanguageByExt(ext)
	return lang != "" && lang != "go" && lang != "c" && lang != "cpp" && workspace.IsCodeLanguage(lang)
}

func appendUniqueBounded(items []string, candidate string, limit int) []string {
	if candidate == "" || len(items) >= limit || containsTraceItem(items, candidate) {
		return items
	}
	return append(items, candidate)
}

func isRecognizedTestCommand(cmdLine string) bool {
	return hasAnySubstring(strings.ToLower(cmdLine),
		"go test", "pytest", "py.test", "cargo test", "npm test",
		"pnpm test", "yarn test", "vitest", "jest", "bun test",
		"unittest", "ctest", "nomos verify", "nomos task review",
	)
}

func resolveWorktreeTraceRoot(p *shellguard.HookPayload, hermeticDir string) string {
	candidates := append([]string{hermeticDir, p.TargetFile, p.Cwd}, p.WorkspacePaths...)
	baseCwd := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	for _, raw := range candidates {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if wt := extractEnclosingWorktreeRoot(shellguard.NormalizeCanonicalPath(raw, baseCwd)); wt != "" {
			return wt
		}
	}
	return ""
}

func extractEnclosingWorktreeRoot(slashPath string) string {
	const marker = "/worktrees/"
	idx := strings.Index(slashPath, marker)
	if idx < 0 {
		return ""
	}
	rest := slashPath[idx+len(marker):]
	seg := rest
	if slash := strings.IndexByte(rest, '/'); slash >= 0 {
		seg = rest[:slash]
	}
	if seg == "" {
		return ""
	}
	return filepath.ToSlash(slashPath[:idx+len(marker)+len(seg)])
}

func isExecutableSourceRelPath(rel string) bool {
	slash := strings.ToLower(filepath.ToSlash(strings.TrimSpace(rel)))
	if slash == "" || strings.HasPrefix(slash, ".tmp/") || isAutomatedTestRelPath(slash) {
		return false
	}
	return isBehavioralExecExt(slash)
}

func anyExecutableSourceRel(rels []string) bool {
	for _, r := range rels {
		if isExecutableSourceRelPath(r) {
			return true
		}
	}
	return false
}

func anyExecutableSourceAbs(wsRoot string, absPaths []string) bool {
	for _, abs := range absPaths {
		rel := abs
		if wsRoot != "" {
			if computed, err := filepath.Rel(wsRoot, abs); err == nil {
				rel = computed
			}
		}
		if isExecutableSourceRelPath(rel) {
			return true
		}
	}
	return false
}

func isAutomatedTestRelPath(lowerSlash string) bool {
	return workspace.IsPolyglotTestPath(lowerSlash) ||
		strings.HasPrefix(lowerSlash, ".tmp/tests/") || strings.HasPrefix(lowerSlash, ".tmp/test/") ||
		strings.Contains(lowerSlash, "/.tmp/tests/") || strings.Contains(lowerSlash, "/.tmp/test/")
}

func isBehavioralExecShellCommand(cmdLine string) bool {
	head := stripShellHeredocBody(cmdLine)
	if head == "" || isNomosVerificationCommand(head) {
		return false
	}
	for _, seg := range strings.Split(head, "&&") {
		if isBehavioralExecSegment(seg) {
			return true
		}
	}
	return false
}

func isBehavioralExecSegment(seg string) bool {
	trimmed := strings.TrimSpace(seg)
	if trimmed == "" || isNomosVerificationCommand(trimmed) {
		return false
	}
	lower := strings.ToLower(trimmed)
	if hasAnySubstring(lower, "py_compile", "node --check", "tsc --noemit", "cargo check", "ruff check", "ruff format", "black ") {
		return false
	}
	if isRecognizedTestCommand(trimmed) {
		return true
	}
	return hasAnySubstring(lower,
		"python ", "python3 ", "uv run", "node ", "tsx ", "ruby ", "cargo run",
		"go run", "bash ", "sh ", "make ", "ctest", "./", "/app/", ".venv/bin/python",
	)
}

func stripShellHeredocBody(cmdLine string) string {
	trimmed := strings.TrimSpace(cmdLine)
	if idx := strings.Index(trimmed, "<<"); idx != -1 {
		return strings.TrimSpace(trimmed[:idx])
	}
	return trimmed
}

func hasBehavioralExecutionFailure(resp string) bool {
	if hasFailedVerificationResponse(resp) || nonZeroExitCodeRe.MatchString(resp) {
		return true
	}
	return hasAnySubstring(strings.ToLower(resp), "traceback (most recent call last)", "assertionerror", "syntaxerror")
}

func resolveContainerSessionTraceScope(p *shellguard.HookPayload) (string, string) {
	if p == nil {
		return "", ""
	}
	baseCwd := shellguard.FirstNonEmpty(p.Cwd, shellguard.ResolveWorkspaceDir(p, ""))
	if baseCwd == "" || baseCwd == "." {
		baseCwd = containerDefaultWorkdir
	}
	canonRoot := shellguard.NormalizeCanonicalPath(baseCwd, "/")
	if canonRoot == "" {
		return "", ""
	}
	sess := shellguard.FirstNonEmpty(strings.TrimSpace(p.SessionID), "default")
	return "/__nomos_container_trace__/" + strings.TrimPrefix(canonRoot, "/") + "/" + sess, canonRoot
}

func seedInitialWorkspaceDigests(wsRoot string) map[string]string {
	cands := shellguard.ListWorkspaceDirtyCandidateFiles(wsRoot)
	if len(cands) == 0 {
		return nil
	}
	out := make(map[string]string, len(cands))
	for _, rel := range cands {
		if dig := shellguard.ComputeFileContentDigest(filepath.Join(wsRoot, filepath.FromSlash(rel))); dig != "" {
			out[rel] = dig
		}
	}
	return out
}

func resolveTraceScopeWithContainer(p *shellguard.HookPayload, hermeticDir string, containerSandbox bool) (string, string, string) {
	if wtRoot := resolveWorktreeTraceRoot(p, hermeticDir); wtRoot != "" {
		return wtRoot, wtRoot, ""
	}
	if key, root, lbl := resolveBranchGuardScopeFromPayload(p, hermeticDir); key != "" || lbl != "" {
		return key, root, lbl
	}
	if containerSandbox && hermeticDir == "" {
		cKey, cRoot := resolveContainerSessionTraceScope(p)
		return cKey, cRoot, ""
	}
	return "", "", ""
}

func isContainerTraceKey(traceKey string) bool {
	return strings.HasPrefix(traceKey, "/__nomos_container_trace__/")
}

func isContainerExecutableRelPath(rel string) bool {
	slash := strings.ToLower(filepath.ToSlash(strings.TrimSpace(rel)))
	if slash == "" || strings.HasPrefix(slash, ".tmp/") || isAutomatedTestRelPath(slash) {
		return false
	}
	if isBehavioralExecExt(slash) {
		return true
	}
	switch strings.ToLower(filepath.Ext(slash)) {
	case ".go", ".c", ".cpp", ".cc", ".cxx", ".rs", ".sh":
		return true
	default:
		return false
	}
}

func markContainerShellMutations(tr *HookSessionTrace, traceKey, wsRoot, cmdLine string, changedAbs []string) {
	if tr == nil || !isContainerTraceKey(traceKey) || len(changedAbs) == 0 {
		return
	}
	if isNomosVerificationCommand(cmdLine) || hasTrailingBehavioralSubcommand(cmdLine) {
		return
	}
	prefix := strings.TrimRight(filepath.ToSlash(wsRoot), "/") + "/"
	for _, absPath := range changedAbs {
		rel := strings.TrimPrefix(filepath.ToSlash(absPath), prefix)
		if isContainerExecutableRelPath(rel) {
			tr.DirtyBehavioralEdits = true
		}
	}
}

func hasTrailingBehavioralSubcommand(cmdLine string) bool {
	last := ""
	for _, chunk := range strings.Split(stripShellHeredocBody(cmdLine), "\n") {
		for _, part := range strings.Split(chunk, "&&") {
			if t := strings.TrimSpace(part); t != "" {
				last = t
			}
		}
	}
	if last == "" || strings.Contains(last, ">") || strings.Contains(strings.ToLower(last), "tee ") {
		return false
	}
	return isBehavioralExecSegment(last)
}

func loadOrSyncStopTrace(traceKey, wsRoot string) *HookSessionTrace {
	tr := loadHookSessionTrace(traceKey)
	if tr == nil {
		if isContainerTraceKey(traceKey) || wsRoot == "" {
			return nil
		}
		return seedStopTraceFromDirtyGit(traceKey, wsRoot)
	}
	if wsRoot != "" {
		syncStopTraceShellChanges(traceKey, wsRoot, tr)
	}
	return tr
}

func seedStopTraceFromDirtyGit(traceKey, wsRoot string) *HookSessionTrace {
	dirty := shellguard.ListGitDirtySourceFiles(wsRoot)
	if len(dirty) == 0 {
		return nil
	}
	seeded := HookSessionTrace{
		WorktreeRoot:         wsRoot,
		MutatedFiles:         dirty,
		DirtyUnverifiedEdits: true,
		DirtyBehavioralEdits: anyExecutableSourceRel(dirty) && !handshake.HasWorkspaceAutomatedTests(wsRoot),
	}
	refreshTraceObservedDigests(wsRoot, &seeded)
	if path := resolveTraceStateFilePath(traceKey); path != "" {
		saveHookSessionTrace(path, seeded)
	}
	return &seeded
}

func syncStopTraceShellChanges(traceKey, wsRoot string, tr *HookSessionTrace) {
	changed := discoverShellMutatedFiles(wsRoot, tr)
	if len(changed) == 0 {
		return
	}
	if anyExecutableSourceAbs(wsRoot, changed) && !handshake.HasWorkspaceAutomatedTests(wsRoot) {
		tr.DirtyBehavioralEdits = true
	}
	if path := resolveTraceStateFilePath(traceKey); path != "" {
		saveHookSessionTrace(path, *tr)
	}
}
