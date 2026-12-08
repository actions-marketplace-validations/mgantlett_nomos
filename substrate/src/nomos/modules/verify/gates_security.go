package verify

import (
	"fmt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func init() {
	RegisterGate("secret", func() vscope.Gate { return &SecretGate{} })
	RegisterGate("ip_leak", func() vscope.Gate { return &IPLeakGate{} })
	RegisterGate("broken_wire", func() vscope.Gate { return &BrokenWireGate{} })
	RegisterGate("config_immutability", func() vscope.Gate { return &ConfigImmutabilityGate{} })
}

// SecretGate detects unencrypted private keys, tokens, and credentials (Cell 7.1, Law 7).
type SecretGate struct{}

// Name returns the canonical display name of the secret gate.
func (g *SecretGate) Name() string { return "Secret & Credential Leak Invariant" }

// Evaluate scans workspace files for unencrypted secrets and private keys.
func (g *SecretGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "secret", Law: 7, Ring: RingSyntactic}
	leaks, err := scanSecretsScoped(ctx, vscope.ResolveTargetRootOrDot(ctx))
	if err != nil {
		return nil, err
	}
	if len(leaks) > 0 {
		return spec.Fail(fmt.Sprintf("detected %d potential secret leak(s): %s", len(leaks), strings.Join(leaks, "; ")), "immediately revoke leaked keys and remove secrets from source files"), nil
	}
	return spec.Pass("zero unencrypted API keys or private certificates detected"), nil
}

func collectSecurityWalkFiles(ctx *vscope.VerifyContext, root string) ([]string, error) {
	return vscope.MemoizedWalkFiles(ctx, "secwalk:"+root, func() ([]string, error) {
		var files []string
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d == nil {
				return nil
			}
			if d.IsDir() {
				if shouldSkipSecurityDir(root, path, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			files = append(files, path)
			return nil
		})
		return files, err
	})
}

func scanSecrets(ctx *vscope.VerifyContext, root string) ([]string, error) {
	leaks := impact.ScanUnignoredEnvFiles(root)
	files, err := collectSecurityWalkFiles(ctx, root)
	if err != nil {
		return leaks, err
	}
	absRoot, _ := filepath.Abs(root)
	excludes := vscope.ResolveScopeExcludes(ctx, absRoot, absRoot)
	for _, path := range files {
		if sensorsummary.IsIgnoredSecretFile(path) || (impact.IsProhibitedEnvFileName(filepath.Base(path)) && impact.IsGitIgnoredPath(root, path)) {
			continue
		}
		data, rErr := vscope.MemoizedReadFile(ctx, path)
		if rErr != nil {
			continue
		}
		relPath := polygate.RelativeOrFullPath(root, path)
		if label := impact.MatchSecretTokenLabel(string(data)); label != "" {
			leaks = append(leaks, fmt.Sprintf("%s (%s)", relPath, label))
		}
		if !shouldSkipCWESinkCheck(filepath.Join(absRoot, relPath), relPath, excludes) {
			for _, cwe := range sensorsummary.ScanRatchetedCWELeaks(ctx, root, path, relPath, data) {
				leaks = append(leaks, fmt.Sprintf("%s (%s)", relPath, cwe))
			}
		}
	}
	return leaks, nil
}

// shouldSkipCWESinkCheck skips CWE code-sink checks on governance excludes, vendor/build dirs, and compiled web bundles.
func shouldSkipCWESinkCheck(absPath, relPath string, excludes []string) bool {
	slash := filepath.ToSlash(relPath)
	if vscope.IsExcludedPolyglotDir(slash) || workspace.IsExcluded(absPath, false, filepath.Base(absPath), excludes) {
		return true
	}
	return strings.HasSuffix(slash, ".min.js") || strings.Contains(slash, "/_app/immutable/") || strings.Contains(slash, "/sovereign-sandbox/assets/")
}

func scanSecretsScoped(ctx *vscope.VerifyContext, root string) ([]string, error) {
	if !vscope.IsBrownfieldRatchetActive(ctx) || (ctx != nil && ctx.AllFiles) || !vscope.HasGitMetadata(root) {
		return scanSecrets(ctx, root)
	}
	var leaks []string
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() {
			return nil
		}
		leaks = append(leaks, evaluateScopedFileSecretLeaks(ctx, root, path, info.Name())...)
		return nil
	})
	return leaks, err
}

func evaluateScopedFileSecretLeaks(ctx *vscope.VerifyContext, root, path, name string) []string {
	relPath := polygate.RelativeOrFullPath(root, path)
	if impact.IsProhibitedEnvFileName(name) {
		if !impact.IsGitIgnoredPath(root, path) {
			return []string{relPath + " (unignored credential file)"}
		}
		return nil
	}
	if sensorsummary.IsIgnoredSecretFile(path) {
		return nil
	}
	data, err := vscope.MemoizedReadFile(ctx, path)
	if err != nil {
		return nil
	}
	var leaks []string
	if label := impact.MatchSecretTokenLabel(string(data)); label != "" {
		leaks = append(leaks, relPath+" ("+label+")")
	}
	for _, cwe := range sensorsummary.ScanRatchetedCWELeaks(ctx, root, path, relPath, data) {
		leaks = append(leaks, relPath+" ("+cwe+")")
	}
	return leaks
}

