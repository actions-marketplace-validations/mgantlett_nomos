package astdebt

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// HasLocalGoWork reports whether targetDir or root uses an explicit Go workspace,
// either via a direct go.work file or via the nearest ancestor go.work whose use
// directives explicitly enroll targetDir (or root).
func HasLocalGoWork(root, targetDir string) bool {
	for _, d := range []string{targetDir, root} {
		if d != "" && isRegularGoWorkFile(filepath.Join(d, "go.work")) {
			return true
		}
	}
	startDir := strings.TrimSpace(targetDir)
	if startDir == "" {
		startDir = strings.TrimSpace(root)
	}
	if startDir == "" {
		return false
	}
	goWorkPath := findNearestAncestorGoWork(startDir)
	return goWorkPath != "" && goWorkUsesTarget(goWorkPath, startDir, root)
}

// isRegularGoWorkFile reports whether path exists as a non-directory file.
func isRegularGoWorkFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// findNearestAncestorGoWork walks parent directories upward from startDir looking for go.work.
func findNearestAncestorGoWork(startDir string) string {
	abs, err := filepath.Abs(startDir)
	if err != nil {
		return ""
	}
	for dir := filepath.Dir(abs); ; {
		if candidate := filepath.Join(dir, "go.work"); isRegularGoWorkFile(candidate) {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// goWorkUsesTarget reports whether goWorkPath declares targetDir or root in its use directives.
func goWorkUsesTarget(goWorkPath, targetDir, root string) bool {
	workDir := filepath.Dir(goWorkPath)
	wantTarget, wantRoot := canonicalGoWorkDir(targetDir), canonicalGoWorkDir(root)
	for _, relUse := range ParseGoWorkUseDirs(goWorkPath) {
		resolved := relUse
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(workDir, filepath.FromSlash(resolved))
		}
		canon := canonicalGoWorkDir(resolved)
		if canon != "" && (canon == wantTarget || (wantRoot != "" && canon == wantRoot)) {
			return true
		}
	}
	return false
}

// canonicalGoWorkDir resolves absolute and symlink-evaluated directory paths cleanly.
func canonicalGoWorkDir(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return filepath.Clean(trimmed)
	}
	if eval, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
		return filepath.Clean(eval)
	}
	return filepath.Clean(abs)
}

// ParseGoWorkUseDirs parses single-line and block use directives from a go.work file (@intent polyglot_ast_gate_spec.md).
func ParseGoWorkUseDirs(goWorkPath string) []string {
	raw, err := os.ReadFile(goWorkPath)
	if err != nil {
		return nil
	}
	var dirs []string
	inBlock := false
	for _, rawLine := range strings.Split(string(raw), "\n") {
		line := strings.TrimSpace(polyast.StripSlashLineComment(rawLine))
		if line == "" {
			continue
		}
		var entry string
		entry, inBlock = parseGoWorkLine(line, inBlock)
		if entry != "" {
			dirs = append(dirs, entry)
		}
	}
	return dirs
}

// parseGoWorkLine extracts one use directory token and tracks parenthesized block state.
func parseGoWorkLine(line string, inBlock bool) (string, bool) {
	if inBlock {
		return parseGoWorkBlockEntry(line)
	}
	if !strings.HasPrefix(line, "use") {
		return "", false
	}
	tail := line[len("use"):]
	if tail == "" || (tail[0] != ' ' && tail[0] != '\t' && tail[0] != '(') {
		return "", false
	}
	rest := strings.TrimSpace(tail)
	if strings.HasPrefix(rest, "(") {
		return parseGoWorkBlockEntry(strings.TrimSpace(rest[1:]))
	}
	return cleanGoWorkToken(rest), false
}

// parseGoWorkBlockEntry parses a single entry inside a use (...) block and detects closing ')'.
func parseGoWorkBlockEntry(line string) (string, bool) {
	if idx := strings.IndexByte(line, ')'); idx >= 0 {
		return cleanGoWorkToken(line[:idx]), false
	}
	return cleanGoWorkToken(line), true
}

