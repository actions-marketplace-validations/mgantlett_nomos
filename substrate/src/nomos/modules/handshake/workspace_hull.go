// @intent task_lifecycle_cli_spec.md
// @intent nomos_hermetic_worktree_spec.md
package handshake

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	maxHullDeps               = 10
	maxHullModules            = 6
	maxHullSymbols            = 4
	maxHullFiles              = 16
	maxAutomatedTestWalkFiles = 256
)

var (
	hullPyDepBlockRe  = regexp.MustCompile(`(?s)dependencies\s*=\s*\[(.*?)\]`)
	hullQuotedTokenRe = regexp.MustCompile(`["']([A-Za-z0-9][A-Za-z0-9._-]*)`)
	hullReqLineRe     = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)`)
	hullCargoDepSecRe = regexp.MustCompile(`(?ms)^\[dependencies\]\s*\n(.*?)(?:^\[|\z)`)
	hullCargoKeyRe    = regexp.MustCompile(`^\s*([A-Za-z0-9_-]+)\s*=`)
	hullSymbolDefRe   = regexp.MustCompile(`^(?:def|class|export\s+(?:async\s+)?function|export\s+class|pub\s+(?:async\s+)?fn|fn)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	hullExtraSkipDirs = map[string]bool{
		"substrate": true, "intent": true, "testdata": true, "fixtures": true,
		"examples": true, "samples": true, "files": true, "assets": true,
	}
)

// AppendPlainBrownfieldTopology appends compact brownfield topology KV pairs onto the SessionStart banner.
func AppendPlainBrownfieldTopology(b *strings.Builder, ev *HandshakeEvent) {
	if ev == nil || ev.StrictMode || ev.BrownfieldTopology == nil {
		return
	}
	bf := ev.BrownfieldTopology
	b.WriteString(fmt.Sprintf("  Governance Mode   : BROWNFIELD (scope=%s, tdd=%s, cov=%s)\n",
		EffectiveBriefScope(bf), bf.TDDMode, bf.CoverageMode))
	for _, item := range BuildBrownfieldTopologyPairs(bf) {
		b.WriteString(fmt.Sprintf("  %-17s : %s\n", item.Label, item.Value))
	}
}

// AppendPlainTurnZeroTelemetry injects AST impact, Mneme pitfalls, blueprints, and HATEOAS actions into SessionStart banners.
func AppendPlainTurnZeroTelemetry(b *strings.Builder, ev *HandshakeEvent, containerSandbox bool) {
	if ev == nil {
		return
	}
	appendBoundedBannerList(b, "AST Impact", "↪", ev.ImpactSummary, 4)
	if len(ev.StaleObligations) > 0 {
		paths := make([]string, 0, min(len(ev.StaleObligations), 3))
		for i := 0; i < len(ev.StaleObligations) && i < 3; i++ {
			paths = append(paths, ev.StaleObligations[i].SpecPath)
		}
		b.WriteString(fmt.Sprintf("  Stale Specs       : %s\n", strings.Join(paths, ", ")))
	}
	appendBoundedBannerList(b, "Repo Axioms", "🏛️", ev.RepoAxioms, 2)
	appendBoundedBannerList(b, "Learned Pitfalls", "⚡", ev.LearnedPitfalls, 3)
	appendBoundedBannerList(b, "Verified Patterns", "🧩", ev.VerifiedPatterns, 2)
	var filtered []types.ActionAffordance
	for _, act := range ev.NextActions {
		if containerSandbox && strings.HasPrefix(strings.TrimSpace(act.Command), "git commit") {
			continue
		}
		filtered = append(filtered, act)
	}
	if len(filtered) == 0 {
		return
	}
	b.WriteString("  Next Actions      :\n")
	for _, act := range filtered {
		b.WriteString(fmt.Sprintf("    → %s (%s)\n", act.Command, act.Summary))
	}
}

func appendBoundedBannerList(b *strings.Builder, label, icon string, items []string, limit int) {
	if len(items) == 0 {
		return
	}
	b.WriteString(fmt.Sprintf("  %-17s : %d active\n", label, len(items)))
	for i := 0; i < len(items) && i < limit; i++ {
		b.WriteString(fmt.Sprintf("    %s %s\n", icon, items[i]))
	}
}

