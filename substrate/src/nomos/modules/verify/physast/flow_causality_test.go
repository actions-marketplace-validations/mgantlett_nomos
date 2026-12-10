package physast

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// TestScanCorpusFlowCausality_All12Languages verifies unbounded I/O, transitive lock hazards, AB/BA lock cycles, and unguarded spawns across 12 languages (@verifies TC-PHYS-03).
func TestScanCorpusFlowCausality_All12Languages(t *testing.T) {
	cases := []struct {
		name     string
		sources  map[string][]byte
		wantKind string
		wantHit  bool
	}{
		{
			name: "go_unbounded_http_body_read",
			sources: map[string][]byte{
				"client.go": []byte("package client\nfunc load(resp *http.Response) ([]byte, error) {\n\treturn io.ReadAll(resp.Body)\n}\n"),
			},
			wantKind: kindUnboundedIO, wantHit: true,
		},
		{
			name: "go_transitive_blocking_under_lock",
			sources: map[string][]byte{
				"store.go": []byte("package store\nfunc sync() {\n\tmu.Lock()\n\tdefer mu.Unlock()\n\tcallRemote()\n}\nfunc callRemote() { http.Get(\"https://example.com\") }\n"),
			},
			wantKind: kindBlockingUnderLock, wantHit: true,
		},
		{
			name: "go_abba_lock_order_cycle",
			sources: map[string][]byte{
				"locks.go": []byte("package locks\nfunc first() {\n\tmuA.Lock()\n\tmuB.Lock()\n\tmuB.Unlock()\n\tmuA.Unlock()\n}\nfunc second() {\n\tmuB.Lock()\n\tmuA.Lock()\n\tmuA.Unlock()\n\tmuB.Unlock()\n}\n"),
			},
			wantKind: kindLockOrderCycle, wantHit: true,
		},
		{
			name: "go_unguarded_goroutine_panic",
			sources: map[string][]byte{
				"bg.go": []byte("package bg\nfunc launch() {\n\tgo func() {\n\t\tpanic(\"boom\")\n\t}()\n}\n"),
			},
			wantKind: kindUnguardedAsync, wantHit: true,
		},
		{
			name: "typescript_explicit_zero_timeout",
			sources: map[string][]byte{
				"api.ts": []byte("export function fetchData() {\n  return axios.get('/api', { timeout: 0 });\n}\n"),
			},
			wantKind: kindUnboundedIO, wantHit: true,
		},
		{
			name: "javascript_unguarded_async_timer",
			sources: map[string][]byte{
				"poll.js": []byte("function startPoll() {\n  setInterval(async () => {\n    await fetch('/tick');\n  }, 1000);\n}\n"),
			},
			wantKind: kindUnguardedAsync, wantHit: true,
		},
		{
			name: "svelte_explicit_zero_timeout",
			sources: map[string][]byte{
				"panel.svelte": []byte("<script lang=\"ts\">\nfunction load() {\n  return axios.get('/x', { timeout: 0 });\n}\n</script>\n<div>ok</div>\n"),
			},
			wantKind: kindUnboundedIO, wantHit: true,
		},
		{
			name: "python_requests_without_timeout",
			sources: map[string][]byte{
				"client.py": []byte("def fetch_user(url):\n    return requests.get(url)\n"),
			},
			wantKind: kindUnboundedIO, wantHit: true,
		},
		{
			name: "rust_unguarded_thread_spawn_panic",
			sources: map[string][]byte{
				"bg.rs": []byte("pub fn launch() {\n    std::thread::spawn(move || {\n        panic!(\"crash\");\n    });\n}\n"),
			},
			wantKind: kindUnguardedAsync, wantHit: true,
		},
		{
			name: "java_zero_so_timeout",
			sources: map[string][]byte{
				"Net.java": []byte("public class Net {\n  public void bind(Socket s) {\n    s.setSoTimeout(0);\n  }\n}\n"),
			},
			wantKind: kindUnboundedIO, wantHit: true,
		},
		{
			name: "csharp_async_void_without_try",
			sources: map[string][]byte{
				"Handler.cs": []byte("public class Handler {\n  public async void OnClick() {\n    await WorkAsync();\n  }\n}\n"),
			},
			wantKind: kindUnguardedAsync, wantHit: true,
		},
		{
			name: "cpp_sleep_under_lock_guard",
			sources: map[string][]byte{
				"worker.cpp": []byte("void syncWork() {\n  std::lock_guard<std::mutex> g(mu);\n  std::thread::sleep(10);\n}\n"),
			},
			wantKind: kindBlockingUnderLock, wantHit: true,
		},
		{
			name: "php_zero_curl_timeout",
			sources: map[string][]byte{
				"http.php": []byte("<?php\nfunction callApi($ch) {\n  curl_setopt($ch, CURLOPT_TIMEOUT, 0);\n}\n"),
			},
			wantKind: kindUnboundedIO, wantHit: true,
		},
		{
			name: "ruby_unguarded_thread_raise",
			sources: map[string][]byte{
				"bg.rb": []byte("def start_worker\n  Thread.new do\n    raise 'boom'\n  end\nend\n"),
			},
			wantKind: kindUnguardedAsync, wantHit: true,
		},
		{
			name: "kotlin_globalscope_launch_throw",
			sources: map[string][]byte{
				"Bg.kt": []byte("fun launch() {\n  GlobalScope.launch {\n    throw RuntimeException(\"boom\")\n  }\n}\n"),
			},
			wantKind: kindUnguardedAsync, wantHit: true,
		},
		{
			name: "clean_bounded_limit_reader_and_recovered_goroutine",
			sources: map[string][]byte{
				"clean.go": []byte("package clean\nfunc load(resp *http.Response) ([]byte, error) {\n\treturn io.ReadAll(io.LimitReader(resp.Body, 4096))\n}\nfunc bg() {\n\tgo func() {\n\t\tdefer func() { _ = recover() }()\n\t\tpanic(\"safe\")\n\t}()\n}\n"),
			},
			wantHit: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := ScanCorpusFlowCausality(tc.sources)
			if tc.wantHit && len(hits) == 0 {
				t.Fatalf("expected finding %q, got none", tc.wantKind)
			}
			if !tc.wantHit && len(hits) > 0 {
				t.Fatalf("expected clean pass, got %+v", hits)
			}
			if tc.wantHit && hits[0].Kind != tc.wantKind {
				t.Fatalf("expected kind %q, got %+v", tc.wantKind, hits)
			}
			if tc.wantHit && FormatFlowCausalityFinding(hits[0]) == "" {
				t.Fatalf("expected non-empty formatted finding")
			}
		})
	}
}

