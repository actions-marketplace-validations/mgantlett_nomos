// @intent intent.md task_lifecycle_cli_spec.md
package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/taskcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/prproof"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	worktreeVerifyReceiptSchema  = "nomos-worktree-verify-receipt-v1"
	worktreeVerifyReceiptTTL     = 5 * time.Minute
	envDisableVerifyReceiptCache = "NOMOS_NO_VERIFY_CACHE"
	minBaselineVerifyGates       = 42
)

type worktreeVerifyReceipt struct {
	SchemaVersion       string                 `json:"schema_version"`
	RepoRoot            string                 `json:"repo_root"`
	WorktreePath        string                 `json:"worktree_path"`
	TaskKey             string                 `json:"task_key,omitempty"`
	Phase               string                 `json:"phase,omitempty"`
	WorktreeTreeSHA     string                 `json:"worktree_tree_sha"`
	TrunkHeadSHA        string                 `json:"trunk_head_sha"`
	Strict              bool                   `json:"strict,omitempty"`
	VerifiedAtUnixMilli int64                  `json:"verified_at_unix_milli"`
	Report              *verify.PipelineReport `json:"report"`
}

type porcelainSummary struct {
	ok          bool
	clean       bool
	pureStaged  bool
	mixedStaged bool
}

func resolveTaskGateTargets(taskKey string) (string, string) {
	targetDir, err := os.Getwd()
	if err != nil {
		targetDir = "."
	}
	repoRoot, err := workspace.FindRepoRoot(targetDir)
	if err != nil {
		repoRoot = targetDir
	}
	if taskKey != "" {
		if mgr, mErr := workspace.NewManager(repoRoot); mErr == nil {
			if wt := mgr.WorktreePath(taskKey); vscope.DirExists(wt) {
				return repoRoot, wt
			}
		}
	}
	return repoRoot, targetDir
}

func verifyReceiptCachePath(repoRoot, worktreePath string) string {
	canonRepo, canonWT, ok := normalizeReceiptScopePaths(repoRoot, worktreePath)
	if !ok {
		return ""
	}
	sum := sha256.Sum256([]byte(canonRepo + "|" + canonWT))
	return filepath.Join(config.GetNomosHome(), constants.DirCache, constants.DirVerifyReceipts, hex.EncodeToString(sum[:])+".json")
}

func saveWorktreeVerifyReceipt(repoRoot, worktreePath, taskKey string, report *verify.PipelineReport) {
	saveWorktreeVerifyReceiptWithStrict(repoRoot, worktreePath, taskKey, false, report, time.Now())
}

func saveWorktreeVerifyReceiptAt(repoRoot, worktreePath, taskKey string, report *verify.PipelineReport, now time.Time) {
	saveWorktreeVerifyReceiptWithStrict(repoRoot, worktreePath, taskKey, false, report, now)
}

func syncVerifyCommandReceipt(repoRoot, targetDir, taskKey, commitRange string, baseline, strict bool, report *verify.PipelineReport) {
	if report == nil || !report.Passed {
		invalidateWorktreeVerifyReceipt(repoRoot, targetDir)
		return
	}
	if !baseline && strings.TrimSpace(commitRange) == "" {
		saveWorktreeVerifyReceiptWithStrict(repoRoot, targetDir, taskKey, strict, report, time.Now())
		hookcmd.MarkWorktreeVerificationPassed(targetDir)
	}
}

func saveWorktreeVerifyReceiptWithStrict(repoRoot, worktreePath, taskKey string, strict bool, report *verify.PipelineReport, now time.Time) {
	if os.Getenv(envDisableVerifyReceiptCache) == "1" || !isCacheablePipelineReport(report) {
		return
	}
	canonRepo, canonWT, ok := normalizeReceiptScopePaths(repoRoot, worktreePath)
	if !ok {
		return
	}
	treeSHA, trunkSHA := resolveStagedOrCleanWorktreeTreeSHA(canonWT), resolveTrunkHeadSHA(canonRepo)
	cachePath := verifyReceiptCachePath(canonRepo, canonWT)
	if treeSHA == "" || trunkSHA == "" || cachePath == "" {
		return
	}
	writeReceiptFile(cachePath, worktreeVerifyReceipt{
		SchemaVersion: worktreeVerifyReceiptSchema, RepoRoot: canonRepo, WorktreePath: canonWT,
		TaskKey: strings.ToUpper(strings.TrimSpace(taskKey)), WorktreeTreeSHA: treeSHA,
		TrunkHeadSHA: trunkSHA, Strict: strict, VerifiedAtUnixMilli: now.UnixMilli(), Report: report,
	})
}

