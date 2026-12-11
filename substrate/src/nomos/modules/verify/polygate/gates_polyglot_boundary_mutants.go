package polygate

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	ringDynamic                    = "dynamic"
	maxBoundaryMutantProbes        = 6
	maxBoundaryBaselineElapsed     = 1500 * time.Millisecond
	boundaryMutantExecTimeout      = 1500 * time.Millisecond
	minBoundaryMutantProdLOC       = 80
	maxBoundaryMutantProdLOC       = 2500
	maxBoundaryMutantImplFiles     = 16
	minBoundarySurvivingToFailGate = 2
)

const pyFastBoundaryRunner = pySharedSuitePrelude + `
root = os.path.realpath(sys.argv[1])
sys.path.insert(0, root)
_run_nomos_py_suite(root, sys.argv[2:], (), True, True, 2)
`

type boundaryMutantSite struct {
	relPath   string
	lineNum   int
	offset    int
	origOp    string
	mutOp     string
	origBytes []byte
}

func evaluatePolyglotBoundaryMutants(ctx *vscope.VerifyContext, root, source string, baselineElapsed time.Duration) *vscope.GateResult {
	if !shouldRunBoundaryMutantSpotCheck(ctx, root, source, baselineElapsed) {
		return nil
	}
	implFiles, prodLOC := collectRigorImplFilesAndLOC(ctx, root)
	if prodLOC < minBoundaryMutantProdLOC || prodLOC > maxBoundaryMutantProdLOC || len(implFiles) == 0 || len(implFiles) > maxBoundaryMutantImplFiles {
		return nil
	}
	sites := selectRelationalBoundarySites(root, implFiles, maxBoundaryMutantProbes)
	if len(sites) == 0 {
		return nil
	}
	survivors := probeBoundaryMutantsIsolated(ctx, root, source, sites)
	if len(survivors) >= minBoundarySurvivingToFailGate {
		return coverageGateResult("Statement Coverage Invariant (Law 2)", false,
			fmt.Sprintf("boundary-mutant spot-check failed (%d/%d relational boundary flips survived: %s)", len(survivors), len(sites), strings.Join(survivors, ", ")),
			"verify exact <= vs < inclusivity against the specification and add explicit boundary test cases in .tmp/tests/")
	}
	return nil
}

func shouldRunBoundaryMutantSpotCheck(ctx *vscope.VerifyContext, root, source string, elapsed time.Duration) bool {
	if elapsed <= 0 || elapsed >= maxBoundaryBaselineElapsed || ctx == nil || ctx.IsBaseline {
		return false
	}
	return (strings.HasPrefix(source, "Python") || strings.HasPrefix(source, "JavaScript") || strings.HasPrefix(source, "Ruby")) && hasZeroBaselineTrackedTests(root)
}

func selectRelationalBoundarySites(root string, absFiles []string, limit int) []boundaryMutantSite {
	var strong, weak []boundaryMutantSite
	for _, abs := range absFiles {
		rel, rErr := filepath.Rel(root, abs)
		data, err := os.ReadFile(abs)
		if rErr != nil || err != nil || len(data) == 0 {
			continue
		}
		lineStart := 0
		for lineNum, raw := range strings.Split(string(data), "\n") {
			if isCandidateBoundaryLine(raw) {
				s1, s2 := findAllBoundaryOpsInLine(filepath.ToSlash(rel), lineNum+1, lineStart, raw, data)
				strong = append(strong, s1...)
				weak = append(weak, s2...)
			}
			lineStart += len(raw) + 1
		}
	}
	out := append(strong, weak...)
	if len(out) > limit {
		return out[:limit]
	}
	return out
}

func isCandidateBoundaryLine(raw string) bool {
	t := strings.TrimSpace(raw)
	if t == "" || isCommentHeaderPrefix(t) {
		return false
	}
	for _, pref := range []string{"if ", "if(", "elif ", "return ", "while "} {
		if strings.HasPrefix(t, pref) {
			return true
		}
	}
	return strings.Contains(t, " if ") || strings.Contains(t, " = ")
}

