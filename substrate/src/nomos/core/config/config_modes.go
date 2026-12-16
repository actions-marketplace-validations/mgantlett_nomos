// Package config defines switchable verification scope, TDD, and statement coverage enforcement modes for nomos.yaml.
package config

import (
	"fmt"
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// RatchetModeStandard enforces legacy file LOC and file-level dCDS ratchets for owned brownfield repositories (default).
	RatchetModeStandard = "standard"
	// RatchetModeUpstream enforces per-function bounds while preventing collateral extractions on external upstream PRs.
	RatchetModeUpstream = "upstream"

	// VerifyScopeDiff evaluates only modified or unattested files and packages inside task worktrees (default).
	VerifyScopeDiff = "diff"
	// VerifyScopeRepo scans 100% of repository files and packages even inside task worktrees.
	VerifyScopeRepo = "repo"

	// TDDModeOff disables paired-test enforcement (permitted only when strict_mode is false).
	TDDModeOff = "off"
	// TDDModeRatchet requires paired tests on net-new modules while permitting legacy baseline edits.
	TDDModeRatchet = "ratchet"
	// TDDModeDiff requires every modified or added source file in the diff to have a paired or modified test.
	TDDModeDiff = "diff"
	// TDDModeStrict requires 100% of source directories/modules in scope to possess unit tests.
	TDDModeStrict = "strict"

	// CoverageModeOff disables statement coverage enforcement (permitted only when strict_mode is false).
	CoverageModeOff = "off"
	// CoverageModeArtifact evaluates on-disk coverage reports (LCOV, Cobertura/JaCoCo, SimpleCov) without live probes.
	CoverageModeArtifact = "artifact"
	// CoverageModeLive executes zero-dependency live coverage probes (Go, Python trace, Node V8, Ruby Coverage) and parses artifacts.
	CoverageModeLive = "live"

	// CredentialReadModeHostDeny denies PreToolUse reads of host credential stores while taint-tracking workspace .env (default).
	CredentialReadModeHostDeny = "host_deny"
	// CredentialReadModeStrict denies PreToolUse reads of both host credential stores and non-template workspace .env files.
	CredentialReadModeStrict = "strict"
	// CredentialReadModeTaintOnly permits credential reads on PreToolUse and records TaintCredentialSource to block outbound egress.
	CredentialReadModeTaintOnly = "taint_only"

	// IsolationModeWorktree isolates mutations inside transient task worktrees and Golden Commits (default when omitted).
	IsolationModeWorktree = "worktree"
	// IsolationModeBranch enforces Branch Guard (read-only default_branch with normal feature-branch commits).
	IsolationModeBranch = "branch"
)

// IsPolyglotToolchainsEnabled reports whether polyglot toolchain auto-discovery is active (@intent: #QualityGatesConfig).
func (q *QualityGatesConfig) IsPolyglotToolchainsEnabled() bool {
	if q == nil || q.PolyglotToolchains == nil {
		return true
	}
	return *q.PolyglotToolchains
}

// IsForbidSuppressionsEnabled reports whether diff-ratcheted suppression and type-escape blocking is active (@intent: #QualityGatesConfig).
func (q *QualityGatesConfig) IsForbidSuppressionsEnabled() bool {
	if q == nil || q.ForbidSuppressions == nil {
		return true
	}
	return *q.ForbidSuppressions
}

// IsForbidAssertionWeakeningEnabled reports whether diff-ratcheted test assertion weakening detection is active (@intent: #QualityGatesConfig).
func (q *QualityGatesConfig) IsForbidAssertionWeakeningEnabled() bool {
	if q == nil || q.ForbidAssertionWeakening == nil {
		return true
	}
	return *q.ForbidAssertionWeakening
}

// EffectiveRatchetMode returns normalized ratchet_mode, defaulting to "standard" (@intent: #QualityGatesConfig).
func (q *QualityGatesConfig) EffectiveRatchetMode() string {
	if q == nil {
		return RatchetModeStandard
	}
	norm := strings.ToLower(strings.TrimSpace(q.RatchetMode))
	if norm == "" {
		return RatchetModeStandard
	}
	return norm
}

// IsValidRatchetMode reports whether mode is a valid QualityGatesConfig.RatchetMode setting (@intent: #QualityGatesConfig).
func IsValidRatchetMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", RatchetModeStandard, RatchetModeUpstream:
		return true
	default:
		return false
	}
}

// EffectiveVerifyScope returns the active worktree verification scope, defaulting to "diff" (@intent: #QualityGatesConfig).
func (q *QualityGatesConfig) EffectiveVerifyScope() string {
	if q == nil {
		return VerifyScopeDiff
	}
	norm := strings.ToLower(strings.TrimSpace(q.VerifyScope))
	if norm == "" {
		return VerifyScopeDiff
	}
	return norm
}

