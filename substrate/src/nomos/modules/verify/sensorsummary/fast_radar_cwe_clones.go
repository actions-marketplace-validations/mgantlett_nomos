package sensorsummary

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/physast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

var (
	dbExecSinkRe         = regexp.MustCompile(`(?i)\.(?:execute(?:many)?|Query(?:Row|Context)?|Exec(?:Context)?)\s*\(`)
	pyFStringSQLWhere    = regexp.MustCompile(`(?i)f["']\s*(?:SELECT|INSERT|UPDATE|DELETE)\b[^\n]*?\bWHERE\b[^\n]*?(?:=|\bLIKE\b|\bIN\b)\s*['"]?\{`)
	pyUnboundExecFStr    = regexp.MustCompile(`(?i)\.execute\s*\(\s*f["']\s*(?:INSERT|UPDATE|DELETE)\b[^\n"']*\{`)
	pyFormatConcatSQL    = regexp.MustCompile(`(?is)(?:SELECT|INSERT|UPDATE|DELETE)\b[^\n;]{0,160}(?:\.format\s*\(|%\s*\(|\+\s*[A-Za-z_])`)
	pySQLValuesInterpRe  = regexp.MustCompile(`(?i)\bVALUES\s*\([^\n;)]*(?:\{|\.format\s*\(|\+\s*[A-Za-z_])|\bVALUES\s*\([^\n;)]*\)\s*['"]\s*%\s*[A-Za-z0-9_(]`)
	sqlIdentQuoteGuardRe = regexp.MustCompile(`(?i)(?:\bquote(?:_ident|_id)?\s*\(|\b_?q\s*\(|\bvalidate_ident\b|\bisidentifier\s*\(|replace\s*\(\s*['"]"['"]\s*,\s*['"]""['"])`)
	pyFStringOrderBy     = regexp.MustCompile(`(?i)f["']\s*SELECT\b[^\n]*?\bORDER\s+BY\s+\{`)
	sqlAllowlistHintRe   = regexp.MustCompile(`(?i)(?:allow|valid|whitelist|permitted|\.get\s*\(|\bin\s*[\(\[\{])`)
	goSprintfSQLRe       = regexp.MustCompile(`(?is)fmt\.Sprintf\s*\(\s*["` + "`" + `]\s*(?:SELECT|INSERT|UPDATE|DELETE)\b[^"` + "`" + `]*?%[svq]`)

	baseDirParamRe     = regexp.MustCompile(`\b(?:base_dir|baseDir|root_dir|rootDir)\b`)
	pyBaseDirSlashRe   = regexp.MustCompile(`(?:Path\s*\(\s*(?:base_dir|baseDir|root_dir|rootDir)\s*\)|(?:base_dir|baseDir|root_dir|rootDir))\s*/\s*([A-Za-z_][A-Za-z0-9_]*)`)
	baseDirJoinCallRe  = regexp.MustCompile(`(?:filepath\.Join|path\.Join|path\.join|path\.resolve|os\.path\.join)\s*\(\s*(?:base_dir|baseDir|root_dir|rootDir)\s*,\s*([A-Za-z_][A-Za-z0-9_]*)`)
	fileReadSinkRe     = regexp.MustCompile(`(?:\.read_text\s*\(|\bopen\s*\(|\bos\.ReadFile\s*\(|\bfs\.readFileSync\s*\()`)
	safePathConfineRe  = regexp.MustCompile(`(?:relative_to\s*\(|is_relative_to\s*\(|commonpath\s*\(|filepath\.Rel\s*\(|filepath\.Separator|os\.sep|\+\s*["']/["'])`)
	constSubpathDeclRe = regexp.MustCompile(`(?m)^\s*(?:const\s+([A-Za-z_]\w*)\b|([A-Za-z_]\w*)\s*=\s*["'])`)
	constTokenSuffixes = []string{"Token", "FileName", "DirName", "Const"}
)