func findAllBoundaryOpsInLine(relPath string, lineNum, lineStart int, raw string, fullData []byte) ([]boundaryMutantSite, []boundaryMutantSite) {
	type opPair struct {
		orig, mut string
		strong    bool
	}
	pairs := []opPair{{" <= ", " < ", true}, {" >= ", " > ", true}, {" < ", " <= ", false}, {" > ", " >= ", false}}
	quoteSafe := stripQuotedSpansKeepLen(raw)
	var strong, weak []boundaryMutantSite
	for pos := 0; pos < len(quoteSafe); {
		bestIdx, bestPair := -1, opPair{}
		for _, p := range pairs {
			if idx := strings.Index(quoteSafe[pos:], p.orig); idx >= 0 && (bestIdx < 0 || idx < bestIdx) {
				bestIdx, bestPair = idx, p
			}
		}
		if bestIdx < 0 {
			break
		}
		site := boundaryMutantSite{relPath: relPath, lineNum: lineNum, offset: lineStart + pos + bestIdx, origOp: bestPair.orig, mutOp: bestPair.mut, origBytes: fullData}
		if bestPair.strong {
			strong = append(strong, site)
		} else {
			weak = append(weak, site)
		}
		pos += bestIdx + len(bestPair.orig)
	}
	return strong, weak
}

func isInlineCommentStart(b []byte, i int) bool {
	if b[i] == '/' && i+1 < len(b) && b[i+1] == '/' {
		return true
	}
	return b[i] == '#' && (i == 0 || b[i-1] == ' ' || b[i-1] == '\t')
}

func stripQuotedSpansKeepLen(s string) string {
	b := []byte(s)
	quote, escaped := byte(0), false
	for i := 0; i < len(b); i++ {
		if escaped {
			b[i], escaped = ' ', false
			continue
		}
		if quote != 0 {
			if b[i] == '\\' {
				escaped = true
			} else if b[i] == quote {
				quote = 0
			}
			b[i] = ' '
			continue
		}
		if isInlineCommentStart(b, i) {
			for j := i; j < len(b); j++ {
				b[j] = ' '
			}
			break
		}
		if b[i] == '\'' || b[i] == '"' {
			quote, b[i] = b[i], ' '
		}
	}
	return string(b)
}

func withTempDir[T any](prefix string, fn func(string) T) (T, bool) {
	var zero T
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return zero, false
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			return
		}
	}()
	return fn(dir), true
}

func probeBoundaryMutantsIsolated(ctx *vscope.VerifyContext, root, source string, sites []boundaryMutantSite) []string {
	survivors, ran := withTempDir("nomos-bmut-*", func(tmpRoot string) []string {
		if filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			return copyMutantEntry(root, tmpRoot, path, d, err)
		}) != nil {
			return nil
		}
		var out []string
		for _, site := range sites {
			if runSingleMutantCheck(ctx, root, tmpRoot, source, site) {
				out = append(out, fmt.Sprintf("%s:%d (%s -> %s)", site.relPath, site.lineNum, strings.TrimSpace(site.origOp), strings.TrimSpace(site.mutOp)))
			}
		}
		return out
	})
	if !ran {
		return nil
	}
	return survivors
}

func runSingleMutantCheck(ctx *vscope.VerifyContext, origRoot, tmpRoot, source string, site boundaryMutantSite) bool {
	if site.offset < 0 || site.offset+len(site.origOp) > len(site.origBytes) {
		return false
	}
	target := filepath.Join(tmpRoot, filepath.FromSlash(site.relPath))
	mutated := append(append(append([]byte(nil), site.origBytes[:site.offset]...), site.mutOp...), site.origBytes[site.offset+len(site.origOp):]...)
	if os.WriteFile(target, mutated, 0644) != nil {
		return false
	}
	defer func() {
		if wErr := os.WriteFile(target, site.origBytes, 0644); wErr != nil {
			return
		}
	}()
	cmdCtx, cancel := context.WithTimeout(context.Background(), boundaryMutantExecTimeout)
	defer cancel()
	cmd := buildFastMutantTestCmd(cmdCtx, ctx, origRoot, tmpRoot, source)
	return cmd != nil && cmd.Run() == nil
}

