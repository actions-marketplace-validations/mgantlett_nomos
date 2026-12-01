// Package handshake implements language, shared-module, and test-runner classifiers for brownfield maps.
package handshake

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// BrownfieldKV represents a single label-value line in brownfield handshake banners.
type BrownfieldKV struct {
	Label string
	Value string
}

// EffectiveBriefScope returns the configured brownfield verify_scope or "diff".
// @intent task_lifecycle_cli_spec.md
func EffectiveBriefScope(bf *BrownfieldTopologyBrief) string {
	if bf != nil && strings.TrimSpace(bf.VerifyScope) != "" {
		return bf.VerifyScope
	}
	return "diff"
}

// BuildBrownfieldTopologyPairs formats stack, topology, shared modules, boundaries, and hotspots.
// @intent task_lifecycle_cli_spec.md
func BuildBrownfieldTopologyPairs(bf *BrownfieldTopologyBrief) []BrownfieldKV {
	if bf == nil {
		return nil
	}
	var pairs []BrownfieldKV
	stack := strings.Join(bf.Languages, ", ")
	if len(bf.TestRunners) > 0 {
		stack += " | test: " + strings.Join(bf.TestRunners, "; ")
	}
	if stack != "" {
		pairs = append(pairs, BrownfieldKV{Label: "Stack & Runners", Value: stack})
	}
	if len(bf.SourceRoots) > 0 {
		topo := strings.Join(bf.SourceRoots, ", ")
		if len(bf.TestRoots) > 0 {
			topo += " (tests: " + strings.Join(bf.TestRoots, ", ") + ")"
		}
		pairs = append(pairs, BrownfieldKV{Label: "Source Topology", Value: topo})
	}
	if len(bf.SharedModules) > 0 {
		pairs = append(pairs, BrownfieldKV{Label: "Shared Modules", Value: strings.Join(bf.SharedModules, ", ")})
	}
	if len(bf.ActiveBoundaries) > 0 {
		pairs = append(pairs, BrownfieldKV{Label: "Layer Boundaries", Value: strings.Join(bf.ActiveBoundaries, "; ")})
	}
	if len(bf.Hotspots) > 0 {
		spots := make([]string, 0, len(bf.Hotspots))
		for _, h := range bf.Hotspots {
			spots = append(spots, fmt.Sprintf("%s (%d LOC)", h.Path, h.Lines))
		}
		pairs = append(pairs, BrownfieldKV{Label: "Core Modules", Value: strings.Join(spots, ", ")})
	}
	return pairs
}

var bundledAssetHashRe = regexp.MustCompile(`-[A-Za-z0-9_-]{8}\.(?:js|mjs|cjs)$`)

var extraTopologyAssetDirs = map[string]bool{
	"static": true, "public": true, "assets": true, "generated": true, "bundles": true, "testdata": true, "env": true,
}

var nonPackageTopDirs = map[string]bool{
	"docs": true, "doc": true, "examples": true, "example": true,
	"benchmarks": true, "benchmark": true, "bench": true, "scripts": true,
	"hack": true, "contrib": true, "packaging": true, "deploy": true,
	"assets": true, "intent": true, "typings": true, "types": true,
}

func isSkippedTopologyDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "_") && lower != "__tests__" {
		return true
	}
	return workspace.IsIgnoredScanDir(name) || extraTopologyAssetDirs[lower]
}

func isNonPackageTopDir(name string) bool {
	clean := strings.TrimLeft(strings.ToLower(name), "_")
	return nonPackageTopDirs[clean] || workspace.IsTestDirName(clean)
}

func isDedicatedTestDir(name string) bool {
	return workspace.IsTestDirName(name)
}

// isBundledOrMinifiedAsset returns true for minified or content-hashed JS artifacts.
func isBundledOrMinifiedAsset(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".min.js") || strings.HasSuffix(lower, ".min.mjs") || strings.HasSuffix(lower, ".bundle.js") {
		return true
	}
	return bundledAssetHashRe.MatchString(name)
}