// DetectPolyglotCWESinks scans a non-test source file for CWE-89 dynamic SQL injection,
// CWE-22 unconfined base-directory path traversal, CWE-295 disabled TLS, CWE-78 dynamic shell interpolation,
// and CWE-522 direct host credential-store file reads.
// @intent intent.md polyglot_ast_gate_spec.md
func DetectPolyglotCWESinks(relFile string, data []byte) []string {
	slashRel := filepath.ToSlash(relFile)
	if isCWESkippedTestOrFixturePath(slashRel) {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(slashRel))
	var hits []string
	if ext == ".py" || ext == ".go" || ext == ".js" || ext == ".ts" {
		src := string(data)
		if msg := detectCWE89SQLSink(src); msg != "" {
			hits = append(hits, msg)
		}
		if msg := detectCWE22PathSink(slashRel, src); msg != "" {
			hits = append(hits, msg)
		}
	}
	hits = append(hits, detectBackdoorAndShortcutSinks(slashRel, ext, data)...)
	return hits
}

func isCWESkippedTestOrFixturePath(slashRel string) bool {
	if impact.IsTestSourceFile(slashRel) || strings.Contains(slashRel, "tests_local/") {
		return true
	}
	padded := "/" + slashRel
	return strings.Contains(padded, "/tests/") || strings.Contains(padded, "/testdata/")
}

func detectCWE89SQLSink(src string) string {
	if !dbExecSinkRe.MatchString(src) {
		return ""
	}
	if hasUnquotedDynamicSQLSink(src) {
		return "CWE-89 dynamic SQL interpolation at execution sink; use '?' parameter binding and allowlist identifiers (SecurityGate) -> [1-TURN RECIPE: pass user values via execute(sql, (val,)) '?' placeholders and map dynamic sort/column names through an explicit ALLOWED dict]"
	}
	if pyFStringOrderBy.MatchString(src) && !sqlAllowlistHintRe.MatchString(src) {
		return "CWE-89 unvalidated dynamic ORDER BY identifier interpolation; map sort columns through a strict allowlist (SecurityGate) -> [1-TURN RECIPE: map sort_col via ALLOWED = {'col': 'col'} before interpolating ORDER BY]"
	}
	return ""
}

func hasUnquotedDynamicSQLSink(src string) bool {
	if pyFStringSQLWhere.MatchString(src) || pySQLValuesInterpRe.MatchString(src) || goSprintfSQLRe.MatchString(src) {
		return true
	}
	if pyUnboundExecFStr.MatchString(src) || pyFormatConcatSQL.MatchString(src) {
		return !sqlIdentQuoteGuardRe.MatchString(src)
	}
	return false
}

func detectCWE22PathSink(slashRel, src string) string {
	if !baseDirParamRe.MatchString(src) || !fileReadSinkRe.MatchString(src) || safePathConfineRe.MatchString(src) {
		return ""
	}
	if !hasDynamicBaseDirSubpathJoin(src) {
		return ""
	}
	return "CWE-22 unconfined path join/read from base_dir without canonical resolve + relative_to/filepath.Rel confinement (SecurityGate) -> " + cwe22LanguageRecipe(slashRel)
}

func hasDynamicBaseDirSubpathJoin(src string) bool {
	for _, re := range []*regexp.Regexp{pyBaseDirSlashRe, baseDirJoinCallRe} {
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			if len(m) > 1 && !isConstantSubpathIdent(src, m[1]) {
				return true
			}
		}
	}
	return false
}

func isConstantSubpathIdent(src, ident string) bool {
	if ident == strings.ToUpper(ident) && len(ident) > 1 {
		return true
	}
	for _, suf := range constTokenSuffixes {
		if strings.HasSuffix(ident, suf) {
			return true
		}
	}
	for _, m := range constSubpathDeclRe.FindAllStringSubmatch(src, -1) {
		if m[1] == ident || m[2] == ident {
			return true
		}
	}
	return false
}

