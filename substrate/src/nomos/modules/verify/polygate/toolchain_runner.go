package polygate

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// Toolchain execution environment keys and timeouts.
const (
	EnvInToolchainGate       = "NOMOS_IN_TOOLCHAIN_GATE"
	EnvSkipToolchainGate     = "NOMOS_SKIP_TOOLCHAIN_GATE"
	EnvNoVerifyCache         = "NOMOS_NO_VERIFY_CACHE"
	EnvToolchainGateKV       = "NOMOS_IN_TOOLCHAIN_GATE=1"
	EnvPyNoBytecodeKV        = "PYTHONDONTWRITEBYTECODE=1"
	envForceFullGoTest       = "NOMOS_FORCE_FULL_GO_TEST"
	goToolchainTimeout       = 120 * time.Second
	polyglotToolchainTimeout = 60 * time.Second
	maxToolchainErrOutput    = 1600
)

var (
	goCoverageLineRe    = regexp.MustCompile(`coverage:\s+([0-9.]+)%`)
	goNoTestFilesLineRe = regexp.MustCompile(`(?m)^\?\s+\S+\s+\[no test files\]`)
)

// ToolchainSuiteReceipt stores the shared compilation, test, and statement coverage result for a workspace snapshot.
type ToolchainSuiteReceipt struct {
	SnapshotSHA256   string   `json:"snapshot_sha256"`
	GoPassed         bool     `json:"go_passed"`
	GoSkippedNonGo   bool     `json:"go_skipped_non_go,omitempty"`
	GoOutput         string   `json:"go_output,omitempty"`
	AvgCoverage      float64  `json:"avg_coverage"`
	PolyglotVerified bool     `json:"polyglot_verified,omitempty"`
	PolyglotStacks   []string `json:"polyglot_stacks,omitempty"`
	CacheHit         bool     `json:"-"`
	TimestampUTC     string   `json:"timestamp_utc"`
}

// PolyglotToolchainSpec defines a declarative polyglot language toolchain probe and runner.
type PolyglotToolchainSpec struct {
	Name    string
	Timeout time.Duration
	Impact  func(string) bool
	Run     func(context.Context, *vscope.VerifyContext, string) (string, *vscope.GateResult)
}

var polyglotToolchainSpecs = []PolyglotToolchainSpec{
	{Name: "Python", Timeout: polyglotToolchainTimeout, Impact: isPythonImpactPath, Run: verifyPythonToolchainCtx},
	{Name: "Ruby", Timeout: 30 * time.Second, Impact: isRubyImpactPath, Run: verifyRubyToolchainCtx},
	{Name: "TypeScript/JS", Timeout: polyglotToolchainTimeout, Impact: isTypeScriptImpactPath, Run: verifyJSToolchainCtx},
	{Name: "Rust", Timeout: polyglotToolchainTimeout, Impact: isRustImpactPath, Run: verifyRustToolchainCtx},
	{Name: "C/C++", Timeout: polyglotToolchainTimeout, Impact: isCCppImpactPath, Run: verifyCCppBuildAndSyntax},
	{Name: "JVM", Timeout: polyglotToolchainTimeout, Impact: isJVMImpactPath, Run: verifyJVMToolchainCtx},
	{Name: "C#", Timeout: polyglotToolchainTimeout, Impact: isCSharpImpactPath, Run: verifyCSharpToolchainCtx},
}

// EvaluatePolyglotToolchains executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func EvaluatePolyglotToolchains(ctx *vscope.VerifyContext, root string) ([]string, *vscope.GateResult) {
	if cfg := vscope.ResolveVerifyConfig(ctx); cfg != nil && !cfg.Governance.QualityGates.IsPolyglotToolchainsEnabled() {
		return nil, nil
	}
	scopeFiles := resolveToolchainScopeFiles(ctx, root)
	var verified []string
	for _, spec := range polyglotToolchainSpecs {
		if len(scopeFiles) > 0 && !hasPolyglotStackImpact(scopeFiles, spec.Impact) {
			continue
		}
		label, fail := runToolchainSpec(spec, ctx, root)
		if fail != nil {
			return nil, fail
		}
		if label != "" {
			verified = append(verified, label)
		}
	}
	return verified, nil
}

