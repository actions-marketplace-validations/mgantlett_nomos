package mem

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var gateSlugSepReplacer = strings.NewReplacer("_", " ", "-", " ")

var astCeilingGateTokens = []string{
	"cognitive complexity",
	"cognitive debt",
	"max file loc",
	"function length",
	"file length",
	"statement coverage",
}

var statutoryConventionGateTokens = []string{
	"docstring density",
	"unchecked error",
	"anti shim",
	"tdd test pair",
	"dead code",
	"go toolchain",
	"polyglot toolchain",
	"intent steel man",
	"intent substrate parity",
	"intent traceability",
	"intent config immutability",
	"bilateral parity",
	"plane separation",
	"planeseparationgate",
	"hermetic",
	"zero filesystem alias",
	"magic string",
	"git subprocess",
	"broken wire",
	"threshold integrity",
	"contract schema",
	"open core boundary",
	"modern secret",
	"secret hygiene",
	"canonical singularity",
}

func normalizeGateMatchText(raw string) string {
	return gateSlugSepReplacer.Replace(strings.ToLower(strings.TrimSpace(raw)))
}

func containsAnyToken(lower string, tokens []string) bool {
	for _, tok := range tokens {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

// isAstCeilingGateName returns true when gateName enforces compiled AST size, complexity, or coverage ceilings.
func isAstCeilingGateName(gateName string) bool {
	return containsAnyToken(normalizeGateMatchText(gateName), astCeilingGateTokens)
}

// isAstCeilingGateSlug reports whether a gate slug enforces file-size or function-complexity ceilings rather than repo conventions.
func isAstCeilingGateSlug(slug string) bool {
	norm := normalizeGateMatchText(slug)
	return norm != "" && !strings.Contains(norm, "statement coverage") && containsAnyToken(norm, astCeilingGateTokens)
}

// isStatutoryConventionGateName returns true when gateName enforces compiled statutory conventions or toolchain invariants.
func isStatutoryConventionGateName(gateName string) bool {
	return containsAnyToken(normalizeGateMatchText(gateName), statutoryConventionGateTokens)
}

// isBuiltInStructuralGateName returns true when gateName is compiled into the Nomos 42-gate binary rather than nomos.yaml literals.
func isBuiltInStructuralGateName(gateName string) bool {
	return isAstCeilingGateName(gateName) || isStatutoryConventionGateName(gateName)
}

// isBuiltInStructuralGateTopic returns true when a pitfall:<gate>:<scope> topic belongs to a compiled Tier-C gate.
func isBuiltInStructuralGateTopic(topic string) bool {
	slug := extractGateSlugFromPitfallTopic(topic)
	if slug == "" {
		slug = strings.ToLower(strings.TrimSpace(topic))
	}
	return isBuiltInStructuralGateName(slug)
}

// isPolyglotEphemeralTestContent detects single-test assertion failures across Go, TAP, pytest, Python unittest, and Vitest.
func isPolyglotEphemeralTestContent(content string) bool {
	lower := strings.ToLower(content)
	if !strings.Contains(lower, "trap:") {
		return false
	}
	if hasDirectTestRunnerFailureToken(lower) {
		return true
	}
	if strings.Contains(lower, "python coverage test execution failed:") && strings.Contains(lower, "-> fail") {
		return true
	}
	return isToolchainTestFileAssertion(lower)
}

func hasDirectTestRunnerFailureToken(lower string) bool {
	directTokens := []string{
		"trap: --- fail:",
		"trap: go compilation/test failed: --- fail:",
		"not ok ",
		"trap: python unittest suite failed:",
		"trap: failed tests/",
		"trap: failed test_",
	}
	return containsAnyToken(lower, directTokens)
}

func isToolchainTestFileAssertion(lower string) bool {
	isToolchain := strings.HasPrefix(lower, "[go toolchain gate") || strings.HasPrefix(lower, "[polyglot toolchain")
	if !isToolchain {
		return false
	}
	return containsAnyToken(lower, []string{
		"trap: location: '",
		"assertionerror:",
		".test.ts",
		".spec.ts",
	})
}

// isLegacyBarePitfallContent detects pre-SUB-1960 bare gate headers or empty divider traps lacking file diagnostics.
func isLegacyBarePitfallContent(content string) bool {
	trap, fix := splitPitfallTrapAndFix(content)
	if trap == "" {
		return false
	}
	if strings.HasSuffix(trap, ":") || strings.HasSuffix(trap, "TAP version 13") {
		return true
	}
	if strings.Trim(trap, "-= \t") == "" {
		return true
	}
	return strings.HasSuffix(fix, ":**") || strings.HasSuffix(fix, "**:")
}

func splitPitfallTrapAndFix(content string) (string, string) {
	body := strings.TrimSpace(content)
	if idx := strings.Index(body, "]"); strings.HasPrefix(body, "[") && idx > 0 {
		body = strings.TrimSpace(body[idx+1:])
	}
	parts := strings.SplitN(body, "-> Verified Fix", 2)
	trap := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(parts[0]), "Trap:"))
	if len(parts) < 2 {
		return trap, ""
	}
	rhs := strings.TrimSpace(parts[1])
	if strings.HasPrefix(rhs, "(") {
		if end := strings.Index(rhs, ")"); end > 1 {
			rhs = strings.TrimSpace(rhs[end+1:])
		}
	}
	return trap, strings.TrimSpace(strings.TrimPrefix(rhs, ":"))
}

