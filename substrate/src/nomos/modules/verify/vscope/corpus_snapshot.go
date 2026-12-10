package vscope

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const maxCorpusSnapshotFileBytes = 1024 * 1024

type sourceMapEntry struct {
	sources map[string][]byte
	err     error
}

// MemoizedCorpusSourceMap walks rootDir once per VerifyContext pipeline pass and caches non-test code source bytes (@intent polyglot_ast_gate_spec.md).
func MemoizedCorpusSourceMap(ctx *VerifyContext, rootDir string) (map[string][]byte, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootDir))
	excludes := ResolveScopeExcludes(ctx, cleanRoot, cleanRoot)
	entry := memoizedKeyedValue(ctx, func(m *verifyContextMemo) map[string]sourceMapEntry { return m.sourceMapsByKey }, "corpus:"+cleanRoot, func() sourceMapEntry {
		sources, err := buildNonTestCorpusSourceMap(cleanRoot, excludes)
		return sourceMapEntry{sources: sources, err: err}
	})
	return entry.sources, entry.err
}

func buildNonTestCorpusSourceMap(cleanRoot string, excludes []string) (map[string][]byte, error) {
	sources := make(map[string][]byte)
	walkErr := workspace.WalkScope(cleanRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if path != cleanRoot && workspace.IsExcluded(path, info.IsDir(), info.Name(), excludes) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info.IsDir() {
			if path != cleanRoot && shouldSkipCorpusSnapshotDir(info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isNonTestCorpusCandidate(cleanRoot, path, info) {
			return nil
		}
		rel, rErr := filepath.Rel(cleanRoot, path)
		if rErr != nil {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr == nil {
			sources[filepath.ToSlash(rel)] = data
		}
		return nil
	})
	return sources, walkErr
}

func shouldSkipCorpusSnapshotDir(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "testdata" || lower == "fixtures" || workspace.IsTestDirName(lower) {
		return true
	}
	return workspace.IsIgnoredScanDir(name)
}

func isNonTestCorpusCandidate(cleanRoot, path string, info os.FileInfo) bool {
	if info.Size() > maxCorpusSnapshotFileBytes || (info.Mode()&os.ModeSymlink != 0) {
		return false
	}
	rel, err := filepath.Rel(cleanRoot, path)
	if err != nil {
		return false
	}
	relSlash := filepath.ToSlash(rel)
	lower := strings.ToLower(relSlash)
	if strings.HasSuffix(lower, ".min.js") || strings.HasSuffix(lower, ".min.mjs") || workspace.IsPolyglotTestPath(relSlash) || !workspace.IsCodeSourceExt(relSlash) {
		return false
	}
	return true
}
