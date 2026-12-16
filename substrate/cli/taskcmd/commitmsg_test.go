package taskcmd

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
)

func TestNormalizeCommitSubject_AndHydration(t *testing.T) {
	staged := []string{"substrate/src/nomos/modules/verify/gates_standard.go", "substrate/cli/root.go"}
	rec := &task.TaskRecord{
		Key:         "SUB-101",
		Title:       "Enforce package fan-out ceiling",
		Description: "## Scope & Context\nBound horizontal package fan-out across substrate directories.\n\n## Acceptance Criteria\n- Enforce max_package_files ceiling\n- Decompose oversized packages\n\n## Verification\n`nomos verify`\n",
		TwinKey:     "INT-101",
	}

	subj := NormalizeCommitSubject("SUB-101", "[SUB-101] Enforce horizontal package fan-out ceiling across CLI and verify", rec, staged)
	if !strings.HasPrefix(subj, "refactor(") {
		t.Fatalf("expected inferred refactor(<scope>): prefix, got %q", subj)
	}
	full := "[SUB-101] " + subj
	if utf8.RuneCountInString(full) > TargetSubjectLineRunes {
		t.Fatalf("expected subject <= %d runes, got %d (%q)", TargetSubjectLineRunes, utf8.RuneCountInString(full), full)
	}

	ctx := BuildCommitHydrationContext("SUB-101", "", &CommitCmdOptions{
		Summary:    "feat(verify): enforce max_package_files gate",
		TaskRecord: rec,
	})
	ctx.stagedFiles = staged
	msg := HydrateCommitMessage(ctx, &CommitCmdOptions{
		Summary:    "feat(verify): enforce max_package_files gate",
		TaskRecord: rec,
	})
	for _, want := range []string{
		"[SUB-101] feat(verify): enforce max_package_files gate",
		"Bound horizontal package fan-out across substrate directories.",
		"Task: SUB-101",
		"Twin: INT-101",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected hydrated commit message to contain %q, got:\n%s", want, msg)
		}
	}
}

func TestExtractConventionalSubject(t *testing.T) {
	cases := []struct {
		name   string
		raw    string
		want   string
		wantOK bool
	}{
		{name: "scoped fix inline summary", raw: "fix(outreach): clean legacy fixture lint", want: "fix(outreach): clean legacy fixture lint", wantOK: true},
		{name: "leading key stripped", raw: "[SUB-4035] chore(ship): refresh preflight", want: "chore(ship): refresh preflight", wantOK: true},
		{name: "multiline keeps first conventional line", raw: "\nfix(cli): honor inline prefix\n\nDetailed body.", want: "fix(cli): honor inline prefix", wantOK: true},
		{name: "rejects non-canonical label prefix", raw: "Note: updated checkout clamp", want: "", wantOK: false},
		{name: "rejects plain prose walkthrough", raw: "Updated /essays subtitle and cleaned fixture", want: "", wantOK: false},
		{name: "rejects markdown heading before conventional line", raw: "# Walkthrough\n\nfix(cli): ignored", want: "", wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := extractConventionalSubject(tc.raw)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("extractConventionalSubject(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestNormalizeCommitSubject_UntwinnedChoreDefaultsToChore(t *testing.T) {
	staged := []string{"substrate/cli/cmd_task_sync.go"}
	untwinnedChore := &task.TaskRecord{
		Key:         "SUB-4035",
		Title:       "Broaden essays subtitle and clean fixture lint",
		Description: "Atomic 1-turn chore worktree",
	}
	if got := NormalizeCommitSubject("SUB-4035", "", untwinnedChore, staged); !strings.HasPrefix(got, "chore(cli):") {
		t.Fatalf("expected untwinned 1-turn chore with unmapped verb to default to chore(cli):, got %q", got)
	}

	verbChore := &task.TaskRecord{
		Key:         "SUB-4036",
		Title:       "Fix stale cache key in sync handler",
		Description: "Atomic 1-turn chore worktree",
	}
	if got := NormalizeCommitSubject("SUB-4036", "", verbChore, staged); !strings.HasPrefix(got, "fix(cli):") {
		t.Fatalf("expected mapped verb to take precedence on chore, got %q", got)
	}

	twinnedChore := &task.TaskRecord{
		Key:         "SUB-4028",
		Title:       "Chain agent_cleanroom into release preflight",
		Description: "Atomic 1-turn chore worktree",
		TwinKey:     "INT-2391",
	}
	if got := NormalizeCommitSubject("SUB-4028", "", twinnedChore, staged); !strings.HasPrefix(got, "feat(cli):") {
		t.Fatalf("expected twinned chore with unmapped verb to remain feat(cli):, got %q", got)
	}
}

func TestNormalizeCommitSubject_DowngradesTestOnlyAndTimeoutFeats(t *testing.T) {
	gotTimeout := NormalizeCommitSubject(
		"SUB-4695",
		"feat(verify): raise Go toolchain coverage timeout to 240s",
		nil,
		[]string{"substrate/src/nomos/modules/verify/toolchain_runner.go"},
	)
	if !strings.HasPrefix(gotTimeout, "chore(verify):") {
		t.Fatalf("expected timeout maintenance feat to downgrade to chore(verify):, got %q", gotTimeout)
	}

	gotTestOnly := NormalizeCommitSubject(
		"SUB-4999",
		"feat(cli): add red-team regression vectors",
		nil,
		[]string{"substrate/cli/cleanroom_agent_supply_chain_redteam_test.go"},
	)
	if !strings.HasPrefix(gotTestOnly, "test(cli):") {
		t.Fatalf("expected test-only diff feat to downgrade to test(cli):, got %q", gotTestOnly)
	}
}
