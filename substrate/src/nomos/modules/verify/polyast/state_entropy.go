package polyast

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
	"unicode"
)

// StateEntropyFinding describes an illegal boolean lifecycle cluster or parallel nullable outcome record (#StateEntropyFinding).
type StateEntropyFinding struct {
	File         string   `json:"file"`
	Line         int      `json:"line"`
	TypeName     string   `json:"type_name"`
	Kind         string   `json:"kind"`
	Fields       []string `json:"fields"`
	InvalidRatio string   `json:"invalid_ratio,omitempty"`
}

type recordField struct {
	name     string
	typeExpr string
	isBool   bool
	nullable bool
}

type recordSchema struct {
	file   string
	line   int
	name   string
	fields []recordField
}

type entropyTallies struct {
	poles           map[string]string
	poleFields      []string
	nullableErrs    []string
	nullableResults []string
	nullableExtra   []string
	hasStatus       bool
	hasDiscriminant bool
}

const (
	poleIdle       = "IDLE"
	poleActive     = "ACTIVE"
	poleSuspended  = "SUSPENDED"
	poleSucceeded  = "SUCCEEDED"
	poleTerminated = "TERMINATED"
)

var lifecyclePoleTokens = map[string]string{
	"pending": poleIdle, "queued": poleIdle, "idle": poleIdle, "unstarted": poleIdle, "waiting": poleIdle,
	"running": poleActive, "executing": poleActive, "loading": poleActive, "in_progress": poleActive,
	"processing": poleActive, "connecting": poleActive, "submitting": poleActive, "fetching": poleActive,
	"paused": poleSuspended, "suspended": poleSuspended, "retrying": poleSuspended, "throttled": poleSuspended, "blocked": poleSuspended,
	"completed": poleSucceeded, "succeeded": poleSucceeded, "finished": poleSucceeded, "resolved": poleSucceeded, "done": poleSucceeded,
	"failed": poleTerminated, "errored": poleTerminated, "has_error": poleTerminated, "is_error": poleTerminated,
	"cancelled": poleTerminated, "canceled": poleTerminated, "aborted": poleTerminated, "rejected": poleTerminated, "timed_out": poleTerminated,
}

var (
	statusTokens       = map[string]bool{"status": true, "phase": true, "state": true}
	discriminantTokens = map[string]bool{"kind": true, "tag": true, "variant": true, "outcome": true, "discriminant": true, "type": true}
	errorFieldTokens   = map[string]bool{"err": true, "error": true, "failure": true, "exception": true, "fault": true}
	resultFieldTokens  = map[string]bool{"result": true, "data": true, "payload": true, "response": true, "output": true, "value": true, "body": true}
	transientTokens    = map[string]bool{"retry": true, "fallback": true, "partial": true, "redirect": true, "cached": true, "pending": true}
)

// ScanCorpusStateEntropy detects mutually-exclusive lifecycle boolean clusters and nullable outcome soup across 12 languages (@intent polyglot_ast_gate_spec.md #StateEntropyFinding).
func ScanCorpusStateEntropy(sources map[string][]byte) []StateEntropyFinding {
	if len(sources) == 0 {
		return nil
	}
	perFile := mapSortedSourcesParallel(sources, func(rel, lang string, data []byte) []StateEntropyFinding {
		var hits []StateEntropyFinding
		for _, rec := range extractFileRecords(rel, lang, data) {
			if hit, ok := evaluateRecordStateEntropy(rec); ok {
				hits = append(hits, hit)
			}
		}
		return hits
	})
	var findings []StateEntropyFinding
	for _, hits := range perFile {
		findings = append(findings, hits...)
	}
	sortStateFindings(findings)
	return findings
}

// FormatStateEntropyFinding formats a single StateEntropyFinding for gate diagnostics.
func FormatStateEntropyFinding(f StateEntropyFinding) string {
	return fmt.Sprintf("%s:%d: %s on %s [%s] (%s)", f.File, f.Line, f.Kind, f.TypeName, strings.Join(f.Fields, ", "), f.InvalidRatio)
}