// cleanGoWorkToken unquotes string/raw tokens or returns the first whitespace-delimited field.
func cleanGoWorkToken(tok string) string {
	trimmed := strings.TrimSpace(tok)
	if len(trimmed) >= 2 && ((trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"') || (trimmed[0] == '`' && trimmed[len(trimmed)-1] == '`')) {
		return strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// VerifyNomosSchemaArtifact executes deterministic astdebt verification logic (@intent polyglot_ast_gate_spec.md).
func VerifyNomosSchemaArtifact(root string, data []byte) string {
	selfHostedConfigGo := filepath.Join(root, "substrate", "src", "nomos", "core", "config", "config.go")
	if _, err := os.Stat(selfHostedConfigGo); err != nil {
		if pErr := config.VerifyConfigJSONSchemaParity(data); pErr != nil {
			return pErr.Error()
		}
		return ""
	}
	return verifySelfHostedNomosSchemaAST(selfHostedConfigGo, data)
}

// verifySelfHostedNomosSchemaAST compares config.go JSON struct tags against nomos.schema.json properties.
func verifySelfHostedNomosSchemaAST(configGoPath string, schemaBytes []byte) string {
	goFields, err := extractGoStructJSONTags(configGoPath)
	if err != nil {
		return fmt.Sprintf("failed parsing %s AST: %v", configGoPath, err)
	}
	var rootNode config.JSONSchemaNode
	if uErr := json.Unmarshal(schemaBytes, &rootNode); uErr != nil {
		return fmt.Sprintf("invalid nomos.schema.json structure: %v", uErr)
	}
	if rootNode.Schema != config.JSONSchemaDraft202012URI {
		return "nomos.schema.json missing canonical Draft 2020-12 $schema URI"
	}
	schemaProps := make(map[string]bool)
	collectSchemaPropertyKeys(&rootNode, schemaProps)
	missing, extra := diffBoolMapsSorted(goFields, schemaProps)
	if len(missing) > 0 || len(extra) > 0 {
		return fmt.Sprintf("nomos.schema.json has drifted from worktree config.EcosystemConfig AST (missing=%v, extra=%v)", missing, extra)
	}
	return ""
}

// diffBoolMapsSorted returns sorted keys present only in want and only in got.
func diffBoolMapsSorted(want, got map[string]bool) ([]string, []string) {
	var missing, extra []string
	for k := range want {
		if !got[k] {
			missing = append(missing, k)
		}
	}
	for k := range got {
		if !want[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return missing, extra
}

// extractGoStructJSONTags parses all json struct field tags from config.go and sibling policy files.
func extractGoStructJSONTags(configGoPath string) (map[string]bool, error) {
	paths := []string{configGoPath}
	siblingPolicy := filepath.Join(filepath.Dir(configGoPath), "custom_policy.go")
	if _, err := os.Stat(siblingPolicy); err == nil {
		paths = append(paths, siblingPolicy)
	}
	tags := make(map[string]bool)
	for _, p := range paths {
		if err := collectStructJSONTagsFromFile(p, tags); err != nil {
			return nil, err
		}
	}
	return tags, nil
}

func collectStructJSONTagsFromFile(goPath string, tags map[string]bool) error {
	fileAST, err := parser.ParseFile(token.NewFileSet(), goPath, nil, 0)
	if err != nil {
		return err
	}
	ast.Inspect(fileAST, func(n ast.Node) bool {
		st, ok := n.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		for _, field := range st.Fields.List {
			if name := parseFieldJSONTagName(field); name != "" {
				tags[name] = true
			}
		}
		return true
	})
	return nil
}

// parseFieldJSONTagName extracts the primary JSON property key from an AST struct field tag.
func parseFieldJSONTagName(field *ast.Field) string {
	if field == nil || field.Tag == nil {
		return ""
	}
	jsonTag := reflect.StructTag(strings.Trim(field.Tag.Value, "`")).Get("json")
	name := strings.TrimSpace(strings.Split(jsonTag, ",")[0])
	if name == "" || name == "-" {
		return ""
	}
	return name
}

// collectSchemaPropertyKeys recursively gathers property names across a JSONSchemaNode tree.
func collectSchemaPropertyKeys(node *config.JSONSchemaNode, out map[string]bool) {
	if node == nil {
		return
	}
	for k, child := range node.Properties {
		out[k] = true
		collectSchemaPropertyKeys(child, out)
	}
	collectSchemaPropertyKeys(node.Items, out)
}
