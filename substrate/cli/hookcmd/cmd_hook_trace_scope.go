package hookcmd

import (
	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
)

const maxAutomatedTestWalkFiles = 256

var nonZeroExitCodeRe = regexp.MustCompile(`(?i)(?:exited\s+with\s+(?:code|status)\s+[1-9][0-9]*|exit\s+(?:code|status)\s+[1-9][0-9]*)`)

func isBehavioralTestSkipDir(name string) bool {
	return name == constants.DirNomosHome || workspace.IsIgnoredScanDir(name)
}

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
	if candidate == "" || len(items) >= limit {
		return items
	}
	for _, existing := range items {
		if existing == candidate {
			return items
		}
	}
	return append(items, candidate)
}

func isRecognizedTestCommand(cmdLine string) bool {
	lower := strings.ToLower(cmdLine)
	for _, tok := range []string{
		"go test", "pytest", "py.test", "cargo test", "npm test",
		"pnpm test", "yarn test", "vitest", "jest", "bun test",
		"unittest", "ctest", "nomos verify", "nomos task review",
	} {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

// resolveWorktreeTraceRoot extracts the enclosing '/worktrees/<name>' root when operating in a task worktree.
func resolveWorktreeTraceRoot(p *shellguard.HookPayload, hermeticDir string) string {
	candidates := []string{hermeticDir, p.TargetFile, p.Cwd}
	candidates = append(candidates, p.WorkspacePaths...)
	baseCwd := resolveHookWorkspaceDir(p, hermeticDir)
	for _, raw := range candidates {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		norm := shellguard.NormalizeCanonicalPath(raw, baseCwd)
		if wt := extractEnclosingWorktreeRoot(norm); wt != "" {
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
	if rest == "" {
		return ""
	}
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
	if workspace.IsPolyglotTestPath(lowerSlash) {
		return true
	}
	return strings.HasPrefix(lowerSlash, ".tmp/tests/") || strings.HasPrefix(lowerSlash, ".tmp/test/") ||
		strings.Contains(lowerSlash, "/.tmp/tests/") || strings.Contains(lowerSlash, "/.tmp/test/")
}

func hasWorkspaceAutomatedTests(wsRoot string) bool {
	if strings.TrimSpace(wsRoot) == "" {
		return false
	}
	cleanRoot := filepath.Clean(wsRoot)
	subs := append([]string{filepath.Join(".tmp", "tests"), filepath.Join(".tmp", "test")}, workspace.TestDirNames()...)
	for _, sub := range subs {
		if dirContainsTestSource(filepath.Join(cleanRoot, sub)) {
			return true
		}
	}
	return walkRootForAutomatedTests(cleanRoot)
}

func dirContainsTestSource(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || found {
			return nil
		}
		if d.IsDir() {
			if isBehavioralTestSkipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if isBehavioralExecExt(d.Name()) || strings.HasSuffix(strings.ToLower(d.Name()), "_test.go") {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func walkRootForAutomatedTests(cleanRoot string) bool {
	found := false
	seen := 0
	_ = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || found {
			return nil
		}
		if d.IsDir() {
			if path != cleanRoot && (isBehavioralTestSkipDir(d.Name()) || d.Name() == ".tmp") {
				return filepath.SkipDir
			}
			return nil
		}
		seen++
		if seen > maxAutomatedTestWalkFiles {
			return fs.SkipAll
		}
		rel, rErr := filepath.Rel(cleanRoot, path)
		if rErr == nil && isAutomatedTestRelPath(strings.ToLower(filepath.ToSlash(rel))) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func isBehavioralExecShellCommand(cmdLine string) bool {
	trimmed := strings.TrimSpace(cmdLine)
	if trimmed == "" || isNomosVerificationCommand(trimmed) {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, syntaxOnly := range []string{"py_compile", "node --check", "tsc --noemit", "cargo check", "ruff check", "ruff format", "black "} {
		if strings.Contains(lower, syntaxOnly) {
			return false
		}
	}
	if isRecognizedTestCommand(trimmed) {
		return true
	}
	for _, tok := range []string{
		"python ", "python3 ", "uv run", "node ", "tsx ", "ruby ", "cargo run",
		"go run", "bash ", "sh ", "make ", "ctest", "./", "/app/", ".venv/bin/python",
	} {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

func hasBehavioralExecutionFailure(resp string) bool {
	if hasFailedVerificationResponse(resp) || nonZeroExitCodeRe.MatchString(resp) {
		return true
	}
	lower := strings.ToLower(resp)
	return hasAnySubstring(lower,
		"traceback (most recent call last)",
		"assertionerror",
		"syntaxerror",
	)
}

func resolveContainerSessionTraceScope(p *shellguard.HookPayload) (string, string) {
	if p == nil {
		return "", ""
	}
	baseCwd := firstNonEmpty(p.Cwd, resolveHookWorkspaceDir(p, ""))
	if baseCwd == "" || baseCwd == "." {
		baseCwd = containerDefaultWorkdir
	}
	canonRoot := shellguard.NormalizeCanonicalPath(baseCwd, "/")
	if canonRoot == "" {
		return "", ""
	}
	sess := strings.TrimSpace(p.SessionID)
	if sess == "" {
		sess = "default"
	}
	return "/__nomos_container_trace__/" + strings.TrimPrefix(canonRoot, "/") + "/" + sess, canonRoot
}

func isContainerSourceMutationExt(pathOrExt string) bool {
	if isBehavioralExecExt(pathOrExt) {
		return true
	}
	switch strings.ToLower(filepath.Ext(pathOrExt)) {
	case ".go", ".c", ".cpp", ".cc", ".cxx", ".rs", ".sh":
		return true
	default:
		return false
	}
}

func seedInitialWorkspaceDigests(wsRoot string) map[string]string {
	cands := listWorkspaceDirtyCandidateFiles(wsRoot)
	if len(cands) == 0 {
		return nil
	}
	out := make(map[string]string, len(cands))
	for _, rel := range cands {
		if dig := computeFileContentDigest(filepath.Join(wsRoot, filepath.FromSlash(rel))); dig != "" {
			out[rel] = dig
		}
	}
	return out
}

func resolveTraceScopeAndWorkspace(p *shellguard.HookPayload, hermeticDir string) (string, string, string) {
	return resolveTraceScopeWithContainer(p, hermeticDir, false)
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
	return isContainerSourceMutationExt(slash)
}

func markContainerShellMutations(tr *HookSessionTrace, traceKey, cmdLine string) {
	if tr == nil || !isContainerTraceKey(traceKey) || len(tr.PendingShellRadar) == 0 {
		return
	}
	if !isPotentialMutatingShellCommand(cmdLine) || hasTrailingBehavioralSubcommand(cmdLine) {
		return
	}
	for _, rel := range tr.PendingShellRadar {
		if isContainerExecutableRelPath(rel) {
			tr.DirtyBehavioralEdits = true
		}
	}
}

func hasTrailingBehavioralSubcommand(cmdLine string) bool {
	last := ""
	for _, chunk := range strings.FieldsFunc(cmdLine, func(r rune) bool { return r == '\n' }) {
		for _, part := range strings.Split(chunk, "&&") {
			if t := strings.TrimSpace(part); t != "" {
				last = t
			}
		}
	}
	if last == "" || strings.Contains(last, ">") || strings.Contains(strings.ToLower(last), "tee ") {
		return false
	}
	return isBehavioralExecShellCommand(last)
}
