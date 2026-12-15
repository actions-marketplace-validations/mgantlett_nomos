// @intent intent.md
// @intent nomos_hermetic_worktree_spec.md
// @intent nomos_intent_traceability_spec.md
// @intent polyglot_ast_gate_spec.md
// @intent task_lifecycle_cli_spec.md
package inspectcmd_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli"
	"github.com/mgantlett/nomos/substrate/cli/inspectcmd"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// verifyPage0CommandTreeParity validates CAPABILITIES.md against the live compiled Cobra command tree and flags.
func verifyPage0CommandTreeParity(root *cobra.Command, capBody string) error {
	if err := checkRootCommandSplit(root, capBody); err != nil {
		return err
	}
	if err := checkTaskSubcommands(root, capBody); err != nil {
		return err
	}
	audited := []string{
		"verify",
		"xray",
		"init",
		"hook",
		"status",
		"update",
		"issue",
		"directive",
		"capabilities",
	}
	for _, name := range audited {
		cmd, _, err := root.Find([]string{name})
		if err != nil || cmd == nil || cmd.Name() != name {
			return fmt.Errorf("resolve root command %q: %v", name, err)
		}
		if err := checkCommandFlagsDocumented(cmd, capBody); err != nil {
			return err
		}
	}
	return checkGlobalFlagsDocumented(root, capBody)
}

// checkRootCommandSplit ensures CAPABILITIES.md matches live visible and hidden root CLI counts and names.
func checkRootCommandSplit(root *cobra.Command, capBody string) error {
	var visible, hidden []string
	for _, cmd := range root.Commands() {
		name := cmd.Name()
		if name == "help" || name == "completion" {
			continue
		}
		if cmd.Hidden {
			hidden = append(hidden, name)
		} else {
			visible = append(visible, name)
		}
	}
	sort.Strings(visible)
	sort.Strings(hidden)
	wantVisible := fmt.Sprintf("**%d everyday developer commands**", len(visible))
	if !strings.Contains(capBody, wantVisible) {
		return fmt.Errorf("CAPABILITIES.md missing visible CLI count %q (live=%v)", wantVisible, visible)
	}
	wantHidden := fmt.Sprintf("**%d internal agent lifecycle & RPC commands**", len(hidden))
	if !strings.Contains(capBody, wantHidden) {
		return fmt.Errorf("CAPABILITIES.md missing hidden CLI count %q (live=%v)", wantHidden, hidden)
	}
	return nil
}

// checkTaskSubcommands ensures every compiled `nomos task` subcommand and its total count appear in CAPABILITIES.md.
func checkTaskSubcommands(root *cobra.Command, capBody string) error {
	taskCmd, _, err := root.Find([]string{"task"})
	if err != nil || taskCmd == nil || taskCmd.Name() != "task" {
		return fmt.Errorf("resolve task command: %v", err)
	}
	var subs []string
	for _, sub := range taskCmd.Commands() {
		if sub.Name() == "help" {
			continue
		}
		subs = append(subs, sub.Name())
	}
	sort.Strings(subs)
	wantHeading := fmt.Sprintf("All %d Subcommands", len(subs))
	if !strings.Contains(capBody, wantHeading) {
		return fmt.Errorf("CAPABILITIES.md missing task subcommand count %q", wantHeading)
	}
	for _, name := range subs {
		needle := "`task " + name
		if !strings.Contains(capBody, needle) {
			return fmt.Errorf("CAPABILITIES.md missing task subcommand row %q", needle)
		}
	}
	return nil
}

// checkCommandFlagsDocumented ensures every non-help long flag on cmd appears in CAPABILITIES.md.
func checkCommandFlagsDocumented(cmd *cobra.Command, capBody string) error {
	var missing []string
	visit := func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" || f.Name == "version" {
			return
		}
		if !strings.Contains(capBody, "--"+f.Name) {
			missing = append(missing, "--"+f.Name)
		}
	}
	cmd.Flags().VisitAll(visit)
	cmd.PersistentFlags().VisitAll(visit)
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("CAPABILITIES.md missing %s flag(s): %s", cmd.Name(), strings.Join(missing, ", "))
	}
	return nil
}

// checkGlobalFlagsDocumented ensures persistent root flags such as --lang appear in CAPABILITIES.md.
func checkGlobalFlagsDocumented(root *cobra.Command, capBody string) error {
	var missing []string
	root.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" || f.Name == "version" {
			return
		}
		if !strings.Contains(capBody, "--"+f.Name) {
			missing = append(missing, "--"+f.Name)
		}
	})
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("CAPABILITIES.md missing global flag(s): %s", strings.Join(missing, ", "))
	}
	return nil
}