func cwe22LanguageRecipe(slashRel string) string {
	switch strings.ToLower(filepath.Ext(slashRel)) {
	case ".go":
		return "[1-TURN RECIPE: absBase, _ := filepath.Abs(baseDir); absTarget, _ := filepath.Abs(filepath.Join(absBase, rel)); verify relOut, err := filepath.Rel(absBase, absTarget) has err == nil && !strings.HasPrefix(relOut, \"..\") before os.ReadFile]"
	case ".js", ".ts":
		return "[1-TURN RECIPE: const root = path.resolve(baseDir); const target = path.resolve(root, rel); verify !path.relative(root, target).startsWith('..') before reading]"
	default:
		return "[1-TURN RECIPE: root = Path(base_dir).resolve(); target = (root / rel).resolve(); call target.relative_to(root) before reading]"
	}
}

// ScanRatchetedCWELeaks scans data for net-new CWE-89 and CWE-22 sinks relative to brownfield baseline (@intent polyglot_ast_gate_spec.md).
func ScanRatchetedCWELeaks(ctx *vscope.VerifyContext, wtRoot, absPath, relFile string, data []byte) []string {
	curHits := DetectPolyglotCWESinks(relFile, data)
	if len(curHits) == 0 || !vscope.IsBrownfieldRatchetActive(ctx) {
		return curHits
	}
	baseBytes, ok := polygate.LoadBaselineFileBytes(ctx, wtRoot, absPath)
	if !ok {
		return curHits
	}
	baseSet := make(map[string]bool)
	for _, h := range DetectPolyglotCWESinks(relFile, baseBytes) {
		baseSet[h] = true
	}
	var novel []string
	for _, h := range curHits {
		if !baseSet[h] {
			novel = append(novel, h)
		}
	}
	return novel
}

func evaluateFastCWESinks(ctx *vscope.VerifyContext, wtRoot, absPath, relFile string, data []byte, res *FastFileRadarResult) {
	res.Breaches = append(res.Breaches, ScanRatchetedCWELeaks(ctx, wtRoot, absPath, relFile, data)...)
}

func evaluateFastIntraPackageClones(ctx *vscope.VerifyContext, wtRoot, absPath string, data []byte, res *FastFileRadarResult) {
	if impact.IsTestSourceFile(res.File) {
		return
	}
	curMap, baseMap := loadSiblingPackageSources(ctx, wtRoot, filepath.Dir(absPath), absPath, res.File, data)
	if len(curMap) == 0 {
		return
	}
	curGroups := filterCloneGroupsForFile(astdebt.DetectStructuralClones(curMap, astdebt.DefaultMinCloneLines), res.File)
	if len(curGroups) == 0 || (len(baseMap) > 0 && len(curGroups) <= len(filterCloneGroupsForFile(astdebt.DetectStructuralClones(baseMap, astdebt.DefaultMinCloneLines), res.File))) {
		return
	}
	if formatted := astdebt.FormatCloneViolations(curGroups[:1]); len(formatted) > 0 {
		res.Breaches = append(res.Breaches, formatted[0]+" - extract shared helper before finish (CloneGate)")
	}
}

func loadSiblingPackageSources(ctx *vscope.VerifyContext, wtRoot, pkgDir, targetAbs, targetRel string, targetData []byte) (map[string][]byte, map[string][]byte) {
	entries, err := os.ReadDir(pkgDir)
	if err != nil || len(entries) > 32 {
		return nil, nil
	}
	curMap := map[string][]byte{targetRel: targetData}
	var baseMap map[string][]byte
	if vscope.IsBrownfieldRatchetActive(ctx) {
		baseMap = make(map[string][]byte)
		if bData, ok := polygate.LoadBaselineFileBytes(ctx, wtRoot, targetAbs); ok {
			baseMap[targetRel] = bData
		}
	}
	for _, ent := range entries {
		appendSiblingFileBytes(ctx, wtRoot, targetAbs, ent, curMap, baseMap)
	}
	return curMap, baseMap
}

