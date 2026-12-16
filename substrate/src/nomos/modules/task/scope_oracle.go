// Package task implements held-out verification oracle guards and hard --scope write fences (Law 2, Law 3, Law 7).
// @intent task_lifecycle_cli_spec.md
package task

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	// WriteDecisionAllow permits a worktree mutation without prompting.
	WriteDecisionAllow = "allow"
	// WriteDecisionAsk pauses a PreToolUse mutation for operator approval.
	WriteDecisionAsk = "ask"
	// WriteDecisionDeny blocks a mutation in both PreToolUse and nomos verify.
	WriteDecisionDeny = "deny"

	// RoleImplementer locks pre-existing committed verification suites while editing production code.
	RoleImplementer = "implementer"
	// RoleTester restricts edits exclusively to verification suite files.
	RoleTester = "tester"
	// RoleDocs restricts edits exclusively to documentation and intent specification files.
	RoleDocs = "docs"
)

// TaskWriteVerdict captures the three-tier allow/ask/deny decision for a worktree path mutation.
// @intent task_lifecycle_cli_spec.md #TaskRecord
type TaskWriteVerdict struct {
	Decision string
	Reason   string
}

// ValidateTaskRole normalizes and validates an optional task write role (implementer, tester, or docs).
// @intent task_lifecycle_cli_spec.md #TaskRecord
func ValidateTaskRole(raw string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch norm {
	case "", RoleImplementer, RoleTester, RoleDocs:
		return norm, nil
	default:
		return "", types.NewNomosError(types.ErrCodeValidationFailed,
			"invalid task role %q: must be implementer, tester, or docs", raw)
	}
}

// EvaluateTaskWritePolicy enforces three-tier Always/Ask-first/Never write boundaries
// across immutable_test_paths, exclude_scope_paths, task roles, --lock-tests, scope_paths, and ask_first_paths.
// @intent task_lifecycle_cli_spec.md #TaskRecord
func EvaluateTaskWritePolicy(wtRoot, taskKey, relPath string, rec *TaskRecord, immutableTestPaths, askFirstPaths []string) TaskWriteVerdict {
	cleanRel := normalizeScopeRelPath(relPath)
	if cleanRel == "" || strings.HasPrefix(cleanRel, ".tmp/") {
		return TaskWriteVerdict{Decision: WriteDecisionAllow}
	}
	upperKey := strings.ToUpper(strings.TrimSpace(taskKey))
	if deny := evaluateHardWriteDeny(wtRoot, upperKey, cleanRel, rec, immutableTestPaths); deny != "" {
		return TaskWriteVerdict{Decision: WriteDecisionDeny, Reason: deny}
	}
	if matchesAnyScopeGlob(cleanRel, askFirstPaths) {
		return TaskWriteVerdict{
			Decision: WriteDecisionAsk,
			Reason:   fmt.Sprintf("Operator Approval Required (Law 7): '%s' matches governance.quality_gates.ask_first_paths", cleanRel),
		}
	}
	return TaskWriteVerdict{Decision: WriteDecisionAllow}
}

func evaluateHardWriteDeny(wtRoot, upperKey, cleanRel string, rec *TaskRecord, immutableTestPaths []string) string {
	if strings.HasPrefix(upperKey, "SUB-") && matchesAnyScopeGlob(cleanRel, immutableTestPaths) {
		return fmt.Sprintf("Immutable Verification Oracle Violation (Law 2 & Law 7): '%s' matches governance.quality_gates.immutable_test_paths", cleanRel)
	}
	if deny := evaluateSubControlPlaneWriteDeny(wtRoot, upperKey, cleanRel, rec); deny != "" {
		return deny
	}
	if rec == nil {
		return ""
	}
	if len(rec.ExcludeScopePaths) > 0 && matchesAnyScopeGlob(cleanRel, rec.ExcludeScopePaths) {
		return fmt.Sprintf("Out-of-Scope Denylist Violation (Law 3 & Law 7): task %s forbids edits matching exclude_scope_paths [%s]; '%s' is denied", upperKey, strings.Join(rec.ExcludeScopePaths, ", "), cleanRel)
	}
	if roleDeny := evaluateRoleWriteBoundary(wtRoot, upperKey, cleanRel, rec.Role); roleDeny != "" {
		return roleDeny
	}
	if rec.LockTests && IsTestSuiteRelPath(cleanRel) && IsCommittedInGitHead(wtRoot, cleanRel) {
		return fmt.Sprintf("Held-Out Verification Oracle Violation (Law 2 & Law 7): task %s has --lock-tests active; pre-existing committed verification suite '%s' is read-only", upperKey, cleanRel)
	}
	if len(rec.ScopePaths) > 0 && !MatchesAnyScopeOrPairedTest(cleanRel, rec.ScopePaths) {
		return fmt.Sprintf("Hard Scope Fence Violation (Law 3 & Law 7): task %s restricts edits to scope_paths [%s]; '%s' is outside declared scope", upperKey, strings.Join(rec.ScopePaths, ", "), cleanRel)
	}
	return ""
}

