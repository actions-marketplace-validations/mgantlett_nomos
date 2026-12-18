package inspectcmd

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/spf13/cobra"
)

// Diagnostic report and branch topology constants.
const (
	defaultDiagnosticOutputPath = ".tmp/nomos-diagnostic.md"
	publicGitHubNewIssueURL     = "https://github.com/mgantlett/nomos/issues/new"
	PrivateDiagnosticEmail      = "support@sophialabs.ca"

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

// IssueReport holds the collected and sanitized diagnostic report (#IssueReport).
type IssueReport struct {
	Title           string                  `json:"title"`
	Description     string                  `json:"description"`
	NomosVersion    string                  `json:"nomos_version"`
	GoVersion       string                  `json:"go_version"`
	Platform        string                  `json:"platform"`
	GitVersion      string                  `json:"git_version"`
	ActivePhase     string                  `json:"active_phase"`
	BranchTopology  string                  `json:"branch_topology"`
	IsWorktree      bool                    `json:"is_worktree"`
	DatabaseStatus  string                  `json:"database_status"`
	RecentAnomalies []SubstrateAnomalyEvent `json:"recent_anomalies,omitempty"`
}

type issueOptions struct {
	outputPath, body                   string
	dryRun, web, autoYes, clearHistory bool
}

// NewIssueCmd constructs the canonical 'nomos issue' command.
func NewIssueCmd() *cobra.Command {
	opts := &issueOptions{}
	cmd := &cobra.Command{
		Use:   "issue [title]",
		Short: "Export a scrubbed, offline-first diagnostic Markdown report",
		Long: `Collects runtime telemetry, git topology, and local substrate anomalies, scrubs all
repository paths, private branch names, and credentials, and writes an auditable local
Markdown report (.tmp/nomos-diagnostic.md) with public and private submission instructions.`,
		Example: tui.HelpIssueExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runIssueCommand(cmd.OutOrStdout(), opts, args)
		},
	}
	cmd.Flags().StringVarP(&opts.outputPath, "output", "o", defaultDiagnosticOutputPath, "Path to write scrubbed local Markdown report")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "Print sanitized Markdown payload to stdout without writing files")
	cmd.Flags().BoolVarP(&opts.web, "web", "w", false, "Open pre-filled GitHub issue in default browser (interactive TTY only)")
	cmd.Flags().BoolVarP(&opts.autoYes, "yes", "y", false, "Skip [y/N] confirmation when --web is used in an interactive TTY")
	cmd.Flags().StringVarP(&opts.body, "body", "b", "", "Additional reproduction details or error notes (scrubbed automatically)")
	cmd.Flags().BoolVar(&opts.clearHistory, "clear", false, "Clear recorded entries from the local substrate anomaly ring buffer")
	return cmd
}

func runIssueCommand(out io.Writer, opts *issueOptions, args []string) error {
	status := CollectStatusReport()
	if opts.clearHistory && len(args) == 0 && strings.TrimSpace(opts.body) == "" && !opts.dryRun && !opts.web {
		return clearIfRequested(out, true, status.RepoRoot)
	}
	title := "Bug: Substrate diagnostic report"
	if len(args) > 0 {
		title = nonEmptyOr(args[0], title)
	}
	report := BuildIssueReportFromStatus(status, title, opts.body)
	issueURL := GenerateGitHubIssueURL(report)
	if opts.dryRun {
		renderIssueSummary(out, report)
		fmt.Fprintf(out, "\n📋 Sanitized Markdown Payload:\n%s\n", FormatIssueMarkdown(report, issueURL))
		return clearIfRequested(out, opts.clearHistory, status.RepoRoot)
	}
	writtenPath, err := writeSanitizedDiagnosticFile(opts.outputPath, FormatIssueMarkdown(report, issueURL))
	if err != nil {
		return err
	}
	renderIssueOfflineReceipt(out, report, writtenPath, issueURL)
	if opts.web {
		dispatchInteractiveBrowser(out, opts, issueURL)
	}
	return clearIfRequested(out, opts.clearHistory, status.RepoRoot)
}