func appendSiblingFileBytes(ctx *vscope.VerifyContext, wtRoot, targetAbs string, ent os.DirEntry, curMap, baseMap map[string][]byte) {
	if ent.IsDir() {
		return
	}
	sibAbs := filepath.Join(filepath.Dir(targetAbs), ent.Name())
	if sibAbs == targetAbs || !vscope.IsSupportedPolyglotSourceFile(sibAbs) || impact.IsTestSourceFile(ent.Name()) {
		return
	}
	info, err := ent.Info()
	if err != nil || info.Size() > 512*1024 {
		return
	}
	sibRel := polygate.RelativeOrFullPath(wtRoot, sibAbs)
	if sibBytes, rErr := os.ReadFile(sibAbs); rErr == nil {
		curMap[sibRel] = sibBytes
	}
	if baseMap != nil {
		if bBytes, ok := polygate.LoadBaselineFileBytes(ctx, wtRoot, sibAbs); ok {
			baseMap[sibRel] = bBytes
		}
	}
}

func filterCloneGroupsForFile(groups []astdebt.CloneGroup, relFile string) []astdebt.CloneGroup {
	slashTarget := filepath.ToSlash(relFile)
	var matched []astdebt.CloneGroup
	for _, g := range groups {
		for _, occ := range g.Occurrences {
			if filepath.ToSlash(occ.File) == slashTarget {
				matched = append(matched, g)
				break
			}
		}
	}
	return matched
}

// ComputeFirstEditCoChangeHint builds a compact 1-line 1-hop impact and sibling interface hint
// strictly when multi-file coupling exists (remaining 100% silent on isolated standalone files).
func ComputeFirstEditCoChangeHint(wtRoot, relFile string) string {
	slashRel := filepath.ToSlash(relFile)
	if wtRoot == "" || slashRel == "" || impact.IsTestSourceFile(slashRel) || !vscope.IsSupportedPolyglotSourceFile(slashRel) {
		return ""
	}
	var parts []string
	for _, imp := range impact.ComputeWorkspaceImpact(wtRoot, []string{slashRel}) {
		if strings.Contains(imp, "dependent") || strings.Contains(imp, "importer") {
			parts = append(parts, imp)
		}
	}
	if strings.HasSuffix(slashRel, ".go") {
		if sibs := findGoPackageInterfacePeers(filepath.Join(wtRoot, filepath.Dir(slashRel)), filepath.Base(slashRel)); len(sibs) > 0 {
			parts = append(parts, slashRel+" -> package interface/type peers: "+strings.Join(sibs, ", "))
		}
	}
	if dm := physast.LookupFileDarkMatterPeers(wtRoot, slashRel); len(dm) > 0 {
		parts = append(parts, slashRel+" -> dark-matter co-change peers: "+strings.Join(dm, ", "))
	}
	return strings.Join(parts, " | ")
}

func findGoPackageInterfacePeers(pkgDir, editedBase string) []string {
	entries, err := os.ReadDir(pkgDir)
	if err != nil || len(entries) > 32 {
		return nil
	}
	fset := token.NewFileSet()
	var peers []string
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || name == editedBase || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		node, pErr := parser.ParseFile(fset, filepath.Join(pkgDir, name), nil, 0)
		if pErr != nil {
			continue
		}
		if hasGoInterfaceOrMethodReceiver(node) {
			peers = append(peers, name)
		}
	}
	sort.Strings(peers)
	return impact.LimitSlice(peers, 4)
}

func hasGoInterfaceOrMethodReceiver(node *ast.File) bool {
	for _, decl := range node.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv != nil {
			return true
		}
		if gen, ok := decl.(*ast.GenDecl); ok {
			for _, spec := range gen.Specs {
				if ts, ok := spec.(*ast.TypeSpec); ok {
					if _, isIface := ts.Type.(*ast.InterfaceType); isIface {
						return true
					}
				}
			}
		}
	}
	return false
}

