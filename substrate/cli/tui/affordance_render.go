package tui

import (
	"fmt"
	"io"
	"os"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
)

// RenderNextActions formats prioritized HATEOAS follow-up commands to the output writer (@intent task_lifecycle_cli_spec.md).
func RenderNextActions(out io.Writer, actions []types.ActionAffordance) {
	if out == nil || len(actions) == 0 {
		return
	}
	fmt.Fprintf(out, "\n  %s\n", UiHeaderStyle.Render("Next Actions:"))
	arrow := UiMutedStyle.Render("→")
	for _, act := range actions {
		fmt.Fprintf(out, "    %s %s  %s\n",
			arrow,
			UiCommandStyle.Render(act.Command),
			UiMutedStyle.Render("("+act.Summary+")"))
	}
}

// RenderPhaseTransitionNextActions prints the canonical next actions for a task entering the given lifecycle phase (@intent task_lifecycle_cli_spec.md).
func RenderPhaseTransitionNextActions(out io.Writer, phase types.Phase, taskKey, worktreePath, repoRoot string) {
	wt := worktreePath
	if wt == "" && taskKey != "" {
		wt = resolveExistingTaskWorktree(taskKey)
	}
	directives := handshake.LoadPhaseDirectives(repoRoot, phase)
	actions := types.BuildPhaseNextActions(phase, taskKey, wt, directives, nil)
	RenderNextActions(out, actions)
}

func resolveExistingTaskWorktree(taskKey string) string {
	mgr, err := workspace.NewManager("")
	if err != nil {
		return ""
	}
	wt := mgr.WorktreePath(taskKey)
	if fi, sErr := os.Stat(wt); sErr == nil && fi.IsDir() {
		return wt
	}
	return ""
}