// VerifyScopeRank returns strictness rank (1=diff, 2=repo) and validity (@intent: #QualityGatesConfig).
func VerifyScopeRank(scope string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "":
		return -1, true
	case VerifyScopeDiff:
		return 1, true
	case VerifyScopeRepo:
		return 2, true
	default:
		return -1, false
	}
}

// EffectiveTDDMode returns the active TDD mode, defaulting to "strict" in strict_mode and "ratchet" in brownfield mode (@intent: #QualityGatesConfig).
func (q *QualityGatesConfig) EffectiveTDDMode() string {
	if q == nil {
		return TDDModeStrict
	}
	norm := strings.ToLower(strings.TrimSpace(q.TDDMode))
	if norm != "" {
		return norm
	}
	if q.StrictMode {
		return TDDModeStrict
	}
	return TDDModeRatchet
}

// TDDModeRank returns strictness rank (0=off, 1=ratchet, 2=diff, 3=strict) and validity (@intent: #QualityGatesConfig).
func TDDModeRank(mode string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "":
		return -1, true
	case TDDModeOff:
		return 0, true
	case TDDModeRatchet:
		return 1, true
	case TDDModeDiff:
		return 2, true
	case TDDModeStrict:
		return 3, true
	default:
		return -1, false
	}
}

// EffectiveCoverageMode returns the active statement coverage mode, defaulting to "live" (@intent: #QualityGatesConfig).
func (q *QualityGatesConfig) EffectiveCoverageMode() string {
	if q == nil {
		return CoverageModeLive
	}
	norm := strings.ToLower(strings.TrimSpace(q.CoverageMode))
	if norm == "" {
		return CoverageModeLive
	}
	return norm
}

// CoverageModeRank returns strictness rank (0=off, 1=artifact, 2=live) and validity (@intent: #QualityGatesConfig).
func CoverageModeRank(mode string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "":
		return -1, true
	case CoverageModeOff:
		return 0, true
	case CoverageModeArtifact:
		return 1, true
	case CoverageModeLive:
		return 2, true
	default:
		return -1, false
	}
}

// EffectiveCredentialReadMode returns normalized credential_read_mode, defaulting to "host_deny" (@intent: #BoundaryConfig).
func (b *BoundaryConfig) EffectiveCredentialReadMode() string {
	if b == nil {
		return CredentialReadModeHostDeny
	}
	norm := strings.ToLower(strings.TrimSpace(b.CredentialReadMode))
	if norm == "" {
		return CredentialReadModeHostDeny
	}
	return norm
}

// IsValidCredentialReadMode reports whether mode is a valid BoundaryConfig.CredentialReadMode setting (@intent: #BoundaryConfig).
func IsValidCredentialReadMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", CredentialReadModeHostDeny, CredentialReadModeStrict, CredentialReadModeTaintOnly:
		return true
	default:
		return false
	}
}

// EffectiveIsolationMode returns normalized isolation_mode, defaulting to "worktree" (@intent: #BoundaryConfig).
func (b *BoundaryConfig) EffectiveIsolationMode() string {
	if b == nil {
		return IsolationModeWorktree
	}
	norm := strings.ToLower(strings.TrimSpace(b.IsolationMode))
	if norm == "" {
		return IsolationModeWorktree
	}
	return norm
}

// IsValidIsolationMode reports whether mode is a valid BoundaryConfig.IsolationMode setting (@intent: #BoundaryConfig).
func IsValidIsolationMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", IsolationModeWorktree, IsolationModeBranch:
		return true
	default:
		return false
	}
}

// IsExplicitlyDisabled reports whether membrane UI checks were explicitly disabled in nomos.yaml.
func (m *MembraneConfig) IsExplicitlyDisabled() bool {
	return m != nil && m.HasEnabledOverride && !m.Enabled
}

// MarkEnabledExplicit sets Enabled together with its explicit-override marker for programmatic callers/tests.
func (m *MembraneConfig) MarkEnabledExplicit(enabled bool) {
	if m == nil {
		return
	}
	m.Enabled = enabled
	m.HasEnabledOverride = true
}

// IsExplicitlyDisabled reports whether infra port ingress checks were explicitly disabled in nomos.yaml.
func (i *InfraConfig) IsExplicitlyDisabled() bool {
	return i != nil && i.HasEnabledOverride && !i.Enabled
}

// MarkEnabledExplicit sets Enabled together with its explicit-override marker for programmatic callers/tests.
func (i *InfraConfig) MarkEnabledExplicit(enabled bool) {
	if i == nil {
		return
	}
	i.Enabled = enabled
	i.HasEnabledOverride = true
}

