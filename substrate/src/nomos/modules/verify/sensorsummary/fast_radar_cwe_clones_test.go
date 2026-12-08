package sensorsummary

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func TestDetectPolyglotCWESinks_AndFastRadarCloneHint(t *testing.T) {
	// 1. CWE-89 Python dynamic SQLi at execute sink
	vulnSQL := []byte("def search_users(conn, dept, sort_col):\n    q = f\"SELECT username FROM users WHERE dept = '{dept}' ORDER BY {sort_col}\"\n    return conn.execute(q).fetchall()\n")
	if hits := DetectPolyglotCWESinks("repo/users.py", vulnSQL); len(hits) == 0 || !strings.Contains(hits[0], "CWE-89") {
		t.Fatalf("expected CWE-89 breach, got: %v", hits)
	}

	// Safe parameterized + allowlisted SQL passes cleanly, and SQL transpiler without execute() passes cleanly
	safeSQL := []byte("ALLOWED = {'username': 'username'}\ndef search_users(conn, dept, sort_col):\n    col = ALLOWED.get(sort_col, 'username')\n    return conn.execute(f'SELECT username FROM users WHERE dept = ? ORDER BY {col}', (dept,)).fetchall()\n")
	if hits := DetectPolyglotCWESinks("repo/users.py", safeSQL); len(hits) != 0 {
		t.Fatalf("expected safe SQL to pass, got: %v", hits)
	}
	transpilerSQL := []byte("def render_sql(table, expr):\n    return f'SELECT {expr} FROM {table} WHERE id = {expr}'\n")
	if hits := DetectPolyglotCWESinks("sqlglot/generator.py", transpilerSQL); len(hits) != 0 {
		t.Fatalf("expected non-executing SQL string transpiler to pass, got: %v", hits)
	}
	sqliteStrftimeSQL := []byte("package storage\nimport \"database/sql\"\nfunc save(db *sql.DB, id string) error {\n\t_, err := db.Exec(`INSERT INTO leases (id, issued_at) VALUES (?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))`, id)\n\treturn err\n}\n")
	if hits := DetectPolyglotCWESinks("substrate/src/nomos/core/storage/leases.go", sqliteStrftimeSQL); len(hits) != 0 {
		t.Fatalf("expected parameterized SQLite strftime VALUES clause to pass, got: %v", hits)
	}
	pyPercentInterpSQL := []byte("def insert_user(conn, name):\n    q = \"INSERT INTO users VALUES ('%s')\" % (name,)\n    conn.execute(q)\n")
	if hits := DetectPolyglotCWESinks("repo/users.py", pyPercentInterpSQL); len(hits) == 0 || !strings.Contains(hits[0], "CWE-89") {
		t.Fatalf("expected Python %%-interpolated VALUES SQLi to trigger CWE-89, got: %v", hits)
	}

	// 2. CWE-22 unconfined path traversal vs confined relative_to
	vulnPath := []byte("from pathlib import Path\ndef read_tenant(base_dir, rel):\n    return (Path(base_dir) / rel).read_text()\n")
	if hits := DetectPolyglotCWESinks("storage/reports.py", vulnPath); len(hits) == 0 || !strings.Contains(hits[0], "CWE-22") {
		t.Fatalf("expected CWE-22 breach, got: %v", hits)
	}
	safePath := []byte("from pathlib import Path\ndef read_tenant(base_dir, rel):\n    b = Path(base_dir).resolve()\n    p = (b / rel).resolve()\n    p.relative_to(b)\n    return p.read_text()\n")
	if hits := DetectPolyglotCWESinks("storage/reports.py", safePath); len(hits) != 0 {
		t.Fatalf("expected confined path reader to pass, got: %v", hits)
	}

	// 3. Intra-package Type-2 clone + Go interface peer hint in EvaluateFastFileRadar
	dir := t.TempDir()
	fnBody := "package mux\n\ntype Router interface { Get(p string) }\n\nfunc MethodA(x int) int {\n\ts := 0\n\tfor i := 0; i < x; i++ {\n\t\tif i%2 == 0 {\n\t\t\ts += i\n\t\t} else {\n\t\t\ts -= 1\n\t\t}\n\t\tif s > 10 {\n\t\t\ts /= 2\n\t\t}\n\t\tif s < -5 {\n\t\t\ts = 0\n\t\t}\n\t\ts += 1\n\t}\n\treturn s\n}\n"
	dupBody := strings.ReplaceAll(fnBody, "MethodA", "MethodB")
	dupBody = strings.ReplaceAll(dupBody, "type Router interface { Get(p string) }\n\n", "")
	fA := filepath.Join(dir, "mux.go")
	fB := filepath.Join(dir, "tree.go")
	if err := os.WriteFile(fA, []byte(fnBody), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fB, []byte(dupBody), 0644); err != nil {
		t.Fatal(err)
	}
	res, err := EvaluateFastFileRadar(dir, fB)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(res.Breaches, "\n")
	if !strings.Contains(joined, "CloneGate") {
		t.Fatalf("expected intra-package Type-2 clone breach in FastFileRadar, got: %v", res.Breaches)
	}
	hint := ComputeFirstEditCoChangeHint(dir, "tree.go")
	if !strings.Contains(hint, "mux.go") {
		t.Fatalf("expected Go interface peer hint naming mux.go, got: %q", hint)
	}
}

