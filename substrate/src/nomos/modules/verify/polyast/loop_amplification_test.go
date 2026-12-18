package polyast

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScanCorpusLoopAmplifications_All12Languages verifies direct, transitive, and O(N^2) loop amplification detection across all 12 languages (@verifies TC-PHYS-01).
func TestScanCorpusLoopAmplifications_All12Languages(t *testing.T) {
	cases := []struct {
		name     string
		sources  map[string][]byte
		wantKind string
		wantHit  bool
	}{
		{
			name: "go_transitive_2hop_sql",
			sources: map[string][]byte{
				"svc.go": []byte("package svc\nfunc syncUsers(ids []string) {\n\tfor _, id := range ids {\n\t\tloadAccount(id)\n\t}\n}\nfunc loadAccount(id string) { queryAccount(id) }\nfunc queryAccount(id string) { db.QueryRow(\"SELECT 1\", id) }\n"),
			},
			wantKind: "transitive_sql_in_loop", wantHit: true,
		},
		{
			name: "typescript_nested_linear_lookup",
			sources: map[string][]byte{
				"match.ts": []byte("export function matchUsers(a: string[], b: string[]): string[] {\n  return a.filter((x) => b.includes(x));\n}\n"),
			},
			wantKind: "quadratic_nested_scan", wantHit: true,
		},
		{
			name: "javascript_direct_fetch_in_loop",
			sources: map[string][]byte{
				"sync.js": []byte("function syncAll(urls) {\n  for (const u of urls) {\n    fetch(u);\n  }\n}\n"),
			},
			wantKind: "http_in_loop", wantHit: true,
		},
		{
			name: "svelte_direct_regex_in_loop",
			sources: map[string][]byte{
				"list.svelte": []byte("<script lang=\"ts\">\nfunction filterRows(rows: string[]) {\n  for (const r of rows) {\n    const re = new RegExp(r);\n  }\n}\n</script>\n<div>ok</div>\n"),
			},
			wantKind: "regex_in_loop", wantHit: true,
		},
		{
			name: "python_transitive_http",
			sources: map[string][]byte{
				"worker.py": []byte("def process_all(items):\n    for item in items:\n        fetch_one(item)\n\ndef fetch_one(item):\n    return requests.get(item)\n"),
			},
			wantKind: "transitive_http_in_loop", wantHit: true,
		},
		{
			name: "rust_regex_in_loop",
			sources: map[string][]byte{
				"scan.rs": []byte("pub fn scan(items: &[&str]) {\n    for s in items {\n        let _ = Regex::new(s);\n    }\n}\n"),
			},
			wantKind: "regex_in_loop", wantHit: true,
		},
		{
			name: "java_pattern_compile_in_loop",
			sources: map[string][]byte{
				"Scanner.java": []byte("public class Scanner {\n  public void run(String[] xs) {\n    for (String x : xs) {\n      Pattern.compile(x);\n    }\n  }\n}\n"),
			},
			wantKind: "regex_in_loop", wantHit: true,
		},
		{
			name: "csharp_regex_in_foreach",
			sources: map[string][]byte{
				"Worker.cs": []byte("public class Worker {\n  public void Run(string[] xs) {\n    foreach (var x in xs) {\n      new Regex(x);\n    }\n  }\n}\n"),
			},
			wantKind: "regex_in_loop", wantHit: true,
		},
		{
			name: "cpp_linear_contains_in_loop",
			sources: map[string][]byte{
				"filter.cpp": []byte("void filterItems(Vec a, Vec b) {\n  for (int i = 0; i < 10; i++) {\n    if (b.contains(i)) { return; }\n  }\n}\n"),
			},
			wantKind: "quadratic_nested_scan", wantHit: true,
		},
		{
			name: "php_sql_in_foreach",
			sources: map[string][]byte{
				"repo.php": []byte("<?php\nfunction loadAll($pdo, $ids) {\n  foreach ($ids as $id) {\n    $pdo->query($id);\n  }\n}\n"),
			},
			wantKind: "sql_in_loop", wantHit: true,
		},
		{
			name: "ruby_http_in_each",
			sources: map[string][]byte{
				"sync.rb": []byte("def sync_all(urls)\n  urls.each do |u|\n    Net::HTTP.get(u)\n  end\nend\n"),
			},
			wantKind: "http_in_loop", wantHit: true,
		},
		{
			name: "kotlin_regex_in_loop",
			sources: map[string][]byte{
				"Filter.kt": []byte("fun filterAll(xs: List<String>) {\n  for (x in xs) {\n    Pattern.compile(x)\n  }\n}\n"),
			},
			wantKind: "regex_in_loop", wantHit: true,
		},
		{
			name: "clean_hoisted_regex_and_batched_query",
			sources: map[string][]byte{
				"clean.go": []byte("package clean\nvar re = regexp.MustCompile(\"a+\")\nfunc run(items []string) {\n\trows := db.Query(\"SELECT id FROM t\")\n\tfor _, item := range items {\n\t\t_ = re.MatchString(item)\n\t}\n\t_ = rows\n}\n"),
			},
			wantHit: false,
		},
		{
			name: "clean_js_ts_string_and_buffer_scans",
			sources: map[string][]byte{
				"parse.ts": []byte("export function parse(lowerPath: string, keywords: string[], raw: string, pngBuf: Buffer): boolean {\n  for (const kw of keywords) {\n    if (lowerPath.includes(kw)) return true;\n  }\n  for (const line of raw.split('\\n')) {\n    if (line.indexOf(':') > 0) return true;\n  }\n  let offset = 8;\n  while (offset < pngBuf.length) {\n    const data = pngBuf.subarray(offset, offset + 4);\n    if (data.indexOf(0) > 0) return true;\n    offset += 4;\n  }\n  return false;\n}\n"),
			},
			wantHit: false,
		},
		{
			name: "clean_go_url_query_and_daemon_retry_loops",
			sources: map[string][]byte{
				"poller.go": []byte("package poller\nfunc parseURLs(urls []*URL) {\n\tfor _, u := range urls {\n\t\t_ = u.Query().Get(\"src\")\n\t}\n}\nfunc runDaemon(ticker *Ticker) {\n\tfor {\n\t\tselect {\n\t\tcase <-ticker.C:\n\t\t\thttp.Get(\"http://127.0.0.1/health\")\n\t\t}\n\t}\n}\nfunc fetchWithRetry(u string) {\n\tfor attempt := 0; attempt < 3; attempt++ {\n\t\thttp.Get(u)\n\t}\n}\n"),
			},
			wantHit: false,
		},
		{
			name: "clean_go_async_fanout_deadline_turns_and_cidr",
			sources: map[string][]byte{
				"fanout.go": []byte("package fanout\nfunc probeAll(urls []string, nets []*net.IPNet, rawIP string, turns []string, deadline time.Time) bool {\n\tfor _, u := range urls {\n\t\tgo func(target string) {\n\t\t\tfetchOne(target)\n\t\t}(u)\n\t\tgo fetchOne(u)\n\t}\n\tfor time.Now().Before(deadline) {\n\t\thttp.Get(\"http://127.0.0.1/health\")\n\t}\n\tfor _, turn := range turns {\n\t\tfetchOne(turn)\n\t}\n\tip := net.ParseIP(rawIP)\n\tfor _, n := range nets {\n\t\tif n.Contains(ip) {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}\nfunc fetchOne(u string) { http.Get(u) }\n"),
			},
			wantHit: false,
		},
		{
			name: "clean_ts_promise_all_fanout",
			sources: map[string][]byte{
				"fanout.ts": []byte("export async function fetchAll(urls: string[]): Promise<Response[]> {\n  return Promise.all(\n    urls.map(async (u) => {\n      return fetch(u);\n    })\n  );\n}\nexport async function raceAll(urls: string[]): Promise<Response> {\n  return Promise.any(urls.map((u) => fetch(u)));\n}\n"),
			},
			wantHit: false,
		},
		{
			name: "ts_promise_all_still_flags_quadratic_lookup",
			sources: map[string][]byte{
				"quad.ts": []byte("export async function bad(xs: string[], ys: string[]): Promise<boolean[]> {\n  return Promise.all(xs.map((x) => ys.includes(x)));\n}\n"),
			},
			wantKind: "quadratic_nested_scan", wantHit: true,
		},
		{
			name: "clean_rust_oncelock_regex_called_in_loop",
			sources: map[string][]byte{
				"src/size.rs": []byte("static RE: OnceLock<Regex> = OnceLock::new();\nfn parse_opt(s: &str) -> bool {\n    let re = RE.get_or_init(|| Regex::new(r\"^\\d+$\").unwrap());\n    re.is_match(s)\n}\nfn scan(items: &[&str]) {\n    for s in items {\n        let _ = parse_opt(s);\n    }\n}\n"),
			},
			wantHit: false,
		},
		{
			name: "clean_python_str_find_and_rust_cursor_find_in_loop",
			sources: map[string][]byte{
				"urlparse.py": []byte("def check(items):\n    for key, value in items.items():\n        idx = value.find(\"\\n\")\n        if idx >= 0:\n            return idx\n    return -1\n"),
				"fmt.rs":      []byte("fn parse(fmt: &str) {\n    let mut rem = fmt;\n    while let Some(m) = ac.find(rem) {\n        rem = &rem[m.end()..];\n    }\n}\n"),
			},
			wantHit: false,
		},
		{
			name: "js_and_rust_collection_predicate_find_still_flagged",
			sources: map[string][]byte{
				"lookup.ts": []byte("export function matchAll(ids: string[], users: Array<{ id: string }>) {\n  for (const id of ids) {\n    users.find((u) => u.id === id);\n  }\n}\n"),
			},
			wantKind: "quadratic_nested_scan", wantHit: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := ScanCorpusLoopAmplifications(tc.sources)
			if tc.wantHit && len(hits) == 0 {
				t.Fatalf("expected finding %q, got none", tc.wantKind)
			}
			if !tc.wantHit && len(hits) > 0 {
				t.Fatalf("expected clean pass, got %+v", hits)
			}
			if tc.wantHit && hits[0].Kind != tc.wantKind {
				t.Fatalf("expected kind %q, got %+v", tc.wantKind, hits)
			}
			if tc.wantHit && FormatLoopAmplificationFinding(hits[0]) == "" {
				t.Fatalf("expected non-empty formatted finding")
			}
		})
	}
}

// TestScanCorpusLoopAmplifications_NomosSelfCorpus checks live nomos/substrate sources for false positives.
func TestScanCorpusLoopAmplifications_NomosSelfCorpus(t *testing.T) {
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
	hits := ScanCorpusLoopAmplifications(sources)
	if len(hits) > 0 {
		for _, h := range hits {
			t.Logf("self-corpus loop finding: %s", FormatLoopAmplificationFinding(h))
		}
		t.Fatalf("expected 0 false positives on nomos self-corpus, got %d", len(hits))
	}
}
