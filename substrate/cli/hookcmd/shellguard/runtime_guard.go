package shellguard

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
)

var (
	opaqueBinaryReadExts = map[string]bool{
		".mp4": true, ".mkv": true, ".avi": true, ".mov": true, ".webm": true,
		".mp3": true, ".wav": true, ".flac": true, ".ogg": true,
		".bin": true, ".so": true, ".dylib": true, ".dll": true, ".exe": true,
		".o": true, ".a": true, ".pyc": true, ".wasm": true, ".class": true,
		".pt": true, ".pth": true, ".onnx": true, ".safetensors": true, ".gguf": true,
		".h5": true, ".hdf5": true, ".npy": true, ".npz": true, ".pkl": true, ".pickle": true,
		".parquet": true, ".feather": true, ".sqlite": true, ".sqlite3": true, ".db": true,
		".gz": true, ".tgz": true, ".bz2": true, ".xz": true, ".zst": true,
		".tar": true, ".zip": true, ".7z": true, ".rar": true, ".iso": true, ".qcow2": true, ".img": true,
	}
	geminiInlineMediaExts = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
		".bmp": true, ".tiff": true, ".tif": true, ".ico": true, ".pdf": true,
	}
	interactiveEditors = map[string]bool{
		"vim": true, "nvim": true, "vi": true, "nano": true,
	}
	interactivePagersAndMonitors = map[string]bool{
		"less": true, "more": true, "htop": true, "watch": true,
	}
	psFullCmdlineRe       = regexp.MustCompile(`(?i)\bps\b[^\n;|&]*(?:\baux\b|(?:^|\s)-[a-zA-Z]*f[a-zA-Z]*\b|\b(?:args|command|cmd)\b)`)
	standaloneKillCmdRe   = regexp.MustCompile(`(?i)(?:^|[\s;|&$(` + "`" + `])(?:/bin/|/usr/bin/)?kill(?:\s|$|[;|&)])`)
	agentSelfFilterRe     = regexp.MustCompile(`(?i)(?:grep\s+-[a-zA-Z]*v[^\n|]*(?:claude|codex|gemini|opencode|ppid|\$\$)|(?:!~|!=)[^\n|]*(?:claude|codex|gemini|opencode)|\bPPID\b|\$\$)`)
	unsafeAnchoredAgentRe = regexp.MustCompile(`(?i)^\^/?(?:usr/bin/|bin/|usr/local/bin/)?(?:claude|node|codex|gemini|opencode|bash|sh|dash|zsh)(?:\b|$)`)
	pkillValueFlags       = map[string]bool{
		"-u": true, "-U": true, "-G": true, "-P": true, "-g": true,
		"-s": true, "-t": true, "-F": true, "--signal": true, "--ns": true, "--nslist": true,
	}
)

func isNativeTextReadTool(toolName string) bool {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	return lower == "read" || lower == "read_file"
}

// EvaluateBinaryReadGuard blocks native text read tools from ingesting opaque binary or Gemini media files.
func EvaluateBinaryReadGuard(p *HookPayload, sandboxMode bool) HookDecision {
	if p == nil || p.TargetFile == "" || !isNativeTextReadTool(p.ToolName) {
		return AllowDecision()
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(p.TargetFile)))
	if ext == "" {
		return AllowDecision()
	}
	if opaqueBinaryReadExts[ext] {
		return DenyDecision(fmt.Sprintf(
			"❌ [NOMOS INTERCEPT] Binary Context Guard (Law 7): Native text read tool '%s' cannot safely ingest binary/archive artifact '%s' (%s). Inspect metadata or parse structured records via shell utilities (e.g. file, python3, sqlite3, ffprobe, tar -tf, unzip -l) instead.",
			p.ToolName, filepath.Base(p.TargetFile), ext,
		))
	}
	guardGeminiMedia := sandboxMode || strings.TrimSpace(os.Getenv("NOMOS_GUARD_GEMINI_INLINE_MEDIA")) == "1"
	if p.IsGeminiEvent && guardGeminiMedia && geminiInlineMediaExts[ext] {
		return DenyDecision(fmt.Sprintf(
			"❌ [NOMOS INTERCEPT] Gemini Inline-Media Guard (Law 7): Direct read_file on '%s' (%s) triggers a headless Gemini CLI Vertex HTTP 400 turn-serialization error. Inspect, OCR, or parse this file via run_shell_command using python3 (PIL, cv2, numpy, pypdf) or CLI tools instead.",
			filepath.Base(p.TargetFile), ext,
		))
	}
	return AllowDecision()
}