// classifyTopologyLanguage resolves the source language for a file name, excluding generated bundles and type declarations.
func classifyTopologyLanguage(name string) string {
	lower := strings.ToLower(name)
	if workspace.IsTypeDeclarationFile(lower) || strings.HasSuffix(lower, ".test-d.ts") || isBundledOrMinifiedAsset(name) {
		return ""
	}
	switch filepath.Ext(lower) {
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	}
	lang := workspace.LanguageByExt(lower)
	if lang == "c" {
		return "cpp"
	}
	if !workspace.IsCodeLanguage(lang) {
		return ""
	}
	return lang
}

func isTopologyTestFile(slashRel, name string) bool {
	segs := strings.Split(strings.ToLower(slashRel), "/")
	for i := 0; i < len(segs)-1; i++ {
		seg := segs[i]
		if workspace.IsTestDirName(seg) || strings.HasSuffix(seg, "-test") || strings.HasSuffix(seg, "_test") {
			return true
		}
	}
	if strings.HasPrefix(strings.ToLower(name), "test_") {
		return true
	}
	return workspace.IsTestFileName(name)
}

func isBuildOrConfigScript(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "setup.py", "conftest.py", "noxfile.py", "tasks.py", "fabfile.py":
		return true
	}
	return workspace.IsJSConfigFilePath(lower)
}

func isSharedUtilityFilename(name string) bool {
	stem := strings.TrimSuffix(strings.ToLower(name), filepath.Ext(strings.ToLower(name)))
	for _, token := range []string{"helper", "helpers", "util", "utils", "common", "shared", "error", "errors", "token", "tokens", "types"} {
		if stem == token || strings.HasSuffix(stem, "_"+token) {
			return true
		}
	}
	return false
}

func detectBrownfieldTestRunners(root string, langs []string) []string {
	var runners []string
	seen := make(map[string]bool)
	add := func(cmd string) {
		if cmd != "" && !seen[cmd] {
			seen[cmd] = true
			runners = append(runners, cmd)
		}
	}
	if fileExistsAt(root, "go.mod") {
		add("go test ./...")
	}
	if pyCmd := inferPythonTestRunner(root, langs); pyCmd != "" {
		add(pyCmd)
	}
	if jsCmd := inferNodeTestRunner(root); jsCmd != "" {
		add(jsCmd)
	}
	if fileExistsAt(root, "Cargo.toml") {
		add("cargo test")
	}
	if fileExistsAt(root, "Gemfile") || fileExistsAt(root, "Rakefile") {
		add("bundle exec rspec / rake test")
	}
	if fileExistsAt(root, "CMakeLists.txt") {
		add("ctest --test-dir build")
	}
	if fileExistsAt(root, "pom.xml") {
		add("mvn test")
	}
	if fileExistsAt(root, "build.gradle") || fileExistsAt(root, "build.gradle.kts") {
		add("gradle test")
	}
	return runners
}

func inferPythonTestRunner(root string, langs []string) string {
	hasPy := false
	for _, l := range langs {
		if l == "python" {
			hasPy = true
			break
		}
	}
	if !hasPy && !fileExistsAt(root, "pyproject.toml") && !fileExistsAt(root, "setup.py") {
		return ""
	}
	if fileExistsAt(root, "pytest.ini") {
		return "pytest"
	}
	if data, err := os.ReadFile(filepath.Join(root, "pyproject.toml")); err == nil {
		if strings.Contains(string(data), "[tool.pytest") {
			return "pytest"
		}
	}
	return "python3 -m unittest"
}

func inferNodeTestRunner(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if jErr := json.Unmarshal(data, &pkg); jErr == nil {
		if tScript := strings.TrimSpace(pkg.Scripts["test"]); tScript != "" && !strings.Contains(tScript, "no test specified") {
			return "npm test (" + tScript + ")"
		}
	}
	return "node --test"
}

func fileExistsAt(root, rel string) bool {
	fi, err := os.Stat(filepath.Join(root, rel))
	return err == nil && !fi.IsDir()
}