func writeReceiptFile(cachePath string, rec worktreeVerifyReceipt) {
	if os.MkdirAll(filepath.Dir(cachePath), 0o755) != nil {
		return
	}
	if data, err := json.Marshal(rec); err == nil {
		if wErr := os.WriteFile(cachePath, data, 0o600); wErr != nil {
			return
		}
	}
}

func loadValidWorktreeVerifyReceipt(repoRoot, worktreePath, taskKey string, now time.Time) *verify.PipelineReport {
	return loadCachedVerifyReceipt(repoRoot, worktreePath, taskKey, true, false, now)
}

func loadValidWorkingTreeVerifyReceipt(repoRoot, worktreePath, taskKey string, strict bool, now time.Time) *verify.PipelineReport {
	return loadCachedVerifyReceipt(repoRoot, worktreePath, taskKey, false, strict, now)
}

func loadCachedVerifyReceipt(repoRoot, worktreePath, taskKey string, cleanOnly, strict bool, now time.Time) *verify.PipelineReport {
	if os.Getenv(envDisableVerifyReceiptCache) == "1" {
		return nil
	}
	canonRepo, canonWT, ok := normalizeReceiptScopePaths(repoRoot, worktreePath)
	if !ok {
		return nil
	}
	treeSHA, trunkSHA := resolveVerifiableWorktreeTreeSHA(canonWT, cleanOnly), resolveTrunkHeadSHA(canonRepo)
	if treeSHA == "" || trunkSHA == "" {
		return nil
	}
	rec := readStoredWorktreeVerifyReceipt(verifyReceiptCachePath(canonRepo, canonWT))
	if !matchesReceiptInvariants(rec, canonRepo, canonWT, taskKey, treeSHA, trunkSHA, now) || (strict && !rec.Strict) {
		return nil
	}
	return rec.Report
}

func resolveVerifiableWorktreeTreeSHA(worktreeDir string, cleanOnly bool) string {
	st := inspectWorktreePorcelain(worktreeDir)
	if !st.ok || (cleanOnly && !st.clean) || (!cleanOnly && st.mixedStaged) {
		return ""
	}
	return resolveTreeSHAForPorcelain(worktreeDir, st)
}

func tryRenderCachedVerifyReceipt(out io.Writer, ctx *vscope.VerifyContext, jsonOutput bool) bool {
	if ctx == nil || ctx.IsBaseline || ctx.AllFiles || strings.TrimSpace(ctx.CommitRange) != "" {
		return false
	}
	cached := loadValidWorkingTreeVerifyReceipt(ctx.RepoRoot, ctx.WorktreePath, ctx.TaskID, ctx.Strict, time.Now())
	if cached == nil {
		return false
	}
	if jsonOutput {
		return prproof.WriteJSONOrText(out, true, cached, nil) == nil
	}
	tui.RenderVerificationSummary(cached)
	fmt.Printf("  %s\n", tui.UiMutedStyle.Render("⚡ Reused verified working-tree receipt cache"))
	if cached.Passed {
		hookcmd.MarkWorktreeVerificationPassed(ctx.WorktreePath)
		if ctx.TaskID != "" {
			tui.RenderPhaseTransitionNextActions(out, types.PhaseReview, ctx.TaskID, ctx.WorktreePath, ctx.RepoRoot)
		}
	}
	return true
}

