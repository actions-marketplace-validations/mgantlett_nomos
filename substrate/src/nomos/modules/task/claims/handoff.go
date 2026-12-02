// @intent task_lifecycle_cli_spec.md
package claims

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// HandoffOptions configures worktree snapshot creation and HANDED_OFF capsule publication.
type HandoffOptions struct {
	Remote              string
	SeatID              string
	Harness             string
	Diagnostics         []string
	Hypotheses          []string
	RemainingStepBudget int
	TTLSeconds          int
	Offline             bool
	FetchTimeout        time.Duration
	Now                 time.Time
}

// TakeoverOptions configures deterministic lease takeover and worktree restoration.
type TakeoverOptions struct {
	Remote       string
	SeatID       string
	Harness      string
	Force        bool
	Reason       string
	TTLSeconds   int
	CapBACDigest string
	Offline      bool
	FetchTimeout time.Duration
	Now          time.Time
}

// TakeoverResult summarizes the claimed lease, prior HandoffCapsule, and restored commit SHA.
type TakeoverResult struct {
	Envelope          *ClaimEnvelope  `json:"envelope"`
	PreviousHandoff   *HandoffCapsule `json:"previous_handoff,omitempty"`
	RestoredCommitSHA string          `json:"restored_commit_sha,omitempty"`
	Forced            bool            `json:"forced"`
}

// HandoffClaim snapshots wtPath into refs/nomos/handoffs/<KEY> and marks refs/nomos/claims/<KEY> HANDED_OFF.
func HandoffClaim(repoRoot, wtPath, taskKey string, opts HandoffOptions) (*ClaimEnvelope, error) {
	key, err := ValidateClaimKey(taskKey)
	if err != nil {
		return nil, err
	}
	if !opts.Offline {
		if fErr := FetchClaims(repoRoot, opts.Remote, opts.FetchTimeout); fErr != nil {
			return nil, fErr
		}
	}
	now := resolveClaimNow(opts.Now)
	seat := ResolveSeatIdentity(repoRoot, opts.SeatID)
	existing, oldOID, err := ReadLocalClaim(repoRoot, key)
	if err != nil {
		return nil, err
	}
	if cErr := verifyClaimAvailable(key, existing, seat, now); cErr != nil {
		return nil, cErr
	}
	checkpointSHA, touched, sErr := snapshotWorktreeWIP(repoRoot, wtPath, key)
	if sErr != nil {
		return nil, sErr
	}
	handoffRef := HandoffRefName(key)
	if pErr := publishHandoffRef(repoRoot, handoffRef, checkpointSHA, opts.Remote, opts.Offline); pErr != nil {
		return nil, pErr
	}
	env := buildHandoffEnvelope(repoRoot, key, seat, existing, handoffEnvelopeInput{
		handoffRef: handoffRef, sha: checkpointSHA, touched: touched, opts: opts, now: now,
	})
	persistOpts := ClaimOptions{
		Remote: opts.Remote, SeatID: seat, Harness: opts.Harness,
		TTLSeconds: env.TTLSeconds, Offline: opts.Offline, FetchTimeout: opts.FetchTimeout, Now: now,
	}
	if pErr := persistClaimCAS(repoRoot, ClaimRefName(key), env, oldOID, persistOpts); pErr != nil {
		return nil, pErr
	}
	return env, nil
}