func runToolchainSpec(spec PolyglotToolchainSpec, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	cmdCtx, cancel := context.WithTimeout(context.Background(), spec.Timeout)
	defer cancel()
	return spec.Run(cmdCtx, ctx, root)
}

func runNamedToolchainSpec(name string, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	for _, spec := range polyglotToolchainSpecs {
		if spec.Name == name {
			return runToolchainSpec(spec, ctx, root)
		}
	}
	return "", nil
}

func hasPolyglotStackImpact(files []string, match func(string) bool) bool {
	for _, f := range files {
		if match(strings.ToLower(filepath.ToSlash(f))) {
			return true
		}
	}
	return false
}

func isPythonImpactPath(lower string) bool {
	b := filepath.Base(lower)
	return strings.HasSuffix(lower, ".py") || b == "pyproject.toml" || b == "requirements.txt" || b == "setup.py"
}

func isTypeScriptImpactPath(lower string) bool {
	b := filepath.Base(lower)
	return astdebt.IsJSFamilyExt(filepath.Ext(lower)) || b == "tsconfig.json" || b == "package.json"
}

func isRustImpactPath(lower string) bool {
	b := filepath.Base(lower)
	return strings.HasSuffix(lower, ".rs") || b == "cargo.toml" || b == "cargo.lock"
}

func isCCppImpactPath(lower string) bool {
	return impact.IsCFamilyExt(filepath.Ext(lower)) || filepath.Base(lower) == "cmakelists.txt"
}

func isJVMImpactPath(lower string) bool {
	b := filepath.Base(lower)
	return impact.IsJVMFamilyExt(filepath.Ext(lower)) || b == "build.gradle" || b == "build.gradle.kts" || b == "pom.xml"
}

func isCSharpImpactPath(lower string) bool {
	ext := filepath.Ext(lower)
	return ext == astdebt.ExtCS || ext == ".csproj" || ext == ".sln"
}

func isRubyImpactPath(lower string) bool {
	ext, b := filepath.Ext(lower), filepath.Base(lower)
	return ext == astdebt.ExtRB || ext == astdebt.ExtRake || b == "gemfile" || b == "gemfile.lock" || b == "rakefile"
}

func newToolchainCmd(cmdCtx context.Context, dir, bin string, args []string, extraEnv ...string) *exec.Cmd {
	cmd := exec.CommandContext(cmdCtx, bin, args...)
	cmd.Dir = dir
	cmd.Env = append(workspace.SanitizedGitEnv(), append([]string{EnvToolchainGateKV}, extraEnv...)...)
	return cmd
}

func runBoundedToolchainCmd(cmdCtx context.Context, dir, bin string, args, extraEnv []string, errPrefix, remedy string) (string, *vscope.GateResult) {
	out, err := newToolchainCmd(cmdCtx, dir, bin, args, extraEnv...).CombinedOutput()
	if err != nil {
		return string(out), ToolchainFailure(errPrefix, string(out), remedy)
	}
	return string(out), nil
}

// ToolchainFailure executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func ToolchainFailure(prefix, rawOut, remedy string) *vscope.GateResult {
	return &vscope.GateResult{
		GateName: "Go Toolchain Gate", Passed: false,
		Message: fmt.Sprintf("%s: %s", prefix, extractSalientToolchainWindow(rawOut, 400)), Remedy: remedy,
	}
}

func extractSalientToolchainWindow(rawOut string, maxLen int) string {
	msg := strings.TrimSpace(rawOut)
	if len(msg) <= maxLen {
		return msg
	}
	for _, marker := range []string{"\nnot ok ", "\nFAIL ", "\nFAIL\t", "AssertionError", "SyntaxError", "TypeError", "Error:"} {
		if idx := strings.Index(msg, marker); idx >= 0 {
			if window := strings.TrimSpace(msg[idx:]); len(window) <= maxLen {
				return window
			} else {
				return window[:maxLen] + "..."
			}
		}
	}
	return msg[:maxLen] + "..."
}

