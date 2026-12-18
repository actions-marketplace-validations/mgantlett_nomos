package polygate

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func resolveRatchetedCoverageFloor(ctx *vscope.VerifyContext, root string, configured, curPct float64, measureBase func() (float64, bool)) float64 {
	hasGit := vscope.HasGitMetadata(root) || (ctx != nil && vscope.HasGitMetadata(ctx.RepoRoot))
	if curPct >= configured || !vscope.IsBrownfieldRatchetActive(ctx) || !hasGit {
		return configured
	}
	if !vscope.IsWorktreeContext(ctx, root) {
		if len(vscope.GetModifiedFilesInScope(ctx, root)) == 0 {
			return curPct
		}
		return configured
	}
	if basePct, ok := measureBase(); ok && basePct < configured {
		return basePct
	}
	return configured
}

// ResolveEffectiveCoverageThreshold computes the active minimum statement coverage accounting for brownfield ratchet baselines (@intent nomos_intent_traceability_spec.md).
func ResolveEffectiveCoverageThreshold(ctx *vscope.VerifyContext, root, targetDir string, configured, curAvg float64) float64 {
	return resolveRatchetedCoverageFloor(ctx, root, configured, curAvg, func() (float64, bool) {
		if ctx == nil || ctx.RepoRoot == "" || ctx.RepoRoot == root {
			return 0, false
		}
		relTarget, err := filepath.Rel(root, targetDir)
		baseTargetDir := filepath.Join(ctx.RepoRoot, relTarget)
		if err != nil || strings.HasPrefix(relTarget, "..") || !vscope.DirExists(baseTargetDir) {
			return 0, false
		}
		pkgs := ResolveGoTestPackages(ctx, root, targetDir)
		if len(pkgs) == 0 {
			pkgs = []string{"./..."}
		}
		baseCtx := &vscope.VerifyContext{RepoRoot: ctx.RepoRoot, IsBaseline: true}
		rec := executeGoTestWithPackages(baseCtx, ctx.RepoRoot, baseTargetDir, "", pkgs)
		return rec.AvgCoverage, rec != nil && rec.GoPassed
	})
}

// ResolveSubstrateDirs returns configured or auto-discovered substrate source directories for root.
func ResolveSubstrateDirs(ctx *vscope.VerifyContext, root string) []string {
	dirs, explicit := ResolveSubstrateTargetDirs(ctx, root)
	if explicit {
		return dirs
	}
	return dirs
}

// ResolveSubstrateTargetDirs resolves substrate source directories and reports whether explicit roots were configured.
func ResolveSubstrateTargetDirs(ctx *vscope.VerifyContext, root string) ([]string, bool) {
	if cfg := vscope.ResolveVerifyConfig(ctx); cfg != nil && len(cfg.Governance.QualityGates.SubstrateSourceRoots) > 0 {
		var dirs []string
		for _, sr := range cfg.Governance.QualityGates.SubstrateSourceRoots {
			cand := filepath.Clean(sr)
			if !filepath.IsAbs(cand) {
				cand = filepath.Join(root, cand)
			}
			if vscope.DirExists(cand) {
				dirs = append(dirs, cand)
			}
		}
		if len(dirs) > 0 {
			return dirs, true
		}
	}
	if fallback := FindSubstrateSrc(root); fallback != "" {
		return []string{fallback}, false
	}
	return nil, false
}

// ResolveGoTestPackages determines the scoped or full list of Go package patterns to test under targetDir (@intent nomos_intent_traceability_spec.md).
func ResolveGoTestPackages(ctx *vscope.VerifyContext, root, targetDir string) []string {
	if modPkgs := resolveModifiedGoPackages(ctx, root, targetDir); len(modPkgs) > 0 {
		return modPkgs
	}
	cfg := vscope.ResolveVerifyConfig(ctx)
	dirs, explicit := ResolveSubstrateTargetDirs(ctx, root)
	if cfg == nil || cfg.Governance.QualityGates.StrictMode || !explicit {
		return []string{"./..."}
	}
	var pkgs []string
	for _, cand := range dirs {
		if rel, err := filepath.Rel(targetDir, cand); err == nil && !strings.HasPrefix(rel, "..") {
			if slash := filepath.ToSlash(rel); slash == "." || slash == "" {
				return []string{"./..."}
			} else {
				pkgs = append(pkgs, "./"+slash+"/...")
			}
		}
	}
	if len(pkgs) == 0 {
		return []string{"./..."}
	}
	return pkgs
}

func shouldSkipGoSuiteForNonGoDiff(ctx *vscope.VerifyContext, root string) bool {
	if ctx == nil || ctx.AllFiles || ctx.IsBaseline || os.Getenv(envForceFullGoTest) == "1" {
		return false
	}
	if vscope.HasCommitRangeScope(ctx) {
		files := resolveToolchainScopeFiles(ctx, root)
		return !hasGoOrContractImpact(files)
	}
	if !vscope.IsWorktreeContext(ctx, root) {
		return false
	}
	files := resolveToolchainScopeFiles(ctx, root)
	return len(files) > 0 && !hasGoOrContractImpact(files)
}

