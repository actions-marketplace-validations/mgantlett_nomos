package initcmd

import (
	"bufio"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var nonSubstrateTopDirs = map[string]bool{
	"docs": true, "doc": true, "intent": true, "examples": true,
	"example": true, "benchmarks": true, "benchmark": true,
	"bench": true, "scripts": true, "hack": true,
	"contrib": true, "packaging": true, "deploy": true, "assets": true,
}

type brownfieldScanState struct {
	hasAnySource  bool
	hasRootSource bool
	hasLargeFile  bool
	topDirs       map[string]bool
}

func detectBrownfieldWorkspace(dir string) (bool, []string) {
	st := &brownfieldScanState{topDirs: make(map[string]bool)}
	walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		return visitBrownfieldEntry(dir, path, d, err, st)
	})
	if walkErr != nil || !st.hasAnySource {
		return false, nil
	}
	if isCanonicalCleanDualPlane(dir, st) {
		return false, nil
	}
	if st.hasRootSource || len(st.topDirs) == 0 {
		return true, nil
	}
	return true, tui.SortedMapKeys(st.topDirs)
}

func visitBrownfieldEntry(root, path string, d fs.DirEntry, err error, st *brownfieldScanState) error {
	if err != nil || d == nil {
		return nil
	}
	if d.IsDir() {
		if path != root && shouldSkipBrownfieldScanDir(d.Name()) {
			return filepath.SkipDir
		}
		return nil
	}
	if !isImplementationSourceFile(d.Name()) {
		return nil
	}
	rel, rErr := filepath.Rel(root, path)
	if rErr != nil {
		return nil
	}
	recordDiscoveredSourceFile(path, filepath.ToSlash(rel), d.Name(), st)
	return nil
}

func recordDiscoveredSourceFile(absPath, slashRel, name string, st *brownfieldScanState) {
	st.hasAnySource = true
	if !st.hasLargeFile && fileExceedsLineLimit(absPath, 400) {
		st.hasLargeFile = true
	}
	if !strings.Contains(slashRel, "/") {
		if !isRootToolingConfigFile(name) {
			st.hasRootSource = true
		}
		return
	}
	top := strings.SplitN(slashRel, "/", 2)[0]
	lowerTop := strings.ToLower(top)
	if !strings.HasPrefix(top, ".") && !nonSubstrateTopDirs[lowerTop] && !workspace.IsTestDirName(lowerTop) {
		st.topDirs[top] = true
	}
}

func isCanonicalCleanDualPlane(dir string, st *brownfieldScanState) bool {
	if st.hasRootSource || st.hasLargeFile {
		return false
	}
	if len(st.topDirs) != 1 || !st.topDirs["substrate"] {
		return false
	}
	fi, err := os.Stat(filepath.Join(dir, "intent"))
	return err == nil && fi.IsDir()
}

func fileExceedsLineLimit(path string, limit int) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	lines := 0
	for sc.Scan() {
		lines++
		if lines > limit {
			return true
		}
	}
	return false
}

func shouldSkipBrownfieldScanDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "build.") || strings.HasPrefix(lower, "dist.") || strings.HasPrefix(lower, "out.") || lower == "testdata" || lower == "env" {
		return true
	}
	return workspace.IsIgnoredScanDir(name)
}

func isImplementationSourceFile(name string) bool {
	if workspace.IsTestFileName(name) || workspace.IsTypeDeclarationFile(name) {
		return false
	}
	return workspace.IsCodeSourceExt(name)
}

func isRootToolingConfigFile(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "setup.py", "conftest.py", "noxfile.py", "fabfile.py", "tasks.py", "manage.py":
		return true
	}
	return workspace.IsJSConfigFilePath(lower)
}

// NomosYAMLRenderOptions controls nomos.yaml scaffolding calibration (@intent task_lifecycle_cli_spec.md).
type NomosYAMLRenderOptions struct {
	RawTemplate     string
	ProjectName     string
	Branch          string
	IsolationMode   string
	ShadowMode      bool
	ForceBrownfield bool
	ForceStrict     bool
}

// RenderScaffoldedNomosYAML populates a nomos.yaml template with detected project metadata, branch, and brownfield settings (@intent task_lifecycle_cli_spec.md).
func RenderScaffoldedNomosYAML(dir, rawTemplate, projectName, branch string) string {
	return RenderScaffoldedNomosYAMLWithOptions(dir, rawTemplate, projectName, branch, false)
}

// RenderScaffoldedNomosYAMLWithOptions renders nomos.yaml and optionally forces brownfield strict_mode: false calibration (@intent task_lifecycle_cli_spec.md).
func RenderScaffoldedNomosYAMLWithOptions(dir, rawTemplate, projectName, branch string, forceBrownfield bool) string {
	return RenderScaffoldedNomosYAMLConfigured(dir, NomosYAMLRenderOptions{
		RawTemplate:     rawTemplate,
		ProjectName:     projectName,
		Branch:          branch,
		IsolationMode:   config.IsolationModeWorktree,
		ForceBrownfield: forceBrownfield,
	})
}