// EvaluateSharedGoSuite executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func EvaluateSharedGoSuite(ctx *vscope.VerifyContext, root, targetDir string) *ToolchainSuiteReceipt {
	unlock := vscope.LockContextKey(ctx, "shared_go_suite")
	defer unlock()

	if ctx != nil {
		if existing, ok := ctx.CoverageRep.(*ToolchainSuiteReceipt); ok && existing != nil {
			return existing
		}
	}
	if shouldSkipGoSuiteForNonGoDiff(ctx, root) {
		return storeContextReceipt(ctx, &ToolchainSuiteReceipt{GoPassed: true, GoSkippedNonGo: true, AvgCoverage: 100.0, TimestampUTC: time.Now().UTC().Format(time.RFC3339)})
	}
	pkgs := ResolveGoTestPackages(ctx, root, targetDir)
	snapshotKey := ComputeWorkspaceSnapshotDigestWithPackages(ctx, root, targetDir, pkgs)
	if CanUseToolchainReceiptCache(ctx) && snapshotKey != "" {
		if cached := loadToolchainReceipt(snapshotKey); cached != nil && cached.GoPassed {
			cached.CacheHit = true
			return storeContextReceipt(ctx, cached)
		}
	}
	rec := storeContextReceipt(ctx, executeGoTestWithPackages(ctx, root, targetDir, snapshotKey, pkgs))
	TrySaveDiskReceipt(ctx, snapshotKey, rec)
	return rec
}

func storeContextReceipt(ctx *vscope.VerifyContext, rec *ToolchainSuiteReceipt) *ToolchainSuiteReceipt {
	if ctx != nil && rec != nil {
		ctx.CoverageRep = rec
	}
	return rec
}

// TrySaveDiskReceipt executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func TrySaveDiskReceipt(ctx *vscope.VerifyContext, snapshotKey string, rec *ToolchainSuiteReceipt) {
	if rec != nil && rec.GoPassed && CanUseToolchainReceiptCache(ctx) && snapshotKey != "" {
		saveToolchainReceipt(snapshotKey, rec)
	}
}

// CanUseToolchainReceiptCache executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func CanUseToolchainReceiptCache(ctx *vscope.VerifyContext) bool {
	return os.Getenv(EnvNoVerifyCache) != "1" && (ctx == nil || (!ctx.AllFiles && !strings.EqualFold(ctx.Phase, "EDIT")))
}

// ExecuteGoTestWithCoverage executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func ExecuteGoTestWithCoverage(ctx *vscope.VerifyContext, root, targetDir, snapshotKey string) *ToolchainSuiteReceipt {
	return executeGoTestWithPackages(ctx, root, targetDir, snapshotKey, ResolveGoTestPackages(ctx, root, targetDir))
}

func executeGoTestWithPackages(ctx *vscope.VerifyContext, root, targetDir, snapshotKey string, pkgs []string) *ToolchainSuiteReceipt {
	cmdCtx, cancel := context.WithTimeout(context.Background(), goToolchainTimeout)
	defer cancel()

	merkleDir, isEditPhase := resolveGoMerkleCacheDir(ctx, targetDir)
	plan, pErr := vscope.ExpandAndSplitCachedGoPackages(targetDir, merkleDir, pkgs)
	nowUTC := time.Now().UTC().Format(time.RFC3339)
	if pErr == nil && len(plan.UncachedPkgs) == 0 && len(plan.CachedCoverages) > 0 {
		return &ToolchainSuiteReceipt{SnapshotSHA256: snapshotKey, GoPassed: true, AvgCoverage: vscope.CombineGoCoverageAverage(plan.CachedCoverages, 0, 0), TimestampUTC: nowUTC}
	}
	runPkgs := pkgs
	if pErr == nil && len(plan.UncachedPkgs) > 0 {
		runPkgs = plan.UncachedPkgs
	}
	runProfile := prepareGoCoverProfileRunPath(root)
	args := []string{"test"}
	if isEditPhase {
		args = append(args, "-short")
	}
	args = append(args, "-cover")
	if runProfile != "" {
		args = append(args, "-coverprofile="+runProfile)
	}
	cmd := exec.CommandContext(cmdCtx, "go", append(args, runPkgs...)...)
	cmd.Dir = targetDir
	cmd.Env = BuildGoToolchainEnv(root, targetDir)
	out, err := cmd.CombinedOutput()
	outStr := string(out)
	if err != nil {
		cleanupRunCoverProfile(runProfile)
		return &ToolchainSuiteReceipt{SnapshotSHA256: snapshotKey, GoPassed: false, GoOutput: outStr, TimestampUTC: nowUTC}
	}
	persistGoCoverProfile(ctx, root, runProfile, runPkgs)
	if !isEditPhase {
		vscope.SavePassingGoPackageMerkleReceipts(merkleDir, plan, outStr, nowUTC)
	}
	avgCov := vscope.CombineGoCoverageAverage(plan.CachedCoverages, ParseAverageCoverage(outStr), len(runPkgs))
	return &ToolchainSuiteReceipt{SnapshotSHA256: snapshotKey, GoPassed: true, AvgCoverage: avgCov, TimestampUTC: nowUTC}
}

