package polygate

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

var (
	tddImplIgnoredNames   = map[string]bool{"conftest.py": true, "setup.py": true, "constants.ts": true}
	polyglotTestManifests = []string{
		"pyproject.toml", "requirements.txt", "pytest.ini", "tox.ini", "setup.py", "Cargo.toml",
		"Gemfile", "Rakefile", "CMakeLists.txt", "pom.xml", "build.gradle", "build.gradle.kts",
	}
)

// ResolveEffectiveTDDMode computes the active TDD mode considering strict_mode overrides.
func ResolveEffectiveTDDMode(ctx *vscope.VerifyContext) string {
	cfg := vscope.ResolveVerifyConfig(ctx)
	mode := config.TDDModeStrict
	if cfg != nil {
		mode = cfg.Governance.QualityGates.EffectiveTDDMode()
	}
	if ctx != nil && ctx.Strict && (cfg == nil || strings.TrimSpace(cfg.Governance.QualityGates.TDDMode) == "" || mode == config.TDDModeOff) {
		return config.TDDModeStrict
	}
	return mode
}

// ResolveEffectiveCoverageMode computes the active coverage execution mode considering strict_mode overrides.
func ResolveEffectiveCoverageMode(ctx *vscope.VerifyContext) string {
	if cfg := vscope.ResolveVerifyConfig(ctx); cfg != nil && (ctx == nil || !ctx.Strict) {
		return cfg.Governance.QualityGates.EffectiveCoverageMode()
	}
	return config.CoverageModeLive
}

func isSkippedTDDDirName(name string, skipCmdDir bool) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" {
		return true
	}
	return workspace.IsIgnoredScanDir(name) || workspace.IsDefaultIntermediateDir(name) || (name == "cmd" && skipCmdDir)
}

func shouldScopeTDDToModifiedPackages(ctx *vscope.VerifyContext, root string) bool {
	mode := ResolveEffectiveTDDMode(ctx)
	if mode == config.TDDModeOff || (vscope.ResolveEffectiveVerifyScope(ctx) == config.VerifyScopeRepo && mode == config.TDDModeStrict) {
		return false
	}
	return vscope.IsWorktreeContext(ctx, root) || (mode != config.TDDModeStrict && vscope.HasGitMetadata(root))
}

// FindUntestedPackagesScoped discovers implementation packages missing paired unit tests under active verify scope.
func FindUntestedPackagesScoped(ctx *vscope.VerifyContext, root string, targetDirs []string, explicitRoots bool) ([]string, error) {
	excludes := vscope.ResolveScopeExcludes(ctx, root, root)
	if shouldScopeTDDToModifiedPackages(ctx, root) {
		if modUntested, handled := evaluateModifiedPackageTDD(ctx, root, excludes, !explicitRoots); handled {
			return modUntested, nil
		}
	}
	seen := make(map[string]bool)
	for _, srcDir := range targetDirs {
		pkgs, err := walkUntestedPackages(ctx, root, srcDir, excludes, !explicitRoots)
		if err != nil {
			return nil, err
		}
		for _, p := range pkgs {
			seen[p] = true
		}
	}
	return SortedSetKeys(seen), nil
}

func evaluateModifiedPackageTDD(ctx *vscope.VerifyContext, root string, excludes []string, skipCmd bool) ([]string, bool) {
	modified := vscope.GetModifiedFilesInScope(ctx, root)
	if len(modified) == 0 {
		return nil, vscope.HasGitMetadata(root) || (ctx != nil && vscope.HasGitMetadata(ctx.RepoRoot))
	}
	goDirs, polyFiles := partitionModifiedTDDTargets(ctx, root, modified, excludes, skipCmd)
	untested := evaluateModifiedGoDirsTDD(ctx, root, goDirs, modified)
	untested = append(untested, evaluateBrownfieldPolyglotTDD(ctx, root, modified, polyFiles)...)
	sort.Strings(untested)
	return untested, true
}

func partitionModifiedTDDTargets(ctx *vscope.VerifyContext, root string, modified, excludes []string, skipCmd bool) (map[string]struct{}, []string) {
	goDirs := make(map[string]struct{})
	var polyFiles []string
	for _, rel := range modified {
		absDir := filepath.Dir(filepath.Join(root, rel))
		if !IsPolyglotTargetFile(rel) || (!isPolyglotTestFilePath(rel) && vscope.IsTDDExcludedRel(ctx, root, rel)) || !shouldInspectModifiedPkgDir(root, absDir, excludes, skipCmd) {
			continue
		}
		if strings.HasSuffix(rel, astdebt.ExtGo) {
			goDirs[absDir] = struct{}{}
		} else if isPolyglotTDDTrackedExt(filepath.Ext(rel)) {
			polyFiles = append(polyFiles, rel)
		}
	}
	return goDirs, polyFiles
}

