package impact

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

func seedManifestFile(t *testing.T, repoDir, rel, content string, commit bool) {
	t.Helper()
	abs := filepath.Join(repoDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
	if !commit {
		return
	}
	if out, err := workspace.SafeGitCommand(repoDir, "add", rel).CombinedOutput(); err != nil {
		t.Fatalf("git add %s: %v (%s)", rel, err, string(out))
	}
	cmd := workspace.SafeGitCommand(repoDir, "commit", "-m", "seed "+rel)
	cmd.Env = append(cmd.Env,
		"GIT_AUTHOR_NAME=Nomos Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Nomos Test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit %s: %v (%s)", rel, err, string(out))
	}
}

// @verifies TC-DEP-01
func TestScanDependencyPolicyViolations_PolyglotNetNewBudget(t *testing.T) {
	repoDir := workspace.InitHermeticGitRepo(t)
	seedManifestFile(t, repoDir, "go.mod", "module demo\n\ngo 1.26\n\nrequire gopkg.in/yaml.v3 v3.0.1\n", true)
	seedManifestFile(t, repoDir, "package.json", `{"name":"demo","license":"MIT","dependencies":{"zod":"3.23.8"}}`, true)
	seedManifestFile(t, repoDir, "pyproject.toml", "[project]\nname = \"demo\"\nlicense = \"MIT\"\ndependencies = [\n  \"httpx>=0.27.0\",\n]\n", true)
	seedManifestFile(t, repoDir, "Cargo.toml", "[package]\nname = \"demo\"\nlicense = \"MIT\"\n\n[dependencies]\nserde = \"1.0.210\"\n", true)

	// Mutate manifests to add 2 net-new deps (1 in Go, 1 in Rust) while only bumping existing zod in Node.
	seedManifestFile(t, repoDir, "go.mod", "module demo\n\ngo 1.26\n\nrequire (\n\tgopkg.in/yaml.v3 v3.0.1\n\tgithub.com/google/uuid v1.6.0\n\tgolang.org/x/text v0.18.0 // indirect\n)\n", false)
	seedManifestFile(t, repoDir, "package.json", `{"name":"demo","license":"MIT","dependencies":{"zod":"3.24.0"}}`, false)
	seedManifestFile(t, repoDir, "Cargo.toml", "[package]\nname = \"demo\"\nlicense = \"MIT\"\n\n[dependencies]\nserde = \"1.0.210\"\nanyhow = \"1.0.89\"\n", false)

	maxOne := 1
	policy := &config.DependencyPolicyConfig{MaxNewDependencies: &maxOne}
	got := ScanDependencyPolicyViolations(&vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: repoDir}, repoDir, policy)
	if len(got) != 1 || !strings.Contains(got[0], "net-new dependency count 2 exceeds") {
		t.Fatalf("TC-DEP-01: expected budget violation for 2 net-new deps (ignoring indirect/version bump), got: %v", got)
	}

	maxTwo := 2
	policy.MaxNewDependencies = &maxTwo
	if ok := ScanDependencyPolicyViolations(&vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: repoDir}, repoDir, policy); len(ok) != 0 {
		t.Fatalf("TC-DEP-01: expected pass when budget=2, got: %v", ok)
	}
}

// @verifies TC-DEP-02
func TestScanDependencyPolicyViolations_PinningAndLockfileChurn(t *testing.T) {
	repoDir := workspace.InitHermeticGitRepo(t)
	seedManifestFile(t, repoDir, "package.json", `{"name":"demo","dependencies":{"zod":"3.23.8"}}`, true)
	seedManifestFile(t, repoDir, "requirements.txt", "httpx==0.27.0\n", true)
	seedManifestFile(t, repoDir, "package-lock.json", "{\n  \"a\": 1\n}\n", true)

	seedManifestFile(t, repoDir, "package.json", `{"name":"demo","dependencies":{"zod":"3.23.8","foo":"*","bar":"github:org/repo"}}`, false)
	seedManifestFile(t, repoDir, "requirements.txt", "httpx==0.27.0\nclick\n", false)
	seedManifestFile(t, repoDir, "package-lock.json", "{\n  \"a\": 1,\n  \"b\": 2,\n  \"c\": 3,\n  \"d\": 4,\n  \"e\": 5\n}\n", false)

	guardOff := false
	policy := &config.DependencyPolicyConfig{
		RequirePinned:      true,
		MaxLockfileChurn:   2,
		GuardSlopsquatting: &guardOff,
	}
	got := ScanDependencyPolicyViolations(&vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: repoDir}, repoDir, policy)
	joined := strings.Join(got, "\n")
	for _, want := range []string{"wildcard or floating tag", "mutable VCS/HTTP URL", "missing version constraint", "lockfile churn"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("TC-DEP-02: expected %q in violations, got:\n%s", want, joined)
		}
	}
}

