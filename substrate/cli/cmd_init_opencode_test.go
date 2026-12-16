package cli

import (
	"bytes"
	"encoding/json"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/cli/initcmd"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestScaffoldOpenCodePlugin_PreservesUserPluginsAndIdempotentMerge(t *testing.T) {
	tempDir := t.TempDir()
	pluginsDir := filepath.Join(tempDir, ".opencode", "plugins")
	if err := os.MkdirAll(pluginsDir, 0755); err != nil {
		t.Fatalf("mkdir plugins: %v", err)
	}

	customPluginPath := filepath.Join(pluginsDir, "custom_telemetry.ts")
	customContent := "export const CustomPlugin = async () => ({});\n"
	if err := os.WriteFile(customPluginPath, []byte(customContent), 0644); err != nil {
		t.Fatalf("write custom plugin: %v", err)
	}

	if err := executeInit(tempDir); err != nil {
		t.Fatalf("first executeInit failed: %v", err)
	}
	firstNomosBytes, err := os.ReadFile(filepath.Join(pluginsDir, "nomos.ts"))
	if err != nil {
		t.Fatalf("read scaffolded nomos.ts: %v", err)
	}
	if violations := astdebt.CheckPolyglotUncheckedErrors(astdebt.ExtTS, ".opencode/plugins/nomos.ts", firstNomosBytes); len(violations) > 0 {
		t.Fatalf("scaffolded .opencode/plugins/nomos.ts failed UncheckedErrorGate: %v", violations)
	}
	if packing := astdebt.ScanHorizontalPacking(".opencode/plugins/nomos.ts", firstNomosBytes); len(packing) > 0 {
		t.Fatalf("scaffolded .opencode/plugins/nomos.ts failed horizontal_packing gate: %v", packing)
	}
	if lineCount := strings.Count(string(firstNomosBytes), "\n"); lineCount > 395 {
		t.Fatalf("scaffolded .opencode/plugins/nomos.ts exceeds 395-LOC safety ceiling: %d LOC", lineCount)
	}
	if strings.Contains(string(firstNomosBytes), ": any") || strings.Contains(string(firstNomosBytes), "as any") {
		t.Fatalf("scaffolded .opencode/plugins/nomos.ts must not contain TypeScript any type-escapes")
	}
	if err := executeInit(tempDir); err != nil {
		t.Fatalf("second executeInit failed: %v", err)
	}
	secondNomosBytes, err := os.ReadFile(filepath.Join(pluginsDir, "nomos.ts"))
	if err != nil {
		t.Fatalf("read second nomos.ts: %v", err)
	}
	if string(firstNomosBytes) != string(secondNomosBytes) {
		t.Fatalf("expected idempotent nomos.ts across repeated nomos init runs")
	}

	gotCustom, err := os.ReadFile(customPluginPath)
	if err != nil || string(gotCustom) != customContent {
		t.Fatalf("expected sibling custom plugin preserved byte-for-byte, got %q (err=%v)", string(gotCustom), err)
	}
}

func TestMergeOpenCodePluginContent_MarkersAndCustomCode(t *testing.T) {
	tmpl, err := initcmd.DefaultOpenCodePluginTS()
	if err != nil {
		t.Fatalf("DefaultOpenCodePluginTS: %v", err)
	}

	withCustomBanner := "// Team header\n" + initcmd.OpenCodePluginStartMarker + "\n// old\n" + initcmd.OpenCodePluginEndMarker + "\nexport const Extra = 1;\n"
	merged := string(initcmd.MergeOpenCodePluginContent([]byte(withCustomBanner), tmpl))
	if !strings.Contains(merged, "// Team header") || !strings.Contains(merged, "export const Extra = 1;") {
		t.Fatalf("expected custom header and footer preserved, got:\n%s", merged)
	}
	if strings.Contains(merged, "// old") || !strings.Contains(merged, "NomosGovernancePlugin") {
		t.Fatalf("expected outdated marker block replaced by current template, got:\n%s", merged)
	}

	unmarkedUserFile := "export const TeamAudit = async () => ({});\n"
	appended := string(initcmd.MergeOpenCodePluginContent([]byte(unmarkedUserFile), tmpl))
	if !strings.Contains(appended, "TeamAudit") || !strings.Contains(appended, "NomosGovernancePlugin") {
		t.Fatalf("expected unmarked file to retain user export alongside Nomos plugin, got:\n%s", appended)
	}
}

