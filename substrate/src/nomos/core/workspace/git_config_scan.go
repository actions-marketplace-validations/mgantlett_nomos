// @intent nomos_hermetic_worktree_spec.md
// Package workspace provides workspace isolation, git hook management, and hermetic subprocess execution.
package workspace

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
)

// scanRepoLocalDriverPins parses repo-local git configs (and confined includes) with mtime memoization.
func scanRepoLocalDriverPins(topo dotGitTopology) ([]gitConfigPin, error) {
	roots := collectRepoConfigRootFiles(topo)
	if len(roots) == 0 {
		return nil, nil
	}
	cacheKey := strings.Join(roots, "|")
	if cached, ok := loadFreshCachedDriverPins(cacheKey); ok {
		return cached, nil
	}
	collector := &repoConfigPinCollector{
		canonRepoRoot: canonicalPathOrClean(topo.repoRoot),
		seenKeys:      make(map[string]bool),
		visitedFiles:  make(map[string]bool),
	}
	for _, cfgPath := range roots {
		if err := collector.parseFile(cfgPath, 0); err != nil {
			return nil, err
		}
	}
	storeCachedDriverPins(cacheKey, collector.stats, collector.pins)
	return collector.pins, nil
}

// collectRepoConfigRootFiles returns existing repo-local config and worktree config file paths.
func collectRepoConfigRootFiles(topo dotGitTopology) []string {
	candidates := []string{filepath.Join(topo.commonGitDir, gitConfigFileName)}
	if topo.worktreeGitDir != "" {
		candidates = append(candidates,
			filepath.Join(topo.worktreeGitDir, gitConfigFileName),
			filepath.Join(topo.worktreeGitDir, gitWorktreeConfigName),
		)
	}
	var out []string
	seen := make(map[string]bool, len(candidates))
	for _, p := range candidates {
		clean := filepath.Clean(p)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if fi, err := os.Lstat(clean); err == nil && fi.Mode().IsRegular() {
			out = append(out, clean)
		}
	}
	return out
}

// loadFreshCachedDriverPins returns memoized driver pins if every tracked file's mtime and size match disk.
func loadFreshCachedDriverPins(cacheKey string) ([]gitConfigPin, bool) {
	gitDriverCacheMu.RLock()
	entry, ok := gitDriverCache[cacheKey]
	gitDriverCacheMu.RUnlock()
	if !ok {
		return nil, false
	}
	for _, st := range entry.files {
		fi, err := os.Lstat(st.path)
		if err != nil || fi.ModTime().UnixNano() != st.modNano || fi.Size() != st.size {
			return nil, false
		}
	}
	return entry.pins, true
}

// storeCachedDriverPins persists parsed driver pins and file stat fingerprints into memory.
func storeCachedDriverPins(cacheKey string, files []cachedFileStat, pins []gitConfigPin) {
	gitDriverCacheMu.Lock()
	gitDriverCache[cacheKey] = cachedDriverScan{files: files, pins: pins}
	gitDriverCacheMu.Unlock()
}

// repoConfigPinCollector holds state for bounded recursive parsing of repo-local git config files.
type repoConfigPinCollector struct {
	canonRepoRoot string
	seenKeys      map[string]bool
	visitedFiles  map[string]bool
	stats         []cachedFileStat
	pins          []gitConfigPin
}

// addPin appends one unique GIT_CONFIG override pair.
func (c *repoConfigPinCollector) addPin(key, value string) {
	if c.seenKeys[key] {
		return
	}
	c.seenKeys[key] = true
	c.pins = append(c.pins, gitConfigPin{key: key, value: value})
}

// parseFile scans one git INI config file and recursively traverses confined [include] paths.
func (c *repoConfigPinCollector) parseFile(cfgPath string, depth int) error {
	if depth > gitMaxConfigIncludeDepth {
		return types.NewNomosError(types.ErrCodeBoundary, "repo-local git config include depth exceeds %d", gitMaxConfigIncludeDepth)
	}
	clean := filepath.Clean(cfgPath)
	if c.visitedFiles[clean] {
		return nil
	}
	fi, err := os.Lstat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return types.NewNomosError(types.ErrCodeBoundary, "unreadable git config %s: %v", clean, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return types.NewNomosError(types.ErrCodeBoundary, "hostile symlinked git config include rejected: %s", clean)
	}
	c.visitedFiles[clean] = true
	c.stats = append(c.stats, cachedFileStat{path: clean, modNano: fi.ModTime().UnixNano(), size: fi.Size()})
	data, rErr := os.ReadFile(clean)
	if rErr != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed reading git config %s: %v", clean, rErr)
	}
	return c.scanConfigBody(clean, string(data), depth)
}

