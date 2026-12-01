package vscope

import (
	"strings"
	"testing"
)

func TestResolveTargetRootAndNewGateOutcome(t *testing.T) {
	if got := ResolveTargetRoot(nil); got != "" {
		t.Fatalf("expected empty root for nil ctx, got %q", got)
	}
	if got := ResolveTargetRootOrDot(nil); got != "." {
		t.Fatalf("expected dot fallback for nil ctx, got %q", got)
	}
	ctx := &VerifyContext{RepoRoot: "/repo", WorktreePath: "/repo/wt"}
	if got := ResolveTargetRoot(ctx); got != "/repo/wt" {
		t.Fatalf("expected worktree root, got %q", got)
	}
	if got := ResolveTargetRoot(&VerifyContext{RepoRoot: "/repo"}); got != "/repo" {
		t.Fatalf("expected repo root fallback, got %q", got)
	}

	spec := GateIdentity{Name: "Sample Gate", ProbeID: "sample", Law: 2, Ring: "syntactic"}
	pass := NewGateOutcome(spec, nil, "all clean", "violation(s)", "fix it")
	if !pass.Passed || pass.Message != "all clean" || pass.ProbeID != "sample" {
		t.Fatalf("unexpected pass outcome: %+v", pass)
	}
	fail := NewGateOutcome(spec, []string{"a.go:1", "b.go:2"}, "all clean", "sample violation(s)", "fix it")
	if fail.Passed || !strings.Contains(fail.Message, "detected 2 sample violation(s):\n    - a.go:1\n    - b.go:2") || fail.Remedy != "fix it" {
		t.Fatalf("unexpected bullet fail outcome: %+v", fail)
	}
	inline := NewGateOutcome(spec, []string{"x", "y"}, "ok", "", "fix")
	if inline.Passed || inline.Message != "x; y" {
		t.Fatalf("unexpected inline fail outcome: %+v", inline)
	}
}
