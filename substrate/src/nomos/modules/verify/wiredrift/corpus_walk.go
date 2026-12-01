// Package wiredrift provides workspace source walking for Law 4 contract wire-boundary checks.
package wiredrift

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// VerifyCorpusWireBoundary scans root for untyped DTO escapes and phantom wire keys, scoping failures to modifiedRel when non-empty (@intent polyglot_ast_gate_spec.md #BoundaryDriftFinding).
func VerifyCorpusWireBoundary(root string, modifiedRel ...string) string {
	return VerifyCorpusWireBoundaryCached(nil, root, modifiedRel...)
}

// VerifyCorpusWireBoundaryCached scans root via MemoizedCorpusSourceMap for untyped DTO escapes and phantom wire keys.
func VerifyCorpusWireBoundaryCached(ctx *vscope.VerifyContext, root string, modifiedRel ...string) string {
	sources, err := vscope.MemoizedCorpusSourceMap(ctx, root)
	if err != nil && len(sources) == 0 {
		return ""
	}
	findings := filterFindingsByScope(ScanCorpusBoundaryWireDrift(sources), modifiedRel)
	if len(findings) == 0 {
		return ""
	}
	limit := len(findings)
	if limit > 5 {
		limit = 5
	}
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		parts = append(parts, FormatBoundaryDriftFinding(findings[i]))
	}
	return fmt.Sprintf("detected %d wire-boundary contract drift violation(s): %s", len(findings), strings.Join(parts, "; "))
}

func filterFindingsByScope(findings []BoundaryDriftFinding, modifiedRel []string) []BoundaryDriftFinding {
	if len(modifiedRel) == 0 || len(findings) == 0 {
		return findings
	}
	allowed := make(map[string]bool, len(modifiedRel))
	for _, rel := range modifiedRel {
		allowed[filepath.ToSlash(rel)] = true
	}
	var out []BoundaryDriftFinding
	for _, f := range findings {
		if allowed[filepath.ToSlash(f.File)] {
			out = append(out, f)
		}
	}
	return out
}
