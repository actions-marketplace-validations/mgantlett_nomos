// Package workspace provides Git defense hook installation, core.hooksPath resolution, and Branch Guard distillation hooks.
package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

// PostCommitHookScript invokes nomos hook post-commit on Branch Guard commits and chains post-commit.user hooks.
const PostCommitHookScript = `#!/usr/bin/env bash
{
    if [[ "${NOMOS_INIT_IN_PROGRESS:-0}" == "1" ]]; then
        exit 0
    fi

    REPO_ROOT=$(git rev-parse --show-toplevel 2>/dev/null)
    if [ -n "$REPO_ROOT" ] && [ -f "$REPO_ROOT/nomos.yaml" ] && grep -qE '^[[:space:]]*isolation_mode:[[:space:]]*["'\'']?branch["'\'']?([[:space:]]*(#.*)?)?$' "$REPO_ROOT/nomos.yaml"; then
        NOMOS_BIN=""
        if command -v nomos >/dev/null 2>&1; then
            NOMOS_BIN="nomos"
        elif [ -n "${GOBIN:-}" ] && [ -x "${GOBIN}/nomos" ]; then
            NOMOS_BIN="${GOBIN}/nomos"
        elif [ -x "$HOME/go/bin/nomos" ]; then
            NOMOS_BIN="$HOME/go/bin/nomos"
        elif [ -x "$HOME/.local/bin/nomos" ]; then
            NOMOS_BIN="$HOME/.local/bin/nomos"
        elif [ -x "$HOME/bin/nomos" ]; then
            NOMOS_BIN="$HOME/bin/nomos"
        fi

        if [ -n "$NOMOS_BIN" ]; then
            "$NOMOS_BIN" hook post-commit --dir "$REPO_ROOT" 2>/dev/null || true
        fi
    fi

    USER_HOOK="${BASH_SOURCE[0]}.user"
    if [ -x "$USER_HOOK" ]; then
        "$USER_HOOK" "$@" || exit $?
    fi
    exit 0
}
`

// PostMergeHookScript invokes nomos hook git-ingress on incoming merges and chains post-merge.user hooks.
const PostMergeHookScript = `#!/usr/bin/env bash
{
    if [[ "${NOMOS_INIT_IN_PROGRESS:-0}" == "1" ]]; then
        exit 0
    fi

    REPO_ROOT=$(env -u GIT_DIR -u GIT_WORK_TREE git rev-parse --show-toplevel 2>/dev/null || pwd)
    if [ -n "$REPO_ROOT" ]; then
        NOMOS_BIN=""
        if command -v nomos >/dev/null 2>&1; then
            NOMOS_BIN="nomos"
        elif [ -n "${GOBIN:-}" ] && [ -x "${GOBIN}/nomos" ]; then
            NOMOS_BIN="${GOBIN}/nomos"
        elif [ -x "$HOME/go/bin/nomos" ]; then
            NOMOS_BIN="$HOME/go/bin/nomos"
        elif [ -x "$HOME/.local/bin/nomos" ]; then
            NOMOS_BIN="$HOME/.local/bin/nomos"
        elif [ -x "$HOME/bin/nomos" ]; then
            NOMOS_BIN="$HOME/bin/nomos"
        fi
        if [ -n "$NOMOS_BIN" ]; then
            "$NOMOS_BIN" hook git-ingress --event post-merge --dir "$REPO_ROOT" || true
        fi
    fi

    USER_HOOK="${BASH_SOURCE[0]}.user"
    if [ -x "$USER_HOOK" ]; then
        "$USER_HOOK" "$@" || exit $?
    fi
    exit 0
}
`

// PostCheckoutHookScript invokes nomos hook git-ingress on branch checkouts and chains post-checkout.user hooks.
const PostCheckoutHookScript = `#!/usr/bin/env bash
{
    if [[ "${NOMOS_INIT_IN_PROGRESS:-0}" == "1" ]]; then
        exit 0
    fi

    REPO_ROOT=$(env -u GIT_DIR -u GIT_WORK_TREE git rev-parse --show-toplevel 2>/dev/null || pwd)
    if [[ "${3:-1}" == "1" ]] && [ -n "$REPO_ROOT" ]; then
        NOMOS_BIN=""
        if command -v nomos >/dev/null 2>&1; then
            NOMOS_BIN="nomos"
        elif [ -n "${GOBIN:-}" ] && [ -x "${GOBIN}/nomos" ]; then
            NOMOS_BIN="${GOBIN}/nomos"
        elif [ -x "$HOME/go/bin/nomos" ]; then
            NOMOS_BIN="$HOME/go/bin/nomos"
        elif [ -x "$HOME/.local/bin/nomos" ]; then
            NOMOS_BIN="$HOME/.local/bin/nomos"
        elif [ -x "$HOME/bin/nomos" ]; then
            NOMOS_BIN="$HOME/bin/nomos"
        fi
        if [ -n "$NOMOS_BIN" ]; then
            "$NOMOS_BIN" hook git-ingress --event post-checkout --prev "${1:-}" --next "${2:-}" --dir "$REPO_ROOT" || true
        fi
    fi

    USER_HOOK="${BASH_SOURCE[0]}.user"
    if [ -x "$USER_HOOK" ]; then
        "$USER_HOOK" "$@" || exit $?
    fi
    exit 0
}
`

