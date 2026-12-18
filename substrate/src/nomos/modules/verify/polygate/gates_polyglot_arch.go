package polygate

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	maxSatelliteMicroFileLOC = 90
	// MaxStylesheetFileLOC caps standalone stylesheet file length before cohesive @import extraction.
	MaxStylesheetFileLOC = 1200
)

var (
	pyFromImportSpecRe     = regexp.MustCompile(`^\s*from\s+([A-Za-z0-9_.]+)\s+import\b`)
	pyImportSpecRe         = regexp.MustCompile(`^\s*import\s+([A-Za-z0-9_.,\s]+)`)
	jsImportSpecRe         = regexp.MustCompile(`(?:from\s+|import\s*\(\s*|require\s*\(\s*|^\s*import\s+)['"]([^'"]+)['"]`)
	rbRequireSpecRe        = regexp.MustCompile(`\brequire(?:_relative)?\s*\(?\s*['"]([^'"]+)['"]`)
	rustUseSpecRe          = regexp.MustCompile(`^\s*(?:pub\s+)?(?:use|extern\s+crate)\s+([A-Za-z0-9_:]+)`)
	jvmImportSpecRe        = regexp.MustCompile(`^\s*import\s+(?:static\s+)?([A-Za-z0-9_.*]+)`)
	csUsingSpecRe          = regexp.MustCompile(`^\s*using\s+(?:static\s+)?([A-Za-z0-9_.]+)\s*;`)
	cIncludeSpecRe         = regexp.MustCompile(`^\s*#\s*include\s*[<"]([^>"]+)[>"]`)
	phpImportSpecRe        = regexp.MustCompile(`(?:^\s*use\s+([A-Za-z0-9_\\]+)|\b(?:require|include)(?:_once)?\s*\(?\s*['"]([^'"]+)['"])`)
	singleImportRegexByExt = map[string]*regexp.Regexp{
		astdebt.ExtRB: rbRequireSpecRe, astdebt.ExtRake: rbRequireSpecRe, astdebt.ExtRS: rustUseSpecRe, astdebt.ExtCS: csUsingSpecRe,
		astdebt.ExtJava: jvmImportSpecRe, astdebt.ExtKT: jvmImportSpecRe, astdebt.ExtKTS: jvmImportSpecRe,
		astdebt.ExtC: cIncludeSpecRe, astdebt.ExtH: cIncludeSpecRe, astdebt.ExtCPP: cIncludeSpecRe, astdebt.ExtCC: cIncludeSpecRe, astdebt.ExtCXX: cIncludeSpecRe, astdebt.ExtHPP: cIncludeSpecRe,
		astdebt.ExtPHP: phpImportSpecRe, astdebt.ExtPHTML: phpImportSpecRe,
	}
	orphanExtraIgnoredStems = map[string]bool{"build": true, "__main__": true, "conftest": true, "manage": true, "setup": true, "app": true, "server": true, "cli": true}
	entrypointRootStems     = map[string]bool{"main": true, "index": true, "app": true, "server": true, "cli": true, "lib": true, "__main__": true}
	orphanFrameworkDirs     = []string{"/cmd/", "/bin/", "/routes/", "/pages/", "/controllers/", "/views/", "/migrations/", "/plugins/", "/scripts/", "/public/", "/static/"}
	orphanEligibleExts      = map[string]bool{astdebt.ExtPy: true, astdebt.ExtTS: true, astdebt.ExtJS: true, astdebt.ExtMJS: true, astdebt.ExtRB: true, astdebt.ExtRS: true, astdebt.ExtPHP: true}
)

// ScanPolyglotBoundaryLeaks scans non-Go source files for prohibited package/module imports.
func ScanPolyglotBoundaryLeaks(root string, prohibited []string) []string {
	if len(prohibited) == 0 {
		return nil
	}
	var violations []string
	walkWorkspaceMatch(root, func(path string, _ fs.DirEntry) bool {
		if strings.HasSuffix(path, astdebt.ExtGo) || !IsPolyglotTargetFile(path) {
			return false
		}
		if raw, err := os.ReadFile(path); err == nil {
			ext := strings.ToLower(filepath.Ext(path))
			for _, line := range strings.Split(string(raw), "\n") {
				for _, spec := range extractLineImportSpecs(ext, line) {
					if matchesProhibitedBoundarySpec(spec, prohibited) {
						violations = append(violations, fmt.Sprintf("%s: imports %s", path, spec))
					}
				}
			}
		}
		return false
	})
	return violations
}

