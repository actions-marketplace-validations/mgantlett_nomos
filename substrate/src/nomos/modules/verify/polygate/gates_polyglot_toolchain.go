package polygate

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const pyUnittestRunnerScript = pySharedSuitePrelude + `
root = os.path.abspath(sys.argv[1])
targets = [os.path.relpath(t, root) if os.path.isabs(t) else t for t in sys.argv[2:]]
sys.path.insert(0, root)
default_dirs = ("tests", "test") if os.path.isdir(os.path.join(root, "tests")) else (("test",) if os.path.isdir(os.path.join(root, "test")) else ())
_run_nomos_py_suite(root, targets, default_dirs, False, False, 1)
`

var minitestSkipSummaryRe = regexp.MustCompile(`(?i)\b([1-9][0-9]*)\s+skips?\b`)
func verifyPythonToolchainCtx(cmdCtx context.Context, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	pyBin, err := ResolvePythonBinary(root, "python3")
	pyFiles := collectTargetFilesByExt(ctx, root, ".py")
	if err != nil || len(pyFiles) == 0 {
		return "", nil
	}
	pyCheck := "import sys\nfor p in sys.argv[1:]:\n    with open(p, 'rb') as f:\n        compile(f.read(), p, 'exec')\n"
	if _, fail := runBoundedToolchainCmd(cmdCtx, root, pyBin, append([]string{"-B", "-c", pyCheck}, pyFiles...), []string{EnvPyNoBytecodeKV}, "Python syntax compilation failed", "fix Python syntax errors (python3 -m py_compile)"); fail != nil {
		return "", fail
	}
	if !HasPythonTests(root) {
		return "Python(compile)", nil
	}
	targets, shouldRun := ResolveScopedPytestTargets(ctx, root)
	if !shouldRun {
		return "Python(compile)", nil
	}
	if pytestBin, pErr := ResolvePythonBinary(root, "pytest"); pErr == nil {
		args := append([]string{"-q", "--tb=short", "-p", "no:cacheprovider"}, targets...)
		_, fail := runBoundedToolchainCmd(cmdCtx, root, pytestBin, args, []string{EnvPyNoBytecodeKV, "PYTHONPATH=" + root}, "Python pytest suite failed", "resolve failing Python unit tests (pytest -q)")
		return "Python(compile+pytest)", fail
	}
	return RunPythonUnittestFallback(cmdCtx, pyBin, root, targets)
}
// RunPythonUnittestFallback executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func RunPythonUnittestFallback(cmdCtx context.Context, pyBin, root string, targets []string) (string, *vscope.GateResult) {
	_, fail := runBoundedToolchainCmd(cmdCtx, root, pyBin, append([]string{"-B", "-c", pyUnittestRunnerScript, root}, targets...), []string{EnvPyNoBytecodeKV}, "Python unittest suite failed", "resolve failing Python unit tests (python3 -m unittest)")
	return "Python(compile+unittest)", fail
}
func verifyRubyToolchain(ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	return runNamedToolchainSpec("Ruby", ctx, root)
}
func verifyRubyToolchainCtx(cmdCtx context.Context, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	rubyBin, rbFiles := firstAvailableBinary("ruby"), collectTargetFilesByExt(ctx, root, ".rb")
	if rubyBin == "" || len(rbFiles) == 0 {
		return "", nil
	}
	rbCheck := "ARGV.each { |p| RubyVM::InstructionSequence.compile_file(p) }"
	if _, fail := runBoundedToolchainCmd(cmdCtx, root, rubyBin, append([]string{"-e", rbCheck}, rbFiles...), nil, "Ruby syntax compilation failed", "fix Ruby syntax errors (ruby -c)"); fail != nil {
		return "", fail
	}
	if walkWorkspaceMatch(filepath.Join(root, astdebt.DirTest), func(_ string, d fs.DirEntry) bool { return strings.HasSuffix(d.Name(), "_test.rb") }) {
		if bin, mArgs, ok := resolveRubyMinitestCommand(root, rubyBin); ok {
			out, fail := runBoundedToolchainCmd(cmdCtx, root, bin, mArgs, []string{"RAILS_ENV=test"}, "Ruby Minitest suite failed", "resolve failing Minitest assertions (bin/rails test)")
			if fail != nil {
				return "", fail
			}
			if minitestSkipSummaryRe.MatchString(out) || strings.Contains(out, "\nSkipped:\n") {
				return "", ToolchainFailure("Ruby Minitest suite contains skipped tests", out, "implement or remove skipped Minitest cases (bin/rails test)")
			}
			return "Ruby(compile+minitest)", nil
		}
	}
	return "Ruby(compile)", nil
}
func resolveRubyMinitestCommand(root, rubyBin string) (string, []string, bool) {
	railsBinstub := filepath.Join(root, "bin", "rails")
	if fi, err := os.Stat(railsBinstub); err == nil && !fi.IsDir() {
		if fi.Mode().Perm()&0111 != 0 {
			return railsBinstub, []string{astdebt.DirTest}, true
		}
		return rubyBin, []string{filepath.Join("bin", "rails"), astdebt.DirTest}, true
	}
	if FileExistsInDir(root, "Rakefile") {
		if FileExistsInDir(root, "Gemfile") {
			if b := firstAvailableBinary("bundle"); b != "" {
				return b, []string{"exec", "rake", astdebt.DirTest}, true
			}
		}
		if r := firstAvailableBinary("rake"); r != "" {
			return r, []string{astdebt.DirTest}, true
		}
	}
	return "", nil, false
}
// VerifyJSAndTypeScriptToolchain executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func VerifyJSAndTypeScriptToolchain(ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	return runNamedToolchainSpec("TypeScript/JS", ctx, root)
}
func verifyJSToolchainCtx(cmdCtx context.Context, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	jsChecked, jsFail := verifyPureJSSyntax(cmdCtx, ctx, root)
	if jsFail != nil {
		return "", jsFail
	}
	tsChecked, tsFail := verifyTSCompiler(cmdCtx, root)
	if tsFail != nil {
		return "", tsFail
	}
	tested, testFail := runJSTestSuite(cmdCtx, root)
	if testFail != nil {
		return "", testFail
	}
	return formatJSToolchainLabel(tsChecked, jsChecked, tested), nil
}

