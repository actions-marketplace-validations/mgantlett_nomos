package taskcmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	envRecompiledTargets   = "NOMOS_RECOMPILED_TARGETS"
	envRecompiledBuildTags = "NOMOS_RECOMPILED_BUILD_TAGS"
)

var validGoBuildTagRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// RecompileSubstrateBinary synchronizes canonical Go command binaries into the Go bin SSoT
// whenever a synced commit modifies Go source or module manifests under substrate/,
// honors configured go_build_tags from nomos.yaml, and purges legacy duplicates in ~/.nomos/bin (Law 6).
// @intent task_lifecycle_cli_spec.md
func RecompileSubstrateBinary(repoRoot string) {
	var compiledTargets []string
	var buildTags []string
	defer func() {
		runPostSyncScript(repoRoot, compiledTargets, buildTags)
	}()

	homeDir := resolveUserHomeDir()
	if homeDir == "" {
		return
	}
	binDir := resolveCanonicalGoBinDir(homeDir)
	purgeLegacyDuplicateBinary(homeDir, filepath.Join(binDir, "nomos"))

	substrateDir := filepath.Join(repoRoot, "substrate")
	if info, err := os.Stat(filepath.Join(substrateDir, "go.mod")); err != nil || info.IsDir() {
		return
	}
	if !commitTouchedSubstrateGo(repoRoot) {
		return
	}
	targets := discoverRecompileTargets(substrateDir, binDir)
	if len(targets) == 0 {
		return
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		fmt.Printf("⚠️  Warning: failed to create %s: %v\n", binDir, err)
		return
	}
	buildTags = resolveConfiguredGoBuildTags(repoRoot)
	compiledTargets = buildTargetsAtomically(substrateDir, binDir, targets, buildTags)
}

func resolveConfiguredGoBuildTags(repoRoot string) []string {
	if strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	cfgPath := filepath.Join(repoRoot, constants.FileNomosYAML)
	if info, err := os.Stat(cfgPath); err != nil || info.IsDir() {
		return nil
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil || cfg == nil {
		return nil
	}
	return sanitizeGoBuildTags(cfg.GoBuildTags)
}

func sanitizeGoBuildTags(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		tag := strings.TrimSpace(item)
		if tag == "" || seen[tag] || !validGoBuildTagRe.MatchString(tag) {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out
}

func buildGoCompileArgs(tmpBin, name string, buildTags []string) []string {
	args := []string{"build"}
	if len(buildTags) > 0 {
		args = append(args, "-tags", strings.Join(buildTags, ","))
	}
	return append(args, "-trimpath", "-ldflags=-s -w", "-o", tmpBin, "./cmd/"+name)
}

func resolveUserHomeDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		homeDir = os.Getenv("HOME")
	}
	return strings.TrimSpace(homeDir)
}

// commitTouchedSubstrateGo returns true if HEAD~1..HEAD modified Go sources under substrate/,
// or if git history cannot be inspected (conservative fail-safe).
func commitTouchedSubstrateGo(repoRoot string) bool {
	if info, err := os.Stat(filepath.Join(repoRoot, ".git")); err != nil && info == nil {
		return true
	}
	out, err := workspace.SafeGitCommand(repoRoot, "diff", "--name-only", "HEAD~1..HEAD", "--", "substrate").Output()
	if err != nil {
		return true
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		p := strings.TrimSpace(line)
		if strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "go.mod") || strings.HasSuffix(p, "go.sum") {
			return true
		}
	}
	return false
}

// discoverRecompileTargets enumerates substrate/cmd/<name>/main.go packages that belong in binDir SSoT:
// core "nomos", standard "nomos-plugin-*" plugins, and any command already installed in binDir.
func discoverRecompileTargets(substrateDir, binDir string) []string {
	entries, err := os.ReadDir(filepath.Join(substrateDir, "cmd"))
	if err != nil {
		return nil
	}
	var targets []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		mainPath := filepath.Join(substrateDir, "cmd", name, "main.go")
		if info, statErr := os.Stat(mainPath); statErr != nil || info.IsDir() {
			continue
		}
		if shouldManageBinaryInSSoT(name, binDir) {
			targets = append(targets, name)
		}
	}
	sort.Strings(targets)
	return targets
}

func platformExeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func shouldManageBinaryInSSoT(name, binDir string) bool {
	if name == "nomos" || strings.HasPrefix(name, "nomos-plugin-") {
		return true
	}
	for _, cand := range []string{name + platformExeSuffix(), name} {
		if info, err := os.Stat(filepath.Join(binDir, cand)); err == nil && !info.IsDir() {
			if runtime.GOOS == "windows" || info.Mode()&0o111 != 0 {
				return true
			}
		}
	}
	return false
}

func buildTargetsAtomically(substrateDir, binDir string, targets, buildTags []string) []string {
	if len(buildTags) > 0 {
		fmt.Printf("🔨 Recompiling %d substrate binary target(s) into %s (SSoT, -tags %s)...\n", len(targets), binDir, strings.Join(buildTags, ","))
	} else {
		fmt.Printf("🔨 Recompiling %d substrate binary target(s) into %s (SSoT)...\n", len(targets), binDir)
	}
	sem := make(chan struct{}, 3)
	var mu sync.Mutex
	var compiled []string
	var wg sync.WaitGroup
	for _, name := range targets {
		wg.Add(1)
		go func(binName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if compileSingleTarget(substrateDir, binDir, binName, buildTags) {
				mu.Lock()
				compiled = append(compiled, binName)
				mu.Unlock()
			}
		}(name)
	}
	wg.Wait()
	sort.Strings(compiled)
	return compiled
}

