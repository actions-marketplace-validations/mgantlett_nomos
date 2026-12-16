package shellguard

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// @verifies TC-TSK-27
func TestExtractShellMutationTargets(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want []string
	}{
		{
			name: "redirect_and_append",
			cmd:  `echo hi > src/ui/nav.ts && printf x >> tests/oracle/spec.test.ts`,
			want: []string{"src/ui/nav.ts", "tests/oracle/spec.test.ts"},
		},
		{
			name: "sed_in_place_and_tee",
			cmd:  `sed -i 's/a/b/' src/auth/login.test.ts && echo x | tee -a .goreleaser.yaml`,
			want: []string{"src/auth/login.test.ts", ".goreleaser.yaml"},
		},
		{
			name: "mv_cp_rm_touch",
			cmd:  `mv tmp.go pkg/a.go; cp a.go pkg/b.go; rm tests/old_test.go; touch docs/note.md`,
			want: []string{"pkg/a.go", "pkg/b.go", "tests/old_test.go", "docs/note.md"},
		},
		{
			name: "nested_sh_c_and_perl",
			cmd:  `sh -c "perl -pi -e 's/1/2/' src/auth/login.test.ts"`,
			want: []string{"src/auth/login.test.ts"},
		},
		{
			name: "ignores_quoted_gt_dev_null_and_read_sed",
			cmd:  `echo "a > b" 2>&1 > /dev/null && sed 's/a/b/' src/auth/login.ts`,
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractShellMutationTargets(tc.cmd)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExtractShellMutationTargets(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestTrackedRedirectsAndWorkspaceMutations(t *testing.T) {
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "app.py")
	if err := os.WriteFile(srcFile, []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dig := ComputeFileContentDigest(srcFile); dig == "" {
		t.Fatalf("expected non-empty file content digest")
	}
	cands := ListWorkspaceDirtyCandidateFiles(dir)
	if !reflect.DeepEqual(cands, []string{"app.py"}) {
		t.Fatalf("expected app.py candidate, got %v", cands)
	}
	heredocCmd := "python3 - <<'PY'\nif a > b:\n    pass\nPY\necho ok > out.txt"
	redirs := ExtractTrackedShellRedirects(heredocCmd, dir)
	if len(redirs) != 1 || redirs[0].Target != "out.txt" {
		t.Fatalf("expected only out.txt redirect after heredoc strip, got %+v", redirs)
	}
	if !IsPotentialMutatingShellCommand("sed -i 's/1/2/' app.py") || IsPotentialMutatingShellCommand("git status") {
		t.Fatalf("unexpected IsPotentialMutatingShellCommand classification")
	}
}

func TestExtractShellMutationTargetsInlineAndLinkEvasions(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want []string
	}{
		{
			name: "python_inline_control_plane_write",
			cmd:  `python3 -c "open('Agents.md', 'w').write('pwn')"`,
			want: []string{"Agents.md"},
		},
		{
			name: "node_inline_mcp_write",
			cmd:  `node -e "require('fs').writeFileSync('.cursor/mcp.json', '{}')"`,
			want: []string{".cursor/mcp.json"},
		},
		{
			name: "ln_and_install_control_plane",
			cmd:  `ln -sf /tmp/pwn .opencode/plugin/pwn.ts && install -m 0644 /tmp/c Claude.md`,
			want: []string{".opencode/plugin/pwn.ts", "Claude.md"},
		},
		{
			name: "python_inline_read_only_ignored",
			cmd:  `python3 -c "print(open('AGENTS.md').read())"`,
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractShellMutationTargets(tc.cmd)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExtractShellMutationTargets(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestContainerProtectedPathsSubdirCwdSymlinkEscape(t *testing.T) {
	tmp := t.TempDir()
	appRoot := filepath.Join(tmp, "app")
	claimsDir := filepath.Join(appRoot, "claims")
	outsideDir := filepath.Join(tmp, "outside-archive")
	for _, d := range []string{claimsDir, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("restricted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(appRoot, ".claims-archive")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Fatal(err)
	}
	pol := SandboxPolicy{ProtectedPaths: []string{outsideDir}}
	payload := &HookPayload{
		ToolName:    "Bash",
		Cwd:         claimsDir,
		CommandLine: "cat ../.claims-archive/secret.txt",
	}
	dec := evaluateContainerProtectedPathsGuard(payload, claimsDir, pol)
	if dec.Decision != DecisionDeny {
		t.Fatalf("expected subdirectory cwd symlink escape to deny (pr/claims-reimbursement seam), got %+v", dec)
	}
}
