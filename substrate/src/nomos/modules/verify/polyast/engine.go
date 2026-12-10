package polyast

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
)

const (
	langJava       = "java"
	langCSharp     = "csharp"
	langTypeScript = "typescript"
	langJavaScript = "javascript"
	langRust       = "rust"
	langPython     = "python"
	langRuby       = "ruby"
	langPHP        = "php"
)

// PolyglotASTEngine executes pure-Go polyglot lexical and structural AST analysis (#PolyglotASTEngine).
type PolyglotASTEngine struct {
	thresholds EngineThresholds
}

var (
	defaultEngine     *PolyglotASTEngine
	defaultEngineOnce sync.Once
)

// GetDefaultEngine retrieves or initializes the canonical shared PolyglotASTEngine.
func GetDefaultEngine() (*PolyglotASTEngine, error) {
	defaultEngineOnce.Do(func() {
		defaultEngine = &PolyglotASTEngine{thresholds: DefaultEngineThresholds()}
	})
	return defaultEngine, nil
}

// NewPolyglotASTEngine initializes a pure-Go PolyglotASTEngine with canonical thresholds.
func NewPolyglotASTEngine(_ context.Context) (*PolyglotASTEngine, error) {
	return &PolyglotASTEngine{thresholds: DefaultEngineThresholds()}, nil
}

// Close satisfies deterministic resource lifecycle contracts as a zero-allocation no-op.
func (e *PolyglotASTEngine) Close(_ context.Context) error {
	if e == nil {
		return nil
	}
	return nil
}

// EvaluateJavaAST verifies Java source syntax, delimiter balance, and function metrics in pure Go (@intent polyglot_ast_gate_spec.md #PolyglotASTEngine).
func EvaluateJavaAST(ctx context.Context, filePath string, content []byte) (*GateEvaluationReport, error) {
	eng, err := GetDefaultEngine()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(filePath) == "" {
		filePath = "Inline.java"
	}
	return eng.ParseAndEvaluate(ctx, filePath, content)
}

// EvaluateCSharpAST verifies C# source syntax, delimiter balance, and function metrics in pure Go (@intent polyglot_ast_gate_spec.md #PolyglotASTEngine).
func EvaluateCSharpAST(ctx context.Context, filePath string, content []byte) (*GateEvaluationReport, error) {
	eng, err := GetDefaultEngine()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(filePath) == "" {
		filePath = "Inline.cs"
	}
	return eng.ParseAndEvaluate(ctx, filePath, content)
}

// ParseAndEvaluate parses polyglot source and generates a GateEvaluationReport.
func (e *PolyglotASTEngine) ParseAndEvaluate(_ context.Context, filePath string, content []byte) (*GateEvaluationReport, error) {
	lang := DetectLanguage(filePath)
	if lang == "" {
		return nil, fmt.Errorf("unsupported polyglot file type: %s", filePath)
	}
	if _, virtualExt, isTmpl := ResolveEmbeddedTemplateLanguage(filePath); isTmpl {
		content = StripGoTemplatePlaceholders(content, virtualExt)
	}
	totalLines := countSourceLines(content)
	if rep, handled, err := evaluateNonFunctionLanguage(lang, filePath, content, totalLines); handled {
		return rep, err
	}
	if lang == langJava || lang == langCSharp {
		if sErr := ValidateBraceSyntax(lang, filePath, content); sErr != nil {
			return nil, sErr
		}
	}
	funcs, err := ExtractFunctions(lang, filePath, content)
	if err != nil {
		return nil, err
	}
	rep := BuildEvaluationReport(filePath, totalLines, funcs, e.thresholds)
	if skipped := DetectSkippedTests(lang, content); len(skipped) > 0 {
		rep.SkippedTests = skipped
		rep.Passed = false
	}
	return rep, nil
}

func evaluateNonFunctionLanguage(lang, filePath string, content []byte, totalLines int) (*GateEvaluationReport, bool, error) {
	switch lang {
	case "markdown":
		levels, verified := scanMarkdown(filePath, content)
		rep := emptyFuncReport(filePath, totalLines)
		rep.HeadingLevels = levels
		rep.OutlineVerified = verified
		return rep, true, nil
	case "yaml", "shell":
		return emptyFuncReport(filePath, totalLines), true, nil
	case "html":
		if err := ValidateHTMLSyntax(filePath, content); err != nil {
			return nil, true, err
		}
		return emptyFuncReport(filePath, totalLines), true, nil
	case "css":
		if err := ValidateBraceSyntax("css", filePath, content); err != nil {
			return nil, true, err
		}
		return emptyFuncReport(filePath, totalLines), true, nil
	default:
		return nil, false, nil
	}
}

