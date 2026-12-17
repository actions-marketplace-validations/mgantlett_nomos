// @intent task_lifecycle_cli_spec.md
// @intent nomos_hermetic_worktree_spec.md
package shellguard

import (
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/capbac/agentingress"
)

var (
	inlineQuotedLiteralRe = regexp.MustCompile(`['"]([^'"\n\r]{2,200})['"]`)
	inlineWriteVerbHints  = []string{
		"write(", "writetext", "write_text", "write_bytes", "writefile",
		"appendfile", "shutil.", "os.replace", "os.rename", "copyfile", "symlink",
		"unlink", "fs.cp", "fs.rm", "file.write", "io.write", "chmod",
		",'w'", ", 'w'", ",\"w\"", ", \"w\"", ",'a'", ", 'a'", ",\"a\"", ", \"a\"",
	}
)

var mutatingShellHints = []string{
	">", "tee ", "sed ", "perl ", "cat ", "python", "node", "ruby",
	"cp ", "mv ", "patch", "apply", "touch ", "sh ", "bash ", "gofmt", "ruff", "black",
}

// TrackedRedirect pairs an unquoted shell output redirect target with the effective working directory at that segment.
type TrackedRedirect struct {
	Target string
	Cwd    string
}

// IsPotentialMutatingShellCommand reports whether cmdLine contains shell redirection or file-modifying tool tokens.
func IsPotentialMutatingShellCommand(cmdLine string) bool {
	lower := strings.ToLower(strings.TrimSpace(cmdLine))
	if lower == "" {
		return false
	}
	for _, hint := range mutatingShellHints {
		if strings.Contains(lower, hint) {
			return true
		}
	}
	return false
}

// ExtractTrackedShellRedirects walks compound shell segments, nested command substitutions, and cd transitions
// while stripping non-shell heredoc bodies so only genuine output redirect targets are returned.
func ExtractTrackedShellRedirects(cmdLine, baseCwd string) []TrackedRedirect {
	if !strings.Contains(cmdLine, ">") {
		return nil
	}
	sanitized := stripNonShellHeredocBodies(cmdLine)
	if !strings.Contains(sanitized, ">") {
		return nil
	}
	var out []TrackedRedirect
	collectTrackedRedirects(sanitized, ResolveInitialEvalDir(baseCwd), 0, &out)
	return out
}

func collectTrackedRedirects(sanitized, startCwd string, depth int, out *[]TrackedRedirect) {
	if depth > 4 {
		return
	}
	cwd := startCwd
	for _, rawSeg := range capbac.SplitUnquotedShellSegments(sanitized) {
		segs, subs := capbac.ParseShellCommandSegments(rawSeg)
		for _, sub := range subs {
			collectTrackedRedirects(sub, cwd, depth+1, out)
		}
		if len(segs) > 0 {
			if nextCwd, ok := capbac.MatchCdCommand(segs[0], cwd); ok {
				cwd = nextCwd
				continue
			}
		}
		for _, target := range capbac.ExtractUnquotedRedirectTargets(rawSeg) {
			if !isBenignRedirectSink(target) {
				*out = append(*out, TrackedRedirect{Target: target, Cwd: cwd})
			}
		}
	}
}

func isBenignRedirectSink(raw string) bool {
	return raw == "" || raw == "-" || strings.HasPrefix(raw, "&") || strings.Contains(raw, "$") || strings.HasPrefix(raw, "/dev/")
}

func stripNonShellHeredocBodies(cmdLine string) string {
	if !strings.Contains(cmdLine, "<<") || !strings.Contains(cmdLine, "\n") {
		return cmdLine
	}
	var b strings.Builder
	activeDelim := ""
	for idx, line := range strings.Split(cmdLine, "\n") {
		if activeDelim != "" {
			if strings.TrimSpace(line) == activeDelim {
				activeDelim = ""
			}
			continue
		}
		if idx > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
		if delim := capbac.FindUnquotedHeredocTag(line); delim != "" && !headerInvokesShellInterpreter(line) {
			activeDelim = delim
		}
	}
	return b.String()
}

func headerInvokesShellInterpreter(headerLine string) bool {
	for _, clause := range capbac.SplitUnquotedShellSegments(headerLine) {
		exe, rawExe, rawArgs := ExtractLeadingExeAndArgs(strings.TrimSpace(clause))
		if (rawExe != "" || len(rawArgs) > 0) && isShellWrapperExe(exe) {
			return true
		}
	}
	return false
}

// ExtractShellMutationTargets parses shell redirections and in-place file mutation commands
// to return candidate file paths modified by cmdLine.
func ExtractShellMutationTargets(cmdLine string) []string {
	cleaned := StripSafeFileWriteHeredocBodies(cmdLine)
	if strings.TrimSpace(cleaned) == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	appendUnique := func(items []string) {
		for _, raw := range items {
			cand := cleanShellTargetToken(raw)
			if cand != "" && !seen[cand] {
				seen[cand] = true
				out = append(out, cand)
			}
		}
	}
	for _, inv := range ExtractAllContainerCommandInvocations(cleaned) {
		appendUnique(capbac.ExtractUnquotedRedirectTargets(inv.Raw))
		appendUnique(extractCommandMutationTargets(inv.Exe, inv.Args))
	}
	return out
}