const (
	nomosNotesPushRefspec  = "refs/notes/nomos/*:refs/notes/nomos/*"
	nomosNotesFetchRefspec = "+refs/notes/nomos/*:refs/notes/nomos/*"
)

func resolveGitCommonDir(repoRoot string) (string, error) {
	cmd := SafeGitCommand(repoRoot, "rev-parse", "--git-common-dir")
	out, err := cmd.Output()
	if err == nil {
		p := strings.TrimSpace(string(out))
		if !filepath.IsAbs(p) {
			p = filepath.Join(repoRoot, p)
		}
		return filepath.Clean(p), nil
	}
	return filepath.Join(repoRoot, ".git"), nil
}

// ResolveGitHooksDir resolves the active Git hooks directory, honoring repo-local core.hooksPath when configured.
func ResolveGitHooksDir(repoRoot string) (string, error) {
	cleanRoot, err := resolveHookRepoRoot(repoRoot)
	if err != nil {
		return "", err
	}
	if out, cErr := SafeGitCommand(cleanRoot, "config", "--local", "--get", "core.hooksPath").Output(); cErr == nil {
		raw := strings.TrimSpace(string(out))
		if raw != "" && raw != "/dev/null" && raw != os.DevNull {
			return normalizeConfiguredHooksPath(cleanRoot, raw), nil
		}
	}
	gitDir, gErr := resolveGitCommonDir(cleanRoot)
	if gErr != nil {
		return "", types.NewNomosError(types.ErrCodeBoundary, "failed resolving git dir: %v", gErr)
	}
	return filepath.Join(gitDir, "hooks"), nil
}

func resolveHookRepoRoot(repoRoot string) (string, error) {
	if strings.TrimSpace(repoRoot) != "" {
		return repoRoot, nil
	}
	return FindRepoRoot("")
}

func normalizeConfiguredHooksPath(repoRoot, raw string) string {
	resolved := raw
	if strings.HasPrefix(resolved, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			resolved = filepath.Join(home, strings.TrimPrefix(resolved, "~/"))
		}
	}
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(repoRoot, resolved)
	}
	return filepath.Clean(resolved)
}

func isNomosManagedHookContent(content string) bool {
	return strings.Contains(content, "NOMOS_IN_GIT_HOOK") ||
		strings.Contains(content, "Nomos ") ||
		strings.Contains(content, "hook post-commit") ||
		strings.Contains(content, "hook git-ingress")
}

func writeManagedHookFile(hooksDir, name, script string) error {
	hookPath := filepath.Join(hooksDir, name)
	if existing, err := os.ReadFile(hookPath); err == nil && len(bytes.TrimSpace(existing)) > 0 {
		if !isNomosManagedHookContent(string(existing)) {
			if bErr := os.WriteFile(hookPath+".user", existing, 0755); bErr != nil {
				return types.NewNomosError(types.ErrCodeBoundary, "failed backing up %s hook: %v", name, bErr)
			}
		}
	}
	if err := os.WriteFile(hookPath, []byte(script), 0755); err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed writing %s hook: %v", name, err)
	}
	return nil
}

// InstallHooks installs pre-commit, commit-msg, pre-push, and post-commit defense hooks into the active Git hooks directory.
func InstallHooks(repoRoot string) error {
	cleanRoot, err := resolveHookRepoRoot(repoRoot)
	if err != nil {
		return err
	}
	hooksDir, hErr := ResolveGitHooksDir(cleanRoot)
	if hErr != nil {
		return hErr
	}
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed creating hooks directory: %v", err)
	}
	hooks := []struct{ name, script string }{
		{"pre-commit", PreCommitHookScript},
		{"commit-msg", CommitMsgHookScript},
		{"pre-push", PrePushHookScript},
		{"post-commit", PostCommitHookScript},
		{"post-merge", PostMergeHookScript},
		{"post-checkout", PostCheckoutHookScript},
	}
	for _, h := range hooks {
		if wErr := writeManagedHookFile(hooksDir, h.name, h.script); wErr != nil {
			return wErr
		}
	}
	EnsureGitExcludeBoundaries(cleanRoot)
	EnsureOriginNotesRefspecs(cleanRoot)
	return nil
}