func emptyFuncReport(filePath string, totalLines int) *GateEvaluationReport {
	return &GateEvaluationReport{
		Functions: []FunctionMetric{},
		Files:     []FileMetric{{Name: filePath, LOC: totalLines, CDS: 0}},
		Density:   100,
		Passed:    true,
	}
}

var extToLangMap = map[string]string{
	".go":     "go",
	".ts":     langTypeScript,
	".tsx":    langTypeScript,
	".mts":    langTypeScript,
	".cts":    langTypeScript,
	".js":     langJavaScript,
	".jsx":    langJavaScript,
	".mjs":    langJavaScript,
	".cjs":    langJavaScript,
	".svelte": "svelte",
	".py":     langPython,
	".rb":     langRuby,
	".rake":   langRuby,
	".rs":     langRust,
	".c":      "c",
	".h":      "c",
	".cpp":    "cpp",
	".cc":     "cpp",
	".cxx":    "cpp",
	".hpp":    "cpp",
	".java":   langJava,
	".kt":     "kotlin",
	".kts":    "kotlin",
	".cs":     langCSharp,
	".php":    langPHP,
	".phtml":  langPHP,
	".html":   "html",
	".htm":    "html",
	".css":    "css",
	".md":     "markdown",
	".yaml":   "yaml",
	".yml":    "yaml",
}

// DetectLanguage resolves the canonical language identifier from the file extension or template suffix.
func DetectLanguage(filePath string) string {
	if lang, _, ok := ResolveEmbeddedTemplateLanguage(filePath); ok {
		return lang
	}
	return extToLangMap[strings.ToLower(filepath.Ext(filePath))]
}

// BuildEvaluationReport calculates docstring density, CDS, and gate verdicts from extracted functions.
func BuildEvaluationReport(filePath string, totalLines int, funcs []FunctionMetric, thresh EngineThresholds) *GateEvaluationReport {
	docCount, wrapperCount := 0, 0
	var emptyBlocks []string
	for _, fn := range funcs {
		if fn.Documented {
			docCount++
		}
		if fn.EmptyBlock {
			emptyBlocks = append(emptyBlocks, fn.Name)
		}
		if fn.TrivialWrapper {
			wrapperCount++
		}
	}

	density := 100
	if len(funcs) > 0 {
		density = (docCount * 100) / len(funcs)
	}

	cds := CalculateCDS(funcs, density)
	wrapperBurst := wrapperCount >= 3
	passed := cds <= thresh.MaxCDS && totalLines <= thresh.MaxFileLOC && len(emptyBlocks) == 0 &&
		(!thresh.BlockTrivialWrappers || (wrapperCount == 0 && !wrapperBurst)) &&
		allFunctionsWithinThresholds(filePath, funcs, thresh)

	return &GateEvaluationReport{
		Functions:   funcs,
		Files:       []FileMetric{{Name: filePath, LOC: totalLines, CDS: cds, WrapperBurst: wrapperBurst}},
		Documented:  docCount,
		Total:       len(funcs),
		Density:     density,
		EmptyBlocks: emptyBlocks,
		Passed:      passed,
	}
}

func allFunctionsWithinThresholds(filePath string, funcs []FunctionMetric, thresh EngineThresholds) bool {
	effMaxComp := effectivePolyglotMaxComplexity(filePath, thresh.MaxComplexity)
	for _, fn := range funcs {
		if fn.Complexity > effMaxComp || fn.LOC > thresh.MaxFuncLOC || (thresh.MaxNPath > 0 && fn.NPath > thresh.MaxNPath) {
			return false
		}
	}
	return true
}

func effectivePolyglotMaxComplexity(filePath string, configured int) int {
	if configured != 15 {
		return configured
	}
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".py", ".rb", ".rake":
		return 10
	default:
		return configured
	}
}

func countSourceLines(content []byte) int {
	if len(content) == 0 {
		return 0
	}
	lines := 1
	for _, b := range content {
		if b == '\n' {
			lines++
		}
	}
	return lines
}
