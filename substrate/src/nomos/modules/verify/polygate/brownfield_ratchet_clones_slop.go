package polygate

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func resolveMinCloneLines(thresh astdebt.Thresholds) int {
	if thresh.MinCloneLines > 0 {
		return thresh.MinCloneLines
	}
	return astdebt.DefaultMinCloneLines
}

// EvaluateRatchetedCloneViolations detects Type-2/Type-3 structural clones with brownfield diff ratcheting (@intent nomos_intent_traceability_spec.md).
func EvaluateRatchetedCloneViolations(ctx *vscope.VerifyContext, root string, sources map[string][]byte, thresh astdebt.Thresholds) []string {
	if len(sources) == 0 || IsUpstreamSurgicalRatchet(ctx) {
		return nil
	}
	if vscope.IsBrownfieldRatchetActive(ctx) {
		if ctx != nil && (ctx.IsBaseline || ctx.AllFiles) {
			return nil
		}
		if changed, base := partitionChangedAndBaselineSources(ctx, root, sources); len(changed) > 0 {
			return detectNetNewCloneViolations(changed, base, thresh)
		}
		return nil
	}
	if target := selectCloneOrSlopNonRatchetSources(ctx, root, sources); len(target) > 0 {
		return astdebt.FormatCloneViolations(astdebt.DetectStructuralClones(target, resolveMinCloneLines(thresh)))
	}
	return nil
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
		return evaluateNetNewBrownfieldSlop(ctx, root, collectChangedSources(ctx, root, sources))
	}
	if target := selectCloneOrSlopNonRatchetSources(ctx, root, sources); len(target) > 0 {
		return astdebt.DetectPolyglotDesignSlop(root, target)
	}
	return nil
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
	changed := make(map[string][]byte)
	base := make(map[string][]byte)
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
	err := vscope.WalkTargetFiles(ctx, root, func(path string, _ os.FileInfo, walkErr error) error {
		if walkErr != nil || !IsPolyglotTargetFile(path) {
			return nil
		}
		lines := 0
		if raw, rErr := os.ReadFile(path); rErr == nil {
			lines = CountBytesLines(raw)
		}
		metrics = append(metrics, astdebt.FileMetric{Name: RelativeOrFullPath(root, path), LOC: lines})
		return nil
	})
	return metrics, err
}

