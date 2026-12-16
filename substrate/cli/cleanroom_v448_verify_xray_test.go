package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// TestCleanroomDownstreamVectors_VerifyReceiptFastFlagsAndXraySensors exercises v4.48 offline
// receipt verification, fast-loop verify flags, runbook drift checks, and X-Ray diff/badge sensors.
func TestCleanroomDownstreamVectors_VerifyReceiptFastFlagsAndXraySensors(t *testing.T) {
	t.Parallel()
	runner := newParallelNomosRunner(t)

	repoDir := filepath.Join(t.TempDir(), "v448-verify-xray")
	seedV448TypeScriptRepo(t, runner, repoDir)

	headSHA := verifyPRReceiptAndOfflineCheck(t, runner, repoDir)
	verifyFastFileImpactFixesAndRunbook(t, runner, repoDir, headSHA)
	verifyXrayDiffFunctionsBadgeAndSensors(t, runner, repoDir)
}

func seedV448TypeScriptRepo(t *testing.T, runner parallelNomosRunner, repoDir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(repoDir, "src"), 0755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	runCleanroomGit(t, repoDir, "init", "-b", "main")
	runCleanroomGit(t, repoDir, "config", "user.email", "dev@v448.local")
	runCleanroomGit(t, repoDir, "config", "user.name", "V448 Dev")

	mathTS := "/** Add two numbers. */\nexport function add(a: number, b: number): number {\n  return a + b;\n}\n"
	testTS := "import { add } from \"./math\";\nexport const ok = add(2, 3) === 5;\n"
	writeRawFile(t, filepath.Join(repoDir, "src", "math.ts"), mathTS)
	writeRawFile(t, filepath.Join(repoDir, "src", "math.test.ts"), testTS)
	runCleanroomGit(t, repoDir, "add", ".")
	runCleanroomGit(t, repoDir, "commit", "-m", "Initial baseline commit")

	out, err := runner.run(repoDir, nil, "init", "--local", "-d", repoDir)
	if err != nil {
		t.Fatalf("nomos init --local failed: %v\n%s", err, out)
	}
	runCleanroomGit(t, repoDir, "switch", "-c", "feat/v448-calc")

	updatedTS := mathTS + "\n/** Multiply two numbers. */\nexport function mul(a: number, b: number): number {\n  return a * b;\n}\n"
	callerTS := "import { mul } from \"./math\";\n/** Compute square. */\nexport function square(n: number): number {\n  return mul(n, n);\n}\n"
	updatedTest := "import { add, mul } from \"./math\";\nimport { square } from \"./caller\";\nexport const ok = add(2, 3) === 5 && mul(2, 4) === 8 && square(3) === 9;\n"
	writeRawFile(t, filepath.Join(repoDir, "src", "math.ts"), updatedTS)
	writeRawFile(t, filepath.Join(repoDir, "src", "caller.ts"), callerTS)
	writeRawFile(t, filepath.Join(repoDir, "src", "math.test.ts"), updatedTest)
	runCleanroomGit(t, repoDir, "add", "src/math.ts", "src/caller.ts", "src/math.test.ts")
	runCleanroomGit(t, repoDir, "commit", "-m", "feat(math): add mul and square helpers")
}