func shouldSkipSecurityDir(root, path, name string) bool {
	if path == root {
		return false
	}
	return impact.IsSkippableSecurityDir(name) || isGitIgnoredBuildDir(root, path, name)
}

func isGitIgnoredBuildDir(root, path, name string) bool {
	ambiguous := map[string]bool{
		"build": true, "out": true, "coverage": true, "target": true,
	}
	return ambiguous[name] && impact.IsGitIgnoredPath(root, path)
}

// IPLeakGate detects prohibited sovereign imports in open-core code (Cell 5.1, Law 5).
type IPLeakGate struct{}

// Name returns the canonical display name.
func (g *IPLeakGate) Name() string { return "Sovereign IP Leak & Dependency Gate (Law 7)" }

var bannedSovereignPrefixes = []string{
	"github.com/mgantlett/nomos-sovereign",
	"github.com/mgantlett/nomos-swarm",
	"github.com/mgantlett/gsi-sub-sov",
	"github.com/mgantlett/gsi-mem-sov",
	"github.com/mgantlett/gsi-inf-sov",
	"github.com/mgantlett/gsi-int-sov",
}

// Evaluate scans Go source files for banned sovereign imports.
func (g *IPLeakGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "ip_leak", Law: 5, Ring: RingSyntactic}
	violations, err := scanIPLeaksScoped(ctx, vscope.ResolveTargetRootOrDot(ctx))
	if err != nil {
		return nil, err
	}
	return vscope.NewGateOutcome(
		spec,
		violations,
		"zero sovereign IP leaks detected in open-core codebase",
		"prohibited sovereign import(s)",
		"remove sovereign package imports from open-core substrate",
	), nil
}

func scanIPLeaksScoped(ctx *vscope.VerifyContext, root string) ([]string, error) {
	if !vscope.IsBrownfieldRatchetActive(ctx) || (ctx != nil && ctx.AllFiles) || !vscope.HasGitMetadata(root) {
		return scanIPLeaks(ctx, root)
	}
	var violations []string
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() || impact.IsVerificationSuiteFile(info.Name()) || !vscope.IsSupportedPolyglotSourceFile(path) {
			return nil
		}
		rel := polygate.RelativeOrFullPath(root, path)
		for _, val := range impact.ExtractPolyglotFileImports(path) {
			if isBannedImport(val) {
				violations = append(violations, fmt.Sprintf("%s: imports %s", rel, val))
			}
		}
		return nil
	})
	return violations, err
}

func scanIPLeaks(ctx *vscope.VerifyContext, root string) ([]string, error) {
	var violations []string
	files, err := collectSecurityWalkFiles(ctx, root)
	if err != nil {
		return violations, err
	}
	for _, path := range files {
		if impact.IsVerificationSuiteFile(filepath.Base(path)) || !vscope.IsSupportedPolyglotSourceFile(path) {
			continue
		}
		rel, rErr := filepath.Rel(root, path)
		if rErr != nil {
			rel = path
		}
		for _, val := range impact.ExtractPolyglotFileImports(path) {
			if isBannedImport(val) {
				violations = append(violations, fmt.Sprintf("%s: imports %s", rel, val))
			}
		}
	}
	return violations, nil
}

func isBannedImport(val string) bool {
	for _, p := range bannedSovereignPrefixes {
		if val == p || strings.HasPrefix(val, p+"/") {
			return true
		}
	}
	return false
}

// BrokenWireGate verifies all relative markdown links resolve on disk (Cell 4.1, Law 4).
type BrokenWireGate struct{}

// Name returns the canonical display name.
func (g *BrokenWireGate) Name() string { return "Broken Wire & Link Invariant (Law 4)" }

// Evaluate scans markdown files for broken relative links.
func (g *BrokenWireGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "broken_wire", Law: 4, Ring: RingSyntactic}
	broken, err := scanBrokenLinksScoped(ctx, vscope.ResolveTargetRootOrDot(ctx))
	if err != nil {
		return nil, err
	}
	if len(broken) > 0 {
		return spec.Fail(fmt.Sprintf("detected %d broken markdown link(s): %s", len(broken), strings.Join(broken, "; ")), "restore missing target files or update broken markdown links"), nil
	}
	return spec.Pass("zero broken wires detected; all markdown links resolve to valid targets"), nil
}

