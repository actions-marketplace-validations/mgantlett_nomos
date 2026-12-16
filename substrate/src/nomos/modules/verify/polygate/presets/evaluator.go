// Package presets implements zero-LLM cross-language Law 4 boundary parity presets.
// @intent go_ssot_and_json_schema_spec.md #PolyglotPresetRule
// @intent polyglot_ast_gate_spec.md
package presets

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	extGo    = ".go"
	extTS    = ".ts"
	extTSX   = ".tsx"
	extJS    = ".js"
	extJSX   = ".jsx"
	extPy    = ".py"
	extYAML  = ".yaml"
	extYML   = ".yml"
	extJSON  = ".json"
	extSQL   = ".sql"
	extProto = ".proto"
)

type loadedFile struct {
	RelPath string
	Content string
}

// EvaluatePolyglotBoundaryPresets evaluates all declarative Law 4 polyglot presets offline (#PolyglotPresetRule).
func EvaluatePolyglotBoundaryPresets(root string, rules []config.PolyglotPresetRule, excludes []string) []string {
	if len(rules) == 0 {
		return nil
	}
	var violations []string
	for idx, rule := range rules {
		violations = append(violations, evaluateSinglePreset(root, idx, rule, excludes)...)
	}
	sort.Strings(violations)
	return violations
}

func evaluateSinglePreset(root string, idx int, rule config.PolyglotPresetRule, excludes []string) []string {
	label := presetLabel(idx, rule)
	kind := strings.ToLower(strings.TrimSpace(rule.Preset))
	if !config.IsValidPolyglotPreset(kind) {
		return []string{fmt.Sprintf("preset %s: unknown preset kind %q", label, rule.Preset)}
	}
	sourcePaths, srcErr := resolvePresetSourcePaths(root, kind, rule.Sources, excludes)
	if srcErr != nil {
		return []string{fmt.Sprintf("preset %s: %v", label, srcErr)}
	}
	if len(sourcePaths) == 0 {
		if len(rule.Sources) > 0 {
			return []string{fmt.Sprintf("preset %s: configured sources matched 0 contract files", label)}
		}
		return nil
	}
	consumerPaths, conErr := resolvePresetConsumerPaths(root, rule.Consumers, sourcePaths, excludes)
	if conErr != nil {
		return []string{fmt.Sprintf("preset %s: %v", label, conErr)}
	}
	sources, err := loadPresetFiles(root, sourcePaths)
	if err != nil {
		return []string{fmt.Sprintf("preset %s: failed reading source files: %v", label, err)}
	}
	consumers, err := loadPresetFiles(root, consumerPaths)
	if err != nil {
		return []string{fmt.Sprintf("preset %s: failed reading consumer files: %v", label, err)}
	}
	return dispatchPresetEvaluator(label, kind, rule, sources, consumers)
}

func dispatchPresetEvaluator(
	label string,
	kind string,
	rule config.PolyglotPresetRule,
	sources []loadedFile,
	consumers []loadedFile,
) []string {
	switch kind {
	case config.PolyglotPresetOpenAPI:
		return evaluateOpenAPIPreset(label, rule, sources, consumers)
	case config.PolyglotPresetSQLModel:
		return evaluateSQLModelPreset(label, rule, sources, consumers)
	case config.PolyglotPresetProtobuf:
		return evaluateProtobufPreset(label, rule, sources, consumers)
	case config.PolyglotPresetBackendStruct:
		return evaluateBackendStructPreset(label, rule, sources, consumers)
	default:
		return nil
	}
}

func presetLabel(idx int, rule config.PolyglotPresetRule) string {
	if trimmed := strings.TrimSpace(rule.Name); trimmed != "" {
		return fmt.Sprintf("%s (%s)", trimmed, strings.TrimSpace(rule.Preset))
	}
	return fmt.Sprintf("[%d:%s]", idx, strings.TrimSpace(rule.Preset))
}

