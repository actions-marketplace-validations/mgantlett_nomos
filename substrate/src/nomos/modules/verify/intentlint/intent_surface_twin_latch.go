package intentlint

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// Commit subject and trailer validation patterns shared between CommitSchemaGate and Twin enforcement.
var (
	GoldenSubjectSchema        = regexp.MustCompile(`^\[((?:INT|SUB)-[1-9][0-9]*(?:-[a-z0-9-]+)?)\]\s+(feat|perf|fix|docs|chore|refactor|test)(\([a-z0-9_,/-]+\))?:\s+\S+`)
	CanonicalTaskTrailerValRe  = regexp.MustCompile(`^(INT|SUB)-[1-9][0-9]*(-[a-z0-9-]+)?$`)
	gitTrailerLineRegex        = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*):\s+(\S.*)$`)
	commonMarkDividerLineRegex = regexp.MustCompile(`^(?:___+|\*\s*\*\s*\*+)$`)
)

type twinRequiredLatch struct {
	TaskKey        string `json:"task_key"`
	SurfaceSummary string `json:"surface_summary"`
}

// TwinLatchFilePath resolves the hermetic .tmp latch path inside an active task worktree.
// @intent nomos_hermetic_worktree_spec.md #NormativeSurfaceDelta
func TwinLatchFilePath(worktreeDir, taskKey string) string {
	cleanDir := strings.TrimSpace(worktreeDir)
	cleanKey := strings.ToUpper(strings.TrimSpace(taskKey))
	if cleanDir == "" || cleanKey == "" {
		return ""
	}
	return filepath.Join(cleanDir, ".tmp", "twin_required_"+cleanKey+".json")
}

func recordTwinRequiredLatch(worktreeDir, taskKey, summary string) {
	path := TwinLatchFilePath(worktreeDir, taskKey)
	if path == "" || strings.TrimSpace(summary) == "" {
		return
	}
	if info, err := os.Stat(worktreeDir); err != nil || !info.IsDir() {
		return
	}
	if mkErr := os.MkdirAll(filepath.Dir(path), 0755); mkErr != nil {
		return
	}
	data, mErr := json.Marshal(twinRequiredLatch{
		TaskKey:        strings.ToUpper(strings.TrimSpace(taskKey)),
		SurfaceSummary: strings.TrimSpace(summary),
	})
	if mErr != nil {
		return
	}
	if wErr := os.WriteFile(path, data, 0644); wErr != nil {
		return
	}
}

func readTwinRequiredLatch(worktreeDir, taskKey string) string {
	path := TwinLatchFilePath(worktreeDir, taskKey)
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var payload twinRequiredLatch
	if uErr := json.Unmarshal(raw, &payload); uErr != nil {
		return ""
	}
	return strings.TrimSpace(payload.SurfaceSummary)
}

func clearTwinRequiredLatch(worktreeDir, taskKey string) {
	if path := TwinLatchFilePath(worktreeDir, taskKey); path != "" {
		if rErr := os.Remove(path); rErr != nil && !os.IsNotExist(rErr) {
			return
		}
	}
}

// PreviewWorktreeTwinSurfaceWarning returns a non-latching advisory when an untwinned SUB-* worktree expands normative surface (#NormativeSurfaceDelta).
// @intent nomos_hermetic_worktree_spec.md #NormativeSurfaceDelta
func PreviewWorktreeTwinSurfaceWarning(worktreeDir, taskKey string) string {
	cleanDir := strings.TrimSpace(worktreeDir)
	cleanKey, mode, ok := resolveUntwinnedSubPreflight(cleanDir, taskKey)
	if !ok {
		return ""
	}
	delta := InspectWorktreeNormativeSurface(cleanDir)
	if !delta.HasChanges() {
		return ""
	}
	return fmt.Sprintf(
		"⚠️  [Nomos Contract Radar] [%s] modifies normative contract surface (%s) without a bound Intent twin (intent_twin_mode=%s). Before running 'nomos verify' or 'nomos task commit' (which arm the anti-evasion latch), either keep internal helpers unexported or %s",
		cleanKey, delta.Summary(), mode, IntentTwinModeRemedy(cleanKey),
	)
}

// EvaluateWorktreeTwinPreflight inspects uncommitted SUB-* worktrees for untwinned normative surface changes (#NormativeSurfaceDelta).
// @intent nomos_hermetic_worktree_spec.md #NormativeSurfaceDelta
func EvaluateWorktreeTwinPreflight(worktreeDir, taskKey string) string {
	cleanDir := strings.TrimSpace(worktreeDir)
	cleanKey, mode, ok := resolveUntwinnedSubPreflight(cleanDir, taskKey)
	if !ok {
		return ""
	}
	delta := InspectWorktreeNormativeSurface(cleanDir)
	if delta.HasChanges() {
		summary := delta.Summary()
		recordTwinRequiredLatch(cleanDir, cleanKey, summary)
		return fmt.Sprintf(
			"uncommitted SUB worktree [%s] modifies normative contract surface (%s) without a bound 'Twin: INT-<N>' under governance.quality_gates.intent_twin_mode=%s (Law 4 & Law 7)",
			cleanKey, summary, mode,
		)
	}
	if latched := readTwinRequiredLatch(cleanDir, cleanKey); latched != "" {
		return fmt.Sprintf(
			"uncommitted SUB worktree [%s] previously triggered normative surface expansion (%s); hiding or unexporting symbols to evade 'Twin: INT-<N>' is prohibited (Law 1 & Law 4)",
			cleanKey, latched,
		)
	}
	if mode == config.IntentTwinModeStrict {
		return fmt.Sprintf("uncommitted SUB worktree [%s] requires a bound 'Twin: INT-<N>' under governance.quality_gates.intent_twin_mode=strict (Law 7)", cleanKey)
	}
	return ""
}

func resolveUntwinnedSubPreflight(cleanDir, taskKey string) (string, string, bool) {
	if cleanDir == "" {
		return "", "", false
	}
	cleanKey := ResolveSubTaskKeyForPreflight(cleanDir, taskKey)
	if !strings.HasPrefix(cleanKey, subTaskKeyPrefix) {
		return "", "", false
	}
	mode := loadEffectiveWorktreeTwinMode(cleanDir)
	rank, ok := config.IntentTwinModeRank(mode)
	if !ok || rank == 0 || hasBoundIntentTwinForSubTask(cleanDir, cleanKey) {
		return "", "", false
	}
	return cleanKey, mode, true
}

// ResolveSubTaskKeyForPreflight derives the active SUB-* task key from explicit input or feature/SUB-<N> branch naming.
// @intent nomos_hermetic_worktree_spec.md #NormativeSurfaceDelta
func ResolveSubTaskKeyForPreflight(worktreeDir, taskKey string) string {
	if clean := strings.ToUpper(strings.TrimSpace(taskKey)); clean != "" {
		return clean
	}
	out, err := workspace.SafeGitCommand(worktreeDir, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	branch := strings.TrimSpace(string(out))
	if idx := strings.LastIndex(branch, "/"); idx >= 0 {
		branch = branch[idx+1:]
	}
	upper := strings.ToUpper(branch)
	if CanonicalTaskTrailerValRe.MatchString(upper) {
		return upper
	}
	return ""
}

func loadEffectiveWorktreeTwinMode(worktreeDir string) string {
	root, err := workspace.FindRepoRoot(worktreeDir)
	if err != nil {
		root = ""
	}
	return ResolveIntentTwinMode(&vscope.VerifyContext{RepoRoot: root, WorktreePath: worktreeDir})
}

func hasBoundIntentTwinForSubTask(worktreeDir, taskKey string) bool {
	if rec := lookupLedgerTaskRecord(taskKey); rec != nil {
		if twin := strings.TrimSpace(rec.TwinKey); strings.HasPrefix(twin, "INT-") {
			return hasGitCommitForTaskKey(worktreeDir, twin) || hasLedgerTaskRecord(twin)
		}
	}
	out, err := workspace.SafeGitCommand(worktreeDir, "log", "-1", "--format=%B").Output()
	if err != nil {
		return false
	}
	subj, _, twins := extractSubCommitTwinContext(string(out))
	return subj == taskKey && len(twins) > 0
}

func loadActiveLedgerTaskKeySet() map[string]bool {
	keys := make(map[string]bool)
	dbPath := config.ResolveGlobalDBPath()
	if strings.TrimSpace(dbPath) == "" {
		return keys
	}
	if _, err := os.Stat(dbPath); err != nil {
		return keys
	}
	db, err := storage.OpenDB(dbPath)
	if err != nil {
		return keys
	}
	defer func() {
		if cErr := db.Close(); cErr != nil {
			return
		}
	}()
	for _, rec := range task.NewSQLiteTaskStore(db).ListTasks() {
		if rec.Status != task.StatusAborted {
			keys[strings.TrimSpace(rec.Key)] = true
		}
	}
	return keys
}

func lookupLedgerTaskRecord(taskKey string) *task.TaskRecord {
	dbPath := config.ResolveGlobalDBPath()
	if strings.TrimSpace(dbPath) == "" {
		return nil
	}
	if _, err := os.Stat(dbPath); err != nil {
		return nil
	}
	db, err := storage.OpenDB(dbPath)
	if err != nil {
		return nil
	}
	defer func() {
		if cErr := db.Close(); cErr != nil {
			// connection closed
		}
	}()
	rec, gErr := task.NewSQLiteTaskStore(db).GetTask(strings.TrimSpace(taskKey))
	if gErr != nil {
		return nil
	}
	return rec
}

// SplitBodyAndGitTrailers separates commit prose from the trailing RFC 822 Git trailer block.
// @intent nomos_hermetic_worktree_spec.md #CommitSchemaGate
func SplitBodyAndGitTrailers(lines []string) (string, map[string][]string, string) {
	end := len(lines) - 1
	for end >= 0 && strings.TrimSpace(lines[end]) == "" {
		end--
	}
	if end < 0 {
		return "", nil, "commit message body and Task: trailer are missing"
	}
	trailerStart := end
	for trailerStart >= 0 && strings.TrimSpace(lines[trailerStart]) != "" {
		trailerStart--
	}
	trailers := make(map[string][]string)
	for _, raw := range lines[trailerStart+1 : end+1] {
		m := gitTrailerLineRegex.FindStringSubmatch(strings.TrimSpace(raw))
		if m == nil {
			return "", nil, "commit message missing blank-line-separated RFC 822 Git trailer block ending with 'Task: <INT|SUB-N>'"
		}
		trailers[m[1]] = append(trailers[m[1]], strings.TrimSpace(m[2]))
	}
	if trailerStart <= 0 {
		return "", trailers, ""
	}
	var proseLines []string
	for _, raw := range lines[:trailerStart] {
		if !commonMarkDividerLineRegex.MatchString(strings.TrimSpace(raw)) {
			proseLines = append(proseLines, raw)
		}
	}
	return strings.TrimSpace(strings.Join(proseLines, "\n")), trailers, ""
}

// IsMergeCommit reports whether firstLine is a standard Git merge commit subject.
// @intent nomos_hermetic_worktree_spec.md #CommitSchemaGate
func IsMergeCommit(firstLine string) bool {
	return strings.HasPrefix(firstLine, "Merge pull request ") ||
		strings.HasPrefix(firstLine, "Merge branch ") ||
		strings.HasPrefix(firstLine, "Merge remote-tracking branch ")
}