// @verifies TC-SSOT-08
func TestVerifyPage0LiveSurfaceParity_CommandTreeAndMutations(t *testing.T) {
	t.Setenv("NOMOS_PLUGINS_ROOT", t.TempDir())
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	capBytes, err := os.ReadFile(filepath.Join(repoRoot, "CAPABILITIES.md"))
	if err != nil {
		t.Fatalf("read CAPABILITIES.md: %v", err)
	}
	capBody := string(capBytes)
	root := cli.NewRootCmd()
	if err := verifyPage0CommandTreeParity(root, capBody); err != nil {
		t.Fatalf("live CAPABILITIES.md failed Cobra command-tree parity: %v", err)
	}

	mutations := []struct {
		name string
		old  string
		rep  string
	}{
		{name: "drifted visible count", old: "**10 everyday developer commands**", rep: "**9 everyday developer commands**"},
		{name: "drifted task count", old: "All 18 Subcommands", rep: "All 15 Subcommands"},
		{name: "missing verify flag", old: "--check-receipt", rep: "--removed-flag"},
		{name: "missing global lang", old: "--lang", rep: "--removed-global"},
	}
	for _, tc := range mutations {
		mutated := strings.ReplaceAll(capBody, tc.old, tc.rep)
		if err := verifyPage0CommandTreeParity(root, mutated); err == nil {
			t.Fatalf("expected mutation %q to fail verifyPage0CommandTreeParity", tc.name)
		}
	}

	assertSchemaAndChannelMutationsRejected(t, repoRoot, capBody)
}

// assertSchemaAndChannelMutationsRejected verifies VerifyDocSurfaceParity catches schema, threshold, packaging, and stale tag drift.
func assertSchemaAndChannelMutationsRejected(t *testing.T, repoRoot, capBody string) {
	t.Helper()
	cat := loadCompiledCatalog(t)
	schemaBytes, err := os.ReadFile(filepath.Join(repoRoot, "nomos.schema.json"))
	if err != nil {
		t.Fatalf("read nomos.schema.json: %v", err)
	}
	cases := []struct {
		name string
		old  string
		rep  string
	}{
		{name: "stale minor action tag", old: "mgantlett/nomos@v4", rep: "mgantlett/nomos@v4.30.0"},
		{name: "drifted threshold count", old: "11 Statutory Thresholds", rep: "10 Statutory Thresholds"},
		{name: "missing schema locale key", old: "`locale`", rep: "`removed_key`"},
		{name: "missing vscode channel", old: "packaging/vscode", rep: "packaging/removed"},
	}
	for _, tc := range cases {
		tmp := t.TempDir()
		if wErr := os.WriteFile(filepath.Join(tmp, "llms.txt"), []byte(inspectcmd.RenderCanonicalLLMsTxt(cat)), 0o644); wErr != nil {
			t.Fatal(wErr)
		}
		if wErr := os.WriteFile(filepath.Join(tmp, "nomos.schema.json"), schemaBytes, 0o644); wErr != nil {
			t.Fatal(wErr)
		}
		if mErr := os.MkdirAll(filepath.Join(tmp, "packaging", "vscode"), 0o755); mErr != nil {
			t.Fatal(mErr)
		}
		mutated := strings.ReplaceAll(capBody, tc.old, tc.rep)
		if wErr := os.WriteFile(filepath.Join(tmp, "CAPABILITIES.md"), []byte(mutated), 0o644); wErr != nil {
			t.Fatal(wErr)
		}
		if vErr := inspectcmd.VerifyDocSurfaceParity(tmp, cat); vErr == nil {
			t.Fatalf("expected VerifyDocSurfaceParity to reject mutation %q", tc.name)
		}
	}

	assertDriftedVSCodeManifestRejected(t, cat, schemaBytes, capBody)
}