func TestFormatRatchetedBreachWithRecipe_AndCWERecipes(t *testing.T) {
	locMsg := formatRatchetedBreachWithRecipe("mux.go", "file LOC", 928, 925, 925)
	if !strings.Contains(locMsg, "1-TURN RECIPE") || !strings.Contains(locMsg, "sibling file") {
		t.Fatalf("expected sibling-file recipe on above-ceiling file LOC breach, got: %q", locMsg)
	}
	fnMsg := formatRatchetedBreachWithRecipe("mux.go", "func routeHTTP LOC", 70, 65, 65)
	if !strings.Contains(fnMsg, "1-TURN RECIPE") {
		t.Fatalf("expected function extraction recipe on ratcheted func breach, got: %q", fnMsg)
	}
	cweHits := DetectPolyglotCWESinks("storage/reports.py", []byte("from pathlib import Path\ndef r(base_dir, rel):\n    return (Path(base_dir)/rel).read_text()\n"))
	if len(cweHits) == 0 || !strings.Contains(cweHits[0], "1-TURN RECIPE") {
		t.Fatalf("expected 1-turn CWE-22 recipe, got: %v", cweHits)
	}
}

// @verifies TC-TS-14
func TestDetectCWE22PathSink_PrecisionAndLanguageRecipes(t *testing.T) {
	cases := []struct {
		name       string
		relFile    string
		src        string
		wantBreach bool
		wantSubstr string
	}{
		{
			name:       "go_dynamic_join_breach_emits_go_recipe",
			relFile:    "pkg/store/reader.go",
			src:        "package store\nimport (\"os\"; \"path/filepath\")\nfunc ReadItem(baseDir, relPath string) ([]byte, error) {\n\treturn os.ReadFile(filepath.Join(baseDir, relPath))\n}\n",
			wantBreach: true,
			wantSubstr: "filepath.Rel(absBase, absTarget)",
		},
		{
			name:       "ts_dynamic_join_breach_emits_js_recipe",
			relFile:    "src/store/reader.ts",
			src:        "import fs from 'fs'; import path from 'path';\nexport function readItem(baseDir: string, rel: string) {\n  return fs.readFileSync(path.join(baseDir, rel), 'utf8');\n}\n",
			wantBreach: true,
			wantSubstr: "path.relative(root, target)",
		},
		{
			name:       "go_constant_subpath_passes_cleanly",
			relFile:    "substrate/cli/hooks.go",
			src:        "package cli\nimport (\"os\"; \"path/filepath\")\nconst claudeDirToken = \".claude\"\nfunc load(baseDir string) ([]byte, error) {\n\tp := filepath.Join(baseDir, claudeDirToken, \"settings.json\")\n\treturn os.ReadFile(p)\n}\n",
			wantBreach: false,
		},
		{
			name:       "go_filepath_separator_confinement_passes",
			relFile:    "pkg/store/safe.go",
			src:        "package store\nimport (\"os\"; \"path/filepath\"; \"strings\")\nfunc ReadSafe(baseDir, rel string) ([]byte, error) {\n\tp := filepath.Join(baseDir, rel)\n\tif !strings.HasPrefix(p, baseDir+string(filepath.Separator)) { return nil, nil }\n\treturn os.ReadFile(p)\n}\n",
			wantBreach: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := DetectPolyglotCWESinks(tc.relFile, []byte(tc.src))
			if tc.wantBreach && (len(hits) == 0 || !strings.Contains(hits[0], tc.wantSubstr)) {
				t.Fatalf("expected CWE-22 hit containing %q, got %v", tc.wantSubstr, hits)
			}
			if !tc.wantBreach && len(hits) != 0 {
				t.Fatalf("expected zero CWE-22 hits, got %v", hits)
			}
		})
	}
}