// CollectPolyglotTargetSources walks target polyglot files and loads their raw source bytes (@intent nomos_intent_traceability_spec.md).
func CollectPolyglotTargetSources(ctx *vscope.VerifyContext, root string) (map[string][]byte, error) {
	sources := make(map[string][]byte)
	err := vscope.WalkTargetFiles(ctx, root, func(path string, _ os.FileInfo, walkErr error) error {
		if walkErr != nil || !IsPolyglotTargetFile(path) {
			return nil
		}
		if content, rErr := os.ReadFile(path); rErr == nil {
			sources[RelativeOrFullPath(root, path)] = content
		}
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
	minLines := resolveMinCloneLines(thresh)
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
		spec := corpusCloneWalkSpec{
			absRoot:   absRoot,
			focusNorm: focusNorm,
			langs:     langs,
			minLines:  minLines,
			visit:     visit,
		}
		_ = workspace.WalkWithExcludes(absRoot, vscope.ResolveScopeExcludes(ctx, absRoot, absRoot), spec.visitPath) // best-effort corpus walk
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
	if raw, err := os.ReadFile(path); err == nil && CountBytesLines(raw) >= s.minLines {
		s.visit(normRel, raw)
	}
	return nil
}

func detectNetNewCloneViolations(changedSources, baseSources map[string][]byte, thresh astdebt.Thresholds) []string {
	minLines := resolveMinCloneLines(thresh)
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

var (
	stylesheetIgnoredSegments = strings.Fields(
		"/node_modules/ /dist/ /build/ /.svelte-kit/ /static/ /public/ /vendor/ /testdata/ /worktrees/",
	)
	stylesheetEntrypointBases = strings.Fields(
		"app.css global.css globals.css index.css main.css reset.css tokens.css variables.css tailwind.css theme.css",
	)
	stylesheetReferenceExts = strings.Fields(
		".svelte .ts .tsx .js .jsx .mjs .css .html .go .svx .md",
	)
)

func mergeUniqueSorted(a, b []string) []string {
	merged := make(map[string]bool, len(a)+len(b))
	for _, s := range slices.Concat(a, b) {
		merged[s] = true
	}
	return SortedSetKeys(merged)
}

func isTrackedStylesheetCandidate(root, path string) (string, bool) {
	if !strings.EqualFold(filepath.Ext(path), ".css") || strings.HasSuffix(strings.ToLower(filepath.Base(path)), ".min.css") {
		return "", false
	}
	relSlash := RelativeOrFullPath(root, path)
	if !strings.HasPrefix(relSlash, "substrate/") && !strings.HasPrefix(relSlash, "src/") {
		return "", false
	}
	wrapped := "/" + relSlash
	for _, seg := range stylesheetIgnoredSegments {
		if strings.Contains(wrapped, seg) {
			return "", false
		}
	}
	return relSlash, true
}

func findUnreferencedStylesheets(_ *vscope.VerifyContext, root string) []string {
	candidates := make(map[string]string)
	walkWorkspaceMatch(root, func(path string, _ fs.DirEntry) bool {
		if relSlash, ok := isTrackedStylesheetCandidate(root, path); ok {
			base := filepath.Base(path)
			if !slices.Contains(stylesheetEntrypointBases, strings.ToLower(base)) {
				candidates[relSlash] = base
			}
		}
		return false
	})
	if len(candidates) == 0 {
		return nil
	}
	unreferenced := make(map[string]bool, len(candidates))
	for rel := range candidates {
		unreferenced[rel] = true
	}
	walkWorkspaceMatch(root, func(path string, _ fs.DirEntry) bool {
		if !slices.Contains(stylesheetReferenceExts, strings.ToLower(filepath.Ext(path))) {
			return false
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		relSlash := RelativeOrFullPath(root, path)
		text := string(raw)
		for ownerRel, base := range candidates {
			if unreferenced[ownerRel] && relSlash != ownerRel && strings.Contains(text, base) {
				delete(unreferenced, ownerRel)
			}
		}
		return len(unreferenced) == 0
	})
	return SortedSetKeys(unreferenced)
}

func evaluateStylesheetLOCViolations(ctx *vscope.VerifyContext, root string) []string {
	var violations []string
	walkWorkspaceMatch(root, func(path string, _ fs.DirEntry) bool {
		relSlash, ok := isTrackedStylesheetCandidate(root, path)
		if !ok {
			return false
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		if loc := CountBytesLines(raw); loc > MaxStylesheetFileLOC {
			if v := formatStylesheetLOCViolation(ctx, root, path, relSlash, loc); v != "" {
				violations = append(violations, v)
			}
		}
		return false
	})
	sort.Strings(violations)
	return violations
}

func formatStylesheetLOCViolation(
	ctx *vscope.VerifyContext,
	root string,
	absPath string,
	relSlash string,
	loc int,
) string {
	const recipe = "prune dead selectors or extract cohesive @import partials below 1200 LOC"
	if isDirRatchetActive(ctx, root) {
		if baseBytes, ok := LoadBaselineFileBytes(ctx, root, absPath); ok {
			ceil := MaxInt(MaxStylesheetFileLOC, CountBytesLines(baseBytes))
			if loc <= ceil {
				return ""
			}
			return fmt.Sprintf("%s is %d LOC (exceeds brownfield stylesheet ceiling %d, max %d) -> [1-TURN RECIPE: %s]", relSlash, loc, ceil, MaxStylesheetFileLOC, recipe)
		}
	}
	return fmt.Sprintf("%s is %d LOC (exceeds stylesheet ceiling %d) -> [1-TURN RECIPE: %s]", relSlash, loc, MaxStylesheetFileLOC, recipe)
}
