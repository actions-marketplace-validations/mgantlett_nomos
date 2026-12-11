package interproc

import "testing"

func TestTwelveLanguageInterprocParity(t *testing.T) {
	cases := []struct {
		name    string
		sources map[string][]byte
		check   func(SuiteReport) bool
	}{
		{
			name: "typescript_retry_storm",
			sources: map[string][]byte{
				"src/api.ts": []byte("export async function fetchAll(url: string) {\n  for (let attempt = 0; attempt < 5; attempt++) {\n    const r = await fetch(url);\n    if (r.ok) return r;\n  }\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.RetryIdempotency) == 1 },
		},
		{
			name: "javascript_transitive_loop_io",
			sources: map[string][]byte{
				"src/db.js": []byte("function runFetch(u) { return fetch(u); }\nfunction loadOne(u) { return runFetch(u); }\nfunction loadAll(urls) {\n  for (const u of urls) {\n    loadOne(u);\n  }\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.CallEffects) == 1 },
		},
		{
			name: "python_open_leak",
			sources: map[string][]byte{
				"app/io.py": []byte("def read_cfg(path):\n    f = open(path)\n    return f.read()\n"),
			},
			check: func(r SuiteReport) bool { return len(r.ResourceLeaks) == 1 },
		},
		{
			name: "python_fastapi_to_ts_wire_drift",
			sources: map[string][]byte{
				"api/routes.py": []byte("class StatusDTO(BaseModel):\n    healthy: bool\n@app.get('/api/health', response_model=StatusDTO)\ndef health():\n    return StatusDTO(healthy=True)\n"),
				"web/client.ts": []byte("export async function ping() {\n  const res = await fetch('/api/health');\n  const body = await res.json();\n  return body.is_healthy;\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.WireConservation) == 1 },
		},
		{
			name: "rust_closure_static_mut_race",
			sources: map[string][]byte{
				"src/worker.rs": []byte("pub fn start() {\n    static mut COUNTER: i32 = 0;\n    tokio::spawn(async { unsafe { COUNTER += 1; } });\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.ClosureRaces) == 1 },
		},
		{
			name: "java_handle_leak",
			sources: map[string][]byte{
				"src/Loader.java": []byte("public class Loader {\n  public String read(String p) {\n    FileInputStream fis = new FileInputStream(p);\n    return p;\n  }\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.ResourceLeaks) == 1 },
		},
		{
			name: "csharp_handle_leak",
			sources: map[string][]byte{
				"src/Repo.cs": []byte("public class Repo {\n  public void Query(string cs) {\n    var conn = new SqlConnection(cs);\n  }\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.ResourceLeaks) == 1 },
		},
		{
			name: "php_fopen_leak",
			sources: map[string][]byte{
				"src/io.php": []byte("function read_file($p) {\n  $fh = fopen($p, 'r');\n  return true;\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.ResourceLeaks) == 1 },
		},
		{
			name: "c_fopen_leak",
			sources: map[string][]byte{
				"src/io.c": []byte("int load_cfg(const char* p) {\n  FILE* fp = fopen(p, \"r\");\n  return fp != 0;\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.ResourceLeaks) == 1 },
		},
		{
			name: "ruby_mock_echo_oracle",
			sources: map[string][]byte{
				"spec/user_spec.rb": []byte("def test_echo()\n  allow(svc).to receive(:get).and_return(1)\n  return 1\nend\n"),
			},
			check: func(r SuiteReport) bool { return len(r.TestOracleSignals) == 1 },
		},
		{
			name: "kotlin_retry_storm",
			sources: map[string][]byte{
				"src/Client.kt": []byte("fun pull(url: String) {\n  for (attempt in 1..4) {\n    fetch(url)\n  }\n}\n"),
			},
			check: func(r SuiteReport) bool { return len(r.RetryIdempotency) == 1 },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := ScanAll(tc.sources)
			if !tc.check(rep) {
				t.Fatalf("%s failed: %+v", tc.name, rep)
			}
		})
	}
}
