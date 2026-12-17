package polygate

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const rubyStdlibCoverageScript = `require "coverage"
Coverage.start(lines: true)
root = File.expand_path(ARGV.shift)
$LOAD_PATH.unshift(root, File.join(root, "lib"), File.join(root, "test"))
at_exit do
  st = $!
  if st.nil? || (st.is_a?(SystemExit) && st.success?)
    tot = 0
    hit = 0
    Coverage.result.each do |file, data|
      f = File.expand_path(file)
      next unless f.start_with?(root + "/")
      base = File.basename(f)
      next if base.end_with?("_test.rb", "_spec.rb") || f.include?("/test/") || f.include?("/spec/") || f.include?("/vendor/")
      lines = data.is_a?(Hash) ? data[:lines] : data
      next unless lines
      lines.each do |cnt|
        next if cnt.nil?
        tot += 1
        hit += 1 if cnt > 0
      end
    end
    puts format("NOMOS_RB_COV:%.2f", (hit * 100.0) / tot) if tot > 0
  end
end
ARGV.each { |tf| load File.expand_path(tf) }
`

type v8CoverageFile struct {
	Result []struct {
		URL       string `json:"url"`
		Functions []struct {
			Ranges []v8RangeCov `json:"ranges"`
		} `json:"functions"`
	} `json:"result"`
}

type v8RangeCov struct {
	StartOffset int `json:"startOffset"`
	EndOffset   int `json:"endOffset"`
	Count       int `json:"count"`
}

func runLivePolyglotCoverageProbes(ctx *vscope.VerifyContext, root string) (float64, string, string) {
	if HasPythonTests(root) {
		return runPythonStdlibCoverage(ctx, root)
	}
	for _, probe := range []func(string) (float64, string, string){
		runNodeLiveV8Coverage,
		runRubyStdlibCoverage,
		runDotnetLiveCoverage,
	} {
		if pct, src, fail := probe(root); src != "" || fail != "" {
			return pct, src, fail
		}
	}
	return 0, "", ""
}

func findTestResultsCobertura(testResultsDir string) []string {
	if !vscope.DirExists(testResultsDir) {
		return nil
	}
	var out []string
	walkWorkspaceMatch(testResultsDir, func(path string, d fs.DirEntry) bool {
		if strings.HasSuffix(strings.ToLower(d.Name()), "cobertura.xml") {
			out = append(out, path)
		}
		return false
	})
	return out
}

func parseTaggedCoverageLine(output, prefix string) (float64, bool) {
	for _, line := range NonEmptyLines(output) {
		if strings.HasPrefix(line, prefix) {
			if val, err := strconv.ParseFloat(strings.TrimPrefix(line, prefix), 64); err == nil {
				return val, true
			}
		}
	}
	return 0, false
}

func runNodeLiveV8Coverage(root string) (float64, string, string) {
	testFiles := CollectJSTestFiles(root)
	bin, args, ok := ResolveJSTestCommand(root, testFiles)
	if len(testFiles) == 0 || !ok {
		return 0, "", ""
	}
	type covResult struct {
		pct  float64
		src  string
		fail string
	}
	res, ran := withTempDir("nomos-v8cov-*", func(covDir string) covResult {
		cmdCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if out, fail := runBoundedToolchainCmd(cmdCtx, root, bin, args, []string{"CI=true", "NODE_V8_COVERAGE=" + covDir}, "JS/TS coverage", ""); fail != nil {
			return covResult{fail: "JS/TS coverage test execution failed: " + TruncateToolchainOutput(out)}
		}
		if pct, parsed := parseNodeV8CoverageDir(root, covDir); parsed {
			return covResult{pct: pct, src: "JavaScript/TS(V8)"}
		}
		return covResult{}
	})
	if !ran {
		return 0, "", ""
	}
	return res.pct, res.src, res.fail
}

func parseNodeV8CoverageDir(root, covDir string) (float64, bool) {
	entries, err := os.ReadDir(covDir)
	if err != nil {
		return 0, false
	}
	absRoot, rErr := filepath.Abs(root)
	if rErr != nil {
		absRoot = root
	}
	scriptRanges := make(map[string][]v8RangeCov)
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			if raw, readErr := os.ReadFile(filepath.Join(covDir, e.Name())); readErr == nil {
				collectV8ScriptRanges(absRoot, raw, scriptRanges)
			}
		}
	}
	var totalLines, hitLines int
	for scriptPath, ranges := range scriptRanges {
		tot, hit := computeV8FileLineCoverage(scriptPath, ranges)
		totalLines += tot
		hitLines += hit
	}
	if totalLines == 0 {
		return 0, false
	}
	return (float64(hitLines) * 100.0) / float64(totalLines), true
}

func collectV8ScriptRanges(absRoot string, raw []byte, out map[string][]v8RangeCov) {
	var doc v8CoverageFile
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	for _, s := range doc.Result {
		if !strings.HasPrefix(s.URL, "file://") {
			continue
		}
		u, err := url.Parse(s.URL)
		if err != nil {
			continue
		}
		scriptPath := filepath.FromSlash(u.Path)
		if !isWithinOrEqualDir(scriptPath, absRoot) || scriptPath == absRoot || vscope.IsExcludedPolyglotDir(filepath.ToSlash(scriptPath)) || !IsPolyglotImplFileForTDD(filepath.Base(scriptPath)) {
			continue
		}
		for _, fn := range s.Functions {
			out[scriptPath] = append(out[scriptPath], fn.Ranges...)
		}
	}
}

