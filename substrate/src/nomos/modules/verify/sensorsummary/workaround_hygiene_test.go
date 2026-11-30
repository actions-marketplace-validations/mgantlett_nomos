package sensorsummary

import (
	"strings"
	"testing"
)

// @verifies TC-XRAY-07
func TestUntrackedWorkaroundCountingAndTrackingExemptions(t *testing.T) {
	goSample := []byte(`package sample

// WORKAROUND: bypass broken upstream cache until next release
func a() int { return 1 }

// HACK(#412): tracked GitHub issue reference
func b() int { return 2 }

// FIXME (SUB-88): tracked Nomos task reference
func c() int { return 3 }

// TODO: harmless wishlist note excluded from workaround counter
func d() string { return "// HACK: inside string literal" }
`)
	violations := ScanUntrackedWorkaroundViolations("pkg/sample/service.go", goSample)
	if len(violations) != 1 || !strings.Contains(violations[0], "untracked_workaround_comment (WORKAROUND)") {
		t.Fatalf("expected exactly 1 untracked WORKAROUND violation, got %+v", violations)
	}
	if CountUntrackedWorkarounds("pkg/sample/service_test.go", goSample) != 0 {
		t.Fatal("expected test files to be excluded from untracked workaround counts")
	}
}

// @verifies TC-XRAY-07
func TestChestertonsFenceStrippingGoAndPolyglot(t *testing.T) {
	baseGo := []byte(`package billing

func Helper() int { return 10 }

// WORKAROUND(#99): webhook arrives before row commit; retry loop required
func Reconcile(v int) int {
	if v < 0 {
		return 0
	}
	return v + 1
}
`)
	strippedOnlyGo := []byte(`package billing

func Helper() int { return 20 }

func Reconcile(v int) int {
	if v < 0 {
		return 0
	}
	return v + 1
}
`)
	if got := ScanChestertonsFenceStripping("pkg/billing/reconcile.go", baseGo, strippedOnlyGo); len(got) != 1 || !strings.Contains(got[0], "chestertons_fence_stripped (Reconcile)") {
		t.Fatalf("expected Chesterton's-fence violation when comment removed without changing Reconcile AST, got %+v", got)
	}

	refactoredGo := []byte(`package billing

func Helper() int { return 20 }

func Reconcile(v int) int {
	return v * 2
}
`)
	if got := ScanChestertonsFenceStripping("pkg/billing/reconcile.go", baseGo, refactoredGo); len(got) != 0 {
		t.Fatalf("expected refactored function body to allow removing outdated WORKAROUND comment, got %+v", got)
	}

	basePy := []byte("# SAFETY: lock order must acquire db before cache\ndb.acquire()\ncache.acquire()\n")
	strippedPy := []byte("db.acquire()\ncache.acquire()\n")
	if got := ScanChestertonsFenceStripping("app/locks.py", basePy, strippedPy); len(got) != 1 {
		t.Fatalf("expected Python SAFETY stripping without code change to fail closed, got %+v", got)
	}
}