func verifyPRReceiptAndOfflineCheck(t *testing.T, runner parallelNomosRunner, repoDir string) string {
	t.Helper()
	headSHA := strings.TrimSpace(runCleanroomGit(t, repoDir, "rev-parse", "HEAD"))
	receiptPath := filepath.Join(t.TempDir(), "nomos-pr-proof.json")

	out, err := runner.run(repoDir, nil, "verify", "--pr", "--json", "--base-ref", "main")
	if err != nil {
		t.Fatalf("CDV-VRF-01: nomos verify --pr --json failed: %v\n%s", err, out)
	}
	writeRawFile(t, receiptPath, out)
	chkOut, err := runner.run(repoDir, nil, "verify", "--check-receipt", receiptPath, "--expect-commit", headSHA)
	if err != nil {
		t.Fatalf("CDV-VRF-01: valid --check-receipt failed: %v\n%s", err, chkOut)
	}
	if _, mismatchErr := runner.run(repoDir, nil, "verify", "--check-receipt", receiptPath, "--expect-commit", "deadbeef"); mismatchErr == nil {
		t.Fatalf("CDV-VRF-01: expected mismatched --expect-commit to fail closed")
	}

	raw := []byte(out)
	mdPath := filepath.Join(t.TempDir(), "nomos-pr-proof.md")
	writeRawFile(t, mdPath, "# PR Proof\n\n```json\n"+string(raw)+"\n```\n")
	if mdOut, mdErr := runner.run(repoDir, nil, "verify", "--check-receipt", mdPath, "--expect-commit", headSHA[:7]); mdErr != nil {
		t.Fatalf("CDV-VRF-01: Markdown-fenced --check-receipt failed: %v\n%s", mdErr, mdOut)
	}

	tampered := strings.Replace(string(raw), `"passed": true`, `"passed": false`, 1)
	if tampered == string(raw) {
		tampered = strings.Replace(string(raw), `"passed":true`, `"passed":false`, 1)
	}
	tamperedPath := filepath.Join(t.TempDir(), "tampered.json")
	writeRawFile(t, tamperedPath, tampered)
	if _, tamperErr := runner.run(repoDir, nil, "verify", "--check-receipt", tamperedPath); tamperErr == nil {
		t.Fatalf("CDV-VRF-01: expected tampered receipt digest to fail closed")
	}
	return headSHA
}

func verifyFastFileImpactFixesAndRunbook(t *testing.T, runner parallelNomosRunner, repoDir, _ string) {
	t.Helper()
	cleanTarget := filepath.Join(repoDir, "src", "math.ts")
	if out, err := runner.run(repoDir, nil, "verify", "--fast-file", cleanTarget); err != nil {
		t.Fatalf("CDV-VRF-02: clean --fast-file failed: %v\n%s", err, out)
	}
	spaghettiPath := filepath.Join(repoDir, "src", "spaghetti.ts")
	writeRawFile(t, spaghettiPath, buildSpaghettiTSForFastRadar())
	if out, err := runner.run(repoDir, nil, "verify", "--fast-file", spaghettiPath); err != nil || !strings.Contains(out, "Nomos Radar Breach") {
		t.Fatalf("CDV-VRF-02: expected high-complexity --fast-file to emit Nomos Radar Breach, got err=%v out=%s", err, out)
	}
	_ = os.Remove(spaghettiPath)

	runner.assertJSON(t, repoDir, "verify", "--impact", "--json")
	runner.assertJSON(t, repoDir, "verify", "--fixes", "--json")

	briefOut, bErr := runner.run(repoDir, nil, "verify", "--intent-brief")
	if bErr != nil || strings.TrimSpace(briefOut) == "" {
		t.Fatalf("CDV-VRF-02: --intent-brief failed: %v\n%s", bErr, briefOut)
	}
	if rngOut, rErr := runner.run(repoDir, nil, "verify", "--range", "main..HEAD"); rErr != nil {
		t.Fatalf("CDV-VRF-02: --range main..HEAD failed: %v\n%s", rErr, rngOut)
	}

	validRB := filepath.Join(repoDir, "docs", "valid-runbook.md")
	writeRawFile(t, validRB, "# Verify Runbook\n\nInspect `src/math.ts` before running checks.\n\n```bash\necho ok\n```\n")
	if rbOut, rbErr := runner.run(repoDir, nil, "verify", "--runbook", validRB, "--skip-exec"); rbErr != nil {
		t.Fatalf("CDV-VRF-02: valid --runbook --skip-exec failed: %v\n%s", rbErr, rbOut)
	}
	driftedRB := filepath.Join(repoDir, "docs", "drifted-runbook.md")
	writeRawFile(t, driftedRB, "# Drifted Runbook\n\nInspect `src/does_not_exist_v448.ts` before release.\n")
	if rbOut, rbErr := runner.run(repoDir, nil, "verify", "--runbook", driftedRB, "--skip-exec"); rbErr == nil {
		t.Fatalf("CDV-VRF-02: expected drifted --runbook citation to fail closed, got:\n%s", rbOut)
	}
	_ = os.RemoveAll(filepath.Join(repoDir, "docs"))
}

