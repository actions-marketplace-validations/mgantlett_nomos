// Package workspace provides workspace isolation, git hook management, and hermetic subprocess execution.
package workspace

// PreCommitHookScript enforces trunk protection, worktree isolation, DoD verification, and optional .user hook chaining.
const PreCommitHookScript = `#!/usr/bin/env bash
export NOMOS_IPC_IN_GIT_HOOK=1
export NOMOS_IN_GIT_HOOK=1
{
    echo "🛡️ Nomos Verification Check (pre-commit)"

    REPO_ROOT=$(git rev-parse --show-toplevel 2>/dev/null)
    CURRENT_BRANCH=$(git rev-parse --abbrev-ref HEAD 2>/dev/null)

    # 0. Allow initial repository setup if repository has zero commits (unborn HEAD) or during nomos init
    if [[ "${NOMOS_INIT_IN_PROGRESS:-0}" == "1" ]] || ! git rev-parse --verify HEAD >/dev/null 2>&1; then
        exit 0
    fi

    IS_BRANCH_MODE=0
    if [ -n "$REPO_ROOT" ] && [ -f "$REPO_ROOT/nomos.yaml" ] && grep -qE '^[[:space:]]*isolation_mode:[[:space:]]*["'\'']?branch["'\'']?([[:space:]]*(#.*)?)?$' "$REPO_ROOT/nomos.yaml"; then
        IS_BRANCH_MODE=1
    fi
    IS_SHADOW_MODE=0
    if [[ "$IS_BRANCH_MODE" == "1" ]] && grep -qE '^[[:space:]]*shadow_mode:[[:space:]]*true([[:space:]]*(#.*)?)?$' "$REPO_ROOT/nomos.yaml"; then
        IS_SHADOW_MODE=1
    fi
    IS_DAY0_BOOTSTRAP=0

    # 1. Direct commits to protected trunk branches are forbidden by Law 3 (unless passive shadow_mode: true or one-time Day-0 governance bootstrap)
    if [[ "$CURRENT_BRANCH" == "intent" || "$CURRENT_BRANCH" == "substrate" || "$CURRENT_BRANCH" == "main" || "$CURRENT_BRANCH" == "master" || "$CURRENT_BRANCH" == "develop" ]]; then
        if [[ "$IS_SHADOW_MODE" == "1" ]]; then
            echo "👁️  Nomos Shadow Audit: observing direct commit on $CURRENT_BRANCH (non-blocking)"
        elif [[ "$IS_BRANCH_MODE" == "1" ]]; then
            if ! git cat-file -e HEAD:nomos.yaml 2>/dev/null; then
                BOOT_FILES=$(git diff --cached --name-only 2>/dev/null)
                HAS_NOMOS_YAML=0
                ALL_ALLOWED=1
                if [ -n "$BOOT_FILES" ]; then
                    while IFS= read -r bf; do
                        [ -z "$bf" ] && continue
                        if [ "$bf" = "nomos.yaml" ]; then
                            HAS_NOMOS_YAML=1
                        fi
                        case "$bf" in
                            nomos.yaml|nomos.baseline.json|.gitignore|AGENTS.md|CLAUDE.md|.claude/settings.json|.cursor/hooks.json|.opencode/plugins/nomos.ts|.codex/hooks.json|.windsurf/hooks.json|.github/hooks/nomos.json|.github/workflows/nomos-verify.yml|.gitlab-ci.yml|` + "." + `gemini/settings.json|` + "." + `agents/*)
                                ;;
                            *)
                                ALL_ALLOWED=0
                                ;;
                        esac
                    done <<< "$BOOT_FILES"
                    if [[ "$HAS_NOMOS_YAML" == "1" && "$ALL_ALLOWED" == "1" ]]; then
                        IS_DAY0_BOOTSTRAP=1
                    fi
                fi
            fi
            if [[ "$IS_DAY0_BOOTSTRAP" == "1" ]]; then
                echo "🛡️ Nomos Branch Guard: allowing one-time Day-0 governance bootstrap commit on $CURRENT_BRANCH"
            else
                echo -e "\n\e[31m🚨 Commit Blocked: Direct commits to $CURRENT_BRANCH are forbidden by Nomos Branch Guard (Law 3).\e[0m"
                echo -e "Switch to a feature branch before editing or committing:"
                echo -e "  • \e[33mgit switch -c feat/<slug>\e[0m (then commit normally with \e[33mgit commit\e[0m)\n"
                exit 1
            fi
        else
            echo -e "\n\e[31m🚨 Commit Blocked: Direct commits to $CURRENT_BRANCH are forbidden by Nomos Root Mutability Hook (Law 3).\e[0m"
            echo -e "All mutations execute inside isolated task worktrees (\e[33mworktrees/<repo>-<KEY>\e[0m) and merge via 2PC sync:"
            echo -e "  • Ask your coding agent: \e[36m\"Ship my current changes via a Nomos chore\"\e[0m"
            echo -e "  • Or manually: \e[33mgit stash && nomos task chore \"Quick fix\"\e[0m (apply in worktree, then \e[33mnomos task sync <KEY> -F .tmp/walkthrough.md\e[0m)\n"
            exit 1
        fi
    fi

    if [[ "$IS_BRANCH_MODE" != "1" ]]; then
        # 2. Direct commits in root repository workspace are forbidden in worktree mode; all mutations occur in worktrees
        if [[ ! "$REPO_ROOT" =~ /worktrees/ ]]; then
            echo -e "\n\e[31m🚨 Commit Blocked: Commits directly in root repository workspace ($REPO_ROOT) are forbidden by Law 3.\e[0m"
            echo -e "All code mutations and commits must execute inside transient task worktrees."
            echo -e "  • Ask your coding agent: \e[36m\"Ship my current changes via a Nomos chore\"\e[0m"
            echo -e "  • Or manually: \e[33mgit stash && nomos task chore \"Quick fix\"\e[0m\n"
            exit 1
        fi

        # 3. Enforce canonical CLI commit entry point in worktree mode (Law 1 & Law 6)
        if [[ "${NOMOS_COMMIT_IN_PROGRESS:-0}" != "1" ]]; then
            echo -e "\n\e[31m🚨 Commit Blocked: Direct 'git commit' is forbidden by Law 1 & Law 6.\e[0m"
            echo -e "Please commit via \e[33mnomos task commit <KEY> -m \"<summary>\"\e[0m or \e[33mnomos task sync <KEY> -F <walkthrough>\e[0m.\n"
            exit 1
        fi
    fi

    # 4. Check staged files to ensure no staged paths target root workspace files outside worktree
    STAGED_FILES=$(git diff --cached --name-only 2>/dev/null)
    for file in $STAGED_FILES; do
        if [[ "$file" =~ ^\.\./ || "$file" == /* ]]; then
            echo -e "\n\e[31m🚨 Commit Blocked: Staged file escapes worktree boundary ($file) (Law 3).\e[0m"
            exit 1
        fi
    done

    if [[ "$IS_DAY0_BOOTSTRAP" != "1" ]]; then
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
            "$NOMOS_BIN" verify || {
                echo -e "\n\e[31m❌ Commit Blocked by Nomos DoD constraints\e[0m"
                exit 1
            }
        else
            echo "⚠️ nomos binary not found in PATH or GOBIN. Skipping verification."
        fi
    fi

    USER_HOOK="${BASH_SOURCE[0]}.user"
    if [ -x "$USER_HOOK" ]; then
        "$USER_HOOK" "$@" || exit $?
    fi
}
`

