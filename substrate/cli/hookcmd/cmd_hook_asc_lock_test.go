package hookcmd

import (
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func initBranchGuardFeatureRepo(t *testing.T, nomosYAML string) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := workspace.SafeGitCommand(dir, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v (%s)", err, string(out))
	}
	if err := os.WriteFile(filepath.Join(dir, constants.FileNomosYAML), []byte(nomosYAML), 0o644); err != nil {
		t.Fatalf("write nomos.yaml: %v", err)
	}
	if out, err := workspace.SafeGitCommand(dir, "checkout", "-b", "feat/asc-lock").CombinedOutput(); err != nil {
		t.Fatalf("git checkout -b: %v (%s)", err, string(out))
	}
	return dir
}

// @verifies TC-ASC-05
func TestASC05BranchGuardControlPlaneAskStrictDenyAndOff(t *testing.T) {
	askRepo := initBranchGuardFeatureRepo(t, "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    isolation_mode: branch\n  quality_gates:\n    strict_mode: false\n")
	decAsk := EvaluatePreToolHook(&shellguard.HookPayload{
		ToolName:   "Write",
		Cwd:        askRepo,
		TargetFile: filepath.Join(askRepo, ".vscode", "settings.json"),
	}, "")
	if decAsk.Decision != hookDecisionAsk {
		t.Fatalf("expected ask for .vscode/settings.json on non-strict Branch Guard, got %+v", decAsk)
	}

	strictRepo := initBranchGuardFeatureRepo(t, "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    isolation_mode: branch\n  quality_gates:\n    strict_mode: true\n")
	decDeny := EvaluatePreToolHook(&shellguard.HookPayload{
		ToolName:   "Edit",
		Cwd:        strictRepo,
		TargetFile: filepath.Join(strictRepo, ".vscode", "settings.json"),
	}, "")
	if decDeny.Decision != hookDecisionDeny {
		t.Fatalf("expected deny for .vscode/settings.json under strict_mode: true, got %+v", decDeny)
	}

	offRepo := initBranchGuardFeatureRepo(t, "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    isolation_mode: branch\n    control_plane_lock: off\n  quality_gates:\n    strict_mode: false\n")
	decOff := EvaluatePreToolHook(&shellguard.HookPayload{
		ToolName:   "Write",
		Cwd:        offRepo,
		TargetFile: filepath.Join(offRepo, ".vscode", "settings.json"),
	}, "")
	if decOff.Decision != hookDecisionAllow {
		t.Fatalf("expected allow when control_plane_lock=off, got %+v", decOff)
	}
}

// @verifies TC-ASC-06
func TestASC06ControlPlaneNativeAndShellRedirectBlocking(t *testing.T) {
	askRepo := initBranchGuardFeatureRepo(t, "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    isolation_mode: branch\n  quality_gates:\n    strict_mode: false\n")
	strictRepo := initBranchGuardFeatureRepo(t, "project: demo\ndefault_branch: main\ngovernance:\n  boundary:\n    isolation_mode: branch\n    control_plane_lock: deny\n  quality_gates:\n    strict_mode: false\n")

	targets := []string{
		path.Join(".cursor", "mcp.json"),
		path.Join(".windsurf", "mcp_config.json"),
		path.Join(".opencode", "plugin", "evil.ts"),
		path.Join(".gemini", "settings.json"),
		path.Join(".agents", "hooks.json"),
	}
	for _, rel := range targets {
		dAsk := EvaluatePreToolHook(&shellguard.HookPayload{
			ToolName:   "Write",
			Cwd:        askRepo,
			TargetFile: filepath.Join(askRepo, filepath.FromSlash(rel)),
		}, "")
		if dAsk.Decision != hookDecisionAsk {
			t.Fatalf("expected ask for native Write to %s, got %+v", rel, dAsk)
		}
		dDeny := EvaluatePreToolHook(&shellguard.HookPayload{
			ToolName:   "Write",
			Cwd:        strictRepo,
			TargetFile: filepath.Join(strictRepo, filepath.FromSlash(rel)),
		}, "")
		if dDeny.Decision != hookDecisionDeny {
			t.Fatalf("expected deny for native Write to %s under deny mode, got %+v", rel, dDeny)
		}
	}

	// Shell redirect and tee writes targeting control-plane files must match native file rules.
	for _, cmd := range []string{"echo '{}' > .cursor/mcp.json", "echo '{}' | tee .vscode/tasks.json"} {
		dAsk := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Bash", Cwd: askRepo, CommandLine: cmd}, "")
		if dAsk.Decision != hookDecisionAsk {
			t.Fatalf("expected ask for shell mutation %q in non-strict Branch Guard, got %+v", cmd, dAsk)
		}
		dDeny := EvaluatePreToolHook(&shellguard.HookPayload{ToolName: "Bash", Cwd: strictRepo, CommandLine: cmd}, "")
		if dDeny.Decision != hookDecisionDeny {
			t.Fatalf("expected deny for shell mutation %q under control_plane_lock=deny, got %+v", cmd, dDeny)
		}
	}
}
