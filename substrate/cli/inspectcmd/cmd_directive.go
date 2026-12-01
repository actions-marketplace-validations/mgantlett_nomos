package inspectcmd

import (
	"encoding/json"
	"fmt"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/ncte"
	"github.com/spf13/cobra"
	"io"
	"os"
	"strings"
)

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
				return executeDirectiveLint(cmd, lintFile, jsonOutput)
			}
			if showLexicon || termQuery != "" || domainFilter != "" {
				return executeDirectiveLexicon(cmd, domainFilter, termQuery, jsonOutput)
			}
			repoRoot := resolveTargetDir("")
			if len(args) == 0 || args[0] == "list" {
				return executeDirectiveList(cmd, repoRoot, jsonOutput)
			}
			return executeDirectiveShow(cmd, repoRoot, args[0], jsonOutput)
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, tui.FlagNameJSON, false, "Output directive or lexicon in machine-readable JSON format")
	cmd.Flags().BoolVar(&showLexicon, "lexicon", false, "Display the 36-term NCTE-100 Succinct Action Lexicon")
	cmd.Flags().StringVar(&domainFilter, "domain", "", "Filter lexicon by steering domain (lifecycle|verification|isolation|memory|steering)")
	cmd.Flags().StringVar(&termQuery, "term", "", "Resolve a canonical term or banned synonym in the NCTE-100 lexicon")
	cmd.Flags().StringVar(&lintFile, "lint", "", "Audit a Markdown file against NCTE-100 sentence, modal, and lexicon rules")
	return cmd
}

func executeDirectiveList(cmd *cobra.Command, repoRoot string, jsonOutput bool) error {
	directives, err := handshake.ListDirectives(repoRoot)
	if err != nil {
		return err
	}

	if jsonOutput {
		data, mErr := json.MarshalIndent(directives, "", "  ")
		if mErr != nil {
			return types.NewNomosError(types.ErrCodeCore, "failed marshaling directive JSON: %v", mErr)
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(data))
		return nil
	}

	out := cmd.OutOrStdout()
	fmt.Fprintln(out, tui.RenderBrandTitle("📋 Nomos Just-In-Time (JIT) Directives"))
	fmt.Fprintln(out, tui.UiRule(tui.RuleNarrow))
	fmt.Fprintf(out, "  %s %s:\n\n",
		tui.UiHeaderStyle.Render("Authoritative Directives"),
		tui.UiMutedStyle.Render(fmt.Sprintf("(%d discovered)", len(directives))))

	for _, d := range directives {
		fmt.Fprintf(out, "  %s %s\n", tui.UiSubstrateStyle.Render("•"), tui.UiBoldValueStyle.Render(d.Name))
		if d.Title != "" {
			fmt.Fprintf(out, "    %s : %s\n", tui.PadStyled("Title", 7, tui.UiLabelStyle), tui.UiValueStyle.Render(d.Title))
		}
		var meta []string
		if d.Category != "" {
			meta = append(meta, fmt.Sprintf("category: %s", d.Category))
		}
		if len(d.Phases) > 0 {
			var phases []string
			for _, p := range d.Phases {
				phases = append(phases, string(p))
			}
			meta = append(meta, fmt.Sprintf("phases: [%s]", strings.Join(phases, ", ")))
		}
		meta = append(meta, fmt.Sprintf("source: %s", tui.UiSuccessStyle.Render(d.Source)))
		fmt.Fprintf(out, "    %s : %s\n", tui.PadStyled("Details", 7, tui.UiLabelStyle), tui.UiMutedStyle.Render(strings.Join(meta, " · ")))
		if d.Summary != "" {
			fmt.Fprintf(out, "    %s : %s\n", tui.PadStyled("Summary", 7, tui.UiLabelStyle), tui.UiValueStyle.Render(d.Summary))
		}
		fmt.Fprintln(out)
	}

	fmt.Fprintln(out, tui.UiRule(tui.RuleNarrow))
	fmt.Fprintln(out, tui.UiFooterStyle.Render("  Run 'nomos directive <name>' to inspect full directive content."))
	return nil
}

func executeDirectiveShow(cmd *cobra.Command, repoRoot, name string, jsonOutput bool) error {
	content, source, err := handshake.GetDirective(repoRoot, name)
	if err != nil {
		return err
	}

	if jsonOutput {
		resp := map[string]string{
			"name":    name,
			"source":  source,
			"content": string(content),
		}
		data, mErr := json.MarshalIndent(resp, "", "  ")
		if mErr != nil {
			return types.NewNomosError(types.ErrCodeCore, "failed marshaling directive show JSON: %v", mErr)
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(data))
		return nil
	}

	fmt.Fprint(cmd.OutOrStdout(), string(content))
	return nil
}

