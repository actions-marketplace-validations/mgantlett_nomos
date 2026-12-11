package inspectcmd

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/ncte"
	"github.com/spf13/cobra"
)

func withMnemeStore(fn func(*mem.Store) error) error {
	store, err := mem.NewStore(config.ResolveMnemeDBPath())
	if err != nil {
		return err
	}
	defer func() {
		if cErr := store.Close(); cErr != nil {
			// Best-effort close on CLI exit path.
		}
	}()
	return fn(store)
}

// NewDirectiveCmd constructs the canonical 'nomos directive' command.
func NewDirectiveCmd() *cobra.Command {
	var jsonOutput, showLexicon bool
	var domainFilter, termQuery, lintFile string

	cmd := &cobra.Command{
		Use:   "directive [name]",
		Short: "Inspect JIT phase directives and the NCTE-100 Succinct Action Lexicon",
		Long: `Inspect embedded and local Just-In-Time (JIT) phase directives governing Tier 1 agent operations,
query the 36-term NCTE-100 Succinct Action Lexicon (--lexicon / --term), or audit Markdown specifications (--lint).`,
		Example: tui.HelpDirectiveExample,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if lintFile != "" {
				return executeDirectiveLint(cmd.OutOrStdout(), lintFile, jsonOutput)
			}
			if showLexicon || termQuery != "" || domainFilter != "" {
				return executeDirectiveLexicon(cmd.OutOrStdout(), domainFilter, termQuery, jsonOutput)
			}
			repoRoot := resolveTargetDir("")
			if len(args) == 0 || args[0] == "list" {
				return executeDirectiveList(cmd.OutOrStdout(), repoRoot, jsonOutput)
			}
			return executeDirectiveShow(cmd.OutOrStdout(), repoRoot, args[0], jsonOutput)
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, tui.FlagNameJSON, false, "Output directive or lexicon in machine-readable JSON format")
	cmd.Flags().BoolVar(&showLexicon, "lexicon", false, "Display the 36-term NCTE-100 Succinct Action Lexicon")
	cmd.Flags().StringVar(&domainFilter, "domain", "", "Filter lexicon by steering domain (lifecycle|verification|isolation|memory|steering)")
	cmd.Flags().StringVar(&termQuery, "term", "", "Resolve a canonical term or banned synonym in the NCTE-100 lexicon")
	cmd.Flags().StringVar(&lintFile, "lint", "", "Audit a Markdown file against NCTE-100 sentence, modal, and lexicon rules")
	return cmd
}

func executeDirectiveList(out io.Writer, repoRoot string, jsonOutput bool) error {
	directives, err := handshake.ListDirectives(repoRoot)
	if err != nil {
		return err
	}
	if jsonOutput {
		return writeIndentedJSON(out, directives)
	}
	fmt.Fprintf(out, "%s\n%s\n  %s %s:\n\n",
		tui.RenderBrandTitle("📋 Nomos Just-In-Time (JIT) Directives"),
		tui.UiRule(tui.RuleNarrow),
		tui.UiHeaderStyle.Render("Authoritative Directives"),
		tui.UiMutedStyle.Render(fmt.Sprintf("(%d discovered)", len(directives))))

	for _, d := range directives {
		fmt.Fprintf(out, "  %s %s\n", tui.UiSubstrateStyle.Render("•"), tui.UiBoldValueStyle.Render(d.Name))
		if d.Title != "" {
			fmt.Fprintf(out, "    %s : %s\n", tui.PadStyled("Title", 7, tui.UiLabelStyle), tui.UiValueStyle.Render(d.Title))
		}
		var meta []string
		if d.Category != "" {
			meta = append(meta, "category: "+d.Category)
		}
		if len(d.Phases) > 0 {
			phases := make([]string, 0, len(d.Phases))
			for _, p := range d.Phases {
				phases = append(phases, string(p))
			}
			meta = append(meta, fmt.Sprintf("phases: [%s]", strings.Join(phases, ", ")))
		}
		meta = append(meta, "source: "+tui.UiSuccessStyle.Render(d.Source))
		fmt.Fprintf(out, "    %s : %s\n", tui.PadStyled("Details", 7, tui.UiLabelStyle), tui.UiMutedStyle.Render(strings.Join(meta, " · ")))
		if d.Summary != "" {
			fmt.Fprintf(out, "    %s : %s\n", tui.PadStyled("Summary", 7, tui.UiLabelStyle), tui.UiValueStyle.Render(d.Summary))
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintf(out, "%s\n%s\n", tui.UiRule(tui.RuleNarrow),
		tui.UiFooterStyle.Render("  Run 'nomos directive <name>' to inspect full directive content."))
	return nil
}

func executeDirectiveShow(out io.Writer, repoRoot, name string, jsonOutput bool) error {
	content, source, err := handshake.GetDirective(repoRoot, name)
	if err != nil {
		return err
	}
	if jsonOutput {
		return writeIndentedJSON(out, map[string]string{schemaKeyName: name, "source": source, "content": string(content)})
	}
	fmt.Fprint(out, string(content))
	return nil
}

func executeDirectiveLexicon(out io.Writer, domainFilter, termQuery string, jsonOutput bool) error {
	if strings.TrimSpace(termQuery) != "" {
		return renderLexiconLookup(out, termQuery, jsonOutput)
	}
	entries := ncte.CanonicalLexicon()
	if d := strings.ToLower(strings.TrimSpace(domainFilter)); d != "" {
		filtered := make([]ncte.VocabularyEntry, 0, len(entries))
		for _, e := range entries {
			if strings.ToLower(e.Domain) == d {
				filtered = append(filtered, e)
			}
		}
		if len(filtered) == 0 {
			return types.NewNomosError(types.ErrCodeValidationFailed,
				"unknown lexicon domain %q: must be lifecycle, verification, isolation, memory, or steering", domainFilter).
				WithRemedy("Run 'nomos directive --lexicon' to inspect all 5 succinct steering domains")
		}
		entries = filtered
	}
	if jsonOutput {
		return writeIndentedJSON(out, entries)
	}
	renderLexiconTable(out, entries)
	return nil
}

func renderLexiconLookup(out io.Writer, query string, jsonOutput bool) error {
	entry, isSyn := ncte.LookupTerm(query)
	if entry == nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "term %q not registered in NCTE-100 lexicon", query).
			WithRemedy("Run 'nomos directive --lexicon' to view approved canonical terms and banned synonyms")
	}
	if jsonOutput {
		return writeIndentedJSON(out, map[string]any{"query": query, "matched_banned_synonym": isSyn, "entry": entry})
	}
	fmt.Fprintf(out, "%s\n%s\n", tui.RenderBrandTitle("📖 NCTE-100 Succinct Action Lexicon Lookup"), tui.UiRule(tui.RuleNarrow))
	if isSyn {
		fmt.Fprintln(out, tui.KvLine("Synonym Trap", 15, tui.UiDangerStyle.Render(fmt.Sprintf("%q is banned -> use %q", query, entry.CanonicalTerm))))
	}
	fmt.Fprintln(out, tui.KvLine("Canonical Term", 15, tui.UiBoldValueStyle.Render(entry.CanonicalTerm)))
	fmt.Fprintln(out, tui.KvLine("Domain / POS", 15, fmt.Sprintf("%s · %s", entry.Domain, entry.PartOfSpeech)))
	fmt.Fprintln(out, tui.KvLine("Meaning", 15, entry.ApprovedMeaning))
	fmt.Fprintln(out, tui.KvLine("Banned Synonyms", 15, tui.UiMutedStyle.Render(strings.Join(entry.BannedSynonyms, ", "))))
	if entry.CLICommand != "" {
		fmt.Fprintln(out, tui.KvLine("CLI Binding", 15, tui.UiCommandStyle.Render(entry.CLICommand)))
	}
	fmt.Fprintln(out, tui.UiRule(tui.RuleNarrow))
	return nil
}

