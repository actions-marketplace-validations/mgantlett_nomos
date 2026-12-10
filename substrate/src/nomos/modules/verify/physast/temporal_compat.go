package physast

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// TemporalCompatFinding describes a breaking wire, schema, CLI flag, or SQLite change since baseline ref (#TemporalCompatFinding).
type TemporalCompatFinding struct {
	File    string `json:"file"`
	Surface string `json:"surface"`
	Symbol  string `json:"symbol"`
	BaseRef string `json:"base_ref"`
	Detail  string `json:"detail"`
}

type temporalDiffEntry struct {
	status string
	oldRel string
	newRel string
}

var (
	cobraFlagRegRe  = regexp.MustCompile(`\.(?:Persistent)?Flags\(\)\.\w+(?:Var)?P?\s*\(\s*(?:&[^,]+,\s*)?"([a-z][a-z0-9-]{1,})"`)
	sqlCreateTblRe  = regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `\[]?([A-Za-z_][A-Za-z0-9_]*)["` + "`" + `\]]?\s*\(([^;)]+)\)`)
	sqlColIdentRe   = regexp.MustCompile(`^\s*["` + "`" + `\[]?([A-Za-z_][A-Za-z0-9_]*)["` + "`" + `\]]?\s+(?:TEXT|INTEGER|INT|REAL|BLOB|DATETIME|BOOLEAN|VARCHAR|NUMERIC|BIGINT)\b`)
	semverVersionRe = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)
)

// ScanTemporalCompatibility checks backward compatibility against explicitBaseRef (or latest local release tag / main) across wire DTOs, JSON Schemas, CLI flags, and SQLite tables (@intent polyglot_ast_gate_spec.md #TemporalCompatFinding).
func ScanTemporalCompatibility(repoRoot, explicitBaseRef string, allowIntentAuth bool) ([]TemporalCompatFinding, string) {
	if strings.TrimSpace(repoRoot) == "" {
		return nil, ""
	}
	baseRef := resolveTemporalBaseRef(repoRoot, explicitBaseRef)
	if baseRef == "" {
		return nil, ""
	}
	entries := collectTemporalDiffEntries(repoRoot, baseRef)
	if len(entries) == 0 {
		return nil, baseRef
	}
	if isBreakingAuthorized(repoRoot, baseRef, entries, allowIntentAuth) {
		return nil, baseRef
	}
	var out []TemporalCompatFinding
	out = append(out, auditTemporalJSONSchemas(repoRoot, baseRef, entries)...)
	out = append(out, auditTemporalGoAndSQLContracts(repoRoot, baseRef, entries)...)
	sortTemporalFindings(out)
	return out, baseRef
}

// FormatTemporalCompatFinding renders a TemporalCompatFinding for gate diagnostics.
func FormatTemporalCompatFinding(f TemporalCompatFinding) string {
	return fmt.Sprintf("%s: breaking %s removal %s vs %s (%s)", f.File, f.Surface, f.Symbol, f.BaseRef, f.Detail)
}

func resolveTemporalBaseRef(repoRoot, explicitBaseRef string) string {
	if ref := strings.TrimSpace(explicitBaseRef); ref != "" {
		if err := workspace.SafeGitCommand(repoRoot, "rev-parse", "--verify", ref).Run(); err == nil {
			return ref
		}
		return ""
	}
	if out, err := workspace.SafeGitCommand(repoRoot, "describe", "--tags", "--abbrev=0").Output(); err == nil {
		if tag := strings.TrimSpace(string(out)); tag != "" {
			return tag
		}
	}
	for _, candidate := range []string{"main", "master"} {
		if out, err := workspace.SafeGitCommand(repoRoot, "merge-base", "HEAD", candidate).Output(); err == nil {
			if sha := strings.TrimSpace(string(out)); sha != "" {
				return sha
			}
		}
	}
	return ""
}

func collectTemporalDiffEntries(repoRoot, baseRef string) []temporalDiffEntry {
	out, err := workspace.SafeGitCommand(repoRoot, "diff", "--name-status", baseRef).Output()
	if err != nil {
		return nil
	}
	var entries []temporalDiffEntry
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		st := fields[0]
		if strings.HasPrefix(st, "R") && len(fields) >= 3 {
			entries = append(entries, temporalDiffEntry{status: "R", oldRel: filepath.ToSlash(fields[1]), newRel: filepath.ToSlash(fields[2])})
		} else if st == "A" || st == "M" || st == "D" {
			entries = append(entries, temporalDiffEntry{status: st, oldRel: filepath.ToSlash(fields[1]), newRel: filepath.ToSlash(fields[1])})
		}
	}
	return entries
}