func formatJSToolchainLabel(tsChecked, jsChecked, tested bool) string {
	switch {
	case tsChecked && tested:
		return "TypeScript(tsc+test)"
	case tsChecked:
		return "TypeScript(tsc)"
	case jsChecked && tested:
		return "JavaScript(node+test)"
	case tested:
		return "JavaScript(test)"
	case jsChecked:
		return "JavaScript(node)"
	}
	return ""
}
func verifyPureJSSyntax(cmdCtx context.Context, ctx *vscope.VerifyContext, root string) (bool, *vscope.GateResult) {
	nodeBin := firstAvailableBinary("node")
	if nodeBin == "" {
		return false, nil
	}
	var jsFiles []string
	for _, ext := range []string{astdebt.ExtJS, astdebt.ExtMJS, astdebt.ExtCJS} {
		jsFiles = append(jsFiles, collectTargetFilesByExt(ctx, root, ext)...)
	}
	checked := false
	for _, p := range impact.LimitSlice(jsFiles, 25) {
		data, rErr := os.ReadFile(p)
		if rErr != nil || (strings.Contains(string(data), "</") && (strings.Contains(string(data), "react") || strings.Contains(string(data), "jsx"))) {
			continue
		}
		if _, fail := runBoundedToolchainCmd(cmdCtx, root, nodeBin, []string{"--check", p}, nil, "JavaScript syntax check failed", "fix JavaScript syntax errors (node --check)"); fail != nil {
			return false, fail
		}
		checked = true
	}
	return checked, nil
}
func verifyTSCompiler(cmdCtx context.Context, root string) (bool, *vscope.GateResult) {
	tscBin := filepath.Join(root, "node_modules", ".bin", "tsc")
	if !FileExistsInDir(root, "tsconfig.json") || !vscope.FileExists(tscBin) {
		return false, nil
	}
	_, fail := runBoundedToolchainCmd(cmdCtx, root, tscBin, []string{"--noEmit"}, nil, "TypeScript typecheck failed", "resolve TypeScript compiler errors (tsc --noEmit)")
	return fail == nil, fail
}
func runJSTestSuite(cmdCtx context.Context, root string) (bool, *vscope.GateResult) {
	testFiles := CollectJSTestFiles(root)
	if len(testFiles) == 0 {
		return false, nil
	}
	bin, args, ok := ResolveJSTestCommand(root, testFiles)
	if !ok {
		return false, nil
	}
	_, fail := runBoundedToolchainCmd(cmdCtx, root, bin, args, []string{"CI=true"}, "JavaScript/TypeScript test suite failed", "resolve failing JS/TS unit tests")
	return fail == nil, fail
}
func verifyRustToolchainCtx(cmdCtx context.Context, _ *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	cargoBin := firstAvailableBinary("cargo")
	if cargoBin == "" || !FileExistsInDir(root, "Cargo.toml") {
		return "", nil
	}
	if HasRustTests(root) {
		_, fail := runBoundedToolchainCmd(cmdCtx, root, cargoBin, []string{astdebt.DirTest, "--no-fail-fast", "--quiet"}, nil, "Rust cargo test failed", "resolve failing Rust unit tests or borrow errors (cargo test)")
		return "Rust(cargo+test)", fail
	}
	_, fail := runBoundedToolchainCmd(cmdCtx, root, cargoBin, []string{"check", "--quiet"}, nil, "Rust cargo check failed", "resolve Rust borrow/type errors (cargo check)")
	return "Rust(cargo)", fail
}

