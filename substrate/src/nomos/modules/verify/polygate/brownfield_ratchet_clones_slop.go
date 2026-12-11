package polygate

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// EvaluateRatchetedCloneViolations detects Type-2/Type-3 structural clones with brownfield diff ratcheting (@intent nomos_intent_traceability_spec.md).
func EvaluateRatchetedCloneViolations(ctx *vscope.VerifyContext, root string, sources map[string][]byte, thresh astdebt.Thresholds) []string {
	if len(sources) == 0 || IsUpstreamSurgicalRatchet(ctx) {
		return nil
	}
	if vscope.IsBrownfieldRatchetActive(ctx) {
		if ctx != nil && (ctx.IsBaseline || ctx.AllFiles) {
			return nil
		}
		changed, base := partitionChangedAndBaselineSources(ctx, root, sources)
		if len(changed) == 0 {
			return nil
		}
		return detectNetNewCloneViolations(changed, base, thresh)
	}
	target := selectCloneOrSlopNonRatchetSources(ctx, root, sources)
	if len(target) == 0 {
		return nil
	}
	minLines := thresh.MinCloneLines
	if minLines <= 0 {
		minLines = astdebt.DefaultMinCloneLines
	}
	return astdebt.FormatCloneViolations(astdebt.DetectStructuralClones(target, minLines))
}

// EvaluateRatchetedDesignSlopViolations detects polyglot wrapper and idiom design slop with brownfield ratcheting (@intent nomos_intent_traceability_spec.md).
func EvaluateRatchetedDesignSlopViolations(ctx *vscope.VerifyContext, root string, sources map[string][]byte) []string {
	if len(sources) == 0 || IsUpstreamSurgicalRatchet(ctx) {
		return nil
	}
	if vscope.IsBrownfieldRatchetActive(ctx) {
		if ctx != nil && (ctx.IsBaseline || ctx.AllFiles) {
			return nil
		}
		changed := collectChangedSources(ctx, root, sources)
		return evaluateNetNewBrownfieldSlop(ctx, root, changed)
	}
	target := selectCloneOrSlopNonRatchetSources(ctx, root, sources)
	if len(target) == 0 {
		return nil
	}
	return astdebt.DetectPolyglotDesignSlop(root, target)
}

// EvaluateNetNewBrownfieldClonesAndSlop detects net-new structural clones and polyglot design slop on modified files.
func EvaluateNetNewBrownfieldClonesAndSlop(ctx *vscope.VerifyContext, root string, changedSources, baseSources map[string][]byte, thresh astdebt.Thresholds) []string {
	if len(changedSources) == 0 || IsUpstreamSurgicalRatchet(ctx) || (ctx != nil && (ctx.IsBaseline || ctx.AllFiles)) {
		return nil
	}
	violations := detectNetNewCloneViolations(changedSources, baseSources, thresh)
	return append(violations, evaluateNetNewBrownfieldSlop(ctx, root, changedSources)...)
}

func evaluateNetNewBrownfieldSlop(ctx *vscope.VerifyContext, root string, changedSources map[string][]byte) []string {
	var violations []string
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

func partitionChangedAndBaselineSources(ctx *vscope.VerifyContext, root string, sources map[string][]byte) (map[string][]byte, map[string][]byte) {
	changed, base := make(map[string][]byte), make(map[string][]byte)
	for rel, curBytes := range sources {
		absPath := filepath.Join(root, rel)
		baseBytes, ok := LoadBaselineFileBytes(ctx, root, absPath)
		if !ok {
			changed[rel] = curBytes
			continue
		}
		if !bytes.Equal(curBytes, baseBytes) {
			changed[rel] = curBytes
			base[rel] = baseBytes
		}
	}
	return changed, base
}

func selectCloneOrSlopNonRatchetSources(ctx *vscope.VerifyContext, root string, sources map[string][]byte) map[string][]byte {
	if vscope.IsWorktreeContext(ctx, root) {
		return sources
	}
	modSet := resolveNonWorktreeModifiedSet(ctx, root)
	if len(modSet) == 0 {
		return nil
	}
	sub := make(map[string][]byte)
	for rel, src := range sources {
		if modSet[filepath.ToSlash(filepath.Clean(rel))] {
			sub[rel] = src
		}
	}
	return sub
}

func isBrownfieldSlopCandidate(rel string) bool {
	ext := filepath.Ext(rel)
	return !strings.EqualFold(ext, astdebt.ExtGo) && !strings.EqualFold(ext, astdebt.ExtSvelte) && IsPolyglotTargetFile(rel)
}

func collectChangedSources(ctx *vscope.VerifyContext, root string, sources map[string][]byte) map[string][]byte {
	changed := make(map[string][]byte)
	for rel, curBytes := range sources {
		baseBytes, ok := LoadBaselineFileBytes(ctx, root, filepath.Join(root, rel))
		if !ok || !bytes.Equal(curBytes, baseBytes) {
			changed[rel] = curBytes
		}
	}
	return changed
}

// CollectFileLOCMetrics walks target polyglot files and collects single-file LOC metrics (@intent nomos_intent_traceability_spec.md).
func CollectFileLOCMetrics(ctx *vscope.VerifyContext, root string) ([]astdebt.FileMetric, error) {
	var metrics []astdebt.FileMetric
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || !IsPolyglotTargetFile(path) {
			return nil
		}
		raw, rErr := os.ReadFile(path)
		lines := 0
		if rErr == nil {
			lines = CountBytesLines(raw)
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		metrics = append(metrics, astdebt.FileMetric{Name: rel, LOC: lines})
		return nil
	})
	return metrics, err
}

