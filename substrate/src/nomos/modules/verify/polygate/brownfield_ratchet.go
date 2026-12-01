// Package polygate executes polyglot toolchain runners, coverage gates, and brownfield baseline ratchets.
package polygate

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func resolveGitTreeRootForPath(ctx *vscope.VerifyContext, fallbackRoot, absFile string) string {
	var wt, repo string
	if ctx != nil {
		wt, repo = ctx.WorktreePath, ctx.RepoRoot
	}
	for _, c := range []string{wt, fallbackRoot, repo} {
		if c != "" {
			if absC, err := filepath.Abs(c); err == nil && vscope.HasGitMetadata(absC) && isWithinOrEqualDir(absFile, absC) {
				return absC
			}
		}
	}
	if wtRoot, err := workspace.FindWorkingTreeRoot(filepath.Dir(absFile)); err == nil && vscope.HasGitMetadata(wtRoot) {
		return wtRoot
	}
	return ""
}

func isWithinOrEqualDir(absFile, absDir string) bool {
	return absFile == absDir || strings.HasPrefix(absFile, absDir+string(filepath.Separator))
}

func resolveBaselineCommitRef(ctx *vscope.VerifyContext, gitRoot string) string {
	refs := workspace.DefaultBaseBranchRefs()
	if cfg := vscope.ResolveVerifyConfig(ctx); cfg != nil && strings.TrimSpace(cfg.DefaultBranch) != "" {
		refs = append([]string{strings.TrimSpace(cfg.DefaultBranch)}, refs...)
	}
	for _, ref := range refs {
		if out, err := workspace.RunSafeGit(gitRoot, "merge-base", "HEAD", ref); err == nil {
			if sha := strings.TrimSpace(string(out)); sha != "" {
				return sha
			}
		}
	}
	if !vscope.IsWorktreeContext(ctx, gitRoot) {
		if out, err := workspace.RunSafeGit(gitRoot, "rev-parse", "--verify", "HEAD"); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

func resolveBaselineGitRel(ctx *vscope.VerifyContext, fallbackRoot, targetPath string) (string, string, string, bool) {
	absFile, err := filepath.Abs(targetPath)
	gitRoot := resolveGitTreeRootForPath(ctx, fallbackRoot, absFile)
	baseRef := resolveBaselineCommitRef(ctx, gitRoot)
	rel, rErr := filepath.Rel(gitRoot, absFile)
	if err != nil || gitRoot == "" || baseRef == "" || rErr != nil || strings.HasPrefix(rel, "..") {
		return "", "", "", false
	}
	return gitRoot, baseRef, filepath.ToSlash(rel), true
}

// LoadBaselineFileBytes reads targetPath from the closest Git baseline commit, resolving renames when moved.
func LoadBaselineFileBytes(ctx *vscope.VerifyContext, fallbackRoot, targetPath string) ([]byte, bool) {
	gitRoot, baseRef, relSlash, ok := resolveBaselineGitRel(ctx, fallbackRoot, targetPath)
	if !ok {
		return nil, false
	}
	if out, sErr := workspace.RunSafeGit(gitRoot, "show", baseRef+":"+relSlash); sErr == nil {
		return out, true
	}
	if oldRel := vscope.ResolveRenamedBaselinePath(ctx, gitRoot, baseRef, relSlash); oldRel != "" && oldRel != relSlash {
		renamedOut, rShowErr := workspace.RunSafeGit(gitRoot, "show", baseRef+":"+oldRel)
		return renamedOut, rShowErr == nil
	}
	return nil, false
}

// ParseBaselineFunctions parses baseline function metrics for Go or polyglot source bytes.
func ParseBaselineFunctions(absPath, rel string, content []byte) map[string]astdebt.FunctionMetric {
	var list []astdebt.FunctionMetric
	if strings.HasSuffix(absPath, ".go") {
		fset := token.NewFileSet()
		if node, err := parser.ParseFile(fset, absPath, content, 0); err == nil {
			CollectFunctionMetrics(node, fset, rel, &list)
		}
	} else {
		CollectPolyglotComplexityFromBytes(absPath, rel, content, &list)
	}
	byName := make(map[string]astdebt.FunctionMetric, len(list))
	for _, fn := range list {
		if prev, exists := byName[fn.Name]; exists {
			fn.Complexity = MaxInt(prev.Complexity, fn.Complexity)
			fn.LOC = MaxInt(prev.LOC, fn.LOC)
		}
		byName[fn.Name] = fn
	}
	return byName
}

// FilterRatchetedFileLOC filters file LOC metrics against brownfield baseline ceilings.
func FilterRatchetedFileLOC(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric, thresh astdebt.Thresholds) []astdebt.FileMetric {
	if !vscope.IsBrownfieldRatchetActive(ctx) {
		return metrics
	}
	var filtered []astdebt.FileMetric
	for _, m := range metrics {
		if m.LOC <= thresh.MaxFileLOC {
			continue
		}
		baseBytes, ok := LoadBaselineFileBytes(ctx, root, filepath.Join(root, m.Name))
		if !ok {
			filtered = append(filtered, m)
		} else if !IsUpstreamSurgicalRatchet(ctx) {
			allowed := thresh.MaxFileLOC
			if baseLOC := CountBytesLines(baseBytes); baseLOC > allowed {
				allowed = baseLOC + thresh.MaxFuncLOC
			}
			if m.LOC > allowed {
				filtered = append(filtered, m)
			}
		}
	}
	return filtered
}

// FilterRatchetedComplexity filters function complexity and LOC metrics against brownfield baselines.
func FilterRatchetedComplexity(ctx *vscope.VerifyContext, root string, funcs []astdebt.FunctionMetric, thresh astdebt.Thresholds) ([]astdebt.FunctionMetric, bool) {
	if !vscope.IsBrownfieldRatchetActive(ctx) {
		return filterNonRatchetComplexity(ctx, root, funcs)
	}
	baseCache := make(map[string]map[string]astdebt.FunctionMetric)
	var out []astdebt.FunctionMetric
	for _, fn := range funcs {
		effMax := astdebt.EffectiveMaxComplexity(fn.File, thresh.MaxComplexity)
		if fn.Complexity <= effMax && fn.LOC <= thresh.MaxFuncLOC {
			continue
		}
		if adj, keep := adjustFuncAgainstBaseline(ctx, root, fn, effMax, thresh.MaxFuncLOC, baseCache); keep {
			out = append(out, adj)
		}
	}
	return out, false
}

func filterNonRatchetComplexity(ctx *vscope.VerifyContext, root string, funcs []astdebt.FunctionMetric) ([]astdebt.FunctionMetric, bool) {
	if vscope.IsWorktreeContext(ctx, root) {
		return funcs, true
	}
	modSet := resolveNonWorktreeModifiedSet(ctx, root)
	if len(modSet) == 0 {
		return funcs, false
	}
	var sub []astdebt.FunctionMetric
	for _, fn := range funcs {
		if modSet[filepath.ToSlash(filepath.Clean(fn.File))] {
			sub = append(sub, fn)
		}
	}
	return sub, true
}

func adjustFuncAgainstBaseline(ctx *vscope.VerifyContext, root string, fn astdebt.FunctionMetric, effMax, maxLOC int, cache map[string]map[string]astdebt.FunctionMetric) (astdebt.FunctionMetric, bool) {
	baseMap, loaded := cache[fn.File]
	if !loaded {
		absPath := filepath.Join(root, fn.File)
		if baseBytes, ok := LoadBaselineFileBytes(ctx, root, absPath); ok {
			baseMap = ParseBaselineFunctions(absPath, fn.File, baseBytes)
		}
		cache[fn.File] = baseMap
	}
	if baseMap == nil {
		return fn, true
	}
	baseFn := baseMap[fn.Name]
	if fn.Complexity <= MaxInt(effMax, baseFn.Complexity) {
		fn.Complexity = effMax
	}
	if fn.LOC <= MaxInt(maxLOC, baseFn.LOC) {
		fn.LOC = maxLOC
	}
	return fn, fn.Complexity > effMax || fn.LOC > maxLOC
}

func resolveNonWorktreeModifiedSet(ctx *vscope.VerifyContext, root string) map[string]bool {
	if ctx == nil || ctx.IsBaseline || ctx.AllFiles || !vscope.HasGitMetadata(root) {
		return nil
	}
	modified := vscope.GetModifiedFilesInScope(ctx, root)
	if len(modified) == 0 {
		return nil
	}
	set := make(map[string]bool, len(modified))
	for _, m := range modified {
		set[filepath.ToSlash(filepath.Clean(m))] = true
	}
	return set
}

// IndexBaselineFunctionDebts indexes baseline function debt entries by function name.
func IndexBaselineFunctionDebts(funcs []astdebt.FunctionDebt) map[string]astdebt.FunctionDebt {
	byName := make(map[string]astdebt.FunctionDebt, len(funcs))
	for _, bfn := range funcs {
		if prev, exists := byName[bfn.Name]; exists {
			bfn.LOC = MaxInt(prev.LOC, bfn.LOC)
			bfn.Complexity = MaxInt(prev.Complexity, bfn.Complexity)
		}
		byName[bfn.Name] = bfn
	}
	return byName
}

// EvaluateRatchetedCDSViolations evaluates cognitive debt, clone, and design-slop ratchets across target metrics.
func EvaluateRatchetedCDSViolations(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric, sources map[string][]byte, thresh astdebt.Thresholds) []string {
	if !vscope.IsBrownfieldRatchetActive(ctx) {
		return evaluateNonRatchetCDS(ctx, root, metrics, sources, thresh)
	}
	var newFileMetrics []astdebt.FileMetric
	changedSources, baseSources := make(map[string][]byte), make(map[string][]byte)
	var violations []string
	for _, m := range metrics {
		absPath := filepath.Join(root, m.Name)
		baseBytes, ok := LoadBaselineFileBytes(ctx, root, absPath)
		if !ok {
			newFileMetrics = append(newFileMetrics, m)
			changedSources[m.Name] = sources[m.Name]
			continue
		}
		if !bytes.Equal(sources[m.Name], baseBytes) {
			changedSources[m.Name] = sources[m.Name]
			baseSources[m.Name] = baseBytes
		}
		if !IsUpstreamSurgicalRatchet(ctx) {
			if recipe := evaluateSingleRatchetedCDS(m, absPath, sources[m.Name], baseBytes, thresh); recipe != "" {
				violations = append(violations, recipe)
			}
		}
	}
	violations = append(violations, astdebt.EnrichCDSViolations(root, newFileMetrics, sources, thresh, false)...)
	return append(violations, EvaluateNetNewBrownfieldClonesAndSlop(ctx, root, changedSources, baseSources, thresh)...)
}

func evaluateNonRatchetCDS(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric, sources map[string][]byte, thresh astdebt.Thresholds) []string {
	if vscope.IsWorktreeContext(ctx, root) {
		return astdebt.EnrichCDSViolations(root, metrics, sources, thresh, true)
	}
	modSet := resolveNonWorktreeModifiedSet(ctx, root)
	if len(modSet) == 0 {
		return astdebt.EnrichCDSViolations(root, metrics, sources, thresh, false)
	}
	var subMetrics []astdebt.FileMetric
	subSources := make(map[string][]byte)
	for _, m := range metrics {
		if modSet[filepath.ToSlash(filepath.Clean(m.Name))] {
			subMetrics = append(subMetrics, m)
			subSources[m.Name] = sources[m.Name]
		}
	}
	return astdebt.EnrichCDSViolations(root, subMetrics, subSources, thresh, true)
}

func evaluateSingleRatchetedCDS(m astdebt.FileMetric, absPath string, curSrc, baseBytes []byte, thresh astdebt.Thresholds) string {
	baseRep, err := astdebt.AnalyzeFileDebt(absPath, baseBytes, thresh.MaxComplexity, thresh.MaxFuncLOC)
	if err != nil || baseRep == nil {
		if m.CDS > thresh.MaxCDS {
			return fmt.Sprintf("%s has cognitive debt %d (exceeds max %d)", m.Name, m.CDS, thresh.MaxCDS)
		}
		return ""
	}
	if m.CDS <= MaxInt(thresh.MaxCDS, baseRep.DebtScore) {
		return ""
	}
	return formatRatchetedCDSRecipe(m.Name, curSrc, baseRep, thresh)
}

// PrescribeRatchetedCDSRecipe pinpoints the top offending function delta causing a brownfield dCDS breach (@intent intent.md software_physics_engine_spec.md polyglot_ast_gate_spec.md #FileDebtReport).
func PrescribeRatchetedCDSRecipe(relPath string, curSrc, baseSrc []byte, thresh astdebt.Thresholds) string {
	baseRep, bErr := astdebt.AnalyzeFileDebt(relPath, baseSrc, thresh.MaxComplexity, thresh.MaxFuncLOC)
	if bErr != nil || baseRep == nil {
		return fmt.Sprintf("%s exceeded brownfield cognitive debt ceiling", relPath)
	}
	return formatRatchetedCDSRecipe(relPath, curSrc, baseRep, thresh)
}

func formatRatchetedCDSRecipe(relPath string, curSrc []byte, baseRep *astdebt.FileDebtReport, thresh astdebt.Thresholds) string {
	curRep, cErr := astdebt.AnalyzeFileDebt(relPath, curSrc, thresh.MaxComplexity, thresh.MaxFuncLOC)
	if cErr != nil || curRep == nil {
		return fmt.Sprintf("%s exceeded brownfield cognitive debt ceiling", relPath)
	}
	ceil := MaxInt(thresh.MaxCDS, baseRep.DebtScore)
	dCDS := MaxInt(1, curRep.DebtScore-ceil)
	header := fmt.Sprintf("%s cognitive debt %d exceeds brownfield ceiling %d (dCDS %+d, baseline %d)", relPath, curRep.DebtScore, ceil, curRep.DebtScore-baseRep.DebtScore, baseRep.DebtScore)
	topFn, baseFn, fnDelta := selectTopOffendingFunctionDelta(curRep.Functions, baseRep.Functions)
	if topFn.Name == "" {
		return header
	}
	return fmt.Sprintf("%s -> [1-TURN RECIPE: %s (%s:%d-%d) added %+d CDS (LOC %d->%d, V(G) %d->%d); extract >=%d line(s) or >=%d branch(es) into helper %sStep() to restore dCDS <= 0]",
		header, topFn.Name, relPath, topFn.StartLine, topFn.EndLine, fnDelta, baseFn.LOC, topFn.LOC, baseFn.Complexity, topFn.Complexity, (dCDS+1)/2, (dCDS+9)/10, topFn.Name)
}

func selectTopOffendingFunctionDelta(curFns, baseFns []astdebt.FunctionDebt) (astdebt.FunctionDebt, astdebt.FunctionDebt, int) {
	baseMap := IndexBaselineFunctionDebts(baseFns)
	var bestCur, bestBase astdebt.FunctionDebt
	bestDelta := 0
	defThresh := astdebt.DefaultThresholds()
	for _, fn := range curFns {
		bfn := baseMap[fn.Name]
		baseScore := astdebt.CalculateFunctionDebt(bfn.LOC, bfn.Complexity, defThresh.MaxFuncLOC, defThresh.MaxComplexity)
		if bfn.DebtScore > 0 {
			baseScore = bfn.DebtScore
		}
		if delta := fn.DebtScore - baseScore; delta > bestDelta || (bestCur.Name == "" && fn.DebtScore > 0) {
			bestCur, bestBase, bestDelta = fn, bfn, delta
		}
	}
	return bestCur, bestBase, bestDelta
}

// EvaluateNetNewBrownfieldClonesAndSlop detects net-new structural clones and polyglot design slop on modified files.
func EvaluateNetNewBrownfieldClonesAndSlop(ctx *vscope.VerifyContext, root string, changedSources, baseSources map[string][]byte, thresh astdebt.Thresholds) []string {
	if len(changedSources) == 0 || IsUpstreamSurgicalRatchet(ctx) || (ctx != nil && (ctx.IsBaseline || ctx.AllFiles)) {
		return nil
	}
	violations := detectNetNewCloneViolations(changedSources, baseSources, thresh)
	for _, rel := range sortedMapKeys(changedSources) {
		if isBrownfieldSlopCandidate(rel) {
			cur := astdebt.DetectPolyglotDesignSlop(root, map[string][]byte{rel: changedSources[rel]})
			violations = append(violations, FilterNetNewLineViolations(ctx, root, filepath.Join(root, rel), cur, func(baseBytes []byte) []string {
				return astdebt.DetectPolyglotDesignSlop(root, map[string][]byte{rel: baseBytes})
			})...)
		}
	}
	return violations
}

func isBrownfieldSlopCandidate(rel string) bool {
	ext := filepath.Ext(rel)
	return !strings.EqualFold(ext, astdebt.ExtGo) && !strings.EqualFold(ext, astdebt.ExtSvelte) && IsPolyglotTargetFile(rel)
}

func detectNetNewCloneViolations(changedSources, baseSources map[string][]byte, thresh astdebt.Thresholds) []string {
	minLines := thresh.MinCloneLines
	if minLines <= 0 {
		minLines = astdebt.DefaultMinCloneLines
	}
	baseHashes := make(map[string]bool)
	for _, cg := range astdebt.DetectStructuralClones(baseSources, minLines) {
		baseHashes[cg.Hash] = true
	}
	var netNew []astdebt.CloneGroup
	for _, cg := range astdebt.DetectStructuralClones(changedSources, minLines) {
		if !baseHashes[cg.Hash] {
			netNew = append(netNew, cg)
		}
	}
	return astdebt.FormatCloneViolations(netNew)
}
