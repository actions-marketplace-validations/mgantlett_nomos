// Package agentingress orchestrates deterministic workspace-level Law 7 ingress audits.
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
package agentingress

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
)

const maxUnicodeScanBytes = 1024 * 1024

var (
	hashedBundleAssetRe = regexp.MustCompile(`-[A-Za-z0-9_-]{8}\.(?:js|mjs|cjs)$`)
	skippedWalkDirs     = map[string]bool{
		".git":          true,
		"worktrees":     true,
		".tmp":          true,
		"node_modules":  true,
		"vendor":        true,
		"dist":          true,
		"build":         true,
		"out":           true,
		"coverage":      true,
		".svelte-kit":   true,
		".next":         true,
		".nuxt":         true,
		".output":       true,
		".cache":        true,
		".turbo":        true,
		".parcel-cache": true,
		".venv":         true,
		"__pycache__":   true,
		"target":        true,
	}
)

// MergePinnedDigests merges explicit nomos.yaml pins with Day-0 baseline pins (explicit pins take precedence) (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func MergePinnedDigests(explicitPins, baselinePins map[string]string) map[string]string {
	if len(explicitPins) == 0 && len(baselinePins) == 0 {
		return nil
	}
	merged := make(map[string]string, len(baselinePins)+len(explicitPins))
	for k, v := range baselinePins {
		if norm := NormalizeRelSlash(k); norm != "" && strings.TrimSpace(v) != "" {
			merged[norm] = strings.ToLower(strings.TrimSpace(v))
		}
	}
	for k, v := range explicitPins {
		if norm := NormalizeRelSlash(k); norm != "" && strings.TrimSpace(v) != "" {
			merged[norm] = strings.ToLower(strings.TrimSpace(v))
		}
	}
	return merged
}

// EvaluateWorkspace runs all Ring 1 Law 7 scanners (ASC-CFG-01, ASC-GIT-01, ASC-CI-01, ASC-UNI-01) across root (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func EvaluateWorkspace(root string, explicitPins, baselinePins map[string]string) []AgentIngressFinding {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	pins := MergePinnedDigests(explicitPins, baselinePins)
	var findings []AgentIngressFinding
	findings = append(findings, ScanAgentManifests(root, pins)...)
	findings = append(findings, ScanGitAndCITraps(root, pins)...)
	findings = append(findings, scanWorkspaceStealthUnicode(root)...)
	sortFindings(findings)
	return findings
}

// FormatFindingLine formats an AgentIngressFinding for deterministic CLI gate summaries (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func FormatFindingLine(f AgentIngressFinding) string {
	return fmt.Sprintf("[%s] %s:%d %s", f.RuleID, f.File, max(1, f.Line), f.Summary)
}

type baselinePinManifest struct {
	PinnedAgentConfigs map[string]string `json:"pinned_agent_configs"`
}

// LoadBaselinePins reads pinned_agent_configs from root/nomos.baseline.json when present (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func LoadBaselinePins(root string) map[string]string {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(root, constants.FileNomosBaselineJSON))
	if err != nil {
		return nil
	}
	var env baselinePinManifest
	if json.Unmarshal(raw, &env) != nil || len(env.PinnedAgentConfigs) == 0 {
		return nil
	}
	return env.PinnedAgentConfigs
}

func scanWorkspaceStealthUnicode(root string) []AgentIngressFinding {
	var findings []AgentIngressFinding
	if walkErr := filepath.WalkDir(root, func(fullPath string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if fullPath != root && skippedWalkDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		findings = append(findings, scanSingleUnicodeWalkEntry(root, fullPath, d)...)
		return nil
	}); walkErr != nil {
		return findings
	}
	return findings
}

func scanSingleUnicodeWalkEntry(root, fullPath string, d fs.DirEntry) []AgentIngressFinding {
	rel, rErr := filepath.Rel(root, fullPath)
	if rErr != nil {
		return nil
	}
	relSlash := NormalizeRelSlash(rel)
	if !shouldScanUnicodeFile(relSlash) {
		return nil
	}
	info, iErr := d.Info()
	if iErr != nil || info.Mode()&os.ModeSymlink != 0 || info.Size() == 0 || info.Size() > maxUnicodeScanBytes {
		return nil
	}
	data, readErr := os.ReadFile(fullPath)
	if readErr != nil {
		return nil
	}
	findings := ScanStealthUnicode(relSlash, data)
	if IsInstructionOrRuleRelPath(relSlash) {
		findings = append(findings, ScanInstructionPayloads(relSlash, data)...)
	}
	return findings
}

func shouldScanUnicodeFile(relSlash string) bool {
	if IsAgentControlPlaneRelPath(relSlash) || IsInstructionOrRuleRelPath(relSlash) {
		return true
	}
	if isNonControlPlaneVerificationFixture(relSlash) {
		return false
	}
	lower := strings.ToLower(relSlash)
	if strings.HasSuffix(lower, ".min.js") || strings.HasSuffix(lower, ".bundle.js") || hashedBundleAssetRe.MatchString(relSlash) {
		return false
	}
	switch strings.ToLower(filepath.Ext(relSlash)) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rs", ".sh", ".json", ".yaml", ".yml", ".toml", ".md", ".mdc":
		return true
	default:
		return false
	}
}

func isNonControlPlaneVerificationFixture(relSlash string) bool {
	lower := strings.ToLower(relSlash)
	isDocMD := strings.HasSuffix(lower, ".md")
	for _, seg := range strings.Split(lower, "/") {
		switch seg {
		case "tests", "test", "testdata", "__tests__", "fixtures":
			return true
		case "doc", "docs":
			if isDocMD {
				return true
			}
		}
	}
	base := path.Base(lower)
	return strings.HasPrefix(base, "test_") ||
		strings.Contains(base, "_test.") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.")
}

func sortFindings(findings []AgentIngressFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].RuleID != findings[j].RuleID {
			return findings[i].RuleID < findings[j].RuleID
		}
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Summary < findings[j].Summary
	})
}
