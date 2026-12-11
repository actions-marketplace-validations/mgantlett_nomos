// Package shellguard builds sub-5ms zero-subprocess Turn-0 container runtime
// handshakes for uninitialized sandbox directories.
package shellguard

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const maxReconEntries = 18

var reconToolchains = []string{
	"python3", "pytest", "uv", "node", "npm", "go", "rustc", "cargo",
	"gcc", "g++", "cmake", "make", "ffmpeg", "sqlite3", "jq", "git", "curl",
}

var reconSkipNames = map[string]bool{
	".git": true, "__pycache__": true, "node_modules": true, ".venv": true,
	".pytest_cache": true, ".mypy_cache": true, ".ruff_cache": true,
}

// FormatContainerRuntimeBrief builds a compact Turn-0 workspace, resource, toolchain,
// and budget orientation banner without spawning external subprocesses.
func FormatContainerRuntimeBrief(workDir string, budgetSec int, rootVersion string) string {
	cleanDir := strings.TrimSpace(workDir)
	if cleanDir == "" {
		cleanDir = "/app"
	}
	ver := strings.TrimSpace(rootVersion)
	if ver == "" {
		ver = "v4"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🛡️ Nomos Container Runtime Handshake (%s · zero-footprint sandbox)\n", ver))
	b.WriteString(fmt.Sprintf("  Working Dir       : %s\n", cleanDir))
	if entries := summarizeReconDirEntries(cleanDir); entries != "" {
		b.WriteString(fmt.Sprintf("  Workspace Entries : %s\n", entries))
	}
	b.WriteString(fmt.Sprintf("  System Resources  : %s\n", summarizeSystemResources()))
	if tools := detectInstalledToolchains(); len(tools) > 0 {
		b.WriteString(fmt.Sprintf("  Installed Tools   : %s\n", strings.Join(tools, ", ")))
	}
	if budgetSec > 0 {
		b.WriteString(fmt.Sprintf("  Session Budget    : %ds wall-clock limit (flush & verify deliverables before 80%%)\n", budgetSec))
	}
	b.WriteString("  Execution Rule    : Execute and verify modified code/artifacts against real inputs before ending session.")
	return b.String()
}

func summarizeReconDirEntries(dir string) string {
	list, err := os.ReadDir(dir)
	if err != nil || len(list) == 0 {
		return "(empty)"
	}
	var names []string
	total := 0
	for _, entry := range list {
		name := entry.Name()
		if reconSkipNames[name] {
			continue
		}
		total++
		if len(names) >= maxReconEntries {
			continue
		}
		if entry.IsDir() {
			names = append(names, name+"/")
			continue
		}
		if info, iErr := entry.Info(); iErr == nil {
			names = append(names, fmt.Sprintf("%s (%s)", name, formatHumanBytes(info.Size())))
		} else {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "(empty)"
	}
	sort.Strings(names)
	summary := strings.Join(names, ", ")
	if total > len(names) {
		summary += fmt.Sprintf(" (+%d more)", total-len(names))
	}
	return summary
}

func formatHumanBytes(size int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case size >= gb:
		return fmt.Sprintf("%.1fGB", float64(size)/float64(gb))
	case size >= mb:
		return fmt.Sprintf("%.1fMB", float64(size)/float64(mb))
	case size >= kb:
		return fmt.Sprintf("%.1fKB", float64(size)/float64(kb))
	default:
		return fmt.Sprintf("%dB", size)
	}
}

func summarizeSystemResources() string {
	parts := []string{fmt.Sprintf("%d CPU cores", runtime.NumCPU())}
	if availMB, totalMB, ok := readLinuxMemInfoMB(); ok {
		parts = append(parts, fmt.Sprintf("%d/%d MiB RAM available", availMB, totalMB))
	}
	if _, err := os.Stat("/dev/nvidia0"); err == nil {
		parts = append(parts, "NVIDIA GPU present")
	}
	return strings.Join(parts, " · ")
}

func readLinuxMemInfoMB() (int64, int64, bool) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	var totalKB, availKB int64
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			totalKB = parseMemInfoKB(line)
		} else if strings.HasPrefix(line, "MemAvailable:") {
			availKB = parseMemInfoKB(line)
		}
		if totalKB > 0 && availKB > 0 {
			break
		}
	}
	if totalKB <= 0 {
		return 0, 0, false
	}
	return availKB / 1024, totalKB / 1024, true
}

func parseMemInfoKB(line string) int64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	v, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func detectInstalledToolchains() []string {
	var found []string
	for _, bin := range reconToolchains {
		if _, err := exec.LookPath(bin); err == nil {
			found = append(found, bin)
		}
	}
	return found
}
