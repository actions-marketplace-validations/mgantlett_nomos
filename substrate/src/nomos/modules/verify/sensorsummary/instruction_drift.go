// @intent polyglot_ast_gate_spec.md
package sensorsummary

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const maxDriftFindings = 25

// InstructionDriftFinding captures a single broken path, script target, or file#Symbol anchor in agent instruction files.
type InstructionDriftFinding struct {
	File   string
	Line   int
	Kind   string
	Target string
	Detail string
}

// InstructionDriftSummary aggregates instruction and skill drift counts across a repository.
type InstructionDriftSummary struct {
	FilesChecked int
	DeadPaths    int
	DeadScripts  int
	DeadSymbols  int
	TotalDrifted int
	Findings     []InstructionDriftFinding
}

type repoDriftContext struct {
	rootDir      string
	topLevelDirs map[string]bool
	hasPkgJSON   bool
	npmScripts   map[string]bool
	hasMakefile  bool
	makeTargets  map[string]bool
	symbolCache  map[string]map[string]bool
}

type optionalBaselineBounds struct {
	BaselineEnvelope struct {
		ObservedInstructionDrift     *int `json:"observed_instruction_drift,omitempty"`
		ObservedUntrackedWorkarounds *int `json:"observed_untracked_workarounds,omitempty"`
	} `json:"baseline_envelope"`
}

// ScanRepoInstructionDrift audits root and nested CLAUDE.md, AGENTS.md, SKILL.md, .cursor/rules/*.mdc, and .claude/commands/*.md files.
func ScanRepoInstructionDrift(rootDir string) *InstructionDriftSummary {
	absRoot, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		return nil
	}
	candidates := discoverInstructionFiles(absRoot)
	if len(candidates) == 0 {
		return nil
	}
	ctx := buildRepoDriftContext(absRoot)
	sum := &InstructionDriftSummary{FilesChecked: len(candidates)}
	seen := make(map[string]bool)
	for _, rel := range candidates {
		safePath, pErr := resolveConfinedRepoPath(absRoot, rel)
		if pErr != nil {
			continue
		}
		raw, rErr := os.ReadFile(safePath)
		if rErr != nil || len(raw) == 0 {
			continue
		}
		for _, f := range scanSingleInstructionFile(rel, string(raw), ctx) {
			dedup := f.File + "|" + f.Kind + "|" + f.Target
			if !seen[dedup] {
				seen[dedup] = true
				recordDriftFinding(sum, f)
			}
		}
	}
	return sum
}

// EvaluateInstructionDriftRatchet enforces zero net-new instruction drift in strict mode or against optional nomos.baseline.json bounds.
func EvaluateInstructionDriftRatchet(rootDir string, strictMode bool) []string {
	return EvaluateInstructionDriftScoped(nil, rootDir, strictMode)
}

// EvaluateInstructionDriftScoped evaluates instruction drift honoring vscope.ResolveDiffScope when active.
func EvaluateInstructionDriftScoped(ctx *vscope.VerifyContext, rootDir string, strictMode bool) []string {
	absRoot, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		return nil
	}
	scope, diffScoped := vscope.ResolveDiffScope(ctx, absRoot, absRoot)
	if diffScoped && len(scope) == 0 {
		return nil
	}
	limit, enforce := resolveInstructionDriftCeiling(absRoot, strictMode)
	if !enforce {
		return nil
	}
	sum := ScanRepoInstructionDrift(absRoot)
	if sum == nil || sum.TotalDrifted <= limit {
		return nil
	}
	var out []string
	for _, f := range sum.Findings {
		if diffScoped && !scope[filepath.ToSlash(f.File)] && !scope[filepath.ToSlash(f.Target)] {
			continue
		}
		out = append(out, fmt.Sprintf("%s:%d: stale_instruction_ref [%s -> %s] (%s)", f.File, f.Line, f.Kind, f.Target, f.Detail))
	}
	if len(out) == 0 && !diffScoped {
		out = append(out, fmt.Sprintf("stale_instruction_refs=%d exceeds baseline %d", sum.TotalDrifted, limit))
	}
	return out
}

func resolveInstructionDriftCeiling(absRoot string, strictMode bool) (int, bool) {
	raw, err := os.ReadFile(filepath.Join(absRoot, constants.FileNomosBaselineJSON))
	if err == nil {
		var b optionalBaselineBounds
		if json.Unmarshal(raw, &b) == nil && b.BaselineEnvelope.ObservedInstructionDrift != nil {
			return *b.BaselineEnvelope.ObservedInstructionDrift, true
		}
		return 0, false
	}
	return 0, strictMode
}

