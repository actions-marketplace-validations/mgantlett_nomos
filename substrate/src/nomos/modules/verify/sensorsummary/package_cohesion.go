// @intent polyglot_ast_gate_spec.md
package sensorsummary

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const minDocstringCloneLen = 35

// PackageCohesionFinding records a duplicate cross-package docstring or zero-edge command spillover file.
type PackageCohesionFinding struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

type parsedPkgFile struct {
	relSlash string
	pkgName  string
	docBody  string
	docLine  int
	decls    map[string]bool
	refs     map[string]bool
}

// ScanPackageCohesionViolations inspects non-test Go sources for cloned cross-package docstrings,
// zero-edge command spillover files, and generic dump-shard filenames (@intent polyglot_ast_gate_spec.md).
func ScanPackageCohesionViolations(nonTestSources map[string][]byte) []PackageCohesionFinding {
	byDir := parseGoPackagesForCohesion(nonTestSources)
	findings := append([]PackageCohesionFinding(nil), findDuplicatePackageDocstrings(byDir)...)
	findings = append(findings, findOrphanSpilloverFiles(byDir)...)
	findings = append(findings, findDumpShardFilenames(nonTestSources)...)
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		return findings[i].Kind < findings[j].Kind
	})
	return findings
}

// EvaluatePackageCohesionGate runs ScanPackageCohesionViolations over MemoizedCorpusSourceMap under vscope.ResolveDiffScope.
func EvaluatePackageCohesionGate(ctx *vscope.VerifyContext, repoRoot, targetDir string) ([]string, error) {
	scope, diffScoped := vscope.ResolveDiffScope(ctx, repoRoot, targetDir)
	if diffScoped && len(scope) == 0 {
		return nil, nil
	}
	sources, err := vscope.MemoizedCorpusSourceMap(ctx, targetDir)
	if err != nil {
		return nil, err
	}
	findings := ScanPackageCohesionViolations(sources)
	if len(findings) == 0 {
		return nil, nil
	}
	var violations []string
	for _, f := range findings {
		if diffScoped && !scope[filepath.ToSlash(f.File)] {
			continue
		}
		violations = append(violations, fmt.Sprintf("%s:%d: %s (%s)", f.File, f.Line, f.Kind, f.Detail))
	}
	return violations, nil
}

func parseGoPackagesForCohesion(nonTestSources map[string][]byte) map[string][]parsedPkgFile {
	files := sortedGoProductionPaths(nonTestSources)
	byDir := make(map[string][]parsedPkgFile)
	for _, rel := range files {
		if pf, ok := parseSingleGoCohesionFile(rel, nonTestSources[rel]); ok {
			dir := path.Dir(rel)
			byDir[dir] = append(byDir[dir], pf)
		}
	}
	return byDir
}

func parseSingleGoCohesionFile(relSlash string, src []byte) (parsedPkgFile, bool) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, relSlash, src, parser.ParseComments)
	if err != nil || node == nil || node.Name == nil {
		return parsedPkgFile{}, false
	}
	docBody, docLine := extractNormalizedPkgDoc(fset, node)
	decls, refs := collectIntraPkgDeclsAndRefs(node)
	return parsedPkgFile{
		relSlash: relSlash,
		pkgName:  node.Name.Name,
		docBody:  docBody,
		docLine:  docLine,
		decls:    decls,
		refs:     refs,
	}, true
}

func extractNormalizedPkgDoc(fset *token.FileSet, node *ast.File) (string, int) {
	if node.Doc == nil || len(node.Doc.List) == 0 {
		return "", 1
	}
	var parts []string
	line := fset.Position(node.Doc.Pos()).Line
	prefix := strings.ToLower("package " + node.Name.Name + " ")
	for _, c := range node.Doc.List {
		txt := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
		if txt == "" || strings.HasPrefix(txt, "@intent") || strings.HasPrefix(txt, "/*") {
			continue
		}
		lower := strings.ToLower(txt)
		if strings.HasPrefix(lower, prefix) {
			txt = strings.TrimSpace(txt[len(prefix):])
		} else if strings.HasPrefix(lower, "package ") {
			if sp := strings.IndexByte(txt[len("package "):], ' '); sp >= 0 {
				txt = strings.TrimSpace(txt[len("package ")+sp+1:])
			}
		}
		parts = append(parts, txt)
	}
	joined := strings.Join(parts, " ")
	if len(joined) < minDocstringCloneLen {
		return "", line
	}
	return strings.ToLower(joined), line
}

