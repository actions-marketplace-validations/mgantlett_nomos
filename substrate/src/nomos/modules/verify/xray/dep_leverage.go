// Package xray computes manifest dependency import fan-in telemetry without penalizing clean 1-package adapters.
// @intent polyglot_ast_gate_spec.md
package xray

import (
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/physast"
)

// ScanDependencyLeverage measures direct manifest dependency fan-in across non-test source files (@intent polyglot_ast_gate_spec.md #XrayDependencyLeverage).
func ScanDependencyLeverage(rootDir string, repoFiles []string) *XrayDependencyLeverage {
	absRoot, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		return nil
	}
	files := repoFiles
	if len(files) == 0 {
		files = collectNonTestPathsForLeverage(absRoot)
	}
	var items []XrayDepLeverageItem
	count := physast.ScanManifestDependencyFanIn(absRoot, files, func(eco, manifest, dep string, directFiles, impPkgs int, samples []string) {
		items = append(items, XrayDepLeverageItem{
			Ecosystem:         eco,
			Manifest:          manifest,
			Dependency:        dep,
			DirectImportFiles: directFiles,
			ImportingPackages: impPkgs,
			SampleImporters:   samples,
		})
	})
	if count == 0 {
		return nil
	}
	rep := &XrayDependencyLeverage{TotalDirectDeps: len(items), Items: items}
	for _, it := range items {
		if it.DirectImportFiles == 0 {
			rep.ZeroImportDeps++
		} else if it.ImportingPackages == 1 {
			rep.SingleSiteDeps++
		}
	}
	return rep
}

func collectNonTestPathsForLeverage(absRoot string) []string {
	cands, err := collectRepositoryCandidates(absRoot, nil)
	if err != nil {
		return nil
	}
	var out []string
	for _, c := range cands {
		out = append(out, c.relSlash)
	}
	return out
}