func recordDriftFinding(sum *InstructionDriftSummary, f InstructionDriftFinding) {
	sum.TotalDrifted++
	switch f.Kind {
	case "dead_path":
		sum.DeadPaths++
	case "dead_script":
		sum.DeadScripts++
	case "dead_symbol":
		sum.DeadSymbols++
	}
	if len(sum.Findings) < maxDriftFindings {
		sum.Findings = append(sum.Findings, f)
	}
}

func discoverInstructionFiles(absRoot string) []string {
	var found []string
	seen := make(map[string]bool)
	addIfFile := func(rel string) {
		slash := filepath.ToSlash(rel)
		if seen[slash] {
			return
		}
		if fi, err := os.Stat(filepath.Join(absRoot, filepath.FromSlash(slash))); err == nil && !fi.IsDir() && fi.Size() <= 512*1024 {
			seen[slash] = true
			found = append(found, slash)
		}
	}
	for _, rootDoc := range []string{"CLAUDE.md", "AGENTS.md", ".cursorrules", ".github/copilot-instructions.md"} {
		addIfFile(rootDoc)
	}
	walkInstructionSubtree(absRoot, absRoot, addIfFile)
	for _, hiddenDir := range []string{".claude", ".cursor", constants.DirAgents} {
		sub := filepath.Join(absRoot, hiddenDir)
		if fi, err := os.Stat(sub); err == nil && fi.IsDir() {
			walkInstructionSubtree(absRoot, sub, addIfFile)
		}
	}
	sort.Strings(found)
	return found
}

func walkInstructionSubtree(absRoot, startDir string, addIfFile func(string)) {
	if walkErr := filepath.WalkDir(startDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != startDir && shouldSkipInstructionWalkDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if isNestedInstructionFileName(path, d.Name()) {
			if rel, rErr := filepath.Rel(absRoot, path); rErr == nil {
				addIfFile(rel)
			}
		}
		return nil
	}); walkErr != nil {
		return
	}
}

func shouldSkipInstructionWalkDir(name string) bool {
	low := strings.ToLower(name)
	if low == "testdata" || workspace.IsIgnoredScanDir(name) {
		return true
	}
	return strings.HasPrefix(name, ".") && low != ".claude" && low != ".cursor" && name != constants.DirAgents
}

func isNestedInstructionFileName(fullPath, name string) bool {
	slash := filepath.ToSlash(fullPath)
	if name == "CLAUDE.md" || name == "AGENTS.md" || name == "SKILL.md" {
		return true
	}
	if strings.Contains(slash, "/.cursor/rules/") && strings.HasSuffix(name, ".mdc") {
		return true
	}
	return strings.Contains(slash, "/.claude/commands/") && strings.HasSuffix(name, ".md")
}

func buildRepoDriftContext(absRoot string) *repoDriftContext {
	ctx := &repoDriftContext{
		rootDir:      absRoot,
		topLevelDirs: loadTopLevelDirs(absRoot),
		npmScripts:   make(map[string]bool),
		makeTargets:  make(map[string]bool),
		symbolCache:  make(map[string]map[string]bool),
	}
	ctx.npmScripts, ctx.hasPkgJSON = loadAllPackageJSONScripts(absRoot)
	ctx.makeTargets, ctx.hasMakefile = loadRootMakefileTargets(absRoot)
	return ctx
}

func loadTopLevelDirs(absRoot string) map[string]bool {
	out := make(map[string]bool)
	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() && !shouldSkipInstructionWalkDir(e.Name()) {
			out[e.Name()] = true
		}
	}
	return out
}

func loadAllPackageJSONScripts(absRoot string) (map[string]bool, bool) {
	scripts := make(map[string]bool)
	rootPkg := filepath.Join(absRoot, "package.json")
	raw, err := os.ReadFile(rootPkg)
	if err != nil {
		return scripts, false
	}
	mergePackageScriptsJSON(raw, scripts)
	if walkErr := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return nil
		}
		if d.IsDir() && path != absRoot && shouldSkipInstructionWalkDir(d.Name()) {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "package.json" && path != rootPkg {
			if subRaw, sErr := os.ReadFile(path); sErr == nil {
				mergePackageScriptsJSON(subRaw, scripts)
			}
		}
		return nil
	}); walkErr != nil {
		return scripts, true
	}
	return scripts, true
}

func mergePackageScriptsJSON(raw []byte, dst map[string]bool) {
	var parsed struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		for k := range parsed.Scripts {
			dst[k] = true
		}
	}
}

func loadRootMakefileTargets(absRoot string) (map[string]bool, bool) {
	targets := make(map[string]bool)
	raw, err := os.ReadFile(filepath.Join(absRoot, "Makefile"))
	if err != nil {
		return targets, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if m := makefileRuleRe.FindStringSubmatch(line); len(m) == 2 && !strings.HasPrefix(m[1], ".") {
			targets[m[1]] = true
		}
	}
	return targets, len(targets) > 0
}