func evaluateRoleWriteBoundary(wtRoot, upperKey, cleanRel, rawRole string) string {
	switch strings.ToLower(strings.TrimSpace(rawRole)) {
	case RoleTester:
		if !IsTestSuiteRelPath(cleanRel) {
			return fmt.Sprintf("Tester Role Write Boundary Violation (Law 2 & Law 7): task %s has role 'tester'; non-verification path '%s' is read-only", upperKey, cleanRel)
		}
	case RoleImplementer:
		if IsTestSuiteRelPath(cleanRel) && IsCommittedInGitHead(wtRoot, cleanRel) {
			return fmt.Sprintf("Implementer Role Write Boundary Violation (Law 2 & Law 7): task %s has role 'implementer'; pre-existing committed verification suite '%s' is read-only", upperKey, cleanRel)
		}
	case RoleDocs:
		if !isDocsRelPath(cleanRel) {
			return fmt.Sprintf("Docs Role Write Boundary Violation (Law 7): task %s has role 'docs'; non-documentation path '%s' is read-only", upperKey, cleanRel)
		}
	}
	return ""
}

func isDocsRelPath(relPath string) bool {
	lower := strings.ToLower(normalizeScopeRelPath(relPath))
	if lower == "" {
		return false
	}
	if strings.HasPrefix(lower, "docs/") || strings.HasPrefix(lower, "intent/") {
		return true
	}
	ext := path.Ext(lower)
	return ext == ".md" || ext == ".mdx" || ext == ".rst" || ext == ".txt"
}

func evaluateSubControlPlaneWriteDeny(wtRoot, upperKey, cleanRel string, rec *TaskRecord) string {
	if !strings.HasPrefix(upperKey, "SUB-") || !agentingress.IsAgentControlPlaneRelPath(cleanRel) || isControlPlaneLockOff(wtRoot) {
		return ""
	}
	if rec != nil && strings.EqualFold(strings.TrimSpace(rec.Role), RoleDocs) {
		return fmt.Sprintf("Control-Plane Self-Escalation Lock (ASC-LOCK-01, Law 7): SUB-* docs-role task %s cannot modify agent instruction or control-plane path '%s'", upperKey, cleanRel)
	}
	if rec != nil && hasExplicitNarrowControlPlaneScope(cleanRel, rec.ScopePaths) {
		return ""
	}
	return fmt.Sprintf("Control-Plane Self-Escalation Lock (ASC-LOCK-01, Law 7): SUB-* task %s cannot modify agent control-plane path '%s'; use an INT-* task or declare an explicit narrow control-plane scope path", upperKey, cleanRel)
}

func isControlPlaneLockOff(wtRoot string) bool {
	if strings.TrimSpace(wtRoot) == "" {
		return false
	}
	cfg, err := config.LoadConfig(wtRoot)
	if err != nil || cfg == nil {
		return false
	}
	return cfg.Governance.Boundary.EffectiveControlPlaneLock(cfg.Governance.QualityGates.StrictMode) == config.ControlPlaneLockOff
}

var narrowControlPlaneDirPrefixes = map[string]bool{
	".claude": true, ".cursor": true, ".vscode": true, ".codex": true,
	".windsurf": true, ".opencode": true, ".devcontainer": true,
	".github/workflows": true, ".github/hooks": true,
	path.Join(".gemini", "hooks"): true, path.Join(".agents", "skills"): true,
}

func hasExplicitNarrowControlPlaneScope(cleanRel string, scopePaths []string) bool {
	for _, raw := range scopePaths {
		norm := normalizeScopeRelPath(raw)
		if norm == "" || norm == "*" || norm == "**" || !matchesAnyScopeGlob(cleanRel, []string{norm}) {
			continue
		}
		trimmed := strings.TrimSuffix(strings.TrimSuffix(norm, "/**"), "/*")
		lowerTrimmed := strings.ToLower(trimmed)
		if agentingress.IsAgentControlPlaneRelPath(lowerTrimmed) || narrowControlPlaneDirPrefixes[lowerTrimmed] {
			return true
		}
	}
	return false
}

// EvaluateTaskWriteBoundaries enforces hard Never write boundaries (immutable_test_paths,
// exclude_scope_paths, task roles, --lock-tests, and scope_paths) for nomos verify.
// @intent task_lifecycle_cli_spec.md #TaskRecord
func EvaluateTaskWriteBoundaries(wtRoot, taskKey, relPath string, rec *TaskRecord, immutableTestPaths []string) string {
	verdict := EvaluateTaskWritePolicy(wtRoot, taskKey, relPath, rec, immutableTestPaths, nil)
	if verdict.Decision == WriteDecisionDeny {
		return verdict.Reason
	}
	return ""
}

var testSuiteSuffixes = []string{
	"_test.go", "_test.py", "_spec.rb", "_test.rs",
	"test.java", "test.kt", "tests.cs", "_test.cpp",
	"test.php", "_test.php",
}

