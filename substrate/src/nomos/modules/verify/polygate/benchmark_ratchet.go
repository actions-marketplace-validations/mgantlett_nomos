// @intent nomos_intent_traceability_spec.md
package polygate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	// DefaultBenchmarkBaselineFile is the default workspace-relative baseline metric file.
	DefaultBenchmarkBaselineFile = "nomos.bench.baseline.json"
	// DefaultBenchmarkMaxRegressionPct is the default allowed regression percentage.
	DefaultBenchmarkMaxRegressionPct = 15.0
	corpusOracleTimeout              = 120 * time.Second
)

var (
	goBenchLineRe = regexp.MustCompile(`^(Benchmark[^\s]+)\s+\d+\s+(.+)$`)
	goBenchPairRe = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s+(ns/op|B/op|allocs/op)`)
)

func gateFailure(gateName, msg, remedy string) *vscope.GateResult {
	return &vscope.GateResult{GateName: gateName, Passed: false, Message: msg, Remedy: remedy}
}

// EvaluateBenchmarkRatchet runs governance.quality_gates.benchmark_ratchet when configured.
// @intent nomos_intent_traceability_spec.md #BenchmarkRatchetConfig
func EvaluateBenchmarkRatchet(gateName string, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil || cfg.Governance.QualityGates.BenchmarkRatchet == nil {
		return "", nil
	}
	br := cfg.Governance.QualityGates.BenchmarkRatchet
	if strings.TrimSpace(br.Command) == "" {
		return "", nil
	}
	basePath := resolveBenchmarkBaselinePath(root, br)
	var baseline map[string]float64
	if raw, err := os.ReadFile(basePath); err != nil || json.Unmarshal(raw, &baseline) != nil {
		return "", gateFailure(gateName, fmt.Sprintf("benchmark_ratchet baseline unavailable (%s): %v", filepath.Base(basePath), err), "seed or refresh the benchmark baseline via 'nomos verify --update-bench-baseline'")
	}
	current, runErr := runBenchmarkCommand(root, br.Command)
	if runErr != nil {
		return "", gateFailure(gateName, fmt.Sprintf("benchmark_ratchet command failed: %v", runErr), "fix the benchmark command in governance.quality_gates.benchmark_ratchet.command")
	}
	maxPct := DefaultBenchmarkMaxRegressionPct
	if br.MaxRegressionPct > 0 {
		maxPct = br.MaxRegressionPct
	}
	if regressions := CompareBenchmarkAgainstBaseline(baseline, current, maxPct); len(regressions) > 0 {
		return "", gateFailure(gateName, fmt.Sprintf("benchmark_ratchet regression(s) exceeded +%.1f%% budget: %s", maxPct, strings.Join(regressions, "; ")), "optimize the hot-path regression or intentionally refresh baseline via 'nomos verify --update-bench-baseline'")
	}
	return fmt.Sprintf("Bench(%d metrics ok)", len(current)), nil
}

// UpdateBenchmarkBaseline executes the configured benchmark command and writes pinned baseline metrics to disk.
// @intent nomos_intent_traceability_spec.md #BenchmarkRatchetConfig
func UpdateBenchmarkBaseline(root string, br *config.BenchmarkRatchetConfig) (string, map[string]float64, error) {
	if br == nil || strings.TrimSpace(br.Command) == "" {
		return "", nil, fmt.Errorf("governance.quality_gates.benchmark_ratchet.command is not configured in nomos.yaml")
	}
	metrics, err := runBenchmarkCommand(root, br.Command)
	if err != nil {
		return "", nil, err
	}
	if len(metrics) == 0 {
		return "", nil, fmt.Errorf("benchmark command emitted zero parseable Go -bench or JSON metrics")
	}
	target := resolveBenchmarkBaselinePath(root, br)
	raw, mErr := json.MarshalIndent(metrics, "", "  ")
	if mErr != nil {
		return "", nil, mErr
	}
	return target, metrics, os.WriteFile(target, append(raw, '\n'), 0o644)
}

func runBenchmarkCommand(root, cmdLine string) (map[string]float64, error) {
	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/C"
	}
	cmd := exec.Command(shell, flag, cmdLine)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", EnvToolchainGateKV)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return ParseBenchmarkMetrics(string(out)), nil
}

// ParseBenchmarkMetrics extracts metric maps from JSON object stdout or Go 'go test -bench' lines.
// @intent nomos_intent_traceability_spec.md #BenchmarkRatchetConfig
func ParseBenchmarkMetrics(stdout string) map[string]float64 {
	metrics := make(map[string]float64)
	if trimmed := strings.TrimSpace(stdout); strings.HasPrefix(trimmed, "{") {
		var parsed map[string]float64
		if json.Unmarshal([]byte(trimmed), &parsed) == nil && len(parsed) > 0 {
			return parsed
		}
	}
	for _, line := range NonEmptyLines(stdout) {
		m := goBenchLineRe.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		name := stripGoBenchCPUSuffix(m[1])
		for _, pair := range goBenchPairRe.FindAllStringSubmatch(m[2], -1) {
			if len(pair) == 3 {
				if val, err := strconv.ParseFloat(pair[1], 64); err == nil && !math.IsNaN(val) && !math.IsInf(val, 0) {
					metrics[name+"."+strings.ReplaceAll(pair[2], "/", "_")] = val
				}
			}
		}
	}
	return metrics
}

func stripGoBenchCPUSuffix(name string) string {
	if idx := strings.LastIndexByte(name, '-'); idx > 0 && idx+1 < len(name) {
		if _, err := strconv.Atoi(name[idx+1:]); err == nil {
			return name[:idx]
		}
	}
	return name
}

// CompareBenchmarkAgainstBaseline returns regressions exceeding maxRegressionPct over baseline metrics.
// @intent nomos_intent_traceability_spec.md #BenchmarkRatchetConfig
func CompareBenchmarkAgainstBaseline(baseline, current map[string]float64, maxRegressionPct float64) []string {
	var regressions []string
	for _, k := range sortedMapKeys(baseline) {
		baseVal, curVal := baseline[k], current[k]
		if _, exists := current[k]; !exists || baseVal <= 0 {
			continue
		}
		if limit := baseVal * (1.0 + maxRegressionPct/100.0); curVal > limit {
			regressions = append(regressions, fmt.Sprintf("%s: %.2f > %.2f (+%.1f%%)", k, curVal, limit, ((curVal-baseVal)/baseVal)*100.0))
		}
	}
	return regressions
}

func resolveBenchmarkBaselinePath(root string, br *config.BenchmarkRatchetConfig) string {
	rel := strings.TrimSpace(br.BaselineFile)
	if rel == "" {
		rel = DefaultBenchmarkBaselineFile
	}
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

// EvaluateCorpusOracle executes governance.quality_gates.corpus_command when configured.
func EvaluateCorpusOracle(gateName string, ctx *vscope.VerifyContext, root string) (string, *vscope.GateResult) {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil || strings.TrimSpace(cfg.Governance.QualityGates.CorpusCommand) == "" {
		return "", nil
	}
	tCtx, cancel := context.WithTimeout(context.Background(), corpusOracleTimeout)
	defer cancel()

	cmd := exec.CommandContext(tCtx, "sh", "-c", strings.TrimSpace(cfg.Governance.QualityGates.CorpusCommand))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "NOMOS_WORKTREE_ROOT="+root, "NOMOS_BASELINE_REF="+resolveBaselineCommitRef(ctx, root), EnvToolchainGateKV, "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", gateFailure(gateName, fmt.Sprintf("reference corpus regression check failed: %s", TruncateToolchainOutput(string(out))), "resolve regressions reported by governance.quality_gates.corpus_command")
	}
	return "Corpus(0 regressions)", nil
}

// ScanTempBaselineViolations materializes baseBytes in a temporary file for path-based baseline scanners.
func ScanTempBaselineViolations(absPath string, baseBytes []byte, scanPath func(tempPath string) []string) []string {
	hits, ok := withTempDir("nomos-base-*", func(dir string) []string {
		tmpPath := filepath.Join(dir, "baseline"+filepath.Ext(absPath))
		if os.WriteFile(tmpPath, baseBytes, 0o600) != nil {
			return nil
		}
		return scanPath(tmpPath)
	})
	if !ok {
		return nil
	}
	return hits
}

// CountRatchetedDocstringsForFile evaluates exported docstring coverage excluding pre-existing undocumented baseline symbols.
func CountRatchetedDocstringsForFile(ctx *vscope.VerifyContext, srcDir, path, rel string) (int, int, []string, bool) {
	baseBytes, ok := LoadBaselineFileBytes(ctx, srcDir, path)
	if !vscope.IsBrownfieldRatchetActive(ctx) || !ok {
		return 0, 0, nil, false
	}
	curBytes, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, nil, true
	}
	baseDocMap, curDocMap := extractExportedDocMap(path, baseBytes), extractExportedDocMap(path, curBytes)
	var total, documented int
	var missing []string
	for name, curDoc := range curDocMap {
		if baseDoc, existed := baseDocMap[name]; !existed || baseDoc {
			total++
			if curDoc {
				documented++
			} else {
				missing = append(missing, fmt.Sprintf("%s (%s)", rel, name))
			}
		}
	}
	return total, documented, missing, true
}

func isBoilerplateGoDocComment(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "executes deterministic ") && strings.Contains(lower, " verification logic")
}

func extractExportedDocMap(path string, content []byte) map[string]bool {
	res := make(map[string]bool)
	if strings.HasSuffix(path, ".go") {
		fset := token.NewFileSet()
		if node, err := parser.ParseFile(fset, path, content, parser.ParseComments); err == nil {
			for _, decl := range node.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.IsExported() {
					res[fn.Name.Name] = fn.Doc != nil && len(fn.Doc.List) > 0 && !isBoilerplateGoDocComment(fn.Doc.Text())
				}
			}
		}
		return res
	}
	if engine, err := polyast.GetDefaultEngine(); err == nil {
		if rep, pErr := engine.ParseAndEvaluate(context.Background(), path, content); pErr == nil && rep != nil {
			for _, fn := range rep.Functions {
				res[fn.Name] = fn.Documented
			}
		}
	}
	return res
}

// CollectBaselineStringLiterals populates baseCounts with string literals from baseline source bytes.
func CollectBaselineStringLiterals(ctx *vscope.VerifyContext, targetDir, path string, fset *token.FileSet, baseCounts map[string]map[string]int, collectPolyglot func(path string, data []byte, counts map[string]map[string]int), collectGo func(fset *token.FileSet, path string, src any, counts map[string]map[string]int)) {
	if baseBytes, ok := LoadBaselineFileBytes(ctx, targetDir, path); ok {
		if strings.HasSuffix(path, ".go") {
			collectGo(fset, path, baseBytes, baseCounts)
		} else {
			collectPolyglot(path, baseBytes, baseCounts)
		}
	}
}

// FilterRatchetedForbiddenLiterals filters forbidden literal findings against baseline occurrences.
func FilterRatchetedForbiddenLiterals(ctx *vscope.VerifyContext, root, path string, patterns, cur []string, scanFile func(root, path string, patterns []string) []string) []string {
	rel := RelativeOrFullPath(root, path)
	return FilterNetNewLineViolations(ctx, root, path, cur, func(baseBytes []byte) []string {
		return ScanTempBaselineViolations(path, baseBytes, func(tmpPath string) []string {
			raw := scanFile(filepath.Dir(tmpPath), tmpPath, patterns)
			tmpBase := filepath.Base(tmpPath)
			for i, item := range raw {
				raw[i] = strings.Replace(item, tmpBase, rel, 1)
			}
			return raw
		})
	})
}

// RelativeOrFullPath returns slash-normalized path relative to base, falling back to target on error.
func RelativeOrFullPath(base, target string) string {
	if rel, err := filepath.Rel(base, target); err == nil {
		return filepath.ToSlash(rel)
	}
	return target
}

// FindSubstrateSrc locates the canonical substrate source root inside root.
func FindSubstrateSrc(root string) string {
	for _, c := range []string{filepath.Join(root, "substrate"), filepath.Join(root, "substrate", "src", "nomos"), filepath.Join(root, "src", "nomos")} {
		if vscope.DirExists(c) {
			return c
		}
	}
	return root
}

// NonEmptyLines splits raw on newlines and returns trimmed non-empty lines.
func NonEmptyLines(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SortedSetKeys returns sorted string keys from a boolean map set.
func SortedSetKeys(m map[string]bool) []string {
	var keys []string
	for k, v := range m {
		if v {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// MaxInt returns the larger of two integers.
func MaxInt(a, b int) int {
	if b > a {
		return b
	}
	return a
}

// CountBytesLines counts lines in data including any unterminated trailing line.
func CountBytesLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	lines := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		lines++
	}
	return lines
}
