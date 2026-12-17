package vscope

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// ResolveEffectiveVerifyScope resolves the active verification scope mode (full, diff, or task) from ctx and config (@intent nomos_intent_traceability_spec.md).
func ResolveEffectiveVerifyScope(ctx *VerifyContext) string {
	if ctx != nil && ctx.AllFiles {
		return config.VerifyScopeRepo
	}
	cfg := ResolveVerifyConfig(ctx)
	if cfg == nil {
		return config.VerifyScopeDiff
	}
	return cfg.Governance.QualityGates.EffectiveVerifyScope()
}

// ResolveDiffScope resolves modified relative paths inside targetDir when verify_scope == "diff"
// on a Git-backed worktree, branch, commit range, or brownfield ratchet (@intent polyglot_ast_gate_spec.md).
func ResolveDiffScope(ctx *VerifyContext, repoRoot, targetDir string) (map[string]bool, bool) {
	if !isDiffScopeEligible(ctx) {
		return nil, false
	}
	workDir := resolveScopeWorkDir(ctx, repoRoot, targetDir)
	absWork := absOrRawPath(workDir)
	absRepo := absOrRawPath(ctx.RepoRoot)
	hasGit := HasGitMetadata(absWork) || (ctx.RepoRoot != "" && HasGitMetadata(absRepo)) || HasCommitRangeScope(ctx)
	if !hasGit {
		return nil, false
	}
	modified := resolveActiveModifiedList(ctx, workDir)
	if len(modified) == 0 && !HasCommitRangeScope(ctx) {
		if !IsWorktreeContext(ctx, workDir) && !IsBrownfieldRatchetActive(ctx) {
			return nil, false
		}
	}
	return buildRelativeTargetScope(modified, absWork, resolveAbsTargetDir(targetDir, absWork)), true
}

func isDiffScopeEligible(ctx *VerifyContext) bool {
	if ctx == nil || ctx.AllFiles {
		return false
	}
	if ctx.IsBaseline && !HasCommitRangeScope(ctx) {
		return false
	}
	return ResolveEffectiveVerifyScope(ctx) == config.VerifyScopeDiff
}

// HasScopedExtension reports whether at least one relative path in scope carries ext (case-insensitive).
func HasScopedExtension(scope map[string]bool, ext string) bool {
	want := strings.ToLower(ext)
	for rel := range scope {
		if strings.ToLower(filepath.Ext(rel)) == want {
			return true
		}
	}
	return false
}

func resolveScopeWorkDir(ctx *VerifyContext, repoRoot, targetDir string) string {
	if ctx.WorktreePath != "" {
		return ctx.WorktreePath
	}
	if repoRoot != "" {
		return repoRoot
	}
	return targetDir
}

func absOrRawPath(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func resolveAbsTargetDir(targetDir, fallbackAbs string) string {
	if strings.TrimSpace(targetDir) == "" {
		return fallbackAbs
	}
	return absOrRawPath(targetDir)
}

func resolveActiveModifiedList(ctx *VerifyContext, workDir string) []string {
	if HasCommitRangeScope(ctx) {
		return ResolveUnattestedRangeFiles(ctx, workDir)
	}
	return GetModifiedFilesInScope(ctx, workDir)
}

func buildRelativeTargetScope(modified []string, absWork, absTarget string) map[string]bool {
	scope := make(map[string]bool, len(modified))
	for _, m := range modified {
		absFile := m
		if !filepath.IsAbs(absFile) {
			absFile = filepath.Join(absWork, m)
		}
		rel, err := filepath.Rel(absTarget, absFile)
		if err != nil {
			continue
		}
		slash := filepath.ToSlash(filepath.Clean(rel))
		if slash != "." && slash != "" && !strings.HasPrefix(slash, "..") {
			scope[slash] = true
		}
	}
	return scope
}

// IsNonLogicToolConfigFile reports whether lowerName is a build or tool configuration file exempt from TDD pairing (@intent nomos_intent_traceability_spec.md).
func IsNonLogicToolConfigFile(lowerName string) bool {
	return lowerName != "tsconfig.json" && workspace.IsJSConfigFilePath(lowerName)
}

// IsTDDExcludedRel reports whether a workspace-relative path matches configured TDD exclusion patterns (@intent nomos_intent_traceability_spec.md).
func IsTDDExcludedRel(ctx *VerifyContext, root, rel string) bool {
	cfg := ResolveVerifyConfig(ctx)
	if cfg == nil || len(cfg.Governance.QualityGates.TDDExclude) == 0 {
		return false
	}
	normRel := NormalizeSlashPath(rel)
	if normRel == "" && root != "" {
		return false
	}
	for _, pattern := range cfg.Governance.QualityGates.TDDExclude {
		if matchTDDExcludePattern(pattern, normRel) {
			return true
		}
	}
	return false
}

// FilterNonExcludedImplFiles removes TDD-excluded filenames from implFiles under dir (@intent nomos_intent_traceability_spec.md).
func FilterNonExcludedImplFiles(ctx *VerifyContext, root, dir string, implFiles []string) []string {
	if len(implFiles) == 0 {
		return nil
	}
	cfg := ResolveVerifyConfig(ctx)
	if cfg == nil || len(cfg.Governance.QualityGates.TDDExclude) == 0 {
		return implFiles
	}
	var kept []string
	for _, name := range implFiles {
		absFile := filepath.Join(dir, name)
		rel, err := filepath.Rel(root, absFile)
		if err != nil {
			kept = append(kept, name)
			continue
		}
		if !IsTDDExcludedRel(ctx, root, filepath.ToSlash(rel)) {
			kept = append(kept, name)
		}
	}
	return kept
}

// NormalizeSlashPath cleans p and converts OS path separators into forward slashes (@intent nomos_intent_traceability_spec.md).
func NormalizeSlashPath(p string) string {
	clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(p)))
	clean = strings.TrimPrefix(clean, "./")
	clean = strings.TrimSuffix(clean, "/")
	if clean == "." {
		return ""
	}
	return clean
}

// MatchTDDExcludeGlob evaluates workspace-relative glob patterns supporting "**", "*", and "?" (@intent: #QualityGatesConfig).
func MatchTDDExcludeGlob(pattern, relPath string) bool {
	return matchTDDExcludePattern(pattern, NormalizeSlashPath(relPath))
}

func matchTDDExcludePattern(pattern, normRel string) bool {
	normPat := NormalizeSlashPath(pattern)
	if normPat == "" || normRel == "" {
		return false
	}
	if normRel == normPat || strings.HasPrefix(normRel, normPat+"/") {
		return true
	}
	patSegs := strings.Split(normPat, "/")
	relSegs := strings.Split(normRel, "/")
	return matchGlobSegments(patSegs, relSegs)
}

func matchGlobSegments(patSegs, relSegs []string) bool {
	if len(patSegs) == 0 {
		return len(relSegs) == 0
	}
	if patSegs[0] == "**" {
		if matchGlobSegments(patSegs[1:], relSegs) {
			return true
		}
		return len(relSegs) > 0 && matchGlobSegments(patSegs, relSegs[1:])
	}
	if len(relSegs) == 0 {
		return false
	}
	matched, err := path.Match(patSegs[0], relSegs[0])
	if err != nil || !matched {
		return false
	}
	return matchGlobSegments(patSegs[1:], relSegs[1:])
}
