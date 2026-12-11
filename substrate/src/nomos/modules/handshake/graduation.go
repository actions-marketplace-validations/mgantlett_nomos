// @intent nomos_controlled_technical_english_spec.md
package handshake

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	maxSurfaceScanEntries = 2000
	baselineDebtLocLimit  = 400
)

var handshakeUIExts = map[string]bool{
	".svelte": true,
	".tsx":    true,
	".jsx":    true,
	".vue":    true,
}

// DetectAutoArmedSurfaces returns deterministic surface gates auto-armed for repoRoot.
func DetectAutoArmedSurfaces(repoRoot string, cfg *config.EcosystemConfig) []string {
	cleanRoot := strings.TrimSpace(repoRoot)
	if cleanRoot == "" {
		return nil
	}
	if cfg == nil {
		cfg = config.DefaultNomosConfig()
	}
	var surfaces []string
	cb := cfg.Governance.QualityGates.GetContractsBoundary()
	if !cb.Infra.IsExplicitlyDisabled() && hasEnvDeclSurface(cleanRoot, cb.Infra) {
		surfaces = append(surfaces, "infra_ingress (.env.example)")
	}
	if !cb.Membrane.IsExplicitlyDisabled() {
		if uiLabel := detectUISurfaceLabel(cleanRoot, cb.Membrane, cfg.Governance.QualityGates.Exclude); uiLabel != "" {
			surfaces = append(surfaces, uiLabel)
		}
	}
	if hasSchemaContractSurface(cleanRoot, cb.Contracts) {
		surfaces = append(surfaces, "contract_parity (schema)")
	}
	if hasIntentSurface(cleanRoot, cfg.Governance.QualityGates.IntentSourceRoots) {
		surfaces = append(surfaces, "intent_steelman (intent/)")
	}
	return surfaces
}

// BuildEarnedGraduationAction returns at most one earned maturity graduation affordance for the coding agent.
func BuildEarnedGraduationAction(repoRoot string, cfg *config.EcosystemConfig, bf *BrownfieldTopologyBrief, activeWorktrees []string) *types.ActionAffordance {
	if cfg == nil || strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	isStrict := cfg.Governance.QualityGates.StrictMode
	isWorktreeMode := cfg.Governance.Boundary.EffectiveIsolationMode() == config.IsolationModeWorktree
	if isStrict && isWorktreeMode {
		return nil
	}
	if !isStrict && !hasLegacyBaselineDebt(repoRoot, cfg, bf) {
		return &types.ActionAffordance{
			Command: "nomos init --strict",
			Summary: "Repo has zero legacy baseline debt; graduate to full strict ceilings",
			Phase:   types.PhasePlan,
		}
	}
	if !isWorktreeMode && hasConcurrentBranchesOrWorktrees(repoRoot, cfg.DefaultBranch, activeWorktrees) {
		return &types.ActionAffordance{
			Command: "nomos init --worktrees",
			Summary: "Multiple concurrent branches/tasks detected; unlock hermetic parallel worktrees",
			Phase:   types.PhasePlan,
		}
	}
	if !isStrict && len(cfg.Governance.QualityGates.IntentSourceRoots) == 0 && hasSpecDirectory(repoRoot) {
		return &types.ActionAffordance{
			Command: "nomos init --strict",
			Summary: "Spec directory detected; configure intent_source_roots for deterministic traceability",
			Phase:   types.PhasePlan,
		}
	}
	return nil
}

func appendGraduationOrientation(event *HandshakeEvent, treeRoot, primaryRoot string, activeWorktrees []string) {
	if event == nil {
		return
	}
	cfg := loadHandshakeConfig(treeRoot, primaryRoot)
	event.AutoArmedSurfaces = DetectAutoArmedSurfaces(primaryRoot, cfg)
	if event.ActiveTask != "" || activeWorktreeRoot(treeRoot, event.ActiveTask) != "" {
		return
	}
	grad := BuildEarnedGraduationAction(primaryRoot, cfg, event.BrownfieldTopology, activeWorktrees)
	if grad == nil {
		return
	}
	for _, existing := range event.NextActions {
		if existing.Command == grad.Command {
			return
		}
	}
	event.NextActions = append(event.NextActions, *grad)
}

func loadHandshakeConfig(treeRoot, primaryRoot string) *config.EcosystemConfig {
	for _, dir := range []string{treeRoot, primaryRoot} {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		if cfg, err := config.LoadConfig(dir); err == nil && cfg != nil {
			return cfg
		}
	}
	return config.DefaultNomosConfig()
}

func hasEnvDeclSurface(repoRoot string, infra config.InfraConfig) bool {
	if len(infra.EnvDeclarations) > 0 {
		for _, rel := range infra.EnvDeclarations {
			if fi, err := os.Stat(filepath.Join(repoRoot, rel)); err == nil && !fi.IsDir() {
				return true
			}
		}
		return infra.Enabled
	}
	fi, err := os.Stat(filepath.Join(repoRoot, ".env.example"))
	return (err == nil && !fi.IsDir()) || infra.Enabled
}

