// @intent nomos_hermetic_worktree_spec.md
// Package workspace provides workspace isolation, git hook management, and hermetic subprocess execution.
package workspace

import (
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
)

const (
	gitDirName               = ".git"
	gitConfigFileName        = "config"
	gitWorktreeConfigName    = "config.worktree"
	gitHeadFileName          = "HEAD"
	gitDirPointerPrefix      = "gitdir:"
	gitMaxPointerFileBytes   = 4096
	gitMaxParentWalkDepth    = 16
	gitMaxConfigIncludeDepth = 4
	gitNullHooksPath         = "/dev/null"
	gitKeyCoreFSMonitor      = "core.fsmonitor"
	gitKeyCoreHooksPath      = "core.hooksPath"
	gitKeyDiffExternal       = "diff.external"
	gitKeySafeBareRepo       = "safe.bareRepository"
	gitValFalse              = "false"
	gitValExplicit           = "explicit"
	gitEnvPrefix             = "GIT_"
	gitEnvTerminalPrompt     = "GIT_TERMINAL_PROMPT=0"
	gitEnvConfigCount        = "GIT_CONFIG_COUNT"
	gitEnvConfigKeyPrefix    = "GIT_CONFIG_KEY_"
	gitEnvConfigValPrefix    = "GIT_CONFIG_VALUE_"
	gitFlagNoExtDiff         = "--no-ext-diff"
	gitFlagNoTextconv        = "--no-textconv"
	gitSubcmdCommit          = "commit"
	gitSubcmdPush            = "push"
	gitSubcmdFetch           = "fetch"
)

// gitConfigPin stores one GIT_CONFIG_KEY_n / GIT_CONFIG_VALUE_n override pair.
type gitConfigPin struct {
	key   string
	value string
}

// dotGitTopology captures validated repository root and config directories for a working directory.
type dotGitTopology struct {
	found          bool
	repoRoot       string
	commonGitDir   string
	worktreeGitDir string
}

// cachedFileStat tracks file identity metadata for zero-subprocess config cache invalidation.
type cachedFileStat struct {
	path    string
	modNano int64
	size    int64
}

// cachedDriverScan stores memoized repo-local driver pins and their source file stats.
type cachedDriverScan struct {
	files []cachedFileStat
	pins  []gitConfigPin
}

var (
	// gitAllowedDataEnvVars lists data-only ambient GIT_* variables preserved across all SafeGitCommand calls.
	gitAllowedDataEnvVars = map[string]bool{
		"GIT_AUTHOR_NAME":     true,
		"GIT_AUTHOR_EMAIL":    true,
		"GIT_AUTHOR_DATE":     true,
		"GIT_COMMITTER_NAME":  true,
		"GIT_COMMITTER_EMAIL": true,
		"GIT_COMMITTER_DATE":  true,
		"GIT_SSL_CAINFO":      true,
		"GIT_SSL_CAPATH":      true,
	}

	// gitAllowedNetworkEnvVars lists transport auth env vars preserved exclusively on fetch and push.
	gitAllowedNetworkEnvVars = map[string]bool{
		"GIT_SSH_COMMAND": true,
		"GIT_ASKPASS":     true,
	}

	// gitDiffLikeSubcommands lists subcommands that receive --no-ext-diff and --no-textconv flags.
	gitDiffLikeSubcommands = map[string]bool{
		"diff": true, "diff-tree": true, "log": true, "show": true,
	}

	// gitCoreExecKeys lists repo-local [core] execution keys neutralized via GIT_CONFIG_COUNT.
	gitCoreExecKeys = map[string]string{
		"sshcommand": "core.sshCommand",
		"gitproxy":   "core.gitProxy",
		"askpass":    "core.askPass",
		"pager":      "core.pager",
		"editor":     "core.editor",
	}

	gitDriverCacheMu sync.RWMutex
	gitDriverCache   = make(map[string]cachedDriverScan)
)

// sanitizeGitEnvForSubcmd scrubs ambient GIT_* variables using a default-deny allowlist.
func sanitizeGitEnvForSubcmd(subcmd string) []string {
	allowNet := subcmd == gitSubcmdFetch || subcmd == gitSubcmdPush
	var env []string
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "NOMOS_COMMIT_IN_PROGRESS=") {
			continue
		}
		if strings.HasPrefix(entry, gitEnvPrefix) {
			key, _, _ := strings.Cut(entry, "=")
			if !gitAllowedDataEnvVars[key] && !(allowNet && gitAllowedNetworkEnvVars[key]) {
				continue
			}
		}
		env = append(env, entry)
	}
	return append(env, gitEnvTerminalPrompt)
}