// @verifies TC-DEP-03
func TestScanDependencyPolicyViolations_SlopsquattingAndTrustedAllowlist(t *testing.T) {
	repoDir := workspace.InitHermeticGitRepo(t)
	seedManifestFile(t, repoDir, "requirements.txt", "pytest==8.3.0\n", true)
	seedManifestFile(t, repoDir, "go.mod", "module demo\n\ngo 1.26\n", true)

	// Typosquat (reqeusts), AI wrapper hallucination (python-requests), and placeholder Go module.
	seedManifestFile(t, repoDir, "requirements.txt", "pytest==8.3.0\nreqeusts==2.31.0\npython-requests==1.0.0\n", false)
	seedManifestFile(t, repoDir, "go.mod", "module demo\n\ngo 1.26\n\nrequire github.com/example/helper v0.1.0\n", false)

	policy := &config.DependencyPolicyConfig{}
	got := ScanDependencyPolicyViolations(&vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: repoDir}, repoDir, policy)
	joined := strings.Join(got, "\n")
	for _, want := range []string{"edit distance 1 from canonical \"requests\"", "AI wrapper hallucination", "placeholder example module path"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("TC-DEP-03: expected %q in slopsquatting violations, got:\n%s", want, joined)
		}
	}

	// Allowlisting trusted_packages exempts explicit legitimate packages.
	policy.TrustedPackages = []string{"reqeusts", "python-requests", "github.com/example/helper"}
	if exempt := ScanDependencyPolicyViolations(&vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: repoDir}, repoDir, policy); len(exempt) != 0 {
		t.Fatalf("TC-DEP-03: expected trusted_packages exemption to pass, got: %v", exempt)
	}
}

// @verifies TC-DEP-04
func TestScanDependencyPolicyViolations_OfflineLicenseAndDowngradeGuard(t *testing.T) {
	repoDir := workspace.InitHermeticGitRepo(t)
	seedManifestFile(t, repoDir, "package.json", `{"name":"demo","license":"MIT","dependencies":{}}`, true)
	seedManifestFile(t, repoDir, "package.json", `{"name":"demo","license":"MIT OR Apache-2.0","dependencies":{"gpl-tool":"1.2.3"}}`, false)
	seedManifestFile(t, repoDir, "node_modules/gpl-tool/package.json", `{"name":"gpl-tool","license":"GPL-3.0-only"}`, false)

	guardOff := false
	policy := &config.DependencyPolicyConfig{
		GuardSlopsquatting: &guardOff,
		AllowedLicenses:    []string{"MIT", "Apache-2.0"},
	}
	got := ScanDependencyPolicyViolations(&vscope.VerifyContext{RepoRoot: repoDir, WorktreePath: repoDir}, repoDir, policy)
	if len(got) != 1 || !strings.Contains(got[0], "GPL-3.0-only") {
		t.Fatalf("TC-DEP-04: expected disallowed GPL-3.0-only violation (while MIT OR Apache-2.0 passes), got: %v", got)
	}

	maxOne, maxThree := 1, 3
	trunkCfg := &config.EcosystemConfig{
		Governance: config.GovernanceConfig{
			Boundary: config.BoundaryConfig{
				DependencyPolicy: &config.DependencyPolicyConfig{
					MaxNewDependencies: &maxOne,
					MaxLockfileChurn:   20,
					RequirePinned:      true,
					AllowedLicenses:    []string{"MIT"},
				},
			},
		},
	}
	if msg := CheckDependencyPolicyDowngrade(trunkCfg, &config.EcosystemConfig{}); !strings.Contains(msg, "removes") {
		t.Fatalf("TC-DEP-04: expected removal downgrade rejection, got: %q", msg)
	}
	relaxed := &config.EcosystemConfig{
		Governance: config.GovernanceConfig{
			Boundary: config.BoundaryConfig{
				DependencyPolicy: &config.DependencyPolicyConfig{
					MaxNewDependencies: &maxThree,
					MaxLockfileChurn:   20,
					RequirePinned:      true,
					AllowedLicenses:    []string{"MIT"},
				},
			},
		},
	}
	if msg := CheckDependencyPolicyDowngrade(trunkCfg, relaxed); !strings.Contains(msg, "max_new_dependencies") {
		t.Fatalf("TC-DEP-04: expected max_new_dependencies relaxation rejection, got: %q", msg)
	}
	expandedLic := &config.EcosystemConfig{
		Governance: config.GovernanceConfig{
			Boundary: config.BoundaryConfig{
				DependencyPolicy: &config.DependencyPolicyConfig{
					MaxNewDependencies: &maxOne,
					MaxLockfileChurn:   20,
					RequirePinned:      true,
					AllowedLicenses:    []string{"MIT", "GPL-3.0-only"},
				},
			},
		},
	}
	if msg := CheckDependencyPolicyDowngrade(trunkCfg, expandedLic); !strings.Contains(msg, "allowed_licenses") {
		t.Fatalf("TC-DEP-04: expected allowed_licenses expansion rejection, got: %q", msg)
	}
}
