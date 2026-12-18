// Package xray implements read-only zero-init brownfield structural diagnostics.
package xray

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
)

const maxScannableFileBytes = 1024 * 1024

var (
	explicitPyStubRe    = regexp.MustCompile(`(?m)^\s*raise\s+NotImplementedError\b`)
	explicitRustStubRe  = regexp.MustCompile(`(?m)^\s*(?:todo|unimplemented)!\s*\(`)
	explicitTSStubRe    = regexp.MustCompile(`(?im)^\s*throw\s+new\s+Error\s*\(\s*["']not\s+implemented`)
	hashedBundleChunkRe = regexp.MustCompile(`-[A-Za-z0-9_-]{8}\.(?:js|mjs|cjs)$`)
)

type scanAccumulator struct {
	thresholds     polyast.EngineThresholds
	nonTestSources map[string][]byte
	testSources    map[string][]byte
	dirFileCounts  map[string]int
	hotspotsByFile map[string]*XrayHotspot
	allFuncs       []polyast.FunctionMetric
	report         *XrayReport
}

type fileEvalMetrics struct {
	relSlash     string
	lang         string
	loc          int
	cds          int
	maxComp      int
	maxFnLOC     int
	maxParams    int
	maxNesting   int
	stubs        int
	sinks        int
	unchecked    int
	secretLeak   int
	secretTokens int
	pathLeaks    int
	highArity    int
	deepNest     int
	workarounds  int
	funcs        []polyast.FunctionMetric
}

// ScanRepository executes a read-only 12-language structural scan of targetDir without writing files or touching SQLite (@intent polyglot_ast_gate_spec.md #XrayReport).
func ScanRepository(targetDir string, opts XrayScanOptions) (*XrayReport, error) {
	start := time.Now()
	absRoot, err := resolveValidScanDir(targetDir)
	if err != nil {
		return nil, err
	}
	topLimit := opts.TopHotspots
	if topLimit <= 0 {
		topLimit = DefaultTopHotspots
	}
	acc := newScanAccumulator(absRoot, opts)
	var candidates []scanCandidate
	diffRef := strings.TrimSpace(opts.DiffBaseRef)
	if diffRef != "" {
		var diffCount int
		candidates, diffCount, err = collectDiffCandidates(absRoot, diffRef)
		if err != nil {
			return nil, err
		}
		acc.report.DiffBaseRef = diffRef
		acc.report.DiffFiles = diffCount
	} else {
		var tally unscannedCoverageTally
		var cErr error
		candidates, cErr = collectRepositoryCandidates(absRoot, &tally)
		if cErr != nil {
			return nil, cErr
		}
		acc.report.UnscannedCodeFiles = tally.files
		acc.report.UnscannedCodeLOC = tally.loc
		acc.report.UnscannedLanguages = tally.langs
	}
	outcomes := evaluateCandidatesParallel(candidates, acc.thresholds)
	reduceScannedFiles(outcomes, acc)
	finalizeScanReport(absRoot, topLimit, start, acc)
	return acc.report, nil
}

func resolveValidScanDir(targetDir string) (string, error) {
	target := strings.TrimSpace(targetDir)
	if target == "" {
		target = "."
	}
	absRoot, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("failed resolving target path: %w", err)
	}
	fi, sErr := os.Stat(absRoot)
	if sErr != nil || !fi.IsDir() {
		return "", fmt.Errorf("scan target is not an existing directory: %s", filepath.Base(absRoot))
	}
	return absRoot, nil
}

func newScanAccumulator(absRoot string, opts XrayScanOptions) *scanAccumulator {
	_, statErr := os.Stat(filepath.Join(absRoot, constants.FileNomosYAML))
	initialized := statErr == nil
	nextCmd := "nomos init --baseline"
	if initialized {
		nextCmd = "nomos verify --all"
	}
	thresholds := resolveScanThresholds(absRoot, opts)
	return &scanAccumulator{
		thresholds:     thresholds,
		nonTestSources: make(map[string][]byte),
		testSources:    make(map[string][]byte),
		dirFileCounts:  make(map[string]int),
		hotspotsByFile: make(map[string]*XrayHotspot),
		report: &XrayReport{
			ProjectName:            sanitizeProjectName(absRoot),
			Initialized:            initialized,
			Languages:              make(map[string]int),
			MaxFileLOCThreshold:    thresholds.MaxFileLOC,
			MaxFuncLOCThreshold:    thresholds.MaxFuncLOC,
			MaxComplexityThreshold: thresholds.MaxComplexity,
			NextCommand:            nextCmd,
		},
	}
}

