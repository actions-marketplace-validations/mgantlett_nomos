package xray

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

const (
	defaultTopFunctions      = 15
	maxFunctionsTableBytes   = 3800
	defaultWrapperBurstCount = 3
)

// FunctionScanOptions configures targeted or repository-wide function complexity scanning.
type FunctionScanOptions struct {
	Top                  int
	MaxNPath             int
	BlockTrivialWrappers bool
}

// ComplexityMetricRow summarizes one metric dimension across all scanned functions.
type ComplexityMetricRow struct {
	Metric string  `json:"metric"`
	Total  int     `json:"total"`
	Avg    float64 `json:"avg"`
	Max    int     `json:"max"`
	Worst  string  `json:"worst,omitempty"`
}

// XrayFunctionsReport holds compact agent-first function-level complexity metrics.
type XrayFunctionsReport struct {
	FilesScanned      int                      `json:"files_scanned"`
	TotalLOC          int                      `json:"total_loc"`
	FunctionsCount    int                      `json:"functions_count"`
	TrivialWrappers   int                      `json:"trivial_wrappers"`
	WrapperBurstFiles []string                 `json:"wrapper_burst_files,omitempty"`
	Summary           []ComplexityMetricRow    `json:"summary"`
	TopFunctions      []polyast.FunctionMetric `json:"top_functions"`
	Violations        []string                 `json:"violations,omitempty"`
	Passed            bool                     `json:"passed"`
}

// ScanFunctions scans one or more file or directory targets using the shared 12-language polyast SSoT.
func ScanFunctions(targets []string, opts FunctionScanOptions) (*XrayFunctionsReport, error) {
	if opts.Top <= 0 {
		opts.Top = defaultTopFunctions
	}
	baseRoot, files, err := collectFunctionScanTargets(targets)
	if err != nil {
		return nil, err
	}
	rep := &XrayFunctionsReport{Passed: true}
	var allFuncs []polyast.FunctionMetric
	for _, absPath := range files {
		rel := relScanPath(baseRoot, absPath)
		lang := polyast.DetectLanguage(absPath)
		if lang == "" {
			continue
		}
		raw, rErr := os.ReadFile(absPath)
		if rErr != nil {
			continue
		}
		funcs, eErr := polyast.ExtractFunctions(lang, rel, raw)
		if eErr != nil {
			continue
		}
		rep.FilesScanned++
		rep.TotalLOC += countRawLines(raw)
		fileWrappers := 0
		for _, fn := range funcs {
			if fn.TrivialWrapper {
				fileWrappers++
				rep.TrivialWrappers++
			}
			allFuncs = append(allFuncs, fn)
		}
		if fileWrappers >= defaultWrapperBurstCount {
			rep.WrapperBurstFiles = append(rep.WrapperBurstFiles, rel)
		}
	}
	rep.FunctionsCount = len(allFuncs)
	rep.Summary = buildComplexitySummaryRows(allFuncs)
	rep.TopFunctions = selectTopFunctions(allFuncs, opts.Top)
	applyFunctionOptInGates(rep, allFuncs, opts)
	return rep, nil
}

// RenderFunctionsTable formats a compact, token-lean (<4 KB) terminal table for agents and humans.
func RenderFunctionsTable(rep *XrayFunctionsReport) string {
	if rep == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Overview: %d functions | %d files | %d lines | %d wrappers\n\n",
		rep.FunctionsCount, rep.FilesScanned, rep.TotalLOC, rep.TrivialWrappers)
	b.WriteString("Complexity     total     avg      max  worst\n")
	for _, row := range rep.Summary {
		fmt.Fprintf(&b, "%-12s %7d %7.1f %8d  %s\n", row.Metric, row.Total, row.Avg, row.Max, row.Worst)
	}
	if len(rep.WrapperBurstFiles) > 0 {
		fmt.Fprintf(&b, "\nWrapper Burst (>=3 unexported forwarding helpers): %s\n", strings.Join(rep.WrapperBurstFiles, ", "))
	}
	if len(rep.TopFunctions) > 0 {
		b.WriteString("\nTop Functions (cog / npath / cyc / nest / exits / loc):\n")
		for _, fn := range rep.TopFunctions {
			tag := ""
			if fn.TrivialWrapper {
				tag = " [wrapper]"
			}
			line := fmt.Sprintf("  %3d / %6d / %2d / %d / %2d / %3d  %s (%s:%d)%s\n",
				fn.Cognitive, fn.NPath, fn.Complexity, fn.MaxNesting, fn.Exits, fn.LOC, fn.Name, fn.File, fn.Line, tag)
			if b.Len()+len(line) > maxFunctionsTableBytes {
				break
			}
			b.WriteString(line)
		}
	}
	for _, v := range rep.Violations {
		line := fmt.Sprintf("FAIL: %s\n", v)
		if b.Len()+len(line) <= maxFunctionsTableBytes {
			b.WriteString(line)
		}
	}
	return b.String()
}