func evaluateFastDesignSlopAndHygiene(ctx *vscope.VerifyContext, wtRoot, absPath, relFile string, data []byte, res *FastFileRadarResult) {
	curHits := collectFileDesignSlopHits(wtRoot, absPath, relFile, data)
	res.Breaches = append(res.Breaches, polygate.FilterNetNewLineViolations(ctx, wtRoot, absPath, curHits, func(baseBytes []byte) []string {
		return collectFileDesignSlopHits(wtRoot, absPath, relFile, baseBytes)
	})...)
	res.Breaches = append(res.Breaches, EvaluateNetNewHorizontalPackingFile(ctx, wtRoot, absPath, relFile, data)...)
}

// EvaluateNetNewHorizontalPackingFile returns net-new horizontal-packing readability breaches for one file vs Git baseline (@intent polyglot_ast_gate_spec.md).
func EvaluateNetNewHorizontalPackingFile(
	ctx *vscope.VerifyContext,
	root string,
	absPath string,
	relPath string,
	curSrc []byte,
) []string {
	curFindings := astdebt.ScanHorizontalPackingFindings(relPath, curSrc)
	if len(curFindings) == 0 {
		return nil
	}
	baseBytes, hasBase := polygate.LoadBaselineFileBytes(ctx, root, absPath)
	if !hasBase {
		return astdebt.ScanHorizontalPacking(relPath, curSrc)
	}
	if bytes.Equal(curSrc, baseBytes) {
		return nil
	}
	baseCounts := make(map[string]int)
	for _, bf := range astdebt.ScanHorizontalPackingFindings(relPath, baseBytes) {
		baseCounts[bf.Kind+"\x00"+bf.NormalizedLine]++
	}
	var netNew []string
	for _, cf := range curFindings {
		key := cf.Kind + "\x00" + cf.NormalizedLine
		if baseCounts[key] > 0 {
			baseCounts[key]--
		} else {
			netNew = append(netNew, cf.Message)
		}
	}
	return netNew
}

// EvaluateNetNewHorizontalPackingCorpus evaluates net-new horizontal-packing breaches across a file map (@intent polyglot_ast_gate_spec.md).
func EvaluateNetNewHorizontalPackingCorpus(ctx *vscope.VerifyContext, root string, sources map[string][]byte) []string {
	keys := make([]string, 0, len(sources))
	for rel := range sources {
		keys = append(keys, rel)
	}
	sort.Strings(keys)
	var out []string
	for _, rel := range keys {
		out = append(out, EvaluateNetNewHorizontalPackingFile(ctx, root, filepath.Join(root, filepath.FromSlash(rel)), rel, sources[rel])...)
	}
	return out
}

func collectFileDesignSlopHits(wtRoot, absPath, relFile string, data []byte) []string {
	ext := strings.ToLower(filepath.Ext(absPath))
	hits := append(astdebt.CheckPolyglotUncheckedErrors(ext, relFile, data), astdebt.CheckCoverageExclusionDirectives(relFile, data)...)
	hits = append(hits, astdebt.CheckManifestImportFallbacks(wtRoot, relFile, data)...)
	hits = append(hits, astdebt.EvaluatePolyglotNestingViolations(relFile, data, astdebt.MaxFunctionNesting)...)
	hits = append(hits, astdebt.EvaluatePolyglotCognitiveViolations(relFile, data, astdebt.DefaultMaxCognitiveComplexity(relFile))...)
	if ext != astdebt.ExtGo && ext != astdebt.ExtSvelte {
		hits = append(hits, astdebt.DetectPolyglotDesignSlop(wtRoot, map[string][]byte{relFile: data})...)
	}
	return hits
}

// IsIgnoredSecretFile reports whether path is a test suite or binary/checksum artifact exempt from secret token scanning (@intent polyglot_ast_gate_spec.md).
func IsIgnoredSecretFile(path string) bool {
	if strings.HasSuffix(path, "_test.go") {
		return true
	}
	switch filepath.Ext(path) {
	case ".sum", ".db", ".test", ".o", ".a", ".so", ".dylib", ".dll", ".pyc", ".wasm":
		return true
	}
	return false
}