func cleanShellTargetToken(raw string) string {
	tok := strings.Trim(strings.TrimSpace(raw), `"'`)
	if isBenignRedirectSink(tok) {
		return ""
	}
	return tok
}

func extractCommandMutationTargets(exe string, args []string) []string {
	switch exe {
	case "tee", "rm", "touch":
		return collectPositionalArgs(args, nil)
	case "truncate":
		return collectPositionalArgs(args, map[string]bool{"-s": true, "--size": true, "-r": true, "--reference": true})
	case "cp", "mv", "ln":
		return extractCopyMoveTarget(args)
	case "install":
		return extractInstallTarget(args)
	case "sed":
		return extractSedInPlaceTargets(args)
	case "perl":
		return append(extractPerlInPlaceTargets(args), extractInlineInterpreterWriteTargets(exe, args)...)
	case "python", "python3", "node", "bun", "ruby":
		return extractInlineInterpreterWriteTargets(exe, args)
	default:
		return nil
	}
}

func extractInstallTarget(args []string) []string {
	pos := collectPositionalArgs(args, map[string]bool{
		"-m": true, "-o": true, "-g": true, "-S": true, "-t": true, "--target-directory": true,
	})
	if len(pos) < 2 {
		return nil
	}
	return []string{pos[len(pos)-1]}
}

func extractInlineInterpreterWriteTargets(exe string, args []string) []string {
	body := extractInlineScriptBody(exe, args)
	if body == "" || !inlineScriptMutatesFiles(body) {
		return nil
	}
	return extractQuotedControlPlaneTargets(body)
}

func extractInlineScriptBody(exe string, args []string) string {
	for i := 0; i < len(args); i++ {
		flag := args[i]
		if (exe == "python" || exe == "python3") && flag == "-c" && i+1 < len(args) {
			return args[i+1]
		}
		if (flag == "-e" || flag == "-E" || flag == "--eval") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func inlineScriptMutatesFiles(body string) bool {
	lower := strings.ToLower(body)
	for _, hint := range inlineWriteVerbHints {
		if strings.Contains(lower, hint) {
			return true
		}
	}
	return false
}

func extractQuotedControlPlaneTargets(body string) []string {
	matches := inlineQuotedLiteralRe.FindAllStringSubmatch(body, -1)
	var out []string
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		cand := strings.TrimSpace(m[1])
		if isInlineProtectedTarget(cand) {
			out = append(out, cand)
		}
	}
	return out
}

func isInlineProtectedTarget(cand string) bool {
	norm := strings.ToLower(agentingress.NormalizeRelSlash(cand))
	if norm == "" || strings.HasPrefix(norm, "http://") || strings.HasPrefix(norm, "https://") {
		return false
	}
	if agentingress.IsAgentControlPlaneRelPath(norm) {
		return true
	}
	return norm == "nomos.yaml" || norm == "nomos.baseline.json" || strings.HasPrefix(norm, ".git/")
}

func collectPositionalArgs(args []string, valueFlags map[string]bool) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || isRedirArg(a) {
			continue
		}
		if strings.HasPrefix(a, "-") {
			if valueFlags[a] {
				i++
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func extractCopyMoveTarget(args []string) []string {
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if (a == "-t" || a == "--target-directory") && i+1 < len(args) {
			return []string{args[i+1]}
		}
		if !strings.HasPrefix(a, "-") && !isRedirArg(a) {
			pos = append(pos, a)
		}
	}
	if len(pos) < 2 {
		return nil
	}
	return []string{pos[len(pos)-1]}
}

func extractSedInPlaceTargets(args []string) []string {
	inPlace, hasExpr := false, false
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if isSedInPlaceFlag(a) {
			inPlace = true
			if a == "-i" && i+1 < len(args) && args[i+1] == "" {
				i++
			}
			continue
		}
		if a == "-e" || a == "-f" {
			hasExpr = true
			i++
			continue
		}
		if !strings.HasPrefix(a, "-") && !isRedirArg(a) {
			pos = append(pos, a)
		}
	}
	if !inPlace {
		return nil
	}
	if !hasExpr && len(pos) > 0 {
		return pos[1:]
	}
	return pos
}

func extractPerlInPlaceTargets(args []string) []string {
	inPlace := false
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-e" || a == "-E" || a == "-I" || a == "-M" {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a, 'i') {
			inPlace = true
			continue
		}
		if !strings.HasPrefix(a, "-") && !isRedirArg(a) {
			pos = append(pos, a)
		}
	}
	if !inPlace {
		return nil
	}
	return pos
}

func isSedInPlaceFlag(a string) bool {
	return a == "-i" || strings.HasPrefix(a, "-i") || a == "--in-place" || strings.HasPrefix(a, "--in-place=")
}

func isRedirArg(a string) bool {
	return strings.HasPrefix(a, ">") || strings.HasPrefix(a, "<")
}