func collectFunctionScanTargets(targets []string) (string, []string, error) {
	if len(targets) == 0 {
		targets = []string{"."}
	}
	cwd, _ := os.Getwd()
	seen := make(map[string]struct{})
	var files []string
	baseRoot := cwd
	for idx, raw := range targets {
		abs, err := filepath.Abs(raw)
		if err != nil {
			return "", nil, err
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", nil, err
		}
		if idx == 0 {
			if info.IsDir() {
				baseRoot = abs
			} else {
				baseRoot = filepath.Dir(abs)
			}
		}
		if !info.IsDir() {
			appendUniquePath(&files, seen, abs)
			continue
		}
		if err := walkScanDir(abs, &files, seen); err != nil {
			return "", nil, err
		}
	}
	sort.Strings(files)
	return baseRoot, files, nil
}

func walkScanDir(dir string, files *[]string, seen map[string]struct{}) error {
	return filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" || name == "worktrees" || name == "dist" || name == "build" {
				return filepath.SkipDir
			}
			return nil
		}
		if polyast.DetectLanguage(path) != "" {
			appendUniquePath(files, seen, path)
		}
		return nil
	})
}

func appendUniquePath(files *[]string, seen map[string]struct{}, p string) {
	if _, ok := seen[p]; ok {
		return
	}
	seen[p] = struct{}{}
	*files = append(*files, p)
}

func relScanPath(baseRoot, absPath string) string {
	if rel, err := filepath.Rel(baseRoot, absPath); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filepath.Base(absPath))
}

func countRawLines(raw []byte) int {
	if len(raw) == 0 {
		return 0
	}
	n := 1
	for _, b := range raw {
		if b == '\n' {
			n++
		}
	}
	return n
}

func buildComplexitySummaryRows(funcs []polyast.FunctionMetric) []ComplexityMetricRow {
	extractors := []struct {
		name string
		get  func(polyast.FunctionMetric) int
	}{
		{"cognitive", func(f polyast.FunctionMetric) int { return f.Cognitive }},
		{"cyclomatic", func(f polyast.FunctionMetric) int { return f.Complexity }},
		{"nesting", func(f polyast.FunctionMetric) int { return f.MaxNesting }},
		{"npath", func(f polyast.FunctionMetric) int { return f.NPath }},
		{"exits", func(f polyast.FunctionMetric) int { return f.Exits }},
	}
	rows := make([]ComplexityMetricRow, 0, len(extractors))
	for _, ex := range extractors {
		total, maxVal := 0, 0
		worst := ""
		for _, fn := range funcs {
			v := ex.get(fn)
			total += v
			if v > maxVal {
				maxVal = v
				worst = fmt.Sprintf("%s (%s:%d)", fn.Name, fn.File, fn.Line)
			}
		}
		avg := 0.0
		if len(funcs) > 0 {
			avg = float64(total) / float64(len(funcs))
		}
		rows = append(rows, ComplexityMetricRow{Metric: ex.name, Total: total, Avg: avg, Max: maxVal, Worst: worst})
	}
	return rows
}

func selectTopFunctions(funcs []polyast.FunctionMetric, limit int) []polyast.FunctionMetric {
	sorted := append([]polyast.FunctionMetric(nil), funcs...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Cognitive != sorted[j].Cognitive {
			return sorted[i].Cognitive > sorted[j].Cognitive
		}
		if sorted[i].NPath != sorted[j].NPath {
			return sorted[i].NPath > sorted[j].NPath
		}
		return sorted[i].Complexity > sorted[j].Complexity
	})
	if len(sorted) > limit {
		sorted = sorted[:limit]
	}
	return sorted
}

func applyFunctionOptInGates(rep *XrayFunctionsReport, funcs []polyast.FunctionMetric, opts FunctionScanOptions) {
	if opts.MaxNPath > 0 {
		for _, fn := range funcs {
			if fn.NPath > opts.MaxNPath {
				rep.Passed = false
				rep.Violations = append(rep.Violations, fmt.Sprintf("%s:%d (%s) npath %d > %d", fn.File, fn.Line, fn.Name, fn.NPath, opts.MaxNPath))
			}
		}
	}
	if opts.BlockTrivialWrappers {
		for _, fn := range funcs {
			if fn.TrivialWrapper {
				rep.Passed = false
				rep.Violations = append(rep.Violations, fmt.Sprintf("%s:%d (%s) unexported trivial forwarding wrapper", fn.File, fn.Line, fn.Name))
			}
		}
	}
}
