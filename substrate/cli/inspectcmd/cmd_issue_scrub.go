package inspectcmd

import (
	"fmt"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	BranchTopologyTrunk    = "trunk"
	BranchTopologyWorktree = "task-worktree"
	BranchTopologyDetached = "detached"
	BranchTopologyCustom   = "custom-branch"
	BranchTopologyUnknown  = "unknown"
)

var (
	ghTokenRe    = regexp.MustCompile(`(gh[pousr]_[a-zA-Z0-9]{20,}|github_pat_[a-zA-Z0-9_]{20,})`)
	cloudKeyRe   = regexp.MustCompile(`(sk-[a-zA-Z0-9_\-]{20,}|AIza[0-9A-Za-z_\-]{25,}|A(?:KIA|SIA)[0-9A-Z]{16}|xox[baprs]-[0-9A-Za-z\-]{16,})`)
	bearerAuthRe = regexp.MustCompile(`(?i)bearer\s+[a-zA-Z0-9_\-\.=]+`)
	uriCredsRe   = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://)([^/\s:@]+):([^/\s@]+)@`)
	pemBlockRe   = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	pemHeaderRe  = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	posixHomeRe  = regexp.MustCompile(`/(?:Users|home|var/home)/[a-zA-Z0-9._\-]+/`)
)

// classifyBranchTopology maps a git branch string onto a non-identifying topological class
// so private corporate, customer, or feature branch names never leak into diagnostic reports.
func ClassifyBranchTopology(branch string, isWorktree bool) string {
	trimmed := strings.TrimSpace(branch)
	if trimmed == "" || strings.EqualFold(trimmed, BranchTopologyUnknown) {
		if isWorktree {
			return BranchTopologyWorktree
		}
		return BranchTopologyUnknown
	}
	if trimmed == "HEAD" || strings.Contains(strings.ToLower(trimmed), "detached") {
		return BranchTopologyDetached
	}
	lower := strings.ToLower(trimmed)
	if lower == "main" || lower == "master" || lower == "trunk" {
		return BranchTopologyTrunk
	}
	if isWorktree || strings.HasPrefix(trimmed, "feature/INT-") || strings.HasPrefix(trimmed, "feature/SUB-") {
		return BranchTopologyWorktree
	}
	return BranchTopologyCustom
}

// sanitizeText scrubs personal home paths and credentials when no repository root is supplied.
func SanitizeText(text string) string {
	return SanitizeDiagnosticText(text, "")
}

// sanitizeDiagnosticText scrubs repository root paths, user home directories, multi-scheme URI
// credentials, GitHub PATs, cloud API keys, bearer tokens, and PEM private keys.
func SanitizeDiagnosticText(text, repoRoot string) string {
	if text == "" {
		return ""
	}
	out := redactRepoAndHomePaths(text, repoRoot)
	out = pemBlockRe.ReplaceAllString(out, "[REDACTED_PRIVATE_KEY]")
	out = pemHeaderRe.ReplaceAllString(out, "[REDACTED_PRIVATE_KEY]")
	out = ghTokenRe.ReplaceAllString(out, "[REDACTED_GH_TOKEN]")
	out = cloudKeyRe.ReplaceAllString(out, "[REDACTED_API_KEY]")
	out = bearerAuthRe.ReplaceAllString(out, "Bearer [REDACTED]")
	out = uriCredsRe.ReplaceAllString(out, "${1}user:[REDACTED]@")
	return out
}