func renderLexiconTable(out io.Writer, entries []ncte.VocabularyEntry) {
	fmt.Fprintf(out, "%s\n%s\n  %s %s %s %s\n%s\n",
		tui.RenderBrandTitle(fmt.Sprintf("📖 NCTE-100 Succinct Action Lexicon (%d Canonical Terms)", len(entries))),
		tui.UiRule(tui.RuleWide),
		tui.PadStyled("TERM", 12, tui.UiHeaderStyle),
		tui.PadStyled("DOMAIN", 14, tui.UiHeaderStyle),
		tui.PadStyled("POS", 6, tui.UiHeaderStyle),
		tui.UiHeaderStyle.Render("APPROVED MEANING & BANNED SYNONYMS"),
		tui.UiRule(tui.RuleWide))
	for _, e := range entries {
		fmt.Fprintf(out, "  %s %s %s %s %s\n",
			tui.PadStyled(e.CanonicalTerm, 12, tui.UiBoldValueStyle),
			tui.PadStyled(e.Domain, 14, tui.UiSubstrateStyle),
			tui.PadStyled(e.PartOfSpeech, 6, tui.UiIntentStyle),
			tui.UiValueStyle.Render(e.ApprovedMeaning),
			tui.UiMutedStyle.Render("[avoid: "+strings.Join(e.BannedSynonyms, ", ")+"]"))
	}
	fmt.Fprintln(out, tui.UiRule(tui.RuleWide))
	tui.RenderNextActions(out, []types.ActionAffordance{
		{Command: "nomos directive --term <word>", Summary: "Resolve a specific term or banned synonym to its canonical verb/noun"},
		{Command: "nomos directive --lint <markdown-file>", Summary: "Audit a Markdown specification against NCTE-100 bounds"},
	})
}

func executeDirectiveLint(out io.Writer, targetPath string, jsonOutput bool) error {
	raw, err := os.ReadFile(targetPath)
	if err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed reading %s: %v", targetPath, err)
	}
	rep, lErr := ncte.NewEngine(nil).LintMarkdown(targetPath, raw)
	if lErr != nil {
		return lErr
	}
	if jsonOutput {
		if jErr := writeIndentedJSON(out, rep); jErr != nil {
			return jErr
		}
	} else {
		fmt.Fprintln(out, tui.RenderBrandTitle("🔍 NCTE-100 Controlled English Audit"))
		fmt.Fprintln(out, tui.KvLine("File", 12, rep.FilePath))
		fmt.Fprintln(out, tui.KvLine("Sentences", 12, fmt.Sprintf("%d (%d words)", rep.TotalSentences, rep.TotalWords)))
		for _, d := range rep.Diagnostics {
			fmt.Fprintf(out, "  %s line %d [%s]: %s\n    Remedy: %s\n",
				tui.UiDangerStyle.Render("✗"), d.Line, d.Code, d.Message, d.Remedy)
		}
	}
	if !rep.Passed {
		return types.NewNomosError(types.ErrCodeInvariant, "NCTE-100 audit detected %d violation(s) in %s", rep.ViolationsCount, targetPath)
	}
	return nil
}
