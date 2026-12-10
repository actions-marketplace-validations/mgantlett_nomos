package physast

import (
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
)

// TestScanCorpusErrorConservation_All12Languages verifies causal error preservation and auxiliary bulkhead exits across 12 languages (@verifies TC-PHYS-04).
func TestScanCorpusErrorConservation_All12Languages(t *testing.T) {
	bulkheadRules := []config.ArchitectureBoundaryRule{{Name: "plugin-bulkhead", From: "plugins/**", Bulkhead: true}}
	cases := []struct {
		name     string
		sources  map[string][]byte
		rules    []config.ArchitectureBoundaryRule
		wantKind string
		wantHit  bool
	}{
		{
			name: "go_static_error_drops_cause",
			sources: map[string][]byte{
				"svc.go": []byte("package svc\nimport \"errors\"\nfunc load() error {\n\tif err := open(); err != nil {\n\t\treturn errors.New(\"open failed\")\n\t}\n\treturn nil\n}\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "go_err_to_bool_collapse",
			sources: map[string][]byte{
				"svc.go": []byte("package svc\nfunc ApplyPatch() bool {\n\tif err := run(); err != nil {\n\t\treturn false\n\t}\n\treturn true\n}\n"),
			},
			wantKind: kindErrToBool, wantHit: true,
		},
		{
			name: "go_explicit_bulkhead_os_exit",
			sources: map[string][]byte{
				"plugins/metrics/emit.go": []byte("package metrics\nimport \"os\"\nfunc emit() { os.Exit(1) }\n"),
			},
			rules: bulkheadRules, wantKind: kindLeafProcessExit, wantHit: true,
		},
		{
			name: "typescript_rethrow_drops_cause",
			sources: map[string][]byte{
				"svc.ts": []byte("export function loadData() {\n  try {\n    work();\n  } catch (err) {\n    throw new Error('failed');\n  }\n}\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "javascript_catch_returns_false",
			sources: map[string][]byte{
				"svc.js": []byte("function saveRecord() {\n  try {\n    write();\n  } catch (err) {\n    return false;\n  }\n}\n"),
			},
			wantKind: kindErrToBool, wantHit: true,
		},
		{
			name: "svelte_catch_drops_cause",
			sources: map[string][]byte{
				"form.svelte": []byte("<script lang=\"ts\">\nfunction submitForm() {\n  try {\n    send();\n  } catch (err) {\n    throw new Error('submit failed');\n  }\n}\n</script>\n<div>ok</div>\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "python_raise_without_from_err",
			sources: map[string][]byte{
				"svc.py": []byte("def save_item():\n    try:\n        write()\n    except OSError as err:\n        raise RuntimeError('failed')\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "rust_map_err_discards_cause",
			sources: map[string][]byte{
				"svc.rs": []byte("pub fn load() -> Result<i32, &'static str> {\n    parse().map_err(|_| \"bad\")\n}\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "java_catch_rethrow_drops_cause",
			sources: map[string][]byte{
				"Svc.java": []byte("public class Svc {\n  public void run() {\n    try {\n      work();\n    } catch (Exception e) {\n      throw new RuntimeException(\"failed\");\n    }\n  }\n}\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "csharp_stack_reset_throw_ex",
			sources: map[string][]byte{
				"Svc.cs": []byte("public class Svc {\n  public void Run() {\n    try {\n      Work();\n    } catch (Exception ex) {\n      throw ex;\n    }\n  }\n}\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "cpp_catch_returns_false",
			sources: map[string][]byte{
				"svc.cpp": []byte("bool saveData() {\n  try {\n    write();\n  } catch (const std::exception& e) {\n    return false;\n  }\n  return true;\n}\n"),
			},
			wantKind: kindErrToBool, wantHit: true,
		},
		{
			name: "php_catch_rethrow_drops_prev",
			sources: map[string][]byte{
				"Svc.php": []byte("<?php\nfunction saveItem() {\n  try {\n    write();\n  } catch (Throwable $e) {\n    throw new RuntimeException('fail');\n  }\n}\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "ruby_rescue_returns_false",
			sources: map[string][]byte{
				"svc.rb": []byte("def save_item\n  write\nrescue => err\n  return false\nend\n"),
			},
			wantKind: kindErrToBool, wantHit: true,
		},
		{
			name: "kotlin_catch_drops_cause",
			sources: map[string][]byte{
				"Svc.kt": []byte("fun saveItem() {\n  try {\n    write()\n  } catch (e: Exception) {\n    throw RuntimeException(\"failed\")\n  }\n}\n"),
			},
			wantKind: kindErrorContextDrop, wantHit: true,
		},
		{
			name: "clean_wrapped_go_error_and_predicate",
			sources: map[string][]byte{
				"clean.go": []byte("package clean\nimport \"fmt\"\nfunc load() error {\n\tif err := open(); err != nil {\n\t\treturn fmt.Errorf(\"load failed: %w\", err)\n\t}\n\treturn nil\n}\nfunc isValid() bool {\n\tif err := check(); err != nil {\n\t\treturn false\n\t}\n\treturn true\n}\n"),
			},
			wantHit: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := ScanCorpusErrorConservation(tc.sources, tc.rules)
			if tc.wantHit && len(hits) == 0 {
				t.Fatalf("expected finding %q, got none", tc.wantKind)
			}
			if !tc.wantHit && len(hits) > 0 {
				t.Fatalf("expected clean pass, got %+v", hits)
			}
			if tc.wantHit && hits[0].Kind != tc.wantKind {
				t.Fatalf("expected kind %q, got %+v", tc.wantKind, hits)
			}
			if tc.wantHit && FormatErrorConservationFinding(hits[0]) == "" {
				t.Fatalf("expected non-empty formatted finding")
			}
		})
	}
}

// TestScanCorpusErrorConservation_NomosSelfCorpus verifies zero false positives across live nomos/substrate Go sources.
func TestScanCorpusErrorConservation_NomosSelfCorpus(t *testing.T) {
	sources := loadNomosSelfGoSources(t)
	hits := ScanCorpusErrorConservation(sources, nil)
	if len(hits) > 0 {
		for _, h := range hits {
			t.Logf("self-corpus error conservation finding: %s", FormatErrorConservationFinding(h))
		}
		t.Fatalf("expected 0 false positives on nomos self-corpus, got %d", len(hits))
	}
}
