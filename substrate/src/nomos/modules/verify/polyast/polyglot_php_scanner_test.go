package polyast

import (
	"context"
	"testing"
)

func TestScanPHP_FunctionsMethodsHeredocsAndTemplates(t *testing.T) {
	src := `<?php
namespace Roundcube\Mail;

interface MailDriver {
    public function connect(string $host): bool;
}

class ImapClient implements MailDriver {
    /**
     * Fetches unread messages with branching and heredoc SQL.
     */
    public function fetchUnread(array $ids, bool $strict): array {
        $sql = <<<'SQL'
            SELECT * FROM messages WHERE status = '{unclosed'
SQL;
        if (empty($ids)) {
            return [];
        } elseif ($strict && count($ids) > 10) {
            return array_slice($ids, 0, 10);
        }
        return $ids;
    }

    public function connect(string $host): bool {
        throw new BadMethodCallException('not implemented');
    }
}
?>
<div class="ignored-html">{not-php}</div>
`
	eng, err := NewPolyglotASTEngine(context.Background())
	if err != nil {
		t.Fatalf("NewPolyglotASTEngine: %v", err)
	}
	rep, err := eng.ParseAndEvaluate(context.Background(), "program/lib/Roundcube/ImapClient.php", []byte(src))
	if err != nil {
		t.Fatalf("ParseAndEvaluate PHP failed: %v", err)
	}
	if len(rep.Functions) != 2 {
		t.Fatalf("expected 2 concrete PHP methods (excluding interface signature), got %d: %+v", len(rep.Functions), rep.Functions)
	}
	if rep.Functions[0].Name != "fetchUnread" || !rep.Functions[0].Documented || rep.Functions[0].Complexity < 4 {
		t.Fatalf("unexpected fetchUnread metric: %+v", rep.Functions[0])
	}
	if rep.Functions[1].Name != "connect" || !rep.Functions[1].EmptyBlock {
		t.Fatalf("expected connect stub to be flagged EmptyBlock, got %+v", rep.Functions[1])
	}
	syms := ExtractExportedSymbols("php", []byte(src))
	if len(syms) < 3 {
		t.Fatalf("expected exported PHP symbols, got %v", syms)
	}
	if skipped := DetectSkippedTests("php", []byte("<?php $this->markTestSkipped('later');")); len(skipped) != 1 {
		t.Fatalf("expected 1 PHP skipped test, got %v", skipped)
	}
}

func TestScanJavaScript_NestedMemberAndPrototypeMethodsDoNotCollapse(t *testing.T) {
	src := `function rcube_webmail() {
  this.env = {};
  this.init = function(cfg) {
    if (cfg && cfg.debug) {
      return 1;
    }
    return 0;
  };
  this.send = function(msg) {
    if (msg || this.env.ready) {
      return true;
    }
    return false;
  };
}
rcube_webmail.prototype.refresh = function() {
  if (this.env.dirty) {
    return 1;
  }
  return 0;
};
`
	if got := DetectLanguage("program/js/app.js"); got != "javascript" {
		t.Fatalf("expected DetectLanguage(.js)=javascript, got %q", got)
	}
	funcs, err := ExtractFunctions("javascript", "program/js/app.js", []byte(src))
	if err != nil {
		t.Fatalf("ExtractFunctions js failed: %v", err)
	}
	byName := make(map[string]FunctionMetric, len(funcs))
	for _, fn := range funcs {
		byName[fn.Name] = fn
	}
	for _, want := range []string{"rcube_webmail", "init", "send", "refresh"} {
		if _, ok := byName[want]; !ok {
			t.Fatalf("expected extracted JS function %q, got %+v", want, funcs)
		}
	}
	if byName["rcube_webmail"].Complexity != 1 {
		t.Fatalf("expected outer constructor complexity 1 after masking nested methods, got %d", byName["rcube_webmail"].Complexity)
	}
	if byName["rcube_webmail"].LOC > 5 {
		t.Fatalf("expected outer constructor effective LOC <= 5 after excluding nested methods, got %d", byName["rcube_webmail"].LOC)
	}
}
