package xray_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
)

func TestPHPTopology_PSR4ClassmapIncludesAndLegacyJSNonHijack(t *testing.T) {
	root := filepath.Join(t.TempDir(), "roundcube-like")
	writePrecisionFile(t, root, "composer.json", `{
  "autoload": {
    "psr-4": {"Roundcube\\": "program/lib/Roundcube/"},
    "files": ["program/include/iniset.php"]
  }
}`)
	writePrecisionFile(t, root, "index.php", `<?php
require_once 'program/include/iniset.php';
$app = new rcmail();
$app->run();
`)
	writePrecisionFile(t, root, "program/include/iniset.php", `<?php
require_once 'program/include/rcmail.php';
`)
	writePrecisionFile(t, root, "program/include/rcmail.php", `<?php
use Roundcube\ImapClient;
class rcmail {
    public function run(): void {
        $imap = new ImapClient();
        $imap->ping();
    }
}
`)
	writePrecisionFile(t, root, "program/lib/Roundcube/ImapClient.php", `<?php
namespace Roundcube;
class ImapClient {
    public function ping(): bool {
        return true;
    }
}
`)
	writePrecisionFile(t, root, "plugins/acl/acl.php", `<?php
class acl {
    public function init(): void {
        rcmail::run();
    }
}
`)
	writePrecisionFile(t, root, "plugins/markdown_editor/rollup.config.js", `export default { input: 'javascript/index.js' };`)
	writePrecisionFile(t, root, "plugins/markdown_editor/javascript/index.js", `import { btn } from './toolbar-button.js';
export function mount() { return btn(); }
`)
	writePrecisionFile(t, root, "plugins/markdown_editor/javascript/toolbar-button.js", `export function btn() { return 1; }`)
	writePrecisionFile(t, root, "program/js/app.js", `function rcube_webmail() {
  this.env = {};
  this.init = function(x) { if (x) { return 1; } return 0; };
  this.send = function(y) { if (y) { return 2; } return 0; };
}
`)
	writePrecisionFile(t, root, "plugins/jqueryui/js/i18n/datepicker-fr.js", `/*! jQuery UI - v1.13.2 */
datepicker.regional.fr = {};
`)

	rep, err := xray.ScanRepository(root, xray.DefaultScanOptions())
	if err != nil {
		t.Fatalf("ScanRepository failed: %v", err)
	}
	if rep.Languages["php"] != 5 || rep.Languages["javascript"] != 4 {
		t.Fatalf("expected php:5 and javascript:4 (excluding vendored jqueryui), got %+v", rep.Languages)
	}
	if rep.UnreachedFiles != 0 {
		t.Fatalf("expected 0 unreached dust across PHP PSR-4/classmap + rollup bundle + classic app.js, got %d dust=%+v",
			rep.UnreachedFiles, rep.Topology.Dust)
	}
	if rep.SpineDepth < 3 {
		t.Fatalf("expected multi-step PHP spine >= 3, got %d spine=%+v", rep.SpineDepth, rep.Topology.Spine)
	}
	if rep.CoveragePct != 100 || rep.CoverageState != "full" {
		t.Fatalf("expected 100%% full coverage, got %d%% (%s)", rep.CoveragePct, rep.CoverageState)
	}
	if strings.Contains(xray.FormatTerminal(rep), "datepicker-fr") {
		t.Fatalf("vendored datepicker-fr.js should be filtered")
	}
}
