// Package sensorsummary implements line-level path, script, glob, and symbol verification for agent instruction files.
// @intent tree_sitter_ast_gate_spec.md
package sensorsummary

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/treesitter"
)

var (
	mdLinkTargetRe   = regexp.MustCompile(`\[[^\]\n]+\]\(([^)\s]+)\)`)
	inlineBacktickRe = regexp.MustCompile("`([^`\\n]{2,120})`")
	npmRunCmdRe      = regexp.MustCompile(`\b(?:npm|pnpm|yarn|bun)\s+run\s+([A-Za-z0-9_:.\-]+)`)
	makeTargetCmdRe  = regexp.MustCompile(`\bmake\s+([A-Za-z0-9_.\-]+)`)
	makefileRuleRe   = regexp.MustCompile(`^([A-Za-z0-9_.\-]+)\s*:`)
	mdcGlobPrefixRe  = regexp.MustCompile(`^\s*globs:\s*(.+)$`)
	codeSymbolDeclRe = regexp.MustCompile(`\b(?:func|type|const|var|class|interface|enum|def|fn|struct|trait)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	knownPathExts    = map[string]bool{
		".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".svelte": true,
		".py": true, ".rs": true, ".rb": true, ".java": true, ".kt": true, ".cs": true,
		".md": true, ".mdc": true, ".yaml": true, ".yml": true, ".json": true, ".toml": true, ".sh": true, ".scm": true,
	}
	builtInNpmCmds = map[string]bool{"test": true, "start": true, "stop": true, "restart": true}
	makeFlagTokens = map[string]bool{"all": true, "clean": true}
)

func scanSingleInstructionFile(relFile, body string, ctx *repoDriftContext) []InstructionDriftFinding {
	var out []InstructionDriftFinding
	inFence := false
	baseDir := filepath.ToSlash(filepath.Dir(relFile))
	isMDC := strings.HasSuffix(strings.ToLower(relFile), ".mdc")
	for idx, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		lineNo := idx + 1
		if isMDC {
			out = append(out, checkMDCGlobLine(relFile, lineNo, line, ctx)...)
		}
		if !inFence {
			out = append(out, checkMarkdownLinksOnLine(relFile, baseDir, lineNo, line, ctx)...)
			out = append(out, checkBacktickRefsOnLine(relFile, lineNo, line, ctx)...)
		}
		out = append(out, checkNpmScriptCommands(relFile, lineNo, line, ctx)...)
		out = append(out, checkMakeTargetCommands(relFile, lineNo, line, ctx)...)
	}
	return out
}

func resolveConfinedRepoPath(rootDir, relSlash string) (string, error) {
	absBase, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	absTarget, tErr := filepath.Abs(filepath.Join(absBase, filepath.FromSlash(relSlash)))
	if tErr != nil {
		return "", tErr
	}
	relOut, rErr := filepath.Rel(absBase, absTarget)
	if rErr != nil || strings.HasPrefix(relOut, "..") {
		return "", os.ErrPermission
	}
	return absTarget, nil
}

func checkMDCGlobLine(relFile string, lineNo int, line string, ctx *repoDriftContext) []InstructionDriftFinding {
	m := mdcGlobPrefixRe.FindStringSubmatch(line)
	if len(m) != 2 {
		return nil
	}
	var out []InstructionDriftFinding
	for _, rawPart := range strings.Split(m[1], ",") {
		glob := strings.Trim(strings.TrimSpace(rawPart), `"'[]`)
		prefix := extractStaticGlobDirPrefix(glob)
		if prefix == "" || isIgnoredTransientRef(prefix) {
			continue
		}
		safeTarget, pErr := resolveConfinedRepoPath(ctx.rootDir, prefix)
		if pErr != nil {
			continue
		}
		if _, err := os.Stat(safeTarget); err != nil {
			out = append(out, InstructionDriftFinding{File: relFile, Line: lineNo, Kind: "dead_path", Target: glob, Detail: "glob directory prefix absent from repository"})
		}
	}
	return out
}