func executeDirectiveLexicon(cmd *cobra.Command, domainFilter, termQuery string, jsonOutput bool) error {
	out := cmd.OutOrStdout()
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
			err := types.NewNomosError(types.ErrCodeValidationFailed,
				"unknown lexicon domain %q: must be lifecycle, verification, isolation, memory, or steering", domainFilter)
			err.Remedy = "Run 'nomos directive --lexicon' to inspect all 5 succinct steering domains"
			return err
		}
		entries = filtered
	}

	if jsonOutput {
		data, err := json.MarshalIndent(entries, "", "  ")
		if err != nil {
			return types.NewNomosError(types.ErrCodeCore, "failed marshaling lexicon JSON: %v", err)
		}
		fmt.Fprintln(out, string(data))
		return nil
	}

	renderLexiconTable(out, entries)
	return nil
}

func renderLexiconLookup(out io.Writer, query string, jsonOutput bool) error {
	entry, isSyn := ncte.LookupTerm(query)
	if entry == nil {
		err := types.NewNomosError(types.ErrCodeValidationFailed, "term %q not registered in NCTE-100 lexicon", query)
		err.Remedy = "Run 'nomos directive --lexicon' to view approved canonical terms and banned synonyms"
		return err
	}
	if jsonOutput {
		payload := map[string]any{"query": query, "matched_banned_synonym": isSyn, "entry": entry}
		if data, mErr := json.MarshalIndent(payload, "", "  "); mErr == nil {
			fmt.Fprintln(out, string(data))
		}
		return nil
	}
	fmt.Fprintln(out, tui.RenderBrandTitle("📖 NCTE-100 Succinct Action Lexicon Lookup"))
	fmt.Fprintln(out, tui.UiRule(tui.RuleNarrow))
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
	fmt.Fprintln(out, tui.RenderBrandTitle(fmt.Sprintf("📖 NCTE-100 Succinct Action Lexicon (%d Canonical Terms)", len(entries))))
	fmt.Fprintln(out, tui.UiRule(tui.RuleWide))
	fmt.Fprintf(out, "  %s %s %s %s\n",
		tui.PadStyled("TERM", 12, tui.UiHeaderStyle),
		tui.PadStyled("DOMAIN", 14, tui.UiHeaderStyle),
		tui.PadStyled("POS", 6, tui.UiHeaderStyle),
		tui.UiHeaderStyle.Render("APPROVED MEANING & BANNED SYNONYMS"))
	fmt.Fprintln(out, tui.UiRule(tui.RuleWide))
	for _, e := range entries {
		syns := tui.UiMutedStyle.Render("[avoid: " + strings.Join(e.BannedSynonyms, ", ") + "]")
		fmt.Fprintf(out, "  %s %s %s %s %s\n",
			tui.PadStyled(e.CanonicalTerm, 12, tui.UiBoldValueStyle),
			tui.PadStyled(e.Domain, 14, tui.UiSubstrateStyle),
			tui.PadStyled(e.PartOfSpeech, 6, tui.UiIntentStyle),
			tui.UiValueStyle.Render(e.ApprovedMeaning),
			syns)
	}
	fmt.Fprintln(out, tui.UiRule(tui.RuleWide))
	tui.RenderNextActions(out, []types.ActionAffordance{
		{Command: "nomos directive --term <word>", Summary: "Resolve a specific term or banned synonym to its canonical verb/noun"},
		{Command: "nomos directive --lint <markdown-file>", Summary: "Audit a Markdown specification against NCTE-100 bounds"},
	})
}

func executeDirectiveLint(cmd *cobra.Command, targetPath string, jsonOutput bool) error {
	raw, err := os.ReadFile(targetPath)
	if err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed reading %s: %v", targetPath, err)
	}
	rep, lErr := ncte.NewEngine(nil).LintMarkdown(targetPath, raw)
	if lErr != nil {
		return lErr
	}
	out := cmd.OutOrStdout()
	if jsonOutput {
		if data, mErr := json.MarshalIndent(rep, "", "  "); mErr == nil {
			fmt.Fprintln(out, string(data))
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
