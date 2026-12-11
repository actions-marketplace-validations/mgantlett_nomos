// @intent software_physics_engine_spec.md #ContractSlice
package inspectcmd

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	contractPlaneIntent  = "intent"
	contractTypeLabel    = "contract"
	contractStatusGround = "GROUNDED"
	contractStatusDecl   = "DECLARED"
	maxContractBlockLen  = 1600
	maxObligationsSlice  = 12
)

var (
	tcQueryTokenRe  = regexp.MustCompile(`^TC-[A-Z0-9]+-[0-9]+$`)
	errQueryTokenRe = regexp.MustCompile(`^ERR_[A-Z0-9_]+$`)
	tcRowExtractRe  = regexp.MustCompile(`\b(TC-[A-Z0-9]+-[0-9]+)\b`)
	codeFenceSpanRe = regexp.MustCompile("(?s)```([a-zA-Z0-9_-]*)\\s*\\n(.*?)```")
)

// ContractSlice models a resolved specification contract, TC-* obligations, and reverse AST bindings (#ContractSlice).
type ContractSlice struct {
	Target         string   `json:"target"`
	SpecFile       string   `json:"spec_file"`
	SpecSHA256     string   `json:"spec_sha256"`
	SectionHeading string   `json:"section_heading,omitempty"`
	ContractBlock  string   `json:"contract_block,omitempty"`
	Obligations    []string `json:"obligations,omitempty"`
	SourceFiles    []string `json:"source_files,omitempty"`
	VerifyingTests []string `json:"verifying_tests,omitempty"`
}

type specDocument struct {
	RelPath string
	Base    string
	Content string
	SHA256  string
}

// ResolveContractSlice locates and slices a specification contract, TC-* row set, and reverse AST bindings for query.
// @intent software_physics_engine_spec.md #ContractSlice
func ResolveContractSlice(repoRoot, query string) *ContractSlice {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" || strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	docs := loadRepoSpecDocuments(repoRoot)
	if len(docs) == 0 {
		return nil
	}
	upper := strings.ToUpper(trimmed)
	if tcQueryTokenRe.MatchString(upper) {
		return resolveTokenContractSlice(repoRoot, docs, upper, "", []string{upper})
	}
	if errQueryTokenRe.MatchString(upper) {
		return resolveTokenContractSlice(repoRoot, docs, upper, upper, nil)
	}
	if strings.HasSuffix(strings.ToLower(trimmed), ".md") {
		return resolveSpecFileSlice(repoRoot, docs, trimmed)
	}
	return resolveSymbolAnchorSlice(repoRoot, docs, trimmed)
}

type contractMatchSpec struct {
	target, heading, block, rowTok, bindSym string
	explicitTCs                             []string
}

func buildContractSlice(repoRoot string, doc specDocument, m contractMatchSpec) *ContractSlice {
	rows := extractMatchingTableRows(doc.Content, m.rowTok)
	tcs := m.explicitTCs
	if len(tcs) == 0 {
		tcs = extractTCIDsFromRows(rows)
	}
	sources, tests := scanReverseWorkspaceBindings(repoRoot, doc.Base, m.bindSym, tcs)
	return &ContractSlice{
		Target:         m.target,
		SpecFile:       doc.RelPath,
		SpecSHA256:     doc.SHA256,
		SectionHeading: m.heading,
		ContractBlock:  clampBlock(m.block),
		Obligations:    rows,
		SourceFiles:    sources,
		VerifyingTests: tests,
	}
}

func resolveTokenContractSlice(repoRoot string, docs []specDocument, token, bindSym string, explicitTCs []string) *ContractSlice {
	for _, doc := range docs {
		if strings.Contains(doc.Content, token) {
			return buildContractSlice(repoRoot, doc, contractMatchSpec{
				target: token, heading: findNearestHeading(doc.Content, token),
				block: extractLineContextBlock(doc.Content, token), rowTok: token,
				bindSym: bindSym, explicitTCs: explicitTCs,
			})
		}
	}
	return nil
}

