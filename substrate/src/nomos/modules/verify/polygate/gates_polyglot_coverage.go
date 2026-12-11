package polygate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// ProbeIDCoverage identifies the canonical statement coverage probe.
const ProbeIDCoverage = "coverage"

var coberturaLineRateRe = regexp.MustCompile(`line-rate=["']([0-9.]+)["']`)

const pySharedSuitePrelude = `import importlib.util
import inspect
import io
import os
import sys
import unittest

def _is_py_test(name):
    return (name.startswith("test_") and name.endswith(".py")) or name.endswith("_test.py")

def _run_nomos_py_suite(root, targets, default_dirs, try_pytest, quiet, fail_code):
    if try_pytest:
        try:
            import pytest
            if pytest.main(["-q", "--tb=no", "-p", "no:cacheprovider"] + targets) != 0:
                sys.exit(fail_code)
            return
        except ImportError:
            pass
    loader = unittest.defaultTestLoader
    py_tests = []
    suite = unittest.TestSuite()
    if targets:
        for t in targets:
            full = t if os.path.isabs(t) else os.path.join(root, t)
            if os.path.isfile(full):
                py_tests.append(full)
                d, f = os.path.split(full)
                suite.addTests(loader.discover(d, pattern=f))
            elif os.path.isdir(full):
                for dp, _, fn in sorted(os.walk(full)):
                    for f in sorted(fn):
                        if _is_py_test(f):
                            py_tests.append(os.path.join(dp, f))
                            suite.addTests(loader.discover(dp, pattern=f))
            else:
                suite.addTests(loader.loadTestsFromName(t))
    else:
        starts = [os.path.join(root, d) for d in default_dirs if os.path.isdir(os.path.join(root, d))]
        if not starts:
            starts = [root]
        for start in starts:
            for dp, dn, fn in sorted(os.walk(start)):
                dn[:] = [d for d in dn if not d.startswith(".") and d not in ("venv", ".venv", "node_modules", "__pycache__")]
                for f in sorted(fn):
                    if _is_py_test(f):
                        py_tests.append(os.path.join(dp, f))
            top = root if (start == root or os.path.isfile(os.path.join(start, "__init__.py"))) else None
            suite.addTests(loader.discover(start, pattern="test*.py", top_level_dir=top))
    runner = unittest.TextTestRunner(stream=io.StringIO()) if quiet else unittest.TextTestRunner(verbosity=0)
    res = runner.run(suite)
    if not res.wasSuccessful():
        sys.exit(fail_code)
    if res.testsRun > 0 or not py_tests:
        return
    ran = 0
    for idx, tp in enumerate(py_tests):
        spec = importlib.util.spec_from_file_location("_nomos_t_" + str(idx), tp)
        if spec is None or spec.loader is None:
            continue
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        for name, obj in inspect.getmembers(mod, inspect.isfunction):
            if name.startswith("test_") and getattr(obj, "__module__", "") == mod.__name__ and len(inspect.signature(obj).parameters) == 0:
                obj()
                ran += 1
    if ran == 0:
        sys.stderr.write("0 unittest.TestCase or zero-arg test_*() tests discovered (pytest not installed)\n")
        sys.exit(fail_code)
`

const pyStdlibTraceRunner = pySharedSuitePrelude + `
import trace

root = os.path.realpath(sys.argv[1])
targets = sys.argv[2:]
sys.path.insert(0, root)

def collect_exec_lines(code_obj, out):
    for _, _, ln in code_obj.co_lines():
        if ln and ln > 0:
            out.add(ln)
    for c in code_obj.co_consts:
        if hasattr(c, "co_lines"):
            collect_exec_lines(c, out)

env_files = [os.path.realpath(p) for p in os.environ.get("NOMOS_PY_TRACE_FILES", "").splitlines() if p.strip()]
if env_files:
    py_files = [p for p in env_files if os.path.isfile(p)]
else:
    py_files = []
    for dp, dn, fn in os.walk(root):
        dn[:] = [d for d in dn if not d.startswith(".") and d not in ("venv", ".venv", "node_modules", "tests", "test", "worktrees")]
        for f in fn:
            if f.endswith(".py") and not _is_py_test(f):
                py_files.append(os.path.realpath(os.path.join(dp, f)))

if not py_files or len(py_files) > 60:
    sys.exit(0)

default_dirs = ("tests", os.path.join(".tmp", "tests"), os.path.join(".tmp", "test"))
tracer = trace.Trace(count=1, trace=0)
tracer.runfunc(lambda: _run_nomos_py_suite(root, targets, default_dirs, True, True, 2))
norm_counts = {}
for (fn, ln), c in tracer.results().counts.items():
    if c > 0 and fn:
        k = (os.path.realpath(fn), ln)
        norm_counts[k] = norm_counts.get(k, 0) + c

tot, hit = 0, 0
for p in py_files:
    try:
        with open(p, "rb") as fh:
            co = compile(fh.read(), p, "exec")
        lines = set()
        collect_exec_lines(co, lines)
        for ln in lines:
            tot += 1
            if norm_counts.get((p, ln), 0) > 0:
                hit += 1
    except Exception:
        pass

if tot > 0:
    print("NOMOS_PY_COV:{:.2f}".format((hit * 100.0) / tot))
`