func buildFastMutantTestCmd(cmdCtx context.Context, ctx *vscope.VerifyContext, origRoot, tmpRoot, source string) *exec.Cmd {
	switch {
	case strings.HasPrefix(source, "Python"):
		pyBin, err := ResolvePythonBinary(origRoot, "python3")
		targets, shouldRun := ResolveScopedPytestTargets(ctx, tmpRoot)
		if err != nil || !shouldRun {
			return nil
		}
		return newToolchainCmd(cmdCtx, tmpRoot, pyBin, append([]string{"-B", "-c", pyFastBoundaryRunner, tmpRoot}, targets...), EnvPyNoBytecodeKV, "PYTHONPATH="+tmpRoot)
	case strings.HasPrefix(source, "JavaScript"):
		bin, args, ok := ResolveJSTestCommand(tmpRoot, CollectJSTestFiles(tmpRoot))
		if !ok {
			return nil
		}
		return newToolchainCmd(cmdCtx, tmpRoot, bin, args, "CI=true")
	case strings.HasPrefix(source, "Ruby"):
		rubyBin, testFiles := firstAvailableBinary("ruby"), collectRubyUnitTestFiles(tmpRoot)
		if rubyBin == "" || len(testFiles) == 0 {
			return nil
		}
		return newToolchainCmd(cmdCtx, tmpRoot, rubyBin, append([]string{"-I" + tmpRoot, "-e", "ARGV.each { |f| load File.expand_path(f) }"}, testFiles...))
	default:
		return nil
	}
}

func isMutantCopyAllowedFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return rigorImplExts[ext] || isPolyglotTestFilePath(name) || ext == ".json" || ext == ".yaml" || ext == ".yml" || ext == ".toml" || ext == ".txt"
}

func isSkippedMutantCopyDir(srcRoot, path, name string) bool {
	if path == srcRoot || name == constants.DirTmp {
		return false
	}
	return name == constants.DirNomosHome || workspace.IsIgnoredScanDir(name) || workspace.IsDefaultIntermediateDir(name)
}

func copyMutantEntry(srcRoot, dstRoot, path string, d fs.DirEntry, err error) error {
	if err != nil || d == nil {
		return nil
	}
	if d.IsDir() {
		if isSkippedMutantCopyDir(srcRoot, path, d.Name()) {
			return filepath.SkipDir
		}
		return nil
	}
	if !isMutantCopyAllowedFile(d.Name()) {
		return nil
	}
	rel, rErr := filepath.Rel(srcRoot, path)
	data, readErr := os.ReadFile(path)
	if rErr != nil || readErr != nil {
		return nil
	}
	dest := filepath.Join(dstRoot, rel)
	if mkErr := os.MkdirAll(filepath.Dir(dest), 0755); mkErr != nil {
		return mkErr
	}
	return os.WriteFile(dest, data, 0644)
}

// HasRustTests executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func HasRustTests(root string) bool {
	return vscope.DirExists(filepath.Join(root, "tests")) || walkWorkspaceMatch(root, func(path string, d fs.DirEntry) bool {
		return strings.HasSuffix(d.Name(), ".rs") && impact.HasInlineRustTestModule(path)
	})
}

// FindCSharpProjects executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func FindCSharpProjects(root string) ([]string, bool) {
	var projects []string
	hasTestSDK := false
	walkWorkspaceMatch(root, func(path string, d fs.DirEntry) bool {
		if strings.Count(RelativeOrFullPath(root, path), "/") > 3 {
			return false
		}
		if ext := strings.ToLower(filepath.Ext(d.Name())); ext == ".csproj" || ext == ".sln" {
			projects = append(projects, path)
			if ext == ".csproj" && hasCSharpTestSDK(path) {
				hasTestSDK = true
			}
		}
		return false
	})
	return projects, hasTestSDK
}

