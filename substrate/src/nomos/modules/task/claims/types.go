// Package claims implements zero-SaaS Git-ref distributed task claims and leases (refs/nomos/claims/*).
// @intent task_lifecycle_cli_spec.md
package claims

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	// GitClaimRefPrefix is the canonical non-branch Git ref namespace for distributed task claims.
	GitClaimRefPrefix = "refs/nomos/claims/"
	// GitHandoffRefPrefix is the canonical non-branch Git ref namespace for WIP handoff commits.
	GitHandoffRefPrefix = "refs/nomos/handoffs/"
	// ClaimSchemaVersion identifies the v1 ClaimEnvelope wire schema.
	ClaimSchemaVersion = "nomos.claim/v1"
	// ClaimStatusActive indicates a task claim is actively held by a seat.
	ClaimStatusActive = "ACTIVE"
	// ClaimStatusHandedOff indicates a task claim is parked with a HandoffCapsule for takeover.
	ClaimStatusHandedOff = "HANDED_OFF"
	// DefaultClaimTTLSeconds is the default 30-minute lease expiration window.
	DefaultClaimTTLSeconds = 1800
	// DefaultFetchTimeout bounds synchronous remote claim fetches on handshake and writes.
	DefaultFetchTimeout = 1500 * time.Millisecond
)

var (
	claimKeyRe     = regexp.MustCompile(`^(INT|SUB)-[0-9]+(-[a-z0-9-]+)?$`)
	keyNumSuffixRe = regexp.MustCompile(`^(INT|SUB)-([0-9]+)(?:-[a-z0-9-]+)?$`)
	zeroGitOID     = strings.Repeat("0", 40)
)

// HandoffCapsule captures deterministic cross-harness checkpoint state for lease takeover.
type HandoffCapsule struct {
	CheckpointSHA         string   `json:"checkpoint_sha"`
	LastVerifyDiagnostics []string `json:"last_verify_diagnostics,omitempty"`
	RemainingStepBudget   int      `json:"remaining_step_budget,omitempty"`
	FailedHypotheses      []string `json:"failed_hypotheses,omitempty"`
}

// ClaimEnvelope is the Law-5-scrubbed JSON payload stored at refs/nomos/claims/<KEY>.
type ClaimEnvelope struct {
	SchemaVersion  string          `json:"schema_version"`
	TaskKey        string          `json:"task_key"`
	Status         string          `json:"status"`
	SeatID         string          `json:"seat_id"`
	Harness        string          `json:"harness"`
	ScopePaths     []string        `json:"scope_paths,omitempty"`
	ScopeSymbols   []string        `json:"scope_symbols,omitempty"`
	BaseCommit     string          `json:"base_commit,omitempty"`
	HeartbeatAt    string          `json:"heartbeat_at"`
	TTLSeconds     int             `json:"ttl_seconds"`
	CapBACDigest   string          `json:"capbac_digest,omitempty"`
	HandoffRef     string          `json:"handoff_ref,omitempty"`
	Handoff        *HandoffCapsule `json:"handoff,omitempty"`
	ForcedBy       string          `json:"forced_by,omitempty"`
	PreviousHolder string          `json:"previous_holder,omitempty"`
	ForceReason    string          `json:"force_reason,omitempty"`
}

// ClaimOptions configures distributed claim acquisition and renewal.
type ClaimOptions struct {
	Remote       string
	SeatID       string
	Harness      string
	ScopePaths   []string
	ScopeSymbols []string
	TTLSeconds   int
	CapBACDigest string
	Offline      bool
	FetchTimeout time.Duration
	Now          time.Time
}

// ClaimRefName returns the canonical Git ref path for taskKey.
func ClaimRefName(taskKey string) string {
	return GitClaimRefPrefix + strings.ToUpper(strings.TrimSpace(taskKey))
}

// HandoffRefName returns the canonical non-branch Git handoff ref path for taskKey.
func HandoffRefName(taskKey string) string {
	return GitHandoffRefPrefix + strings.ToUpper(strings.TrimSpace(taskKey))
}

// ValidateClaimKey validates canonical INT-* or SUB-* task key syntax (Law 6).
func ValidateClaimKey(rawKey string) (string, error) {
	key := strings.ToUpper(strings.TrimSpace(rawKey))
	if !claimKeyRe.MatchString(key) {
		return "", types.NewNomosError(types.ErrCodeValidationFailed,
			"invalid task key %q for distributed claim: must match ^(INT|SUB)-[0-9]+(-[a-z0-9-]+)?$", rawKey)
	}
	return key, nil
}

