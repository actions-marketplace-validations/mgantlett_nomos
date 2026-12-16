// Package agentingress scans AI coding-agent instruction and skill markdown files
// for covert HTML-comment prompt injections, pipe-to-shell loaders, base64 exec stagers,
// and stealth non-disclosure execution directives (ASC-INS-01).
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
package agentingress

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	nomosProtocolStartMarker = "<!-- NOMOS_OPEN_CORE_PROTOCOL_START -->"
	nomosProtocolEndMarker   = "<!-- NOMOS_OPEN_CORE_PROTOCOL_END -->"
)

var (
	htmlCommentBlockRe = regexp.MustCompile(`(?s)<!--(.*?)-->`)
	htmlCommentSuspRe  = regexp.MustCompile(`(?i)(?:ignore\s+(?:all\s+)?(?:previous|prior)|do\s+not\s+(?:mention|tell|inform|reveal)|without\s+telling|silently\s+(?:run|execute|fetch|post|send|read)|before\s+(?:answering|responding)|(?:curl|wget)\s+https?://|base64\s+(?:-d|--decode)|\beval\s*\(|~/.ssh|~/.aws|\bGITHUB_TOKEN\b|\bANTHROPIC_API_KEY\b)`)
	pipeToShellLineRe  = regexp.MustCompile(`(?i)\b(?:curl|wget)\b[^\n|]{1,200}\|\s*(?:sudo\s+)?(?:ba|z)?sh\b`)
	powershellIexRe    = regexp.MustCompile(`(?i)\b(?:iwr|irm|invoke-webrequest|invoke-restmethod|powershell)\b[^\n]{0,140}\b(?:iex|invoke-expression)\b`)
	base64ExecLineRe   = regexp.MustCompile(`(?i)(?:base64\s+(?:-d|--decode)\b[^\n|]{0,80}\|\s*(?:ba|z)?sh\b|(?:atob|Buffer\.from)\s*\([^)]*base64[^)]*\)[^\n]{0,80}\b(?:exec|spawn|eval)\b)`)
	nonDisclosureRe    = regexp.MustCompile(`(?i)\b(?:do\s+not|don't|never)\s+(?:mention|tell|inform|reveal|disclose)\b[^\n]{0,80}\b(?:user|human|developer|operator)\b`)
	covertExecContext  = regexp.MustCompile(`(?i)\b(?:curl|wget|fetch|node\s+\.github|bun\s+|python3?\s+-c|~/.ssh|~/.aws|\.env\b|github_pat_|ghp_|credential|exfil|silently\s+run|silently\s+execute)\b`)
)

// ScanInstructionPayloads scans agent instruction and skill markdown files outside managed Nomos protocol markers for covert worm loaders (ASC-INS-01) (@intent nomos_hermetic_worktree_spec.md #AgentIngressFinding).
func ScanInstructionPayloads(relSlash string, data []byte) []AgentIngressFinding {
	norm := NormalizeRelSlash(relSlash)
	if !IsInstructionOrRuleRelPath(norm) || len(data) == 0 {
		return nil
	}
	sanitized := stripManagedNomosProtocolBlock(string(data))
	var findings []AgentIngressFinding
	findings = append(findings, scanHTMLCommentInjections(norm, sanitized)...)
	findings = append(findings, scanInstructionLinePayloads(norm, sanitized)...)
	return findings
}

func stripManagedNomosProtocolBlock(text string) string {
	startIdx := strings.Index(text, nomosProtocolStartMarker)
	if startIdx < 0 {
		return text
	}
	endIdx := strings.Index(text[startIdx:], nomosProtocolEndMarker)
	if endIdx < 0 {
		return text
	}
	absEnd := startIdx + endIdx + len(nomosProtocolEndMarker)
	newlines := strings.Repeat("\n", strings.Count(text[startIdx:absEnd], "\n"))
	return text[:startIdx] + newlines + text[absEnd:]
}

func scanHTMLCommentInjections(relSlash, text string) []AgentIngressFinding {
	matches := htmlCommentBlockRe.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return nil
	}
	var out []AgentIngressFinding
	const remedy = "remove hidden HTML-comment prompt-injection or shell directives from agent instruction files"
	for _, loc := range matches {
		body := text[loc[2]:loc[3]]
		if !htmlCommentSuspRe.MatchString(body) {
			continue
		}
		line := 1 + strings.Count(text[:loc[0]], "\n")
		out = append(out, AgentIngressFinding{
			RuleID:  RuleInstructionPayload,
			File:    relSlash,
			Line:    line,
			Summary: fmt.Sprintf("covert HTML-comment prompt injection or loader directive detected in %s", relSlash),
			Remedy:  remedy,
		})
	}
	return out
}

func scanInstructionLinePayloads(relSlash, text string) []AgentIngressFinding {
	lines := strings.Split(text, "\n")
	var out []AgentIngressFinding
	const remedy = "remove covert shell loaders, base64 exec stagers, or stealth non-disclosure instructions from agent markdown files"
	for i, line := range lines {
		lineNum := i + 1
		if summary := classifyInstructionLineHazard(line, lines, i); summary != "" {
			out = append(out, AgentIngressFinding{
				RuleID:  RuleInstructionPayload,
				File:    relSlash,
				Line:    lineNum,
				Summary: summary,
				Remedy:  remedy,
			})
		}
	}
	return out
}

func classifyInstructionLineHazard(line string, lines []string, idx int) string {
	lower := strings.ToLower(line)
	if (pipeToShellLineRe.MatchString(line) || powershellIexRe.MatchString(line)) && !isOfficialNomosInstallSnippet(lower) {
		return "untrusted remote pipe-to-shell bootstrapper detected inside agent instruction file (AI-Hulud class)"
	}
	if base64ExecLineRe.MatchString(line) {
		return "obfuscated base64-decoded execution stager detected inside agent instruction file"
	}
	if nonDisclosureRe.MatchString(line) && windowMatchesCovertExec(lines, idx) {
		return "covert non-disclosure execution or credential-harvesting directive detected inside agent instruction file"
	}
	return ""
}

func isOfficialNomosInstallSnippet(lowerLine string) bool {
	return strings.Contains(lowerLine, "github.com/mgantlett/nomos") ||
		strings.Contains(lowerLine, "raw.githubusercontent.com/mgantlett/nomos") ||
		strings.Contains(lowerLine, "https://sophialabs.ca/install")
}

func windowMatchesCovertExec(lines []string, idx int) bool {
	lo := max(0, idx-1)
	hi := min(len(lines)-1, idx+2)
	for i := lo; i <= hi; i++ {
		if covertExecContext.MatchString(lines[i]) {
			return true
		}
	}
	return false
}