func detectUISurfaceLabel(repoRoot string, membrane *config.MembraneConfig, excludes []string) string {
	var roots []string
	if membrane != nil {
		roots = membrane.FrontendRoots
	}
	exts := make(map[string]bool)
	entries := 0
	if err := walkBoundedUISurface(repoRoot, excludes, roots, &entries, exts); err != nil || len(exts) == 0 {
		return ""
	}
	sorted := make([]string, 0, len(exts))
	for ext := range exts {
		sorted = append(sorted, ext)
	}
	sort.Strings(sorted)
	return fmt.Sprintf("ui_anti_mask (%s)", strings.Join(sorted, "/"))
}

func walkBoundedUISurface(repoRoot string, excludes, roots []string, entries *int, exts map[string]bool) error {
	return workspace.WalkWithExcludes(repoRoot, excludes, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			if shouldSkipSurfaceDir(repoRoot, path, info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		*entries++
		if *entries > maxSurfaceScanEntries {
			return filepath.SkipAll
		}
		ext := strings.ToLower(filepath.Ext(info.Name()))
		if !handshakeUIExts[ext] || workspace.IsTestFileName(info.Name()) {
			return nil
		}
		rel, rErr := filepath.Rel(repoRoot, path)
		if rErr != nil || !matchesAnyFrontendRoot(filepath.ToSlash(rel), roots) {
			return nil
		}
		exts[ext] = true
		return nil
	})
}

func shouldSkipSurfaceDir(repoRoot, path, name string) bool {
	if path == repoRoot {
		return false
	}
	if strings.HasPrefix(name, ".") || workspace.IsIgnoredScanDir(name) {
		return true
	}
	lower := strings.ToLower(name)
	return lower == "static" || lower == "testdata" || lower == "fixtures" || lower == "vendor"
}

func matchesAnyFrontendRoot(relSlash string, roots []string) bool {
	if len(roots) == 0 {
		return true
	}
	for _, r := range roots {
		prefix := strings.TrimSuffix(filepath.ToSlash(strings.TrimSpace(r)), "/")
		if prefix != "" && (relSlash == prefix || strings.HasPrefix(relSlash, prefix+"/")) {
			return true
		}
	}
	return false
}

func hasSchemaContractSurface(repoRoot string, contracts config.ContractsConfig) bool {
	if !contracts.Enabled {
		return false
	}
	if fi, err := os.Stat(filepath.Join(repoRoot, "nomos.schema.json")); err == nil && !fi.IsDir() {
		return true
	}
	for _, sf := range contracts.SchemaFiles {
		if fi, err := os.Stat(filepath.Join(repoRoot, sf)); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

func hasIntentSurface(repoRoot string, roots []string) bool {
	if fi, err := os.Stat(filepath.Join(repoRoot, "intent")); err == nil && fi.IsDir() {
		return true
	}
	for _, r := range roots {
		if fi, err := os.Stat(filepath.Join(repoRoot, r)); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

func hasLegacyBaselineDebt(repoRoot string, cfg *config.EcosystemConfig, bf *BrownfieldTopologyBrief) bool {
	if raw, err := os.ReadFile(filepath.Join(repoRoot, "nomos.baseline.json")); err == nil {
		if baselineHasEntries(raw) {
			return true
		}
	}
	limit := baselineDebtLocLimit
	if cfg != nil && cfg.Governance.QualityGates.Thresholds.MaxFileLOC > 0 {
		limit = cfg.Governance.QualityGates.Thresholds.MaxFileLOC
	}
	if bf != nil {
		for _, spot := range bf.Hotspots {
			if spot.Lines > limit {
				return true
			}
		}
	}
	return false
}

func baselineHasEntries(raw []byte) bool {
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return len(strings.TrimSpace(string(raw))) > 2
	}
	m, ok := parsed.(map[string]any)
	if !ok {
		arr, isArr := parsed.([]any)
		return isArr && len(arr) > 0
	}
	for _, key := range []string{"files", "entries", "violations", "baseline"} {
		if v, exists := m[key]; exists {
			if subMap, ok := v.(map[string]any); ok && len(subMap) > 0 {
				return true
			}
			if subSlice, ok := v.([]any); ok && len(subSlice) > 0 {
				return true
			}
		}
	}
	return false
}

func hasConcurrentBranchesOrWorktrees(repoRoot, defaultBranch string, activeWorktrees []string) bool {
	if len(activeWorktrees) > 1 {
		return true
	}
	out, err := workspace.SafeGitCommand(repoRoot, "for-each-ref", "--format=%(refname:short)", "refs/heads").Output()
	if err != nil {
		return false
	}
	nonDefault := 0
	for _, line := range strings.Split(string(out), "\n") {
		br := strings.TrimSpace(line)
		if br == "" || br == "main" || br == "master" || (defaultBranch != "" && br == defaultBranch) {
			continue
		}
		nonDefault++
	}
	return nonDefault > 1
}

func hasSpecDirectory(repoRoot string) bool {
	for _, candidate := range []string{"specs", filepath.Join("docs", "adr")} {
		if fi, err := os.Stat(filepath.Join(repoRoot, candidate)); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}