// RenderScaffoldedNomosYAMLConfigured renders nomos.yaml with explicit isolation mode and strict/brownfield controls (@intent task_lifecycle_cli_spec.md).
func RenderScaffoldedNomosYAMLConfigured(dir string, opts NomosYAMLRenderOptions) string {
	content := strings.ReplaceAll(opts.RawTemplate, "{{.ProjectName}}", opts.ProjectName)
	content = strings.ReplaceAll(content, "{{.DefaultBranch}}", opts.Branch)
	content = ApplyIsolationMode(content, opts.IsolationMode)
	content = ApplyShadowMode(content, opts.ShadowMode)

	isBrownfield, substrateRoots := detectBrownfieldWorkspace(dir)
	if opts.ForceStrict {
		content = ApplyStrictMode(content, true)
	} else if isBrownfield || opts.ForceBrownfield || opts.IsolationMode == config.IsolationModeBranch {
		content = ApplyStrictMode(content, false)
	}
	if !isBrownfield && !opts.ForceBrownfield {
		return content
	}
	strictAnchor := "        strict_mode: false\n"
	if opts.ForceStrict {
		strictAnchor = "        strict_mode: true\n"
	}
	if len(substrateRoots) > 0 {
		var sb strings.Builder
		sb.WriteString("        substrate_source_roots:\n")
		for _, r := range substrateRoots {
			sb.WriteString("            - \"")
			sb.WriteString(r)
			sb.WriteString("\"\n")
		}
		commentedBlock := "        # substrate_source_roots:\n        #     - \"src\"\n        #     - \"cmd\"\n"
		if strings.Contains(content, commentedBlock) {
			content = strings.Replace(content, commentedBlock, sb.String(), 1)
		} else {
			content = strings.Replace(content, strictAnchor, strictAnchor+sb.String(), 1)
		}
	}
	if inferred := impact.InferCleanArchitectureBoundaries(dir); len(inferred) > 0 {
		content = injectScaffoldedArchitectureBoundaries(content, inferred, strictAnchor)
	}
	return content
}

// ApplyStrictMode updates governance.quality_gates.strict_mode in nomos.yaml content (@intent task_lifecycle_cli_spec.md).
func ApplyStrictMode(content string, strict bool) string {
	val := "false"
	if strict {
		val = "true"
	}
	target := "strict_mode: " + val
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "strict_mode:") {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			lines[i] = indent + target
			return strings.Join(lines, "\n")
		}
	}
	return content
}

// ApplyIsolationMode updates governance.boundary.isolation_mode in nomos.yaml content (@intent task_lifecycle_cli_spec.md).
func ApplyIsolationMode(content, mode string) string {
	if mode != config.IsolationModeBranch && mode != config.IsolationModeWorktree {
		return content
	}
	target := `isolation_mode: "` + mode + `"`
	lines := strings.Split(content, "\n")
	replaced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "isolation_mode:") {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			lines[i] = indent + target
			replaced = true
			break
		}
	}
	if replaced {
		return strings.Join(lines, "\n")
	}
	for i, line := range lines {
		if strings.TrimSpace(line) == "enforce: true" || strings.TrimSpace(line) == "enforce: false" {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			lines = append(lines[:i+1], append([]string{indent + target}, lines[i+1:]...)...)
			return strings.Join(lines, "\n")
		}
	}
	return content
}

// ApplyShadowMode enables or clears governance.boundary.shadow_mode in nomos.yaml content (@intent task_lifecycle_cli_spec.md).
func ApplyShadowMode(content string, shadow bool) string {
	lines := strings.Split(content, "\n")
	if !shadow {
		out := make([]string, 0, len(lines))
		for _, line := range lines {
			if strings.HasPrefix(strings.TrimSpace(line), "shadow_mode:") {
				continue
			}
			out = append(out, line)
		}
		return strings.Join(out, "\n")
	}
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "shadow_mode:") {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			lines[i] = indent + "shadow_mode: true"
			return strings.Join(lines, "\n")
		}
	}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "isolation_mode:") || trimmed == "enforce: true" || trimmed == "enforce: false" {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			lines = append(lines[:i+1], append([]string{indent + "shadow_mode: true"}, lines[i+1:]...)...)
			return strings.Join(lines, "\n")
		}
	}
	return content
}

func injectScaffoldedArchitectureBoundaries(content string, rules []config.ArchitectureBoundaryRule, strictAnchor string) string {
	rendered := renderArchitectureBoundariesYAMLBlock(rules)
	commentedBoundaryBlock := "        # architecture_boundaries:\n" +
		"        #     - name: \"domain-purity\"\n" +
		"        #       from: \"src/domain/**\"\n" +
		"        #       forbid_imports:\n" +
		"        #           - \"src/infra/**\"\n" +
		"        #           - \"src/api/**\"\n"
	if strings.Contains(content, commentedBoundaryBlock) {
		return strings.Replace(content, commentedBoundaryBlock, rendered, 1)
	}
	return strings.Replace(content, strictAnchor, strictAnchor+rendered, 1)
}

func renderArchitectureBoundariesYAMLBlock(rules []config.ArchitectureBoundaryRule) string {
	var sb strings.Builder
	sb.WriteString("        architecture_boundaries:\n")
	for _, r := range rules {
		sb.WriteString("            - name: \"")
		sb.WriteString(r.Name)
		sb.WriteString("\"\n              from: \"")
		sb.WriteString(r.From)
		sb.WriteString("\"\n              forbid_imports:\n")
		for _, f := range r.ForbidImports {
			sb.WriteString("                  - \"")
			sb.WriteString(f)
			sb.WriteString("\"\n")
		}
	}
	return sb.String()
}
