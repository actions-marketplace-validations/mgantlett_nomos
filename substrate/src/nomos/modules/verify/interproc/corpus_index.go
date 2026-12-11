package interproc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// IndexedFile holds pre-parsed source representations shared across all 6 inter-procedural probes.
type IndexedFile struct {
	Path     string
	Lang     string
	Raw      string
	Stripped string
	RawLines []string
	Lines    []string
	GoAST    *ast.File
	GoFset   *token.FileSet
	Funcs    []*FuncNode
}

// CallSite records a single call expression inside a function, with loop and lock context.
type CallSite struct {
	Line       int
	Callee     string
	Qualifier  string
	IsSelector bool
	InLoop     bool
	InFanOut   bool
	InPollLoop bool
	HeldLocks  []string
}

// LockEdge records acquiring Target while Held is already locked.
type LockEdge struct {
	Line   int
	Held   string
	Target string
}

// FuncNode models an indexed function across any of the 12 supported languages.
type FuncNode struct {
	ID            string
	Name          string
	File          string
	Lang          string
	StartLine     int
	EndLine       int
	HasReceiver   bool
	ReceiverType  string
	DirectEffects EffectMask
	DirectLocks   []string
	Calls         []CallSite
	LockEdges     []LockEdge
	GoDecl        *ast.FuncDecl
}

// CorpusIndex stores the single-pass parsed representation of an entire repository corpus.
type CorpusIndex struct {
	Files       []*IndexedFile
	TestFiles   []*IndexedFile
	FuncsByID   map[string]*FuncNode
	FuncsByName map[string][]*FuncNode
}

var callSkipTokens = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "return": true, "catch": true,
	"func": true, "function": true, "def": true, "fn": true, "fun": true, "new": true,
	"make": true, "len": true, "cap": true, "append": true, "delete": true, "copy": true,
	"close": true, "panic": true, "recover": true, "error": true, "string": true, "int": true,
	"fmt": true, "log": true, "print": true, "println": true, "console": true, "require": true,
}

// BuildCorpusIndex parses all 12-language sources once into a shared inter-procedural index.
func BuildCorpusIndex(sources map[string][]byte) *CorpusIndex {
	idx := &CorpusIndex{
		FuncsByID:   make(map[string]*FuncNode),
		FuncsByName: make(map[string][]*FuncNode),
	}
	for _, rel := range polyast.SortedSourceKeys(sources) {
		lang := polyast.DetectLanguage(rel)
		if !polyast.IsCodeFamilyLanguage(lang) {
			continue
		}
		f := buildIndexedFile(rel, lang, string(sources[rel]))
		if polyast.IsPhysicsTestFile(f.Path) {
			idx.TestFiles = append(idx.TestFiles, f)
			continue
		}
		if f.GoAST != nil {
			indexGoFileFuncs(f, idx)
		} else {
			indexPolyglotFileFuncs(f, idx)
		}
		idx.Files = append(idx.Files, f)
	}
	return idx
}

func buildIndexedFile(rel, lang, raw string) *IndexedFile {
	stripped := polyast.StripSourceForPhysics(lang, raw)
	f := &IndexedFile{
		Path:     filepath.ToSlash(filepath.Clean(rel)),
		Lang:     lang,
		Raw:      raw,
		Stripped: stripped,
		RawLines: strings.Split(raw, "\n"),
		Lines:    strings.Split(stripped, "\n"),
	}
	if lang == "go" {
		fset := token.NewFileSet()
		if parsed, err := parser.ParseFile(fset, f.Path, raw, parser.ParseComments); err == nil {
			f.GoAST = parsed
			f.GoFset = fset
		}
	}
	return f
}

func registerFuncNode(fn *FuncNode, f *IndexedFile, idx *CorpusIndex) {
	f.Funcs = append(f.Funcs, fn)
	idx.FuncsByID[fn.ID] = fn
	idx.FuncsByName[fn.Name] = append(idx.FuncsByName[fn.Name], fn)
}

func appendUniqueLock(locks []string, name string) []string {
	for _, existing := range locks {
		if existing == name {
			return locks
		}
	}
	return append(locks, name)
}

func removeLockName(locks []string, name string) []string {
	out := locks[:0]
	for _, existing := range locks {
		if existing != name {
			out = append(out, existing)
		}
	}
	return out
}