func collectIntraPkgDeclsAndRefs(node *ast.File) (map[string]bool, map[string]bool) {
	decls := make(map[string]bool)
	refs := make(map[string]bool)
	selRHS := make(map[*ast.Ident]bool)
	for _, decl := range node.Decls {
		recordTopLevelDeclNames(decl, decls, refs)
	}
	ast.Inspect(node, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel != nil {
			selRHS[sel.Sel] = true
		}
		return true
	})
	for _, decl := range node.Decls {
		ast.Inspect(decl, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || selRHS[id] || decls[id.Name] || isPredeclaredGoIdent(id.Name) {
				return true
			}
			refs[id.Name] = true
			return true
		})
	}
	return decls, refs
}

func recordTopLevelDeclNames(decl ast.Decl, decls, refs map[string]bool) {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Recv != nil && len(d.Recv.List) > 0 {
			if recvType := receiverBaseTypeName(d.Recv.List[0].Type); recvType != "" {
				refs[recvType] = true
			}
			return
		}
		if d.Name != nil && d.Name.Name != "init" {
			decls[d.Name.Name] = true
		}
	case *ast.GenDecl:
		recordGenDeclNames(d, decls)
	}
}

func recordGenDeclNames(d *ast.GenDecl, decls map[string]bool) {
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			if s.Name != nil {
				decls[s.Name.Name] = true
			}
		case *ast.ValueSpec:
			for _, name := range s.Names {
				if name != nil && name.Name != "_" {
					decls[name.Name] = true
				}
			}
		}
	}
}