func hasGoOrContractImpact(files []string) bool {
	for _, rel := range files {
		lower := strings.ToLower(filepath.ToSlash(rel))
		if filepath.Ext(lower) == ".go" {
			return true
		}
		switch filepath.Base(lower) {
		case "go.mod", "go.sum", "nomos.schema.json", "nomos.yaml":
			return true
		}
	}
	return false
}

func resolveToolchainScopeFiles(ctx *vscope.VerifyContext, root string) []string {
	if ctx == nil || ctx.AllFiles || ctx.IsBaseline {
		return nil
	}
	workDir := root
	if ctx.WorktreePath != "" {
		workDir = ctx.WorktreePath
	}
	if vscope.HasCommitRangeScope(ctx) {
		return vscope.ResolveUnattestedRangeFiles(ctx, workDir)
	}
	fileSet := make(map[string]bool)
	for _, f := range append(vscope.GetModifiedFilesInScope(ctx, workDir), impact.ListModifiedWorktreeFiles(workDir, ctx.TaskID)...) {
		if s := filepath.ToSlash(f); s != "" {
			fileSet[s] = true
		}
	}
	collectPorcelainScopeFiles(workDir, fileSet)
	return SortedSetKeys(fileSet)
}

func collectPorcelainScopeFiles(workDir string, fileSet map[string]bool) {
	out, err := workspace.RunSafeGit(workDir, "status", "--porcelain", "-uall")
	if err != nil {
		return
	}
	for _, rawLine := range strings.Split(string(out), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		rel := strings.TrimSpace(strings.Trim(rawLine[3:], `"`))
		if idx := strings.Index(rel, vscope.SepArrow); idx >= 0 {
			rel = strings.TrimSpace(rel[idx+len(vscope.SepArrow):])
		}
		if s := filepath.ToSlash(rel); s != "" && !strings.HasPrefix(s, ".tmp/") && !strings.HasPrefix(s, "worktrees/") {
			fileSet[s] = true
		}
	}
}

func resolveModifiedGoPackages(ctx *vscope.VerifyContext, root, targetDir string) []string {
	if !vscope.IsBrownfieldRatchetActive(ctx) || !vscope.IsWorktreeContext(ctx, root) {
		return nil
	}
	modified := vscope.GetModifiedFilesInScope(ctx, root)
	pkgSet := make(map[string]struct{})
	for _, rel := range modified {
		if strings.HasSuffix(rel, ".go") {
			addRelativeGoPkgSpec(targetDir, filepath.Dir(filepath.Join(root, rel)), pkgSet)
		}
	}
	if len(pkgSet) == 0 {
		return nil
	}
	ExpandModifiedGoCallerPackages(root, targetDir, modified, pkgSet)
	return sortedMapKeys(pkgSet)
}

func addRelativeGoPkgSpec(targetDir, absPkg string, pkgSet map[string]struct{}) {
	relPkg, err := filepath.Rel(targetDir, absPkg)
	if !vscope.DirExists(absPkg) || err != nil || strings.HasPrefix(relPkg, "..") {
		return
	}
	if slash := filepath.ToSlash(relPkg); slash == "." || slash == "" {
		pkgSet["."] = struct{}{}
	} else {
		pkgSet["./"+slash] = struct{}{}
	}
}

// ExpandModifiedGoCallerPackages adds direct reverse-importer Go packages for modified files into pkgSet (@intent nomos_intent_traceability_spec.md).
func ExpandModifiedGoCallerPackages(root, targetDir string, modified []string, pkgSet map[string]struct{}) {
	goReverse := impact.BuildGoReverseImportIndex(root)
	if len(goReverse) == 0 {
		return
	}
	seen := make(map[string]bool)
	for _, rel := range modified {
		pkgDir := filepath.ToSlash(filepath.Dir(rel))
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || seen[pkgDir] {
			continue
		}
		seen[pkgDir] = true
		for _, callerDir := range impact.LookupGoReverseImporterDirs(root, pkgDir, goReverse) {
			addRelativeGoPkgSpec(targetDir, filepath.Join(root, filepath.FromSlash(callerDir)), pkgSet)
		}
	}
}

func walkWorkspaceMatch(root string, match func(path string, d fs.DirEntry) bool) bool {
	found := false
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d == nil || found {
			return nil
		}
		if d.IsDir() && path != root && impact.IsSkippableSecurityDir(d.Name()) {
			return filepath.SkipDir
		}
		if !d.IsDir() && match(path, d) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return err == nil && found || found
}