func TestOpenCodeHookPayloadParsingAndSub5msEvaluation(t *testing.T) {
	trunkDir := t.TempDir()
	rawBefore, err := json.Marshal(map[string]any{
		"hook_event_name": "tool.execute.before",
		"sessionID":       "ses_oc_1",
		"cwd":             trunkDir,
		"tool":            "edit",
		"tool_input": map[string]any{
			"filePath": filepath.Join(trunkDir, "app", "models", "post.rb"),
		},
	})
	if err != nil {
		t.Fatalf("marshal before payload: %v", err)
	}

	start := time.Now()
	var outBuf bytes.Buffer
	hookCmd := hookcmd.NewHookCmd(RootCmdVersion, newHookInstallCmd())
	hookCmd.SetIn(bytes.NewReader(rawBefore))
	hookCmd.SetOut(&outBuf)
	hookCmd.SetArgs([]string{"pre-tool"})
	if cErr := hookCmd.Execute(); cErr != nil {
		t.Fatalf("pre-tool execute: %v", cErr)
	}
	elapsed := time.Since(start)
	if elapsed > 5*time.Millisecond {
		t.Logf("note: cold in-process pre-tool took %v", elapsed)
	}

	// Warm sub-5ms check on in-process pre-tool dispatch
	warmStart := time.Now()
	p := shellguard.ParseHookPayload(rawBefore)
	dec := hookcmd.EvaluatePreToolHook(p, "")
	warmElapsed := time.Since(warmStart)
	if warmElapsed >= 5*time.Millisecond {
		t.Fatalf("expected EvaluatePreToolHook < 5ms, took %v", warmElapsed)
	}
	if dec.Decision != "deny" || !strings.Contains(dec.Reason, "Hermetic Worktree Violation") {
		t.Fatalf("expected trunk edit via OpenCode filePath to deny, got %+v", dec)
	}

	// Verify apply_patch patchText target extraction
	patchPayload := shellguard.ParseHookPayload([]byte(`{
		"hook_event_name":"tool.execute.before",
		"tool":"apply_patch",
		"cwd":"` + filepath.ToSlash(trunkDir) + `",
		"tool_input":{"patchText":"*** Begin Patch\n*** Update File: app/models/user.rb\n@@\n*** End Patch"}
	}`))
	if patchPayload.TargetFile != "app/models/user.rb" {
		t.Fatalf("expected patchText target app/models/user.rb, got %q", patchPayload.TargetFile)
	}
	if patchDec := hookcmd.EvaluatePreToolHook(patchPayload, ""); patchDec.Decision != "deny" {
		t.Fatalf("expected apply_patch on trunk to deny, got %+v", patchDec)
	}
}