func invalidateWorktreeVerifyReceipt(repoRoot, worktreePath string) {
	if cachePath := verifyReceiptCachePath(repoRoot, worktreePath); cachePath != "" {
		if rmErr := os.Remove(cachePath); rmErr != nil && !os.IsNotExist(rmErr) {
			return
		}
	}
}

func preserveOrInvalidateVerifyReceiptAfterRewrite(repoRoot, worktreePath, preTreeSHA, preTrunkSHA string) bool {
	if os.Getenv(envDisableVerifyReceiptCache) == "1" || preTreeSHA == "" || preTrunkSHA == "" {
		invalidateWorktreeVerifyReceipt(repoRoot, worktreePath)
		return false
	}
	postTreeSHA := readGitObjectSHA(worktreePath, constants.ValHead+"^{tree}")
	postTrunkSHA := resolveTrunkHeadSHA(repoRoot)
	if postTreeSHA == "" || postTrunkSHA == "" || postTreeSHA != preTreeSHA || postTrunkSHA != preTrunkSHA {
		invalidateWorktreeVerifyReceipt(repoRoot, worktreePath)
		return false
	}
	return loadValidWorktreeVerifyReceipt(repoRoot, worktreePath, "", time.Now()) != nil
}

func readStoredWorktreeVerifyReceipt(cachePath string) *worktreeVerifyReceipt {
	data, err := os.ReadFile(cachePath)
	if cachePath == "" || err != nil {
		return nil
	}
	var rec worktreeVerifyReceipt
	if json.Unmarshal(data, &rec) != nil {
		return nil
	}
	return &rec
}

func matchesReceiptInvariants(rec *worktreeVerifyReceipt, canonRepo, canonWT, taskKey, treeSHA, trunkSHA string, now time.Time) bool {
	if rec == nil || rec.SchemaVersion != worktreeVerifyReceiptSchema || !isCacheablePipelineReport(rec.Report) {
		return false
	}
	if rec.RepoRoot != canonRepo || rec.WorktreePath != canonWT {
		return false
	}
	if rec.TaskKey != "" && taskKey != "" && !strings.EqualFold(rec.TaskKey, strings.TrimSpace(taskKey)) {
		return false
	}
	ageMs := now.UnixMilli() - rec.VerifiedAtUnixMilli
	return ageMs >= 0 && ageMs <= worktreeVerifyReceiptTTL.Milliseconds() && rec.WorktreeTreeSHA == treeSHA && rec.TrunkHeadSHA == trunkSHA
}

func isCacheablePipelineReport(report *verify.PipelineReport) bool {
	return report != nil && report.Passed && report.GatesPassed >= minBaselineVerifyGates && report.GatesPassed == report.GatesTotal
}

func normalizeReceiptScopePaths(repoRoot, worktreePath string) (string, string, bool) {
	canonRepo, canonWT := canonicalReceiptDir(repoRoot), canonicalWorktreeReceiptDir(worktreePath)
	if canonRepo == "" || canonWT == "" || canonRepo == canonWT {
		return "", "", false
	}
	return canonRepo, canonWT, true
}

func canonicalWorktreeReceiptDir(worktreePath string) string {
	if trimmed := strings.TrimSpace(worktreePath); trimmed != "" && vscope.DirExists(trimmed) {
		if root, err := workspace.FindWorkingTreeRoot(trimmed); err == nil && root != "" {
			return canonicalReceiptDir(root)
		}
	}
	return canonicalReceiptDir(worktreePath)
}

func canonicalReceiptDir(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		abs = trimmed
	}
	if resolved, sErr := filepath.EvalSymlinks(abs); sErr == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	if parent, pErr := filepath.EvalSymlinks(filepath.Dir(abs)); pErr == nil && parent != "" {
		return filepath.Clean(filepath.Join(parent, filepath.Base(abs)))
	}
	return filepath.Clean(abs)
}

func resolveStagedOrCleanWorktreeTreeSHA(worktreeDir string) string {
	return resolveTreeSHAForPorcelain(worktreeDir, inspectWorktreePorcelain(worktreeDir))
}

