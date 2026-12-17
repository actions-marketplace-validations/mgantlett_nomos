// @intent task_lifecycle_cli_spec.md
package taskcmd

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task/claims"
)

// AutoAcquireDistributedClaim acquires a CAS-backed Git-ref claim when coordination.mode is distributed.
func AutoAcquireDistributedClaim(repoRoot string, rec *task.TaskRecord, offline bool) error {
	if rec == nil {
		return nil
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || !validateDistributedClaimPrereq(repoRoot, cfg) {
		return nil
	}
	_, cErr := claims.AcquireClaim(repoRoot, rec.Key, claims.ClaimOptions{
		Remote:     cfg.Coordination.EffectiveRemote(),
		ScopePaths: rec.ScopePaths,
		TTLSeconds: cfg.Coordination.EffectiveClaimTTLSeconds(),
		Offline:    offline,
	})
	return cErr
}

// AutoRenewDistributedClaim refreshes an active distributed claim heartbeat and merges touched paths.
func AutoRenewDistributedClaim(repoRoot, taskKey string, extraPaths []string) {
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(taskKey) == "" {
		return
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || !validateDistributedClaimPrereq(repoRoot, cfg) {
		return
	}
	existing, _, rErr := claims.ReadLocalClaim(repoRoot, taskKey)
	if rErr != nil || existing == nil {
		return
	}
	if _, renErr := claims.RenewClaim(repoRoot, taskKey, claims.ClaimOptions{
		Remote:     cfg.Coordination.EffectiveRemote(),
		ScopePaths: extraPaths,
		TTLSeconds: cfg.Coordination.EffectiveClaimTTLSeconds(),
	}); renErr != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Warning: distributed claim heartbeat renewal failed for %s: %v\n", taskKey, renErr)
	}
}

// AutoReleaseDistributedClaim releases a distributed task claim on abort or sync when enabled.
func AutoReleaseDistributedClaim(repoRoot, taskKey string, offline bool) error {
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(taskKey) == "" {
		return nil
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || !validateDistributedClaimPrereq(repoRoot, cfg) {
		return nil
	}
	return claims.ReleaseClaim(repoRoot, taskKey, cfg.Coordination.EffectiveRemote(), offline)
}

// AllocateNextKeyDistributed allocates the next canonical key honoring remote distributed claims and branches.
func AllocateNextKeyDistributed(store task.TaskStore, repoRoot, plane string, offline bool) (string, error) {
	baseKey, err := AllocateNextKey(store, plane)
	if err != nil {
		return "", err
	}
	cfg, cErr := config.LoadConfig(repoRoot)
	if cErr != nil || !validateDistributedClaimPrereq(repoRoot, cfg) {
		return baseKey, nil
	}
	localFloor := parseTrailingKeyInt(baseKey) - 1
	if localFloor < 0 {
		localFloor = 0
	}
	distKey, dErr := claims.AllocateDistributedNextKey(repoRoot, plane, localFloor, cfg.Coordination.EffectiveRemote(), offline)
	if dErr != nil {
		return baseKey, nil
	}
	return distKey, nil
}

// AutoAcquireChoreClaimWithRetry allocates a non-colliding key and acquires a distributed claim
// with up to 8 CAS/SQLite-collision retries before persisting the Living Ledger record.
func AutoAcquireChoreClaimWithRetry(store task.TaskStore, repoRoot string, rec task.TaskRecord, offline bool) (*task.TaskRecord, error) {
	var lastErr error
	for attempt := 0; attempt < 8; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt*15) * time.Millisecond)
		}
		key, err := AllocateNextKeyDistributed(store, repoRoot, rec.Plane, offline)
		if err != nil {
			return nil, err
		}
		rec.Key = key
		cErr := AutoAcquireDistributedClaim(repoRoot, &rec, offline)
		if cErr != nil {
			lastErr = cErr
			if isClaimCollisionErr(cErr) {
				continue
			}
			return nil, cErr
		}
		sErr := store.CreateTask(rec)
		if sErr == nil {
			return &rec, nil
		}
		if rErr := AutoReleaseDistributedClaim(repoRoot, rec.Key, offline); rErr != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Warning: distributed claim rollback failed for %s: %v\n", rec.Key, rErr)
		}
		lastErr = sErr
		if isTaskKeyCollisionErr(sErr) {
			continue
		}
		return nil, sErr
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, AutoAcquireDistributedClaim(repoRoot, &rec, offline)
}

func isTaskKeyCollisionErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "already exists") || strings.Contains(msg, "sqlite_busy") || strings.Contains(msg, "database is locked")
}

func isClaimCollisionErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "ERR_CLAIM_CONFLICT") || strings.Contains(msg, "ERR_CLAIM_ACTIVE")
}

func parseTrailingKeyInt(key string) int {
	parts := strings.Split(strings.TrimSpace(key), "-")
	if len(parts) < 2 {
		return 0
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0
	}
	return n
}
