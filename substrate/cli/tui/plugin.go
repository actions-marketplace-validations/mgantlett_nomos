package tui

import (
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/spf13/cobra"
)

const (
	externalPluginGroupID    = "plugins"
	externalPluginGroupTitle = "External Plugins:"
)

// DiscoverPlugins scans the configured plugin binary root for executable shims starting
// with "nomos-plugin-" and registers them as subcommands on the root CLI without shadowing
// built-in substrate commands (Law 6) or registering repository prohibited_commands.
func DiscoverPlugins(rootCmd *cobra.Command, prohibitedCommands []string) {
	DiscoverPluginsWithAllowlist(rootCmd, prohibitedCommands, nil)
}

// DiscoverPluginsWithAllowlist scans the configured plugin root for "nomos-plugin-*" binaries,
// enforcing optional allowed_plugins filtering, prohibited_commands, and Law 6 non-shadowing.
func DiscoverPluginsWithAllowlist(rootCmd *cobra.Command, prohibitedCommands, allowedPlugins []string) {
	pluginsRoot := getPluginsRoot()
	if pluginsRoot == "" {
		return
	}

	entries, err := os.ReadDir(pluginsRoot)
	if err != nil {
		return
	}

	blocked := toNormalizedSet(prohibitedCommands)
	allowed := toNormalizedSet(allowedPlugins)
	groupAdded := false
	for _, entry := range entries {
		if !isValidPlugin(pluginsRoot, entry) {
			continue
		}
		pluginCmd := buildPluginCmd(pluginsRoot, entry.Name())
		normUse := strings.ToLower(pluginCmd.Use)
		if blocked[normUse] || (len(allowed) > 0 && !allowed[normUse]) {
			continue
		}
		// Law 6 (Canonical Singularity): Never shadow or duplicate native substrate commands.
		if existing, _, fErr := rootCmd.Find([]string{pluginCmd.Use}); fErr == nil && existing != nil && existing != rootCmd {
			continue
		}
		if !groupAdded {
			rootCmd.AddGroup(&cobra.Group{ID: externalPluginGroupID, Title: externalPluginGroupTitle})
			groupAdded = true
		}
		rootCmd.AddCommand(pluginCmd)
	}
}

func toNormalizedSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, raw := range items {
		if trimmed := strings.ToLower(strings.TrimSpace(raw)); trimmed != "" {
			out[trimmed] = true
		}
	}
	return out
}

// getPluginsRoot returns NOMOS_PLUGINS_ROOT, GOBIN, or the first $(go env GOPATH)/bin directory.
func getPluginsRoot() string {
	if root := strings.TrimSpace(os.Getenv("NOMOS_PLUGINS_ROOT")); root != "" {
		return root
	}
	if gobin := strings.TrimSpace(os.Getenv("GOBIN")); gobin != "" {
		if _, err := os.Stat(gobin); err == nil {
			return gobin
		}
	}
	// Zero-Hardcoded-Path Law (Law 5): Dynamic GOPATH resolution with multi-entry SplitList support.
	gopath := firstGoPathEntry(build.Default.GOPATH)
	if gopath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		gopath = filepath.Join(home, "go")
	}
	expectedBinDir := filepath.Join(gopath, "bin")
	if _, err := os.Stat(expectedBinDir); err == nil {
		return expectedBinDir
	}
	return ""
}

func firstGoPathEntry(raw string) string {
	for _, entry := range filepath.SplitList(strings.TrimSpace(raw)) {
		if trimmed := strings.TrimSpace(entry); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func isValidPlugin(pluginsRoot string, entry os.DirEntry) bool {
	if entry.IsDir() || !strings.HasPrefix(entry.Name(), "nomos-plugin-") {
		return false
	}
	fullPath := filepath.Join(pluginsRoot, entry.Name())
	fi, err := os.Lstat(fullPath)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	if runtime.GOOS == "windows" {
		return hasWindowsExecutableExt(entry.Name())
	}
	return fi.Mode().Perm()&0111 != 0 && fi.Mode().Perm()&0002 == 0
}

func hasWindowsExecutableExt(filename string) bool {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".exe", ".cmd", ".bat":
		return true
	default:
		return false
	}
}

func buildPluginCmd(pluginsRoot, filename string) *cobra.Command {
	pluginName := strings.TrimPrefix(filename, "nomos-plugin-")
	pluginPath := filepath.Join(pluginsRoot, filename)

	if ext := filepath.Ext(pluginName); ext != "" {
		pluginName = strings.TrimSuffix(pluginName, ext)
	}

	return &cobra.Command{
		Use:                pluginName,
		GroupID:            externalPluginGroupID,
		Short:              fmt.Sprintf("External plugin: %s", pluginName),
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			execCmd := exec.Command(pluginPath, args...)
			execCmd.Stdout = os.Stdout
			execCmd.Stderr = os.Stderr
			execCmd.Stdin = os.Stdin
			execCmd.Env = buildPluginProtocolEnv(os.Environ())

			if err := execCmd.Run(); err != nil {
				return fmt.Errorf("plugin execution failed: %w", err)
			}
			return nil
		},
	}
}

// buildPluginProtocolEnv injects Nomos Subprocess Plugin Protocol v1 workspace variables dynamically (Law 5).
func buildPluginProtocolEnv(baseEnv []string) []string {
	env := append([]string(nil), baseEnv...)
	env = append(env, "NOMOS_PLUGIN_PROTOCOL="+config.PluginProtocolVersion)
	if cfgPath, err := config.LocateConfigPath(); err == nil && strings.TrimSpace(cfgPath) != "" {
		env = append(env, "NOMOS_CONFIG_PATH="+cfgPath, "NOMOS_REPO_ROOT="+filepath.Dir(cfgPath))
	}
	return env
}
