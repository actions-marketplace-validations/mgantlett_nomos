// @intent task_lifecycle_cli_spec.md
package taskcmd

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
)

// ResolveCoupledTaskPair validates one bilaterally twinned INT-* and SUB-* pair from store.
// @intent task_lifecycle_cli_spec.md
func ResolveCoupledTaskPair(store task.TaskStore, rawA, rawB string) (*task.TaskRecord, *task.TaskRecord, error) {
	if store == nil {
		return nil, nil, types.NewNomosError(types.ErrCodeCore, "cannot resolve coupled task pair without initialized task store")
	}
	intKey, subKey, ok := classifyCoupledKeys(rawA, rawB)
	if !ok {
		return nil, nil, types.NewNomosError(
			types.ErrCodeValidationFailed,
			"coupled pair sync requires one INT-* key and one SUB-* key (got %s and %s)",
			strings.TrimSpace(rawA), strings.TrimSpace(rawB),
		).WithRemedy("invoke: nomos task sync --pair INT-<N> SUB-<N> -m \"<summary>\"")
	}
	intRec, err := store.GetTask(intKey)
	if err != nil {
		return nil, nil, types.NewNomosError(types.ErrCodeValidationFailed, "intent task %s not found: %v", intKey, err)
	}
	subRec, err := store.GetTask(subKey)
	if err != nil {
		return nil, nil, types.NewNomosError(types.ErrCodeValidationFailed, "substrate task %s not found: %v", subKey, err)
	}
	if !isBilateralTwinPair(intRec, subRec) {
		return nil, nil, types.NewNomosError(
			types.ErrCodeValidationFailed,
			"tasks %s (twin=%q) and %s (twin=%q) are not bilaterally twinned",
			intRec.Key, intRec.TwinKey, subRec.Key, subRec.TwinKey,
		).WithRemedy("couple twinned tasks created via 'nomos task pair' before running '--pair' sync")
	}
	return intRec, subRec, nil
}

func classifyCoupledKeys(rawA, rawB string) (string, string, bool) {
	a := strings.ToUpper(strings.TrimSpace(rawA))
	b := strings.ToUpper(strings.TrimSpace(rawB))
	if strings.HasPrefix(a, "INT-") && strings.HasPrefix(b, "SUB-") {
		return a, b, true
	}
	if strings.HasPrefix(b, "INT-") && strings.HasPrefix(a, "SUB-") {
		return b, a, true
	}
	return "", "", false
}

func isBilateralTwinPair(intRec, subRec *task.TaskRecord) bool {
	if intRec == nil || subRec == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(intRec.TwinKey), subRec.Key) &&
		strings.EqualFold(strings.TrimSpace(subRec.TwinKey), intRec.Key)
}

// BuildCoupledUnionScratchWorktree creates a detached union worktree combining trunk, intBranch, and subBranch.
// @intent task_lifecycle_cli_spec.md
func BuildCoupledUnionScratchWorktree(repoRoot, trunk, intBranch, subBranch, subKey string) (string, func(), error) {
	if strings.TrimSpace(trunk) == "" {
		trunk = DetectDefaultBranch(repoRoot)
	}
	scratchPath := filepath.Join(repoRoot, "worktrees", ".pair-union-"+subKey)
	CleanupUnionScratchWorktree(repoRoot, scratchPath)

	addCmd := workspace.SafeGitCommand(repoRoot, "worktree", "add", "--detach", scratchPath, trunk)
	if out, err := addCmd.CombinedOutput(); err != nil {
		CleanupUnionScratchWorktree(repoRoot, scratchPath)
		return "", func() {}, types.NewNomosError(types.ErrCodeBoundary,
			"failed creating coupled union scratch worktree at %s: %s", scratchPath, strings.TrimSpace(string(out)))
	}
	cleanup := func() { CleanupUnionScratchWorktree(repoRoot, scratchPath) }
	if err := applyBranchCommitsToScratch(scratchPath, trunk, intBranch); err != nil {
		cleanup()
		return "", func() {}, err
	}
	if err := applyBranchCommitsToScratch(scratchPath, trunk, subBranch); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return scratchPath, cleanup, nil
}

func applyBranchCommitsToScratch(scratchPath, trunk, branch string) error {
	revRange := trunk + ".." + branch
	countOut, err := workspace.SafeGitCommand(scratchPath, "rev-list", "--count", revRange).Output()
	if err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed resolving commits for %s: %v", branch, err)
	}
	if strings.TrimSpace(string(countOut)) == "0" {
		return nil
	}
	cpCmd := workspace.SafeGitCommand(scratchPath, "cherry-pick", revRange)
	cpCmd.Env = append(os.Environ(), "NOMOS_COMMIT_IN_PROGRESS=1")
	if out, cpErr := cpCmd.CombinedOutput(); cpErr != nil {
		if abErr := workspace.SafeGitCommand(scratchPath, "cherry-pick", "--abort").Run(); abErr != nil {
			// best-effort cherry-pick abort before scratch cleanup
		}
		return types.NewNomosError(types.ErrCodeBoundary,
			"coupled union scratch conflict applying %s: %s", branch, strings.TrimSpace(string(out)))
	}
	return nil
}

// CleanupUnionScratchWorktree force-removes a temporary union scratch worktree and prunes git worktree state.
// @intent task_lifecycle_cli_spec.md
func CleanupUnionScratchWorktree(repoRoot, scratchPath string) {
	if remErr := workspace.SafeGitCommand(repoRoot, "worktree", "remove", "--force", scratchPath).Run(); remErr != nil {
		// fall back to direct removal and prune below
	}
	if rmErr := os.RemoveAll(scratchPath); rmErr != nil {
		// best-effort scratch directory cleanup
	}
	if prErr := workspace.SafeGitCommand(repoRoot, "worktree", "prune").Run(); prErr != nil {
		// best-effort worktree metadata prune
	}
}
