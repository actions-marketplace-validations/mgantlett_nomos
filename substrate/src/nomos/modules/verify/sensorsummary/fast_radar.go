package sensorsummary

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/physast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	defaultRadarWarnPct  = 80
	hotScopeRadarWarnPct = 65
)

// FastFileRadarResult reports single-file AST budget proximity and immediate breaches (#QualityGatesConfig).
type FastFileRadarResult struct {
	File      string   `json:"file"`
	TotalLOC  int      `json:"total_loc"`
	DebtScore int      `json:"debt_score"`
	Warnings  []string `json:"warnings,omitempty"`
	Breaches  []string `json:"breaches,omitempty"`
}

// EvaluateFastFileRadar analyzes a single file in <15ms for >=80% AST budget warnings and immediate breaches (@intent: #QualityGatesConfig).
func EvaluateFastFileRadar(repoRoot, filePath string) (*FastFileRadarResult, error) {
	absPath := resolveAbsRadarPath(filePath)
	res := &FastFileRadarResult{File: absPath}
	if fi, err := os.Stat(absPath); err != nil || fi.IsDir() {
		return res, nil
	}
	wtRoot := resolveRadarWorktreeRoot(repoRoot, absPath)
	res.File = resolveRelativeRadarFile(repoRoot, wtRoot, absPath)
	data, err := os.ReadFile(absPath)
	if err != nil {
		return res, nil
	}

	ctx := &vscope.VerifyContext{RepoRoot: repoRoot, WorktreePath: wtRoot}
	evaluateFastSecretAndEnv(wtRoot, absPath, res.File, string(data), res)
	evaluateFastForbiddenLiterals(ctx, wtRoot, absPath, res)
	evaluateFastArchitectureBoundaries(ctx, wtRoot, absPath, res)
	if strings.EqualFold(filepath.Ext(absPath), ".css") {
		res.Breaches = append(res.Breaches, EvaluateNetNewHorizontalPackingFile(ctx, wtRoot, absPath, res.File, data)...)
		return res, nil
	}
	if !vscope.IsSupportedPolyglotSourceFile(absPath) || impact.IsVerificationSuiteFile(filepath.Base(absPath)) {
		return res, nil
	}
	evaluateFastCWESinks(ctx, wtRoot, absPath, res.File, data, res)
	evaluateFastIntraPackageClones(ctx, wtRoot, absPath, data, res)
	evaluateFastDesignSlopAndHygiene(ctx, wtRoot, absPath, res.File, data, res)
	evaluateFastPhysicsBreaches(ctx, wtRoot, absPath, res.File, data, res)
	evaluateFastNPathAndWrapperAdvisory(absPath, data, res)
	warnPct := applyHotScopeRadarReflex(ctx, repoRoot, wtRoot, absPath, data, res)
	evaluateFastASTBudgets(ctx, wtRoot, absPath, data, warnPct, res)
	t := polygate.ResolveThresholds(ctx)
	if v := polygate.EvaluateNetNewMicroFileViolation(ctx, wtRoot, absPath, t.MaxPackageFiles, t.MaxFileLOC, polygate.CountBytesLines(data)); v != "" {
		res.Breaches = append(res.Breaches, v)
	}
	return res, nil
}

func evaluateFastNPathAndWrapperAdvisory(absPath string, data []byte, res *FastFileRadarResult) {
	lang := polyast.DetectLanguage(absPath)
	if lang == "" {
		return
	}
	funcs, err := polyast.ExtractFunctions(lang, res.File, data)
	if err != nil {
		return
	}
	wrappers := 0
	for _, fn := range funcs {
		if fn.NPath > 1024 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("func %s npath %d (>1024 advisory; run 'nomos xray --functions %s')", fn.Name, fn.NPath, res.File))
		}
		if fn.TrivialWrapper {
			wrappers++
		}
	}
	if wrappers >= 3 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("wrapper_burst: %d unexported forwarding wrappers detected (anti-hill-climbing advisory)", wrappers))
	}
}

func evaluateFastPhysicsBreaches(ctx *vscope.VerifyContext, wtRoot, absPath, relFile string, data []byte, res *FastFileRadarResult) {
	if polygate.IsUpstreamSurgicalRatchet(ctx) {
		return
	}
	base, hasBase := []byte(nil), false
	if vscope.IsBrownfieldRatchetActive(ctx) {
		base, hasBase = polygate.LoadBaselineFileBytes(ctx, wtRoot, absPath)
	}
	var rules []config.ArchitectureBoundaryRule
	if cfg := vscope.ResolveVerifyConfig(ctx); cfg != nil {
		rules = cfg.Governance.QualityGates.ArchitectureBoundaries
	}
	res.Breaches = append(res.Breaches, polyast.ScanSingleFilePhysicsBreaches(relFile, data, base, hasBase)...)
	res.Breaches = append(res.Breaches, physast.ScanSingleFileWave2ABreaches(relFile, data, base, hasBase, rules)...)
}