// EvaluateInteractiveCommandGuard blocks foreground interactive editors, pagers, and unbounded follow commands.
func EvaluateInteractiveCommandGuard(cmdLine string) HookDecision {
	for _, seg := range capbac.SplitUnquotedChainClauses(cmdLine) {
		trimmed := strings.TrimSpace(seg)
		if trimmed == "" || isBackgroundSegment(trimmed) {
			continue
		}
		if offender := detectHangingForegroundSegment(trimmed); offender != "" {
			return DenyDecision(fmt.Sprintf(
				"❌ [NOMOS INTERCEPT] Headless Hang Guard (Law 7): Foreground interactive or unbounded follow command ('%s') hangs non-TTY sandbox execution until timeout. Use bounded flags (e.g. tail -n 100, top -b -n 1, timeout 10s ...) or non-interactive file tools instead.",
				offender,
			))
		}
	}
	return AllowDecision()
}

func isBackgroundSegment(seg string) bool {
	return strings.HasSuffix(seg, "&") && !strings.HasSuffix(seg, "&&")
}

func detectHangingForegroundSegment(seg string) string {
	pipes := capbac.SplitUnquotedPipes(seg)
	if len(pipes) == 0 {
		return ""
	}
	words := strings.Fields(pipes[0])
	cmdIdx := SkipCommandPrefixes(words)
	if cmdIdx >= len(words) {
		return ""
	}
	exe := filepath.Base(strings.Trim(words[cmdIdx], "\"'"))
	if exe == "timeout" {
		return ""
	}
	args := words[cmdIdx+1:]
	if hasHelpOrVersionFlag(args) {
		return ""
	}
	return classifyInteractiveExe(exe, args, pipes[1:])
}

func classifyInteractiveExe(exe string, args, downstreamPipes []string) string {
	if interactiveEditors[exe] && !hasBatchEditorFlag(args) {
		return exe
	}
	if interactivePagersAndMonitors[exe] {
		return exe
	}
	if exe == "top" && !hasShortOrLongFlag(args, "-b", "--batch") {
		return "top"
	}
	if (exe == "tail" || exe == "journalctl") && hasFollowFlag(args) && !pipesIntoHead(downstreamPipes) {
		return exe + " -f"
	}
	return ""
}

// SkipCommandPrefixes advances past leading sudo/env/nohup/command wrappers and KEY=VAL assignments.
func SkipCommandPrefixes(words []string) int {
	i := 0
	for i < len(words) {
		w := words[i]
		if w != "timeout" && capbac.IsShellWrapperBinary(w) {
			i++
			continue
		}
		if strings.Contains(w, "=") && !strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "/") {
			i++
			continue
		}
		break
	}
	return i
}

func hasHelpOrVersionFlag(args []string) bool {
	for _, a := range args {
		if a == "--help" || a == "-h" || a == "--version" || a == "-V" {
			return true
		}
	}
	return false
}

func hasBatchEditorFlag(args []string) bool {
	for _, a := range args {
		if a == "-e" || a == "-es" || a == "-Es" || a == "+q" || a == "+qa!" {
			return true
		}
	}
	return false
}