var (
	trapRelPathPattern  = regexp.MustCompile(`([A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+\.[A-Za-z0-9]+)`)
	trapBaseLinePattern = regexp.MustCompile(`([A-Za-z0-9_.-]+\.[A-Za-z0-9]+):\d+`)
)

// DeriveDirectoryScope computes a concise directory scope label from modified paths (@intent: #Memory).
func DeriveDirectoryScope(repoRoot string, touchedFiles []string) string {
	fallbackHidden := ""
	for _, f := range touchedFiles {
		dir := normalizeTouchedDir(repoRoot, f)
		if dir == "" {
			continue
		}
		if strings.HasPrefix(dir, ".") {
			if fallbackHidden == "" {
				fallbackHidden = dir
			}
			continue
		}
		return dir
	}
	if fallbackHidden != "" {
		return fallbackHidden
	}
	return workspaceScopeLabel
}

// DeriveTrapScope attributes a gate failure to the exact directory of the failing file in message when available (@intent: #Memory).
func DeriveTrapScope(repoRoot, message string, touchedFiles []string) string {
	if scope := extractMessageRelPathScope(repoRoot, message, touchedFiles); scope != "" {
		return scope
	}
	if scope := matchMessageBasenameScope(repoRoot, message, touchedFiles); scope != "" {
		return scope
	}
	return DeriveDirectoryScope(repoRoot, touchedFiles)
}

func extractMessageRelPathScope(repoRoot, message string, touchedFiles []string) string {
	matches := trapRelPathPattern.FindAllStringSubmatch(message, 16)
	var fallback string
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		cand := resolveCandidateRelPath(repoRoot, match[1])
		if isTouchedRepoFile(repoRoot, cand, touchedFiles) {
			return dirToScopeLabel(filepath.ToSlash(filepath.Dir(cand)))
		}
		if fallback == "" && isRecognizedRepoFile(repoRoot, cand, touchedFiles) {
			fallback = dirToScopeLabel(filepath.ToSlash(filepath.Dir(cand)))
		}
	}
	return fallback
}

func resolveCandidateRelPath(repoRoot, raw string) string {
	cand := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(raw)), "./")
	if repoRoot != "" && filepath.IsAbs(raw) {
		if rel, err := filepath.Rel(repoRoot, raw); err == nil && !strings.HasPrefix(rel, "..") {
			cand = filepath.ToSlash(rel)
		}
	}
	return cand
}

func isTouchedRepoFile(repoRoot, cand string, touchedFiles []string) bool {
	if cand == "" || strings.HasPrefix(cand, "github.com/") || strings.HasPrefix(cand, "golang.org/") {
		return false
	}
	for _, tf := range touchedFiles {
		norm := normalizePatternPath(repoRoot, tf)
		if norm == cand || strings.HasSuffix(norm, "/"+cand) {
			return true
		}
	}
	return false
}

func isRecognizedRepoFile(repoRoot, cand string, touchedFiles []string) bool {
	if strings.HasPrefix(cand, "github.com/") || strings.HasPrefix(cand, "golang.org/") {
		return false
	}
	if isTouchedRepoFile(repoRoot, cand, touchedFiles) {
		return true
	}
	if repoRoot != "" {
		if fi, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(cand))); err == nil && !fi.IsDir() {
			return true
		}
	}
	return strings.HasPrefix(cand, "substrate/") || strings.HasPrefix(cand, "intent/") || strings.HasPrefix(cand, "src/")
}

func matchMessageBasenameScope(repoRoot, message string, touchedFiles []string) string {
	for _, match := range trapBaseLinePattern.FindAllStringSubmatch(message, 8) {
		if len(match) < 2 {
			continue
		}
		base := match[1]
		for _, tf := range touchedFiles {
			norm := normalizePatternPath(repoRoot, tf)
			if filepath.Base(norm) == base {
				return dirToScopeLabel(filepath.ToSlash(filepath.Dir(norm)))
			}
		}
	}
	return ""
}

func normalizeTouchedDir(repoRoot, raw string) string {
	clean := filepath.ToSlash(strings.TrimSpace(raw))
	if clean == "" {
		return ""
	}
	if repoRoot != "" && filepath.IsAbs(raw) {
		if rel, err := filepath.Rel(repoRoot, raw); err == nil && !strings.HasPrefix(rel, "..") {
			clean = filepath.ToSlash(rel)
		}
	}
	return dirToScopeLabel(filepath.ToSlash(filepath.Dir(clean)))
}

func dirToScopeLabel(dir string) string {
	if dir == "." || dir == "/" || dir == "" {
		return "root"
	}
	return dir
}

func selectTouchedDiagnosticLine(lines []string, repoRoot string, touchedFiles []string) string {
	if len(touchedFiles) == 0 || len(lines) == 0 {
		return ""
	}
	for i, line := range lines {
		if i == 0 && len(lines) > 1 && strings.HasSuffix(line, ":") {
			continue
		}
		if lineMentionsTouchedFile(repoRoot, line, touchedFiles) {
			return combineColonHeaderWithDetail(lines[0], line)
		}
	}
	return ""
}

func lineMentionsTouchedFile(repoRoot, line string, touchedFiles []string) bool {
	for _, m := range trapRelPathPattern.FindAllStringSubmatch(line, 4) {
		if len(m) > 1 && isTouchedRepoFile(repoRoot, resolveCandidateRelPath(repoRoot, m[1]), touchedFiles) {
			return true
		}
	}
	for _, tf := range touchedFiles {
		base := filepath.Base(normalizePatternPath(repoRoot, tf))
		if base != "" && strings.Contains(line, base+":") {
			return true
		}
	}
	return false
}