// CommitMsgHookScript enforces Golden Commit formatting and chains any pre-existing commit-msg.user hook.
const CommitMsgHookScript = `#!/usr/bin/env bash
{
    echo "🛡️ Nomos Golden Commit Verification Check"

    # Allow initial repository setup if repository has zero commits (unborn HEAD) or during nomos init
    if [[ "${NOMOS_INIT_IN_PROGRESS:-0}" == "1" ]] || ! git rev-parse --verify HEAD >/dev/null 2>&1; then
        exit 0
    fi

    FIRST_LINE=$(head -n 1 "$1" | tr -d '\r')

    # Allow standard Git merge commits
    if printf '%s\n' "$FIRST_LINE" | grep -qE '^Merge (branch|pull request|remote-tracking branch) '; then
        exit 0
    fi

    REPO_ROOT=$(git rev-parse --show-toplevel 2>/dev/null)
    IS_BRANCH_MODE=0
    if [ -n "$REPO_ROOT" ] && [ -f "$REPO_ROOT/nomos.yaml" ] && grep -qE '^[[:space:]]*isolation_mode:[[:space:]]*["'\'']?branch["'\'']?([[:space:]]*(#.*)?)?$' "$REPO_ROOT/nomos.yaml"; then
        IS_BRANCH_MODE=1
    fi

    if [[ "$IS_BRANCH_MODE" == "1" ]]; then
        if ! printf '%s' "$FIRST_LINE" | grep -q '[^[:space:]]'; then
            echo -e "\n\e[31m❌ Commit Blocked: Commit message subject cannot be empty.\e[0m"
            exit 1
        fi
    else
        # 1. Enforce canonical [<INT|SUB-N>] + Conventional Commit subject (<= 110 chars ceiling, <= 80 target)
        if ! printf '%s\n' "$FIRST_LINE" | grep -qE '^\[(INT|SUB)-[1-9][0-9]*(-[a-z0-9-]+)?\][[:space:]]+(feat|fix|perf|docs|chore|refactor|test)(\([a-z0-9_,/-]+\))?:[[:space:]]+[^[:space:]]'; then
            echo -e "\n\e[31m❌ Commit Blocked: Subject must match '[<INT|SUB-N>] <feat|fix|perf|docs|chore|refactor|test>(<scope>): <summary>'.\e[0m"
            echo "Please use 'nomos task commit' or 'nomos task sync -F <walkthrough>' to generate compliant Golden Commits."
            exit 1
        fi
        if printf '%s\n' "$FIRST_LINE" | grep -qiE '\bself[- ]healing\b'; then
            echo -e "\n\e[31m❌ Commit Blocked: Avoid marketing euphemisms ('self-healing'); use concrete engineering terms (feat, perf, refactor, fix).\e[0m"
            exit 1
        fi
        if printf '%s\n' "$FIRST_LINE" | grep -qiE '(\[(task[[:space:]]+)?(int|sub|arc)-[0-9]+[a-z]?(-[a-z0-9-]+)?\]|\((int|sub|arc)-[0-9]+[a-z]?(-[a-z0-9-]+)?\))[[:space:]]*$'; then
            echo -e "\n\e[31m❌ Commit Blocked: Subject contains a duplicate trailing task key token.\e[0m"
            exit 1
        fi
        if [[ "${#FIRST_LINE}" -gt 110 ]]; then
            echo -e "\n\e[31m❌ Commit Blocked: Subject exceeds 110 characters (${#FIRST_LINE}); target <= 80 characters.\e[0m"
            exit 1
        fi
    fi

    # 2. Reject '---' patch-scissors lines, legacy Dual-Layer headers, raw diff dumps, and shims
    if grep -qE '^---[[:space:]]*$' "$1"; then
        echo -e "\n\e[31m❌ Commit Blocked: Standalone '---' truncates git interpret-trailers; use '___' as the Markdown divider.\e[0m"
        exit 1
    fi
    if grep -qiE '^\*\*(architectural rationale|blast radius & contracts|resolution mechanics):\*\*' "$1"; then
        echo -e "\n\e[31m❌ Commit Blocked: Legacy Dual-Layer bold headers ('**Blast Radius & Contracts:**', etc.) are prohibited.\e[0m"
        exit 1
    fi
    if grep -qE '^[-*][[:space:]]+[MADRCU][0-9]*[[:space:]]+[^[:space:]]|^[-*][[:space:]]+\.\.\.[[:space:]]+\(\+[0-9]+[[:space:]]+additional[[:space:]]+' "$1"; then
        echo -e "\n\e[31m❌ Commit Blocked: Raw git diff file-list dumps and truncation filler are prohibited (Law 4 SSoT).\e[0m"
        exit 1
    fi
    if grep -qiE 'satisfy (int|sub)-[0-9]+ deterministic execution requirements|scoped strictly to (int|sub)-[0-9]+ implementation files|implemented and verified via deterministic quality gates for (int|sub)-[0-9]+' "$1"; then
        echo -e "\n\e[31m❌ Commit Blocked: Canned boilerplate commit body shims are prohibited (Law 2).\e[0m"
        exit 1
    fi

    if [[ "$IS_BRANCH_MODE" != "1" ]]; then
        # 3. Require substantive rationale prose and a canonical 'Task: <KEY>' trailer matching the subject key
        SUBJECT_KEY="${FIRST_LINE#\[}"
        SUBJECT_KEY="${SUBJECT_KEY%%\]*}"
        if ! grep -qE "^Task:[[:space:]]+${SUBJECT_KEY}[[:space:]]*$" "$1"; then
            echo -e "\n\e[31m❌ Commit Blocked: Missing 'Task: ${SUBJECT_KEY}' Git trailer matching subject prefix.\e[0m"
            exit 1
        fi
        BODY_PROSE=$(tail -n +2 "$1" | grep -vE '^[[:space:]]*#' | grep -vE '^___+[[:space:]]*$' | grep -vE '^[A-Za-z][A-Za-z0-9-]*:[[:space:]]+' | tr -d '[:space:]')
        if [[ "${#BODY_PROSE}" -lt 10 ]]; then
            echo -e "\n\e[31m❌ Commit Blocked: Commit body requires substantive rationale prose above the 'Task:' trailer.\e[0m"
            exit 1
        fi
    fi

    USER_HOOK="${BASH_SOURCE[0]}.user"
    if [ -x "$USER_HOOK" ]; then
        "$USER_HOOK" "$@" || exit $?
    fi
}
`