func resolveAbsRadarPath(filePath string) string {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return filePath
	}
	if eval, eErr := filepath.EvalSymlinks(abs); eErr == nil {
		return eval
	}
	if evalDir, dErr := filepath.EvalSymlinks(filepath.Dir(abs)); dErr == nil {
		return filepath.Join(evalDir, filepath.Base(abs))
	}
	return abs
}

func resolveRelativeRadarFile(repoRoot, wtRoot, absPath string) string {
	for _, base := range []string{wtRoot, repoRoot} {
		if rel, err := filepath.Rel(base, absPath); err == nil && rel != "" && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return absPath
}

func applyHotScopeRadarReflex(ctx *vscope.VerifyContext, repoRoot, wtRoot, absPath string, data []byte, res *FastFileRadarResult) int {
	relDir := mem.DeriveDirectoryScope("", []string{res.File})
	if mem.ResolveHotScopeReflex(resolveRadarPrimaryRoot(repoRoot, wtRoot), relDir) == nil {
		return defaultRadarWarnPct
	}
	evaluateFastHotScopeProbes(ctx, absPath, res.File, data, res)
	return hotScopeRadarWarnPct
}

func evaluateFastArchitectureBoundaries(ctx *vscope.VerifyContext, wtRoot, absPath string, res *FastFileRadarResult) {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg != nil && len(cfg.Governance.QualityGates.ArchitectureBoundaries) > 0 {
		res.Breaches = append(res.Breaches, impact.EvaluateArchitectureBoundaries(wtRoot, []string{absPath}, cfg.Governance.QualityGates.ArchitectureBoundaries)...)
	}
}

func resolveRadarWorktreeRoot(repoRoot, absPath string) string {
	if wt, err := workspace.FindWorkingTreeRoot(filepath.Dir(absPath)); err == nil && wt != "" {
		return wt
	}
	if repoRoot != "" {
		return repoRoot
	}
	return filepath.Dir(absPath)
}

func evaluateFastSecretAndEnv(repoRoot, absPath, relFile, content string, res *FastFileRadarResult) {
	if impact.IsProhibitedEnvFileName(filepath.Base(absPath)) && !impact.IsGitIgnoredPath(repoRoot, absPath) {
		res.Breaches = append(res.Breaches, fmt.Sprintf("unignored credential file %s detected (SecretGate)", relFile))
	}
	if !IsIgnoredSecretFile(absPath) {
		if label := impact.MatchSecretTokenLabel(content); label != "" {
			res.Breaches = append(res.Breaches, fmt.Sprintf("potential %s detected in %s (SecretGate)", label, relFile))
		}
	}
}

func evaluateFastForbiddenLiterals(ctx *vscope.VerifyContext, wtRoot, absPath string, res *FastFileRadarResult) {
	if !polygate.IsPolyglotTargetFile(absPath) || strings.HasSuffix(absPath, "gates_governance.go") {
		return
	}
	cfg := vscope.ResolveVerifyConfig(ctx)
	var clean []string
	for _, p := range cfg.Governance.QualityGates.ForbiddenLiterals {
		if trimmed := strings.Trim(p, "\"'"); trimmed != "" {
			clean = append(clean, trimmed)
		}
	}
	if len(clean) == 0 {
		return
	}
	hits := ScanFileForLiterals(wtRoot, absPath, clean)
	res.Breaches = append(res.Breaches, polygate.FilterRatchetedForbiddenLiterals(ctx, wtRoot, absPath, clean, hits, ScanFileForLiterals)...)
}

func evaluateFastASTBudgets(ctx *vscope.VerifyContext, wtRoot, absPath string, data []byte, warnPct int, res *FastFileRadarResult) {
	t := polygate.ResolveThresholds(ctx)
	rep, err := astdebt.AnalyzeFileDebt(absPath, data, t.MaxComplexity, t.MaxFuncLOC)
	if err != nil || rep == nil {
		return
	}
	res.TotalLOC = rep.TotalLOC
	res.DebtScore = rep.DebtScore
	evaluateFastGoIdiomAndUpstreamChecks(ctx, wtRoot, absPath, data, res)

	if vscope.IsBrownfieldRatchetActive(ctx) {
		if baseBytes, ok := polygate.LoadBaselineFileBytes(ctx, wtRoot, absPath); ok {
			if baseRep, bErr := astdebt.AnalyzeFileDebt(absPath, baseBytes, t.MaxComplexity, t.MaxFuncLOC); bErr == nil && baseRep != nil {
				evaluateRatchetedFastBudgets(rep, baseRep, t, warnPct, polygate.IsUpstreamSurgicalRatchet(ctx), res)
				enrichRatchetedCDSBreach(res, data, baseBytes, t)
				return
			}
		}
	}
	checkBudgetMetricWithPct("file LOC", rep.TotalLOC, t.MaxFileLOC, warnPct, res)
	if rep.DebtScore > 0 {
		checkBudgetMetricWithPct("cognitive debt", rep.DebtScore, t.MaxCDS, warnPct, res)
	}
	effMaxComp := astdebt.EffectiveMaxComplexity(absPath, t.MaxComplexity)
	for _, fn := range rep.Functions {
		checkBudgetMetricWithPct(fmt.Sprintf("func %s LOC", fn.Name), fn.LOC, t.MaxFuncLOC, warnPct, res)
		checkBudgetMetricWithPct(fmt.Sprintf("func %s complexity", fn.Name), fn.Complexity, effMaxComp, warnPct, res)
	}
}

func evaluateFastGoIdiomAndUpstreamChecks(ctx *vscope.VerifyContext, wtRoot, absPath string, data []byte, res *FastFileRadarResult) {
	if strings.HasSuffix(absPath, ".go") {
		fset := token.NewFileSet()
		if node, err := parser.ParseFile(fset, absPath, data, 0); err == nil {
			cur := polygate.CheckGoSwitchDefaultOrder(node, fset, res.File)
			res.Breaches = append(res.Breaches, polygate.FilterNetNewLineViolations(ctx, wtRoot, absPath, cur, func(baseBytes []byte) []string {
				bFset := token.NewFileSet()
				bNode, bErr := parser.ParseFile(bFset, absPath, baseBytes, 0)
				if bErr != nil {
					return nil
				}
				return polygate.CheckGoSwitchDefaultOrder(bNode, bFset, res.File)
			})...)
		}
	}
	if polygate.IsUpstreamSurgicalRatchet(ctx) {
		if _, existed := polygate.LoadBaselineFileBytes(ctx, wtRoot, absPath); !existed {
			if v := polygate.CheckNetNewCopyrightEmail(res.File, data, polygate.ResolveGitAuthorEmail(ctx, wtRoot)); v != "" {
				res.Breaches = append(res.Breaches, v)
			}
		}
	}
}

func evaluateRatchetedFastBudgets(rep, baseRep *astdebt.FileDebtReport, t astdebt.Thresholds, warnPct int, upstreamMode bool, res *FastFileRadarResult) {
	if !upstreamMode {
		checkRatchetedMetricWithPct("file LOC", rep.TotalLOC, baseRep.TotalLOC, t.MaxFileLOC, warnPct, res)
		if rep.DebtScore > 0 {
			checkRatchetedMetricWithPct("cognitive debt", rep.DebtScore, baseRep.DebtScore, t.MaxCDS, warnPct, res)
		}
	}
	baseFns := polygate.IndexBaselineFunctionDebts(baseRep.Functions)
	effMaxComp := astdebt.EffectiveMaxComplexity(res.File, t.MaxComplexity)
	for _, fn := range rep.Functions {
		bfn, existed := baseFns[fn.Name]
		if !existed {
			checkBudgetMetricWithPct(fmt.Sprintf("func %s LOC", fn.Name), fn.LOC, t.MaxFuncLOC, warnPct, res)
			checkBudgetMetricWithPct(fmt.Sprintf("func %s complexity", fn.Name), fn.Complexity, effMaxComp, warnPct, res)
			continue
		}
		checkRatchetedMetricWithPct(fmt.Sprintf("func %s LOC", fn.Name), fn.LOC, bfn.LOC, t.MaxFuncLOC, warnPct, res)
		checkRatchetedMetricWithPct(fmt.Sprintf("func %s complexity", fn.Name), fn.Complexity, bfn.Complexity, effMaxComp, warnPct, res)
	}
}

func checkRatchetedMetricWithPct(label string, val, baseVal, limit, warnPct int, res *FastFileRadarResult) {
	if limit <= 0 {
		return
	}
	ceil := polygate.MaxInt(limit, baseVal)
	if val > ceil {
		res.Breaches = append(res.Breaches, formatRatchetedBreachWithRecipe(res.File, label, val, ceil, baseVal))
		return
	}
	if baseVal > limit {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s %d (brownfield baseline %d, delta %+d)", label, val, baseVal, val-baseVal))
		return
	}
	checkBudgetMetricWithPct(label, val, limit, warnPct, res)
}

func formatRatchetedBreachWithRecipe(relFile, label string, val, ceil, baseVal int) string {
	core := fmt.Sprintf("%s %d/%d (exceeds brownfield baseline %d)", label, val, ceil, baseVal)
	if label == "file LOC" {
		return fmt.Sprintf("%s -> [1-TURN RECIPE: revert net line growth in %s to <=%d LOC and place net-new helper functions in a new sibling file in the same directory]", core, relFile, ceil)
	}
	if strings.HasPrefix(label, "func ") {
		return core + " -> [1-TURN RECIPE: extract net-new branches/lines into a small helper (use a new sibling file if file LOC is already at ceiling)]"
	}
	return core
}

func enrichRatchetedCDSBreach(res *FastFileRadarResult, curSrc, baseSrc []byte, t astdebt.Thresholds) {
	for i, b := range res.Breaches {
		if strings.HasPrefix(b, "cognitive debt ") {
			res.Breaches[i] = polygate.PrescribeRatchetedCDSRecipe(res.File, curSrc, baseSrc, t)
			return
		}
	}
}

func checkBudgetMetricWithPct(label string, val, limit, warnPct int, res *FastFileRadarResult) {
	if limit <= 0 {
		return
	}
	if val > limit {
		res.Breaches = append(res.Breaches, fmt.Sprintf("%s %d/%d (>100%% limit)", label, val, limit))
		return
	}
	if warnPct <= 0 {
		warnPct = defaultRadarWarnPct
	}
	if val*100 >= limit*warnPct {
		pct := (val * 100) / limit
		if warnPct < defaultRadarWarnPct {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s %d/%d (%d%% hot-scope >=%d%% budget)", label, val, limit, pct, warnPct))
			return
		}
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s %d/%d (%d%% budget)", label, val, limit, pct))
	}
}

func resolveRadarPrimaryRoot(repoRoot, wtRoot string) string {
	for _, cand := range []string{wtRoot, repoRoot} {
		if cand != "" {
			if pr, err := workspace.FindRepoRoot(cand); err == nil && pr != "" {
				return pr
			}
		}
	}
	if repoRoot != "" {
		return repoRoot
	}
	return wtRoot
}

func evaluateFastHotScopeProbes(ctx *vscope.VerifyContext, absPath, relFile string, data []byte, res *FastFileRadarResult) {
	maxParams := polygate.ResolveThresholds(ctx).MaxFuncParams
	if maxParams <= 0 {
		maxParams = astdebt.MaxFunctionParams
	}
	res.Breaches = append(res.Breaches, astdebt.EvaluateParameterArityViolations(relFile, data, maxParams)...)
	if strings.EqualFold(filepath.Ext(absPath), ".go") {
		scanGoHotScopeProbes(absPath, relFile, data, res)
		return
	}
	scanPolyglotHotScopeProbes(absPath, relFile, data, res)
}

func scanGoHotScopeProbes(absPath, relFile string, data []byte, res *FastFileRadarResult) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, absPath, data, parser.ParseComments)
	if err != nil {
		return
	}
	CheckGoUncheckedErrorsInFile(node, fset, relFile, &res.Breaches)
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil && len(fn.Body.List) == 0 {
			res.Breaches = append(res.Breaches, fmt.Sprintf("%s:function %s is an empty stub (0 statements)", relFile, fn.Name.Name))
		}
	}
}

func scanPolyglotHotScopeProbes(absPath, relFile string, data []byte, res *FastFileRadarResult) {
	engine, err := polyast.GetDefaultEngine()
	if err != nil || engine == nil {
		return
	}
	rep, pErr := engine.ParseAndEvaluate(context.Background(), absPath, data)
	if pErr != nil || rep == nil {
		return
	}
	for _, fnName := range rep.EmptyBlocks {
		res.Breaches = append(res.Breaches, fmt.Sprintf("%s:function %s is an empty stub (0 statements)", relFile, fnName))
	}
	for _, skip := range rep.SkippedTests {
		res.Breaches = append(res.Breaches, fmt.Sprintf("%s: test_skip_reward_hack (%s)", relFile, skip))
	}
}