func clearIfRequested(out io.Writer, clear bool, repoRoot string) error {
	if !clear {
		return nil
	}
	if err := ClearSubstrateAnomalies(repoRoot); err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed clearing local anomaly ring buffer: %v", err)
	}
	fmt.Fprintln(out, "🧹 Cleared local substrate anomaly ring buffer.")
	return nil
}

func writeSanitizedDiagnosticFile(outputPath, content string) (string, error) {
	target := nonEmptyOr(outputPath, defaultDiagnosticOutputPath)
	if parent := filepath.Dir(target); parent != "" && parent != "." {
		if mkErr := os.MkdirAll(parent, 0700); mkErr != nil {
			return "", types.NewNomosError(types.ErrCodeBoundary, "failed creating diagnostic directory %s: %v", parent, mkErr)
		}
	}
	if fi, statErr := os.Lstat(target); statErr == nil && !fi.Mode().IsRegular() {
		return "", types.NewNomosError(types.ErrCodeBoundary, "refusing to overwrite non-regular diagnostic path: %s", target)
	}
	if wErr := os.WriteFile(target, []byte(content), 0600); wErr != nil {
		return "", types.NewNomosError(types.ErrCodeBoundary, "failed writing diagnostic report %s: %v", target, wErr)
	}
	return target, nil
}

func dispatchInteractiveBrowser(out io.Writer, opts *issueOptions, issueURL string) {
	fi, statErr := os.Stdin.Stat()
	if statErr != nil || (fi.Mode()&os.ModeCharDevice) == 0 {
		fmt.Fprintf(out, "\n🔒 Non-interactive shell detected; skipping automatic browser launch (Law 7).\n   Open manually if desired: %s\n", issueURL)
		return
	}
	if !opts.autoYes {
		fmt.Fprint(out, "👉 Open pre-filled GitHub issue in browser? [y/N]: ")
		input, err := bufio.NewReader(os.Stdin).ReadString('\n')
		ans := strings.TrimSpace(strings.ToLower(input))
		if err != nil || (ans != "y" && ans != "yes") {
			fmt.Fprintf(out, "\nSkipped browser launch. Submit manually if desired:\n  %s\n", issueURL)
			return
		}
	}
	if err := OpenBrowser(issueURL); err != nil {
		fmt.Fprintf(out, "\n⚠️  Could not launch browser (%v). Open manually:\n  %s\n", err, issueURL)
		return
	}
	fmt.Fprintln(out, "🚀 Opened pre-filled GitHub issue in your browser.")
}

// BuildIssueReportFromStatus assembles a structured GitHub diagnostic report from the collected workspace status (@intent task_lifecycle_cli_spec.md).
func BuildIssueReportFromStatus(status *StatusReport, title, userBody string) *IssueReport {
	repoRoot, activePhase, activeBranch, isWT, dbStatus := ".", "IDLE", "", false, "UNKNOWN"
	if status != nil {
		repoRoot, activePhase, activeBranch = status.RepoRoot, status.Phase, status.ActiveBranch
		isWT, dbStatus = status.IsWorktree, status.DatabaseStatus
	}
	gitVer := "git unknown"
	if out, err := workspace.SafeGitCommand(repoRoot, "--version").Output(); err == nil {
		gitVer = strings.TrimSpace(string(out))
	}
	return &IssueReport{
		Title:           SanitizeDiagnosticText(title, repoRoot),
		Description:     SanitizeDiagnosticText(userBody, repoRoot),
		NomosVersion:    tui.ResolveAppVersion(),
		GoVersion:       runtime.Version(),
		Platform:        fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
		GitVersion:      gitVer,
		ActivePhase:     activePhase,
		BranchTopology:  ClassifyBranchTopology(activeBranch, isWT),
		IsWorktree:      isWT,
		DatabaseStatus:  dbStatus,
		RecentAnomalies: LoadRecentAnomalies(repoRoot),
	}
}