// TakeoverClaim authorizes lease transfer for a handed-off, expired, or force-overridden claim.
func TakeoverClaim(repoRoot, taskKey string, opts TakeoverOptions) (*TakeoverResult, error) {
	key, err := ValidateClaimKey(taskKey)
	if err != nil {
		return nil, err
	}
	if !opts.Offline {
		if fErr := FetchClaims(repoRoot, opts.Remote, opts.FetchTimeout); fErr != nil {
			return nil, fErr
		}
	}
	existing, oldOID, err := ReadLocalClaim(repoRoot, key)
	if err != nil {
		return nil, err
	}
	if existing == nil || oldOID == "" {
		return nil, types.NewNomosError(types.ErrCodeValidationFailed, "no distributed claim found for %s to take over", key).
			WithRemedy(fmt.Sprintf("start or claim %s directly: nomos task start %s --edit", key, key))
	}
	now := resolveClaimNow(opts.Now)
	seat := ResolveSeatIdentity(repoRoot, opts.SeatID)
	forced, aErr := authorizeTakeover(key, existing, seat, opts, now)
	if aErr != nil {
		return nil, aErr
	}
	restoredSHA, rErr := resolveTakeoverCheckpoint(repoRoot, key, existing, opts)
	if rErr != nil {
		return nil, rErr
	}
	env := buildTakeoverEnvelope(repoRoot, key, seat, existing, opts, forced, now)
	persistOpts := ClaimOptions{
		Remote: opts.Remote, SeatID: seat, Harness: opts.Harness,
		TTLSeconds: env.TTLSeconds, CapBACDigest: opts.CapBACDigest, Offline: opts.Offline,
		FetchTimeout: opts.FetchTimeout, Now: now,
	}
	if pErr := persistClaimCAS(repoRoot, ClaimRefName(key), env, oldOID, persistOpts); pErr != nil {
		return nil, pErr
	}
	return &TakeoverResult{
		Envelope: env, PreviousHandoff: existing.Handoff, RestoredCommitSHA: restoredSHA, Forced: forced,
	}, nil
}

func authorizeTakeover(key string, existing *ClaimEnvelope, seat string, opts TakeoverOptions, now time.Time) (bool, error) {
	if existing.Status == ClaimStatusHandedOff || existing.IsExpired(now) || existing.SeatID == seat {
		return false, nil
	}
	if !opts.Force {
		return false, claimConflictError(key, existing, now)
	}
	if strings.TrimSpace(opts.Reason) == "" {
		return false, types.NewNomosError(types.ErrCodeValidationFailed,
			"forced takeover of live claim %s requires --reason \"<why>\"", key).
			WithRemedy(fmt.Sprintf("re-run: nomos task takeover %s --force --reason \"sandbox stalled\"", key))
	}
	return true, nil
}

func snapshotWorktreeWIP(repoRoot, wtPath, key string) (string, []string, error) {
	target := strings.TrimSpace(wtPath)
	if target == "" {
		target = repoRoot
	}
	touched := collectDirtyWorktreePaths(repoRoot, target)
	headOut, hErr := workspace.SafeGitCommand(target, "rev-parse", "HEAD").Output()
	if hErr != nil {
		return "", nil, types.NewNomosError(types.ErrCodeSubstrate, "failed resolving HEAD in %s: %v", target, hErr)
	}
	headSHA := strings.TrimSpace(string(headOut))
	statusOut, sErr := workspace.SafeGitCommand(target, "status", "--porcelain").Output()
	if sErr != nil || strings.TrimSpace(string(statusOut)) == "" {
		return headSHA, touched, nil
	}
	if out, addErr := workspace.RunSafeGit(target, "add", "-A"); addErr != nil {
		return "", nil, types.NewNomosError(types.ErrCodeSubstrate, "failed staging WIP in %s: %s", target, strings.TrimSpace(string(out)))
	}
	if workspace.SafeGitCommand(target, "diff", "--cached", "--quiet").Run() == nil {
		return headSHA, touched, nil
	}
	treeOut, tErr := workspace.SafeGitCommand(target, "write-tree").Output()
	if tErr != nil {
		return "", nil, types.NewNomosError(types.ErrCodeSubstrate, "failed writing WIP tree: %v", tErr)
	}
	msg := fmt.Sprintf("[%s] chore(handoff): snapshot worktree state\n\nTask: %s\n", key, key)
	commitCmd := workspace.SafeGitCommand(target, "commit-tree", strings.TrimSpace(string(treeOut)), "-p", headSHA, "-m", msg)
	cOut, cErr := commitCmd.CombinedOutput()
	if cErr != nil {
		return "", nil, types.NewNomosError(types.ErrCodeSubstrate, "failed creating handoff commit: %s", strings.TrimSpace(string(cOut)))
	}
	newSHA := strings.TrimSpace(string(cOut))
	if uOut, uErr := workspace.RunSafeGit(target, "update-ref", "HEAD", newSHA); uErr != nil {
		return "", nil, types.NewNomosError(types.ErrCodeSubstrate, "failed advancing worktree HEAD: %s", strings.TrimSpace(string(uOut)))
	}
	return newSHA, touched, nil
}

