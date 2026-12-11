package mem

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func initGroundedTestRepo(t *testing.T, name string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	return repo
}

func writeTestRepoFile(t *testing.T, repo, rel, body string) {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(body), 0644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func runGitAtDate(t *testing.T, repo, isoDate string, args ...string) {
	t.Helper()
	cmd := workspace.SafeGitCommand(repo, args...)
	cmd.Env = append(cmd.Env,
		"GIT_AUTHOR_NAME=Nomos Test",
		"GIT_AUTHOR_EMAIL=test@nomos.local",
		"GIT_COMMITTER_NAME=Nomos Test",
		"GIT_COMMITTER_EMAIL=test@nomos.local",
		"GIT_AUTHOR_DATE="+isoDate,
		"GIT_COMMITTER_DATE="+isoDate,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func findGuardrailByRelation(guardrails []RecallGuardrail, relation string) *RecallGuardrail {
	for i := range guardrails {
		if guardrails[i].Relation == relation {
			return &guardrails[i]
		}
	}
	return nil
}

// @verifies TC-MEM-22
func TestSearchWithOptions_StaleReferenceGuardrailAndDemotion(t *testing.T) {
	store := openGuardrailTestStore(t)
	repo := initGroundedTestRepo(t, "nomos")
	writeTestRepoFile(t, repo, "pkg/auth/live.go", "package auth\n")

	staleRec := &Memory{
		RepoID:  "nomos",
		Kind:    KindDecision,
		Topic:   "AuthTokens",
		Content: "Token verifier enforces lease expiry inside pkg/auth/deleted.go with strict checks.",
	}
	liveRec := &Memory{
		RepoID:  "nomos",
		Kind:    KindDecision,
		Topic:   "AuthTokens",
		Content: "Token verifier enforces lease expiry inside pkg/auth/live.go with strict checks.",
	}
	urlRec := &Memory{
		RepoID:  "nomos",
		Kind:    KindReflection,
		Topic:   "AuthTokens",
		Content: "Token verifier docs at https://example.com/pkg/auth/deleted.go and nonexistent/fake.go stay valid.",
	}
	for _, rec := range []*Memory{staleRec, liveRec, urlRec} {
		if err := store.Save(rec); err != nil {
			t.Fatalf("Save(%s): %v", rec.Content, err)
		}
	}

	results, err := store.SearchWithOptions("token verifier lease expiry strict checks", SearchOptions{
		Limit:    5,
		RepoID:   "nomos",
		RepoRoot: repo,
		ReadOnly: true,
	})
	if err != nil || len(results) < 3 {
		t.Fatalf("expected >=3 results, got %d (err=%v)", len(results), err)
	}
	assertStaleRankingAndGuardrails(t, results, liveRec.ID, staleRec.ID, urlRec.ID)
}

func assertStaleRankingAndGuardrails(t *testing.T, results []*SearchResult, liveID, staleID, urlID int) {
	t.Helper()
	var liveIdx, staleIdx = -1, -1
	for i, res := range results {
		switch res.Memory.ID {
		case liveID:
			liveIdx = i
			if g := findGuardrailByRelation(res.Guardrails, relationStaleReference); g != nil {
				t.Fatalf("unexpected stale_reference on live record: %+v", g)
			}
		case staleID:
			staleIdx = i
			g := findGuardrailByRelation(res.Guardrails, relationStaleReference)
			if g == nil || !strings.Contains(g.Summary, "pkg/auth/deleted.go") {
				t.Fatalf("expected stale_reference citing pkg/auth/deleted.go, got %+v", res.Guardrails)
			}
		case urlID:
			if g := findGuardrailByRelation(res.Guardrails, relationStaleReference); g != nil {
				t.Fatalf("unexpected stale_reference on URL/unanchored path: %+v", g)
			}
		}
	}
	if liveIdx < 0 || staleIdx < 0 || liveIdx > staleIdx {
		t.Fatalf("expected grounded live record (#%d at %d) to outrank stale record (#%d at %d)", liveID, liveIdx, staleID, staleIdx)
	}
}

// @verifies TC-MEM-22
func TestRecallRepoAxioms_AnnotatesDeadPathAxiomWithoutDropping(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	repo := initGroundedTestRepo(t, "nomos")
	writeTestRepoFile(t, repo, "pkg/auth/active.go", "package auth\n")

	store, err := NewStore("")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			t.Errorf("Close: %v", cErr)
		}
	}()

	ax := &Memory{
		RepoID:  "nomos",
		Kind:    KindAxiom,
		Topic:   "AuthInvariant",
		Content: "Keep token validation centralized inside pkg/auth/legacy.go before shipping.",
		Status:  StatusActive,
	}
	if sErr := store.Save(ax); sErr != nil {
		t.Fatalf("Save axiom: %v", sErr)
	}

	recalled := RecallRepoAxiomsReadOnly(repo, "token validation", nil, 2)
	if len(recalled) != 1 {
		t.Fatalf("expected dead-path axiom preserved with annotation, got %v", recalled)
	}
	if !strings.Contains(recalled[0], "[stale_ref:") || !strings.Contains(recalled[0], "pkg/auth/legacy.go") {
		t.Fatalf("expected stale_ref annotation naming pkg/auth/legacy.go, got %q", recalled[0])
	}
}

// @verifies TC-MEM-23
func TestSearchWithOptions_DriftedReferenceGuardrailInGitRepo(t *testing.T) {
	store := openGuardrailTestStore(t)
	repo := filepath.Join(t.TempDir(), "nomos")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	runGitAtDate(t, repo, "2026-11-01T12:00:00Z", "init")
	writeTestRepoFile(t, repo, "pkg/core/stable.go", "package core\nconst V = 1\n")
	writeTestRepoFile(t, repo, "pkg/core/changed.go", "package core\nconst C = 1\n")
	runGitAtDate(t, repo, "2026-11-01T12:00:00Z", "add", ".")
	runGitAtDate(t, repo, "2026-11-01T12:00:00Z", "commit", "-m", "initial")

	noteDate := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	stableRec := &Memory{
		RepoID:    "nomos",
		Kind:      KindReflection,
		Topic:     "CoreConstants",
		Content:   "Core invariant note referencing pkg/core/stable.go defaults.",
		CreatedAt: noteDate,
	}
	driftedRec := &Memory{
		RepoID:    "nomos",
		Kind:      KindReflection,
		Topic:     "CoreConstants",
		Content:   "Core invariant note referencing pkg/core/changed.go defaults.",
		CreatedAt: noteDate,
	}
	for _, rec := range []*Memory{stableRec, driftedRec} {
		if err := store.Save(rec); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}

	writeTestRepoFile(t, repo, "pkg/core/changed.go", "package core\nconst C = 2\n")
	runGitAtDate(t, repo, "2026-11-20T12:00:00Z", "add", "pkg/core/changed.go")
	runGitAtDate(t, repo, "2026-11-20T12:00:00Z", "commit", "-m", "update changed")

	results, err := store.SearchWithOptions("core invariant defaults", SearchOptions{
		Limit:    5,
		RepoID:   "nomos",
		RepoRoot: repo,
		ReadOnly: true,
	})
	if err != nil || len(results) != 2 {
		t.Fatalf("expected 2 results, got %d (err=%v)", len(results), err)
	}
	assertDriftGuardrails(t, results, stableRec.ID, driftedRec.ID)
}

func assertDriftGuardrails(t *testing.T, results []*SearchResult, stableID, driftedID int) {
	t.Helper()
	for _, res := range results {
		g := findGuardrailByRelation(res.Guardrails, relationDriftedReference)
		if res.Memory.ID == stableID && g != nil {
			t.Fatalf("unexpected drifted_reference on untouched file: %+v", g)
		}
		if res.Memory.ID == driftedID {
			if g == nil || !strings.Contains(g.Summary, "pkg/core/changed.go") || !strings.Contains(g.Summary, "2026-11-20") {
				t.Fatalf("expected drifted_reference for pkg/core/changed.go (2026-11-20), got %+v", res.Guardrails)
			}
		}
	}
}