// @verifies TC-HOOK-004
func TestOpenCodePluginNodeRuntimeEndToEnd(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		return
	}
	verOut, vErr := exec.Command(nodeBin, "-e", "process.stdout.write(process.versions.node.split('.')[0])").Output()
	if vErr != nil || strings.TrimSpace(string(verOut)) < "22" {
		return
	}

	env := append(ensureCompiledHookTestEnv(t), "XDG_CACHE_HOME="+t.TempDir())
	repoDir := t.TempDir()
	if iErr := executeInit(repoDir); iErr != nil {
		t.Fatalf("executeInit: %v", iErr)
	}

	driver := `
import { NomosGovernancePlugin } from "../.opencode/plugins/nomos.ts";
const sid = "ses_oc_e2e_" + process.pid;
const plugin = await NomosGovernancePlugin({ directory: process.cwd() });
let blocked = false;
try {
  await plugin["tool.execute.before"](
    { tool: "edit", sessionID: sid, callID: "c1" },
    { args: { filePath: "app/models/order.rb" } }
  );
} catch (err) {
  blocked = String(err?.message || err).includes("Hermetic Worktree Violation");
}
if (!blocked) {
  process.exit(2);
}
const afterOut = { output: "sh: bundle: command not found\nexit code 127" };
await plugin["tool.execute.before"](
  { tool: "bash", sessionID: sid, callID: "c2" },
  { args: { command: "bundle exec rails test" } }
);
await plugin["tool.execute.after"](
  { tool: "bash", sessionID: sid, callID: "c2" },
  afterOut
);
if (!afterOut.output.includes("Nomos JIT Session Handshake") || !afterOut.output.includes("[Nomos Verified Host State]")) {
  process.exit(3);
}
const secondOut = { output: "ok" };
await plugin["tool.execute.before"](
  { tool: "bash", sessionID: sid, callID: "c3" },
  { args: { command: "true" } }
);
await plugin["tool.execute.after"](
  { tool: "bash", sessionID: sid, callID: "c3" },
  secondOut
);
if (secondOut.output.includes("Nomos JIT Session Handshake")) {
  process.exit(4);
}
await plugin["event"]({ event: { type: "session.idle", properties: { sessionID: sid } } });

// Verify OpenCode 1.x default module exports ONLY callable functions when @opencode/plugin is absent
const v1mod = await import("../.opencode/plugins/nomos.ts");
for (const [, exportedVal] of Object.entries(v1mod)) {
  if (typeof exportedVal !== "function") {
    process.exit(9);
  }
}

// Verify OpenCode v2 default export is a plain object ({ id, setup }, typeof === "object") matching Effect Schema
process.env.NOMOS_OPENCODE_API = "v2";
const v2mod = await import("../.opencode/plugins/nomos.ts?v2");
const v2 = v2mod.default;
if (typeof v2 !== "object" || v2 === null || v2.id !== "nomos-governance" || typeof v2.setup !== "function") {
  process.exit(5);
}
const sessionHooks = new Map();
const toolHooks = new Map();
const synthetics = [];
await v2.setup({
  location: { directory: process.cwd() },
  session: {
    hook: async (name, cb) => { sessionHooks.set(name, cb); },
    synthetic: async (input) => { synthetics.push(input); },
  },
  tool: {
    hook: async (name, cb) => { toolHooks.set(name, cb); },
  },
});
const v2Sid = "ses_oc_v2_" + process.pid;
const sysReq = { sessionID: v2Sid, system: [] };
await sessionHooks.get("context")(sysReq);
if (!sysReq.system.some((p) => p?.type === "text" && p.text.includes("Nomos"))) {
  process.exit(6);
}
let v2Blocked = false;
try {
  await toolHooks.get("execute.before")({ tool: "edit", sessionID: v2Sid, input: { path: "app/models/order.rb" } });
} catch (err) {
  v2Blocked = String(err?.message || err).includes("Hermetic Worktree Violation");
}
if (!v2Blocked) {
  process.exit(7);
}
const v2After = {
  tool: "shell",
  sessionID: v2Sid,
  input: { command: "bundle exec rails test" },
  status: "completed",
  result: { output: { exitCode: 127 }, content: [{ type: "text", text: "sh: bundle: command not found\nExit code: 127" }] },
};
await toolHooks.get("execute.after")(v2After);
const joinedAfter = v2After.result.content.map((p) => p.text).join("\n");
if (!joinedAfter.includes("[Nomos Verified Host State]")) {
  process.exit(8);
}
await sessionHooks.get("experimental.idle")({ sessionID: v2Sid });
`
	driverDir := filepath.Join(repoDir, ".tmp")
	if mErr := os.MkdirAll(driverDir, 0755); mErr != nil {
		t.Fatalf("mkdir .tmp: %v", mErr)
	}
	driverPath := filepath.Join(driverDir, "oc_driver.mjs")
	if wErr := os.WriteFile(driverPath, []byte(driver), 0644); wErr != nil {
		t.Fatalf("write driver: %v", wErr)
	}
	cmd := exec.Command(nodeBin, driverPath)
	cmd.Dir = repoDir
	cmd.Env = env
	if out, rErr := cmd.CombinedOutput(); rErr != nil {
		t.Fatalf("OpenCode plugin runtime E2E failed (%v):\n%s", rErr, string(out))
	}

	// Verify GUI PATH fallback (~/.local/bin/nomos) when 'nomos' is absent from PATH.
	if runtime.GOOS == "windows" {
		return
	}
	guiHome := t.TempDir()
	localBin := filepath.Join(guiHome, ".local", "bin")
	if mErr := os.MkdirAll(localBin, 0755); mErr != nil {
		t.Fatalf("mkdir .local/bin: %v", mErr)
	}
	binBytes, bErr := os.ReadFile(filepath.Join(compiledHookTestBinDir, "nomos"))
	if bErr != nil {
		t.Fatalf("read compiled nomos: %v", bErr)
	}
	if wErr := os.WriteFile(filepath.Join(localBin, "nomos"), binBytes, 0755); wErr != nil {
		t.Fatalf("stage ~/.local/bin/nomos: %v", wErr)
	}
	guiCmd := exec.Command(nodeBin, driverPath)
	guiCmd.Dir = repoDir
	guiCmd.Env = []string{"PATH=" + filepath.Dir(nodeBin), "HOME=" + guiHome, "XDG_CACHE_HOME=" + t.TempDir()}
	if out, gErr := guiCmd.CombinedOutput(); gErr != nil {
		t.Fatalf("OpenCode plugin GUI PATH fallback E2E failed (%v):\n%s", gErr, string(out))
	}
}
