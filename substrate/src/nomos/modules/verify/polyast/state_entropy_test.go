package polyast

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScanCorpusStateEntropy_All12Languages verifies lifecycle boolean clusters, nullable outcome soup, and no suffix bypasses across 12 languages (@verifies TC-PHYS-02).
func TestScanCorpusStateEntropy_All12Languages(t *testing.T) {
	cases := []struct {
		name     string
		sources  map[string][]byte
		wantKind string
		wantHit  bool
	}{
		{
			name: "go_suffix_spoofed_options_lifecycle_cluster",
			sources: map[string][]byte{
				"job.go": []byte("package job\ntype RunnerOptions struct {\n\tIsPending bool\n\tIsRunning bool\n\tIsFailed  bool\n}\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "go_nullable_outcome_soup_config_spoof",
			sources: map[string][]byte{
				"res.go": []byte("package res\ntype FetchConfig struct {\n\tData      *string\n\tErr       error\n\tIsLoading bool\n}\n"),
			},
			wantKind: "nullable_outcome_soup", wantHit: true,
		},
		{
			name: "typescript_nullable_outcome_soup",
			sources: map[string][]byte{
				"state.ts": []byte("export interface LoadState {\n  data: string | null;\n  error: Error | null;\n  isLoading: boolean;\n}\n"),
			},
			wantKind: "nullable_outcome_soup", wantHit: true,
		},
		{
			name: "javascript_class_lifecycle_cluster",
			sources: map[string][]byte{
				"runner.js": []byte("class JobState {\n  status: string;\n  isRunning: boolean;\n  isFailed: boolean;\n}\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "svelte_script_lifecycle_cluster",
			sources: map[string][]byte{
				"view.svelte": []byte("<script lang=\"ts\">\ninterface PanelState {\n  isLoading: boolean;\n  isCompleted: boolean;\n  isFailed: boolean;\n}\n</script>\n<div>ok</div>\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "python_dataclass_lifecycle_cluster",
			sources: map[string][]byte{
				"task.py": []byte("class TaskOptions:\n    is_pending: bool = False\n    is_running: bool = False\n    is_failed: bool = False\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "rust_struct_nullable_soup",
			sources: map[string][]byte{
				"job.rs": []byte("pub struct JobResult {\n    pub data: Option<String>,\n    pub error: Option<String>,\n    pub is_loading: bool,\n}\n"),
			},
			wantKind: "nullable_outcome_soup", wantHit: true,
		},
		{
			name: "java_class_lifecycle_cluster",
			sources: map[string][]byte{
				"Job.java": []byte("public class JobState {\n  private boolean isPending;\n  private boolean isRunning;\n  private boolean isCompleted;\n}\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "csharp_class_lifecycle_cluster",
			sources: map[string][]byte{
				"Job.cs": []byte("public class JobState {\n  public bool isPending;\n  public bool isRunning;\n  public bool isFailed;\n}\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "cpp_struct_lifecycle_cluster",
			sources: map[string][]byte{
				"job.cpp": []byte("struct JobFlags {\n  bool is_pending;\n  bool is_running;\n  bool is_failed;\n};\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "php_class_lifecycle_cluster",
			sources: map[string][]byte{
				"Job.php": []byte("<?php\nclass JobState {\n  public bool $isPending;\n  public bool $isRunning;\n  public bool $isFailed;\n}\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "ruby_struct_lifecycle_cluster",
			sources: map[string][]byte{
				"job.rb": []byte("JobState = Struct.new(:is_pending, :is_running, :is_failed)\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "kotlin_data_class_lifecycle_cluster",
			sources: map[string][]byte{
				"Job.kt": []byte("data class JobState(val isPending: Boolean, val isRunning: Boolean, val isFailed: Boolean)\n"),
			},
			wantKind: "lifecycle_bool_cluster", wantHit: true,
		},
		{
			name: "clean_declarative_config_tree",
			sources: map[string][]byte{
				"cfg.go": []byte("package cfg\ntype QualityGatesConfig struct {\n\tStrictMode bool\n\tEnableTLS bool\n\tReadOnly bool\n\tVerbose bool\n\tForbidSuppressions bool\n\tPortScan bool\n}\n"),
			},
			wantHit: false,
		},
		{
			name: "clean_discriminated_tagged_union",
			sources: map[string][]byte{
				"union.go": []byte("package u\ntype Outcome struct {\n\tKind string\n\tData *string\n\tErr error\n\tIsLoading bool\n}\n"),
			},
			wantHit: false,
		},
		{
			name: "clean_orthogonal_user_toggle_flags",
			sources: map[string][]byte{
				"prefs.ts": []byte("export interface SessionCueToggleFlags {\n  waitingOnOperator: boolean;\n  hitlAndGateBlocked: boolean;\n  backgroundTasksDone: boolean;\n}\n"),
			},
			wantHit: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := ScanCorpusStateEntropy(tc.sources)
			if tc.wantHit && len(hits) == 0 {
				t.Fatalf("expected finding %q, got none", tc.wantKind)
			}
			if !tc.wantHit && len(hits) > 0 {
				t.Fatalf("expected clean pass, got %+v", hits)
			}
			if tc.wantHit && hits[0].Kind != tc.wantKind {
				t.Fatalf("expected kind %q, got %+v", tc.wantKind, hits)
			}
			if tc.wantHit && FormatStateEntropyFinding(hits[0]) == "" {
				t.Fatalf("expected non-empty formatted finding")
			}
		})
	}
}

// TestScanCorpusStateEntropy_NomosSelfCorpus verifies zero false positives across live nomos/substrate structs.
func TestScanCorpusStateEntropy_NomosSelfCorpus(t *testing.T) {
	subRoot := filepath.Join("..", "..", "..", "..", "..")
	sources := make(map[string][]byte)
	err := filepath.Walk(subRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, rErr := filepath.Rel(subRoot, path)
		if rErr != nil {
			return nil
		}
		raw, rdErr := os.ReadFile(path)
		if rdErr == nil {
			sources[filepath.ToSlash(rel)] = raw
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk failed: %v", err)
	}
	hits := ScanCorpusStateEntropy(sources)
	if len(hits) > 0 {
		for _, h := range hits {
			t.Logf("self-corpus state entropy finding: %s", FormatStateEntropyFinding(h))
		}
		t.Fatalf("expected 0 false positives on nomos self-corpus, got %d", len(hits))
	}
}