func isBreakingAuthorized(repoRoot, baseRef string, entries []temporalDiffEntry, allowIntentAuth bool) bool {
	if allowIntentAuth {
		for _, e := range entries {
			if strings.HasPrefix(e.newRel, "intent/") && strings.HasSuffix(e.newRel, ".md") {
				return true
			}
		}
	}
	for _, vf := range []string{"VERSION", "package.json"} {
		oldRaw := gitShowFileBytes(repoRoot, baseRef, vf)
		newRaw, err := os.ReadFile(filepath.Join(repoRoot, vf))
		if err == nil && len(oldRaw) > 0 && hasBreakingVersionBump(string(oldRaw), string(newRaw)) {
			return true
		}
	}
	return false
}

func hasBreakingVersionBump(oldText, newText string) bool {
	om := semverVersionRe.FindStringSubmatch(oldText)
	nm := semverVersionRe.FindStringSubmatch(newText)
	if len(om) != 4 || len(nm) != 4 {
		return false
	}
	oMaj, err1 := strconv.Atoi(om[1])
	nMaj, err2 := strconv.Atoi(nm[1])
	oMin, err3 := strconv.Atoi(om[2])
	nMin, err4 := strconv.Atoi(nm[2])
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return false
	}
	return nMaj > oMaj || (oMaj == 0 && nMaj == 0 && nMin > oMin)
}

func auditTemporalJSONSchemas(repoRoot, baseRef string, entries []temporalDiffEntry) []TemporalCompatFinding {
	var out []TemporalCompatFinding
	for _, e := range entries {
		if !strings.HasSuffix(e.oldRel, ".schema.json") {
			continue
		}
		oldRaw := gitShowFileBytes(repoRoot, baseRef, e.oldRel)
		if len(oldRaw) == 0 {
			continue
		}
		newRaw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(e.newRel)))
		if err != nil {
			out = append(out, TemporalCompatFinding{
				File: e.oldRel, Surface: "json_schema", Symbol: e.oldRel, BaseRef: baseRef,
				Detail: "JSON schema file removed",
			})
			continue
		}
		oldProps, oldReq := extractSchemaContractSets(oldRaw)
		newProps, newReq := extractSchemaContractSets(newRaw)
		for prop := range oldProps {
			if !newProps[prop] {
				out = append(out, TemporalCompatFinding{File: e.newRel, Surface: "json_schema", Symbol: prop, BaseRef: baseRef, Detail: "schema property removed"})
			}
		}
		for reqKey := range newReq {
			parent := strings.SplitN(reqKey, ":", 2)[0]
			if !oldReq[reqKey] && (parent == "" || oldProps[parent]) {
				out = append(out, TemporalCompatFinding{File: e.newRel, Surface: "json_schema", Symbol: reqKey, BaseRef: baseRef, Detail: "new required constraint added on existing schema object"})
			}
		}
	}
	return out
}

func extractSchemaContractSets(raw []byte) (map[string]bool, map[string]bool) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil
	}
	props, reqs := make(map[string]bool), make(map[string]bool)
	walkSchemaNode("", doc, props, reqs)
	return props, reqs
}

