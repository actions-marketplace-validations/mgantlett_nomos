package polyast

import (
	"regexp"
	"strings"
)

var (
	rustFuncRegex       = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]+\))?\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*(?:<[^>]*>)?\s*\(`)
	cFuncRegex          = regexp.MustCompile(`(?m)^\s*(?:[a-zA-Z_][a-zA-Z0-9_*\s]+)\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*\([^)]*\)\s*\{`)
	kotlinFuncRegex     = regexp.MustCompile(`(?m)^\s*(?:(?:public|private|protected|internal|override|suspend|inline|open)\s+)*fun\s+(?:<[^>]+>\s*)?([a-zA-Z_][a-zA-Z0-9_]*)\s*\(`)
	javaMethodRegex     = regexp.MustCompile(`(?m)^\s*(?:(?:public|private|protected|static|final|synchronized|abstract|default)\s+)+(?:<[^>]+>\s*)?[a-zA-Z_][a-zA-Z0-9_<>,\[\]\s?]*\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*\([^)]*\)\s*(?:throws\s+[a-zA-Z0-9_.,\s]+)?\{`)
	csharpMethodRe      = regexp.MustCompile(`(?m)^\s*(?:(?:public|private|protected|internal|static|virtual|override|async|sealed|new)\s+)+(?:[a-zA-Z_][a-zA-Z0-9_.<>,\[\]?]*(?:\s*<[^>{}]+>)?\s+)+([a-zA-Z_][a-zA-Z0-9_]*)\s*(?:<[^>]+>)?\s*\([^)]*\)(?:\s+where\s+[^{]+)?\s*\{`)
	sharedCBranchTokens = []string{"if (", "if(", "for (", "for(", "while (", "while(", "case ", "catch (", "catch(", "&&", "||", "??", " ? "}
)

func extendBranchTokens(extra ...string) []string {
	out := make([]string, 0, len(sharedCBranchTokens)+len(extra))
	out = append(out, sharedCBranchTokens...)
	return append(out, extra...)
}

type braceScanSpec struct {
	langName    string
	funcRegex   *regexp.Regexp
	funcHint    string
	docPrefixes []string
	branchToks  []string
	shimMarkers []string
}

func scanBraceLanguage(filePath string, content []byte, spec braceScanSpec) ([]FunctionMetric, error) {
	cleaned := StripCLikeLiterals(string(content), spec.langName != "rust")
	if err := validateCleanedBraceSyntax(spec.langName, filePath, cleaned); err != nil {
		return nil, err
	}
	origLines := strings.Split(string(content), "\n")
	cleanLines := strings.Split(cleaned, "\n")
	spans := collectBraceFuncSpans(cleanLines, spec.funcRegex)
	metrics := make([]FunctionMetric, 0, len(spans))
	for _, sp := range spans {
		metrics = append(metrics, buildBraceFuncMetric(spec, filePath, origLines, cleanLines, spans, sp))
	}
	return metrics, nil
}

func buildBraceFuncMetric(spec braceScanSpec, filePath string, origLines, cleanLines []string, spans []funcSpan, sp funcSpan) FunctionMetric {
	masked := maskBodyLines(cleanLines, sp, spans)
	origBody := extractOrigBodySlice(origLines, sp.startIdx, sp.endIdx, false)
	cleanBody := cleanLines[sp.startIdx : sp.endIdx+1]
	header := strings.Join(cleanLines[sp.startIdx:sp.headerEnd+1], " ")
	empty := isBraceEmpty(origBody, spec.shimMarkers...)
	if empty && spec.langName == "c/c++" && isCppBenignEmptyDef(filePath, sp.name, header) {
		empty = false
	}
	if !empty && (spec.langName == langJava || spec.langName == langCSharp) {
		empty = isManagedConstantReturnStub(spec.langName, filePath, header, cleanBody, origBody)
	}
	loc := sp.endIdx - sp.startIdx + 1
	deep := computePolyglotDeepMetrics(spec.langName, sp.name, header, masked, loc)
	return FunctionMetric{
		File:           filePath,
		Line:           sp.startIdx + 1,
		Name:           sp.name,
		Complexity:     calculateBranchCount(masked, spec.branchToks),
		Cognitive:      deep.Cognitive,
		MaxNesting:     deep.MaxNesting,
		NPath:          deep.NPath,
		Exits:          deep.Exits,
		TrivialWrapper: deep.TrivialWrapper,
		LOC:            loc,
		Documented:     checkPrecedingDoc(origLines, sp.startIdx, spec.docPrefixes...),
		EmptyBlock:     empty,
	}
}

func collectBraceFuncSpans(cleanLines []string, funcRegex *regexp.Regexp) []funcSpan {
	funcHint := ""
	if funcRegex == rustFuncRegex {
		funcHint = "fn"
	} else if funcRegex == kotlinFuncRegex {
		funcHint = "fun"
	}
	var spans []funcSpan
	skipUntilHeader := -1
	for i := 0; i < len(cleanLines); i++ {
		if i <= skipUntilHeader || strings.IndexByte(cleanLines[i], '(') < 0 {
			continue
		}
		header, headerEnd := collapseHeaderLines(cleanLines, i)
		if strings.IndexByte(header, '(') < 0 || (funcHint != "" && !strings.Contains(header, funcHint)) {
			continue
		}
		m := funcRegex.FindStringSubmatch(header)
		if len(m) < 2 || tsControlKeywords[m[1]] {
			continue
		}
		if funcRegex == kotlinFuncRegex && isKotlinSingleLineExprFunc(header) {
			skipUntilHeader = headerEnd
			spans = append(spans, funcSpan{
				name:      m[1],
				startIdx:  i,
				headerEnd: headerEnd,
				endIdx:    headerEnd,
				bodyLine:  headerEnd,
			})
			continue
		}
		bounds := locateBraceFuncBody(cleanLines, i)
		if !bounds.found {
			continue
		}
		skipUntilHeader = max(headerEnd, bounds.bodyLine)
		spans = append(spans, funcSpan{
			name:      m[1],
			startIdx:  i,
			headerEnd: headerEnd,
			endIdx:    bounds.endIdx,
			bodyLine:  bounds.bodyLine,
			bodyCol:   bounds.bodyCol,
		})
	}
	return spans
}

func isKotlinSingleLineExprFunc(header string) bool {
	openIdx := strings.IndexByte(header, '(')
	if openIdx < 0 || strings.Contains(header, "{") {
		return false
	}
	_, closeIdx, ok := ExtractBalancedParenSpan(header, openIdx)
	return ok && closeIdx+1 < len(header) && strings.Contains(header[closeIdx+1:], "=")
}

func isCppBenignEmptyDef(filePath, name, header string) bool {
	if strings.Contains(header, ") :") || strings.Contains(header, "):") || strings.HasPrefix(name, "~") || strings.Contains(header, "~"+name) {
		return true
	}
	lower := strings.ToLower(filePath)
	return (strings.HasSuffix(lower, ".h") || strings.HasSuffix(lower, ".hpp") || strings.HasSuffix(lower, ".hxx")) && strings.Contains(header, "void ")
}

func scanRust(filePath string, content []byte) ([]FunctionMetric, error) {
	return scanBraceLanguage(filePath, content, braceScanSpec{
		langName:    "rust",
		funcRegex:   rustFuncRegex,
		funcHint:    "fn",
		docPrefixes: []string{"///", "//", "/**"},
		branchToks:  []string{"if ", "match ", "for ", "while ", "loop ", "?", "&&", "||"},
		shimMarkers: []string{"todo!()", "unimplemented!()"},
	})
}

func scanC(filePath string, content []byte) ([]FunctionMetric, error) {
	return scanBraceLanguage(filePath, content, braceScanSpec{
		langName:    "c/c++",
		funcRegex:   cFuncRegex,
		docPrefixes: []string{"/**", "/*", "//"},
		branchToks:  []string{"if (", "if(", "for (", "for(", "while (", "while(", "case ", "switch (", "&&", "||"},
	})
}

func scanJava(filePath string, content []byte) ([]FunctionMetric, error) {
	return scanBraceLanguage(filePath, content, braceScanSpec{
		langName:    langJava,
		funcRegex:   javaMethodRegex,
		docPrefixes: []string{"/**", "/*", "//"},
		branchToks:  []string{"if (", "if(", "for (", "for(", "while (", "while(", "case ", "catch (", "catch(", "&&", "||", " ? "},
		shimMarkers: []string{"throw new UnsupportedOperationException"},
	})
}

func scanKotlin(filePath string, content []byte) ([]FunctionMetric, error) {
	return scanBraceLanguage(filePath, content, braceScanSpec{
		langName:    "kotlin",
		funcRegex:   kotlinFuncRegex,
		funcHint:    "fun",
		docPrefixes: []string{"/**", "/*", "//"},
		branchToks:  []string{"if (", "if(", "when (", "when(", "for (", "for(", "while (", "while(", "catch (", "&&", "||", "?:"},
		shimMarkers: []string{"TODO(", "TODO()", "throw UnsupportedOperationException"},
	})
}

func scanCSharp(filePath string, content []byte) ([]FunctionMetric, error) {
	return scanBraceLanguage(filePath, content, braceScanSpec{
		langName:    langCSharp,
		funcRegex:   csharpMethodRe,
		docPrefixes: []string{"///", "/**", "/*", "//"},
		branchToks:  []string{"if (", "if(", "for (", "for(", "foreach (", "foreach(", "while (", "while(", "case ", "catch (", "&&", "||", "??"},
		shimMarkers: []string{"throw new NotImplementedException"},
	})
}

func extractBraceBody(cleanLines []string, startLine int) ([]string, int) {
	braceDepth, foundFirst, endLine := 0, false, startLine
	var body []string
	for j := startLine; j < len(cleanLines); j++ {
		l := cleanLines[j]
		body = append(body, l)
		for _, ch := range l {
			if ch == '{' {
				braceDepth++
				foundFirst = true
			} else if ch == '}' {
				braceDepth--
			}
		}
		if foundFirst && braceDepth <= 0 {
			endLine = j
			break
		}
	}
	return body, endLine
}

func calculateBranchCount(bodyLines []string, tokens []string) int {
	comp := 1
	joined := strings.Join(bodyLines, "\n")
	for _, tok := range tokens {
		comp += strings.Count(joined, tok)
	}
	return comp
}

func checkPrecedingDoc(lines []string, startIdx int, docPrefixes ...string) bool {
	idx := startIdx - 1
	for idx >= 0 && isPrecedingAnnotationLine(strings.TrimSpace(lines[idx])) {
		idx--
	}
	if idx < 0 {
		return false
	}
	prev := strings.TrimSpace(lines[idx])
	for _, p := range docPrefixes {
		if strings.HasPrefix(prev, p) || strings.HasSuffix(prev, "*/") {
			return true
		}
	}
	return false
}

func isPrecedingAnnotationLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "@") || (strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"))
}

func isBraceEmpty(bodyLines []string, shims ...string) bool {
	joined := strings.Join(bodyLines, " ")
	firstBrace, lastBrace := strings.Index(joined, "{"), strings.LastIndex(joined, "}")
	if firstBrace >= 0 && lastBrace > firstBrace {
		inner := strings.TrimSpace(joined[firstBrace+1 : lastBrace])
		if inner == "" || inner == "return;" || inner == "return" {
			return true
		}
		for _, s := range shims {
			if strings.HasPrefix(inner, s) {
				return true
			}
		}
	}
	return false
}

func scanMarkdown(_ string, content []byte) ([]int, bool) {
	var headingLevels []int
	for _, line := range strings.Split(string(content), "\n") {
		if lvl := markdownHeadingLevel(strings.TrimSpace(line)); lvl > 0 {
			headingLevels = append(headingLevels, lvl)
		}
	}
	return headingLevels, len(headingLevels) > 0
}

func markdownHeadingLevel(trimmed string) int {
	if !strings.HasPrefix(trimmed, "#") {
		return 0
	}
	level := 0
	for _, r := range trimmed {
		if r != '#' {
			break
		}
		level++
	}
	if level > 0 && level <= 6 && len(trimmed) > level && trimmed[level] == ' ' {
		return level
	}
	return 0
}
