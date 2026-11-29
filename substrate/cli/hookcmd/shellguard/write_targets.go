// Package shellguard extracts file write targets from POSIX shell commands
// so PreToolUse worktree scope, oracle, role, and ask_first_paths fences cover shell edits.
// @intent task_lifecycle_cli_spec.md
package shellguard

import (
	"regexp"
	"strings"
)

var shellRedirTargetRe = regexp.MustCompile(`(?:^|[^<])(?:[0-9&])?>[>|]?\s*(?:"([^"]+)"|'([^']+)'|([^\s;&|<>]+))`)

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
		appendUnique(extractRedirectionTargets(inv.Raw))
		appendUnique(extractCommandMutationTargets(inv.Exe, inv.Args))
	}
	return out
}

func cleanShellTargetToken(raw string) string {
	tok := strings.Trim(strings.TrimSpace(raw), `"'`)
	if tok == "" || tok == "-" || tok == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(tok, "&") || strings.HasPrefix(tok, "$") {
		return ""
	}
	return tok
}

func extractRedirectionTargets(seg string) []string {
	unquoted := maskQuotedShellStrings(seg)
	matches := shellRedirTargetRe.FindAllStringSubmatch(unquoted, -1)
	if len(matches) == 0 {
		return nil
	}
	var out []string
	for _, m := range matches {
		if target := firstNonEmptyGroup(m[1], m[2], m[3]); target != "" {
			out = append(out, target)
		}
	}
	return out
}

func maskQuotedShellStrings(seg string) string {
	var b strings.Builder
	b.Grow(len(seg))
	var quote byte
	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if quote != 0 {
			if ch == '\\' && quote != '\'' && i+1 < len(seg) {
				b.WriteByte(ch)
				i++
				b.WriteByte(seg[i])
				continue
			}
			if ch == quote {
				quote = 0
				b.WriteByte(ch)
				continue
			}
			if ch == '>' || ch == '<' {
				b.WriteByte(' ')
				continue
			}
			b.WriteByte(ch)
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func firstNonEmptyGroup(a, b, c string) string {
	if a != "" {
		return a
	}
	if b != "" {
		return b
	}
	return c
}

func extractCommandMutationTargets(exe string, args []string) []string {
	switch exe {
	case "tee", "rm", "touch":
		return collectPositionalArgs(args, nil)
	case "truncate":
		return collectPositionalArgs(args, map[string]bool{"-s": true, "--size": true, "-r": true, "--reference": true})
	case "cp", "mv":
		return extractCopyMoveTarget(args)
	case "sed":
		return extractSedInPlaceTargets(args)
	case "perl":
		return extractPerlInPlaceTargets(args)
	default:
		return nil
	}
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
		if strings.HasPrefix(a, "-") || isRedirArg(a) {
			continue
		}
		pos = append(pos, a)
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