func extractLineImportSpecs(ext, line string) []string {
	if ext == astdebt.ExtPy {
		return extractPyLineImports(line)
	}
	if astdebt.IsJSFamilyExt(ext) {
		var out []string
		for _, m := range jsImportSpecRe.FindAllStringSubmatch(line, -1) {
			out = append(out, m[1])
		}
		return out
	}
	if re := singleImportRegexByExt[ext]; re != nil {
		if m := re.FindStringSubmatch(line); len(m) > 1 {
			return []string{strings.TrimSuffix(m[1], ".*")}
		}
	}
	return nil
}

func extractPyLineImports(line string) []string {
	if m := pyFromImportSpecRe.FindStringSubmatch(line); len(m) > 1 {
		return []string{strings.TrimSpace(m[1])}
	}
	var out []string
	if m := pyImportSpecRe.FindStringSubmatch(line); len(m) > 1 {
		for _, part := range strings.Split(m[1], ",") {
			if fields := strings.Fields(strings.TrimSpace(part)); len(fields) > 0 {
				out = append(out, fields[0])
			}
		}
	}
	return out
}

func matchesProhibitedBoundarySpec(spec string, prohibited []string) bool {
	clean := strings.TrimPrefix(strings.TrimSpace(spec), "./")
	return slices.ContainsFunc(prohibited, func(p string) bool {
		return spec == p || clean == p || strings.HasPrefix(spec, p+"/") || strings.HasPrefix(clean, p+"/") || strings.HasPrefix(spec, p+".") || strings.HasPrefix(spec, p+"::")
	})
}

// FindUnimportedPolyglotModules returns unreferenced internal polyglot module paths under root.
func FindUnimportedPolyglotModules(ctx *vscope.VerifyContext, root string) []string {
	cssOrphans := findUnreferencedStylesheets(ctx, root)
	scanRoot := resolvePolyglotDeadCodeRoot(ctx, root)
	if scanRoot == "" || !walkWorkspaceMatch(scanRoot, func(path string, _ fs.DirEntry) bool {
		return strings.ToLower(filepath.Ext(path)) != astdebt.ExtGo && IsPolyglotTargetFile(path) && entrypointRootStems[strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))]
	}) {
		return cssOrphans
	}
	candidates := make(map[string]string)
	walkWorkspaceMatch(scanRoot, func(path string, _ fs.DirEntry) bool {
		recordOrphanPolyglotCandidate(ctx, root, path, candidates)
		return false
	})
	if len(candidates) == 0 {
		return cssOrphans
	}
	unreferenced := make(map[string]bool, len(candidates)+len(cssOrphans))
	for rel := range candidates {
		unreferenced[rel] = true
	}
	walkWorkspaceMatch(root, func(path string, _ fs.DirEntry) bool {
		if vscope.IsSupportedPolyglotSourceFile(path) {
			if raw, err := os.ReadFile(path); err == nil {
				relSlash := RelativeOrFullPath(root, path)
				text := string(raw)
				for ownerRel, stem := range candidates {
					if unreferenced[ownerRel] && relSlash != ownerRel && strings.Contains(text, stem) {
						delete(unreferenced, ownerRel)
					}
				}
			}
		}
		return len(unreferenced) == 0
	})
	return mergeUniqueSorted(SortedSetKeys(unreferenced), cssOrphans)
}

func resolvePolyglotDeadCodeRoot(ctx *vscope.VerifyContext, root string) string {
	if subSrc := filepath.Join(root, "substrate", "src"); vscope.DirExists(subSrc) {
		return subSrc
	}
	if plainSrc := filepath.Join(root, "src"); !vscope.IsBrownfieldRatchetActive(ctx) && vscope.DirExists(plainSrc) {
		return plainSrc
	}
	return ""
}

