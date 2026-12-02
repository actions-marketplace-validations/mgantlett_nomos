// @intent software_physics_engine_spec.md
package hookcmd

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task/claims"
)

const lowClaimTTLThreshold = 5 * time.Minute

// MatchScopePathOverlap reports whether relPath matches a claim path exactly or under a claimed directory prefix.
func MatchScopePathOverlap(relPath string, scopePaths []string) bool {
	normTarget := normalizeSlashRel(relPath)
	if normTarget == "" {
		return false
	}
	for _, raw := range scopePaths {
		normScope := strings.TrimSuffix(normalizeSlashRel(raw), "/")
		if normScope == "" {
			continue
		}
		if normTarget == normScope || strings.HasPrefix(normTarget, normScope+"/") || strings.HasPrefix(normScope, normTarget+"/") {
			return true
		}
	}
	return false
}

func evaluatePeerClaimPostToolAdvisory(resolvedPath string) string {
	repoRoot, relPath, currentKey := resolvePeerRadarContext(resolvedPath)
	if repoRoot == "" || relPath == "" {
		return ""
	}
	list, err := claims.ListLocalClaims(repoRoot)
	if err != nil || len(list) == 0 {
		return ""
	}
	exports := extractExportedGoFileSymbols(resolvedPath)
	now := time.Now().UTC()
	var advisories []string
	for _, c := range list {
		if c.Status != claims.ClaimStatusActive {
			continue
		}
		if c.TaskKey == currentKey {
			if ttlWarn := formatLowTTLAdvisory(c, now); ttlWarn != "" {
				advisories = append(advisories, ttlWarn)
			}
			continue
		}
		if c.IsExpired(now) {
			continue
		}
		if adv := formatPeerOverlapAdvisory(c, relPath, exports, now); adv != "" {
			advisories = append(advisories, adv)
		}
	}
	return strings.Join(advisories, "\n")
}

func evaluatePeerClaimPreToolGuard(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	if p == nil || shellguard.IsReadOnlyTool(p.ToolName) {
		return shellguard.AllowDecision()
	}
	targets := p.TargetFiles
	if len(targets) == 0 && p.TargetFile != "" {
		targets = []string{p.TargetFile}
	}
	if len(targets) == 0 {
		return shellguard.AllowDecision()
	}
	baseCwd := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	for _, rawTarget := range targets {
		resolved := shellguard.NormalizeCanonicalPath(rawTarget, baseCwd)
		if dec := checkSinglePreToolPeerLock(resolved); dec.Decision == hookDecisionDeny {
			return dec
		}
	}
	return shellguard.AllowDecision()
}

func checkSinglePreToolPeerLock(resolved string) shellguard.HookDecision {
	repoRoot, relPath, currentKey := resolvePeerRadarContext(resolved)
	if repoRoot == "" || relPath == "" || !isPeerCollisionBlockEnabled(repoRoot) {
		return shellguard.AllowDecision()
	}
	list, err := claims.ListLocalClaims(repoRoot)
	if err != nil || len(list) == 0 {
		return shellguard.AllowDecision()
	}
	now := time.Now().UTC()
	for _, c := range list {
		if c.TaskKey == currentKey || c.Status != claims.ClaimStatusActive || c.IsExpired(now) {
			continue
		}
		if MatchScopePathOverlap(relPath, c.ScopePaths) {
			return shellguard.DenyDecision(fmt.Sprintf(
				"❌ [Nomos Fleet Claim Lockout] '%s' overlaps active peer claim %s (%s/%s, TTL %s). Coordinate with %s or switch coordination.collision_policy to 'advisory'.",
				relPath, c.TaskKey, c.SeatID, c.Harness, c.RemainingTTL(now).Round(time.Second), c.SeatID,
			))
		}
	}
	return shellguard.AllowDecision()
}

func isPeerCollisionBlockEnabled(repoRoot string) bool {
	cfg, err := config.LoadConfig(repoRoot)
	return err == nil && cfg != nil && cfg.Coordination != nil &&
		cfg.Coordination.EffectiveCollisionPolicy() == config.CollisionPolicyBlock
}

func resolvePeerRadarContext(resolvedPath string) (string, string, string) {
	if repoRoot, wtRoot, taskKey, ok := extractWorktreeContextFromFile(resolvedPath); ok {
		if rel, err := filepath.Rel(wtRoot, resolvedPath); err == nil {
			return repoRoot, normalizeSlashRel(rel), taskKey
		}
	}
	repoRoot, err := workspace.FindRepoRoot(filepath.Dir(resolvedPath))
	if err != nil || repoRoot == "" {
		return "", "", ""
	}
	rel, err := filepath.Rel(repoRoot, resolvedPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", "", ""
	}
	return repoRoot, normalizeSlashRel(rel), ""
}

func formatLowTTLAdvisory(c claims.ClaimEnvelope, now time.Time) string {
	rem := c.RemainingTTL(now).Round(time.Second)
	if rem <= 0 || rem >= lowClaimTTLThreshold {
		return ""
	}
	return fmt.Sprintf("⚠️  [Nomos Lease TTL Advisory] Local claim %s expires in %s; run 'nomos task claim %s --renew'.", c.TaskKey, rem, c.TaskKey)
}

func formatPeerOverlapAdvisory(c claims.ClaimEnvelope, relPath string, fileExports []string, now time.Time) string {
	pathHit := MatchScopePathOverlap(relPath, c.ScopePaths)
	symHits := intersectSortedStrings(fileExports, c.ScopeSymbols)
	if !pathHit && len(symHits) == 0 {
		return ""
	}
	rem := c.RemainingTTL(now).Round(time.Second)
	symNote := ""
	if len(symHits) > 0 {
		symNote = fmt.Sprintf(" [symbols: %s]", strings.Join(symHits, ", "))
	}
	return fmt.Sprintf("⚠️  [Nomos Fleet Claim Advisory] %s overlaps active peer claim %s (%s/%s, TTL %s)%s",
		relPath, c.TaskKey, c.SeatID, c.Harness, rem, symNote)
}

func extractExportedGoFileSymbols(fullPath string) []string {
	if !strings.HasSuffix(fullPath, ".go") {
		return nil
	}
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, fullPath, nil, 0)
	if err != nil || node == nil {
		return nil
	}
	pkgName := ""
	if node.Name != nil {
		pkgName = node.Name.Name
	}
	var syms []string
	for _, decl := range node.Decls {
		syms = append(syms, exportedDeclNames(pkgName, decl)...)
	}
	sort.Strings(syms)
	return syms
}

func exportedDeclNames(pkgName string, decl ast.Decl) []string {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Name != nil && d.Name.IsExported() {
			return qualifiedAndBareNames(pkgName, d.Name.Name)
		}
	case *ast.GenDecl:
		var out []string
		for _, spec := range d.Specs {
			if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name != nil && ts.Name.IsExported() {
				out = append(out, qualifiedAndBareNames(pkgName, ts.Name.Name)...)
			}
		}
		return out
	}
	return nil
}

func qualifiedAndBareNames(pkgName, name string) []string {
	if pkgName == "" {
		return []string{name}
	}
	return []string{name, pkgName + "." + name}
}

func intersectSortedStrings(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	set := make(map[string]bool, len(a))
	for _, s := range a {
		set[s] = true
	}
	seen := make(map[string]bool)
	var out []string
	for _, s := range b {
		if set[s] && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func normalizeSlashRel(raw string) string {
	slash := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw))), "./")
	if slash == "." || strings.HasPrefix(slash, "..") || filepath.IsAbs(slash) {
		return ""
	}
	return slash
}
