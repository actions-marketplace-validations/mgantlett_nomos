package polygate

import (
	"context"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// HasRustTests executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func HasRustTests(root string) bool {
	if vscope.DirExists(filepath.Join(root, "tests")) {
		return true
	}
	found := false
	if walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || found {
			return nil
		}
		if d.IsDir() {
			if path != root && impact.IsSkippableSecurityDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".rs") && impact.HasInlineRustTestModule(path) {
			found = true
		}
		return nil
	}); walkErr != nil {
		return found
	}
	return found
}

func verifyCCppBuildAndSyntax(ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	cmdCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if FileExistsInDir(root, "CMakeLists.txt") {
		if label, fail, handled := runCMakeToolchain(cmdCtx, root); handled || fail != nil {
			return label, fail
		}
	}
	return verifyStandaloneCCppSyntax(cmdCtx, ctx, root)
}

func runCMakeToolchain(cmdCtx context.Context, root string) (string, *vscope.GateResult, bool) {
	cmakeBin, err := exec.LookPath("cmake")
	if err != nil {
		return "", nil, false
	}
	rawCMake, rErr := os.ReadFile(filepath.Join(root, "CMakeLists.txt"))
	if rErr != nil || !strings.Contains(strings.ToLower(string(rawCMake)), "project(") {
		cmd := exec.CommandContext(cmdCtx, cmakeBin, "--version")
		cmd.Dir = root
		if out, cErr := cmd.CombinedOutput(); cErr != nil {
			return "", ToolchainFailure("C/C++ cmake probe failed", string(out), "verify CMakeLists.txt and cmake installation"), true
		}
		return "C/C++(cmake)", nil, true
	}
	buildDir, cleanup := resolveCMakeBuildDir(root)
	if cleanup != nil {
		defer cleanup()
	}
	if !FileExistsInDir(buildDir, "CMakeCache.txt") {
		cfgCmd := exec.CommandContext(cmdCtx, cmakeBin, "-S", root, "-B", buildDir)
		cfgCmd.Env = SanitizedToolchainEnv(EnvToolchainGateKV)
		if out, cfgErr := cfgCmd.CombinedOutput(); cfgErr != nil {
			return "", ToolchainFailure("C/C++ cmake configure failed", string(out), "fix CMakeLists.txt configuration errors"), true
		}
	}
	bCmd := exec.CommandContext(cmdCtx, cmakeBin, "--build", buildDir)
	bCmd.Env = SanitizedToolchainEnv(EnvToolchainGateKV)
	if out, bErr := bCmd.CombinedOutput(); bErr != nil {
		return "", ToolchainFailure("C/C++ cmake build failed", string(out), "resolve C/C++ compiler errors (cmake --build)"), true
	}
	if FileExistsInDir(buildDir, "CTestTestfile.cmake") {
		if ctestBin, tErr := exec.LookPath("ctest"); tErr == nil {
			tCmd := exec.CommandContext(cmdCtx, ctestBin, "--test-dir", buildDir, "--output-on-failure")
			tCmd.Env = SanitizedToolchainEnv(EnvToolchainGateKV)
			if out, runErr := tCmd.CombinedOutput(); runErr != nil {
				return "", ToolchainFailure("C/C++ ctest suite failed", string(out), "resolve failing CTest unit tests (ctest --output-on-failure)"), true
			}
			return "C/C++(cmake+ctest)", nil, true
		}
	}
	return "C/C++(cmake+build)", nil, true
}

func resolveCMakeBuildDir(root string) (string, func()) {
	existing := filepath.Join(root, "build")
	if FileExistsInDir(existing, "CMakeCache.txt") {
		return existing, nil
	}
	tmp, err := os.MkdirTemp("", "nomos-cmake-*")
	if err != nil {
		return existing, nil
	}
	return tmp, func() {
		if rmErr := os.RemoveAll(tmp); rmErr != nil {
			return
		}
	}
}

func verifyStandaloneCCppSyntax(cmdCtx context.Context, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	cFiles := collectTargetFilesByExt(ctx, root, astdebt.ExtC)
	var cppFiles []string
	for _, ext := range []string{astdebt.ExtCPP, astdebt.ExtCC, astdebt.ExtCXX} {
		cppFiles = append(cppFiles, collectTargetFilesByExt(ctx, root, ext)...)
	}
	checked := false
	if len(cFiles) > 0 {
		if ccBin := firstAvailableBinary("cc", "gcc", "clang"); ccBin != "" {
			if fail := runSyntaxCompiler(cmdCtx, ccBin, nil, root, cFiles); fail != nil {
				return "", fail
			}
			checked = true
		}
	}
	if len(cppFiles) > 0 {
		if cxxBin := firstAvailableBinary("c++", "g++", "clang++"); cxxBin != "" {
			if fail := runSyntaxCompiler(cmdCtx, cxxBin, []string{"-std=c++17"}, root, cppFiles); fail != nil {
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

func runSyntaxCompiler(cmdCtx context.Context, bin string, extraFlags []string, root string, files []string) *vscope.GateResult {
	for _, f := range impact.LimitSlice(files, 20) {
		args := append([]string{"-fsyntax-only", "-I" + root, "-I" + filepath.Dir(f)}, extraFlags...)
		args = append(args, f)
		cmd := exec.CommandContext(cmdCtx, bin, args...)
		cmd.Dir = root
		cmd.Env = SanitizedToolchainEnv(EnvToolchainGateKV)
		if out, err := cmd.CombinedOutput(); err != nil {
			return ToolchainFailure("C/C++ syntax compilation failed", string(out), "fix C/C++ compiler syntax errors (-fsyntax-only)")
		}
	}
	return nil
}

func firstAvailableBinary(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func hasJVMTests(root string) bool {
	if vscope.DirExists(filepath.Join(root, "src", astdebt.DirTest)) {
		return true
	}
	found := false
	if walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || found {
			return nil
		}
		if d.IsDir() {
			if path != root && impact.IsSkippableSecurityDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), "Test.java") || strings.HasSuffix(d.Name(), "Test.kt") {
			found = true
		}
		return nil
	}); walkErr != nil {
		return found
	}
	return found
}

// FindCSharpProjects executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func FindCSharpProjects(root string) ([]string, bool) {
	var projects []string
	hasTestSDK := false
	if walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			rel, rErr := filepath.Rel(root, path)
			if path != root && (impact.IsSkippableSecurityDir(d.Name()) || (rErr == nil && strings.Count(filepath.ToSlash(rel), "/") > 2)) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext == ".csproj" || ext == ".sln" {
			projects = append(projects, path)
			if ext == ".csproj" && hasCSharpTestReference(path) {
				hasTestSDK = true
			}
		}
		return nil
	}); walkErr != nil {
		return projects, hasTestSDK
	}
	return projects, hasTestSDK
}

