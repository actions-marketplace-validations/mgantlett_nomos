package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func TestUIAntiMaskSentinelGate_AutoArmsAndEnforcesContracts(t *testing.T) {
	gate := &UIAntiMaskSentinelGate{}
	if gate.Name() != "UI Anti-Mask Invariant" {
		t.Fatalf("unexpected gate name: %s", gate.Name())
	}

	t.Run("pure_go_repo_is_not_applicable", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
		res, err := gate.Evaluate(&vscope.VerifyContext{WorktreePath: dir, RepoRoot: dir})
		if err != nil || !res.Passed || res.ExecutionScope != sensorsummary.ScopeNotApplicable {
			t.Fatalf("expected not_applicable on pure Go repo, got err=%v res=%+v", err, res)
		}
	})

	t.Run("explicit_opt_out_reports_config_disabled", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "App.svelte"), []byte("<script>const x = y as any</script>"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "nomos.yaml"), []byte("project: ui\ndefault_branch: main\ngovernance:\n  quality_gates:\n    contracts:\n      membrane:\n        enabled: false\n"), 0o644)
		res, err := gate.Evaluate(&vscope.VerifyContext{WorktreePath: dir, RepoRoot: dir})
		if err != nil || !res.Passed || res.ExecutionScope != sensorsummary.ScopeConfigDisabled {
			t.Fatalf("expected config_disabled when membrane.enabled=false, got err=%v res=%+v", err, res)
		}
	})

	t.Run("clean_ui_defaults_and_comments_pass", func(t *testing.T) {
		dir := t.TempDir()
		cleanSvelte := `<script lang="ts">
// Comment mentioning .catch(() => []) and foo as any should not trigger.
export let title: string | undefined;
const display = title ?? 'Anonymous';
const items = data.items ?? [];
const label = heading || 'Untitled';
</script>
<p>{display} {label} {items.length}</p>
`
		_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "src", "Card.svelte"), []byte(cleanSvelte), 0o644)
		res, err := gate.Evaluate(&vscope.VerifyContext{WorktreePath: dir, RepoRoot: dir})
		if err != nil || !res.Passed || res.ExecutionScope != sensorsummary.ScopeASTVerified {
			t.Fatalf("expected ast_verified PASS on clean Svelte UI defaults, got err=%v res=%+v", err, res)
		}
	})

	t.Run("catches_silent_fallbacks_and_type_escapes", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
		badSvelte := `<script lang="ts">
// @ts-ignore
const data = await fetch('/api').catch(() => []);
const raw = payload as any;
</script>
<div>{raw}</div>
`
		badTSX := `export function View() {
  try {
    return loadUsers();
  } catch (err) {
    return MOCK_USERS;
  }
}
`
		_ = os.WriteFile(filepath.Join(dir, "src", "Panel.svelte"), []byte(badSvelte), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "src", "View.tsx"), []byte(badTSX), 0o644)
		res, err := gate.Evaluate(&vscope.VerifyContext{WorktreePath: dir, RepoRoot: dir})
		if err != nil || res.Passed {
			t.Fatalf("expected failure on UI anti-mask violations, got err=%v res=%+v", err, res)
		}
		for _, want := range []string{"src/Panel.svelte:2", "src/Panel.svelte:3", "src/Panel.svelte:4", "src/View.tsx:4"} {
			if !strings.Contains(res.Message, want) {
				t.Fatalf("expected violation %q in message %q", want, res.Message)
			}
		}
	})
}

func TestUIAntiMaskSentinelGate_BrownfieldDiffSkipsUntouchedLegacy(t *testing.T) {
	gate := &UIAntiMaskSentinelGate{}
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := workspace.SafeGitCommand(dir, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Tester")

	_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "nomos.yaml"), []byte("project: bf-ui\ndefault_branch: main\ngovernance:\n  boundary:\n    isolation_mode: branch\n  quality_gates:\n    strict_mode: false\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "src", "Legacy.svelte"), []byte("<script>const x = y as any;</script>\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "src", "Clean.svelte"), []byte("<script>const ok = true;</script>\n"), 0o644)
	runGit("add", ".")
	runGit("commit", "-m", "init")
	runGit("switch", "-c", "feat/clean")

	_ = os.WriteFile(filepath.Join(dir, "src", "Clean.svelte"), []byte("<script>const ok = false;</script>\n"), 0o644)
	res, err := gate.Evaluate(&vscope.VerifyContext{WorktreePath: dir, RepoRoot: dir})
	if err != nil || !res.Passed {
		t.Fatalf("expected brownfield diff-scoped pass when only Clean.svelte edited, got err=%v res=%+v", err, res)
	}
}