func resolveScanThresholds(absRoot string, opts XrayScanOptions) polyast.EngineThresholds {
	th := polyast.DefaultEngineThresholds()
	if cfg, err := config.LoadConfig(filepath.Join(absRoot, constants.FileNomosYAML)); err == nil && cfg != nil {
		ct := cfg.Governance.QualityGates.Thresholds
		th.MaxFileLOC = positiveOr(ct.MaxFileLOC, th.MaxFileLOC)
		th.MaxFuncLOC = positiveOr(ct.MaxFuncLOC, th.MaxFuncLOC)
		th.MaxComplexity = positiveOr(ct.MaxCyclomaticComplexity, th.MaxComplexity)
	}
	th.MaxFileLOC = positiveOr(opts.MaxFileLOC, th.MaxFileLOC)
	th.MaxFuncLOC = positiveOr(opts.MaxFuncLOC, th.MaxFuncLOC)
	th.MaxComplexity = positiveOr(opts.MaxComplexity, th.MaxComplexity)
	return th
}

func positiveOr(val, fallback int) int {
	if val > 0 {
		return val
	}
	return fallback
}

func sanitizeProjectName(absRoot string) string {
	base := filepath.Base(filepath.Clean(absRoot))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "workspace"
	}
	return base
}

func isBundledAssetRelPath(relSlash string) bool {
	if strings.Contains(relSlash, "/sovereign-sandbox/assets/") || strings.Contains(relSlash, "/_app/immutable/") {
		return true
	}
	return strings.Contains(relSlash, "/assets/") && hashedBundleChunkRe.MatchString(relSlash)
}

func isBundledArtifactFileName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".min.js") ||
		strings.HasSuffix(lower, ".bundle.js") ||
		strings.HasSuffix(lower, ".d.ts") ||
		isGeneratedArtifactFileName(lower)
}

func isMinifiedSourceChunk(lang string, loc, byteLen int) bool {
	return (lang == "typescript" || lang == "javascript") && byteLen >= 2048 && byteLen/max(1, loc) > 300
}

func isReadableRegularFile(d fs.DirEntry) bool {
	info, err := d.Info()
	if err != nil {
		return false
	}
	return info.Size() <= maxScannableFileBytes && (info.Mode()&os.ModeSymlink == 0)
}

func shouldSkipDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "build.") || strings.HasPrefix(lower, "dist.") || strings.HasPrefix(lower, "out.") || lower == "testdata" || lower == "env" || lower == "deps" {
		return true
	}
	return workspace.IsIgnoredScanDir(name)
}

func computeImplementationMetrics(relSlash, lang string, loc int, data []byte, thresholds polyast.EngineThresholds) (fileEvalMetrics, int) {
	funcs, err := polyast.ExtractFunctions(lang, relSlash, data)
	if err != nil {
		funcs = nil
	}
	eval := polyast.BuildEvaluationReport(relSlash, loc, funcs, thresholds)
	cds := 0
	if len(eval.Files) > 0 {
		cds = eval.Files[0].CDS
	}
	stubs := 0
	if !isExampleOrTypingStubExempt(relSlash, lang) {
		stubs = len(eval.EmptyBlocks) + countExplicitPolyglotStubs(lang, data)
	}
	sinks := len(sensorsummary.DetectPolyglotCWESinks(relSlash, data))
	maxParams, maxNesting, highArity, deepNest := astdebt.SummarizeFileArityAndNesting(
		relSlash, data, astdebt.MaxFunctionParams, astdebt.MaxFunctionNesting,
	)
	unchecked := verify.CountFileUncheckedErrors(relSlash, data)
	secretTokens, pathLeaks := verify.SplitFileSecretAndPathLeaks(relSlash, data)
	workarounds := sensorsummary.CountUntrackedWorkarounds(relSlash, data)
	maxComp, maxFnLOC, oversized := summarizeFunctionBounds(funcs, thresholds)
	fm := fileEvalMetrics{
		relSlash:     relSlash,
		lang:         lang,
		loc:          loc,
		cds:          cds,
		maxComp:      maxComp,
		maxFnLOC:     maxFnLOC,
		maxParams:    maxParams,
		maxNesting:   maxNesting,
		stubs:        stubs,
		sinks:        sinks,
		unchecked:    unchecked,
		secretLeak:   secretTokens + pathLeaks,
		secretTokens: secretTokens,
		pathLeaks:    pathLeaks,
		highArity:    highArity,
		deepNest:     deepNest,
		workarounds:  workarounds,
		funcs:        funcs,
	}
	return fm, oversized
}

