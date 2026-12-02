// @intent nomos_intent_traceability_spec.md
package sensorsummary

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

var (
	goNolintRe        = regexp.MustCompile(`//\s*nolint(?:\b|:)`)
	jsSuppressRe      = regexp.MustCompile(`(?://|/\*)\s*(?:eslint-disable(?:-next-line|-line)?|@ts-ignore|@ts-expect-error)\b`)
	tsAnyAnnotationRe = regexp.MustCompile(`:\s*any\b`)
	tsAsAnyRe         = regexp.MustCompile(`\bas\s+any\b`)
	pySuppressRe      = regexp.MustCompile(`#\s*(?:noqa\b|type:\s*ignore\b|pylint:\s*disable)`)
	rustAllowAttrRe   = regexp.MustCompile(`^\s*#!?\[allow\(`)
)

// ScanSuppressionEscapes scans non-test source bytes for linter suppression pragmas and TS type-escape hatches.
// Intended to run under diff-ratchet baseline subtraction so legacy occurrences remain grandfathered.
// @intent nomos_intent_traceability_spec.md #AntiShimDTO
func ScanSuppressionEscapes(relPath string, src []byte) []string {
	if len(src) == 0 || isExemptSuppressionFile(relPath) {
		return nil
	}
	ext := polyast.ResolveTargetExt(relPath)
	if !isSuppressionTargetExt(ext) {
		return nil
	}
	if _, virtualExt, isTmpl := polyast.ResolveEmbeddedTemplateLanguage(relPath); isTmpl {
		src = polyast.StripGoTemplatePlaceholders(src, virtualExt)
	}
	var violations []string
	for idx, line := range strings.Split(string(src), "\n") {
		if label := detectLineSuppressionEscape(ext, line); label != "" {
			violations = append(violations, fmt.Sprintf("%s:%d: suppression_escape (%s)", filepath.ToSlash(relPath), idx+1, label))
		}
	}
	return violations
}

func isExemptSuppressionFile(relPath string) bool {
	base := filepath.Base(relPath)
	if impact.IsVerificationSuiteFile(base) {
		return true
	}
	slash := strings.ToLower(filepath.ToSlash(relPath))
	return strings.Contains(slash, "/testdata/") || strings.Contains(slash, "/__tests__/") || strings.Contains(slash, "/fixtures/")
}

func isSuppressionTargetExt(ext string) bool {
	lang := workspace.LanguageByExt(ext)
	return workspace.IsCorePolyglotLanguage(lang) || lang == "svelte"
}

func detectLineSuppressionEscape(ext, line string) string {
	if ext == ".go" {
		return detectGoSuppression(line)
	}
	if workspace.IsTypeScriptOnlyExt(ext) || ext == ".svelte" {
		return detectTSOrJSSuppression(line, true)
	}
	if workspace.IsJSFamilyExt(ext) {
		return detectTSOrJSSuppression(line, false)
	}
	switch ext {
	case ".py":
		return detectPythonSuppression(line)
	case ".rs":
		if rustAllowAttrRe.MatchString(line) {
			return "rust #[allow(...)]"
		}
	}
	return ""
}

func detectGoSuppression(line string) string {
	_, comment := splitSlashCodeAndComment(line)
	if comment != "" && goNolintRe.MatchString(comment) {
		return "go //nolint"
	}
	return ""
}

func detectTSOrJSSuppression(line string, checkAny bool) string {
	codeOnly, comment := splitSlashCodeAndComment(line)
	if comment != "" && jsSuppressRe.MatchString(comment) {
		return "js/ts lint or type suppression pragma"
	}
	if checkAny && (tsAsAnyRe.MatchString(codeOnly) || tsAnyAnnotationRe.MatchString(codeOnly)) {
		return "typescript any type-escape"
	}
	return ""
}

func detectPythonSuppression(line string) string {
	comment := extractHashCommentOutsideStrings(line)
	if comment != "" && pySuppressRe.MatchString(comment) {
		return "python lint or type suppression pragma"
	}
	return ""
}

