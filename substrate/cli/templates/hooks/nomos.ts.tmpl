// NOMOS_OPEN_CORE_PLUGIN_START
import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

interface OpenCodeHookInput { tool: string; sessionID?: string; callID?: string; }
interface OpenCodeBeforeOutput { args?: Record<string, unknown>; }
interface OpenCodeAfterOutput { title?: string; output?: string; metadata?: Record<string, unknown>; }
interface OpenCodePluginContext { directory?: string; worktree?: string; }
interface OpenCodeEventEnvelope { event?: { type?: string; properties?: Record<string, unknown> }; }
interface OpenCodeV2TextPart { type?: string; text?: string; }
interface OpenCodeV2ToolResult { output?: unknown; content?: string | Array<OpenCodeV2TextPart>; metadata?: Record<string, unknown>; }
interface OpenCodeV2BeforeEvent { tool: string; sessionID?: string; input?: Record<string, unknown>; }
interface OpenCodeV2AfterEvent { tool: string; sessionID?: string; input?: Record<string, unknown>; status?: string; result?: OpenCodeV2ToolResult; }
interface OpenCodeV2SessionContextEvent { sessionID?: string; system?: Array<{ type: string; text: string }>; }
interface OpenCodeV2IdleEvent { sessionID?: string; }

interface OpenCodeV2Context {
  location?: { directory?: string };
  tool?: {
    hook: <T = Record<string, unknown>>(name: string, cb: (ev: T) => Promise<void> | void) => Promise<unknown>;
  };
  session?: {
    hook: <T = Record<string, unknown>>(name: string, cb: (ev: T) => Promise<void> | void) => Promise<unknown>;
    synthetic: (input: { sessionID: string; text: string }) => Promise<unknown>;
  };
}

interface OpenCodeRuntimeState {
  cwd: string;
  pendingArgs: Map<string, Record<string, unknown>>;
  orientedSessions: Set<string>;
}

let cachedNomosBin = "";

/** Resolves standard Go/XDG fallback binary paths when GUI IDEs omit user PATH entries. */
function resolveFallbackNomosBinary(): string {
  const home = homedir();
  const candidates = [
    process.env.GOBIN ? join(process.env.GOBIN, "nomos") : "",
    join(home, "go", "bin", "nomos"),
    join(home, ".local", "bin", "nomos"),
    join(home, "bin", "nomos"),
  ];
  for (const candidate of candidates) {
    if (candidate && existsSync(candidate)) {
      return candidate;
    }
  }
  return "nomos";
}

/** Invokes a compiled Nomos hook subcommand synchronously with bounded latency. */
function runNomosHook(subcmd: string, payload: Record<string, unknown>): Record<string, unknown> | null {
  const bin = cachedNomosBin || "nomos";
  const opts = { input: JSON.stringify(payload), encoding: "utf8" as const, timeout: 5000 };
  let res = spawnSync(bin, ["hook", subcmd], opts);
  if (res.error && !cachedNomosBin) {
    const fallback = resolveFallbackNomosBinary();
    if (fallback !== "nomos") {
      cachedNomosBin = fallback;
      res = spawnSync(fallback, ["hook", subcmd], opts);
    }
  }
  if (res.error || res.status !== 0 || !res.stdout) {
    return null;
  }
  try {
    return JSON.parse(res.stdout.trim()) as Record<string, unknown>;
  } catch (err) {
    if (process.env.NOMOS_DEBUG_HOOKS === "1") {
      process.stderr.write(`[nomos-hook] malformed JSON from ${subcmd}: ${String(err)}\n`);
    }
    return null;
  }
}

/** Extracts systemMessage, additionalContext, or ephemeralMessage from a Nomos hook JSON payload. */
function extractAdvisoryText(parsed: Record<string, unknown> | null): string {
  if (!parsed) {
    return "";
  }
  const spec = parsed.hookSpecificOutput as Record<string, unknown> | undefined;
  if (spec && typeof spec.additionalContext === "string") {
    return spec.additionalContext.trim();
  }
  const steps = parsed.injectSteps as Array<Record<string, unknown>> | undefined;
  if (!Array.isArray(steps) || steps.length === 0) {
    return "";
  }
  const sys = steps[0].systemMessage as Record<string, unknown> | undefined;
  if (sys && typeof sys.systemMessage === "string") {
    return sys.systemMessage.trim();
  }
  return typeof steps[0].ephemeralMessage === "string" ? steps[0].ephemeralMessage.trim() : "";
}

/** Queries Nomos SessionStart orientation text for a given workspace directory and session ID. */
function fetchSessionStartText(cwd: string, sessionID: string): string {
  return extractAdvisoryText(
    runNomosHook("session-start", { hook_event_name: "SessionStart", session_id: sessionID, cwd }),
  );
}

/** Collects Turn-0 session-start orientation once per sessionID without burning an extra tool turn. */
function collectSessionStartOnce(cwd: string, oriented: Set<string>, sessionID: string): string {
  const key = sessionID || "__default__";
  if (oriented.has(key)) {
    return "";
  }
  oriented.add(key);
  return fetchSessionStartText(cwd, sessionID);
}