func applyImplementationMetrics(fm fileEvalMetrics, oversized int, hotspot *XrayHotspot, acc *scanAccumulator) {
	acc.report.EmptyStubs += fm.stubs
	acc.report.SecuritySinks += fm.sinks
	acc.report.HighArityFuncs += fm.highArity
	acc.report.DeepNestingFuncs += fm.deepNest
	acc.report.UncheckedErrors += fm.unchecked
	acc.report.SecretPathLeaks += fm.secretLeak
	acc.report.UntrackedWorkarounds += fm.workarounds
	if fm.loc > acc.thresholds.MaxFileLOC {
		acc.report.MonolithFiles++
	}
	acc.report.OversizedFuncs += oversized
	fileWrappers := 0
	for _, fn := range fm.funcs {
		if fn.TrivialWrapper {
			fileWrappers++
			acc.report.TrivialWrappers++
		}
	}
	if fileWrappers >= defaultWrapperBurstCount {
		acc.report.WrapperBurstFiles = append(acc.report.WrapperBurstFiles, fm.relSlash)
	}
	acc.allFuncs = append(acc.allFuncs, fm.funcs...)
	updateBaselineEnvelope(&acc.report.BaselineEnvelope, fm)
	acc.hotspotsByFile[fm.relSlash] = hotspot
}

func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	lines := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		lines++
	}
	return lines
}

func finalizeScanReport(absRoot string, topLimit int, start time.Time, acc *scanAccumulator) {
	clones := astdebt.DetectStructuralClones(acc.nonTestSources, astdebt.DefaultMinCloneLines)
	acc.report.CloneGroups = len(clones)
	acc.report.BaselineEnvelope.CloneGroupCount = len(clones)
	applyCloneCountsToHotspots(clones, acc.hotspotsByFile)

	magicClusters := verify.FindCorpusMagicStringClusters(acc.nonTestSources, verify.DefaultXrayMagicStringThreshold)
	taxClusters := sensorsummary.ScanTaxonomyJaccardClusters(acc.nonTestSources)
	acc.report.MagicStringGroups = len(magicClusters) + len(taxClusters)
	applyMagicAndTaxonomyHotspots(magicClusters, taxClusters, acc.hotspotsByFile)
	applyBoundaryDriftFindings(sensorsummary.ScanCorpusBoundaryWireDrift(acc.nonTestSources), acc.report, acc.hotspotsByFile)
	applyPhysicsFindings(absRoot, acc.nonTestSources, acc.report, acc.hotspotsByFile)
	sourcePaths := nonTestSourcePaths(acc.nonTestSources)
	acc.report.InferredBoundaries = len(impact.InferCleanArchitectureBoundariesForFiles(absRoot, sourcePaths))
	acc.report.NeverCoverage = ScanNeverCoverage(absRoot)
	acc.report.InstructionDrift = ScanInstructionDrift(absRoot, nil, nil)
	acc.report.DependencyLeverage = ScanDependencyLeverage(absRoot, sourcePaths)
	acc.report.AgentIngressIssues = evaluateXrayAgentIngress(absRoot)
	acc.report.BaselineEnvelope.ObservedInstructionDrift = intPtr(instructionDriftTotal(acc.report.InstructionDrift))
	acc.report.BaselineEnvelope.ObservedUntrackedWorkarounds = intPtr(acc.report.UntrackedWorkarounds)
	applyTopologyMetrics(absRoot, acc)
	applyCoverageGuard(acc.report)
	if acc.report.CoverageState == "unsupported_primary" {
		acc.report.HangoverScore = 0
		acc.report.Grade = "N/A"
	} else {
		acc.report.HangoverScore = computeHangoverScore(acc.report)
		acc.report.Grade = computeHangoverGrade(acc.report.HangoverScore)
	}
	if len(acc.allFuncs) > 0 {
		acc.report.ComplexitySummary = buildComplexitySummaryRows(acc.allFuncs)
	}
	sort.Strings(acc.report.WrapperBurstFiles)
	acc.report.RampSteps = buildThreeStepRamp(acc.report)
	acc.report.Hotspots = selectTopHotspots(acc.hotspotsByFile, topLimit)
	acc.report.DurationMillis = time.Since(start).Milliseconds()
}

func nonTestSourcePaths(sources map[string][]byte) []string {
	paths := make([]string, 0, len(sources))
	for rel := range sources {
		paths = append(paths, rel)
	}
	return paths
}

func evaluateXrayAgentIngress(absRoot string) []agentingress.AgentIngressFinding {
	var explicitPins, baselinePins map[string]string
	strictMode := false
	if cfg, err := config.LoadConfig(absRoot); err == nil && cfg != nil {
		explicitPins = cfg.Governance.Boundary.PinnedAgentConfigs
		strictMode = cfg.Governance.QualityGates.StrictMode
	}
	if !strictMode {
		if manifest, err := LoadBaselineManifest(absRoot); err == nil && manifest != nil {
			baselinePins = manifest.PinnedAgentConfigs
		}
	}
	return agentingress.EvaluateWorkspace(absRoot, explicitPins, baselinePins)
}
