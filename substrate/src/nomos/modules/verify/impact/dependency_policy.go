// @intent go_ssot_and_json_schema_spec.md #DependencyPolicyConfig
package impact

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	depEcoGo     = "go"
	depEcoNode   = "node"
	depEcoPython = "python"
	depEcoRust   = "rust"
)

type parsedManifest struct {
	deps    []ManifestDep
	license string
}

// ManifestDep captures a single parsed direct dependency entry from a polyglot manifest.
type ManifestDep struct {
	Ecosystem string
	Manifest  string
	Name      string
	Spec      string
}

var (
	depLockfiles = map[string]bool{
		"go.sum": true, "package-lock.json": true, "pnpm-lock.yaml": true,
		"yarn.lock": true, "uv.lock": true, "poetry.lock": true, "cargo.lock": true,
	}
	floatingSpecTags = map[string]bool{
		"*": true, "latest": true, "next": true, "canary": true,
		"nightly": true, "main": true, "master": true, "head": true,
	}
	mutableURLMarkers = []string{"git+", "http://", "https://", "github:", "git ="}
	hex40SHARe        = regexp.MustCompile(`[0-9a-fA-F]{40}`)
)

// ScanDependencyPolicyViolations evaluates offline manifest diff budgets, pinning hygiene, slopsquatting, and licenses (#DependencyPolicyConfig).
func ScanDependencyPolicyViolations(
	ctx *vscope.VerifyContext,
	root string,
	policy *config.DependencyPolicyConfig,
) []string {
	if policy == nil {
		return nil
	}
	var taskID string
	if ctx != nil {
		taskID = ctx.TaskID
	}
	modified := ListModifiedWorktreeFiles(root, taskID)
	if len(modified) == 0 {
		return nil
	}

	var violations []string
	var addedAll []ManifestDep
	for _, rel := range modified {
		fileViolations, added := evaluateModifiedDepFile(root, filepath.ToSlash(rel), policy)
		violations = append(violations, fileViolations...)
		addedAll = append(addedAll, added...)
	}
	if budgetMsg := checkNetNewDepBudget(addedAll, policy.MaxNewDependencies); budgetMsg != "" {
		violations = append(violations, budgetMsg)
	}
	return violations
}

func evaluateModifiedDepFile(
	root, slashRel string,
	policy *config.DependencyPolicyConfig,
) ([]string, []ManifestDep) {
	base := strings.ToLower(filepath.Base(slashRel))
	if depLockfiles[base] {
		if policy.MaxLockfileChurn > 0 {
			if msg := checkLockfileChurnViolation(root, slashRel, policy.MaxLockfileChurn); msg != "" {
				return []string{msg}, nil
			}
		}
		return nil, nil
	}
	eco := manifestEcosystemForBase(base)
	if eco == "" {
		return nil, nil
	}
	added, changed, wtLicense := diffManifestDependencies(root, slashRel, eco)
	var violations []string
	if policy.RequirePinned {
		violations = append(violations, checkPinnedDepSpecifiers(changed)...)
	}
	if policy.IsSlopsquattingGuardEnabled() {
		violations = append(violations, scanSlopsquattingDeps(added, policy.TrustedPackages)...)
	}
	if len(policy.AllowedLicenses) > 0 {
		violations = append(violations, checkOfflineLicenseViolations(root, slashRel, wtLicense, added, policy.AllowedLicenses)...)
	}
	return violations, added
}

func checkNetNewDepBudget(added []ManifestDep, maxNew *int) string {
	if maxNew == nil || len(added) <= *maxNew {
		return ""
	}
	names := make([]string, 0, len(added))
	for _, d := range added {
		names = append(names, d.Name)
	}
	sort.Strings(names)
	return fmt.Sprintf(
		"net-new dependency count %d exceeds boundary.dependency_policy.max_new_dependencies (%d): %s [remedy: reuse stdlib/existing packages or raise budget in nomos.yaml on main]",
		len(added), *maxNew, strings.Join(names, ", "),
	)
}