func coverageGateResult(gateName string, passed bool, msg, remedy string) *vscope.GateResult {
	return &vscope.GateResult{
		GateName: gateName, ProbeID: ProbeIDCoverage, Law: 2, Ring: ringDynamic,
		Passed: passed, Message: msg, Remedy: remedy,
	}
}

// EvaluatePolyglotCoverageGate measures polyglot statement coverage, test breadth, and boundary mutants.
func EvaluatePolyglotCoverageGate(gateName string, ctx *vscope.VerifyContext, root string) *vscope.GateResult {
	start := time.Now()
	pct, source, failMsg := measureWorkspacePolyglotCoverage(ctx, root)
	elapsed := time.Since(start)
	if failMsg != "" {
		return coverageGateResult(gateName, false, failMsg, "resolve failing polyglot unit tests before evaluating statement coverage")
	}
	if source == "" {
		return coverageGateResult(gateName, true, "no Go or polyglot coverage suite detected in scope", "")
	}
	effThreshold := resolveEffectivePolyglotCoverageThreshold(ctx, root, ResolveThresholds(ctx).MinCoverage, pct)
	if pct < effThreshold {
		return coverageGateResult(gateName, false, fmt.Sprintf("polyglot statement coverage %.1f%% (%s) is below minimum required %.1f%%", pct, source, effThreshold), resolvePolyglotCoverageRemedy(root, effThreshold))
	}
	if rigorRes := evaluatePolyglotTestRigor(ctx, root, source); rigorRes != nil {
		return rigorRes
	}
	if mutRes := evaluatePolyglotBoundaryMutants(ctx, root, source, elapsed); mutRes != nil {
		return mutRes
	}
	return coverageGateResult(gateName, true, fmt.Sprintf("polyglot statement coverage %.1f%% (%s) meets required threshold (>= %.1f%%)", pct, source, effThreshold), "")
}

func resolveEffectivePolyglotCoverageThreshold(ctx *vscope.VerifyContext, root string, configured, curPct float64) float64 {
	return resolveRatchetedCoverageFloor(ctx, root, configured, curPct, func() (float64, bool) {
		if ctx == nil || ctx.RepoRoot == "" || ctx.RepoRoot == root {
			return 0, false
		}
		basePct, src, fail := measureWorkspacePolyglotCoverage(&vscope.VerifyContext{RepoRoot: ctx.RepoRoot, IsBaseline: true}, ctx.RepoRoot)
		return basePct, fail == "" && src != ""
	})
}

func measureWorkspacePolyglotCoverage(ctx *vscope.VerifyContext, root string) (float64, string, string) {
	if pct, label, ok := discoverCoverageArtifact(root); ok {
		return pct, label, ""
	}
	if ResolveEffectiveCoverageMode(ctx) == config.CoverageModeArtifact {
		return 0, "", ""
	}
	return runLivePolyglotCoverageProbes(ctx, root)
}

func discoverCoverageArtifact(root string) (float64, string, bool) {
	xmlPaths := append([]string{
		filepath.Join(root, "coverage.xml"), filepath.Join(root, "cobertura.xml"),
		filepath.Join(root, astdebt.DirCoverage, "cobertura-coverage.xml"),
		filepath.Join(root, "target", "site", "jacoco", "jacoco.xml"),
		filepath.Join(root, "build", "reports", "jacoco", astdebt.DirTest, "jacocoTestReport.xml"),
	}, findTestResultsCobertura(filepath.Join(root, "TestResults"))...)

	for _, s := range []struct {
		label string
		paths []string
		parse func([]byte) (float64, bool)
	}{
		{"LCOV", []string{filepath.Join(root, astdebt.DirCoverage, "lcov.info"), filepath.Join(root, "lcov.info"), filepath.Join(root, "target", "llvm-cov-target", "lcov.info")}, ParseLCOVCoverage},
		{"Cobertura/XML", xmlPaths, ParseCoberturaCoverage},
		{"SimpleCov", []string{filepath.Join(root, astdebt.DirCoverage, ".resultset.json")}, ParseSimpleCovCoverage},
	} {
		for _, p := range s.paths {
			if data, err := os.ReadFile(p); err == nil {
				if pct, ok := s.parse(data); ok {
					return pct, s.label, true
				}
			}
		}
	}
	return 0, "", false
}

