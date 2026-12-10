package physast

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

var (
	cobraFlagRegRe = regexp.MustCompile(`\.(?:Persistent)?Flags\(\)\.\w+(?:Var)?P?\s*\(\s*(?:&[^,]+,\s*)?"([a-z][a-z0-9-]{1,})"`)
	sqlCreateTblRe = regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `\[]?([A-Za-z_][A-Za-z0-9_]*)["` + "`" + `\]]?\s*\(([^;)]+)\)`)
	sqlColIdentRe  = regexp.MustCompile(`^\s*["` + "`" + `\[]?([A-Za-z_][A-Za-z0-9_]*)["` + "`" + `\]]?\s+(?:TEXT|INTEGER|INT|REAL|BLOB|DATETIME|BOOLEAN|VARCHAR|NUMERIC|BIGINT)\b`)
)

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
	visitedDirs := make(map[string]bool)
	loadCurrentPkgTreeContracts(repoRoot, pkgDir, visitedDirs, newDTOs, newFlags, newTables)
	for _, e := range entries {
		if e.status == "D" || polyast.IsPhysicsTestFile(e.newRel) || (!strings.HasSuffix(e.newRel, ".go") && !strings.HasSuffix(e.newRel, ".sql")) {
			continue
		}
		destDir := polyast.DirOfSlashPath(e.newRel)
		if !visitedDirs[destDir] {
			loadCurrentPkgContracts(repoRoot, destDir, visitedDirs, newDTOs, newFlags, newTables)
		}
	}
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

func loadCurrentPkgTreeContracts(repoRoot, pkgDir string, visited map[string]bool, dtos map[string]map[string]bool, flags map[string]bool, tables map[string]map[string]bool) {
	absRoot := filepath.Join(repoRoot, filepath.FromSlash(pkgDir))
	_ = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if shouldSkipTemporalWalkDir(d.Name(), path == absRoot) {
				return filepath.SkipDir
			}
			relDir, rErr := filepath.Rel(repoRoot, path)
			if rErr == nil {
				visited[filepath.ToSlash(relDir)] = true
			}
			return nil
		}
		rel, rErr := filepath.Rel(repoRoot, path)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if polyast.IsPhysicsTestFile(relSlash) || (!strings.HasSuffix(relSlash, ".go") && !strings.HasSuffix(relSlash, ".sql")) {
			return nil
		}
		if raw, rErr := os.ReadFile(path); rErr == nil {
			collectContractFileSymbols(relSlash, raw, dtos, flags, tables)
		}
		return nil
	})
}

func shouldSkipTemporalWalkDir(name string, isRoot bool) bool {
	if isRoot {
		return false
	}
	return workspace.IsIgnoredScanDir(name) || name == "testdata" || strings.HasPrefix(name, ".")
}

func loadCurrentPkgContracts(repoRoot, pkgDir string, visited map[string]bool, dtos map[string]map[string]bool, flags map[string]bool, tables map[string]map[string]bool) {
	visited[pkgDir] = true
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
