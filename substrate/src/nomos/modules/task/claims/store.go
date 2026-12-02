// @intent task_lifecycle_cli_spec.md
package claims

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// ReadLocalClaim reads the ClaimEnvelope and current ref OID stored under refs/nomos/claims/<KEY>.
func ReadLocalClaim(repoRoot, taskKey string) (*ClaimEnvelope, string, error) {
	key, err := ValidateClaimKey(taskKey)
	if err != nil {
		return nil, "", err
	}
	ref := ClaimRefName(key)
	out, err := workspace.SafeGitCommand(repoRoot, "rev-parse", "--verify", "--quiet", ref).Output()
	if err != nil {
		return nil, "", nil
	}
	oid := strings.TrimSpace(string(out))
	if oid == "" {
		return nil, "", nil
	}
	blob, cErr := workspace.SafeGitCommand(repoRoot, "cat-file", "-p", oid).Output()
	if cErr != nil {
		return nil, "", types.NewNomosError(types.ErrCodeSubstrate, "failed reading claim blob %s: %v", ref, cErr)
	}
	var env ClaimEnvelope
	if uErr := json.Unmarshal(blob, &env); uErr != nil {
		return nil, "", types.NewNomosError(types.ErrCodeValidationFailed, "invalid claim JSON in %s: %v", ref, uErr)
	}
	return &env, oid, nil
}

// ListLocalClaims parses and sorts all ClaimEnvelope records stored under refs/nomos/claims/*.
func ListLocalClaims(repoRoot string) ([]ClaimEnvelope, error) {
	out, err := workspace.SafeGitCommand(repoRoot, "for-each-ref", "--format=%(refname) %(objectname)", GitClaimRefPrefix).Output()
	if err != nil {
		return nil, nil
	}
	var claims []ClaimEnvelope
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) != 2 {
			continue
		}
		blob, bErr := workspace.SafeGitCommand(repoRoot, "cat-file", "-p", fields[1]).Output()
		if bErr != nil {
			continue
		}
		var env ClaimEnvelope
		if json.Unmarshal(blob, &env) == nil {
			claims = append(claims, env)
		}
	}
	sort.Slice(claims, func(i, j int) bool { return claims[i].TaskKey < claims[j].TaskKey })
	return claims, nil
}

// FetchClaims synchronizes refs/nomos/claims/* from remote within a bounded timeout.
func FetchClaims(repoRoot, remote string, timeout time.Duration) error {
	r := normalizeRemote(remote)
	if timeout <= 0 {
		timeout = DefaultFetchTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	spec := "+" + GitClaimRefPrefix + "*:" + GitClaimRefPrefix + "*"
	out, err := workspace.RunSafeGitContext(ctx, repoRoot, "fetch", "--prune", "--no-tags", r, spec)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return types.NewNomosError(types.ErrCodeBoundary, "timed out fetching %s from remote %q after %s", GitClaimRefPrefix, r, timeout).
				WithRemedy("verify remote connectivity or pass --offline")
		}
		return types.NewNomosError(types.ErrCodeBoundary, "failed fetching remote claims from %q: %s", r, strings.TrimSpace(string(out))).
			WithRemedy("verify remote configuration or pass --offline")
	}
	return nil
}

// AcquireClaim atomically claims taskKey under refs/nomos/claims/<KEY> using Git ref CAS.
func AcquireClaim(repoRoot, taskKey string, opts ClaimOptions) (*ClaimEnvelope, error) {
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
	env := buildClaimEnvelope(repoRoot, key, seat, existing, opts, now)
	if err := persistClaimCAS(repoRoot, ClaimRefName(key), env, oldOID, opts); err != nil {
		return nil, err
	}
	return env, nil
}

// RenewClaim refreshes the active claim heartbeat and merges newly touched scopes via Git ref CAS.
func RenewClaim(repoRoot, taskKey string, opts ClaimOptions) (*ClaimEnvelope, error) {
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
		return nil, types.NewNomosError(types.ErrCodeValidationFailed, "no distributed claim found for %s", key).
			WithRemedy(fmt.Sprintf("acquire a claim first: nomos task claim %s", key))
	}
	now := resolveClaimNow(opts.Now)
	seat := ResolveSeatIdentity(repoRoot, opts.SeatID)
	if existing.SeatID != seat && !existing.IsExpired(now) {
		return nil, claimConflictError(key, existing, now)
	}
	env := buildClaimEnvelope(repoRoot, key, seat, existing, opts, now)
	if err := persistClaimCAS(repoRoot, ClaimRefName(key), env, oldOID, opts); err != nil {
		return nil, err
	}
	return env, nil
}

