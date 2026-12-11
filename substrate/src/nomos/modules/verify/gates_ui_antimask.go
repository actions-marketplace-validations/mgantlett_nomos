package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func init() {
	RegisterGate("ui_anti_mask", func() vscope.Gate { return &UIAntiMaskSentinelGate{} })
}

var (
	uiScriptBlockRe        = regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script>`)
	uiTSDirectiveRe        = regexp.MustCompile(`(?m)(?:^|[ \t])//\s*@ts-(?:ignore|nocheck)\b`)
	uiSilentPromiseCatchRe = regexp.MustCompile(`\.catch\s*\(\s*(?:async\s*)?(?:\([^)]*\)|[A-Za-z0-9_$]+)?\s*=>\s*(?:\(\s*\{\s*\}\s*\)|\{\s*\}|\[\s*\]|null|undefined|false|true|0|""|''|` + "``" + `)\s*\)`)
	uiAsAnyEscapeRe        = regexp.MustCompile(`\bas\s+any(?:\s*[;,)\]}\[.=\n]|\s*$)`)
	uiCatchHeaderRe        = regexp.MustCompile(`\bcatch\s*(?:\([^)]*\))?\s*\{`)
	uiCatchEmptyReturnRe   = regexp.MustCompile(`^\s*return\s+(?:\[\s*\]|\{\s*\}|null|undefined|false)\s*;?\s*$`)
	uiCatchMockIdentRe     = regexp.MustCompile(`\b(?:MOCK_[A-Z0-9_]*|FAKE_[A-Z0-9_]*|mockData)\b`)

	uiComponentExts = map[string]bool{
		".svelte": true,
		".tsx":    true,
		".jsx":    true,
		".vue":    true,
	}
)

// UIAntiMaskSentinelGate verifies that UI components do not contain defensive fallback masks (Cell 1.1, Law 1).
type UIAntiMaskSentinelGate struct{}

// Name returns the canonical display name of the UI anti-mask gate.
func (g *UIAntiMaskSentinelGate) Name() string { return "UI Anti-Mask Invariant" }

// Evaluate asserts that frontend UI components avoid silent catch fallbacks and type-erasing contract masks.
func (g *UIAntiMaskSentinelGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	root := resolveBoundaryRoot(ctx)
	cfg := vscope.ResolveVerifyConfig(ctx)
	membrane := cfg.Governance.QualityGates.GetContractsBoundary().Membrane
	if membrane != nil && membrane.IsExplicitlyDisabled() {
		return &vscope.GateResult{
			GateName:       g.Name(),
			Passed:         true,
			ExecutionScope: sensorsummary.ScopeConfigDisabled,
			Message:        "UI anti-mask disabled in configuration (skip)",
		}, nil
	}

	var frontendRoots []string
	if membrane != nil {
		frontendRoots = membrane.FrontendRoots
	}
	allUIFiles := collectUIComponentFiles(ctx, root, cfg.Governance.QualityGates.Exclude, frontendRoots, false)
	if len(allUIFiles) == 0 {
		return &vscope.GateResult{
			GateName:       g.Name(),
			Passed:         true,
			ExecutionScope: sensorsummary.ScopeNotApplicable,
			Message:        "no frontend UI components (.svelte/.tsx/.jsx/.vue) detected (not applicable)",
		}, nil
	}

	targetFiles := allUIFiles
	if isInfraDiffScoped(ctx, root, cfg) {
		targetFiles = collectUIComponentFiles(ctx, root, cfg.Governance.QualityGates.Exclude, frontendRoots, true)
		if len(targetFiles) == 0 {
			return &vscope.GateResult{
				GateName:       g.Name(),
				Passed:         true,
				ExecutionScope: sensorsummary.ScopeNoFilesInScope,
				Message:        "0 frontend UI files in diff scope",
			}, nil
		}
	}

	violations := scanUIAntiMaskTargets(root, targetFiles)
	if len(violations) > 0 {
		return failUIAntiMask(spec, violations), nil
	}
	return &vscope.GateResult{
		GateName:       g.Name(),
		Passed:         true,
		ExecutionScope: sensorsummary.ScopeASTVerified,
		Message:        fmt.Sprintf("UI anti-mask verified: %d frontend component(s) scanned", len(targetFiles)),
	}, nil
}