// assertDriftedVSCodeManifestRejected verifies VerifyDocSurfaceParity rejects stale 42-gate VS Code manifests.
func assertDriftedVSCodeManifestRejected(t *testing.T, cat inspectcmd.CapabilitiesCatalog, schemaBytes []byte, capBody string) {
	t.Helper()
	tmp := t.TempDir()
	if wErr := os.WriteFile(filepath.Join(tmp, "llms.txt"), []byte(inspectcmd.RenderCanonicalLLMsTxt(cat)), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if wErr := os.WriteFile(filepath.Join(tmp, "nomos.schema.json"), schemaBytes, 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if wErr := os.WriteFile(filepath.Join(tmp, "CAPABILITIES.md"), []byte(capBody), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	vscodeDir := filepath.Join(tmp, "packaging", "vscode")
	if mErr := os.MkdirAll(vscodeDir, 0o755); mErr != nil {
		t.Fatal(mErr)
	}
	driftedPkg := `{"contributes":{"commands":[{"command":"nomos.verify","title":"Verify Workspace (42 DoD Gates)"}]}}`
	if wErr := os.WriteFile(filepath.Join(vscodeDir, "package.json"), []byte(driftedPkg), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if vErr := inspectcmd.VerifyDocSurfaceParity(tmp, cat); vErr == nil {
		t.Fatalf("expected VerifyDocSurfaceParity to reject stale 42 DoD Gates in packaging/vscode/package.json")
	}
	assertPreCommitAndPyPIDriftRejected(t, cat, schemaBytes, capBody)
}

// assertPreCommitAndPyPIDriftRejected verifies VerifyDocSurfaceParity catches .pre-commit-hooks.yaml and PyPI version drift.
func assertPreCommitAndPyPIDriftRejected(t *testing.T, cat inspectcmd.CapabilitiesCatalog, schemaBytes []byte, capBody string) {
	t.Helper()
	mkBase := func() string {
		tmp := t.TempDir()
		for name, data := range map[string][]byte{
			"llms.txt":          []byte(inspectcmd.RenderCanonicalLLMsTxt(cat)),
			"nomos.schema.json": schemaBytes,
			"CAPABILITIES.md":   []byte(capBody),
		} {
			if err := os.WriteFile(filepath.Join(tmp, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return tmp
	}
	tmpHook := mkBase()
	if err := os.WriteFile(filepath.Join(tmpHook, ".pre-commit-hooks.yaml"), []byte("- id: nomos-verify\n  name: Nomos Gates (42 Gates)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := inspectcmd.VerifyDocSurfaceParity(tmpHook, cat); err == nil {
		t.Fatalf("expected VerifyDocSurfaceParity to reject stale 42 Gates in .pre-commit-hooks.yaml")
	}
	tmpPy := mkBase()
	pypiSrc := filepath.Join(tmpPy, "packaging", "pypi", "src", "nomos_cli")
	if err := os.MkdirAll(pypiSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpPy, "packaging", "pypi", "pyproject.toml"), []byte("version = \"4.48.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pypiSrc, "__init__.py"), []byte("FALLBACK_VERSION = \"4.28.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := inspectcmd.VerifyDocSurfaceParity(tmpPy, cat); err == nil {
		t.Fatalf("expected VerifyDocSurfaceParity to reject mismatched PyPI FALLBACK_VERSION")
	}
}

// TestLayer0CharterMapsAllCompiledPackages ensures every top-level compiled package directory appears in intent/intent.md.
// @verifies TC-SSOT-08
func TestLayer0CharterMapsAllCompiledPackages(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	rawIntent, err := os.ReadFile(filepath.Join(repoRoot, "intent", "intent.md"))
	if err != nil {
		t.Fatalf("read intent/intent.md: %v", err)
	}
	body := string(rawIntent)
	roots := []struct {
		dir    string
		prefix string
	}{
		{dir: filepath.Join(repoRoot, "substrate", "src", "nomos", "core"), prefix: "core/"},
		{dir: filepath.Join(repoRoot, "substrate", "src", "nomos", "modules"), prefix: "modules/"},
		{dir: filepath.Join(repoRoot, "substrate", "cmd"), prefix: "cmd/"},
		{dir: filepath.Join(repoRoot, "substrate", "pkg"), prefix: "pkg/"},
	}
	for _, r := range roots {
		entries, rErr := os.ReadDir(r.dir)
		if rErr != nil {
			t.Fatalf("read %s: %v", r.dir, rErr)
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			needle := r.prefix + entry.Name()
			if !strings.Contains(body, needle) {
				t.Fatalf("intent/intent.md missing compiled package %q", needle)
			}
		}
	}
	for _, nested := range []string{"modules/verify/interproc", "modules/task/claims"} {
		if !strings.Contains(body, nested) {
			t.Fatalf("intent/intent.md missing nested package %q", nested)
		}
	}
}