// AppendPlainWorkspaceHull prints declared dependencies, compact module hulls, and test guidance.
// @intent nomos_hermetic_worktree_spec.md
func AppendPlainWorkspaceHull(b *strings.Builder, hookRoot string, containerSandbox bool) {
	if strings.TrimSpace(hookRoot) == "" {
		return
	}
	if deps := DiscoverManifestDeps(hookRoot); len(deps) > 0 {
		b.WriteString(fmt.Sprintf("  Manifest Deps     : %s\n", strings.Join(deps, ", ")))
	}
	mods := DiscoverWorkspaceModuleHull(hookRoot)
	if len(mods) > 0 {
		b.WriteString(fmt.Sprintf("  Workspace Modules : %s\n", strings.Join(mods, ", ")))
	}
	if (len(mods) > 0 || containerSandbox) && !HasWorkspaceAutomatedTests(hookRoot) {
		b.WriteString("  Regression Suite  : none detected - create stdlib unittest.TestCase tests in .tmp/tests/test_<module>.py covering boundary, multi-trigger/multi-item, and error cases before 'nomos verify' (keeps workspace git-clean and enforces >=80% coverage)\n")
	}
}

// DiscoverManifestDeps collects bounded dependency names from Python, Node, and Rust manifests.
func DiscoverManifestDeps(root string) []string {
	seen := make(map[string]bool)
	var out []string
	addDep := func(raw string) {
		name := strings.TrimSpace(raw)
		if name != "" && !seen[name] && len(out) < maxHullDeps {
			seen[name] = true
			out = append(out, name)
		}
	}
	collectPythonManifestDeps(root, addDep)
	collectNodeManifestDeps(root, addDep)
	collectCargoManifestDeps(root, addDep)
	return out
}

func collectPythonManifestDeps(root string, addDep func(string)) {
	if raw, err := os.ReadFile(filepath.Join(root, "pyproject.toml")); err == nil {
		for _, blk := range hullPyDepBlockRe.FindAllStringSubmatch(string(raw), -1) {
			for _, m := range hullQuotedTokenRe.FindAllStringSubmatch(blk[1], -1) {
				addDep(m[1])
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(root, "requirements.txt")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if before, _, ok := strings.Cut(line, "#"); ok {
				line = before
			}
			if m := hullReqLineRe.FindStringSubmatch(line); len(m) == 2 {
				addDep(m[1])
			}
		}
	}
}

func collectNodeManifestDeps(root string, addDep func(string)) {
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return
	}
	var pkg struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if json.Unmarshal(raw, &pkg) != nil || len(pkg.Dependencies) == 0 {
		return
	}
	names := make([]string, 0, len(pkg.Dependencies))
	for k := range pkg.Dependencies {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, n := range names {
		addDep(n)
	}
}

func collectCargoManifestDeps(root string, addDep func(string)) {
	raw, err := os.ReadFile(filepath.Join(root, "Cargo.toml"))
	if err != nil {
		return
	}
	if m := hullCargoDepSecRe.FindStringSubmatch(string(raw)); len(m) == 2 {
		for _, line := range strings.Split(m[1], "\n") {
			if km := hullCargoKeyRe.FindStringSubmatch(line); len(km) == 2 {
				addDep(km[1])
			}
		}
	}
}

// DiscoverWorkspaceModuleHull summarizes top-level modules and their leading exported symbols.
func DiscoverWorkspaceModuleHull(root string) []string {
	cleanRoot := filepath.Clean(root)
	var files []string
	tooMany := false
	wErr := filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
		return visitHullFileEntry(cleanRoot, path, d, err, &files, &tooMany)
	})
	if (wErr != nil && wErr != fs.SkipAll) || len(files) == 0 || tooMany {
		return nil
	}
	sort.Strings(files)
	var summaries []string
	for i := 0; i < len(files) && i < maxHullModules; i++ {
		summaries = append(summaries, formatModuleSymbols(cleanRoot, files[i]))
	}
	return summaries
}