func failUIAntiMask(spec vscope.GateIdentity, violations []string) *vscope.GateResult {
	shown := violations
	suffix := ""
	if len(violations) > 5 {
		shown = violations[:5]
		suffix = fmt.Sprintf(" (+%d more)", len(violations)-5)
	}
	return spec.Fail(
		fmt.Sprintf("UI anti-mask detected %d violation(s): %s%s", len(violations), strings.Join(shown, "; "), suffix),
		"surface API errors explicitly and restore typed contracts instead of silent .catch/mock fallbacks, as any, or @ts-ignore (Law 1)",
	)
}

func collectUIComponentFiles(ctx *vscope.VerifyContext, root string, excludes, frontendRoots []string, diffOnly bool) []string {
	var files []string
	visit := func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() {
			return nil
		}
		if !uiComponentExts[strings.ToLower(filepath.Ext(info.Name()))] {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if !isIncludedUIPath(relSlash, info.Name(), frontendRoots) {
			return nil
		}
		files = append(files, relSlash)
		return nil
	}
	var walkErr error
	if diffOnly {
		walkErr = vscope.WalkTargetFiles(ctx, root, visit)
	} else {
		walkErr = workspace.WalkWithExcludes(root, excludes, visit)
	}
	if walkErr != nil {
		return nil
	}
	sort.Strings(files)
	return files
}

func isIncludedUIPath(relSlash, baseName string, frontendRoots []string) bool {
	if workspace.IsTestFileName(baseName) || workspace.IsTypeDeclarationFile(baseName) {
		return false
	}
	for _, seg := range strings.Split(relSlash, "/") {
		lower := strings.ToLower(seg)
		if lower == "static" || lower == "testdata" || lower == "fixtures" || lower == "coverage" {
			return false
		}
	}
	if len(frontendRoots) == 0 {
		return true
	}
	for _, r := range frontendRoots {
		prefix := strings.TrimSuffix(filepath.ToSlash(strings.TrimSpace(r)), "/")
		if prefix != "" && (relSlash == prefix || strings.HasPrefix(relSlash, prefix+"/")) {
			return true
		}
	}
	return false
}

func scanUIAntiMaskTargets(root string, relFiles []string) []string {
	var violations []string
	for _, rel := range relFiles {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		violations = append(violations, scanUIAntiMaskSource(rel, string(raw))...)
	}
	return violations
}

type uiScriptSlice struct {
	body      string
	startLine int
}

func scanUIAntiMaskSource(relPath, content string) []string {
	slices := extractUIScriptSlices(relPath, content)
	var out []string
	for _, s := range slices {
		out = append(out, scanScriptDirectives(relPath, s)...)
		sanitized := maskCommentsAndStringsKeepLines(s.body)
		out = append(out, scanRegexMatchesWithLines(relPath, s.startLine, sanitized, uiSilentPromiseCatchRe, "silent .catch fallback")...)
		out = append(out, scanRegexMatchesWithLines(relPath, s.startLine, sanitized, uiAsAnyEscapeRe, "type-erasing 'as any'")...)
		out = append(out, scanCatchFallbackBlocks(relPath, s.startLine, sanitized)...)
	}
	return out
}

func extractUIScriptSlices(relPath, content string) []uiScriptSlice {
	ext := strings.ToLower(filepath.Ext(relPath))
	if ext != ".svelte" && ext != ".vue" {
		return []uiScriptSlice{{body: content, startLine: 1}}
	}
	locMatches := uiScriptBlockRe.FindAllStringSubmatchIndex(content, -1)
	slices := make([]uiScriptSlice, 0, len(locMatches))
	for _, loc := range locMatches {
		if len(loc) < 4 {
			continue
		}
		innerStart, innerEnd := loc[2], loc[3]
		startLine := 1 + strings.Count(content[:innerStart], "\n")
		slices = append(slices, uiScriptSlice{body: content[innerStart:innerEnd], startLine: startLine})
	}
	return slices
}

