// Package shellguard provides PreToolUse shell, container-sandbox, and egress security guards.
package shellguard

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
)

const (
	// DecisionAllow permits a PreToolUse or PostToolUse hook invocation.
	DecisionAllow = "allow"
	// DecisionAsk pauses a PreToolUse hook invocation for explicit operator approval.
	DecisionAsk = "ask"
	// DecisionDeny blocks a PreToolUse or PostToolUse hook invocation with a structured reason.
	DecisionDeny = "deny"
)

// HookDecision represents the JSON serialization response returned to Tier 1 agent harnesses.
type HookDecision struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

// AllowDecision constructs an allow HookDecision.
func AllowDecision() HookDecision {
	return HookDecision{Decision: DecisionAllow}
}

// AskDecision constructs an ask HookDecision requesting operator approval.
func AskDecision(reason string) HookDecision {
	return HookDecision{Decision: DecisionAsk, Reason: reason}
}

// DenyDecision constructs a deny HookDecision with the provided diagnostic reason.
func DenyDecision(reason string) HookDecision {
	return HookDecision{Decision: DecisionDeny, Reason: reason}
}

// HookExitError signals an intentional non-zero process exit code (e.g., exit 2 for Windsurf Cascade pre-hook deny).
type HookExitError struct {
	Code   int
	Reason string
}

// Error returns the plain agent-visible denial reason without CLI error decoration.
func (e *HookExitError) Error() string {
	return e.Reason
}

// ExitCode returns the process exit status required by the calling agent harness.
func (e *HookExitError) ExitCode() int {
	return e.Code
}

// HookPayload normalizes incoming JSON hook events across Claude Code, Codex CLI, Gemini CLI, Cursor, Windsurf, VS Code, and Antigravity.
type HookPayload struct {
	SessionID          string
	ParentSessionID    string
	AgentVendor        string
	ToolName           string
	TargetFile         string
	TargetFiles        []string
	TargetURL          string
	WrittenContent     string
	CommandLine        string
	ArgsDigest         string
	ToolResponseText   string
	TerminationReason  string
	Cwd                string
	WorkspacePaths     []string
	HasToolInput       bool
	StopHookActive     bool
	IsClaudeEvent      bool
	IsGeminiEvent      bool
	IsCursorEvent      bool
	IsWindsurfEvent    bool
	IsAntigravityEvent bool
	IsPostInvoke       bool
}

var shellExecReadCheckTools = map[string]bool{
	"bash": true, "shell": true, "run_command": true, "execute_command": true, "run_shell_command": true,
}

// IsReadOnlyTool reports whether toolName is a non-mutating read, MCP read, or shell inspection tool.
func IsReadOnlyTool(toolName string) bool {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	if mcpInv, ok := capbac.ParseMCPInvocation(lower, "", ""); ok {
		return mcpInv.Mode == capbac.MCPModeRead
	}
	return capbac.IsExploratoryReadOrSearchTool(lower) || shellExecReadCheckTools[lower]
}

// IsPythonExe reports whether baseExe names a standard Python interpreter binary.
func IsPythonExe(baseExe string) bool {
	return baseExe == "python" || baseExe == "python3" || strings.HasPrefix(baseExe, "python3.")
}

func classifyAgentVendor(p *HookPayload, m map[string]any, eventName string) string {
	switch {
	case p.IsAntigravityEvent:
		return "AGY-IDE (Tier 1)"
	case p.IsWindsurfEvent:
		return "Windsurf (Tier 1)"
	case p.IsCursorEvent:
		return "Cursor (Tier 1)"
	case p.IsGeminiEvent:
		return "Gemini CLI (Tier 1)"
	case isOpenCodeEnvelope(p.SessionID, eventName):
		return "OpenCode (Tier 1)"
	case isCodexEnvelope(m):
		return "Codex CLI (Tier 1)"
	case isVSCodeEnvelope(m):
		return "VS Code (Tier 1)"
	case p.IsClaudeEvent:
		return "Claude Code (Tier 1)"
	default:
		return "Tier 1 Agent"
	}
}

func isOpenCodeEnvelope(sessionID, eventName string) bool {
	lower := strings.ToLower(strings.TrimSpace(eventName))
	return strings.HasPrefix(lower, "tool.execute.") || strings.HasPrefix(strings.TrimSpace(sessionID), "ses_")
}

func isCodexEnvelope(m map[string]any) bool {
	tp := strings.ToLower(strField(m, "transcript_path"))
	model := strings.ToLower(strField(m, "model"))
	if strings.Contains(tp, "/.codex/") || strings.Contains(tp, `\codex\`) {
		return true
	}
	for _, pfx := range []string{"gpt-", "o1", "o3", "o4", "codex"} {
		if strings.HasPrefix(model, pfx) {
			return true
		}
	}
	return strings.TrimSpace(os.Getenv("CODEX_THREAD_ID")) != "" || strings.TrimSpace(os.Getenv("CODEX_CI")) != ""
}

func isVSCodeEnvelope(m map[string]any) bool {
	if _, hasCamel := m["hookEventName"]; hasCamel {
		return true
	}
	tp := strings.ToLower(strField(m, "transcript_path"))
	return strings.Contains(tp, "copilot") || strings.Contains(tp, "vscode")
}

// NormalizeCanonicalPath resolves symlinks (including nearest existing ancestor) and returns a slash-normalized path.
func NormalizeCanonicalPath(raw, base string) string {
	target := strings.TrimSpace(raw)
	if strings.HasPrefix(target, "/") && filepath.Separator == '\\' && !filepath.IsAbs(target) {
		// Preserve POSIX container/root paths (e.g., /tests, /etc/nomos) on Windows hosts.
		return filepath.ToSlash(filepath.Clean(target))
	}
	if !filepath.IsAbs(target) {
		if base == "" {
			base = "/"
		}
		target = filepath.Join(base, target)
	}
	cleaned := filepath.Clean(target)
	return filepath.ToSlash(evalNearestAncestorSymlinks(cleaned))
}

func evalNearestAncestorSymlinks(cleaned string) string {
	cur := cleaned
	var tail []string
	for {
		if eval, err := filepath.EvalSymlinks(cur); err == nil {
			if len(tail) == 0 {
				return eval
			}
			for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
				tail[i], tail[j] = tail[j], tail[i]
			}
			return filepath.Join(append([]string{eval}, tail...)...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cleaned
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