func compileSingleTarget(substrateDir, binDir, name string, buildTags []string) bool {
	ext := platformExeSuffix()
	tmpBin := filepath.Join(binDir, fmt.Sprintf(".tmp_%s_%d%s", name, os.Getpid(), ext))
	targetBin := filepath.Join(binDir, name+ext)
	buildCmd := exec.Command("go", buildGoCompileArgs(tmpBin, name, buildTags)...)
	buildCmd.Dir = substrateDir
	buildCmd.Env = buildStaticRecompileEnv(os.Environ())

	if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
		RemoveBestEffort(tmpBin)
		fmt.Printf("⚠️  Warning: recompilation of %s failed: %v\n%s\n", name, bErr, string(out))
		return false
	}
	if cErr := os.Chmod(tmpBin, 0o755); cErr != nil {
		RemoveBestEffort(tmpBin)
		fmt.Printf("⚠️  Warning: failed to chmod %s: %v\n", name, cErr)
		return false
	}
	if rErr := os.Rename(tmpBin, targetBin); rErr != nil {
		RemoveBestEffort(tmpBin)
		fmt.Printf("⚠️  Warning: failed to atomically install %s: %v\n", targetBin, rErr)
		return false
	}
	fmt.Printf("✅ Recompiled and installed %s (SSoT)\n", targetBin)
	return true
}

// buildStaticRecompileEnv enforces zero-CGO static compilation (CGO_ENABLED=0) so
// recompiled ~/go/bin binaries never link against host-specific dynamic interpreters
// (such as NixOS /nix/store/.../ld-linux) and execute portably across Linux containers.
func buildStaticRecompileEnv(baseEnv []string) []string {
	filtered := make([]string, 0, len(baseEnv)+1)
	for _, entry := range baseEnv {
		if strings.HasPrefix(entry, "CGO_ENABLED=") {
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered, "CGO_ENABLED=0")
}

// RemoveBestEffort removes a temporary file or directory path while ignoring cleanup errors (@intent task_lifecycle_cli_spec.md).
func RemoveBestEffort(path string) {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return
	}
}

// resolveCanonicalGoBinDir resolves the single authoritative Go binary directory
// matching install.sh and uninstall.sh (GOBIN -> go env GOBIN -> GOPATH/bin -> ~/go/bin).
func resolveCanonicalGoBinDir(homeDir string) string {
	if gobin := strings.TrimSpace(os.Getenv("GOBIN")); gobin != "" {
		return gobin
	}
	if out, err := exec.Command("go", "env", "GOBIN").Output(); err == nil {
		if gobin := strings.TrimSpace(string(out)); gobin != "" {
			return gobin
		}
	}
	if out, err := exec.Command("go", "env", "GOPATH").Output(); err == nil {
		if gopath := strings.TrimSpace(string(out)); gopath != "" {
			first := strings.Split(gopath, string(os.PathListSeparator))[0]
			if first != "" {
				return filepath.Join(first, "bin")
			}
		}
	}
	return filepath.Join(homeDir, "go", "bin")
}

// purgeLegacyDuplicateBinary removes obsolete nomos and nomos-plugin-* binaries in ~/.nomos/bin (Law 6).
func purgeLegacyDuplicateBinary(homeDir, canonicalTarget string) {
	legacyDir := filepath.Join(homeDir, constants.DirNomosHome, "bin")
	if filepath.Clean(legacyDir) == filepath.Clean(filepath.Dir(canonicalTarget)) {
		return
	}
	entries, err := os.ReadDir(legacyDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		n := entry.Name()
		if n == "nomos" || strings.HasPrefix(n, "nomos-plugin-") {
			p := filepath.Join(legacyDir, n)
			if rmErr := os.Remove(p); rmErr == nil {
				fmt.Printf("🧹 Purged legacy duplicate binary %s (Law 6 SSoT)\n", p)
			}
		}
	}
	RemoveBestEffort(legacyDir)
}

func buildPostSyncEnv(baseEnv, compiledTargets, buildTags []string) []string {
	out := make([]string, 0, len(baseEnv)+2)
	for _, entry := range baseEnv {
		if strings.HasPrefix(entry, envRecompiledTargets+"=") || strings.HasPrefix(entry, envRecompiledBuildTags+"=") {
			continue
		}
		out = append(out, entry)
	}
	if len(compiledTargets) > 0 {
		out = append(out, envRecompiledTargets+"="+strings.Join(compiledTargets, ","))
	}
	if len(buildTags) > 0 {
		out = append(out, envRecompiledBuildTags+"="+strings.Join(buildTags, ","))
	}
	return out
}

// runPostSyncScript executes an optional workspace post-sync lifecycle script
// (.agents/scripts/post-sync.sh) after 2PC trunk merge and Go binary synchronization.
func runPostSyncScript(repoRoot string, compiledTargets, buildTags []string) {
	if strings.TrimSpace(repoRoot) == "" {
		return
	}
	scriptPath := filepath.Join(repoRoot, constants.DirAgents, "scripts", "post-sync.sh")
	info, err := os.Stat(scriptPath)
	if err != nil || info.IsDir() {
		return
	}
	cmd := exec.Command("bash", scriptPath)
	cmd.Dir = repoRoot
	cmd.Env = buildPostSyncEnv(os.Environ(), compiledTargets, buildTags)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if runErr := cmd.Run(); runErr != nil {
		fmt.Printf("⚠️  Warning: post-sync script failed: %v\n", runErr)
	}
}