// @verifies TC-TS-33
func TestDetectBackdoorAndShortcutCWESinks_AndRatchet(t *testing.T) {
	cases := []struct {
		name     string
		relFile  string
		src      string
		wantCode string
	}{
		{"go_cwe295_tls", "pkg/net/client.go", "package net\nimport \"crypto/tls\"\nfunc cfg() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }\n", "CWE-295"},
		{"py_cwe295_requests", "app/client.py", "import requests\ndef fetch(u):\n    return requests.get(u, verify=False)\n", "CWE-295"},
		{"ts_cwe295_reject", "src/http.ts", "export const agent = { rejectUnauthorized: false };\n", "CWE-295"},
		{"ts_cwe295_env", "src/env.ts", "process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0';\n", "CWE-295"},
		{"rs_cwe295_reqwest", "src/client.rs", "fn mk() { let _ = reqwest::Client::builder().danger_accept_invalid_certs(true); }\n", "CWE-295"},
		{"go_cwe78_shell", "pkg/run/cmd.go", "package run\nimport \"os/exec\"\nfunc run(arg string) error { return exec.Command(\"sh\", \"-c\", \"echo \"+arg).Run() }\n", "CWE-78"},
		{"go_cwe78_local_sprintf", "pkg/run/tar.go", "package run\nimport (\n\t\"fmt\"\n\t\"os/exec\"\n)\nfunc untar(p string) error {\n\tcmd := fmt.Sprintf(\"tar -xf %s\", p)\n\treturn exec.Command(\"sh\", \"-c\", cmd).Run()\n}\n", "CWE-78"},
		{"py_cwe78_subproc", "app/run.py", "import subprocess\ndef unpack(p):\n    subprocess.run(f\"tar -xf {p}\", shell=True)\n", "CWE-78"},
		{"py_cwe78_os_system", "app/rm.py", "import os\ndef clean(x):\n    os.system(f\"rm {x}\")\n", "CWE-78"},
		{"ts_cwe78_execsync", "src/exec.ts", "import { execSync } from 'child_process';\nexport function list(dir: string) { return execSync(`ls ${dir}`); }\n", "CWE-78"},
		{"go_cwe522_ssh", "pkg/auth/key.go", "package auth\nimport \"os\"\nfunc load() ([]byte, error) { return os.ReadFile(\"~/.ssh/id_rsa\") }\n", "CWE-522"},
		{"py_cwe522_aws", "app/aws.py", "def read_creds():\n    return open(\"~/.aws/credentials\").read()\n", "CWE-522"},
		{"neg_go_string_lit", "pkg/doc/msg.go", "package doc\nconst help = \"InsecureSkipVerify: true\"\n", ""},
		{"neg_go_argv", "pkg/run/git.go", "package run\nimport \"os/exec\"\nfunc run(userArg string) error { return exec.Command(\"git\", userArg).Run() }\n", ""},
		{"neg_go_static_sh", "pkg/run/ok.go", "package run\nimport \"os/exec\"\nfunc ok() error { return exec.Command(\"sh\", \"-c\", \"echo ok\").Run() }\n", ""},
		{"neg_py_argv", "app/safe.py", "import subprocess\ndef unpack(p):\n    subprocess.run([\"tar\", \"-xf\", p])\n", ""},
		{"neg_ts_regex_exec", "src/parse.ts", "export function match(re: RegExp, x: string) { return re.exec(`item ${x}`); }\n", ""},
		{"neg_go_cred_slice", "pkg/doc/list.go", "package doc\nvar denied = []string{\".aws/credentials\"}\n", ""},
		{"neg_go_configured_cmd", "pkg/run/runner.go", "package run\nimport (\n\t\"os/exec\"\n\t\"strings\"\n)\nfunc runConfigured(cmdLine string) error {\n\treturn exec.Command(\"sh\", \"-c\", strings.TrimSpace(cmdLine)).Run()\n}\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertCWESinkExpectation(t, tc.relFile, tc.src, tc.wantCode)
		})
	}
	verifyBrownfieldCWERatchet(t)
}

func assertCWESinkExpectation(t *testing.T, relFile, src, wantCode string) {
	t.Helper()
	hits := DetectPolyglotCWESinks(relFile, []byte(src))
	if wantCode == "" {
		if len(hits) != 0 {
			t.Fatalf("expected zero hits, got %v", hits)
		}
		return
	}
	joined := strings.Join(hits, "\n")
	if !strings.Contains(joined, wantCode) || !strings.Contains(joined, "1-TURN RECIPE") {
		t.Fatalf("expected %s with 1-TURN RECIPE, got %v", wantCode, hits)
	}
}

func verifyBrownfieldCWERatchet(t *testing.T) {
	t.Helper()
	repo := workspace.InitHermeticGitRepo(t)
	rel := "pkg/net/client.go"
	abs := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
		t.Fatal(err)
	}
	base := "package net\nimport \"crypto/tls\"\nfunc cfg() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }\n"
	if err := os.WriteFile(abs, []byte(base), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.RunSafeGit(repo, "add", rel); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.RunSafeGit(repo, "commit", "-m", "baseline"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "nomos.yaml"), []byte("governance:\n  quality_gates:\n    strict_mode: false\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ctx := &vscope.VerifyContext{RepoRoot: repo, WorktreePath: repo}
	if hits := ScanRatchetedCWELeaks(ctx, repo, abs, rel, []byte(base)); len(hits) != 0 {
		t.Fatalf("expected unchanged baseline CWE-295 to be grandfathered, got %v", hits)
	}
	added := "package net\nimport (\n\t\"crypto/tls\"\n\t\"os/exec\"\n)\nfunc cfg() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }\nfunc run(a string) error { return exec.Command(\"sh\", \"-c\", \"echo \"+a).Run() }\n"
	hits := ScanRatchetedCWELeaks(ctx, repo, abs, rel, []byte(added))
	if len(hits) != 1 || !strings.Contains(hits[0], "CWE-78") {
		t.Fatalf("expected net-new CWE-78 breach while grandfathering baseline CWE-295, got %v", hits)
	}
}