func extractStaticGlobDirPrefix(glob string) string {
	clean := strings.TrimPrefix(filepath.ToSlash(glob), "./")
	wildIdx := strings.IndexAny(clean, "*?[")
	if wildIdx < 0 {
		if knownPathExts[strings.ToLower(filepath.Ext(clean))] {
			return clean
		}
		return ""
	}
	prefix := strings.TrimSuffix(clean[:wildIdx], "/")
	if strings.Contains(prefix, "/") || prefix != "" {
		return prefix
	}
	return ""
}

func checkMarkdownLinksOnLine(relFile, baseDir string, lineNo int, line string, ctx *repoDriftContext) []InstructionDriftFinding {
	var out []InstructionDriftFinding
	for _, m := range mdLinkTargetRe.FindAllStringSubmatch(line, -1) {
		rawTarget := strings.TrimSpace(m[1])
		if isExternalOrPlaceholderRef(rawTarget) {
			continue
		}
		pathPart, symPart := splitFileAndFragment(rawTarget)
		if pathPart == "" {
			continue
		}
		resolved := resolveDocRelativePath(baseDir, pathPart)
		if f := verifyTargetPathAndSymbol(relFile, lineNo, resolved, symPart, "linked file absent from repository", ctx); f != nil {
			out = append(out, *f)
		}
	}
	return out
}

func checkBacktickRefsOnLine(relFile string, lineNo int, line string, ctx *repoDriftContext) []InstructionDriftFinding {
	var out []InstructionDriftFinding
	for _, m := range inlineBacktickRe.FindAllStringSubmatch(line, -1) {
		tok := strings.TrimSpace(m[1])
		if isExternalOrPlaceholderRef(tok) || strings.ContainsAny(tok, " \t$*<>|{}()") {
			continue
		}
		pathPart, symPart := splitFileAndFragment(tok)
		clean := strings.TrimPrefix(pathPart, "./")
		if !isAnchoredRepoFilePath(clean, ctx.topLevelDirs) {
			continue
		}
		if f := verifyTargetPathAndSymbol(relFile, lineNo, clean, symPart, "referenced path absent from repository", ctx); f != nil {
			out = append(out, *f)
		}
	}
	return out
}

func verifyTargetPathAndSymbol(relFile string, lineNo int, cleanPath, symPart, missingMsg string, ctx *repoDriftContext) *InstructionDriftFinding {
	if isIgnoredTransientRef(cleanPath) {
		return nil
	}
	safeTarget, pErr := resolveConfinedRepoPath(ctx.rootDir, cleanPath)
	if pErr != nil {
		return nil
	}
	if _, err := os.Stat(safeTarget); err != nil {
		return &InstructionDriftFinding{File: relFile, Line: lineNo, Kind: "dead_path", Target: cleanPath, Detail: missingMsg}
	}
	return verifyCodeSymbolFragment(relFile, lineNo, cleanPath, symPart, ctx)
}

func isAnchoredRepoFilePath(clean string, topDirs map[string]bool) bool {
	slashIdx := strings.IndexByte(clean, '/')
	if slashIdx <= 0 || !topDirs[clean[:slashIdx]] {
		return false
	}
	return knownPathExts[strings.ToLower(filepath.Ext(clean))]
}

func verifyCodeSymbolFragment(relFile string, lineNo int, targetFile, sym string, ctx *repoDriftContext) *InstructionDriftFinding {
	if sym == "" || isLineNumberFragment(sym) || !isScannableCodeExt(strings.ToLower(filepath.Ext(targetFile))) {
		return nil
	}
	syms := loadFileSymbolsCached(targetFile, ctx)
	if len(syms) > 0 && !syms[sym] {
		return &InstructionDriftFinding{
			File:   relFile,
			Line:   lineNo,
			Kind:   "dead_symbol",
			Target: targetFile + "#" + sym,
			Detail: "symbol absent from target source file",
		}
	}
	return nil
}