func resolvePresetSourcePaths(root, kind string, configured, excludes []string) ([]string, error) {
	if len(configured) > 0 {
		return collectConfiguredPaths(root, configured, excludes, func(rel string) bool {
			return isPresetSourceExt(kind, rel)
		})
	}
	return discoverDefaultSources(root, kind, excludes), nil
}

func resolvePresetConsumerPaths(root string, configured, sourcePaths, excludes []string) ([]string, error) {
	sourceSet := make(map[string]bool, len(sourcePaths))
	for _, s := range sourcePaths {
		sourceSet[s] = true
	}
	filter := func(rel string) bool {
		return !sourceSet[rel] && isConsumerCodeExt(rel) && !isTestLikeRelPath(rel)
	}
	if len(configured) > 0 {
		return collectConfiguredPaths(root, configured, excludes, filter)
	}
	var out []string
	if err := workspace.WalkWithExcludes(root, excludes, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(root, path)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if filter(relSlash) {
			out = append(out, relSlash)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

func collectConfiguredPaths(
	root string,
	patterns []string,
	excludes []string,
	keep func(string) bool,
) ([]string, error) {
	seen := make(map[string]bool)
	var out []string
	for _, raw := range patterns {
		clean := filepath.ToSlash(strings.TrimSpace(raw))
		if clean == "" {
			continue
		}
		matches, err := expandPatternFiles(root, clean, excludes, keep)
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func expandPatternFiles(root, clean string, excludes []string, keep func(string) bool) ([]string, error) {
	if strings.ContainsAny(clean, "*?[") {
		return walkMatchingGlob(root, clean, excludes, keep)
	}
	full := filepath.Join(root, filepath.FromSlash(clean))
	info, err := os.Stat(full)
	if err != nil {
		return nil, fmt.Errorf("configured path %q not found", clean)
	}
	if !info.IsDir() {
		if keep(clean) {
			return []string{clean}, nil
		}
		return nil, nil
	}
	var files []string
	if wErr := workspace.WalkWithExcludes(full, excludes, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi == nil || fi.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if keep(relSlash) {
			files = append(files, relSlash)
		}
		return nil
	}); wErr != nil {
		return nil, wErr
	}
	return files, nil
}

func walkMatchingGlob(root, glob string, excludes []string, keep func(string) bool) ([]string, error) {
	var files []string
	if err := workspace.WalkWithExcludes(root, excludes, func(p string, fi os.FileInfo, wErr error) error {
		if wErr != nil || fi == nil || fi.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if config.MatchConfigGlob(glob, relSlash) && keep(relSlash) {
			files = append(files, relSlash)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return files, nil
}

func discoverDefaultSources(root, kind string, excludes []string) []string {
	var out []string
	if err := workspace.WalkWithExcludes(root, excludes, func(p string, fi os.FileInfo, wErr error) error {
		if wErr != nil || fi == nil || fi.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if matchesDefaultSourcePath(kind, relSlash) {
			out = append(out, relSlash)
		}
		return nil
	}); err != nil {
		return nil
	}
	sort.Strings(out)
	return out
}

func matchesDefaultSourcePath(kind, rel string) bool {
	lower := strings.ToLower(rel)
	base := filepath.Base(lower)
	switch kind {
	case config.PolyglotPresetOpenAPI:
		return (strings.HasPrefix(base, "openapi") || strings.HasPrefix(base, "swagger")) && isPresetSourceExt(kind, lower)
	case config.PolyglotPresetSQLModel:
		return strings.HasSuffix(lower, extSQL)
	case config.PolyglotPresetProtobuf:
		return strings.HasSuffix(lower, extProto)
	case config.PolyglotPresetBackendStruct:
		return !isTestLikeRelPath(lower) && (strings.HasSuffix(lower, extGo) || strings.HasSuffix(lower, extPy))
	default:
		return false
	}
}

func isPresetSourceExt(kind, rel string) bool {
	ext := strings.ToLower(filepath.Ext(rel))
	switch kind {
	case config.PolyglotPresetOpenAPI:
		return ext == extYAML || ext == extYML || ext == extJSON
	case config.PolyglotPresetSQLModel:
		return ext == extSQL
	case config.PolyglotPresetProtobuf:
		return ext == extProto
	case config.PolyglotPresetBackendStruct:
		return ext == extGo || ext == extPy
	default:
		return false
	}
}

func isConsumerCodeExt(rel string) bool {
	ext := strings.ToLower(filepath.Ext(rel))
	switch ext {
	case extGo, extTS, extTSX, extJS, extJSX, extPy:
		return true
	default:
		return false
	}
}

func isTestLikeRelPath(rel string) bool {
	lower := strings.ToLower(filepath.Base(rel))
	return strings.HasSuffix(lower, "_test.go") ||
		strings.HasPrefix(lower, "test_") ||
		strings.HasSuffix(lower, "_test.py") ||
		strings.Contains(lower, ".test.") ||
		strings.Contains(lower, ".spec.")
}

func loadPresetFiles(root string, relPaths []string) ([]loadedFile, error) {
	files := make([]loadedFile, 0, len(relPaths))
	for _, rel := range relPaths {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", rel, err)
		}
		files = append(files, loadedFile{RelPath: rel, Content: string(raw)})
	}
	return files, nil
}

// CheckPolyglotPresetsDowngrade rejects worktree nomos.yaml edits that drop or weaken trunk contracts.presets (#PolyglotPresetRule).
func CheckPolyglotPresetsDowngrade(trunkCfg, wtCfg *config.EcosystemConfig) string {
	if trunkCfg == nil || wtCfg == nil {
		return ""
	}
	trunkPresets := trunkCfg.Governance.QualityGates.GetContractsBoundary().Presets
	if len(trunkPresets) == 0 {
		return ""
	}
	wtPresets := wtCfg.Governance.QualityGates.GetContractsBoundary().Presets
	if len(wtPresets) < len(trunkPresets) {
		return "worktree nomos.yaml illegally removes governance.quality_gates.contracts.presets rules from trunk baseline"
	}
	for idx, baseRule := range trunkPresets {
		if msg := matchTrunkPresetRule(idx, baseRule, wtPresets); msg != "" {
			return msg
		}
	}
	return ""
}

func matchTrunkPresetRule(idx int, baseRule config.PolyglotPresetRule, wtPresets []config.PolyglotPresetRule) string {
	baseKind := strings.ToLower(strings.TrimSpace(baseRule.Preset))
	baseName := strings.TrimSpace(baseRule.Name)
	for _, candidate := range wtPresets {
		if strings.ToLower(strings.TrimSpace(candidate.Preset)) != baseKind {
			continue
		}
		if baseName != "" && strings.TrimSpace(candidate.Name) != baseName {
			continue
		}
		if baseRule.StrictFields && !candidate.StrictFields {
			return fmt.Sprintf("worktree nomos.yaml illegally weakens contracts.presets[%d].strict_fields from trunk baseline (true -> false)", idx)
		}
		if !stringSliceSuperset(candidate.Sources, baseRule.Sources) {
			return fmt.Sprintf("worktree nomos.yaml illegally drops contracts.presets[%d].sources from trunk baseline", idx)
		}
		if !stringSliceSuperset(candidate.Consumers, baseRule.Consumers) {
			return fmt.Sprintf("worktree nomos.yaml illegally drops contracts.presets[%d].consumers from trunk baseline", idx)
		}
		return ""
	}
	return fmt.Sprintf("worktree nomos.yaml illegally removes or alters contracts.presets[%d] (%s) from trunk baseline", idx, baseKind)
}

func stringSliceSuperset(candidate, required []string) bool {
	if len(required) == 0 {
		return true
	}
	have := make(map[string]bool, len(candidate))
	for _, s := range candidate {
		have[strings.TrimSpace(s)] = true
	}
	for _, req := range required {
		if !have[strings.TrimSpace(req)] {
			return false
		}
	}
	return true
}