func evaluateRecordStateEntropy(rec recordSchema) (StateEntropyFinding, bool) {
	if len(rec.fields) < 3 {
		return StateEntropyFinding{}, false
	}
	t := tallyRecordEntropy(rec.fields)
	if len(t.poles) >= 3 || (t.hasStatus && len(t.poles) >= 2) {
		total := 1 << len(t.poles)
		valid := min(total, len(t.poles)+1)
		return StateEntropyFinding{
			File: rec.file, Line: rec.line, TypeName: rec.name, Kind: "lifecycle_bool_cluster",
			Fields: t.poleFields, InvalidRatio: fmt.Sprintf("%d/%d states unreachable", total-valid, total),
		}, true
	}
	if !t.hasDiscriminant && len(t.nullableErrs) > 0 && len(t.nullableResults) > 0 && (len(t.poles) > 0 || len(t.nullableExtra) > 0) {
		involved := append([]string{t.nullableResults[0], t.nullableErrs[0]}, t.poleFields...)
		if len(t.nullableExtra) > 0 {
			involved = append(involved, t.nullableExtra[0])
		}
		return StateEntropyFinding{
			File: rec.file, Line: rec.line, TypeName: rec.name, Kind: "nullable_outcome_soup",
			Fields: involved, InvalidRatio: "un-discriminated parallel result/error state",
		}, true
	}
	return StateEntropyFinding{}, false
}

func tallyRecordEntropy(fields []recordField) entropyTallies {
	t := entropyTallies{poles: make(map[string]string)}
	for _, f := range fields {
		toks := splitIdentifierTokens(f.name)
		t.hasDiscriminant = t.hasDiscriminant || (!f.isBool && hasAnyToken(toks, discriminantTokens))
		t.hasStatus = t.hasStatus || (!f.isBool && hasAnyToken(toks, statusTokens))
		tallyLifecyclePole(&t, f, toks)
		tallyNullableOutcome(&t, f, toks)
	}
	return t
}

func tallyLifecyclePole(t *entropyTallies, f recordField, toks []string) {
	if !f.isBool {
		return
	}
	pole := classifyLifecyclePole(toks, strings.Join(toks, "_"))
	if pole != "" && t.poles[pole] == "" {
		t.poles[pole] = f.name
		t.poleFields = append(t.poleFields, f.name)
	}
}

func tallyNullableOutcome(t *entropyTallies, f recordField, toks []string) {
	if !f.nullable && !isErrorTypeExpr(f.typeExpr) {
		return
	}
	switch {
	case hasAnyToken(toks, errorFieldTokens):
		t.nullableErrs = append(t.nullableErrs, f.name)
	case hasAnyToken(toks, resultFieldTokens):
		t.nullableResults = append(t.nullableResults, f.name)
	case hasAnyToken(toks, transientTokens):
		t.nullableExtra = append(t.nullableExtra, f.name)
	}
}

func extractFileRecords(rel, lang string, content []byte) []recordSchema {
	if lang == "go" {
		return extractGoStructRecords(rel, content)
	}
	cleaned := StripSourceForPhysics(lang, string(content))
	if lang == langPython {
		return extractPythonClassRecords(rel, cleaned)
	}
	if lang == langRuby {
		return extractRubyClassRecords(rel, cleaned)
	}
	return extractBraceRecords(rel, lang, cleaned)
}

func extractGoStructRecords(rel string, content []byte) []recordSchema {
	src, offset := content, 0
	if !strings.Contains(string(content), "package ") {
		src, offset = append([]byte("package p\n"), content...), 1
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, src, 0)
	if err != nil {
		return nil
	}
	var records []recordSchema
	for _, decl := range file.Decls {
		records = append(records, extractGoGenDeclStructs(rel, decl, fset, offset)...)
	}
	return records
}

func extractGoGenDeclStructs(rel string, decl ast.Decl, fset *token.FileSet, offset int) []recordSchema {
	gd, ok := decl.(*ast.GenDecl)
	if !ok || gd.Tok != token.TYPE {
		return nil
	}
	var records []recordSchema
	for _, spec := range gd.Specs {
		ts, ok := spec.(*ast.TypeSpec)
		if !ok {
			continue
		}
		if st, ok := ts.Type.(*ast.StructType); ok && st.Fields != nil {
			records = append(records, buildGoRecordSchema(rel, ts.Name.Name, fset.Position(ts.Pos()).Line-offset, st))
		}
	}
	return records
}