// TestScanCorpusFlowCausality_NomosSelfCorpus verifies zero false positives across live nomos/substrate Go sources.
func TestScanCorpusFlowCausality_NomosSelfCorpus(t *testing.T) {
	sources := loadNomosSelfGoSources(t)
	hits := ScanCorpusFlowCausality(sources)
	if len(hits) > 0 {
		for _, h := range hits {
			t.Logf("self-corpus flow finding: %s", FormatFlowCausalityFinding(h))
		}
		t.Fatalf("expected 0 false positives on nomos self-corpus, got %d", len(hits))
	}
}

func loadNomosSelfGoSources(t *testing.T) map[string][]byte {
	t.Helper()
	repoRoot := filepath.Join("..", "..", "..", "..", "..", "..")
	sources := make(map[string][]byte)
	err := filepath.Walk(repoRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			base := info.Name()
			if base == ".git" || base == "worktrees" || base == "node_modules" || base == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rErr := filepath.Rel(repoRoot, path)
		if rErr != nil {
			return nil
		}
		slash := filepath.ToSlash(rel)
		if polyast.IsPhysicsTestFile(slash) || !polyast.IsCodeFamilyLanguage(polyast.DetectLanguage(slash)) {
			return nil
		}
		raw, rdErr := os.ReadFile(path)
		if rdErr == nil {
			sources[slash] = raw
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk failed: %v", err)
	}
	return sources
}
