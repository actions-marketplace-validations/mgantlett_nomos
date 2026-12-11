package interproc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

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

type indexJob struct {
	rel  string
	lang string
	raw  string
}

func indexSingleSourceFile(job indexJob) (*IndexedFile, bool) {
	f := buildIndexedFile(job.rel, job.lang, job.raw)
	if polyast.IsPhysicsTestFile(f.Path) {
		return f, true
	}
	if f.GoAST != nil {
		indexGoFileFuncs(f)
	} else {
		indexPolyglotFileFuncs(f)
	}
	return f, false
}

// BuildCorpusIndex parses all 12-language sources once into a shared inter-procedural index.
func BuildCorpusIndex(sources map[string][]byte) *CorpusIndex {
	idx := &CorpusIndex{
		FuncsByID:   make(map[string]*FuncNode),
		FuncsByName: make(map[string][]*FuncNode),
	}
	var jobs []indexJob
	for _, rel := range polyast.SortedSourceKeys(sources) {
		if lang := polyast.DetectLanguage(rel); polyast.IsCodeFamilyLanguage(lang) {
			jobs = append(jobs, indexJob{rel: rel, lang: lang, raw: string(sources[rel])})
		}
	}
	if len(jobs) == 0 {
		return idx
	}
	parsed := make([]*IndexedFile, len(jobs))
	isTest := make([]bool, len(jobs))
	workers := min(max(runtime.GOMAXPROCS(0), 1), 12, len(jobs))
	if workers <= 1 {
		for i, job := range jobs {
			parsed[i], isTest[i] = indexSingleSourceFile(job)
		}
	} else {
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := range workers {
			go func(start int) {
				defer wg.Done()
				for i := start; i < len(jobs); i += workers {
					parsed[i], isTest[i] = indexSingleSourceFile(jobs[i])
				}
			}(w)
		}
		wg.Wait()
	}
	for i, f := range parsed {
		if isTest[i] {
			idx.TestFiles = append(idx.TestFiles, f)
			continue
		}
		for _, fn := range f.Funcs {
			idx.FuncsByID[fn.ID] = fn
			idx.FuncsByName[fn.Name] = append(idx.FuncsByName[fn.Name], fn)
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

func appendFileFuncNode(fn *FuncNode, f *IndexedFile) {
	f.Funcs = append(f.Funcs, fn)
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