func walkSchemaNode(prefix string, node map[string]any, props, reqs map[string]bool) {
	if reqList, ok := node["required"].([]any); ok {
		for _, r := range reqList {
			if name, ok := r.(string); ok {
				reqs[prefix+":"+name] = true
			}
		}
	}
	if pMap, ok := node["properties"].(map[string]any); ok {
		for k, rawChild := range pMap {
			full := k
			if prefix != "" {
				full = prefix + "." + k
			}
			props[full] = true
			if child, ok := rawChild.(map[string]any); ok {
				walkSchemaNode(full, child, props, reqs)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		walkSchemaNode(prefix+"[]", items, props, reqs)
	}
}

func auditTemporalGoAndSQLContracts(repoRoot, baseRef string, entries []temporalDiffEntry) []TemporalCompatFinding {
	touchedDirs := make(map[string]string)
	for _, e := range entries {
		if polyast.IsPhysicsTestFile(e.oldRel) {
			continue
		}
		if strings.HasSuffix(e.oldRel, ".go") || strings.HasSuffix(e.oldRel, ".sql") {
			dir := polyast.DirOfSlashPath(e.oldRel)
			if touchedDirs[dir] == "" {
				touchedDirs[dir] = e.newRel
			}
		}
	}
	var out []TemporalCompatFinding
	for _, dir := range sortedMapKeysStr(touchedDirs) {
		out = append(out, auditTemporalPackageContracts(repoRoot, baseRef, dir, touchedDirs[dir], entries)...)
	}
	return out
}

func auditTemporalPackageContracts(repoRoot, baseRef, pkgDir, sampleFile string, entries []temporalDiffEntry) []TemporalCompatFinding {
	oldDTOs, newDTOs := make(map[string]map[string]bool), make(map[string]map[string]bool)
	oldFlags, newFlags := make(map[string]bool), make(map[string]bool)
	oldTables, newTables := make(map[string]map[string]bool), make(map[string]map[string]bool)
	for _, e := range entries {
		if polyast.IsPhysicsTestFile(e.oldRel) || polyast.DirOfSlashPath(e.oldRel) != pkgDir {
			continue
		}
		if oldRaw := gitShowFileBytes(repoRoot, baseRef, e.oldRel); len(oldRaw) > 0 {
			collectContractFileSymbols(e.oldRel, oldRaw, oldDTOs, oldFlags, oldTables)
		}
	}
	loadCurrentPkgContracts(repoRoot, pkgDir, newDTOs, newFlags, newTables)
	var out []TemporalCompatFinding
	out = append(out, diffNestedContractMap(sampleFile, "wire_dto", baseRef, "exported wire JSON key removed", oldDTOs, newDTOs)...)
	for flag := range oldFlags {
		if !newFlags[flag] {
			out = append(out, TemporalCompatFinding{File: sampleFile, Surface: "cli_flag", Symbol: "--" + flag, BaseRef: baseRef, Detail: "public CLI flag removed"})
		}
	}
	out = append(out, diffNestedContractMap(sampleFile, "sqlite_schema", baseRef, "SQLite table or column dropped", oldTables, newTables)...)
	return out
}

func diffNestedContractMap(file, surface, baseRef, detail string, oldMap, newMap map[string]map[string]bool) []TemporalCompatFinding {
	var out []TemporalCompatFinding
	for outer, oldInner := range oldMap {
		newInner := newMap[outer]
		for k := range oldInner {
			if newInner == nil || !newInner[k] {
				out = append(out, TemporalCompatFinding{File: file, Surface: surface, Symbol: outer + "." + k, BaseRef: baseRef, Detail: detail})
			}
		}
	}
	return out
}

func loadCurrentPkgContracts(repoRoot, pkgDir string, dtos map[string]map[string]bool, flags map[string]bool, tables map[string]map[string]bool) {
	absDir := filepath.Join(repoRoot, filepath.FromSlash(pkgDir))
	dirEntries, err := os.ReadDir(absDir)
	if err != nil {
		return
	}
	for _, de := range dirEntries {
		if de.IsDir() {
			continue
		}
		rel := de.Name()
		if pkgDir != "" && pkgDir != "." {
			rel = pkgDir + "/" + de.Name()
		}
		if polyast.IsPhysicsTestFile(rel) || (!strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, ".sql")) {
			continue
		}
		if raw, rErr := os.ReadFile(filepath.Join(absDir, de.Name())); rErr == nil {
			collectContractFileSymbols(rel, raw, dtos, flags, tables)
		}
	}
}

func collectContractFileSymbols(rel string, raw []byte, dtos map[string]map[string]bool, flags map[string]bool, tables map[string]map[string]bool) {
	text := string(raw)
	if strings.HasSuffix(rel, ".go") {
		extractGoWireDTOs(raw, dtos)
		if strings.Contains(rel, "cli/") || strings.Contains(rel, "cmd/") {
			for _, m := range cobraFlagRegRe.FindAllStringSubmatch(text, -1) {
				flags[m[1]] = true
			}
		}
	}
	if strings.Contains(strings.ToUpper(text), "CREATE TABLE") {
		extractSQLiteTableCols(text, tables)
	}
}

func extractGoWireDTOs(raw []byte, dtos map[string]map[string]bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", raw, 0)
	if err != nil || file == nil {
		return
	}
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || !ast.IsExported(ts.Name.Name) {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok || st.Fields == nil {
				continue
			}
			collectGoStructJSONKeys(ts.Name.Name, st, dtos)
		}
	}
}

func collectGoStructJSONKeys(typeName string, st *ast.StructType, dtos map[string]map[string]bool) {
	for _, f := range st.Fields.List {
		if f.Tag == nil {
			continue
		}
		tag := reflect.StructTag(strings.Trim(f.Tag.Value, "`")).Get("json")
		key := strings.Split(tag, ",")[0]
		if key == "" || key == "-" {
			continue
		}
		if dtos[typeName] == nil {
			dtos[typeName] = make(map[string]bool)
		}
		dtos[typeName][key] = true
	}
}

func extractSQLiteTableCols(text string, tables map[string]map[string]bool) {
	for _, m := range sqlCreateTblRe.FindAllStringSubmatch(text, -1) {
		tbl := strings.ToLower(m[1])
		if tables[tbl] == nil {
			tables[tbl] = make(map[string]bool)
		}
		for _, part := range strings.Split(m[2], ",") {
			if cm := sqlColIdentRe.FindStringSubmatch(strings.TrimSpace(part)); len(cm) == 2 {
				tables[tbl][strings.ToLower(cm[1])] = true
			}
		}
	}
}

func gitShowFileBytes(repoRoot, baseRef, rel string) []byte {
	out, err := workspace.SafeGitCommand(repoRoot, "show", baseRef+":"+rel).Output()
	if err != nil {
		return nil
	}
	return out
}

func sortedMapKeysStr(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortTemporalFindings(findings []TemporalCompatFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Surface != findings[j].Surface {
			return findings[i].Surface < findings[j].Surface
		}
		return findings[i].Symbol < findings[j].Symbol
	})
}