func collectDirtyWorktreePaths(repoRoot, wtPath string) []string {
	out, err := workspace.SafeGitCommand(wtPath, "status", "--porcelain").Output()
	if err != nil {
		return nil
	}
	var paths []string
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		p := strings.TrimSpace(line[3:])
		if idx := strings.Index(p, " -> "); idx >= 0 {
			p = strings.TrimSpace(p[idx+4:])
		}
		if p != "" {
			paths = append(paths, p)
		}
	}
	return ScrubScopePaths(repoRoot, paths)
}

func publishHandoffRef(repoRoot, ref, sha, remote string, offline bool) error {
	if out, err := workspace.RunSafeGit(repoRoot, "update-ref", ref, sha); err != nil {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed updating local handoff ref %s: %s", ref, strings.TrimSpace(string(out)))
	}
	if offline {
		return nil
	}
	r := normalizeRemote(remote)
	if out, pErr := workspace.RunSafeGit(repoRoot, "push", "--force", r, fmt.Sprintf("%s:%s", sha, ref)); pErr != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed pushing handoff commit %s to %q: %s", ref, r, strings.TrimSpace(string(out)))
	}
	return nil
}

func resolveTakeoverCheckpoint(repoRoot, key string, existing *ClaimEnvelope, opts TakeoverOptions) (string, error) {
	if existing.Handoff == nil && strings.TrimSpace(existing.HandoffRef) == "" {
		return "", nil
	}
	ref := HandoffRefName(key)
	if !opts.Offline {
		timeout := opts.FetchTimeout
		if timeout <= 0 {
			timeout = DefaultFetchTimeout
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		r := normalizeRemote(opts.Remote)
		if out, err := workspace.RunSafeGitContext(ctx, repoRoot, "fetch", "--no-tags", r, "+"+ref+":"+ref); err != nil {
			return "", types.NewNomosError(types.ErrCodeBoundary, "failed fetching handoff commit %s from %q: %s", ref, r, strings.TrimSpace(string(out)))
		}
	}
	if out, err := workspace.SafeGitCommand(repoRoot, "rev-parse", "--verify", "--quiet", ref).Output(); err == nil {
		if sha := strings.TrimSpace(string(out)); sha != "" {
			return sha, nil
		}
	}
	if existing.Handoff != nil {
		return strings.TrimSpace(existing.Handoff.CheckpointSHA), nil
	}
	return "", nil
}

type handoffEnvelopeInput struct {
	handoffRef string
	sha        string
	touched    []string
	opts       HandoffOptions
	now        time.Time
}

func buildHandoffEnvelope(repoRoot, key, seat string, existing *ClaimEnvelope, in handoffEnvelopeInput) *ClaimEnvelope {
	env := buildClaimEnvelope(repoRoot, key, seat, existing, ClaimOptions{
		Harness: in.opts.Harness, ScopePaths: in.touched, TTLSeconds: in.opts.TTLSeconds,
	}, in.now)
	env.Status = ClaimStatusHandedOff
	env.HandoffRef = in.handoffRef
	env.Handoff = &HandoffCapsule{
		CheckpointSHA:         in.sha,
		LastVerifyDiagnostics: cleanSliceCopy(in.opts.Diagnostics),
		RemainingStepBudget:   in.opts.RemainingStepBudget,
		FailedHypotheses:      cleanSliceCopy(in.opts.Hypotheses),
	}
	return env
}

func buildTakeoverEnvelope(repoRoot, key, seat string, existing *ClaimEnvelope, opts TakeoverOptions, forced bool, now time.Time) *ClaimEnvelope {
	env := buildClaimEnvelope(repoRoot, key, seat, existing, ClaimOptions{
		Harness: opts.Harness, TTLSeconds: opts.TTLSeconds, CapBACDigest: opts.CapBACDigest,
	}, now)
	env.Status = ClaimStatusActive
	if forced {
		env.ForcedBy = seat
		env.PreviousHolder = existing.SeatID
		env.ForceReason = strings.TrimSpace(opts.Reason)
	}
	return env
}

func cleanSliceCopy(items []string) []string {
	var out []string
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
