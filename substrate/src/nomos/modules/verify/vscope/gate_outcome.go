// @intent software_physics_engine_spec.md #GateResult
package vscope

import (
	"fmt"
	"strings"
)

// GateIdentity declares static identity metadata for a verification gate (#GateResult).
type GateIdentity struct {
	Name    string
	ProbeID string
	Law     int
	Ring    string
}

// Result constructs a GateResult populated from GateIdentity with normalized message/remedy text (#GateResult).
// @intent software_physics_engine_spec.md #GateResult
func (s GateIdentity) Result(passed bool, msg, remedy string) *GateResult {
	res := &GateResult{
		GateName: s.Name,
		ProbeID:  s.ProbeID,
		Law:      s.Law,
		Ring:     s.Ring,
		Passed:   passed,
		Message:  strings.TrimSpace(msg),
	}
	if !passed {
		res.Remedy = strings.TrimSpace(remedy)
	}
	return res
}

// Pass constructs a passing GateResult populated from GateIdentity (#GateResult).
// @intent software_physics_engine_spec.md #GateResult
func (s GateIdentity) Pass(msg string) *GateResult {
	return s.Result(true, msg, "")
}

// Fail constructs a failing GateResult populated from GateIdentity (#GateResult).
// @intent software_physics_engine_spec.md #GateResult
func (s GateIdentity) Fail(msg, remedy string) *GateResult {
	return s.Result(false, msg, remedy)
}

// ResolveTargetRoot returns ctx.WorktreePath when active, falling back to ctx.RepoRoot (#GateResult).
// @intent software_physics_engine_spec.md #GateResult
func ResolveTargetRoot(ctx *VerifyContext) string {
	if ctx == nil {
		return ""
	}
	if ctx.WorktreePath != "" {
		return ctx.WorktreePath
	}
	return ctx.RepoRoot
}

// ResolveTargetRootOrDot returns ResolveTargetRoot(ctx) or "." when empty (#GateResult).
// @intent software_physics_engine_spec.md #GateResult
func ResolveTargetRootOrDot(ctx *VerifyContext) string {
	if root := ResolveTargetRoot(ctx); root != "" {
		return root
	}
	return "."
}

// NewGateOutcome constructs a passing GateResult when violations is empty, or a formatted bullet-list failing GateResult (#GateResult).
// @intent software_physics_engine_spec.md #GateResult
func NewGateOutcome(spec GateIdentity, violations []string, passMsg, failHeader, remedy string) *GateResult {
	if len(violations) == 0 {
		return spec.Pass(passMsg)
	}
	if failHeader == "" {
		return spec.Fail(strings.Join(violations, "; "), remedy)
	}
	return spec.Fail(fmt.Sprintf("detected %d %s:\n    - %s", len(violations), failHeader, strings.Join(violations, "\n    - ")), remedy)
}
