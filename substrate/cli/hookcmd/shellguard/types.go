// Package shellguard provides normalized PreToolUse hook payload types, POSIX shell
// invocation scanners, headless hang/binary guards, and Nomos install airlocks.
package shellguard

import (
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

// ReadOnlyTools enumerates read-only agent tool names across supported harnesses.
var ReadOnlyTools = map[string]bool{
	"read": true, "read_file": true, "view_file_outline": true, "view_code_item": true,
	"grep_search": true, "find_by_name": true, "list_dir": true, "list_directory": true, "list": true,
	"glob": true, "grep": true, "search_file_content": true, "lsp": true,
	"bash": true, "run_command": true, "execute_command": true, "run_shell_command": true,
}

// IsReadOnlyTool reports whether toolName is a non-mutating read, MCP read, or shell inspection tool.
func IsReadOnlyTool(toolName string) bool {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	if mcpInv, ok := capbac.ParseMCPInvocation(lower, "", ""); ok {
		return mcpInv.Mode == capbac.MCPModeRead
	}
	return ReadOnlyTools[lower]
}

// IsPythonExe reports whether baseExe names a standard Python interpreter binary.
func IsPythonExe(baseExe string) bool {
	return baseExe == "python" || baseExe == "python3" || strings.HasPrefix(baseExe, "python3.")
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