// OpenBrowser launches the host system's default web browser to the specified URL (@intent task_lifecycle_cli_spec.md).
func OpenBrowser(targetURL string) error {
	if !strings.HasPrefix(targetURL, "https://github.com/") {
		return fmt.Errorf("refusing to open non-GitHub URL: %s", targetURL)
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", targetURL).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", targetURL).Start()
	default:
		return exec.Command("xdg-open", targetURL).Start()
	}
}

func formatIssueBodyMarkdown(report *IssueReport) string {
	desc := nonEmptyOr(report.Description, "Encountered unexpected behavior or substrate invariant anomaly.")
	var sb strings.Builder
	fmt.Fprintf(&sb, "### Description\n%s\n\n### Diagnostic Telemetry (Scrubbed)\n", desc)
	fmt.Fprintf(&sb, "- **Nomos Version:** `%s`\n- **Platform:** `%s`\n- **Go Version:** `%s`\n- **Git Version:** `%s`\n",
		report.NomosVersion, report.Platform, report.GoVersion, report.GitVersion)
	fmt.Fprintf(&sb, "- **Active Phase:** `%s`\n- **Branch Topology:** `%s`\n- **Is Worktree:** `%v`\n- **Database Status:** `%s`\n\n",
		report.ActivePhase, report.BranchTopology, report.IsWorktree, report.DatabaseStatus)
	appendRecentAnomaliesMarkdown(&sb, report.RecentAnomalies)
	return sb.String()
}

// FormatIssueMarkdown renders the complete local Markdown file including dual submission instructions.
func FormatIssueMarkdown(report *IssueReport, issueURL string) string {
	return fmt.Sprintf("# %s\n\n> Generated locally by `nomos issue` with zero network requests. Inspect before sharing.\n\n%s### Submission Options (Optional)\n1. **Public GitHub Issue (Open-Source):** [Open pre-filled GitHub Issue](%s)\n2. **Private / Anonymous Email (Enterprise & Regulated):** Email this Markdown file to `%s` (zero GitHub account required).\n",
		report.Title, formatIssueBodyMarkdown(report), issueURL, PrivateDiagnosticEmail)
}

func appendRecentAnomaliesMarkdown(sb *strings.Builder, anomalies []SubstrateAnomalyEvent) {
	if len(anomalies) == 0 {
		return
	}
	sb.WriteString("### Recent Local Substrate Anomalies\n")
	for _, ev := range anomalies[max(0, len(anomalies)-8):] {
		line := fmt.Sprintf("- `%s` · **%s** (`%s`, `%dx`)", ev.Timestamp, ev.Kind, ev.Component, ev.Occurrences)
		if ev.DurationMillis > 0 {
			line += fmt.Sprintf(" · `%dms`", ev.DurationMillis)
		}
		if ev.Summary != "" {
			line += ": " + ev.Summary
		}
		sb.WriteString(line + "\n")
	}
	sb.WriteString("\n")
}

// GenerateGitHubIssueURL builds a prefilled GitHub new-issue URL from a redacted diagnostic report (@intent task_lifecycle_cli_spec.md).
func GenerateGitHubIssueURL(report *IssueReport) string {
	params := url.Values{"title": {report.Title}, "body": {formatIssueBodyMarkdown(report)}, "labels": {"bug,triage"}}
	return fmt.Sprintf("%s?%s", publicGitHubNewIssueURL, params.Encode())
}

