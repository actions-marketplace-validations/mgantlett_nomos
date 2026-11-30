package sensorsummary

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// @verifies TC-XRAY-06
func TestScanRepoInstructionDriftDetectsPathsScriptsAndSymbols(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "pkg/auth/verify.go", "package auth\n\nfunc VerifyToken(tok string) bool { return tok != \"\" }\n")
	writeTestFile(t, root, "package.json", `{"name":"demo","scripts":{"build":"tsc","lint":"eslint ."}}`)
	writeTestFile(t, root, "Makefile", "build:\n\tgo build ./...\n")
	writeTestFile(t, root, "CLAUDE.md", strings.Join([]string{
		"# Repo Guide",
		"- Existing symbol `pkg/auth/verify.go#VerifyToken` is valid.",
		"- Dead path `pkg/auth/deleted_legacy.go` should flag.",
		"- Dead symbol `pkg/auth/verify.go#OldVerify` should flag.",
		"- Run `npm run build` and `npm run test:ghost` before PRs.",
		"- Run `make verify-missing` in CI.",
		"- Traversal `[bad](../../etc/passwd)` is confined.",
	}, "\n"))
	writeTestFile(t, root, filepath.ToSlash(filepath.Join(constants.DirAgents, "skills/deploy/SKILL.md")), "See [missing](./absent_playbook.md) for steps.\n")
	writeTestFile(t, root, ".cursor/rules/backend.mdc", "---\nglobs: missing_dir/**/*.go\n---\nKeep handlers pure.\n")

	sum := ScanRepoInstructionDrift(root)
	if sum == nil || sum.FilesChecked != 3 {
		t.Fatalf("expected 3 instruction files scanned, got %+v", sum)
	}
	if sum.DeadPaths != 3 || sum.DeadScripts != 2 || sum.DeadSymbols != 1 {
		t.Fatalf("expected paths=3 scripts=2 symbols=1, got %+v (findings=%+v)", sum, sum.Findings)
	}

	if strictViolations := EvaluateInstructionDriftRatchet(root, true); len(strictViolations) == 0 {
		t.Fatal("expected strict mode ratchet to reject non-zero instruction drift")
	}

	// Legacy nomos.baseline.json without observed_instruction_drift stays backward-compatible
	writeTestFile(t, root, constants.FileNomosBaselineJSON, `{"schema_version":"1.0","baseline_envelope":{"observed_max_file_loc":400}}`)
	if legacyViolations := EvaluateInstructionDriftRatchet(root, false); len(legacyViolations) != 0 {
		t.Fatalf("expected legacy baseline without drift pointer to stay non-breaking, got %+v", legacyViolations)
	}

	// Explicit baseline ceiling enforces net-new regressions
	writeTestFile(t, root, constants.FileNomosBaselineJSON, `{"schema_version":"1.0","baseline_envelope":{"observed_instruction_drift":5}}`)
	if ratcheted := EvaluateInstructionDriftRatchet(root, false); len(ratcheted) == 0 {
		t.Fatal("expected total_drifted=6 above observed_instruction_drift=5 to fail closed")
	}
}
