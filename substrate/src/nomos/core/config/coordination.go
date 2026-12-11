// Package config declares horizontal distributed coordination configuration settings.
package config

import (
	"fmt"
	"strings"
)

const (
	// CoordinationModeLocal keeps task ledger and leases workstation-local (default).
	CoordinationModeLocal = "local"
	// CoordinationModeDistributed enables zero-SaaS Git-ref distributed claims (refs/nomos/claims/*).
	CoordinationModeDistributed = "distributed"

	// CollisionPolicyAdvisory emits non-blocking peer-claim advisories on overlapping edits (default).
	CollisionPolicyAdvisory = "advisory"
	// CollisionPolicyBlock rejects pre-tool edits targeting files claimed by an active peer seat.
	CollisionPolicyBlock = "block"

	// DefaultClaimTTLSeconds is the default distributed claim lease expiration window (30 minutes).
	DefaultClaimTTLSeconds = 1800
	// MinClaimTTLSeconds enforces the minimum permitted distributed claim lease TTL (60 seconds).
	MinClaimTTLSeconds = 60
	// DefaultCoordinationRemote is the default Git remote used for distributed claim CAS sync.
	DefaultCoordinationRemote = "origin"
)

// EffectiveMode returns the normalized coordination mode, defaulting to "local".
func (c *CoordinationConfig) EffectiveMode() string {
	if c == nil {
		return CoordinationModeLocal
	}
	norm := strings.ToLower(strings.TrimSpace(c.Mode))
	if norm == "" {
		return CoordinationModeLocal
	}
	return norm
}

// IsDistributed reports whether zero-SaaS Git-ref distributed claim coordination is enabled.
func (c *CoordinationConfig) IsDistributed() bool {
	return c.EffectiveMode() == CoordinationModeDistributed
}

// EffectiveRemote returns the configured Git remote name, defaulting to "origin".
func (c *CoordinationConfig) EffectiveRemote() string {
	if c == nil {
		return DefaultCoordinationRemote
	}
	trimmed := strings.TrimSpace(c.Remote)
	if trimmed == "" {
		return DefaultCoordinationRemote
	}
	return trimmed
}

// EffectiveClaimTTLSeconds returns the configured claim lease TTL in seconds, defaulting to 1800.
func (c *CoordinationConfig) EffectiveClaimTTLSeconds() int {
	if c == nil || c.ClaimTTLSeconds <= 0 {
		return DefaultClaimTTLSeconds
	}
	return c.ClaimTTLSeconds
}

// EffectiveCollisionPolicy returns the normalized peer-claim collision policy, defaulting to "advisory".
func (c *CoordinationConfig) EffectiveCollisionPolicy() string {
	if c == nil {
		return CollisionPolicyAdvisory
	}
	norm := strings.ToLower(strings.TrimSpace(c.CollisionPolicy))
	if norm == "" {
		return CollisionPolicyAdvisory
	}
	return norm
}

// IsValidCoordinationMode reports whether mode is empty or a canonical coordination mode.
func IsValidCoordinationMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", CoordinationModeLocal, CoordinationModeDistributed:
		return true
	default:
		return false
	}
}

// IsValidCollisionPolicy reports whether policy is empty or a canonical collision policy.
func IsValidCollisionPolicy(policy string) bool {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "", CollisionPolicyAdvisory, CollisionPolicyBlock:
		return true
	default:
		return false
	}
}

// ValidateCoordinationConfig validates coordination settings when present in nomos.yaml.
func ValidateCoordinationConfig(c *CoordinationConfig) error {
	if c == nil {
		return nil
	}
	if !IsValidCoordinationMode(c.Mode) {
		return fmt.Errorf("coordination.mode must be local or distributed, got %q", c.Mode)
	}
	if !IsValidCollisionPolicy(c.CollisionPolicy) {
		return fmt.Errorf("coordination.collision_policy must be advisory or block, got %q", c.CollisionPolicy)
	}
	if c.ClaimTTLSeconds != 0 && c.ClaimTTLSeconds < MinClaimTTLSeconds {
		return fmt.Errorf("coordination.claim_ttl_seconds must be >= %d when set, got %d", MinClaimTTLSeconds, c.ClaimTTLSeconds)
	}
	return nil
}