// prepareHardenedGitInvocation validates .git topology, scans repo-local drivers, and injects pins and flags.
func prepareHardenedGitInvocation(dir string, args []string) ([]string, []string, error) {
	subcmd, subIdx := extractGitSubcommand(args)
	topo, err := validateSafeDotGitTopology(dir, subcmd, args)
	if err != nil {
		return nil, nil, err
	}
	pins := buildBaseGitConfigPins(subcmd, args, topo.found)
	if topo.found {
		localPins, scanErr := scanRepoLocalDriverPins(topo)
		if scanErr != nil {
			return nil, nil, scanErr
		}
		pins = append(pins, localPins...)
	}
	env := appendGitConfigPins(sanitizeGitEnvForSubcmd(subcmd), pins)
	hardenedArgs := injectDiffHardeningFlags(args, subcmd, subIdx)
	return hardenedArgs, env, nil
}

// extractGitSubcommand locates the canonical git subcommand and its index in args.
func extractGitSubcommand(args []string) (string, int) {
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--version" || tok == "-v" {
			return "--version", i
		}
		if capbac.IsGitGlobalValueFlag(tok) || tok == "--super-prefix" {
			i++
			continue
		}
		if strings.HasPrefix(tok, "-") {
			continue
		}
		return tok, i
	}
	return "", -1
}

// buildBaseGitConfigPins returns universal and subcommand-scoped GIT_CONFIG_COUNT pins.
func buildBaseGitConfigPins(subcmd string, args []string, foundDotGit bool) []gitConfigPin {
	pins := []gitConfigPin{
		{key: gitKeyCoreFSMonitor, value: gitValFalse},
		{key: gitKeyDiffExternal, value: ""},
	}
	if subcmd != gitSubcmdCommit && subcmd != gitSubcmdPush {
		pins = append(pins, gitConfigPin{key: gitKeyCoreHooksPath, value: gitNullHooksPath})
	}
	if !foundDotGit && !isBareBootstrapSubcmd(subcmd, args) {
		pins = append(pins, gitConfigPin{key: gitKeySafeBareRepo, value: gitValExplicit})
	}
	return pins
}

// isBareBootstrapSubcmd reports whether git args explicitly initialize, clone, or target a bare repository.
func isBareBootstrapSubcmd(subcmd string, args []string) bool {
	if subcmd == "init" || subcmd == "clone" || subcmd == "--version" {
		return true
	}
	for _, a := range args {
		if a == "--bare" || a == "--git-dir" || strings.HasPrefix(a, "--git-dir=") {
			return true
		}
	}
	return false
}

// appendGitConfigPins encodes pins as GIT_CONFIG_COUNT / KEY_n / VALUE_n environment entries.
func appendGitConfigPins(env []string, pins []gitConfigPin) []string {
	if len(pins) == 0 {
		return env
	}
	env = append(env, gitEnvConfigCount+"="+strconv.Itoa(len(pins)))
	for i, pin := range pins {
		idx := strconv.Itoa(i)
		env = append(env, gitEnvConfigKeyPrefix+idx+"="+pin.key)
		env = append(env, gitEnvConfigValPrefix+idx+"="+pin.value)
	}
	return env
}

// injectDiffHardeningFlags adds --no-ext-diff and --no-textconv after diff-capable subcommands.
func injectDiffHardeningFlags(args []string, subcmd string, subIdx int) []string {
	if subIdx < 0 || !gitDiffLikeSubcommands[subcmd] {
		return args
	}
	hasNoExt, hasNoText := false, false
	for i := subIdx + 1; i < len(args) && args[i] != "--"; i++ {
		if args[i] == gitFlagNoExtDiff {
			hasNoExt = true
		}
		if args[i] == gitFlagNoTextconv {
			hasNoText = true
		}
	}
	var extra []string
	if !hasNoExt {
		extra = append(extra, gitFlagNoExtDiff)
	}
	if !hasNoText {
		extra = append(extra, gitFlagNoTextconv)
	}
	if len(extra) == 0 {
		return args
	}
	out := make([]string, 0, len(args)+len(extra))
	out = append(out, args[:subIdx+1]...)
	out = append(out, extra...)
	return append(out, args[subIdx+1:]...)
}