// ReleaseClaim atomically removes refs/nomos/claims/<KEY> remotely (unless offline) and locally.
func ReleaseClaim(repoRoot, taskKey, remote string, offline bool) error {
	key, err := ValidateClaimKey(taskKey)
	if err != nil {
		return err
	}
	if !offline {
		if fErr := FetchClaims(repoRoot, remote, DefaultFetchTimeout); fErr != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Warning: remote claim fetch failed during release of %s: %v\n", key, fErr)
		}
	}
	_, oldOID, err := ReadLocalClaim(repoRoot, key)
	if err != nil {
		return err
	}
	if oldOID == "" {
		return nil
	}
	ref := ClaimRefName(key)
	if !offline {
		r := normalizeRemote(remote)
		leaseArg := fmt.Sprintf("--force-with-lease=%s:%s", ref, oldOID)
		out, pErr := workspace.RunSafeGit(repoRoot, "push", leaseArg, r, ":"+ref)
		if pErr != nil && !strings.Contains(strings.ToLower(string(out)), "remote ref does not exist") {
			return types.NewNomosError(types.ErrCodeBoundary, "CAS release failed for %s on %q: %s", key, r, strings.TrimSpace(string(out)))
		}
	}
	if out, dErr := workspace.RunSafeGit(repoRoot, "update-ref", "-d", ref, oldOID); dErr != nil {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed deleting local claim ref %s: %s", ref, strings.TrimSpace(string(out)))
	}
	return nil
}

// AllocateDistributedNextKey computes the next non-colliding INT-<N> or SUB-<N> key across
// local SQLite max, cached/fetched remote claim refs, and remote feature branches.
func AllocateDistributedNextKey(repoRoot, plane string, localMax int, remote string, offline bool) (string, error) {
	prefix, err := normalizeKeyPlanePrefix(plane)
	if err != nil {
		return "", err
	}
	if !offline {
		if fErr := FetchClaims(repoRoot, remote, DefaultFetchTimeout); fErr != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Warning: remote claim fetch failed during key allocation: %v\n", fErr)
		}
	}
	maxN := localMax
	for _, refPattern := range []string{GitClaimRefPrefix, "refs/heads/feature/", "refs/remotes/" + normalizeRemote(remote) + "/feature/"} {
		out, rErr := workspace.SafeGitCommand(repoRoot, "for-each-ref", "--format=%(refname:short)", refPattern).Output()
		if rErr != nil {
			continue
		}
		maxN = maxKeyNumberInLines(string(out), prefix, maxN)
	}
	return fmt.Sprintf("%s%d", prefix, maxN+1), nil
}

func verifyClaimAvailable(key string, existing *ClaimEnvelope, seat string, now time.Time) error {
	if existing == nil {
		return nil
	}
	if existing.Status == ClaimStatusActive && !existing.IsExpired(now) && existing.SeatID != seat {
		return claimConflictError(key, existing, now)
	}
	return nil
}

func claimConflictError(key string, existing *ClaimEnvelope, now time.Time) error {
	rem := existing.RemainingTTL(now).Round(time.Second)
	return types.NewNomosError(types.ErrCodeBoundary,
		"ERR_CLAIM_ACTIVE: task %s is actively claimed by seat %q (%s, remaining TTL %s)",
		key, existing.SeatID, existing.Harness, rem).
		WithRemedy(fmt.Sprintf("coordinate with %s, wait for TTL expiry, or run: nomos task takeover %s --force --reason \"<why>\"", existing.SeatID, key))
}

func buildClaimEnvelope(repoRoot, key, seat string, existing *ClaimEnvelope, opts ClaimOptions, now time.Time) *ClaimEnvelope {
	ttl := opts.TTLSeconds
	if ttl <= 0 && existing != nil && existing.TTLSeconds >= 60 {
		ttl = existing.TTLSeconds
	}
	if ttl < 60 {
		ttl = DefaultClaimTTLSeconds
	}
	var basePaths, baseSyms []string
	var baseCommit, capbacDigest string
	if existing != nil {
		basePaths, baseSyms = existing.ScopePaths, existing.ScopeSymbols
		baseCommit, capbacDigest = existing.BaseCommit, existing.CapBACDigest
	}
	if baseCommit == "" {
		if out, err := workspace.SafeGitCommand(repoRoot, "rev-parse", "--short=12", "HEAD").Output(); err == nil {
			baseCommit = strings.TrimSpace(string(out))
		}
	}
	if strings.TrimSpace(opts.CapBACDigest) != "" {
		capbacDigest = strings.TrimSpace(opts.CapBACDigest)
	}
	return &ClaimEnvelope{
		SchemaVersion: ClaimSchemaVersion,
		TaskKey:       key,
		Status:        ClaimStatusActive,
		SeatID:        seat,
		Harness:       ResolveHarnessIdentity(opts.Harness),
		ScopePaths:    MergeStringSet(basePaths, ScrubScopePaths(repoRoot, opts.ScopePaths)),
		ScopeSymbols:  MergeStringSet(baseSyms, opts.ScopeSymbols),
		BaseCommit:    baseCommit,
		HeartbeatAt:   now.UTC().Format(time.RFC3339),
		TTLSeconds:    ttl,
		CapBACDigest:  capbacDigest,
	}
}