func redactRepoAndHomePaths(text, repoRoot string) string {
	out := text
	cleanRoot := strings.TrimSpace(repoRoot)
	if cleanRoot != "" && cleanRoot != "." && cleanRoot != "/" {
		absRoot := cleanRoot
		if resolved, err := filepath.Abs(cleanRoot); err == nil {
			absRoot = resolved
		}
		slashRoot := strings.TrimRight(filepath.ToSlash(absRoot), "/")
		if slashRoot != "" {
			out = strings.ReplaceAll(out, slashRoot, "<repo-root>")
			if absRoot != slashRoot {
				out = strings.ReplaceAll(out, strings.TrimRight(absRoot, `\`), "<repo-root>")
				out = normalizePlaceholderBackslashes(out, "<repo-root>")
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		out = strings.ReplaceAll(out, home, "~")
		slashHome := filepath.ToSlash(home)
		if slashHome != home {
			out = strings.ReplaceAll(out, slashHome, "~")
			out = normalizePlaceholderBackslashes(out, "~")
		}
	}
	return posixHomeRe.ReplaceAllString(out, "~/")
}

func normalizePlaceholderBackslashes(text, placeholder string) string {
	marker := placeholder + `\`
	if !strings.Contains(text, marker) {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); {
		if strings.HasPrefix(text[i:], marker) {
			b.WriteString(placeholder)
			i += len(placeholder)
			for i < len(text) && text[i] != ' ' && text[i] != '\t' && text[i] != '\n' && text[i] != '\r' && text[i] != '"' && text[i] != '\'' {
				if text[i] == '\\' {
					b.WriteByte('/')
				} else {
					b.WriteByte(text[i])
				}
				i++
			}
			continue
		}
		b.WriteByte(text[i])
		i++
	}
	return b.String()
}

// ValidateSyncWalkthroughFlags enforces mutually exclusive -F/--file vs -m/--message walkthrough inputs.
// @intent task_lifecycle_cli_spec.md
func ValidateSyncWalkthroughFlags(key, walkthroughPath, inlineSummary string) error {
	hasFile := strings.TrimSpace(walkthroughPath) != ""
	hasMsg := strings.TrimSpace(inlineSummary) != ""
	if hasFile && hasMsg {
		return types.NewNomosError(types.ErrCodeValidationFailed, "-F / --file and -m / --message are mutually exclusive").
			WithRemedy(fmt.Sprintf("pass either 'nomos task sync %s -m \"<summary>\"' or 'nomos task sync %s -F .tmp/walkthrough-%s.md'", key, key, key))
	}
	if !hasFile && !hasMsg {
		return types.NewNomosError(types.ErrCodeValidationFailed, "walkthrough summary is mandatory (-m \"<summary>\" or -F <file>)").
			WithRemedy(fmt.Sprintf("run 'nomos task sync %s -m \"<summary>\"' (1-turn fast sync) or 'nomos task sync %s -F .tmp/walkthrough-%s.md'", key, key, key))
	}
	return nil
}

// SanitizeAndValidateWalkthrough normalizes workspace and file:// URI paths to repository-relative
// coordinates, scrubs host home directories, and rejects live credentials or prohibited boundary
// package paths before 2PC merge and Git Notes persistence.
// @intent intent.md task_lifecycle_cli_spec.md #ReleaseNotePayload
func SanitizeAndValidateWalkthrough(repoRoot, wtPath, raw string, touchedFiles []string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	if secretKind := detectRawCredentialInWalkthrough(raw); secretKind != "" {
		return "", types.NewNomosError(types.ErrCodeBoundary,
			"walkthrough contains raw credential material (%s)", secretKind).
			WithRemedy("remove all tokens, API keys, and private keys from the walkthrough file before running 'nomos task sync'")
	}

	normalized := normalizeReleaseProseDashes(normalizeWorkspacePathsInWalkthrough(raw, repoRoot, wtPath))
	scrubbed := SanitizeDiagnosticText(normalized, repoRoot)

	if err := checkWalkthroughProhibitedPackages(repoRoot, scrubbed, touchedFiles); err != nil {
		return "", err
	}
	return scrubbed, nil
}

// NormalizeAndScrubWalkthrough normalizes workspace paths and scrubs host user directories and secrets.
func NormalizeAndScrubWalkthrough(repoRoot, wtPath, raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return SanitizeDiagnosticText(normalizeReleaseProseDashes(normalizeWorkspacePathsInWalkthrough(raw, repoRoot, wtPath)), repoRoot)
}

func normalizeReleaseProseDashes(text string) string {
	r := strings.NewReplacer(" \u2014 ", " - ", "\u2014", " - ", " \u2013 ", " - ", "\u2013", "-")
	return r.Replace(text)
}

func detectRawCredentialInWalkthrough(raw string) string {
	if pemBlockRe.MatchString(raw) || pemHeaderRe.MatchString(raw) {
		return "PEM private key"
	}
	if ghTokenRe.MatchString(raw) {
		return "GitHub personal access token"
	}
	if cloudKeyRe.MatchString(raw) {
		return "cloud API key"
	}
	return ""
}

func normalizeWorkspacePathsInWalkthrough(text, repoRoot, wtPath string) string {
	out := text
	out = stripWorkspacePrefixVariants(out, wtPath, "")
	out = stripWorkspacePrefixVariants(out, repoRoot, "")
	return out
}

func stripWorkspacePrefixVariants(text, rootPath, replacement string) string {
	clean := strings.TrimSpace(rootPath)
	if clean == "" || clean == "." || clean == "/" {
		return text
	}
	abs := clean
	if resolved, err := filepath.Abs(clean); err == nil && resolved != "" {
		abs = resolved
	}
	slash := strings.TrimRight(filepath.ToSlash(abs), "/")
	if slash == "" {
		return text
	}
	out := strings.ReplaceAll(text, "file://"+slash+"/", replacement)
	out = strings.ReplaceAll(out, "file://"+slash, strings.TrimRight(replacement, "/"))
	out = strings.ReplaceAll(out, slash+"/", replacement)
	if replacement == "" {
		out = strings.ReplaceAll(out, slash, ".")
	} else {
		out = strings.ReplaceAll(out, slash, strings.TrimRight(replacement, "/"))
	}
	return out
}

func checkWalkthroughProhibitedPackages(repoRoot, scrubbed string, touchedFiles []string) error {
	if strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || cfg == nil || !cfg.Governance.Boundary.Enforce {
		return nil
	}
	for _, pkg := range cfg.Governance.Boundary.ProhibitedPackages {
		trimmed := strings.TrimSpace(pkg)
		if trimmed == "" || !strings.Contains(scrubbed, trimmed) {
			continue
		}
		if touchedFilesJustifyToken(repoRoot, touchedFiles, trimmed) {
			continue
		}
		return types.NewNomosError(types.ErrCodeBoundary,
			"walkthrough references prohibited boundary package %q (Law 7)", trimmed).
			WithRemedy("remove prohibited internal package references from the walkthrough summary before running 'nomos task sync'")
	}
	return nil
}

func touchedFilesJustifyToken(repoRoot string, touchedFiles []string, token string) bool {
	for _, rel := range touchedFiles {
		cleanRel := filepath.Clean(rel)
		if strings.HasPrefix(cleanRel, "..") {
			continue
		}
		if strings.Contains(filepath.ToSlash(cleanRel), token) {
			return true
		}
	}
	return false
}
