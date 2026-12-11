package dynphys

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// EvaluateCWESinks scans workspace source files for ratcheted polyglot CWE security sinks.
func EvaluateCWESinks(
	ctx *vscope.VerifyContext,
	gateName string,
	walkSecurityFiles func(*vscope.VerifyContext, string) ([]string, error),
) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: gateName, ProbeID: "cwe_sinks", Law: 7, Ring: ringSyntactic}
	root := vscope.ResolveTargetRootOrDot(ctx)
	sinks, err := scanWorkspaceCWESinks(ctx, root, walkSecurityFiles)
	if err != nil {
		return nil, err
	}
	if len(sinks) > 0 {
		return spec.Fail(
			"detected "+itoaSimple(len(sinks))+" unsafe CWE code sink(s): "+strings.Join(sinks, "; "),
			"eliminate unsafe CWE code sinks using parameterized queries, canonical path confinement, and strict TLS verification (Law 7)",
		), nil
	}
	return spec.Pass("zero unsafe CWE code sinks detected"), nil
}

func scanWorkspaceCWESinks(
	ctx *vscope.VerifyContext,
	root string,
	walkSecurityFiles func(*vscope.VerifyContext, string) ([]string, error),
) ([]string, error) {
	absRoot, absErr := filepath.Abs(root)
	if absErr != nil {
		absRoot = root
	}
	excludes := vscope.ResolveScopeExcludes(ctx, absRoot, absRoot)
	var sinks []string
	if !vscope.IsBrownfieldRatchetActive(ctx) || (ctx != nil && ctx.AllFiles) || !vscope.HasGitMetadata(root) {
		files, err := walkSecurityFiles(ctx, root)
		if err != nil {
			return nil, err
		}
		for _, path := range files {
			sinks = appendCWESinkHits(ctx, root, absRoot, path, excludes, sinks)
		}
		return sinks, nil
	}
	err := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr == nil && info != nil && !info.IsDir() {
			sinks = appendCWESinkHits(ctx, root, absRoot, path, excludes, sinks)
		}
		return nil
	})
	return sinks, err
}

func appendCWESinkHits(ctx *vscope.VerifyContext, root, absRoot, path string, excludes, sinks []string) []string {
	if sensorsummary.IsIgnoredSecretFile(path) {
		return sinks
	}
	relPath := polygate.RelativeOrFullPath(root, path)
	if shouldSkipCWESinkPath(filepath.Join(absRoot, relPath), relPath, excludes) {
		return sinks
	}
	data, rErr := vscope.MemoizedReadFile(ctx, path)
	if rErr != nil {
		return sinks
	}
	for _, cwe := range sensorsummary.ScanRatchetedCWELeaks(ctx, root, path, relPath, data) {
		sinks = append(sinks, relPath+" ("+cwe+")")
	}
	return sinks
}

func shouldSkipCWESinkPath(absPath, relPath string, excludes []string) bool {
	slash := filepath.ToSlash(relPath)
	if vscope.IsExcludedPolyglotDir(slash) || workspace.IsExcluded(absPath, false, filepath.Base(absPath), excludes) {
		return true
	}
	return strings.HasSuffix(slash, ".min.js") || strings.Contains(slash, "/_app/immutable/") || strings.Contains(slash, "/sovereign-sandbox/assets/")
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