func resolveSpecFileSlice(repoRoot string, docs []specDocument, rawPath string) *ContractSlice {
	norm := strings.ToLower(filepath.ToSlash(strings.TrimSpace(rawPath)))
	for _, doc := range docs {
		if strings.ToLower(doc.Base) == norm || strings.HasSuffix(strings.ToLower(doc.RelPath), norm) {
			return buildContractSlice(repoRoot, doc, contractMatchSpec{
				target: doc.Base, heading: extractTopDocumentHeading(doc.Content),
				block: extractFirstCodeFence(doc.Content), rowTok: "TC-",
			})
		}
	}
	return nil
}

func resolveSymbolAnchorSlice(repoRoot string, docs []specDocument, rawSymbol string) *ContractSlice {
	sym := strings.TrimPrefix(strings.TrimSpace(rawSymbol), "#")
	if sym == "" {
		return nil
	}
	anchorTok := "#" + sym
	for _, doc := range docs {
		if block, needle := findSymbolContractInDoc(doc.Content, sym, anchorTok); needle != "" {
			return buildContractSlice(repoRoot, doc, contractMatchSpec{
				target: anchorTok, heading: findNearestHeading(doc.Content, needle),
				block: block, rowTok: sym, bindSym: sym,
			})
		}
	}
	return nil
}

func loadRepoSpecDocuments(repoRoot string) []specDocument {
	roots := []string{"intent/intent.md", "intent/architecture/specs"}
	if cfg, err := config.LoadConfig(filepath.Join(repoRoot, "nomos.yaml")); err == nil && cfg != nil {
		if cRoots := cfg.Governance.QualityGates.GetContractsBoundary().Contracts.SpecRoots; len(cRoots) > 0 {
			roots = cRoots
		}
	}
	var paths []string
	seen := make(map[string]bool)
	for _, r := range roots {
		collectMarkdownPaths(filepath.Join(repoRoot, filepath.FromSlash(r)), seen, &paths)
	}
	sort.Strings(paths)
	out := make([]specDocument, 0, len(paths))
	for _, abs := range paths {
		if data, err := os.ReadFile(abs); err == nil {
			sum := sha256.Sum256(data)
			relSlash := toRepoRelSlash(repoRoot, abs)
			out = append(out, specDocument{
				RelPath: relSlash, Base: filepath.Base(relSlash),
				Content: string(data), SHA256: hex.EncodeToString(sum[:]),
			})
		}
	}
	return out
}

func collectMarkdownPaths(target string, seen map[string]bool, out *[]string) {
	info, err := os.Stat(target)
	if err != nil || info == nil {
		return
	}
	if !info.IsDir() {
		addMarkdownPathIfUnseen(target, seen, out)
		return
	}
	if walkErr := filepath.WalkDir(target, func(path string, d os.DirEntry, wErr error) error {
		if wErr == nil && d != nil && !d.IsDir() {
			addMarkdownPathIfUnseen(path, seen, out)
		}
		return nil
	}); walkErr != nil {
		return
	}
}

func addMarkdownPathIfUnseen(path string, seen map[string]bool, out *[]string) {
	if strings.HasSuffix(strings.ToLower(path), ".md") && !seen[path] {
		seen[path] = true
		*out = append(*out, path)
	}
}

func findSymbolContractInDoc(markdown, sym, anchorTok string) (string, string) {
	for _, m := range codeFenceSpanRe.FindAllStringSubmatch(markdown, -1) {
		if len(m) >= 3 {
			if snippet := extractSymbolSnippetFromFence(m[2], sym, anchorTok); snippet != "" {
				return snippet, sym
			}
		}
	}
	if strings.Contains(markdown, anchorTok) {
		return extractLineContextBlock(markdown, anchorTok), anchorTok
	}
	return "", ""
}

func extractSymbolSnippetFromFence(fenceBody, sym, anchorTok string) string {
	for _, p := range []string{"type " + sym + " ", "interface " + sym + " ", "class " + sym + " ", "func " + sym + "(", anchorTok} {
		if strings.Contains(fenceBody, p) {
			for _, ch := range strings.Split(strings.TrimSpace(fenceBody), "\n\n") {
				if strings.Contains(ch, sym) {
					return strings.TrimSpace(ch)
				}
			}
			return strings.TrimSpace(fenceBody)
		}
	}
	return ""
}

func findNearestHeading(markdown, needle string) string {
	idx := strings.Index(markdown, needle)
	if idx < 0 {
		return extractTopDocumentHeading(markdown)
	}
	lines := strings.Split(markdown[:idx], "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if trimmed := strings.TrimSpace(lines[i]); strings.HasPrefix(trimmed, "#") {
			return strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		}
	}
	return ""
}