func visitHullFileEntry(cleanRoot, path string, d fs.DirEntry, err error, files *[]string, tooMany *bool) error {
	if err != nil || d == nil {
		return nil
	}
	if d.IsDir() {
		if path != cleanRoot && (hullExtraSkipDirs[d.Name()] || workspace.IsIgnoredScanDir(d.Name())) {
			return filepath.SkipDir
		}
		return nil
	}
	rel, rErr := filepath.Rel(cleanRoot, path)
	if rErr != nil {
		return nil
	}
	slash := filepath.ToSlash(rel)
	if !isHullSourceExt(strings.ToLower(filepath.Ext(slash))) || isTopologyTestFile(slash, d.Name()) {
		return nil
	}
	*files = append(*files, slash)
	if len(*files) > maxHullFiles {
		*tooMany = true
		return fs.SkipAll
	}
	return nil
}

func isHullSourceExt(ext string) bool {
	if ext == ".tsx" || ext == ".jsx" || ext == ".mjs" || ext == ".cjs" || ext == ".pyi" {
		return false
	}
	switch workspace.LanguageByExt(ext) {
	case "python", "typescript", "rust":
		return true
	default:
		return false
	}
}

func formatModuleSymbols(root, slashRel string) string {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(slashRel)))
	if err != nil || len(raw) > 256*1024 {
		return slashRel
	}
	var syms []string
	for _, line := range strings.Split(string(raw), "\n") {
		if len(syms) >= maxHullSymbols {
			break
		}
		if m := hullSymbolDefRe.FindStringSubmatch(line); len(m) == 2 && !strings.HasPrefix(m[1], "__") {
			syms = append(syms, m[1])
		}
	}
	if len(syms) == 0 {
		return slashRel
	}
	return fmt.Sprintf("%s (%s)", slashRel, strings.Join(syms, ", "))
}

// HasWorkspaceAutomatedTests reports whether wsRoot contains automated unit tests (including .tmp/tests/).
func HasWorkspaceAutomatedTests(wsRoot string) bool {
	if strings.TrimSpace(wsRoot) == "" {
		return false
	}
	cleanRoot := filepath.Clean(wsRoot)
	subs := append([]string{filepath.Join(".tmp", "tests"), filepath.Join(".tmp", "test")}, workspace.TestDirNames()...)
	for _, sub := range subs {
		if dirContainsAutomatedTestSource(filepath.Join(cleanRoot, sub)) {
			return true
		}
	}
	return walkRootForAutomatedTests(cleanRoot)
}

func dirContainsAutomatedTestSource(dir string) bool {
	found := false
	if wErr := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if isSkippedAutomatedTestScanDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if isAutomatedTestSourceExt(d.Name()) {
			found = true
			return fs.SkipAll
		}
		return nil
	}); wErr != nil {
		return found
	}
	return found
}

func isSkippedAutomatedTestScanDir(name string) bool {
	return name == constants.DirNomosHome || workspace.IsIgnoredScanDir(name)
}

func isAutomatedTestSourceExt(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	if strings.HasSuffix(strings.ToLower(name), "_test.go") || ext == ".rake" {
		return true
	}
	lang := workspace.LanguageByExt(ext)
	return lang != "" && lang != "go" && lang != "c" && lang != "cpp" && workspace.IsCodeLanguage(lang)
}

func walkRootForAutomatedTests(cleanRoot string) bool {
	found, seen := false, 0
	if wErr := filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
		return visitRootAutomatedTestEntry(cleanRoot, path, d, err, &seen, &found)
	}); wErr != nil {
		return found
	}
	return found
}

func visitRootAutomatedTestEntry(cleanRoot, path string, d fs.DirEntry, err error, seen *int, found *bool) error {
	if err != nil || d == nil {
		return nil
	}
	if d.IsDir() {
		if path != cleanRoot && (isSkippedAutomatedTestScanDir(d.Name()) || d.Name() == ".tmp") {
			return filepath.SkipDir
		}
		return nil
	}
	*seen++
	if *seen > maxAutomatedTestWalkFiles {
		return fs.SkipAll
	}
	if rel, rErr := filepath.Rel(cleanRoot, path); rErr == nil && workspace.IsPolyglotTestPath(strings.ToLower(filepath.ToSlash(rel))) {
		*found = true
		return fs.SkipAll
	}
	return nil
}