func verifyXrayDiffFunctionsBadgeAndSensors(t *testing.T, runner parallelNomosRunner, repoDir string) {
	t.Helper()
	runner.assertJSON(t, repoDir, "xray", "--diff", "main", "--json")

	fnOut, fnErr := runner.run(repoDir, nil, "xray", "--functions", repoDir)
	if fnErr != nil || !strings.Contains(fnOut, "mul") {
		t.Fatalf("CDV-VRF-03: xray --functions failed or omitted mul: %v\n%s", fnErr, fnOut)
	}
	badgeOut, bErr := runner.run(repoDir, nil, "xray", "--badge", repoDir)
	if bErr != nil || !strings.Contains(badgeOut, "shields.io") {
		t.Fatalf("CDV-VRF-03: xray --badge missing shields.io snippet: %v\n%s", bErr, badgeOut)
	}
	svgOut, sErr := runner.run(repoDir, nil, "xray", "--badge-svg", repoDir)
	if sErr != nil || !strings.Contains(svgOut, "<svg") {
		t.Fatalf("CDV-VRF-03: xray --badge-svg missing <svg markup: %v\n%s", sErr, svgOut)
	}

	var hotspot strings.Builder
	hotspot.WriteString("/** Emit repeated magic literals. */\nexport function listCurrencyCodes(): string[] {\n  return [\n")
	for i := 0; i < 12; i++ {
		hotspot.WriteString("    \"billing_currency_usd\",\n")
	}
	hotspot.WriteString("  ];\n}\n")
	writeRawFile(t, filepath.Join(repoDir, "src", "hotspots.ts"), hotspot.String())
	runCleanroomGit(t, repoDir, "add", "src/hotspots.ts")
	runCleanroomGit(t, repoDir, "commit", "--no-verify", "-m", "feat: seed magic string hotspot")

	xrayJSON, xErr := runner.run(repoDir, nil, "xray", "--json", repoDir)
	if xErr != nil {
		t.Fatalf("CDV-VRF-03: xray --json failed: %v\n%s", xErr, xrayJSON)
	}
	var report struct {
		MagicStringGroups int `json:"magic_string_groups"`
	}
	if uErr := json.Unmarshal([]byte(xrayJSON), &report); uErr != nil || report.MagicStringGroups < 1 {
		t.Fatalf("CDV-VRF-03: expected xray --json magic_string_groups >= 1, got %d (err=%v):\n%s", report.MagicStringGroups, uErr, xrayJSON)
	}
	if st := strings.TrimSpace(runCleanroomGit(t, repoDir, "status", "--porcelain")); st != "" {
		t.Fatalf("CDV-VRF-03: read-only xray dirtied git status: %q", st)
	}
}

func buildSpaghettiTSForFastRadar() string {
	var b strings.Builder
	b.WriteString("export function hugeSwitch(v: number): number {\n  let out = 0;\n")
	for i := 1; i <= 18; i++ {
		b.WriteString("  if (v === ")
		b.WriteString(strings.Repeat("1", 1))
		b.WriteString(") { out += 1; }\n")
	}
	b.WriteString("  return out;\n}\n")
	return b.String()
}

type parallelNomosRunner struct {
	baseEnv   []string
	nomosHome string
}

func newParallelNomosRunner(t *testing.T) parallelNomosRunner {
	t.Helper()
	baseEnv := ensureCompiledHookTestEnv(t)
	return parallelNomosRunner{baseEnv: baseEnv, nomosHome: t.TempDir()}
}

func (r parallelNomosRunner) run(dir string, extraEnv map[string]string, args ...string) (string, error) {
	cmd := exec.Command(filepath.Join(compiledHookTestBinDir, "nomos"), args...)
	cmd.Dir = dir
	env := make([]string, 0, len(r.baseEnv)+len(extraEnv)+3)
	env = append(env, r.baseEnv...)
	env = append(env, "NOMOS_HOME="+r.nomosHome, "NOMOS_IN_TOOLCHAIN_GATE=", "NOMOS_NO_UPDATE_CHECK=1")
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r parallelNomosRunner) assertJSON(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := r.run(dir, nil, args...)
	if err != nil {
		t.Fatalf("nomos %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	var parsed any
	if uErr := json.Unmarshal([]byte(out), &parsed); uErr != nil {
		t.Fatalf("nomos %s emitted invalid JSON (%v):\n%s", strings.Join(args, " "), uErr, out)
	}
	return out
}

func runCleanroomNomos(dir string, extraEnv map[string]string, args ...string) (string, error) {
	cmd := exec.Command("nomos", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "NOMOS_NO_UPDATE_CHECK=1")
	for k, v := range extraEnv {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func runCleanroomGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := workspace.SafeGitCommand(dir, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return string(out)
}