// EnsureHooksInstalled audits active Git hooks and installs canonical hooks if missing or drifting.
func EnsureHooksInstalled(repoRoot string) (bool, error) {
	cleanRoot, err := resolveHookRepoRoot(repoRoot)
	if err != nil {
		return false, err
	}
	hooksDir, hErr := ResolveGitHooksDir(cleanRoot)
	if hErr != nil {
		return false, hErr
	}
	if hookMatches(filepath.Join(hooksDir, "pre-commit"), PreCommitHookScript) &&
		hookMatches(filepath.Join(hooksDir, "commit-msg"), CommitMsgHookScript) &&
		hookMatches(filepath.Join(hooksDir, "pre-push"), PrePushHookScript) &&
		hookMatches(filepath.Join(hooksDir, "post-commit"), PostCommitHookScript) &&
		hookMatches(filepath.Join(hooksDir, "post-merge"), PostMergeHookScript) &&
		hookMatches(filepath.Join(hooksDir, "post-checkout"), PostCheckoutHookScript) {
		EnsureGitExcludeBoundaries(cleanRoot)
		EnsureOriginNotesRefspecs(cleanRoot)
		return false, nil
	}
	return true, InstallHooks(cleanRoot)
}

// EnsureOriginNotesRefspecs idempotently configures additive push and fetch refspecs
// for refs/notes/nomos/* when an origin remote exists, preserving default HEAD pushes.
func EnsureOriginNotesRefspecs(repoRoot string) {
	if strings.TrimSpace(repoRoot) == "" {
		return
	}
	originOut, err := SafeGitCommand(repoRoot, "config", "--get", "remote.origin.url").Output()
	if err != nil || strings.TrimSpace(string(originOut)) == "" {
		return
	}
	pushOut, pErr := SafeGitCommand(repoRoot, "config", "--get-all", "remote.origin.push").Output()
	pushLines := strings.TrimSpace(string(pushOut))
	if pErr != nil || !strings.Contains(pushLines, "refs/notes/nomos/") {
		if pushLines == "" {
			if rErr := SafeGitCommand(repoRoot, "config", "--add", "remote.origin.push", "HEAD").Run(); rErr != nil {
				return
			}
		}
		if rErr := SafeGitCommand(repoRoot, "config", "--add", "remote.origin.push", nomosNotesPushRefspec).Run(); rErr != nil {
			return
		}
	}
	fetchOut, fErr := SafeGitCommand(repoRoot, "config", "--get-all", "remote.origin.fetch").Output()
	if fErr == nil && !strings.Contains(string(fetchOut), "refs/notes/nomos/") {
		if rErr := SafeGitCommand(repoRoot, "config", "--add", "remote.origin.fetch", nomosNotesFetchRefspec).Run(); rErr != nil {
			return
		}
	}
}

func hookMatches(path, expected string) bool {
	fi, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && fi.Mode()&0111 == 0) {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return string(data) == expected
}

var canonicalExcludeEntries = []string{
	"/worktrees/",
	"/.tmp/",
	"*.tmp",
	"*.bak",
	"*.orig",
	"*.swp",
}

// EnsureGitExcludeBoundaries self-heals canonical scratch and worktree patterns in .git/info/exclude.
func EnsureGitExcludeBoundaries(repoRoot string) {
	if strings.TrimSpace(repoRoot) == "" {
		return
	}
	gitDir, err := resolveGitCommonDir(repoRoot)
	if err != nil {
		return
	}
	infoDir := filepath.Join(gitDir, "info")
	if mkErr := os.MkdirAll(infoDir, 0755); mkErr != nil {
		return
	}
	excludePath := filepath.Join(infoDir, "exclude")
	existingBytes, rErr := os.ReadFile(excludePath)
	var existing string
	if rErr == nil {
		existing = string(existingBytes)
	}
	var missing []string
	for _, pat := range canonicalExcludeEntries {
		if !excludeContainsPattern(existing, pat) {
			missing = append(missing, pat)
		}
	}
	if len(missing) == 0 {
		return
	}
	var sb strings.Builder
	sb.WriteString(existing)
	if len(existing) > 0 && !strings.HasSuffix(existing, "\n") {
		sb.WriteString("\n")
	}
	sb.WriteString("# Nomos Self-Healed Scratch & Worktree Boundaries\n")
	for _, m := range missing {
		sb.WriteString(m + "\n")
	}
	if wErr := os.WriteFile(excludePath, []byte(sb.String()), 0644); wErr != nil {
		return
	}
}

func excludeContainsPattern(existing, pattern string) bool {
	trimmedAnchor := strings.TrimPrefix(pattern, "/")
	for _, raw := range strings.Split(existing, "\n") {
		line := strings.TrimSpace(raw)
		if line == pattern || (trimmedAnchor != "" && line == trimmedAnchor) {
			return true
		}
	}
	return false
}