func resolveTreeSHAForPorcelain(worktreeDir string, st porcelainSummary) string {
	if !st.ok {
		return ""
	}
	if st.clean {
		return readGitObjectSHA(worktreeDir, constants.ValHead+"^{tree}")
	}
	if !st.pureStaged {
		return resolveUnstagedWorkingTreeSHA(worktreeDir)
	}
	out, err := workspace.SafeGitCommand(worktreeDir, "write-tree").Output()
	if err != nil {
		return ""
	}
	return normalizeGitOID(string(out))
}

func inspectWorktreePorcelain(worktreeDir string) porcelainSummary {
	out, err := workspace.SafeGitCommand(worktreeDir, "status", "--porcelain", "-z", "-uall").Output()
	if err != nil {
		return porcelainSummary{}
	}
	if len(out) == 0 {
		return porcelainSummary{ok: true, clean: true}
	}
	sawStaged, sawUnstaged, allPure := false, false, true
	tokens := strings.Split(string(out), "\x00")
	for i := 0; i < len(tokens); i++ {
		if tokens[i] == "" {
			continue
		}
		st, un, pure, extra := classifyPorcelainEntry(tokens[i])
		sawStaged, sawUnstaged, allPure = sawStaged || st, sawUnstaged || un, allPure && pure
		if extra {
			i++
		}
	}
	return porcelainSummary{ok: true, pureStaged: sawStaged && allPure, mixedStaged: sawStaged && sawUnstaged}
}

func classifyPorcelainEntry(tok string) (staged, unstaged, pureStaged, extraPath bool) {
	if len(tok) < 4 {
		return false, false, false, false
	}
	x, y := tok[0], tok[1]
	staged = x != ' ' && x != '?' && x != '!'
	unstaged = (y != ' ' && y != '!') || x == '?'
	pureStaged = strings.ContainsRune("MADRCT", rune(x)) && y == ' ' && tok[2] == ' '
	return staged, unstaged, pureStaged, x == 'R' || x == 'C'
}

func resolveUnstagedWorkingTreeSHA(worktreeDir string) string {
	tmpDir, err := os.MkdirTemp("", "nomos-wt-idx-*")
	if err != nil {
		return ""
	}
	defer func() {
		if rmErr := os.RemoveAll(tmpDir); rmErr != nil && !os.IsNotExist(rmErr) {
			return
		}
	}()
	idxEnv := "GIT_INDEX_FILE=" + filepath.Join(tmpDir, "index")
	readCmd := workspace.SafeGitCommand(worktreeDir, "read-tree", constants.ValHead)
	readCmd.Env = append(os.Environ(), idxEnv)
	if _, rErr := readCmd.CombinedOutput(); rErr != nil {
		// Repository without HEAD falls through to empty temporary index.
	}
	addCmd := workspace.SafeGitCommand(worktreeDir, "add", "-A")
	addCmd.Env = append(os.Environ(), idxEnv)
	if _, aErr := addCmd.CombinedOutput(); aErr != nil {
		return ""
	}
	writeCmd := workspace.SafeGitCommand(worktreeDir, "write-tree")
	writeCmd.Env = append(os.Environ(), idxEnv)
	treeOut, wErr := writeCmd.Output()
	if wErr != nil {
		return ""
	}
	return normalizeGitOID(string(treeOut))
}

func resolveTrunkHeadSHA(repoRoot string) string {
	if sha := readGitObjectSHA(repoRoot, "refs/heads/"+taskcmd.DetectDefaultBranch(repoRoot)); sha != "" {
		return sha
	}
	return taskcmd.ReadGitHeadSHA(repoRoot)
}

func readGitObjectSHA(dir, rev string) string {
	if dir == "" || rev == "" {
		return ""
	}
	out, err := workspace.SafeGitCommand(dir, constants.CmdRevParse, "--verify", rev).Output()
	if err != nil {
		return ""
	}
	return normalizeGitOID(string(out))
}

func normalizeGitOID(raw string) string {
	oid := strings.ToLower(strings.TrimSpace(raw))
	if len(oid) != 40 && len(oid) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(oid); err != nil {
		return ""
	}
	return oid
}