// PrePushHookScript verifies trunk push provenance, auto-syncs release notes, and chains pre-push.user hooks.
const PrePushHookScript = `#!/usr/bin/env bash
{
    echo "🛡️ Nomos Pre-Push Verification Check"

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

    remote_name="${1:-}"
    if [[ -n "$NOMOS_BIN" && "${NOMOS_SKIP_NOTES_SYNC:-0}" != "1" ]]; then
        "$NOMOS_BIN" hook pre-push || exit 1
    fi
    saw_trunk_push=0
    saw_notes_ref=0
    STDIN_LINES=()

    while IFS= read -r _push_line; do
        STDIN_LINES+=("$_push_line")
    done

    for _push_line in "${STDIN_LINES[@]}"; do
        read -r local_ref local_oid remote_ref remote_oid <<< "$_push_line"
        if [[ "$local_ref" == "refs/notes/nomos/releases" || "$remote_ref" == "refs/notes/nomos/releases" ]]; then
            saw_notes_ref=1
        fi
        if [[ "$remote_ref" == "refs/heads/main" || "$remote_ref" == "refs/heads/master" ]]; then
            if [[ "$local_ref" != "refs/heads/main" && "$local_ref" != "refs/heads/master" && -n "$local_ref" && "$local_ref" != "(delete)" ]]; then
                echo -e "\n\e[31m🚨 Push Blocked: Cannot push non-trunk branch ($local_ref) directly to remote trunk ($remote_ref) (Law 3).\e[0m"
                echo -e "You must merge via 'nomos task sync' 2PC protocol first.\n"
                exit 1
            fi

            if [[ "$local_ref" != "(delete)" && -n "$NOMOS_BIN" ]]; then
                "$NOMOS_BIN" verify --range "${remote_oid}..${local_oid}" || {
                    echo -e "\n\e[31m❌ Push Blocked by Nomos DoD constraints on trunk\e[0m"
                    exit 1
                }
            fi
            if [[ "$local_ref" != "(delete)" ]]; then
                saw_trunk_push=1
            fi
        fi
    done

    if [[ "$saw_trunk_push" == "1" && "$saw_notes_ref" == "0" && "${NOMOS_SKIP_NOTES_SYNC:-0}" != "1" && -n "$remote_name" ]]; then
        if git show-ref --verify --quiet refs/notes/nomos/releases; then
            echo "📜 Syncing refs/notes/nomos/releases to ${remote_name}..."
            NOMOS_SKIP_NOTES_SYNC=1 git push --no-verify "$remote_name" refs/notes/nomos/releases:refs/notes/nomos/releases || {
                echo -e "\n\e[31m❌ Push Blocked: Failed syncing refs/notes/nomos/releases to ${remote_name} (Law 3 & Law 4)\e[0m"
                exit 1
            }
        fi
    fi

    USER_HOOK="${BASH_SOURCE[0]}.user"
    if [ -x "$USER_HOOK" ]; then
        if [ "${#STDIN_LINES[@]}" -gt 0 ]; then
            printf '%s\n' "${STDIN_LINES[@]}" | "$USER_HOOK" "$@" || exit $?
        else
            "$USER_HOOK" "$@" || exit $?
        fi
    fi

    exit 0
}
`