func loadFileSymbolsCached(relFile string, ctx *repoDriftContext) map[string]bool {
	if cached, ok := ctx.symbolCache[relFile]; ok {
		return cached
	}
	syms := make(map[string]bool)
	absBase, bErr := filepath.Abs(ctx.rootDir)
	absTarget, tErr := filepath.Abs(filepath.Join(absBase, filepath.FromSlash(relFile)))
	relOut, rErr := filepath.Rel(absBase, absTarget)
	if bErr != nil || tErr != nil || rErr != nil || strings.HasPrefix(relOut, "..") {
		ctx.symbolCache[relFile] = syms
		return syms
	}
	raw, err := os.ReadFile(absTarget)
	if err != nil {
		ctx.symbolCache[relFile] = syms
		return syms
	}
	if lang := treesitter.DetectLanguage(relFile); lang != "" {
		if funcs, fErr := treesitter.ExtractFunctions(lang, relFile, raw); fErr == nil {
			for _, fn := range funcs {
				syms[fn.Name] = true
			}
		}
	}
	for _, m := range codeSymbolDeclRe.FindAllStringSubmatch(string(raw), -1) {
		syms[m[1]] = true
	}
	ctx.symbolCache[relFile] = syms
	return syms
}

func checkNpmScriptCommands(relFile string, lineNo int, line string, ctx *repoDriftContext) []InstructionDriftFinding {
	if !ctx.hasPkgJSON {
		return nil
	}
	var out []InstructionDriftFinding
	for _, m := range npmRunCmdRe.FindAllStringSubmatch(line, -1) {
		script := m[1]
		if !builtInNpmCmds[script] && !ctx.npmScripts[script] && !isPlaceholderScriptName(script) {
			out = append(out, InstructionDriftFinding{File: relFile, Line: lineNo, Kind: "dead_script", Target: "npm run " + script, Detail: "script missing from package.json"})
		}
	}
	return out
}

func checkMakeTargetCommands(relFile string, lineNo int, line string, ctx *repoDriftContext) []InstructionDriftFinding {
	if !ctx.hasMakefile {
		return nil
	}
	var out []InstructionDriftFinding
	for _, m := range makeTargetCmdRe.FindAllStringSubmatch(line, -1) {
		target := m[1]
		if !makeFlagTokens[target] && !strings.HasPrefix(target, "-") && !ctx.makeTargets[target] && !isPlaceholderScriptName(target) {
			out = append(out, InstructionDriftFinding{File: relFile, Line: lineNo, Kind: "dead_script", Target: "make " + target, Detail: "target missing from Makefile"})
		}
	}
	return out
}

func isPlaceholderScriptName(name string) bool {
	low := strings.ToLower(name)
	return low == "script" || low == "target" || strings.HasPrefix(low, "your-") || strings.HasPrefix(low, "example")
}

func isExternalOrPlaceholderRef(raw string) bool {
	low := strings.ToLower(raw)
	for _, pfx := range []string{"http://", "https://", "mailto:", "file://", "conversation://", "ui://", "#", "/api/", "/dl/", "/docs/", "/xray"} {
		if strings.HasPrefix(low, pfx) {
			return true
		}
	}
	for _, ex := range []string{"path/to/", "your-", "example", "<", ">", "..."} {
		if strings.Contains(low, ex) {
			return true
		}
	}
	return false
}

func isIgnoredTransientRef(relSlash string) bool {
	low := strings.ToLower(relSlash)
	for _, seg := range []string{".tmp/", "worktrees/", "node_modules/", "dist/", "build/", "webdist/", "target/", "testdata/"} {
		if strings.HasPrefix(low, seg) || strings.Contains(low, "/"+seg) {
			return true
		}
	}
	return false
}

func splitFileAndFragment(raw string) (string, string) {
	idx := strings.IndexByte(raw, '#')
	if idx < 0 {
		return raw, ""
	}
	return raw[:idx], raw[idx+1:]
}

func resolveDocRelativePath(baseDir, relTarget string) string {
	clean := strings.TrimPrefix(relTarget, "./")
	if baseDir == "." || baseDir == "" || !strings.HasPrefix(relTarget, ".") {
		return filepath.ToSlash(filepath.Clean(clean))
	}
	return filepath.ToSlash(filepath.Clean(filepath.Join(baseDir, relTarget)))
}

func isLineNumberFragment(sym string) bool {
	if len(sym) < 2 || (sym[0] != 'L' && sym[0] != 'l') {
		return false
	}
	return sym[1] >= '0' && sym[1] <= '9'
}