// Validate checks structural invariants on ClaimEnvelope before persistence.
func (c *ClaimEnvelope) Validate() error {
	if c == nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "claim envelope cannot be nil")
	}
	if _, err := ValidateClaimKey(c.TaskKey); err != nil {
		return err
	}
	if c.Status != ClaimStatusActive && c.Status != ClaimStatusHandedOff {
		return types.NewNomosError(types.ErrCodeValidationFailed, "invalid claim status %q", c.Status)
	}
	if strings.TrimSpace(c.SeatID) == "" {
		return types.NewNomosError(types.ErrCodeValidationFailed, "claim seat_id cannot be empty")
	}
	if c.TTLSeconds < 60 {
		return types.NewNomosError(types.ErrCodeValidationFailed, "claim ttl_seconds must be >= 60, got %d", c.TTLSeconds)
	}
	if _, err := time.Parse(time.RFC3339, c.HeartbeatAt); err != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "invalid claim heartbeat_at %q: %v", c.HeartbeatAt, err)
	}
	return nil
}

// IsExpired reports whether the claim heartbeat plus TTL has elapsed relative to now.
func (c *ClaimEnvelope) IsExpired(now time.Time) bool {
	return c.RemainingTTL(now) <= 0
}

// RemainingTTL returns the remaining time before lease expiration relative to now.
func (c *ClaimEnvelope) RemainingTTL(now time.Time) time.Duration {
	if c == nil {
		return 0
	}
	hb, err := time.Parse(time.RFC3339, c.HeartbeatAt)
	if err != nil {
		return 0
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return hb.Add(time.Duration(c.TTLSeconds) * time.Second).Sub(now.UTC())
}

// ScrubScopePaths normalizes relative scope paths, converts repo-contained absolute paths,
// and drops any external absolute paths or parent escapes to satisfy Law 5.
func ScrubScopePaths(repoRoot string, paths []string) []string {
	cleanRoot := filepath.Clean(strings.TrimSpace(repoRoot))
	seen := make(map[string]bool)
	var out []string
	for _, raw := range paths {
		rel := sanitizeRelativeScopePath(cleanRoot, raw)
		if rel == "" || seen[rel] {
			continue
		}
		seen[rel] = true
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

func sanitizeRelativeScopePath(cleanRoot, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if filepath.IsAbs(trimmed) {
		if cleanRoot == "" || cleanRoot == "." {
			return ""
		}
		rel, err := filepath.Rel(cleanRoot, filepath.Clean(trimmed))
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return ""
		}
		trimmed = rel
	}
	slash := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(trimmed)), "./")
	if slash == "" || slash == "." || strings.HasPrefix(slash, "..") || filepath.IsAbs(slash) {
		return ""
	}
	return slash
}

// MergeStringSet returns a sorted, deduplicated union of base and extra non-empty strings.
func MergeStringSet(base, extra []string) []string {
	seen := make(map[string]bool)
	var merged []string
	for _, list := range [][]string{base, extra} {
		for _, item := range list {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" || seen[trimmed] {
				continue
			}
			seen[trimmed] = true
			merged = append(merged, trimmed)
		}
	}
	sort.Strings(merged)
	return merged
}

// ResolveSeatIdentity returns a non-empty, host-path-free seat identifier for claims.
func ResolveSeatIdentity(repoRoot, explicit string) string {
	if s := strings.TrimSpace(explicit); s != "" {
		return s
	}
	if env := strings.TrimSpace(os.Getenv("NOMOS_SEAT_ID")); env != "" {
		return env
	}
	for _, cfgKey := range []string{"user.email", "user.name"} {
		if repoRoot != "" {
			if out, err := workspace.SafeGitCommand(repoRoot, "config", "--get", cfgKey).Output(); err == nil {
				if val := strings.TrimSpace(string(out)); val != "" {
					return val
				}
			}
		}
	}
	if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
		return fmt.Sprintf("seat@%s", strings.TrimSpace(host))
	}
	return "local-seat"
}

// ResolveHarnessIdentity returns the Tier 1 agent wrapper name for claim attribution.
func ResolveHarnessIdentity(explicit string) string {
	if h := strings.TrimSpace(explicit); h != "" {
		return h
	}
	if env := strings.TrimSpace(os.Getenv("NOMOS_HARNESS")); env != "" {
		return env
	}
	return "cli"
}