func persistClaimCAS(repoRoot, ref string, env *ClaimEnvelope, oldOID string, opts ClaimOptions) error {
	if err := env.Validate(); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return types.NewNomosError(types.ErrCodeSubstrate, "failed marshaling claim envelope: %v", err)
	}
	payload = append(payload, '\n')
	newOID, err := writeGitBlob(repoRoot, payload)
	if err != nil {
		return err
	}
	expectedLocal := oldOID
	if expectedLocal == "" {
		expectedLocal = zeroGitOID
	}
	if out, uErr := workspace.RunSafeGit(repoRoot, "update-ref", ref, newOID, expectedLocal); uErr != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "ERR_CLAIM_CONFLICT: local CAS failed for %s: %s", ref, strings.TrimSpace(string(out)))
	}
	if opts.Offline {
		return nil
	}
	r := normalizeRemote(opts.Remote)
	leaseArg := fmt.Sprintf("--force-with-lease=%s:%s", ref, oldOID)
	if out, pErr := workspace.RunSafeGit(repoRoot, "push", leaseArg, r, fmt.Sprintf("%s:%s", newOID, ref)); pErr != nil {
		rollbackLocalClaimRef(repoRoot, ref, newOID, oldOID)
		return types.NewNomosError(types.ErrCodeBoundary,
			"ERR_CLAIM_CONFLICT: remote CAS rejected for %s on %q (%s)", ref, r, strings.TrimSpace(string(out))).
			WithRemedy(fmt.Sprintf("refresh peer claims via 'nomos task claim --list' or inspect %s", env.TaskKey))
	}
	return nil
}

func writeGitBlob(repoRoot string, data []byte) (string, error) {
	cmd := workspace.SafeGitCommand(repoRoot, "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader(string(data))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", types.NewNomosError(types.ErrCodeSubstrate, "failed writing claim git blob: %s", strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func rollbackLocalClaimRef(repoRoot, ref, newOID, oldOID string) {
	if oldOID == "" {
		if out, err := workspace.RunSafeGit(repoRoot, "update-ref", "-d", ref, newOID); err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Warning: local claim rollback delete failed for %s: %s (%v)\n", ref, strings.TrimSpace(string(out)), err)
		}
		return
	}
	if out, err := workspace.RunSafeGit(repoRoot, "update-ref", ref, oldOID, newOID); err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Warning: local claim rollback restore failed for %s: %s (%v)\n", ref, strings.TrimSpace(string(out)), err)
	}
}

func normalizeRemote(remote string) string {
	if trimmed := strings.TrimSpace(remote); trimmed != "" {
		return trimmed
	}
	return "origin"
}

func resolveClaimNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

func normalizeKeyPlanePrefix(plane string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(plane)) {
	case "intent", "int":
		return "INT-", nil
	case "substrate", "sub":
		return "SUB-", nil
	default:
		return "", types.NewNomosError(types.ErrCodeValidationFailed, "invalid plane %q for distributed key allocation", plane)
	}
}

func maxKeyNumberInLines(raw, prefix string, floor int) int {
	maxN := floor
	for _, line := range strings.Split(raw, "\n") {
		base := strings.TrimSpace(line)
		if idx := strings.LastIndex(base, "/"); idx >= 0 {
			base = base[idx+1:]
		}
		upper := strings.ToUpper(base)
		if !strings.HasPrefix(upper, prefix) {
			continue
		}
		if m := keyNumSuffixRe.FindStringSubmatch(upper); len(m) == 3 {
			if n, err := strconv.Atoi(m[2]); err == nil && n > maxN {
				maxN = n
			}
		}
	}
	return maxN
}