func buildGoRecordSchema(rel, name string, line int, st *ast.StructType) recordSchema {
	rec := recordSchema{file: rel, line: line, name: name}
	for _, field := range st.Fields.List {
		typeStr, isBool, nullable := describeGoFieldType(field.Type)
		for _, ident := range field.Names {
			rec.fields = append(rec.fields, recordField{name: ident.Name, typeExpr: typeStr, isBool: isBool, nullable: nullable})
		}
	}
	return rec
}

func describeGoFieldType(expr ast.Expr) (string, bool, bool) {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name, t.Name == "bool", t.Name == "error"
	case *ast.StarExpr:
		return "*" + describeGoFieldTypeName(t.X), false, true
	case *ast.SelectorExpr:
		return t.Sel.Name, false, strings.Contains(strings.ToLower(t.Sel.Name), "error")
	default:
		return "other", false, false
	}
}

func describeGoFieldTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	default:
		return "ptr"
	}
}

func inferUntypedRecordField(name string) recordField {
	toks := splitIdentifierTokens(name)
	isB := classifyLifecyclePole(toks, strings.Join(toks, "_")) != ""
	nullable := hasAnyToken(toks, errorFieldTokens) || hasAnyToken(toks, resultFieldTokens) || hasAnyToken(toks, transientTokens)
	return recordField{name: name, typeExpr: "dynamic", isBool: isB, nullable: nullable}
}

func makeRecordField(name, typeExpr string, optionalMark bool) recordField {
	t := strings.TrimSpace(typeExpr)
	low := strings.ToLower(t)
	isBool := low == "bool" || low == "boolean"
	nullable := optionalMark || isNullableTypeExpr(t, low)
	return recordField{name: name, typeExpr: t, isBool: isBool, nullable: nullable}
}

func isNullableTypeExpr(raw, low string) bool {
	if strings.Contains(raw, "?") || strings.Contains(raw, "*") || isErrorTypeExpr(raw) {
		return true
	}
	for _, tok := range []string{"null", "undefined", "none", "optional", "option<"} {
		if strings.Contains(low, tok) {
			return true
		}
	}
	return false
}

func isErrorTypeExpr(typeExpr string) bool {
	low := strings.ToLower(strings.TrimSpace(typeExpr))
	return low == "error" || strings.Contains(low, "exception") || strings.HasSuffix(low, "error")
}

func splitIdentifierTokens(name string) []string {
	var tokens []string
	var cur []rune
	runes := []rune(name)
	for i, r := range runes {
		if r == '_' || r == '-' || r == '$' {
			tokens, cur = flushTokenRunes(tokens, cur)
			continue
		}
		if isCamelBoundary(runes, i) {
			tokens, cur = flushTokenRunes(tokens, cur)
		}
		cur = append(cur, unicode.ToLower(r))
	}
	if len(cur) > 0 {
		tokens = append(tokens, strings.ToLower(string(cur)))
	}
	return tokens
}

func flushTokenRunes(tokens []string, cur []rune) ([]string, []rune) {
	if len(cur) > 0 {
		tokens = append(tokens, strings.ToLower(string(cur)))
	}
	return tokens, cur[:0]
}

func isCamelBoundary(runes []rune, i int) bool {
	if i == 0 || !unicode.IsUpper(runes[i]) {
		return false
	}
	return unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))
}

func classifyLifecyclePole(toks []string, joined string) string {
	if pole, ok := lifecyclePoleTokens[joined]; ok {
		return pole
	}
	trimmed := strings.TrimPrefix(strings.TrimPrefix(joined, "is_"), "has_")
	if pole, ok := lifecyclePoleTokens[trimmed]; ok {
		return pole
	}
	nonPrefix := toks
	if len(nonPrefix) > 0 && (nonPrefix[0] == "is" || nonPrefix[0] == "has") {
		nonPrefix = nonPrefix[1:]
	}
	if len(nonPrefix) > 2 {
		return ""
	}
	for _, t := range nonPrefix {
		if pole, ok := lifecyclePoleTokens[t]; ok {
			return pole
		}
	}
	return ""
}

func hasAnyToken(toks []string, set map[string]bool) bool {
	for _, t := range toks {
		if set[t] {
			return true
		}
	}
	return false
}

func sortStateFindings(findings []StateEntropyFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].TypeName < findings[j].TypeName
	})
}
