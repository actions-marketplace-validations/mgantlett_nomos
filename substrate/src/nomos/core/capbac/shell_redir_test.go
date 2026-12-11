package capbac

import (
	"reflect"
	"testing"
)

func TestShellRedirAndClauseHelpers(t *testing.T) {
	clauses := SplitUnquotedChainClauses(`echo "a;b" | wc -l && cat foo || true`)
	if len(clauses) != 3 || len(SplitUnquotedPipes(clauses[0])) != 2 {
		t.Fatalf("unexpected clause/pipe split: %#v", clauses)
	}
	targets := ExtractUnquotedRedirectTargets(`python3 -c 'print("x > fake.py")' > "out dir/real.txt" 2>> err.log`)
	want := []string{"out dir/real.txt", "err.log"}
	if !reflect.DeepEqual(targets, want) {
		t.Fatalf("ExtractUnquotedRedirectTargets = %#v, want %#v", targets, want)
	}
	if tag := FindUnquotedHeredocTag(`python3 - << 'EOF'`); tag != "EOF" {
		t.Fatalf("expected EOF heredoc tag, got %q", tag)
	}
	if tag := FindUnquotedHeredocTag(`echo "<<FAKE"`); tag != "" {
		t.Fatalf("expected quoted <<FAKE to be ignored, got %q", tag)
	}
}