func manifestEcosystemForBase(base string) string {
	switch {
	case base == "go.mod":
		return depEcoGo
	case base == "package.json":
		return depEcoNode
	case base == "pyproject.toml" || (strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt")):
		return depEcoPython
	case base == "cargo.toml":
		return depEcoRust
	default:
		return ""
	}
}

func resolveManifestBaselineBytes(root, slashRel string, wtBytes []byte) []byte {
	headBytes, err := workspace.SafeGitCommand(root, "show", "HEAD:"+slashRel).Output()
	if err == nil && !bytes.Equal(headBytes, wtBytes) {
		return headBytes
	}
	for _, ref := range []string{"main", "master"} {
		if baseBytes, bErr := workspace.SafeGitCommand(root, "show", ref+":"+slashRel).Output(); bErr == nil {
			return baseBytes
		}
	}
	if err == nil {
		return headBytes
	}
	return nil
}

func diffManifestDependencies(root, slashRel, eco string) ([]ManifestDep, []ManifestDep, string) {
	wtBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(slashRel)))
	if err != nil {
		return nil, nil, ""
	}
	baseBytes := resolveManifestBaselineBytes(root, slashRel, wtBytes)
	baseParsed := parseManifestByEcosystem(eco, slashRel, string(baseBytes))
	wtParsed := parseManifestByEcosystem(eco, slashRel, string(wtBytes))

	baseMap := make(map[string]string, len(baseParsed.deps))
	for _, d := range baseParsed.deps {
		baseMap[normalizeDepKey(eco, d.Name)] = d.Spec
	}
	var added, changed []ManifestDep
	for _, d := range wtParsed.deps {
		prevSpec, existed := baseMap[normalizeDepKey(eco, d.Name)]
		if !existed {
			added = append(added, d)
			changed = append(changed, d)
		} else if prevSpec != d.Spec {
			changed = append(changed, d)
		}
	}
	return added, changed, wtParsed.license
}

func checkLockfileChurnViolation(root, slashRel string, maxChurn int) string {
	wtBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(slashRel)))
	if err != nil {
		return ""
	}
	baseBytes := resolveManifestBaselineBytes(root, slashRel, wtBytes)
	churn := computeSymmetricLineChurn(string(baseBytes), string(wtBytes))
	if churn <= maxChurn {
		return ""
	}
	return fmt.Sprintf(
		"%s: lockfile churn %d lines exceeds boundary.dependency_policy.max_lockfile_churn (%d) [remedy: remove transitive-heavy dependency or raise churn budget on main]",
		slashRel, churn, maxChurn,
	)
}

func computeSymmetricLineChurn(baseRaw, wtRaw string) int {
	counts := make(map[string]int)
	for _, line := range strings.Split(baseRaw, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			counts[t]++
		}
	}
	for _, line := range strings.Split(wtRaw, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			counts[t]--
		}
	}
	churn := 0
	for _, delta := range counts {
		if delta < 0 {
			churn -= delta
		} else {
			churn += delta
		}
	}
	return churn
}

func checkPinnedDepSpecifiers(deps []ManifestDep) []string {
	var out []string
	for _, d := range deps {
		if reason := unpinnedSpecReason(d.Spec); reason != "" {
			out = append(out, fmt.Sprintf(
				"%s: unpinned dependency %q (%s: %s) [remedy: pin an explicit semver or 40-char commit SHA]",
				d.Manifest, d.Name, reason, d.Spec,
			))
		}
	}
	return out
}

func unpinnedSpecReason(rawSpec string) string {
	spec := strings.TrimSpace(rawSpec)
	lower := strings.ToLower(spec)
	if spec == "" {
		return "missing version constraint"
	}
	if floatingSpecTags[lower] || strings.HasSuffix(lower, "@latest") {
		return "wildcard or floating tag"
	}
	if strings.Contains(lower, "file:") || strings.Contains(lower, `path =`) {
		return "mutable local path specifier"
	}
	for _, marker := range mutableURLMarkers {
		if strings.Contains(lower, marker) && !hex40SHARe.MatchString(spec) {
			return "mutable VCS/HTTP URL without 40-char SHA pin"
		}
	}
	return ""
}
