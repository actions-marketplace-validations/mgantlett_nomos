package interproc

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	testFuncDeclRe   = regexp.MustCompile(`^\s*(?:func\s+(Test[A-Za-z0-9_]+)|(?:async\s+)?def\s+(test_[A-Za-z0-9_]+)|(?:it|test)\s*\(\s*["'\x60]([^"'\x60]+)["'\x60]|fn\s+(test_[A-Za-z0-9_]+)|(?:public\s+)?void\s+(test[A-Za-z0-9_]+))`)
	mockStubSetupRe  = regexp.MustCompile(`\b(?:mockReturnValue|mockResolvedValue|mockImplementation|MagicMock\s*\(|patch\s*\(|Mockito\.when|when\s*\([^)]+\)\.thenReturn|\.EXPECT\s*\(\)|\.On\s*\([^)]+\)\.Return|\.Returns\s*\(|allow\s*\([^)]+\)\.to\s+receive)`)
	valueAssertRe    = regexp.MustCompile(`(?:==|!=|>=|<=|assert\.Equal|assert\.DeepEqual|assert\.Contains|assert\.Match|assert\.strictEqual|assert\.deepStrictEqual|expect\([^)]+\)\.(?:toBe|toEqual|toStrictEqual|toContain|toMatch|toHaveLength)|assertEquals|Assert\.Equal|assert_eq!)`)
	errOnlyAssertRe  = regexp.MustCompile(`\b(?:assert\.NoError|require\.NoError|toHaveBeenCalled|toHaveBeenCalledTimes|toHaveBeenCalledWith|assert_called|verify\s*\(|AssertCalled|AssertExpectations)\b`)
	helperAssertRe   = regexp.MustCompile(`\b(?:verify[A-Z]|assert[A-Z]|check[A-Z]|expect[A-Z])[A-Za-z0-9_]*\s*\(`)
)

// ScanTestOracles executes Probe 58 (test_oracle_signal): detects pure mock-echo tautologies
// and multi-mock hollow assertions (err-only / call-count-only) across all 12 languages.
func ScanTestOracles(idx *CorpusIndex) []Finding {
	prodSyms := collectProductionSymbolNames(idx)
	var findings []Finding
	for _, tf := range idx.TestFiles {
		findings = append(findings, scanTestFileOracles(tf, prodSyms)...)
	}
	return sortFindings(findings)
}

func collectProductionSymbolNames(idx *CorpusIndex) map[string]bool {
	names := make(map[string]bool, len(idx.FuncsByName))
	for name := range idx.FuncsByName {
		if len(name) >= 3 {
			names[name] = true
		}
	}
	return names
}

func scanTestFileOracles(tf *IndexedFile, prodSyms map[string]bool) []Finding {
	var out []Finding
	isIndent := tf.Lang == "python" || tf.Lang == "ruby"
	for i := 0; i < len(tf.Lines); i++ {
		testName := matchTestFuncName(tf.RawLines[i])
		if testName == "" {
			continue
		}
		endIdx := findPolyFuncEnd(tf.Lines, i, isIndent)
		body := strings.Join(tf.Lines[i:endIdx+1], "\n")
		if finding, ok := evaluateTestOracleBody(tf.Path, testName, i+1, body, prodSyms); ok {
			out = append(out, finding)
		}
	}
	return out
}

func matchTestFuncName(line string) string {
	m := testFuncDeclRe.FindStringSubmatch(line)
	if len(m) == 0 {
		return ""
	}
	return firstNonEmpty(m[1:]...)
}

func evaluateTestOracleBody(file, testName string, line int, body string, prodSyms map[string]bool) (Finding, bool) {
	mockCount := len(mockStubSetupRe.FindAllString(body, -1))
	if mockCount == 0 {
		return Finding{}, false
	}
	if helperAssertRe.MatchString(body) {
		return Finding{}, false
	}
	invokesProd := bodyInvokesProductionSymbol(body, prodSyms)
	if !invokesProd {
		return Finding{
			File: file, Line: line, Kind: "mock_echo_tautology", Symbol: testName,
			Detail: fmt.Sprintf("test configures %d mock stub(s) without invoking any production symbol", mockCount),
		}, true
	}
	if mockCount >= 2 && errOnlyAssertRe.MatchString(body) && !valueAssertRe.MatchString(body) {
		return Finding{
			File: file, Line: line, Kind: "hollow_multi_mock_oracle", Symbol: testName,
			Detail: fmt.Sprintf("test configures %d mocks and asserts only call-count or nil error with zero output state checks", mockCount),
		}, true
	}
	return Finding{}, false
}

func bodyInvokesProductionSymbol(body string, prodSyms map[string]bool) bool {
	for _, cm := range polyCallExprRe.FindAllStringSubmatch(body, -1) {
		if prodSyms[cm[2]] {
			return true
		}
	}
	return false
}
