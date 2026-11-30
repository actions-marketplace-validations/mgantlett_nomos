package astdebt_test

import (
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
)

// TestCheckCeremonialMagicByteShims rejects inline WASM magic-header shims in production code while exempting tests.
// @verifies TC-TS-10
func TestCheckCeremonialMagicByteShims(t *testing.T) {
	prodSrc := []byte("package demo\n\nvar stubWasm = []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}\n")
	got := astdebt.CheckCeremonialMagicByteShims("pkg/demo/shim.go", prodSrc)
	if len(got) != 1 {
		t.Fatalf("expected 1 ceremonial WASM magic-byte violation on prod source, got %v", got)
	}
	if testGot := astdebt.CheckCeremonialMagicByteShims("pkg/demo/shim_test.go", prodSrc); len(testGot) != 0 {
		t.Fatalf("expected test file to be exempt, got %v", testGot)
	}
	commentOnly := []byte("package demo\n// wasm magic: 0x00, 0x61, 0x73, 0x6d\nfunc Run() int { return 1 }\n")
	if cGot := astdebt.CheckCeremonialMagicByteShims("pkg/demo/clean.go", commentOnly); len(cGot) != 0 {
		t.Fatalf("expected comment-only reference to pass, got %v", cGot)
	}
}