func extractTopDocumentHeading(markdown string) string {
	for _, line := range strings.Split(markdown, "\n") {
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		}
	}
	return ""
}

func extractFirstCodeFence(markdown string) string {
	if m := codeFenceSpanRe.FindStringSubmatch(markdown); len(m) >= 3 {
		return strings.TrimSpace(m[2])
	}
	return ""
}

func extractMatchingTableRows(markdown, token string) []string {
	var rows []string
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "|") && !strings.Contains(trimmed, ":---") &&
			strings.Contains(trimmed, token) && tcRowExtractRe.MatchString(trimmed) {
			rows = append(rows, trimmed)
			if len(rows) >= maxObligationsSlice {
				break
			}
		}
	}
	return rows
}

func extractTCIDsFromRows(rows []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, r := range rows {
		for _, m := range tcRowExtractRe.FindAllStringSubmatch(r, -1) {
			if len(m) >= 2 && !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, m[1])
			}
		}
	}
	sort.Strings(out)
	return out
}

func extractLineContextBlock(markdown, needle string) string {
	lines := strings.Split(markdown, "\n")
	for i, line := range lines {
		if strings.Contains(line, needle) {
			start := max(0, i-1)
			end := min(len(lines), i+4)
			return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
		}
	}
	return ""
}

func clampBlock(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) <= maxContractBlockLen {
		return trimmed
	}
	return strings.TrimSpace(trimmed[:maxContractBlockLen]) + "\n..."
}

func scanReverseWorkspaceBindings(repoRoot, specBase, symbol string, tcIDs []string) ([]string, []string) {
	tcNeedles := make([]string, 0, len(tcIDs)*2)
	for _, tc := range tcIDs {
		tcNeedles = append(tcNeedles, tc, strings.ReplaceAll(tc, "-", "_"))
	}
	var sources, tests []string
	if walkErr := filepath.WalkDir(repoRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			return skipReverseScanDir(path, repoRoot, d.Name())
		}
		relSlash := toRepoRelSlash(repoRoot, path)
		if !workspace.IsTypeDeclarationFile(relSlash) && workspace.IsCorePolyglotLanguage(workspace.LanguageByExt(relSlash)) {
			classifyReverseBindingFile(path, relSlash, specBase, symbol, tcNeedles, &sources, &tests)
		}
		return nil
	}); walkErr != nil {
		// Return partial bindings if walk encounters unreadable entry.
	}
	sort.Strings(sources)
	sort.Strings(tests)
	return sources, tests
}

func skipReverseScanDir(path, repoRoot, name string) error {
	if path != repoRoot && (strings.HasPrefix(name, ".") || name == "worktrees" || name == "vendor" || name == "node_modules" || name == "intent") {
		return filepath.SkipDir
	}
	return nil
}

func classifyReverseBindingFile(absPath, relSlash, specBase, symbol string, tcNeedles []string, sources, tests *[]string) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return
	}
	text := string(data)
	base := filepath.Base(relSlash)
	isTest := strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, ".test.ts") ||
		strings.HasSuffix(base, ".spec.ts") || strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py")
	if isTest {
		if matchesTestFileNeedles(text, symbol, tcNeedles) {
			*tests = append(*tests, relSlash)
		}
		return
	}
	if matchesSourceFileNeedles(text, specBase, symbol) {
		*sources = append(*sources, relSlash)
	}
}

func matchesTestFileNeedles(text, symbol string, tcNeedles []string) bool {
	for _, needle := range tcNeedles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return len(tcNeedles) == 0 && symbol != "" && strings.Contains(text, symbol)
}

func matchesSourceFileNeedles(text, specBase, symbol string) bool {
	if symbol != "" {
		return strings.Contains(text, "#"+symbol) || strings.Contains(text, "type "+symbol+" ") ||
			strings.Contains(text, symbol+" =") || (strings.HasPrefix(symbol, "ERR_") && strings.Contains(text, symbol))
	}
	return specBase != "" && strings.Contains(text, "@intent") && strings.Contains(text, specBase)
}

func toRepoRelSlash(repoRoot, absPath string) string {
	if rel, err := filepath.Rel(repoRoot, absPath); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(absPath)
}