func verifyCCppToolchain(root string) (string, *vscope.GateResult) {
	return runNamedToolchainSpec("C/C++", nil, root)
}

func verifyCCppBuildAndSyntax(cmdCtx context.Context, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	if FileExistsInDir(root, "CMakeLists.txt") {
		if label, fail, handled := runCMakeToolchain(cmdCtx, root); handled || fail != nil {
			return label, fail
		}
	}
	cFiles := collectTargetFilesByExt(ctx, root, astdebt.ExtC)
	var cppFiles []string
	for _, ext := range []string{astdebt.ExtCPP, astdebt.ExtCC, astdebt.ExtCXX} {
		cppFiles = append(cppFiles, collectTargetFilesByExt(ctx, root, ext)...)
	}
	checked := false
	for _, spec := range []struct {
		files []string
		bin   string
		flags []string
	}{{cFiles, firstAvailableBinary("cc", "gcc", "clang"), nil}, {cppFiles, firstAvailableBinary("c++", "g++", "clang++"), []string{"-std=c++17"}}} {
		if len(spec.files) > 0 && spec.bin != "" {
			if fail := runSyntaxCompiler(cmdCtx, spec.bin, spec.flags, root, spec.files); fail != nil {
				return "", fail
			}
			checked = true
		}
	}
	if checked {
		return "C/C++(syntax)", nil
	}
	return "", nil
}

func runCMakeToolchain(cmdCtx context.Context, root string) (string, *vscope.GateResult, bool) {
	cmakeBin := firstAvailableBinary("cmake")
	if cmakeBin == "" {
		return "", nil, false
	}
	rawCMake, rErr := os.ReadFile(filepath.Join(root, "CMakeLists.txt"))
	if rErr != nil || !strings.Contains(strings.ToLower(string(rawCMake)), "project(") {
		_, fail := runBoundedToolchainCmd(cmdCtx, root, cmakeBin, []string{"--version"}, nil, "C/C++ cmake probe failed", "verify CMakeLists.txt and cmake installation")
		return "C/C++(cmake)", fail, true
	}
	buildDir := filepath.Join(root, "build")
	if FileExistsInDir(buildDir, "CMakeCache.txt") {
		lbl, fail := executeCMakeBuildAndTest(cmdCtx, root, cmakeBin, buildDir)
		return lbl, fail, true
	}
	type cmakeRes struct {
		label string
		fail  *vscope.GateResult
	}
	res, ok := withTempDir("nomos-cmake-*", func(tmp string) cmakeRes {
		if _, fail := runBoundedToolchainCmd(cmdCtx, root, cmakeBin, []string{"-S", root, "-B", tmp}, nil, "C/C++ cmake configure failed", "fix CMakeLists.txt configuration errors"); fail != nil {
			return cmakeRes{fail: fail}
		}
		lbl, fail := executeCMakeBuildAndTest(cmdCtx, root, cmakeBin, tmp)
		return cmakeRes{label: lbl, fail: fail}
	})
	if !ok {
		return "", nil, false
	}
	return res.label, res.fail, true
}