func scanBrokenLinksScoped(ctx *vscope.VerifyContext, root string) ([]string, error) {
	if !vscope.IsBrownfieldRatchetActive(ctx) || (ctx != nil && ctx.AllFiles) || !vscope.HasGitMetadata(root) {
		return scanBrokenLinks(ctx, root)
	}
	var broken []string
	linkRegex := regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		if data, rErr := vscope.MemoizedReadFile(ctx, path); rErr == nil {
			broken = append(broken, checkLinksInContent(root, path, string(data), linkRegex)...)
		}
		return nil
	})
	return broken, err
}

func scanBrokenLinks(ctx *vscope.VerifyContext, root string) ([]string, error) {
	var broken []string
	linkRegex := regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)
	files, err := collectSecurityWalkFiles(ctx, root)
	if err != nil {
		return broken, err
	}
	for _, path := range files {
		if !strings.HasSuffix(path, ".md") {
			continue
		}
		data, rErr := vscope.MemoizedReadFile(ctx, path)
		if rErr == nil {
			broken = append(broken, checkLinksInContent(root, path, string(data), linkRegex)...)
		}
	}
	return broken, nil
}

func checkLinksInContent(root, path, content string, linkRegex *regexp.Regexp) []string {
	var broken []string
	dir := filepath.Dir(path)
	matches := linkRegex.FindAllStringSubmatch(content, -1)
	for _, m := range matches {
		target := strings.TrimSpace(m[1])
		if isIgnoredLinkTarget(target) {
			continue
		}
		clean := strings.Split(target, "#")[0]
		if clean == "" {
			continue
		}
		resolved := filepath.Join(dir, clean)
		if _, err := os.Stat(resolved); os.IsNotExist(err) {
			rel, rErr := filepath.Rel(root, path)
			if rErr != nil {
				rel = path
			}
			broken = append(broken, fmt.Sprintf("%s -> %s", rel, clean))
		}
	}
	return broken
}

func isIgnoredLinkTarget(target string) bool {
	return strings.HasPrefix(target, "http://") ||
		strings.HasPrefix(target, "https://") ||
		strings.HasPrefix(target, "file://") ||
		strings.HasPrefix(target, "mailto:") ||
		strings.HasPrefix(target, "#")
}

// ConfigImmutabilityGate ensures substrate tasks do not mutate intent config (Cell 7.1, Law 7).
type ConfigImmutabilityGate struct{}

// Name returns the canonical display name.
func (g *ConfigImmutabilityGate) Name() string {
	return "Intent Config Immutability Invariant (Law 4 & 7)"
}

// Evaluate verifies nomos.yaml is not mutated under active SUB-* tasks.
func (g *ConfigImmutabilityGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name(), ProbeID: "config_immutability", Law: 7, Ring: RingSyntactic}
	if ctx == nil || !strings.HasPrefix(ctx.TaskID, "SUB-") {
		return spec.Pass("task is not a substrate task; config mutation is permitted"), nil
	}
	out, err := workspace.SafeGitCommand(vscope.ResolveTargetRootOrDot(ctx), "status", "--porcelain").CombinedOutput()
	if err != nil {
		return nil, err
	}
	cfg := vscope.ResolveVerifyConfig(ctx)
	var intentRoots, substrateRoots []string
	if cfg != nil {
		intentRoots = cfg.Governance.QualityGates.IntentSourceRoots
		substrateRoots = cfg.Governance.QualityGates.SubstrateSourceRoots
	}
	for _, line := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) < 3 {
			continue
		}
		p := filepath.ToSlash(strings.TrimSpace(trimmed[2:]))
		if isIntentConfigPath(p, intentRoots, substrateRoots) {
			return spec.Fail(fmt.Sprintf("substrate task %s illegally mutated %s", ctx.TaskID, p), "revert configuration changes or spawn an INT-* task to mutate configuration"), nil
		}
	}
	return spec.Pass("nomos.yaml remains immutable under active substrate task"), nil
}

func isConfigFile(base string) bool {
	return base == "nomos.yaml"
}

func pathInRoots(path string, roots []string, defaultRoot string) bool {
	if len(roots) == 0 {
		roots = []string{defaultRoot}
	}
	for _, r := range roots {
		cleanRoot := strings.Trim(filepath.ToSlash(r), "/")
		if cleanRoot != "" && (path == cleanRoot || strings.HasPrefix(path, cleanRoot+"/")) {
			return true
		}
	}
	return false
}

func isIntentConfigPath(path string, intentRoots, substrateRoots []string) bool {
	clean := strings.TrimPrefix(filepath.ToSlash(path), "/")
	if !isConfigFile(filepath.Base(clean)) {
		return false
	}
	// Root-level configuration is the canonical intent plane SSoT
	if !strings.Contains(clean, "/") {
		return true
	}
	if pathInRoots(clean, substrateRoots, "substrate") {
		return false
	}
	if pathInRoots(clean, intentRoots, "intent") {
		return true
	}
	return true
}