func hasCSharpTestReference(csprojPath string) bool {
	data, err := os.ReadFile(csprojPath)
	if err != nil {
		return false
	}
	lower := strings.ToLower(string(data))
	return strings.Contains(lower, "microsoft.net.test.sdk") || strings.Contains(lower, "xunit") ||
		strings.Contains(lower, "nunit") || strings.Contains(lower, "mstest")
}

const (
	coverProfileDirName     = ".tmp"
	coverProfileFileName    = "coverage.out"
	coverProfileRunFileName = "coverage-run.out"
	coverProfileModePrefix  = "mode:"
)

func prepareGoCoverProfileRunPath(root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	tmpDir := filepath.Join(root, coverProfileDirName)
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		return ""
	}
	absRun, err := filepath.Abs(filepath.Join(tmpDir, coverProfileRunFileName))
	if err != nil {
		return ""
	}
	return absRun
}

func cleanupRunCoverProfile(runProfilePath string) {
	if runProfilePath == "" {
		return
	}
	if err := os.Remove(runProfilePath); err != nil && !os.IsNotExist(err) {
		return
	}
}

func isFullGoPackageSet(pkgs []string) bool {
	return len(pkgs) == 1 && pkgs[0] == "./..."
}

func persistGoCoverProfile(ctx *vscope.VerifyContext, root, runProfilePath string, pkgs []string) {
	if runProfilePath == "" || strings.TrimSpace(root) == "" {
		return
	}
	defer cleanupRunCoverProfile(runProfilePath)

	runBytes, err := os.ReadFile(runProfilePath)
	if err != nil || len(runBytes) == 0 {
		return
	}
	destPath := filepath.Join(root, coverProfileDirName, coverProfileFileName)
	if isFullGoPackageSet(pkgs) {
		writeCoverProfileBytes(destPath, runBytes)
		return
	}
	baseBytes := loadBaselineCoverProfileBytes(ctx, root, destPath)
	if len(baseBytes) == 0 {
		writeCoverProfileBytes(destPath, runBytes)
		return
	}
	writeCoverProfileBytes(destPath, MergeGoCoverProfiles(baseBytes, runBytes))
}

func loadBaselineCoverProfileBytes(ctx *vscope.VerifyContext, root, destPath string) []byte {
	if data, err := os.ReadFile(destPath); err == nil && len(data) > 0 {
		return data
	}
	if ctx != nil && ctx.RepoRoot != "" && filepath.Clean(ctx.RepoRoot) != filepath.Clean(root) {
		repoProfile := filepath.Join(ctx.RepoRoot, coverProfileDirName, coverProfileFileName)
		if data, err := os.ReadFile(repoProfile); err == nil && len(data) > 0 {
			return data
		}
	}
	return nil
}

func writeCoverProfileBytes(destPath string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return
	}
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		return
	}
}

// mergeGoCoverProfiles overlays updated file block entries onto an existing Go coverprofile.
func MergeGoCoverProfiles(base, overlay []byte) []byte {
	modeLine, overlayLines := parseCoverProfileLines(string(overlay))
	baseMode, baseLines := parseCoverProfileLines(string(base))
	updatedFiles := indexCoverProfileFiles(overlayLines)
	if modeLine == "" {
		modeLine = baseMode
	}
	if modeLine == "" {
		modeLine = "mode: set"
	}

	var b strings.Builder
	b.WriteString(modeLine)
	b.WriteByte('\n')
	for _, line := range baseLines {
		if fileKey := extractCoverLineFile(line); fileKey != "" && !updatedFiles[fileKey] {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	for _, line := range overlayLines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func parseCoverProfileLines(raw string) (string, []string) {
	var modeLine string
	var blocks []string
	for _, rawLine := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, coverProfileModePrefix) {
			modeLine = line
			continue
		}
		if extractCoverLineFile(line) != "" {
			blocks = append(blocks, line)
		}
	}
	return modeLine, blocks
}

func indexCoverProfileFiles(lines []string) map[string]bool {
	files := make(map[string]bool, len(lines))
	for _, line := range lines {
		if fk := extractCoverLineFile(line); fk != "" {
			files[fk] = true
		}
	}
	return files
}

func extractCoverLineFile(line string) string {
	idx := strings.LastIndex(line, ":")
	if idx <= 0 {
		return ""
	}
	return line[:idx]
}