func executeCMakeBuildAndTest(cmdCtx context.Context, root, cmakeBin, buildDir string) (string, *vscope.GateResult) {
	if _, fail := runBoundedToolchainCmd(cmdCtx, root, cmakeBin, []string{"--build", buildDir}, nil, "C/C++ cmake build failed", "resolve C/C++ compiler errors (cmake --build)"); fail != nil {
		return "", fail
	}
	if ctestBin := firstAvailableBinary("ctest"); FileExistsInDir(buildDir, "CTestTestfile.cmake") && ctestBin != "" {
		_, fail := runBoundedToolchainCmd(cmdCtx, root, ctestBin, []string{"--test-dir", buildDir, "--output-on-failure"}, nil, "C/C++ ctest suite failed", "resolve failing CTest unit tests (ctest --output-on-failure)")
		return "C/C++(cmake+ctest)", fail
	}
	return "C/C++(cmake+build)", nil
}
func runSyntaxCompiler(cmdCtx context.Context, bin string, extraFlags []string, root string, files []string) *vscope.GateResult {
	baseArgs := []string{"-fsyntax-only", "-I" + root}
	if incDir := filepath.Join(root, "include"); vscope.DirExists(incDir) {
		baseArgs = append(baseArgs, "-I"+incDir)
	}
	hasCMake := FileExistsInDir(root, "CMakeLists.txt")
	for _, f := range impact.LimitSlice(files, 20) {
		if shouldSkipBareSyntaxCheck(root, f, hasCMake) {
			continue
		}
		args := append(append(append([]string(nil), baseArgs...), "-I"+filepath.Dir(f)), append(extraFlags, f)...)
		if _, fail := runBoundedToolchainCmd(cmdCtx, root, bin, args, nil, "C/C++ syntax compilation failed", "fix C/C++ compiler syntax errors (-fsyntax-only)"); fail != nil {
			return fail
		}
	}
	return nil
}
func shouldSkipBareSyntaxCheck(root, filePath string, hasCMake bool) bool {
	if hasCMake {
		if rel, err := filepath.Rel(root, filePath); err == nil {
			for _, seg := range strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/") {
				if seg == "test" || seg == "tests" {
					return true
				}
			}
		}
	}
	raw, err := os.ReadFile(filePath)
	return err == nil && (strings.HasPrefix(string(raw), "module;") || strings.Contains(string(raw), "\nmodule;") || strings.Contains(string(raw), "\nexport module "))
}
func hasJVMRuntime() bool {
	if firstAvailableBinary("java") != "" {
		return true
	}
	jh := strings.TrimSpace(os.Getenv("JAVA_HOME"))
	if jh == "" {
		return false
	}
	binDir := filepath.Join(jh, "bin")
	return FileExistsInDir(binDir, "java") || FileExistsInDir(binDir, "java.exe")
}
func verifyJVMToolchain(root string) (string, *vscope.GateResult) {
	return runNamedToolchainSpec("JVM", nil, root)
}
func verifyJVMToolchainCtx(cmdCtx context.Context, _ *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	runTests := vscope.DirExists(filepath.Join(root, "src", astdebt.DirTest)) || walkWorkspaceMatch(root, func(_ string, d fs.DirEntry) bool {
		return strings.HasSuffix(d.Name(), "Test.java") || strings.HasSuffix(d.Name(), "Test.kt")
	})
	if FileExistsInDir(root, "build.gradle") || FileExistsInDir(root, "build.gradle.kts") {
		return runJVMBuildTool(cmdCtx, root, "gradle", "gradlew", "testClasses", "--quiet", runTests)
	}
	if FileExistsInDir(root, "pom.xml") {
		return runJVMBuildTool(cmdCtx, root, "maven", "mvnw", "test-compile", "-q", runTests)
	}
	return "", nil
}

func runJVMBuildTool(cmdCtx context.Context, root, name, wrapper, compileGoal, quietFlag string, runTests bool) (string, *vscope.GateResult) {
	if !hasJVMRuntime() {
		return "", nil
	}
	bin := filepath.Join(root, wrapper)
	if !vscope.FileExists(bin) {
		tool := name
		if name == "maven" {
			tool = "mvn"
		}
		if bin = firstAvailableBinary(tool); bin == "" {
			return "", nil
		}
	}
	goal, label := compileGoal, "JVM("+name+")"
	if runTests {
		goal, label = astdebt.DirTest, "JVM("+name+"+test)"
	}
	_, fail := runBoundedToolchainCmd(cmdCtx, root, bin, []string{goal, quietFlag}, nil, "JVM "+name+" "+goal+" failed", "resolve Java/Kotlin compiler or test errors")
	return label, fail
}

func verifyCSharpToolchain(root string) (string, *vscope.GateResult) {
	return runNamedToolchainSpec("C#", nil, root)
}

func verifyCSharpToolchainCtx(cmdCtx context.Context, _ *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	projects, hasTests := FindCSharpProjects(root)
	dotnetBin := firstAvailableBinary("dotnet")
	if len(projects) == 0 || dotnetBin == "" {
		return "", nil
	}
	subcmd, label := "build", "C#(dotnet)"
	if hasTests {
		subcmd, label = astdebt.DirTest, "C#(dotnet+test)"
	}
	_, fail := runBoundedToolchainCmd(cmdCtx, root, dotnetBin, []string{subcmd, "--nologo", "-v", "q"}, nil, "C# dotnet "+subcmd+" failed", "resolve C# compiler or unit test errors (dotnet "+subcmd+")")
	return label, fail
}
