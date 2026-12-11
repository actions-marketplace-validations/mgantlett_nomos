package sensorsummary

import (
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// @verifies TC-TS-25
func TestScanTaxonomyJaccardClustersFlagsDuplicateSetsAndIgnoresPolymorphicSwitches(t *testing.T) {
	sources := map[string][]byte{
		"pkg/a/walk.go": []byte(`package a
var skip = map[string]bool{"node_modules": true, "vendor": true, ".venv": true, "__pycache__": true, "dist": true}
`),
		"pkg/b/scan.go": []byte(`package b
func isSkipped(dir string) bool {
	switch dir {
	case "node_modules", "vendor", ".venv", "__pycache__", "build":
		return true
	default:
		return false
	}
}
`),
		"pkg/c/filter.go": []byte(`package c
func ignore(d string) bool {
	return d == "node_modules" || d == "vendor" || d == ".venv" || d == "__pycache__"
}
`),
		"pkg/d/dispatch1.go": []byte(`package d
func run(lang string) int {
	switch lang {
	case "go":
		return 1
	case "python":
		return 2
	case "rust":
		return 3
	case "ruby":
		return 4
	default:
		return 0
	}
}
`),
		"pkg/e/dispatch2.go": []byte(`package e
func fmtLang(lang string) string {
	switch lang {
	case "go":
		return "gofmt"
	case "python":
		return "ruff"
	case "rust":
		return "rustfmt"
	case "ruby":
		return "rubocop"
	default:
		return ""
	}
}
`),
		"pkg/f/dispatch3.go": []byte(`package f
func extLang(lang string) bool {
	switch lang {
	case "go":
		return true
	case "python":
		return true
	case "rust":
		return true
	case "ruby":
		return true
	default:
		return false
	}
}
`),
	}

	clusters := ScanTaxonomyJaccardClusters(sources)
	if len(clusters) != 1 || clusters[0].FileCount != 3 {
		t.Fatalf("expected strictly 1 Jaccard taxonomy cluster across 3 files, got %+v", clusters)
	}
}

func TestNomosSubstrateZeroJaccardTaxonomyClusters(t *testing.T) {
	substrateDir, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	sources, sErr := vscope.MemoizedCorpusSourceMap(nil, substrateDir)
	if sErr != nil {
		t.Fatal(sErr)
	}
	clusters := ScanTaxonomyJaccardClusters(sources)
	for i, cl := range clusters {
		t.Logf("Cluster #%d (%d files, sample=%v):", i+1, cl.FileCount, cl.SampleTokens)
		for _, site := range cl.Sites {
			t.Logf("  - %s:%d -> %v", site.File, site.Line, site.Tokens)
		}
	}
	if len(clusters) > 0 {
		t.Fatalf("expected 0 Jaccard taxonomy duplication clusters in nomos substrate, found %d", len(clusters))
	}
}