// ParseLCOVCoverage parses LCOV (LF:/LH:) line coverage records and returns percentage (0..100).
func ParseLCOVCoverage(content []byte) (float64, bool) {
	var totalLF, totalLH int
	for _, line := range NonEmptyLines(string(content)) {
		if strings.HasPrefix(line, "LF:") {
			if v, err := strconv.Atoi(strings.TrimPrefix(line, "LF:")); err == nil {
				totalLF += v
			}
		} else if strings.HasPrefix(line, "LH:") {
			if v, err := strconv.Atoi(strings.TrimPrefix(line, "LH:")); err == nil {
				totalLH += v
			}
		}
	}
	if totalLF <= 0 {
		return 0, false
	}
	return (float64(totalLH) * 100.0) / float64(totalLF), true
}

// ParseCoberturaCoverage parses Cobertura/JaCoCo XML line-rate attribute and returns percentage (0..100).
func ParseCoberturaCoverage(content []byte) (float64, bool) {
	m := coberturaLineRateRe.FindSubmatch(content)
	if len(m) < 2 {
		return 0, false
	}
	rate, err := strconv.ParseFloat(string(m[1]), 64)
	if err != nil || rate < 0 {
		return 0, false
	}
	if rate <= 1.0 {
		return rate * 100.0, true
	}
	return rate, true
}

// ParseSimpleCovCoverage parses Ruby SimpleCov .resultset.json line arrays into coverage percentage (0..100).
// @intent nomos_intent_traceability_spec.md #CoverageGate
func ParseSimpleCovCoverage(content []byte) (float64, bool) {
	var raw map[string]struct {
		Coverage map[string]struct {
			Lines []*int `json:"lines"`
		} `json:"coverage"`
	}
	if json.Unmarshal(content, &raw) != nil {
		return 0, false
	}
	var relevant, covered int
	for _, suite := range raw {
		for _, fileCov := range suite.Coverage {
			for _, hits := range fileCov.Lines {
				if hits != nil {
					relevant++
					if *hits > 0 {
						covered++
					}
				}
			}
		}
	}
	if relevant == 0 {
		return 0, false
	}
	return (float64(covered) * 100.0) / float64(relevant), true
}

func runPythonStdlibCoverage(ctx *vscope.VerifyContext, root string) (float64, string, string) {
	pyBin, err := ResolvePythonBinary(root, "python3")
	if err != nil {
		return 0, "", ""
	}
	targets, shouldRun := ResolveScopedPytestTargets(ctx, root)
	if !shouldRun {
		return 100.0, "Python(diff-scoped skip)", ""
	}
	cmdCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	env := []string{EnvPyNoBytecodeKV}
	if scoped := resolveScopedPythonCoverageFiles(ctx, root); len(scoped) > 0 {
		env = append(env, "NOMOS_PY_TRACE_FILES="+strings.Join(scoped, "\n"))
	}
	out, runErr := newToolchainCmd(cmdCtx, root, pyBin, append([]string{"-B", "-c", pyStdlibTraceRunner, root}, targets...), env...).CombinedOutput()
	outStr := string(out)
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok && exitErr.ExitCode() == 2 {
			return 0, "", "Python coverage test execution failed: " + TruncateToolchainOutput(outStr)
		}
		return 0, "", ""
	}
	if val, ok := parseTaggedCoverageLine(outStr, "NOMOS_PY_COV:"); ok {
		return val, "Python(trace)", ""
	}
	return 0, "", ""
}

func resolveScopedPythonCoverageFiles(ctx *vscope.VerifyContext, root string) []string {
	if !vscope.HasGitMetadata(root) && (ctx == nil || !vscope.HasGitMetadata(ctx.RepoRoot)) {
		return nil
	}
	var out []string
	for _, rel := range vscope.GetModifiedFilesInScope(ctx, root) {
		if isEligiblePyCoverageFile(rel) {
			if absPath, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(rel))); err == nil && vscope.FileExists(absPath) {
				out = append(out, absPath)
			}
		}
	}
	if len(out) == 0 || len(out) > 60 {
		return nil
	}
	sort.Strings(out)
	return out
}

func isEligiblePyCoverageFile(rel string) bool {
	if !strings.EqualFold(filepath.Ext(rel), astdebt.ExtPy) || isPolyglotTestFilePath(rel) {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(rel)), "/") {
		if part != "" && part != "." && (strings.HasPrefix(part, ".") || workspace.IsIgnoredScanDir(part)) {
			return false
		}
	}
	return true
}
