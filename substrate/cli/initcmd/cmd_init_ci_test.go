package initcmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func TestScaffoldCIWorkflows_GitHubGitLabAndIdempotency(t *testing.T) {
	// @verifies TC-CI-01
	dir := t.TempDir()
	written, err := ScaffoldCIWorkflows(dir, "main")
	if err != nil {
		t.Fatalf("ScaffoldCIWorkflows: %v", err)
	}
	if len(written) != 2 {
		t.Fatalf("expected 2 CI workflow files, got %v", written)
	}

	ghBytes, err := os.ReadFile(filepath.Join(dir, ".github", "workflows", "nomos-verify.yml"))
	if err != nil {
		t.Fatalf("read github workflow: %v", err)
	}
	ghText := string(ghBytes)
	for _, want := range []string{
		"fetch-depth: 0",
		"uses: mgantlett/nomos@v4",
		"base-ref: origin/main",
		"mutate-diff: 'true'",
		"sarif-path: nomos.sarif",
		"github/codeql-action/upload-sarif@v3",
	} {
		if !strings.Contains(ghText, want) {
			t.Fatalf("github workflow missing %q:\n%s", want, ghText)
		}
	}
	if strings.Contains(ghText, "install.sh") {
		t.Fatalf("github workflow must use mgantlett/nomos@v4 instead of curl install.sh:\n%s", ghText)
	}

	glPath := filepath.Join(dir, ".gitlab-ci.yml")
	glBytes, err := os.ReadFile(glPath)
	if err != nil {
		t.Fatalf("read gitlab ci: %v", err)
	}
	glText := string(glBytes)
	for _, want := range []string{
		"nomos-verify:",
		"nomos verify",
		`export NOMOS_INSTALL_DIR="${HOME}/.local/bin"`,
		"install.sh | bash",
		`export PATH="${NOMOS_INSTALL_DIR}:${PATH}"`,
	} {
		if !strings.Contains(glText, want) {
			t.Fatalf("gitlab ci missing %q:\n%s", want, glText)
		}
	}
	if strings.Contains(glText, "install.sh | sh") {
		t.Fatalf("gitlab ci must pipe install.sh to bash, not sh:\n%s", glText)
	}

	// Re-running ScaffoldCIWorkflows must not duplicate nomos-verify job in existing .gitlab-ci.yml.
	if _, err := ScaffoldCIWorkflows(dir, "main"); err != nil {
		t.Fatalf("second ScaffoldCIWorkflows failed: %v", err)
	}
	glSecond, err := os.ReadFile(glPath)
	if err != nil {
		t.Fatalf("re-read gitlab ci: %v", err)
	}
	if strings.Count(string(glSecond), "nomos-verify:") != 1 {
		t.Fatalf("expected single nomos-verify job after idempotent rerun, got:\n%s", string(glSecond))
	}
	badge := FormatReadmeBadgeSnippet("demo-app")
	if !strings.Contains(badge, "actions/workflows/nomos-verify.yml/badge.svg") {
		t.Fatalf("unexpected badge snippet %q", badge)
	}
}

// @verifies TC-CI-01
func TestScaffoldCIWorkflows_ForgeAutoDetection(t *testing.T) {
	ghRepo := workspace.InitHermeticGitRepo(t)
	if out, err := workspace.SafeGitCommand(ghRepo, "remote", "add", "origin", "https://github.com/acme/demo.git").CombinedOutput(); err != nil {
		t.Fatalf("add github remote: %v\n%s", err, string(out))
	}
	ghWritten, err := ScaffoldCIWorkflows(ghRepo, "main")
	if err != nil {
		t.Fatalf("ScaffoldCIWorkflows(github): %v", err)
	}
	if len(ghWritten) != 1 || ghWritten[0] != githubWorkflowRelPath {
		t.Fatalf("TC-CI-01: expected GitHub-only workflow, got %v", ghWritten)
	}
	if FileExists(filepath.Join(ghRepo, gitlabCIConfigRelPath)) {
		t.Fatalf("TC-CI-01: unexpected .gitlab-ci.yml created in GitHub-only repo")
	}

	glRepo := workspace.InitHermeticGitRepo(t)
	if out, err := workspace.SafeGitCommand(glRepo, "remote", "add", "origin", "https://gitlab.com/acme/demo.git").CombinedOutput(); err != nil {
		t.Fatalf("add gitlab remote: %v\n%s", err, string(out))
	}
	// Pre-seed .github/hooks/nomos.json (written by VS Code/Copilot hook wiring before ScaffoldCIWorkflows)
	// to prove .github/hooks never tricks forge detection into writing a stray GitHub Actions workflow.
	if err := os.MkdirAll(filepath.Join(glRepo, ".github", "hooks"), 0o755); err != nil {
		t.Fatalf("mkdir .github/hooks: %v", err)
	}
	if err := os.WriteFile(filepath.Join(glRepo, ".github", "hooks", "nomos.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("write .github/hooks/nomos.json: %v", err)
	}
	glWritten, err := ScaffoldCIWorkflows(glRepo, "main")
	if err != nil {
		t.Fatalf("ScaffoldCIWorkflows(gitlab): %v", err)
	}
	if len(glWritten) != 1 || glWritten[0] != gitlabCIConfigRelPath {
		t.Fatalf("TC-CI-01: expected GitLab-only workflow, got %v", glWritten)
	}
	if FileExists(filepath.Join(glRepo, githubWorkflowRelPath)) {
		t.Fatalf("TC-CI-01: unexpected GitHub Actions workflow created in GitLab-only repo")
	}
}

// TestRootActionYAML_MarketplaceBrandingAndStepSummaryExitTrap verifies root action.yml metadata and failure summary capture.
// @verifies TC-SCORE-04
func TestRootActionYAML_MarketplaceBrandingAndStepSummaryExitTrap(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "action.yml"))
	if err != nil {
		t.Fatalf("read root action.yml: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"branding:",
		"icon: 'shield'",
		"sarif-path:",
		"post-pr-comment:",
		"github-token:",
		"id: fast-binary",
		"install.sh",
		"if: steps.fast-binary.outputs.installed != 'true'",
		"nomos init --local -d .",
		"nomos.baseline.json",
		"VERIFY_EXIT=0",
		"|| VERIFY_EXIT=$?",
		"outputs:",
		"id: verify",
		"pre-review-catches:",
		"mutation-kill-pct:",
		"shield-badge-markdown:",
		"receipt-sha256:",
		"<!-- nomos-pr-proof-sticky -->",
		`cat "${INPUT_RECEIPT_PATH}" >> "$GITHUB_STEP_SUMMARY"`,
		`exit "${VERIFY_EXIT}"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("action.yml missing %q:\n%s", want, text)
		}
	}

	hookRaw, hErr := os.ReadFile(filepath.Join("..", "..", "..", ".pre-commit-hooks.yaml"))
	if hErr != nil {
		t.Fatalf("read .pre-commit-hooks.yaml: %v", hErr)
	}
	hookText := string(hookRaw)
	for _, want := range []string{"id: nomos-verify", "id: nomos-xray", "id: nomos-pr-proof", "nomos verify --pr"} {
		if !strings.Contains(hookText, want) {
			t.Fatalf(".pre-commit-hooks.yaml missing %q:\n%s", want, hookText)
		}
	}
}