func recordOrphanPolyglotCandidate(ctx *vscope.VerifyContext, root, path string, candidates map[string]string) {
	ext := strings.ToLower(filepath.Ext(path))
	if !orphanEligibleExts[ext] || !IsPolyglotTargetFile(path) || isPolyglotEntrypointOrFrameworkFile(path, ext) {
		return
	}
	if vscope.IsBrownfieldRatchetActive(ctx) {
		if _, existed := LoadBaselineFileBytes(ctx, root, path); existed {
			return
		}
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if len(stem) >= 3 && !workspace.IsBarrelOrEntryStem(stem) && !orphanExtraIgnoredStems[stem] {
		candidates[RelativeOrFullPath(root, path)] = stem
	}
}

func isPolyglotEntrypointOrFrameworkFile(path, ext string) bool {
	slash := "/" + filepath.ToSlash(path)
	base := filepath.Base(path)
	if strings.HasPrefix(base, "+") || strings.Contains(base, ".config.") {
		return true
	}
	for _, dirToken := range orphanFrameworkDirs {
		if strings.Contains(slash, dirToken) {
			return true
		}
	}
	if ext == astdebt.ExtPy || ext == astdebt.ExtRB {
		if raw, err := os.ReadFile(path); err == nil && strings.Contains(string(raw), "__main__") {
			return true
		}
	}
	return false
}

// EvaluatePackageFanOutViolations enforces MaxPackageFiles and MaxPackageLOC per directory with brownfield ratcheting (@intent polyglot_ast_gate_spec.md #Thresholds).
func EvaluatePackageFanOutViolations(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric, thresh astdebt.Thresholds) []string {
	maxFiles := thresh.MaxPackageFiles
	maxPkgLOC := thresh.MaxPackageLOC
	if maxFiles <= 0 {
		maxFiles = astdebt.DefaultThresholds().MaxPackageFiles
	}
	if maxPkgLOC <= 0 {
		maxPkgLOC = astdebt.DefaultThresholds().MaxPackageLOC
	}
	seen := make(map[string]bool, len(metrics))
	for _, m := range metrics {
		seen[filepath.ToSlash(filepath.Dir(m.Name))] = true
	}
	var violations []string
	for _, relDir := range SortedSetKeys(seen) {
		if v := evaluateSingleDirFanOut(ctx, root, relDir, maxFiles); v != "" {
			violations = append(violations, v)
		}
		if v := evaluateSingleDirPackageLOC(ctx, root, relDir, maxPkgLOC); v != "" {
			violations = append(violations, v)
		}
	}
	for _, m := range metrics {
		if v := EvaluateNetNewMicroFileViolation(ctx, root, filepath.Join(root, m.Name), maxFiles, thresh.MaxFileLOC, m.LOC); v != "" {
			violations = append(violations, v)
		}
	}
	violations = append(violations, evaluateStylesheetLOCViolations(ctx, root)...)
	return violations
}

func isDirRatchetActive(ctx *vscope.VerifyContext, root string) bool {
	return vscope.IsBrownfieldRatchetActive(ctx) || (ctx != nil && !ctx.Strict && !ctx.AllFiles && vscope.IsWorktreeContext(ctx, root))
}

func listBaselineDirSourceNames(
	ctx *vscope.VerifyContext,
	fallbackRoot string,
	absDir string,
) (string, string, string, []string, bool) {
	gitRoot, baseRef, relSlash, ok := resolveBaselineGitRel(ctx, fallbackRoot, absDir)
	if !ok {
		return "", "", "", nil, false
	}
	treeSpec := baseRef
	if relSlash != "." {
		treeSpec = baseRef + ":" + relSlash
	}
	out, lErr := workspace.RunSafeGit(gitRoot, "ls-tree", "--name-only", treeSpec)
	if lErr != nil {
		return "", "", "", nil, false
	}
	var names []string
	for _, name := range NonEmptyLines(string(out)) {
		if IsPolyglotTargetFile(filepath.Join(absDir, name)) {
			names = append(names, name)
		}
	}
	return gitRoot, baseRef, relSlash, names, true
}

func evaluateSingleDirFanOut(ctx *vscope.VerifyContext, root, relDir string, maxFiles int) string {
	absDir := filepath.Join(root, filepath.FromSlash(relDir))
	curCount := countDirNonTestSourceFiles(absDir)
	if curCount <= maxFiles {
		return ""
	}
	if isDirRatchetActive(ctx, root) {
		if _, _, _, names, ok := listBaselineDirSourceNames(ctx, root, absDir); ok {
			if ceil := MaxInt(maxFiles, len(names)); curCount <= ceil {
				return ""
			} else {
				return fmt.Sprintf("%s has %d non-test source files (exceeds brownfield ceiling %d, max %d) -> [1-TURN RECIPE: extract >=%d cohesive file(s) from %s into a sub-package]", relDir, curCount, ceil, maxFiles, curCount-ceil, relDir)
			}
		}
	}
	return fmt.Sprintf("%s has %d non-test source files (exceeds max %d) -> [1-TURN RECIPE: extract >=%d cohesive file(s) from %s into focused sub-packages]", relDir, curCount, maxFiles, curCount-maxFiles, relDir)
}

func countDirNonTestSourceFiles(absDir string) int {
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && IsPolyglotTargetFile(filepath.Join(absDir, e.Name())) {
			count++
		}
	}
	return count
}