func scanScriptDirectives(relPath string, s uiScriptSlice) []string {
	var out []string
	for _, m := range uiTSDirectiveRe.FindAllStringIndex(s.body, -1) {
		line := s.startLine + strings.Count(s.body[:m[0]], "\n")
		out = append(out, fmt.Sprintf("%s:%d (@ts-ignore/@ts-nocheck mask)", relPath, line))
	}
	return out
}

func scanRegexMatchesWithLines(relPath string, startLine int, src string, re *regexp.Regexp, label string) []string {
	matches := re.FindAllStringIndex(src, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		line := startLine + strings.Count(src[:m[0]], "\n")
		out = append(out, fmt.Sprintf("%s:%d (%s)", relPath, line, label))
	}
	return out
}

func scanCatchFallbackBlocks(relPath string, startLine int, sanitized string) []string {
	var out []string
	for _, loc := range uiCatchHeaderRe.FindAllStringIndex(sanitized, -1) {
		openBrace := loc[1] - 1
		body, ok := extractBalancedBraceBody(sanitized, openBrace)
		if !ok {
			continue
		}
		line := startLine + strings.Count(sanitized[:loc[0]], "\n")
		if uiCatchEmptyReturnRe.MatchString(body) {
			out = append(out, fmt.Sprintf("%s:%d (catch empty-literal fallback)", relPath, line))
			continue
		}
		if uiCatchMockIdentRe.MatchString(body) {
			out = append(out, fmt.Sprintf("%s:%d (catch mock fallback)", relPath, line))
		}
	}
	return out
}

func extractBalancedBraceBody(src string, openBrace int) (string, bool) {
	if openBrace < 0 || openBrace >= len(src) || src[openBrace] != '{' {
		return "", false
	}
	depth := 1
	for i := openBrace + 1; i < len(src); i++ {
		if src[i] == '{' {
			depth++
		} else if src[i] == '}' {
			depth--
			if depth == 0 {
				return src[openBrace+1 : i], true
			}
		}
	}
	return "", false
}

func maskCommentsAndStringsKeepLines(src string) string {
	b := []byte(src)
	out := make([]byte, len(b))
	copy(out, b)
	var quote byte
	for i := 0; i < len(b); i++ {
		ch := b[i]
		if quote != 0 {
			i, quote = stepQuotedChar(b, out, i, quote)
			continue
		}
		if next, handled := maskCommentAt(b, out, i); handled {
			i = next
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote = ch
		}
	}
	return string(out)
}

func stepQuotedChar(b, out []byte, i int, quote byte) (int, byte) {
	ch := b[i]
	if ch == '\\' && i+1 < len(b) {
		if b[i+1] != '\n' {
			out[i], out[i+1] = ' ', ' '
		}
		return i + 1, quote
	}
	if ch == quote {
		return i, 0
	}
	if ch != '\n' {
		out[i] = ' '
	}
	return i, quote
}

func maskCommentAt(b, out []byte, i int) (int, bool) {
	if b[i] != '/' || i+1 >= len(b) {
		return i, false
	}
	if b[i+1] == '/' {
		j := i
		for j < len(b) && b[j] != '\n' {
			out[j] = ' '
			j++
		}
		return j - 1, true
	}
	if b[i+1] == '*' {
		out[i], out[i+1] = ' ', ' '
		j := i + 2
		for j < len(b) {
			if b[j] == '*' && j+1 < len(b) && b[j+1] == '/' {
				out[j], out[j+1] = ' ', ' '
				return j + 1, true
			}
			if b[j] != '\n' {
				out[j] = ' '
			}
			j++
		}
		return j, true
	}
	return i, false
}