/** Caches Turn-0 session-start orientation per sessionID so OpenCode v2 system prompts remain cache-stable. */
function resolveCachedOrientation(cwd: string, cache: Map<string, string>, sessionID: string): string {
  const key = sessionID || "__default__";
  const existing = cache.get(key);
  if (existing !== undefined) {
    return existing;
  }
  const text = fetchSessionStartText(cwd, sessionID);
  cache.set(key, text);
  return text;
}

/** Resolves cached or live tool arguments without empty brace literals. */
function resolveToolArgs(raw: unknown): Record<string, unknown> {
  if (raw && typeof raw === "object" && !Array.isArray(raw)) {
    return raw as Record<string, unknown>;
  }
  return Object.create(null) as Record<string, unknown>;
}

/** Invokes Nomos pre-tool governance and throws a clean tool error when denied. */
function enforcePreToolDecision(
  cwd: string,
  sessionID: string,
  toolName: string,
  args: Record<string, unknown>,
): void {
  const parsed = runNomosHook("pre-tool", {
    hook_event_name: "tool.execute.before",
    session_id: sessionID,
    cwd,
    tool_name: toolName,
    tool_input: args,
  });
  if (parsed && parsed.decision === "deny") {
    const reason = typeof parsed.reason === "string" && parsed.reason !== ""
      ? parsed.reason
      : "Blocked by Nomos pre-tool governance.";
    throw new Error(reason);
  }
}

/** Evaluates pre-tool governance and throws on fail-closed deny decisions. */
function evaluateOpenCodeBefore(
  cwd: string,
  pendingArgs: Map<string, Record<string, unknown>>,
  input: OpenCodeHookInput,
  output?: OpenCodeBeforeOutput,
): void {
  const args = resolveToolArgs(output?.args);
  if (input.callID) {
    pendingArgs.set(input.callID, args);
  }
  enforcePreToolDecision(cwd, input.sessionID || "", input.tool, args);
}

/** Evaluates post-tool AST and host advisories plus Turn-0 orientation and appends non-empty guidance. */
function evaluateOpenCodeAfter(
  state: OpenCodeRuntimeState,
  input: OpenCodeHookInput,
  output?: OpenCodeAfterOutput,
): void {
  const cached = input.callID ? state.pendingArgs.get(input.callID) : undefined;
  if (input.callID) {
    state.pendingArgs.delete(input.callID);
  }
  const sid = input.sessionID || "";
  const orientation = collectSessionStartOnce(state.cwd, state.orientedSessions, sid);
  const parsed = runNomosHook("post-tool", {
    hook_event_name: "tool.execute.after",
    session_id: sid,
    cwd: state.cwd,
    tool_name: input.tool,
    tool_input: resolveToolArgs(cached),
    tool_response: output?.output || "",
  });
  const advisory = [orientation, extractAdvisoryText(parsed)].filter(Boolean).join("\n\n");
  if (advisory && output && typeof output.output === "string") {
    output.output = `${output.output}\n\n${advisory}`;
  }
}

/** Runs Nomos stop verification and returns the blocking reason when continuation is required. */
function resolveStopBlockReason(cwd: string, sessionID: string): string {
  const parsed = runNomosHook("stop", { hook_event_name: "Stop", session_id: sessionID, cwd });
  if (parsed && (parsed.decision === "block" || parsed.decision === "deny")) {
    return typeof parsed.reason === "string" && parsed.reason !== ""
      ? parsed.reason
      : "Blocked by Nomos stop verification.";
  }
  return "";
}

/** Evaluates anti-phantom stop verification when an OpenCode v1 session transitions to session.idle. */
function evaluateOpenCodeEvent(cwd: string, payload?: OpenCodeEventEnvelope): void {
  if (payload?.event?.type !== "session.idle") {
    return;
  }
  const props = payload.event.properties;
  const sid = props && typeof props.sessionID === "string" ? props.sessionID : "";
  const reason = resolveStopBlockReason(cwd, sid);
  if (reason) {
    throw new Error(reason);
  }
}

/** Extracts flattened text and exit-code context from an OpenCode v2 Tool.Result object. */
function extractV2ToolResponseText(result?: OpenCodeV2ToolResult): string {
  if (!result) {
    return "";
  }
  let text = "";
  if (typeof result.content === "string") {
    text = result.content;
  } else if (Array.isArray(result.content)) {
    text = result.content
      .map((part) => (part && typeof part.text === "string" ? part.text : ""))
      .filter(Boolean)
      .join("\n");
  } else if (typeof result.output === "string") {
    text = result.output;
  }
  const outObj = result.output as Record<string, unknown> | undefined;
  if (outObj && typeof outObj === "object" && typeof outObj.exitCode === "number" && outObj.exitCode !== 0) {
    const marker = `Exit code: ${outObj.exitCode}`;
    if (!text.includes(marker)) {
      text = text ? `${text}\n${marker}` : marker;
    }
  }
  return text;
}