func collectTargetFilesByExt(ctx *vscope.VerifyContext, root, ext string) []string {
	if modified, err := vscope.GetModifiedPolyglotFiles(ctx); err == nil && len(modified) > 0 {
		var scoped []string
		for p := range modified {
			if strings.HasSuffix(p, ext) && vscope.FileExists(p) {
				scoped = append(scoped, p)
			}
		}
		if len(scoped) > 0 {
			return scoped
		}
	}
	var files []string
	walkWorkspaceMatch(root, func(path string, d fs.DirEntry) bool {
		if strings.HasSuffix(d.Name(), ext) {
			files = append(files, path)
		}
		return len(files) >= 50
	})
	return files
}

// ResolvePythonBinary finds the preferred Python or pytest executable from project virtualenvs or PATH (@intent nomos_intent_traceability_spec.md).
func ResolvePythonBinary(root, name string) (string, error) {
	for _, venvDir := range []string{".venv", "venv"} {
		if cand := filepath.Join(root, venvDir, "bin", name); vscope.FileExists(cand) {
			return cand, nil
		}
	}
	return exec.LookPath(name)
}

func dirHasPythonTests(dir string) bool {
	return walkWorkspaceMatch(dir, func(_ string, d fs.DirEntry) bool { return isPythonTestFilename(d.Name()) })
}

// DiscoverPythonScratchTestDirs returns relative untracked .tmp/tests or .tmp/test directories holding Python tests (@intent nomos_intent_traceability_spec.md).
func DiscoverPythonScratchTestDirs(root string) []string {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	var out []string
	for _, rel := range []string{filepath.ToSlash(filepath.Join(constants.DirTmp, astdebt.DirTests)), filepath.ToSlash(filepath.Join(constants.DirTmp, astdebt.DirTest))} {
		if dirHasPythonTests(filepath.Join(root, filepath.FromSlash(rel))) {
			out = append(out, rel)
		}
	}
	return out
}

func isPythonTestFilename(name string) bool {
	return (strings.HasPrefix(name, astdebt.PrefixPyTest) && strings.HasSuffix(name, astdebt.ExtPy)) || strings.HasSuffix(name, astdebt.SuffixPyTest)
}

// HasPythonTests reports whether root contains discoverable Python test files (@intent nomos_intent_traceability_spec.md).
func HasPythonTests(root string) bool {
	return len(DiscoverPythonScratchTestDirs(root)) > 0 || dirHasPythonTests(root)
}

// ResolveScopedPytestTargets maps modified Python files to impacted pytest targets when diff-scoped testing applies (@intent nomos_intent_traceability_spec.md).
func ResolveScopedPytestTargets(ctx *vscope.VerifyContext, root string) ([]string, bool) {
	scratch := DiscoverPythonScratchTestDirs(root)
	if !vscope.IsBrownfieldRatchetActive(ctx) || !vscope.IsWorktreeContext(ctx, root) {
		if len(scratch) == 0 {
			return nil, true
		}
		return collectExplicitPytestRoots(root, scratch), true
	}
	modified := vscope.GetModifiedFilesInScope(ctx, root)
	if len(modified) == 0 {
		return nil, false
	}
	targets := collectBrownfieldPyTargets(root, modified)
	if len(targets) == 0 {
		return scratch, len(scratch) > 0
	}
	seen := make(map[string]bool, len(targets)+len(scratch))
	for _, t := range append(targets, scratch...) {
		seen[t] = true
	}
	return SortedSetKeys(seen), true
}

func collectExplicitPytestRoots(root string, scratch []string) []string {
	var out []string
	for _, topDir := range []string{astdebt.DirTests, astdebt.DirTest} {
		if dirHasPythonTests(filepath.Join(root, topDir)) {
			out = append(out, topDir)
		}
	}
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			if !e.IsDir() && isPythonTestFilename(e.Name()) {
				out = append(out, e.Name())
			}
		}
	}
	return append(out, scratch...)
}

func collectBrownfieldPyTargets(root string, modified []string) []string {
	targets := make(map[string]bool)
	for _, rel := range modified {
		slash, base := filepath.ToSlash(rel), filepath.Base(rel)
		if isPythonTestFilename(base) && vscope.FileExists(filepath.Join(root, rel)) {
			targets[slash] = true
		} else if strings.HasSuffix(base, astdebt.ExtPy) && base != "__init__.py" {
			addPairedPyCandidates(root, rel, strings.TrimSuffix(base, astdebt.ExtPy), targets)
		}
	}
	return SortedSetKeys(targets)
}

func addPairedPyCandidates(root, rel, stem string, targets map[string]bool) {
	for _, dir := range []string{astdebt.DirTests, astdebt.DirTest, filepath.Join(constants.DirTmp, astdebt.DirTests), filepath.Join(constants.DirTmp, astdebt.DirTest), filepath.Dir(rel)} {
		for _, pat := range []string{astdebt.PrefixPyTest + stem + astdebt.ExtPy, stem + astdebt.SuffixPyTest} {
			if cand := filepath.Join(dir, pat); vscope.FileExists(filepath.Join(root, cand)) {
				targets[filepath.ToSlash(cand)] = true
			}
		}
	}
}