func applyContractEnableOverrides(data []byte, cfg *EcosystemConfig) {
	if cfg == nil || cfg.Governance.QualityGates.Contracts == nil {
		return
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return
	}
	gov, ok := raw["governance"].(map[string]any)
	if !ok {
		return
	}
	qg, ok := gov["quality_gates"].(map[string]any)
	if !ok {
		return
	}
	contractsMap, ok := qg["contracts"].(map[string]any)
	if !ok {
		return
	}
	if infraMap, ok := contractsMap["infra"].(map[string]any); ok {
		if _, exists := infraMap["enabled"]; exists {
			cfg.Governance.QualityGates.Contracts.Infra.HasEnabledOverride = true
		}
	}
	if memMap, ok := contractsMap["membrane"].(map[string]any); ok && cfg.Governance.QualityGates.Contracts.Membrane != nil {
		if _, exists := memMap["enabled"]; exists {
			cfg.Governance.QualityGates.Contracts.Membrane.HasEnabledOverride = true
		}
	}
}

// EffectiveIntentTwinMode returns normalized intent_twin_mode, defaulting to "off" (@intent: #QualityGatesConfig).
func (q *QualityGatesConfig) EffectiveIntentTwinMode() string {
	if q == nil {
		return IntentTwinModeOff
	}
	norm := strings.ToLower(strings.TrimSpace(q.IntentTwinMode))
	if norm == "" {
		return IntentTwinModeOff
	}
	return norm
}

// IntentTwinModeRank returns the strictness rank (0=off, 1=feat, 2=strict) and validity (@intent: #QualityGatesConfig).
func IntentTwinModeRank(mode string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", IntentTwinModeOff:
		return 0, true
	case IntentTwinModeFeat:
		return 1, true
	case IntentTwinModeStrict:
		return 2, true
	default:
		return -1, false
	}
}

// EffectiveControlPlaneLock returns normalized control_plane_lock, defaulting to deny in strict_mode and ask otherwise (@intent: #BoundaryConfig).
func (b *BoundaryConfig) EffectiveControlPlaneLock(strictMode bool) string {
	if b != nil {
		if norm := strings.ToLower(strings.TrimSpace(b.ControlPlaneLock)); norm != "" {
			return norm
		}
	}
	if strictMode {
		return ControlPlaneLockDeny
	}
	return ControlPlaneLockAsk
}

var (
	controlPlaneLockRanks = map[string]int{
		ControlPlaneLockOff:  0,
		ControlPlaneLockAsk:  1,
		ControlPlaneLockDeny: 2,
	}
	gitIngressModeRanks = map[string]int{
		GitIngressModeOff:        0,
		GitIngressModeWarn:       1,
		GitIngressModeQuarantine: 2,
	}
)

func lookupOptionalModeRank(mode string, table map[string]int) (int, bool) {
	norm := strings.ToLower(strings.TrimSpace(mode))
	if norm == "" {
		return -1, true
	}
	rank, ok := table[norm]
	if !ok {
		return -1, false
	}
	return rank, true
}

// ControlPlaneLockRank returns strictness rank (0=off, 1=ask, 2=deny) and validity (@intent: #BoundaryConfig).
func ControlPlaneLockRank(mode string) (int, bool) {
	return lookupOptionalModeRank(mode, controlPlaneLockRanks)
}

// EffectiveGitIngressMode returns normalized git_ingress_mode, defaulting to warn (@intent: #BoundaryConfig).
func (b *BoundaryConfig) EffectiveGitIngressMode() string {
	if b != nil {
		if norm := strings.ToLower(strings.TrimSpace(b.GitIngressMode)); norm != "" {
			return norm
		}
	}
	return GitIngressModeWarn
}

// GitIngressModeRank returns strictness rank (0=off, 1=warn, 2=quarantine) and validity (@intent: #BoundaryConfig).
func GitIngressModeRank(mode string) (int, bool) {
	return lookupOptionalModeRank(mode, gitIngressModeRanks)
}

// ValidatePinnedAgentConfigs validates workspace-relative paths and lowercase 64-hex SHA-256 digests (@intent: #BoundaryConfig).
func ValidatePinnedAgentConfigs(pins map[string]string) error {
	for rawPath, rawDigest := range pins {
		clean := path.Clean(strings.ReplaceAll(strings.TrimSpace(rawPath), "\\", "/"))
		if clean == "" || clean == "." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
			return fmt.Errorf("pinned_agent_configs key %q must be a clean workspace-relative path", rawPath)
		}
		if !isLowerHexSHA256(strings.TrimSpace(rawDigest)) {
			return fmt.Errorf("pinned_agent_configs[%q] must be a 64-character lowercase hex SHA-256 digest", rawPath)
		}
	}
	return nil
}

func isLowerHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