func computeV8FileLineCoverage(scriptPath string, ranges []v8RangeCov) (int, int) {
	src, err := os.ReadFile(scriptPath)
	if err != nil || len(src) == 0 {
		return 0, 0
	}
	byteCovered := evaluateV8ByteHits(len(src), ranges)
	offset, tot, hit := 0, 0, 0
	for _, line := range strings.Split(string(src), "\n") {
		lineLen := len(line)
		if isCountableJSLine(strings.TrimSpace(line)) && offset < len(byteCovered) {
			tot++
			for i := offset; i < astdebt.MinInt(len(byteCovered), offset+lineLen); i++ {
				if byteCovered[i] {
					hit++
					break
				}
			}
		}
		offset += lineLen + 1
	}
	return tot, hit
}

func evaluateV8ByteHits(srcLen int, ranges []v8RangeCov) []bool {
	hits, widths := make([]bool, srcLen), make([]int, srcLen)
	for i := range widths {
		widths[i] = srcLen + 1
	}
	for _, r := range ranges {
		start, end := MaxInt(0, r.StartOffset), astdebt.MinInt(srcLen, r.EndOffset)
		if span := end - start; span > 0 {
			for idx := start; idx < end; idx++ {
				if span < widths[idx] || (span == widths[idx] && r.Count > 0) {
					widths[idx], hits[idx] = span, r.Count > 0
				}
			}
		}
	}
	return hits
}

func isCountableJSLine(t string) bool {
	if t == "" || t == "{" || t == "}" || t == "};" || t == ");" {
		return false
	}
	return !strings.HasPrefix(t, "//") && !strings.HasPrefix(t, "/*") && !strings.HasPrefix(t, "*")
}

func runRubyStdlibCoverage(root string) (float64, string, string) {
	rubyBin, testFiles := firstAvailableBinary("ruby"), collectRubyUnitTestFiles(root)
	if rubyBin == "" || FileExistsInDir(root, "Gemfile.lock") || len(testFiles) == 0 {
		return 0, "", ""
	}
	cmdCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	out, fail := runBoundedToolchainCmd(cmdCtx, root, rubyBin, append([]string{"-e", rubyStdlibCoverageScript, root}, testFiles...), nil, "Ruby coverage", "")
	if fail == nil {
		if val, ok := parseTaggedCoverageLine(out, "NOMOS_RB_COV:"); ok {
			return val, "Ruby(Coverage)", ""
		}
	}
	return 0, "", ""
}

func collectRubyUnitTestFiles(root string) []string {
	var out []string
	for _, relDir := range []string{astdebt.DirTest, "."} {
		dir := filepath.Join(root, relDir)
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(e.Name(), "_test.rb") {
					out = append(out, filepath.Join(dir, e.Name()))
				}
			}
		}
	}
	return out
}

func runDotnetLiveCoverage(root string) (float64, string, string) {
	projects, hasSDK := FindCSharpProjects(root)
	dotnetBin := firstAvailableBinary("dotnet")
	if len(projects) == 0 || !hasSDK || dotnetBin == "" {
		return 0, "", ""
	}
	pct, ok := withTempDir("nomos-dotnetcov-*", func(resDir string) float64 {
		cmdCtx, cancel := context.WithTimeout(context.Background(), polyglotToolchainTimeout)
		defer cancel()
		if _, fail := runBoundedToolchainCmd(cmdCtx, root, dotnetBin, []string{astdebt.DirTest, "--nologo", "-v", "q", "--collect:XPlat Code Coverage", "--results-directory", resDir}, nil, "C# coverage", ""); fail != nil {
			return -1
		}
		for _, xmlPath := range findTestResultsCobertura(resDir) {
			if data, rErr := os.ReadFile(xmlPath); rErr == nil {
				if val, parsed := ParseCoberturaCoverage(data); parsed {
					return val
				}
			}
		}
		return -1
	})
	if ok && pct >= 0 {
		return pct, "C#(XPlat)", ""
	}
	return 0, "", ""
}

// ResolveJSTestCommand selects the package-configured or native Node test runner command for testFiles (@intent nomos_intent_traceability_spec.md).
func ResolveJSTestCommand(root string, testFiles []string) (string, []string, bool) {
	binDir := filepath.Join(root, "node_modules", ".bin")
	for _, r := range []struct {
		name string
		args []string
	}{{"vitest", []string{"run"}}, {"jest", []string{"--ci"}}, {"mocha", nil}} {
		if p := filepath.Join(binDir, r.name); vscope.FileExists(p) {
			return p, r.args, true
		}
	}
	for _, p := range impact.LimitSlice(testFiles, 10) {
		if data, err := os.ReadFile(p); err == nil && strings.Contains(string(data), "node:test") {
			if nodeBin := firstAvailableBinary("node"); nodeBin != "" {
				return nodeBin, append([]string{"--test"}, testFiles...), true
			}
		}
	}
	if npmBin := firstAvailableBinary("npm"); canRunNpmTestScript(root) && npmBin != "" {
		return npmBin, []string{astdebt.DirTest, "--silent"}, true
	}
	return "", nil, false
}

func canRunNpmTestScript(root string) bool {
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return false
	}
	script := strings.TrimSpace(pkg.Scripts[astdebt.DirTest])
	return script != "" && !strings.Contains(script, "no test specified") &&
		(strings.HasPrefix(script, "node ") || vscope.DirExists(filepath.Join(root, "node_modules")))
}

// CollectJSTestFiles walks root and returns sorted JavaScript and TypeScript test file paths (@intent nomos_intent_traceability_spec.md).
func CollectJSTestFiles(root string) []string {
	var tests []string
	walkWorkspaceMatch(root, func(path string, d fs.DirEntry) bool {
		if !strings.HasSuffix(d.Name(), ".d.ts") && vscope.IsJSTestOrDeclFile(d.Name()) {
			tests = append(tests, path)
		}
		return len(tests) >= 40
	})
	return tests
}