// IsTestSuiteRelPath reports whether relPath is a recognized polyglot unit or integration verification file.
// @intent task_lifecycle_cli_spec.md #TaskRecord
func IsTestSuiteRelPath(relPath string) bool {
	lower := strings.ToLower(normalizeScopeRelPath(relPath))
	if lower == "" {
		return false
	}
	if strings.HasPrefix(lower, "tests/") || strings.Contains(lower, "/tests/") || strings.Contains(lower, "/__tests__/") {
		return true
	}
	base := path.Base(lower)
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") || strings.HasPrefix(base, "test_") {
		return true
	}
	for _, suf := range testSuiteSuffixes {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	return false
}

// IsCommittedInGitHead reports whether relPath already exists in git HEAD of wtRoot.
// @intent task_lifecycle_cli_spec.md #TaskRecord
func IsCommittedInGitHead(wtRoot, relPath string) bool {
	cleanRoot := strings.TrimSpace(wtRoot)
	cleanRel := normalizeScopeRelPath(relPath)
	if cleanRoot == "" || cleanRel == "" {
		return false
	}
	return workspace.SafeGitCommand(cleanRoot, "cat-file", "-e", "HEAD:"+cleanRel).Run() == nil
}

// MatchesAnyScopeOrPairedTest reports whether relPath matches scopePaths directly or is a paired
// unit verification file for a target matched by scopePaths.
// @intent task_lifecycle_cli_spec.md #TaskRecord
func MatchesAnyScopeOrPairedTest(relPath string, scopePaths []string) bool {
	cleanRel := normalizeScopeRelPath(relPath)
	if matchesAnyScopeGlob(cleanRel, scopePaths) {
		return true
	}
	if !IsTestSuiteRelPath(cleanRel) {
		return false
	}
	for _, prodCand := range derivePairedProductionPaths(cleanRel) {
		if matchesAnyScopeGlob(prodCand, scopePaths) {
			return true
		}
	}
	return false
}

func matchesAnyScopeGlob(relPath string, patterns []string) bool {
	for _, raw := range patterns {
		if matchScopeGlob(relPath, raw) {
			return true
		}
	}
	return false
}

func matchScopeGlob(relPath, rawPattern string) bool {
	pat := normalizeScopeRelPath(rawPattern)
	if pat == "" {
		return false
	}
	if strings.HasSuffix(pat, "/**") {
		prefix := strings.TrimSuffix(pat, "/**")
		return relPath == prefix || strings.HasPrefix(relPath, prefix+"/")
	}
	if strings.HasSuffix(rawPattern, "/") {
		return relPath == pat || strings.HasPrefix(relPath, pat+"/")
	}
	if strings.Contains(pat, "**") {
		return matchDoubleStarGlob(relPath, pat)
	}
	if matched, err := path.Match(pat, relPath); err == nil && matched {
		return true
	}
	return relPath == pat
}

func matchDoubleStarGlob(relPath, pat string) bool {
	parts := strings.Split(pat, "**")
	if len(parts) != 2 {
		return false
	}
	prefix := strings.TrimSuffix(parts[0], "/")
	suffix := strings.TrimPrefix(parts[1], "/")
	if prefix != "" && relPath != prefix && !strings.HasPrefix(relPath, prefix+"/") {
		return false
	}
	if suffix == "" {
		return true
	}
	if matched, err := path.Match(suffix, path.Base(relPath)); err == nil && matched {
		return true
	}
	return strings.HasSuffix(relPath, "/"+suffix) || relPath == suffix
}

func derivePairedProductionPaths(testRel string) []string {
	dir, base := path.Dir(testRel), path.Base(testRel)
	if dir == "." {
		dir = ""
	}
	parentDir := dir
	if path.Base(dir) == "__tests__" {
		parentDir = path.Dir(dir)
		if parentDir == "." {
			parentDir = ""
		}
	}
	var stems []string
	if strings.HasSuffix(base, "_test.go") {
		stems = append(stems, strings.TrimSuffix(base, "_test.go")+".go")
	}
	for _, marker := range []string{".test.", ".spec."} {
		if idx := strings.Index(base, marker); idx > 0 {
			stems = append(stems, base[:idx]+"."+base[idx+len(marker):])
		}
	}
	if strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") {
		stems = append(stems, strings.TrimPrefix(base, "test_"))
	}
	if strings.HasSuffix(base, "_test.py") {
		stems = append(stems, strings.TrimSuffix(base, "_test.py")+".py")
	}
	var out []string
	for _, st := range stems {
		out = append(out, joinRelSlash(dir, st))
		if parentDir != dir {
			out = append(out, joinRelSlash(parentDir, st))
		}
	}
	return out
}

func joinRelSlash(dir, file string) string {
	if dir == "" {
		return file
	}
	return dir + "/" + file
}

func normalizeScopeRelPath(raw string) string {
	clean := filepath.ToSlash(strings.TrimSpace(raw))
	clean = strings.TrimPrefix(clean, "./")
	clean = strings.TrimPrefix(clean, "/")
	return strings.TrimSuffix(clean, "/")
}