func shouldInspectModifiedPkgDir(root, absDir string, excludes []string, skipCmd bool) bool {
	if !vscope.DirExists(absDir) || workspace.IsExcluded(absDir, true, filepath.Base(absDir), excludes) {
		return false
	}
	for _, part := range strings.Split(RelativeOrFullPath(root, absDir), "/") {
		if part != "." && part != "" && isSkippedTDDDirName(part, skipCmd) {
			return false
		}
	}
	return true
}

func evaluateModifiedGoDirsTDD(ctx *vscope.VerifyContext, root string, goDirs map[string]struct{}, modified []string) []string {
	var untested []string
	diffMode := ResolveEffectiveTDDMode(ctx) == config.TDDModeDiff
	hasModTest := hasModifiedTestFile(modified)
	for dir := range goDirs {
		hasGo, hasTest := InspectPackageFiles(dir)
		if hasGo && (!hasTest || (diffMode && !hasModTest && !hasGoPairedTestsForModified(root, dir, modified))) {
			untested = append(untested, RelativeOrFullPath(root, dir))
		}
	}
	return untested
}

func hasGoPairedTestsForModified(root, absDir string, modified []string) bool {
	for _, rel := range modified {
		if strings.HasSuffix(rel, astdebt.ExtGo) && !strings.HasSuffix(rel, astdebt.SuffixGoTest) && filepath.Clean(filepath.Dir(filepath.Join(root, rel))) == filepath.Clean(absDir) {
			if !hasPairedPolyglotTest(root, rel) {
				return false
			}
		}
	}
	return true
}

// IsPolyglotImplFileForTDD reports whether name is a non-test polyglot implementation file subject to TDD checks.
func IsPolyglotImplFileForTDD(name string) bool {
	lower := strings.ToLower(name)
	stem := strings.TrimSuffix(lower, filepath.Ext(lower))
	if isPolyglotTestFilePath(lower) || workspace.IsTypeDeclarationFile(lower) || workspace.IsBarrelOrEntryStem(stem) || tddImplIgnoredNames[lower] || vscope.IsNonLogicToolConfigFile(lower) {
		return false
	}
	return isPolyglotTDDTrackedExt(filepath.Ext(lower))
}

func isPolyglotTDDTrackedExt(ext string) bool {
	lower := strings.ToLower(ext)
	if lower == astdebt.ExtGo || lower == astdebt.ExtH || lower == astdebt.ExtHPP || lower == astdebt.ExtRake || lower == astdebt.ExtKTS {
		return false
	}
	return vscope.IsSupportedPolyglotSourceFile("x" + lower)
}

func isPolyglotTestFilePath(rel string) bool {
	slash := strings.ToLower(filepath.ToSlash(rel))
	base := filepath.Base(slash)
	if workspace.IsPolyglotTestPath(slash) || vscope.IsRubyTestFile(base) || vscope.IsNativeTestFile(rel) {
		return true
	}
	if !workspace.IsTypeDeclarationFile(base) && vscope.IsJSTestOrDeclFile(base) {
		return true
	}
	return strings.HasPrefix(slash, "src/test/") || strings.HasPrefix(slash, ".tmp/tests/") || strings.HasPrefix(slash, ".tmp/test/")
}

func hasModifiedTestFile(modified []string) bool {
	for _, rel := range modified {
		if isPolyglotTestFilePath(rel) {
			return true
		}
	}
	return false
}

// HasScratchPolyglotTests reports whether untracked .tmp/tests or .tmp/test directories hold at least one unit test file.
// @intent nomos_intent_traceability_spec.md
func HasScratchPolyglotTests(root string) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	for _, sub := range []string{astdebt.DirTests, astdebt.DirTest} {
		if walkWorkspaceMatch(filepath.Join(root, ".tmp", sub), func(_ string, d fs.DirEntry) bool { return isPolyglotTestFilePath(d.Name()) }) {
			return true
		}
	}
	return false
}

func hasPolyglotTestManifest(root string) bool {
	for _, m := range polyglotTestManifests {
		if FileExistsInDir(root, m) {
			return true
		}
	}
	if projects, hasSDK := FindCSharpProjects(root); len(projects) > 0 || hasSDK {
		return true
	}
	if data, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
		return strings.Contains(string(data), `"test"`) || strings.Contains(string(data), `"scripts"`)
	}
	return false
}

func hasRepositoryPolyglotTests(root string) bool {
	if HasScratchPolyglotTests(root) {
		return true
	}
	for _, d := range workspace.TestDirNames() {
		if vscope.DirExists(filepath.Join(root, d)) {
			return true
		}
	}
	return walkWorkspaceMatch(root, func(_ string, d fs.DirEntry) bool { return isPolyglotTestFilePath(d.Name()) })
}

func inspectPolyglotDirForStrictTDD(ctx *vscope.VerifyContext, root, dir string) (bool, bool) {
	if !hasPolyglotTestManifest(root) && !hasRepositoryPolyglotTests(root) {
		return false, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, false
	}
	implFiles, hasLocalTest := classifyPolyglotDirEntries(entries)
	implFiles = vscope.FilterNonExcludedImplFiles(ctx, root, dir, implFiles)
	if len(implFiles) == 0 {
		return false, false
	}
	paired := hasLocalTest || (filepath.Clean(dir) == filepath.Clean(root) && HasScratchPolyglotTests(root)) || hasAnyPairedPolyglotImpl(root, dir, implFiles)
	return true, paired
}