func hasCSharpTestSDK(csprojPath string) bool {
	data, err := os.ReadFile(csprojPath)
	if err != nil {
		return false
	}
	lower := strings.ToLower(string(data))
	return strings.Contains(lower, "microsoft.net.test.sdk") || strings.Contains(lower, "xunit") ||
		strings.Contains(lower, "nunit") || strings.Contains(lower, "mstest")
}

// evaluateSingleDirPackageLOC enforces MaxPackageLOC across non-test source files in relDir with brownfield ratcheting.
func evaluateSingleDirPackageLOC(ctx *vscope.VerifyContext, root, relDir string, maxPkgLOC int) string {
	absDir := filepath.Join(root, filepath.FromSlash(relDir))
	curLOC := sumDirNonTestSourceLOC(absDir)
	if curLOC <= maxPkgLOC {
		return ""
	}
	ratchet := vscope.IsBrownfieldRatchetActive(ctx) || (ctx != nil && !ctx.Strict && !ctx.AllFiles && vscope.IsWorktreeContext(ctx, root))
	if ratchet {
		if baseLOC, ok := sumBaselineDirSourceLOC(ctx, root, absDir); ok {
			ceil := MaxInt(maxPkgLOC, baseLOC)
			if curLOC <= ceil {
				return ""
			}
			return fmt.Sprintf("%s has %d non-test package LOC (exceeds brownfield ceiling %d, max %d) -> [1-TURN RECIPE: reduce >=%d LOC in %s via intra-package refactoring/deduplication rather than horizontal file sharding]",
				relDir, curLOC, ceil, maxPkgLOC, curLOC-ceil, relDir)
		}
	}
	return fmt.Sprintf("%s has %d non-test package LOC (exceeds max %d) -> [1-TURN RECIPE: reduce >=%d LOC in %s via intra-package refactoring/deduplication rather than horizontal file sharding]",
		relDir, curLOC, maxPkgLOC, curLOC-maxPkgLOC, relDir)
}

// sumDirNonTestSourceLOC sums line counts of non-test source files directly inside absDir.
func sumDirNonTestSourceLOC(absDir string) int {
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return 0
	}
	total := 0
	for _, e := range entries {
		full := filepath.Join(absDir, e.Name())
		if !e.IsDir() && IsPolyglotTargetFile(full) {
			if raw, rErr := os.ReadFile(full); rErr == nil {
				total += CountBytesLines(raw)
			}
		}
	}
	return total
}

// sumBaselineDirSourceLOC sums baseline git revision line counts of non-test source files in absDir.
func sumBaselineDirSourceLOC(ctx *vscope.VerifyContext, fallbackRoot, absDir string) (int, bool) {
	gitRoot, baseRef, relSlash, ok := resolveBaselineGitRel(ctx, fallbackRoot, absDir)
	if !ok {
		return 0, false
	}
	treeSpec := baseRef
	if relSlash != "." {
		treeSpec = baseRef + ":" + relSlash
	}
	out, err := workspace.RunSafeGit(gitRoot, "ls-tree", "--name-only", treeSpec)
	if err != nil {
		return 0, false
	}
	total := 0
	for _, name := range NonEmptyLines(string(out)) {
		if IsPolyglotTargetFile(filepath.Join(absDir, name)) {
			fileSpec := baseRef + ":" + name
			if relSlash != "." {
				fileSpec = baseRef + ":" + relSlash + "/" + name
			}
			if raw, sErr := workspace.RunSafeGit(gitRoot, "show", fileSpec); sErr == nil {
				total += CountBytesLines(raw)
			}
		}
	}
	return total, true
}