/** Appends a Nomos post-tool advisory onto an OpenCode v2 Tool.Result payload. */
function appendV2ResultAdvisory(ev: OpenCodeV2AfterEvent, advisory: string): void {
  if (!advisory || !ev.result) {
    return;
  }
  if (Array.isArray(ev.result.content)) {
    ev.result = { ...ev.result, content: [...ev.result.content, { type: "text", text: `\n\n${advisory}` }] };
  } else if (typeof ev.result.content === "string") {
    ev.result = { ...ev.result, content: `${ev.result.content}\n\n${advisory}` };
  } else if (typeof ev.result.output === "string") {
    ev.result = { ...ev.result, output: `${ev.result.output}\n\n${advisory}` };
  }
}

/** Evaluates post-tool advisories for OpenCode v2 completed tool executions. */
function evaluateOpenCodeV2After(cwd: string, ev: OpenCodeV2AfterEvent): void {
  if (ev.status !== "completed" || !ev.result) {
    return;
  }
  const parsed = runNomosHook("post-tool", {
    hook_event_name: "tool.execute.after",
    session_id: String(ev.sessionID || ""),
    cwd,
    tool_name: ev.tool,
    tool_input: resolveToolArgs(ev.input),
    tool_response: extractV2ToolResponseText(ev.result),
  });
  appendV2ResultAdvisory(ev, extractAdvisoryText(parsed));
}

/** Registers OpenCode v2 (`@opencode/cli@2`) context, pre/post tool, and idle synthetic hooks. */
async function setupOpenCodeV2(ctx: OpenCodeV2Context): Promise<void> {
  const cwd = ctx?.location?.directory || process.cwd();
  const orientationCache = new Map<string, string>();

  if (ctx?.session?.hook) {
    await ctx.session.hook("context", async (req: OpenCodeV2SessionContextEvent) => {
      const text = resolveCachedOrientation(cwd, orientationCache, String(req?.sessionID || ""));
      if (text && Array.isArray(req?.system)) {
        req.system.push({ type: "text", text });
      }
    });
    await ctx.session.hook("experimental.idle", async (ev: OpenCodeV2IdleEvent) => {
      const sid = String(ev?.sessionID || "");
      const reason = resolveStopBlockReason(cwd, sid);
      if (reason && sid && ctx.session?.synthetic) {
        await ctx.session.synthetic({ sessionID: sid, text: reason });
      }
    });
  }

  if (ctx?.tool?.hook) {
    await ctx.tool.hook("execute.before", async (ev: OpenCodeV2BeforeEvent) => {
      enforcePreToolDecision(cwd, String(ev?.sessionID || ""), ev.tool, resolveToolArgs(ev.input));
    });
    await ctx.tool.hook("execute.after", async (ev: OpenCodeV2AfterEvent) => {
      evaluateOpenCodeV2After(cwd, ev);
    });
  }
}

/** Detects OpenCode v2 host runtime (`@opencode/plugin` virtual module or `NOMOS_OPENCODE_API=v2`). */
async function isOpenCodeV2Runtime(): Promise<boolean> {
  if (process.env.NOMOS_OPENCODE_API === "v2") {
    return true;
  }
  try {
    const mod = (await import("@opencode/plugin")) as { Plugin?: { define?: unknown } };
    return Boolean(mod && typeof mod.Plugin?.define === "function");
  } catch (err) {
    if (process.env.NOMOS_DEBUG_HOOKS === "1") {
      process.stderr.write(`[nomos-hook] @opencode/plugin unavailable (OpenCode 1.x mode): ${String(err)}\n`);
    }
    return false;
  }
}

/** OpenCode 1.x callable plugin factory (Law 1, Law 2 & Law 3). */
export const NomosGovernancePlugin = async (ctx?: OpenCodePluginContext) => {
  const state: OpenCodeRuntimeState = {
    cwd: ctx?.worktree || ctx?.directory || process.cwd(),
    pendingArgs: new Map<string, Record<string, unknown>>(),
    orientedSessions: new Set<string>(),
  };
  return {
    "tool.execute.before": async (input: OpenCodeHookInput, output: OpenCodeBeforeOutput) => {
      evaluateOpenCodeBefore(state.cwd, state.pendingArgs, input, output);
    },
    "tool.execute.after": async (input: OpenCodeHookInput, output: OpenCodeAfterOutput) => {
      evaluateOpenCodeAfter(state, input, output);
    },
    "event": async (payload?: OpenCodeEventEnvelope) => {
      evaluateOpenCodeEvent(state.cwd, payload);
    },
  };
};

const nomosV2Plugin = { id: "nomos-governance", setup: setupOpenCodeV2 };
const openCodeV2Detected = await isOpenCodeV2Runtime();

export default openCodeV2Detected ? nomosV2Plugin : NomosGovernancePlugin;
// NOMOS_OPEN_CORE_PLUGIN_END