// CollectPolyglotTargetSources walks target polyglot files and loads their raw source bytes (@intent nomos_intent_traceability_spec.md).
func CollectPolyglotTargetSources(ctx *vscope.VerifyContext, root string) (map[string][]byte, error) {
	sources := make(map[string][]byte)
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || !IsPolyglotTargetFile(path) {
			return nil
		}
		content, rErr := os.ReadFile(path)
		if rErr != nil {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		sources[rel] = content
		return nil
	})
	return sources, err
}

// EvaluateCrossCorpusCloneViolations detects net-new clones introduced across the wider repository corpus (@intent nomos_intent_traceability_spec.md).
func EvaluateCrossCorpusCloneViolations(ctx *vscope.VerifyContext, root string, sources map[string][]byte, thresh astdebt.Thresholds) []string {
	if len(sources) == 0 || (ctx != nil && ctx.AllFiles) || vscope.ResolveEffectiveVerifyScope(ctx) == config.VerifyScopeRepo || IsUpstreamSurgicalRatchet(ctx) {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = root
	}
	minLines := thresh.MinCloneLines
	if minLines <= 0 {
		minLines = astdebt.DefaultMinCloneLines
	}
	focusNorm := make(map[string]bool, len(sources))
	baseSources := make(map[string][]byte, len(sources))
	for rel := range sources {
		norm := filepath.ToSlash(filepath.Clean(rel))
		focusNorm[norm] = true
		if b, ok := LoadBaselineFileBytes(ctx, root, filepath.Join(root, rel)); ok {
			baseSources[norm] = b
		}
	}
	groups := astdebt.DetectFocusedCorpusClones(sources, baseSources, minLines, func(langs map[string]bool, visit func(relPath string, src []byte)) {
		excludes := vscope.ResolveScopeExcludes(ctx, absRoot, absRoot)
		spec := corpusCloneWalkSpec{absRoot: absRoot, focusNorm: focusNorm, langs: langs, minLines: minLines, visit: visit}
		if wErr := workspace.WalkWithExcludes(absRoot, excludes, spec.visitPath); wErr != nil {
			return
		}
	})
	return astdebt.FormatCloneViolations(groups)
}

type corpusCloneWalkSpec struct {
	absRoot   string
	focusNorm map[string]bool
	langs     map[string]bool
	minLines  int
	visit     func(string, []byte)
}

func (s corpusCloneWalkSpec) visitPath(path string, info os.FileInfo, walkErr error) error {
	if walkErr != nil || info == nil || info.IsDir() || !IsPolyglotTargetFile(path) {
		return nil
	}
	rel, rErr := filepath.Rel(s.absRoot, path)
	if rErr != nil {
		return nil
	}
	normRel := filepath.ToSlash(filepath.Clean(rel))
	if s.focusNorm[normRel] || !s.langs[astdebt.CloneLangFamily(normRel)] {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil || CountBytesLines(raw) < s.minLines {
		return nil
	}
	s.visit(normRel, raw)
	return nil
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