// scanConfigBody walks INI sections and key/value assignments in one config payload.
func (c *repoConfigPinCollector) scanConfigBody(cfgPath, body string, depth int) error {
	section, sub := "", ""
	for _, rawLine := range joinContinuedConfigLines(body) {
		line := strings.TrimSpace(stripConfigComment(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if sec, subSec, ok := parseGitConfigSectionHeader(line); ok {
				section, sub = sec, subSec
			}
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		normKey := strings.ToLower(strings.TrimSpace(key))
		normVal := unquoteGitConfigValue(strings.TrimSpace(val))
		if err := c.handleEntry(cfgPath, section, sub, normKey, normVal, depth); err != nil {
			return err
		}
	}
	return nil
}

// isFilterDriverKey reports whether key configures a git clean/smudge/process filter driver.
func isFilterDriverKey(key string) bool {
	return key == "clean" || key == "smudge" || key == "process" || key == "required"
}

// isDiffDriverKey reports whether key configures a git textconv or external diff driver.
func isDiffDriverKey(key string) bool {
	return key == "textconv" || key == "command" || key == "cachetextconv"
}

// handleEntry emits driver neutralization pins or follows confined include directives.
func (c *repoConfigPinCollector) handleEntry(cfgPath, section, sub, key, val string, depth int) error {
	switch section {
	case "filter":
		if sub != "" && isFilterDriverKey(key) {
			c.neutralizeFilterDriver(sub)
		}
	case "diff":
		if sub != "" && isDiffDriverKey(key) {
			c.addPin("diff."+sub+".textconv", "")
			c.addPin("diff."+sub+".command", "")
		}
	case "core":
		if canonKey, ok := gitCoreExecKeys[key]; ok {
			c.addPin(canonKey, "")
		}
	case "credential":
		if key == "helper" {
			c.neutralizeCredentialHelper(sub)
		}
	case "include", "includeif":
		if key == "path" {
			return c.followConfinedInclude(cfgPath, val, depth+1)
		}
	}
	return nil
}

// neutralizeFilterDriver overrides every execution and required key for a repo-local filter driver.
func (c *repoConfigPinCollector) neutralizeFilterDriver(name string) {
	c.addPin("filter."+name+".clean", "")
	c.addPin("filter."+name+".smudge", "")
	c.addPin("filter."+name+".process", "")
	c.addPin("filter."+name+".required", gitValFalse)
}

// neutralizeCredentialHelper disables a repo-local credential helper entry.
func (c *repoConfigPinCollector) neutralizeCredentialHelper(sub string) {
	if sub == "" {
		c.addPin("credential.helper", "")
		return
	}
	c.addPin("credential."+sub+".helper", "")
}

// followConfinedInclude rejects escaping includes and parses repo-local included configs recursively.
func (c *repoConfigPinCollector) followConfinedInclude(parentCfg, rawTarget string, nextDepth int) error {
	if nextDepth > gitMaxConfigIncludeDepth {
		return types.NewNomosError(types.ErrCodeBoundary, "repo-local git config include depth exceeds %d", gitMaxConfigIncludeDepth)
	}
	trimmed := strings.TrimSpace(rawTarget)
	if trimmed == "" || strings.HasPrefix(trimmed, "~") || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, `\\`) {
		return types.NewNomosError(types.ErrCodeBoundary, "hostile git config include path rejected: %s", rawTarget)
	}
	resolved := trimmed
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(parentCfg), resolved)
	}
	resolved = filepath.Clean(resolved)
	canonTarget := canonicalPathOrClean(resolved)
	if canonTarget != c.canonRepoRoot && !strings.HasPrefix(canonTarget, c.canonRepoRoot+"/") && !isTrustedCIRunnerCredentialInclude(canonTarget) {
		return types.NewNomosError(types.ErrCodeBoundary, "git config include escapes repository root: %s", rawTarget)
	}
	return c.parseFile(resolved, nextDepth)
}

// isTrustedCIRunnerCredentialInclude reports whether canonTarget is an ephemeral actions/checkout credential config inside RUNNER_TEMP or /github/runner_temp.
func isTrustedCIRunnerCredentialInclude(canonTarget string) bool {
	runnerTemp := strings.TrimSpace(os.Getenv("RUNNER_TEMP"))
	if runnerTemp == "" {
		return false
	}
	base := path.Base(canonTarget)
	if !strings.HasPrefix(base, "git-credentials-") || !strings.HasSuffix(base, ".config") {
		return false
	}
	dir := path.Dir(canonTarget)
	canonTemp := strings.TrimRight(canonicalPathOrClean(runnerTemp), "/")
	return (canonTemp != "" && dir == canonTemp) || dir == "/github/runner_temp"
}

// joinContinuedConfigLines merges backslash-continued lines in git INI configuration files.
func joinContinuedConfigLines(body string) []string {
	rawLines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var out []string
	var buf strings.Builder
	for _, line := range rawLines {
		if strings.HasSuffix(line, `\`) && !strings.HasSuffix(line, `\\`) {
			buf.WriteString(strings.TrimSuffix(line, `\`))
			continue
		}
		buf.WriteString(line)
		out = append(out, buf.String())
		buf.Reset()
	}
	if buf.Len() > 0 {
		out = append(out, buf.String())
	}
	return out
}

// stripConfigComment removes unquoted trailing # or ; comments from one INI line.
func stripConfigComment(line string) string {
	inQuote, escaped := false, false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == '#' || ch == ';') {
			return line[:i]
		}
	}
	return line
}

// parseGitConfigSectionHeader extracts lowercased section and exact subsection names from [sec "sub"].
func parseGitConfigSectionHeader(line string) (string, string, bool) {
	end := strings.LastIndexByte(line, ']')
	if end <= 1 {
		return "", "", false
	}
	inner := strings.TrimSpace(line[1:end])
	if inner == "" {
		return "", "", false
	}
	qIdx := strings.IndexByte(inner, '"')
	if qIdx < 0 {
		return strings.ToLower(strings.TrimSpace(inner)), "", true
	}
	sec := strings.ToLower(strings.TrimSpace(inner[:qIdx]))
	sub := unquoteGitConfigValue(strings.TrimSpace(inner[qIdx:]))
	return sec, sub, sec != ""
}

// unquoteGitConfigValue removes enclosing double quotes and unescapes \" and \\ sequences.
func unquoteGitConfigValue(raw string) string {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return raw
	}
	var b strings.Builder
	escaped := false
	for i := 1; i < len(raw)-1; i++ {
		ch := raw[i]
		if escaped {
			b.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}