func hasShortOrLongFlag(args []string, shortFlag, longFlag string) bool {
	shortCh := strings.TrimPrefix(shortFlag, "-")
	for _, a := range args {
		if a == shortFlag || a == longFlag {
			return true
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a[1:], shortCh) {
			return true
		}
	}
	return false
}

func hasFollowFlag(args []string) bool {
	for _, a := range args {
		if a == "-f" || a == "-F" || strings.HasPrefix(a, "--follow") {
			return true
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsAny(a[1:], "fF") {
			return true
		}
	}
	return false
}

func pipesIntoHead(downstream []string) bool {
	for _, stage := range downstream {
		fields := strings.Fields(stage)
		idx := SkipCommandPrefixes(fields)
		if idx < len(fields) && filepath.Base(fields[idx]) == "head" {
			return true
		}
	}
	return false
}

// EvaluateSelfKillGuard denies broad process-cmdline kill commands that can match
// the parent agent harness prompt argv inside benchmark containers and self-SIGKILL.
func EvaluateSelfKillGuard(cmdLine string) HookDecision {
	safeCmd := StripSafeFileWriteHeredocBodies(cmdLine)
	if strings.TrimSpace(safeCmd) == "" {
		return AllowDecision()
	}
	for _, clause := range capbac.SplitUnquotedChainClauses(safeCmd) {
		if offender := detectSelfKillClause(clause); offender != "" {
			return DenyDecision(fmt.Sprintf(
				"❌ [NOMOS INTERCEPT] Container Self-SIGKILL Guard (Law 7): Broad cmdline process kill ('%s') matches the parent agent harness prompt argv and self-terminates the session. Target the bound port ('fuser -k <port>/tcp' or 'lsof -ti :<port> | xargs -r kill'), kill a tracked child PID ('$!'), or anchor to the runtime binary ('pkill -f \"^python3 <script>\"').",
				offender,
			))
		}
	}
	return AllowDecision()
}

func detectSelfKillClause(clause string) string {
	trimmed := strings.TrimSpace(clause)
	if trimmed == "" {
		return ""
	}
	if isUnsafePsCmdlineKill(trimmed) {
		return "ps ... | kill (unfiltered cmdline)"
	}
	return detectUnsafeFullCmdlinePkill(trimmed)
}

func isUnsafePsCmdlineKill(clause string) bool {
	return psFullCmdlineRe.MatchString(clause) &&
		standaloneKillCmdRe.MatchString(clause) &&
		!agentSelfFilterRe.MatchString(clause)
}

func detectUnsafeFullCmdlinePkill(clause string) string {
	clauseHasKill := standaloneKillCmdRe.MatchString(clause)
	for _, inv := range ExtractAllContainerCommandInvocations(clause) {
		exe := strings.ToLower(filepath.Base(strings.TrimSpace(inv.Exe)))
		if exe != "pkill" && !(exe == "pgrep" && clauseHasKill) {
			continue
		}
		if hasFullCmdlineFlag(inv.Args) && !isSafeAnchoredRuntimePattern(extractPkillPatternArg(inv.Args)) {
			return exe + " -f"
		}
	}
	return ""
}

func hasFullCmdlineFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "-f" || a == "--full" {
			return true
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a[1:], "f") {
			return true
		}
	}
	return false
}

func extractPkillPatternArg(args []string) string {
	afterDash := false
	for i := 0; i < len(args); i++ {
		a := strings.TrimSpace(args[i])
		if a == "" {
			continue
		}
		if !afterDash && a == "--" {
			afterDash = true
			continue
		}
		if !afterDash && pkillValueFlags[a] {
			i++
			continue
		}
		if !afterDash && strings.HasPrefix(a, "-") {
			continue
		}
		return strings.Trim(a, "\"'")
	}
	return ""
}

func isSafeAnchoredRuntimePattern(pattern string) bool {
	if !strings.HasPrefix(pattern, "^") || len(pattern) <= 1 {
		return false
	}
	return !unsafeAnchoredAgentRe.MatchString(pattern)
}