func resolveGoMerkleCacheDir(ctx *vscope.VerifyContext, targetDir string) (string, bool) {
	isEditPhase := ctx != nil && strings.EqualFold(ctx.Phase, "EDIT") && !ctx.IsBaseline && !ctx.AllFiles
	if os.Getenv(EnvNoVerifyCache) == "1" || os.Getenv(envForceFullGoTest) == "1" || targetDir == "" || (ctx != nil && (ctx.IsBaseline || ctx.AllFiles)) {
		return "", isEditPhase
	}
	return filepath.Join(config.GetNomosVerifyCacheDir(), "pkg-merkle"), isEditPhase
}

// BuildGoToolchainEnv executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func BuildGoToolchainEnv(root, targetDir string) []string {
	env := workspace.SanitizedGitEnv()
	if val := os.Getenv("GOWORK"); val != "" {
		env = append(env, "GOWORK="+val)
	} else if !astdebt.HasLocalGoWork(root, targetDir) {
		env = append(env, "GOWORK=off")
	}
	if os.Getenv("GOTOOLCHAIN") == "" {
		env = append(env, "GOTOOLCHAIN=auto")
	}
	return append(env, EnvToolchainGateKV)
}

// ParseAverageCoverage executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func ParseAverageCoverage(output string) float64 {
	matches := goCoverageLineRe.FindAllStringSubmatch(output, -1)
	totalPkgs := len(matches) + len(goNoTestFilesLineRe.FindAllString(output, -1))
	if totalPkgs == 0 {
		return 100.0
	}
	var sum float64
	for _, m := range matches {
		if val, err := strconv.ParseFloat(m[1], 64); err == nil {
			sum += val
		}
	}
	return sum / float64(totalPkgs)
}

// TruncateToolchainOutput executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func TruncateToolchainOutput(raw string) string {
	msg := strings.TrimSpace(raw)
	if anchor := findToolchainFailureOffset(msg); anchor > 0 {
		msg = strings.TrimSpace(msg[anchor:])
	}
	if len(msg) > maxToolchainErrOutput {
		return msg[:maxToolchainErrOutput] + "..."
	}
	return msg
}

// FileExistsInDir executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func FileExistsInDir(dir, name string) bool { return vscope.FileExists(filepath.Join(dir, name)) }

func firstAvailableBinary(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

// ResolveNomosInternalCLIDir executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func ResolveNomosInternalCLIDir(ctx *vscope.VerifyContext, root string) string {
	if subCLI := filepath.Join(root, "substrate", "cli"); vscope.DirExists(subCLI) {
		return subCLI
	}
	if topCLI := filepath.Join(root, "cli"); !vscope.IsBrownfieldRatchetActive(ctx) && vscope.DirExists(topCLI) {
		return topCLI
	}
	return ""
}

func findToolchainFailureOffset(msg string) int {
	if strings.HasPrefix(msg, "# ") || strings.HasPrefix(msg, "--- FAIL:") || strings.HasPrefix(msg, "panic:") {
		return 0
	}
	for _, marker := range []string{"\n# ", "\n--- FAIL:", "\npanic:", ": syntax error:", ": undefined:", ": cannot use ", "\nFAIL\t"} {
		if idx := strings.Index(msg, marker); idx >= 0 {
			if !strings.HasPrefix(marker, "\n") {
				if nl := strings.LastIndex(msg[:idx], "\n"); nl >= 0 {
					return nl + 1
				}
			}
			return idx
		}
	}
	return -1
}
