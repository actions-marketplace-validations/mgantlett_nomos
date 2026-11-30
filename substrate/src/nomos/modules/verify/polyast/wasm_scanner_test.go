package polyast

import (
	"context"
	"testing"
)

func TestExecuteWasmVerify_ManagedGrammarDrivers(t *testing.T) {
	ctx := context.Background()
	eng, err := NewPolyglotASTEngine(ctx)
	if err != nil {
		t.Fatalf("NewTreeSitterEngine failed: %v", err)
	}
	defer func() {
		if cErr := eng.Close(ctx); cErr != nil {
			t.Fatalf("Close failed: %v", cErr)
		}
	}()

	if vErr := ValidateBraceSyntax("java", "Valid.java", []byte("int[] ok = new int[1];")); vErr != nil {
		t.Fatalf("ExecuteWasmVerify failed: %v", vErr)
	}
	if bErr := ValidateBraceSyntax("java", "Broken.java", []byte("int[] bad = new int[1;")); bErr == nil {
		t.Fatalf("expected unbalanced bracket to return res=0 handled=true, got err=%v", bErr)
	}
}