func splitSlashCodeAndComment(line string) (string, string) {
	var b strings.Builder
	var quote byte
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote != 0 {
			if ch == '\\' && quote != '`' {
				i++
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			quote = ch
			b.WriteByte(' ')
			continue
		}
		if ch == '/' && i+1 < len(line) && (line[i+1] == '/' || line[i+1] == '*') {
			return b.String(), line[i:]
		}
		b.WriteByte(ch)
	}
	return b.String(), ""
}

func extractHashCommentOutsideStrings(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote != 0 {
			if ch == '\\' {
				i++
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '#' {
			return line[i:]
		}
	}
	return ""
}

var ignoredErrorSelectors = map[string]bool{
	"Close": true, "Write": true, "Flush": true, "Scan": true, "Sscanf": true, "Encode": true, "Decode": true,
	"Print": true, "Printf": true, "Println": true, "Sprint": true, "Sprintf": true, "Fprint": true, "Fprintf": true, "Fprintln": true,
	"Rollback": true, "Add": true, "Done": true, "Wait": true, "Seek": true, "Read": true, "WriteString": true,
}

var ignoredErrorPackages = map[string]bool{
	"fmt": true, "json": true, "yaml": true, "os": true, "io": true, "bufio": true, "strings": true, "bytes": true,
	"math": true, "rand": true, "log": true, "filepath": true, "strconv": true, "time": true, "regexp": true, "template": true, "http": true,
}

var ignoredErrorBuiltins = map[string]bool{
	"print": true, "println": true, "close": true, "recover": true, "append": true, "copy": true,
}

func isIgnoredErrorCallExpr(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		if ignoredErrorSelectors[fun.Sel.Name] {
			return true
		}
		if xIdent, ok := fun.X.(*ast.Ident); ok && ignoredErrorPackages[xIdent.Name] {
			return true
		}
	case *ast.Ident:
		return ignoredErrorBuiltins[fun.Name]
	}
	return false
}

// CheckGoUncheckedErrorsInFile records blank-identifier error discards across a parsed Go AST file.
// @intent polyglot_ast_gate_spec.md #XrayReport
func CheckGoUncheckedErrorsInFile(file *ast.File, fset *token.FileSet, relPath string, violations *[]string) {
	ast.Inspect(file, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) == 0 {
			return true
		}
		ident, isIdent := assign.Lhs[len(assign.Lhs)-1].(*ast.Ident)
		if !isIdent || ident.Name != "_" {
			return true
		}
		for _, expr := range assign.Rhs {
			if call, isCall := expr.(*ast.CallExpr); isCall && !isIgnoredErrorCallExpr(call) {
				*violations = append(*violations, fmt.Sprintf("%s:%d: discarded call result via blank identifier", relPath, fset.Position(assign.Pos()).Line))
				break
			}
		}
		return true
	})
}

// ScanFileForLiterals scans a single source file on disk for forbidden string literal patterns (@intent: #QualityGatesConfig).
func ScanFileForLiterals(root, path string, patterns []string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	rel, rErr := filepath.Rel(root, path)
	if rErr != nil {
		rel = path
	}
	return ScanBytesForLiterals(rel, data, patterns)
}

// ScanBytesForLiterals scans in-memory Go AST string literals or polyglot non-comment lines (@intent: #QualityGatesConfig).
func ScanBytesForLiterals(rel string, data []byte, patterns []string) []string {
	if len(data) == 0 || len(patterns) == 0 {
		return nil
	}
	if !strings.HasSuffix(rel, ".go") {
		return scanPolyglotLinesForLiterals(rel, string(data), patterns)
	}
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return nil
	}
	var found []string
	ast.Inspect(node, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		val := strings.Trim(lit.Value, "`\"")
		for _, p := range patterns {
			if strings.Contains(val, p) {
				found = append(found, fmt.Sprintf("%s:%d contains forbidden literal %q", rel, fset.Position(lit.Pos()).Line, p))
			}
		}
		return true
	})
	return found
}

func scanPolyglotLinesForLiterals(rel, text string, patterns []string) []string {
	var found []string
	for idx, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		for _, p := range patterns {
			if strings.Contains(line, p) {
				found = append(found, fmt.Sprintf("%s:%d contains forbidden literal %q", rel, idx+1, p))
			}
		}
	}
	return found
}