func receiverBaseTypeName(expr ast.Expr) string {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func isPredeclaredGoIdent(name string) bool {
	switch name {
	case "string", "int", "int64", "int32", "uint", "uint64", "byte", "rune", "bool", "float64", "error", "any",
		"true", "false", "nil", "len", "cap", "make", "append", "copy", "delete", "close", "panic", "recover":
		return true
	default:
		return false
	}
}

func findDuplicatePackageDocstrings(byDir map[string][]parsedPkgFile) []PackageCohesionFinding {
	type dirSite struct {
		dir  string
		file string
		line int
	}
	docOwners := make(map[string][]dirSite)
	dirs := sortedMapStringKeys(byDir)
	for _, dir := range dirs {
		seenInDir := make(map[string]bool)
		for _, pf := range byDir[dir] {
			if pf.docBody == "" || seenInDir[pf.docBody] {
				continue
			}
			seenInDir[pf.docBody] = true
			docOwners[pf.docBody] = append(docOwners[pf.docBody], dirSite{dir: dir, file: pf.relSlash, line: pf.docLine})
		}
	}
	var out []PackageCohesionFinding
	for _, owners := range docOwners {
		if len(owners) < 2 {
			continue
		}
		primary := owners[0].dir
		for _, dup := range owners[1:] {
			out = append(out, PackageCohesionFinding{
				File: dup.file, Line: dup.line, Kind: "duplicate_package_docstring",
				Detail: fmt.Sprintf("package docstring cloned from %s across %d packages", primary, len(owners)),
			})
		}
	}
	return out
}

func findOrphanSpilloverFiles(byDir map[string][]parsedPkgFile) []PackageCohesionFinding {
	var out []PackageCohesionFinding
	for _, dir := range sortedMapStringKeys(byDir) {
		files := byDir[dir]
		if len(files) < 3 {
			continue
		}
		for i, pf := range files {
			if len(pf.decls) == 0 || hasIntraPackageEdge(i, files) {
				continue
			}
			if dom, mismatch := hasForeignCommandFileDomain(pf.pkgName, path.Base(pf.relSlash)); mismatch {
				out = append(out, PackageCohesionFinding{
					File: pf.relSlash, Line: 1, Kind: "orphan_package_spillover",
					Detail: fmt.Sprintf("0 intra-package AST edges in package %s while carrying foreign %q command domain", pf.pkgName, dom),
				})
			}
		}
	}
	return out
}

func hasIntraPackageEdge(idx int, files []parsedPkgFile) bool {
	target := files[idx]
	for j, sib := range files {
		if j == idx {
			continue
		}
		if mapsIntersect(target.refs, sib.decls) || mapsIntersect(target.decls, sib.refs) {
			return true
		}
	}
	return false
}

func mapsIntersect(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

func hasForeignCommandFileDomain(pkgName, fileBase string) (string, bool) {
	if !strings.HasPrefix(fileBase, "cmd_") || pkgName == "cli" || workspace.IsTestFileName(fileBase) {
		return "", false
	}
	dom := strings.SplitN(strings.TrimPrefix(strings.TrimSuffix(fileBase, ".go"), "cmd_"), "_", 2)[0]
	if dom == "" || dom == "help" || strings.Contains(strings.ToLower(pkgName), dom) {
		return "", false
	}
	return "cmd_" + dom, true
}

func sortedMapStringKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var (
	dumpShardExactBases   = map[string]bool{"common.go": true, "helpers.go": true, "utils.go": true, "misc.go": true}
	dumpShardSuffixes     = []string{"_helpers.go", "_helper.go", "_utils.go", "_util.go", "_common.go", "_misc.go", "_extra.go"}
	planScaffoldingStemRE = regexp.MustCompile(`(?i)(?:^|[_.-])(?:wave\d+[a-z]?|phase\d+[a-z]?|step\d+[a-z]?|part\d+|shard\d+|chunk\d+|unstuffed)(?:[_.-]|$)|[_.-]ext$`)
	polyglotCohesionExts  = map[string]bool{".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".svelte": true, ".py": true, ".rs": true, ".java": true, ".cs": true, ".rb": true, ".php": true, ".kt": true, ".swift": true, ".c": true, ".cpp": true}
)

func findDumpShardFilenames(nonTestSources map[string][]byte) []PackageCohesionFinding {
	var out []PackageCohesionFinding
	for _, rel := range sortedMapStringKeys(nonTestSources) {
		norm := filepath.ToSlash(rel)
		base := strings.ToLower(path.Base(norm))
		ext := strings.ToLower(path.Ext(base))
		if !polyglotCohesionExts[ext] || strings.Contains(norm, "/testdata/") || isCohesionTestFilename(base) {
			continue
		}
		if ext == ".go" && isDumpShardGoBasename(base) {
			out = append(out, PackageCohesionFinding{File: rel, Line: 1, Kind: "dump_shard_filename", Detail: fmt.Sprintf("dump_shard_filename: %s uses generic dump-drawer shard naming; rename after a cohesive domain noun or fold into an existing file", path.Base(norm))})
		} else if planScaffoldingStemRE.MatchString(strings.TrimSuffix(base, ext)) {
			out = append(out, PackageCohesionFinding{File: rel, Line: 1, Kind: "dump_shard_filename", Detail: fmt.Sprintf("dump_shard_filename: %s uses temporal plan-wave/part/overflow shard naming; rename after a permanent domain concept", path.Base(norm))})
		}
	}
	return out
}

func isCohesionTestFilename(lowerBase string) bool {
	return workspace.IsTestFileName(lowerBase) || strings.Contains(lowerBase, ".test.") || strings.Contains(lowerBase, ".spec.")
}

func isDumpShardGoBasename(lowerBase string) bool {
	if dumpShardExactBases[lowerBase] {
		return true
	}
	for _, sfx := range dumpShardSuffixes {
		if strings.HasSuffix(lowerBase, sfx) {
			return true
		}
	}
	return false
}