// EvaluateNetNewMicroFileViolation flags net-new micro-files in crowded packages when a sibling can absorb them.
func EvaluateNetNewMicroFileViolation(ctx *vscope.VerifyContext, root, absPath string, maxFiles, maxFileLOC, fileLOC int) string {
	if maxFiles <= 0 {
		maxFiles = astdebt.DefaultThresholds().MaxPackageFiles
	}
	if maxFiles < 10 || fileLOC <= 0 || fileLOC >= maxSatelliteMicroFileLOC || !isNetNewMicroFileCandidate(ctx, root, absPath) {
		return ""
	}
	curCount := countDirNonTestSourceFiles(filepath.Dir(absPath))
	if curCount < (maxFiles*65+99)/100 {
		return ""
	}
	bestName, bestLOC := findSmallestReceptiveSibling(absPath, maxFileLOC, fileLOC)
	if bestName == "" {
		return ""
	}
	relSlash := RelativeOrFullPath(root, absPath)
	return fmt.Sprintf("%s (%d LOC) is a net-new micro-file fragment in high-fanout package %s (%d/%d files) -> [1-TURN RECIPE: fold %s into cohesive sibling %s (%d LOC) or extract a sub-package (Law 6)]", relSlash, fileLOC, filepath.ToSlash(filepath.Dir(relSlash)), curCount, maxFiles, filepath.Base(absPath), bestName, bestLOC)
}

func isNetNewMicroFileCandidate(ctx *vscope.VerifyContext, root, absPath string) bool {
	if ctx != nil && (ctx.AllFiles || ctx.IsBaseline || IsUpstreamSurgicalRatchet(ctx)) {
		return false
	}
	ext := filepath.Ext(absPath)
	base := strings.ToLower(filepath.Base(absPath))
	stem := strings.TrimSuffix(base, strings.ToLower(ext))
	if strings.EqualFold(ext, astdebt.ExtSvelte) || workspace.IsBarrelOrEntryStem(stem) || base == "doc.go" || base == "errors.go" || receptiveSiblingLOC(absPath) == 0 {
		return false
	}
	if _, _, _, ok := resolveBaselineGitRel(ctx, root, absPath); !ok {
		return false
	}
	_, existed := LoadBaselineFileBytes(ctx, root, absPath)
	return !existed
}

func hasLeadingGoBuildTag(raw []byte) bool {
	for _, line := range strings.Split(string(raw), "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "//go:build ") || strings.HasPrefix(t, "// +build ") {
			return true
		} else if t != "" && !strings.HasPrefix(t, "//") && !strings.HasPrefix(t, "/*") {
			return false
		}
	}
	return false
}

func findSmallestReceptiveSibling(absPath string, maxFileLOC, fileLOC int) (string, int) {
	dir := filepath.Dir(absPath)
	targetBase := filepath.Base(absPath)
	targetExt := filepath.Ext(absPath)
	entries, err := os.ReadDir(dir)
	if err != nil || maxFileLOC <= 15 {
		return "", 0
	}
	bestName, bestLOC := "", 0
	for _, e := range entries {
		if !e.IsDir() && e.Name() != targetBase && strings.EqualFold(filepath.Ext(e.Name()), targetExt) {
			if sibLOC := receptiveSiblingLOC(filepath.Join(dir, e.Name())); sibLOC > 0 && sibLOC+fileLOC <= maxFileLOC-15 && (bestName == "" || sibLOC < bestLOC) {
				bestName = e.Name()
				bestLOC = sibLOC
			}
		}
	}
	return bestName, bestLOC
}

func receptiveSiblingLOC(sibAbs string) int {
	if !IsPolyglotTargetFile(sibAbs) {
		return 0
	}
	if raw, err := os.ReadFile(sibAbs); err == nil && (!strings.EqualFold(filepath.Ext(sibAbs), astdebt.ExtGo) || !hasLeadingGoBuildTag(raw)) {
		return CountBytesLines(raw)
	}
	return 0
}
