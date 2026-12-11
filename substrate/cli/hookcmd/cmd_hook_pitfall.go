package hookcmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
)

type scopeMutationPair struct {
	relDir  string
	relFile string
}

func evaluateJITDirectoryPitfallAdvisory(p *shellguard.HookPayload, hermeticDir string) string {
	wtRoot := resolveWorktreeTraceRoot(p, hermeticDir)
	if wtRoot == "" {
		return ""
	}
	tracePath := resolveTraceStateFilePath(wtRoot)
	if tracePath == "" {
		return ""
	}
	canonWt := shellguard.NormalizeCanonicalPath(wtRoot, "/")
	baseCwd := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	tr := loadOrInitScopedSessionTrace(tracePath, wtRoot, wtRoot)
	pairs, dirty := collectUnseenMutationScopes(p, &tr, canonWt, baseCwd)
	if dirty {
		saveHookSessionTrace(tracePath, tr)
	}
	if len(pairs) == 0 {
		return ""
	}
	if _, err := os.Stat(config.ResolveMnemeDBPath()); err != nil {
		return ""
	}
	repoRoot := resolveWorktreePrimaryRepoRoot(wtRoot)
	taskKey := ExtractTaskKeyFromDirName(filepath.Base(filepath.Clean(wtRoot)))
	var lines []string
	for _, pair := range pairs {
		for _, item := range recallScopedDirectoryPitfalls(repoRoot, taskKey, pair.relFile, pair.relDir) {
			lines = append(lines, fmt.Sprintf("⚡ [Nomos JIT Pitfall · %s] %s", pair.relDir, item))
		}
	}
	return strings.Join(lines, "\n")
}

func collectUnseenMutationScopes(p *shellguard.HookPayload, tr *HookSessionTrace, canonWt, baseCwd string) ([]scopeMutationPair, bool) {
	targets := p.TargetFiles
	if len(targets) == 0 && p.TargetFile != "" {
		targets = []string{p.TargetFile}
	}
	var unseen []scopeMutationPair
	dirty := false
	for _, rawTarget := range targets {
		resolved := shellguard.NormalizeCanonicalPath(rawTarget, baseCwd)
		relFile, ok := strings.CutPrefix(resolved, canonWt+"/")
		if !ok || isIgnoredPitfallScopeFile(relFile) {
			continue
		}
		relDir := mem.DeriveDirectoryScope("", []string{relFile})
		if relDir == "" || containsTraceItem(tr.RecalledPitfallDirs, relDir) {
			continue
		}
		tr.RecalledPitfallDirs = appendUniqueBounded(tr.RecalledPitfallDirs, relDir, 64)
		dirty = true
		unseen = append(unseen, scopeMutationPair{relDir: relDir, relFile: relFile})
	}
	return unseen, dirty
}

func isIgnoredPitfallScopeFile(relFile string) bool {
	return relFile == "" || strings.HasPrefix(relFile, ".") || strings.Contains(relFile, "/.tmp/")
}

func containsTraceItem(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func recallScopedDirectoryPitfalls(repoRoot, taskKey, relFile, relDir string) []string {
	matchedSet := collectMatchingScopedPitfallSet(repoRoot, relDir)
	if len(matchedSet) == 0 {
		return nil
	}
	var scoped []string
	for _, item := range mem.RecallRepoPitfallsForTask(repoRoot, taskKey, []string{relFile}, 2) {
		if matchedSet[item] {
			scoped = append(scoped, item)
		}
	}
	return scoped
}

func collectMatchingScopedPitfallSet(repoRoot, relDir string) map[string]bool {
	store, err := mem.NewStore("")
	if err != nil {
		return nil
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			return
		}
	}()
	all, err := store.ListAll()
	if err != nil {
		return nil
	}
	repoID := strings.ToLower(filepath.Base(filepath.Clean(repoRoot)))
	topicSuffix := ":" + strings.ToLower(strings.TrimSpace(relDir))
	inBracketTag := " in " + relDir + "]"
	matched := make(map[string]bool)
	for _, m := range all {
		if m == nil || m.Status != mem.StatusActive || (m.Kind != mem.KindPitfall && m.Kind != mem.KindDeadEnd) || strings.ToLower(strings.TrimSpace(m.RepoID)) != repoID {
			continue
		}
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(m.Topic)), topicSuffix) || strings.Contains(m.Content, inBracketTag) {
			matched[m.Content] = true
		}
	}
	return matched
}

func resolveWorktreePrimaryRepoRoot(wtRoot string) string {
	if pr, err := workspace.FindRepoRoot(wtRoot); err == nil && pr != "" {
		return filepath.Clean(pr)
	}
	if idx := strings.Index(filepath.ToSlash(wtRoot), "/worktrees/"); idx > 0 {
		return filepath.FromSlash(filepath.ToSlash(wtRoot)[:idx])
	}
	return filepath.Clean(wtRoot)
}

func evaluateTestPlacementHygieneAdvisory(resolved, baseCwd string) string {
	wsRoot := resolveHygieneRoot(resolved, baseCwd)
	if wsRoot == "" || !isWorkspaceTestPath(resolved, wsRoot) {
		return ""
	}
	if !hasExplicitNomosConfig(resolved, baseCwd) && !hasExplicitNomosConfig(resolved, wsRoot) {
		return ""
	}
	rel, err := filepath.Rel(wsRoot, resolved)
	if err != nil {
		return ""
	}
	slashRel := filepath.ToSlash(filepath.Clean(rel))
	if slashRel == "." || strings.HasPrefix(slashRel, "..") || strings.HasPrefix(strings.ToLower(slashRel), ".tmp/") {
		return ""
	}
	if !workspaceHasZeroTrackedTests(wsRoot) || !markTestHygieneAdvisedOnce(wsRoot) {
		return ""
	}
	return fmt.Sprintf(
		"💡 [Nomos Deliverable Hygiene] Created '%s' outside '.tmp/tests/' in a workspace with zero baseline tests; keep deliverable files clean by placing scratch verification tests under '.tmp/tests/test_<module>.py' (or '.tmp/tests/') unless tests were explicitly requested.",
		slashRel,
	)
}

func resolveHygieneRoot(resolved, baseCwd string) string {
	for _, cand := range []string{resolved, baseCwd} {
		if pr, err := workspace.FindRepoRoot(cand); err == nil && pr != "" {
			return shellguard.NormalizeCanonicalPath(pr, pr)
		}
	}
	if strings.TrimSpace(baseCwd) == "" {
		return ""
	}
	return shellguard.NormalizeCanonicalPath(baseCwd, baseCwd)
}

func workspaceHasZeroTrackedTests(wsRoot string) bool {
	if strings.TrimSpace(wsRoot) == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(wsRoot, ".git")); err != nil {
		return true
	}
	out, gErr := workspace.RunSafeGit(wsRoot, "ls-files")
	if gErr != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if rel := strings.TrimSpace(line); rel != "" && isWorkspaceTestPath(filepath.Join(wsRoot, filepath.FromSlash(rel)), wsRoot) {
			return false
		}
	}
	return true
}

func markTestHygieneAdvisedOnce(wsRoot string) bool {
	sum := sha256.Sum256([]byte(filepath.Clean(wsRoot)))
	marker := filepath.Join(os.TempDir(), "nomos-test-hygiene-"+hex.EncodeToString(sum[:8])+".seen")
	if _, err := os.Stat(marker); err == nil {
		return false
	}
	if wErr := os.WriteFile(marker, []byte("1"), 0600); wErr != nil {
		return true
	}
	return true
}