func classifyPolyglotDirEntries(entries []os.DirEntry) ([]string, bool) {
	var implFiles []string
	hasLocalTest := false
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if workspace.IsTestDirName(name) {
				hasLocalTest = true
			}
		} else if !strings.HasSuffix(name, astdebt.ExtGo) {
			if isPolyglotTestFilePath(name) {
				hasLocalTest = true
			} else if IsPolyglotImplFileForTDD(name) {
				implFiles = append(implFiles, name)
			}
		}
	}
	return implFiles, hasLocalTest
}

func hasAnyPairedPolyglotImpl(root, dir string, implFiles []string) bool {
	for _, name := range implFiles {
		absFile := filepath.Join(dir, name)
		if hasPairedOrInlinePolyglotTest(root, absFile, RelativeOrFullPath(root, absFile)) {
			return true
		}
	}
	return false
}

func hasPairedOrInlinePolyglotTest(root, absFile, rel string) bool {
	return (strings.HasSuffix(absFile, astdebt.ExtRS) && impact.HasInlineRustTestModule(absFile)) || hasPairedPolyglotTest(root, rel)
}

func hasPairedPolyglotTest(root, rel string) bool {
	return strings.HasPrefix(impact.ResolvePairedTestStatus(root, rel), impact.PairedTestPrefix)
}

func evaluateBrownfieldPolyglotTDD(ctx *vscope.VerifyContext, root string, modified, polyFiles []string) []string {
	if len(polyFiles) == 0 {
		return nil
	}
	mode := ResolveEffectiveTDDMode(ctx)
	hasModTest := hasModifiedTestFile(modified) || (mode != config.TDDModeDiff && HasScratchPolyglotTests(root))
	hasRepoSuite, hasManifest := hasRepositoryPolyglotTests(root), hasPolyglotTestManifest(root)
	seen := make(map[string]bool)
	for _, rel := range polyFiles {
		if !isPolyglotFileSatisfyingBrownfieldTDD(ctx, root, rel, mode, hasModTest, hasRepoSuite, hasManifest) {
			seen[filepath.ToSlash(filepath.Dir(rel))] = true
		}
	}
	return SortedSetKeys(seen)
}

func isPolyglotFileSatisfyingBrownfieldTDD(ctx *vscope.VerifyContext, root, rel, mode string, hasModTest, hasRepoSuite, hasManifest bool) bool {
	if !IsPolyglotImplFileForTDD(filepath.Base(rel)) || vscope.IsTDDExcludedRel(ctx, root, rel) {
		return true
	}
	absPath := filepath.Join(root, rel)
	if hasPairedOrInlinePolyglotTest(root, absPath, rel) || hasModTest {
		return true
	}
	if mode == config.TDDModeDiff {
		return false
	}
	if mode != config.TDDModeStrict {
		if _, existed := LoadBaselineFileBytes(ctx, root, absPath); existed {
			return hasRepoSuite || !hasManifest
		}
	}
	return !hasManifest && !hasRepoSuite
}

func walkUntestedPackages(ctx *vscope.VerifyContext, root, srcDir string, excludes []string, skipCmd bool) ([]string, error) {
	base := srcDir
	if root != "" && srcDir != root {
		base = root
	}
	var untested []string
	err := filepath.Walk(srcDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || !info.IsDir() {
			return nil
		}
		if workspace.IsExcluded(path, true, info.Name(), excludes) || (path != srcDir && isSkippedTDDDirName(info.Name(), skipCmd)) {
			return filepath.SkipDir
		}
		if relDir := RelativeOrFullPath(base, path); !vscope.IsTDDExcludedRel(ctx, base, relDir) && isDirMissingRequiredTests(ctx, root, path) {
			untested = append(untested, relDir)
		}
		return nil
	})
	return untested, err
}

func isDirMissingRequiredTests(ctx *vscope.VerifyContext, root, path string) bool {
	if hasGo, hasTest := InspectPackageFiles(path); hasGo {
		return !hasTest
	}
	hasPoly, hasPolyTest := inspectPolyglotDirForStrictTDD(ctx, root, path)
	return hasPoly && !hasPolyTest
}

// InspectPackageFiles reports whether dir contains non-test Go files and coupled Go unit tests.
func InspectPackageFiles(dir string) (bool, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, false
	}
	var hasGo, hasTest bool
	for _, e := range entries {
		if !e.IsDir() {
			if strings.HasSuffix(e.Name(), "_test.go") {
				hasTest = true
			} else if strings.HasSuffix(e.Name(), ".go") {
				hasGo = true
			}
		}
	}
	return hasGo, hasTest && (!hasGo || HasCoupledGoPackageTests(dir))
}