func renderIssueSummary(out io.Writer, report *IssueReport) {
	rule := "────────────────────────────────────────────────────────────"
	fmt.Fprintf(out, "🩺  Nomos Sanitized Diagnostic Report (Offline-First)\n%s\n", rule)
	fmt.Fprintf(out, "  Title           : %s\n  Nomos Version   : %s (%s · %s)\n  Active Phase    : %s (%s)\n  Local Anomalies : %d recorded\n  Redactions      : <repo-root>, ~, branch names, tokens, URIs, cloud keys\n%s\n",
		report.Title, report.NomosVersion, report.Platform, report.GoVersion, report.ActivePhase, report.BranchTopology, len(report.RecentAnomalies), rule)
}

func renderIssueOfflineReceipt(out io.Writer, report *IssueReport, writtenPath, issueURL string) {
	renderIssueSummary(out, report)
	fmt.Fprintf(out, "📄 Saved local report : %s (0600 · inspect before sharing)\n\n👉 How to submit (choose one):\n  1. Public GitHub  : %s\n     (or run: nomos issue %q --web)\n  2. Private Email  : Send %s to %s (no GitHub login required)\n",
		writtenPath, issueURL, report.Title, writtenPath, PrivateDiagnosticEmail)
}

// ClassifyBranchTopology maps a git branch string onto a non-identifying topological class.
func ClassifyBranchTopology(branch string, isWorktree bool) string {
	trimmed := strings.TrimSpace(branch)
	if trimmed == "" || strings.EqualFold(trimmed, BranchTopologyUnknown) {
		if isWorktree {
			return BranchTopologyWorktree
		}
		return BranchTopologyUnknown
	}
	lower := strings.ToLower(trimmed)
	switch {
	case trimmed == "HEAD" || strings.Contains(lower, "detached"):
		return BranchTopologyDetached
	case lower == "main" || lower == "master" || lower == "trunk":
		return BranchTopologyTrunk
	case isWorktree || strings.HasPrefix(trimmed, "feature/INT-") || strings.HasPrefix(trimmed, "feature/SUB-"):
		return BranchTopologyWorktree
	default:
		return BranchTopologyCustom
	}
}

// SanitizeText scrubs personal home paths and credentials when no repository root is supplied.
func SanitizeText(text string) string {
	return SanitizeDiagnosticText(text, "")
}

// SanitizeDiagnosticText scrubs repository root paths, user home directories, URI credentials, and tokens.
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
	return uriCredsRe.ReplaceAllString(out, "${1}user:[REDACTED]@")
}

func redactRepoAndHomePaths(text, repoRoot string) string {
	out := redactSinglePathRoot(text, repoRoot, "<repo-root>")
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		out = redactSinglePathRoot(out, home, "~")
	}
	return posixHomeRe.ReplaceAllString(out, "~/")
}

func redactSinglePathRoot(text, rawRoot, placeholder string) string {
	clean := strings.TrimSpace(rawRoot)
	if clean == "" || clean == "." || clean == "/" {
		return text
	}
	absRoot := clean
	if resolved, err := filepath.Abs(clean); err == nil {
		absRoot = resolved
	}
	slashRoot := strings.TrimRight(filepath.ToSlash(absRoot), "/")
	if slashRoot == "" {
		return text
	}
	out := strings.ReplaceAll(text, slashRoot, placeholder)
	if absRoot != slashRoot {
		out = strings.ReplaceAll(out, strings.TrimRight(absRoot, `\`), placeholder)
		out = normalizePlaceholderBackslashes(out, placeholder)
	}
	return out
}

func normalizePlaceholderBackslashes(text, placeholder string) string {
	marker := placeholder + `\`
	if !strings.Contains(text, marker) {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); {
		if !strings.HasPrefix(text[i:], marker) {
			b.WriteByte(text[i])
			i++
			continue
		}
		b.WriteString(placeholder)
		for i += len(placeholder); i < len(text) && !strings.ContainsRune(" \t\n\r\"'", rune(text[i])); i++ {
			if text[i] == '\\' {
				b.WriteByte('/')
			} else {
				b.WriteByte(text[i])
			}
		}
	}
	return b.String()
}
