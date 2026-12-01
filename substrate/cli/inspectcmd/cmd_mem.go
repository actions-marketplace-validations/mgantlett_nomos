package inspectcmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
	"github.com/spf13/cobra"
)

func bindMemScopeFlags(cmd *cobra.Command, project *string, jsonOutput *bool) {
	cmd.Flags().StringVarP(project, tui.FlagNameProject, "p", "", "Repository identifier or path override")
	cmd.Flags().BoolVar(jsonOutput, tui.FlagNameJSON, false, "Output structured JSON")
}

// NewMemCmd creates the authoritative 'nomos mem' command hierarchy.
func NewMemCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mem",
		Short: "Nomos Mneme receipt-gated episodic memory",
		Long: `Nomos Mneme receipt-gated episodic memory subsystem. Records reflections,
axioms, and architectural decisions with hybrid subword, lexical, and optional local embedding recall.`,
		Example: tui.HelpMemExample,
	}
	cmd.AddCommand(NewMemSaveCmd(), newMemRecallCmd(), newMemListCmd(), newMemDismissCmd())
	return cmd
}

// NewMemSaveCmd executes deterministic inspectcmd verification logic (@intent task_lifecycle_cli_spec.md).
func NewMemSaveCmd() *cobra.Command {
	var kind, topic, project string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use: "save <content>", Short: "Save knowledge reflection or lesson into Nomos Mneme",
		Long: tui.HelpMemSaveLong, Example: tui.HelpMemSaveExample, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMemSave(cmd.OutOrStdout(), args[0], kind, topic, project, jsonOutput)
		},
	}
	cmd.Flags().StringVar(&kind, "kind", string(mem.KindReflection), "Advisory kind of memory (reflection, axiom, decision)")
	cmd.Flags().StringVar(&topic, "topic", "General", "Topic identifier")
	bindMemScopeFlags(cmd, &project, &jsonOutput)
	return cmd
}

func runMemSave(out io.Writer, content, kind, topic, project string, jsonOutput bool) error {
	if vErr := mem.ValidateAdvisoryWriteKind(mem.MemoryKind(kind)); vErr != nil {
		return vErr
	}
	m := &mem.Memory{RepoID: nonEmptyOr(project, ResolveCurrentRepoID()), Kind: mem.MemoryKind(kind), Topic: topic, Content: content}
	if err := withMnemeStore(func(store *mem.Store) error { return store.Save(m) }); err != nil {
		return err
	}
	if jsonOutput {
		return writeIndentedJSON(out, m)
	}
	fmt.Printf("🧠 %s #%d saved [%s/%s]: %s\n",
		tui.UiSuccessStyle.Render("Nomos Mneme memory"), m.ID,
		tui.UiSubstrateStyle.Render(m.RepoID), tui.UiValueStyle.Render(m.Topic),
		tui.UiIntentStyle.Render(string(m.Kind)))
	tui.RenderNextActions(os.Stdout, []types.ActionAffordance{
		{Command: fmt.Sprintf("nomos mem recall %q", m.Topic), Summary: "Verify indexed recall of saved memory"},
	})
	return nil
}

func newMemRecallCmd() *cobra.Command {
	var topic, kind, project string
	var limit int
	var jsonOutput, crossRepo bool
	cmd := &cobra.Command{
		Use: "recall <query>", Short: "Search Nomos Mneme memory using hybrid subword and lexical relevance",
		Long: tui.HelpMemRecallLong, Example: tui.HelpMemRecallExample, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repoID := project
			if !crossRepo && repoID == "" {
				repoID = ResolveCurrentRepoID()
			}
			opts := mem.SearchOptions{
				Limit: limit, Kind: mem.MemoryKind(kind), Topic: topic,
				RepoID: repoID, RepoRoot: resolveRecallRepoRoot(repoID, crossRepo),
				IncludeCrossRepo: crossRepo, ReadOnly: true,
			}
			return execMemRecallCmd(cmd.OutOrStdout(), args[0], opts, jsonOutput)
		},
	}
	cmd.Flags().StringVar(&topic, "topic", "", "Filter memories by topic")
	cmd.Flags().StringVar(&kind, "kind", "", "Filter memories by kind")
	cmd.Flags().BoolVarP(&crossRepo, "cross-repo", "A", false, "Search across all repositories")
	cmd.Flags().IntVarP(&limit, tui.FlagNameLimit, "n", 5, "Maximum matches to return")
	bindMemScopeFlags(cmd, &project, &jsonOutput)
	return cmd
}

func execMemRecallCmd(out io.Writer, query string, opts mem.SearchOptions, jsonOutput bool) error {
	var results []*mem.SearchResult
	if err := withMnemeStore(func(store *mem.Store) error {
		var sErr error
		results, sErr = store.SearchWithOptions(query, opts)
		return sErr
	}); err != nil {
		return err
	}
	if jsonOutput {
		return writeIndentedJSON(out, results)
	}
	renderRecallResults(out, query, results)
	return nil
}

func resolveRecallRepoRoot(repoID string, crossRepo bool) string {
	if crossRepo {
		return ""
	}
	root, err := workspace.FindRepoRoot("")
	if err != nil {
		return ""
	}
	clean := filepath.Clean(root)
	if strings.TrimSpace(repoID) != "" && !strings.EqualFold(filepath.Base(clean), strings.TrimSpace(repoID)) {
		return ""
	}
	return clean
}

func renderRecallResults(out io.Writer, query string, results []*mem.SearchResult) {
	fmt.Fprintf(out, "%s %s\n%s\n", tui.RenderBrandTitle("🧠 Nomos Mneme Episodic Recall:"),
		tui.UiBoldValueStyle.Render(fmt.Sprintf("%q", query)), tui.UiRule(tui.RuleNarrow))
	if len(results) == 0 {
		fmt.Fprintf(out, "  %s\n%s\n", tui.UiMutedStyle.Render("No matching memories found."), tui.UiRule(tui.RuleNarrow))
		return
	}
	for i, r := range results {
		meta := fmt.Sprintf("(%s · %s)", r.Memory.Kind, r.Memory.Topic)
		if !r.Memory.CreatedAt.IsZero() {
			meta = fmt.Sprintf("(%s · %s · %s)", r.Memory.Kind, r.Memory.Topic, r.Memory.CreatedAt.UTC().Format("2006-01-02"))
		}
		fmt.Fprintf(out, "  %s %s %s %s\n     %s\n",
			tui.UiMutedStyle.Render(fmt.Sprintf("%d.", i+1)), tui.UiSuccessStyle.Render(fmt.Sprintf("[%.2f]", r.Score)),
			tui.UiCommandStyle.Render(fmt.Sprintf("#%d", r.Memory.ID)), tui.UiLabelStyle.Render(meta),
			tui.UiValueStyle.Render(r.Snippet))
		for _, g := range r.Guardrails {
			fmt.Fprintf(out, "     %s %s\n",
				tui.UiWarnStyle.Render(fmt.Sprintf("⚠️  [%s #%d]", g.Relation, g.MemoryID)),
				tui.UiMutedStyle.Render(g.Summary))
		}
	}
	fmt.Fprintf(out, "%s\n%s\n", tui.UiRule(tui.RuleNarrow),
		tui.UiFooterStyle.Render(fmt.Sprintf("Found %d relevant memory record(s)", len(results))))
}

func newMemListCmd() *cobra.Command {
	var taskID, kind, topic, project, status string
	var listAll, jsonOutput bool
	var limit int
	cmd := &cobra.Command{
		Use: "list", Short: "List and inspect stored Nomos Mneme memories",
		Long: tui.HelpMemListLong, Example: tui.HelpMemListExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			statusFilter, sErr := resolveMemListStatusFilter(status)
			if sErr != nil {
				return sErr
			}
			repoID := project
			if !listAll && repoID == "" {
				repoID = ResolveCurrentRepoID()
			}
			return execMemListCmd(cmd.OutOrStdout(), mem.MemoryFilter{
				TaskID: taskID, Kind: mem.MemoryKind(kind), Topic: topic,
				Status: statusFilter, RepoID: repoID, IncludeCrossRepo: listAll, Limit: limit,
			}, jsonOutput)
		},
	}
	cmd.Flags().StringVar(&taskID, "task", "", "Filter by task ID")
	cmd.Flags().StringVar(&kind, "kind", "", "Filter by kind")
	cmd.Flags().StringVar(&topic, "topic", "", "Filter by topic")
	cmd.Flags().StringVar(&status, "status", string(mem.StatusActive), "Filter by lifecycle status (active, superseded, tombstoned, or all)")
	cmd.Flags().BoolVarP(&listAll, "all", "A", false, "Show memories across all repositories")
	cmd.Flags().IntVarP(&limit, tui.FlagNameLimit, "n", 20, "Maximum records to return")
	bindMemScopeFlags(cmd, &project, &jsonOutput)
	return cmd
}

func execMemListCmd(out io.Writer, filter mem.MemoryFilter, jsonOutput bool) error {
	var memories []*mem.Memory
	if err := withMnemeStore(func(store *mem.Store) error {
		var qErr error
		memories, qErr = store.Query(filter)
		return qErr
	}); err != nil {
		return err
	}
	if jsonOutput {
		return writeIndentedJSON(out, memories)
	}
	renderMemoryList(out, memories)
	return nil
}

func renderMemoryList(out io.Writer, memories []*mem.Memory) {
	fmt.Fprintf(out, "%s %s\n%s\n", tui.RenderBrandTitle("🧠 Nomos Mneme Memory Records"),
		tui.UiMutedStyle.Render(fmt.Sprintf("(%d found)", len(memories))), tui.UiRule(tui.RuleWide))
	if len(memories) == 0 {
		fmt.Fprintf(out, "  %s\n%s\n", tui.UiMutedStyle.Render("No matching memories found."), tui.UiRule(tui.RuleWide))
		return
	}
	for _, m := range memories {
		taskStr := nonEmptyOr(m.TaskID, "-")
		snippet := strings.ReplaceAll(m.Content, "\n", " ")
		if len(snippet) > 60 {
			snippet = snippet[:57] + "..."
		}
		fmt.Fprintf(out, "  %s %s %s %s %s %s: %s\n",
			tui.PadStyled(fmt.Sprintf("#%d", m.ID), 6, tui.UiCommandStyle),
			tui.PadStyled("["+string(m.Kind)+"]", 12, tui.UiIntentStyle),
			tui.PadStyled("["+nonEmptyOr(string(m.Status), string(mem.StatusActive))+"]", 12, tui.UiMutedStyle),
			tui.PadStyled("["+nonEmptyOr(m.RepoID, "global")+"]", 14, tui.UiSubstrateStyle),
			tui.PadStyled("["+taskStr+"]", 10, tui.TaskKeyStyleFor(taskStr)),
			tui.PadStyled("("+m.Topic+")", 22, tui.UiLabelStyle),
			tui.UiValueStyle.Render(snippet))
	}
	fmt.Fprintln(out, tui.UiRule(tui.RuleWide))
}

func newMemDismissCmd() *cobra.Command {
	var stale, jsonOutput bool
	var project string
	cmd := &cobra.Command{
		Use: "dismiss [id...]", Short: "Dismiss graduated or obsolete Nomos Mneme memory records",
		Long: tui.HelpMemDismissLong, Example: tui.HelpMemDismissExample, Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if stale {
				if len(args) > 0 {
					return types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine explicit memory IDs with --stale")
				}
				return runMemDismissStale(cmd.OutOrStdout(), project, jsonOutput)
			}
			return runMemDismiss(cmd.OutOrStdout(), args, jsonOutput)
		},
	}
	cmd.Flags().BoolVar(&stale, "stale", false, "Sweep and tombstone orphaned filesystem-scoped pitfalls and patterns")
	bindMemScopeFlags(cmd, &project, &jsonOutput)
	return cmd
}

func runMemDismissStale(out io.Writer, project string, jsonOutput bool) error {
	repoRoot, repoID, err := resolveDismissStaleTarget(project)
	if err != nil {
		return err
	}
	dismissed := []*mem.Memory{}
	if sErr := withMnemeStore(func(store *mem.Store) error {
		if res := mem.DismissStaleRepoMemories(store, repoRoot, repoID, time.Now().UTC()); res != nil {
			dismissed = res
		}
		if _, mErr := store.Maintain(mem.MaintainOptions{}); mErr != nil {
			// Best-effort compaction after stale sweep.
		}
		return nil
	}); sErr != nil {
		return sErr
	}
	return emitDismissResult(out, dismissed, repoID, jsonOutput)
}

func runMemDismiss(out io.Writer, rawArgs []string, jsonOutput bool) error {
	ids, err := parseMemoryDismissIDs(rawArgs)
	if err != nil {
		return err
	}
	dismissed := make([]*mem.Memory, 0, len(ids))
	if sErr := withMnemeStore(func(store *mem.Store) error {
		for _, id := range ids {
			rec, dErr := store.Dismiss(id)
			if dErr != nil {
				return dErr
			}
			dismissed = append(dismissed, rec)
		}
		return nil
	}); sErr != nil {
		return sErr
	}
	return emitDismissResult(out, dismissed, "", jsonOutput)
}

func emitDismissResult(out io.Writer, dismissed []*mem.Memory, staleRepoID string, jsonOutput bool) error {
	if jsonOutput {
		return writeIndentedJSON(out, dismissed)
	}
	if len(dismissed) == 0 && staleRepoID != "" {
		fmt.Fprintf(out, "✅ %s in %s\n",
			tui.UiSuccessStyle.Render("Zero stale filesystem-scoped memories found"),
			tui.UiSubstrateStyle.Render(staleRepoID))
		return nil
	}
	for _, rec := range dismissed {
		fmt.Fprintf(out, "🗃️  %s #%d [%s/%s] (%s)\n",
			tui.UiSuccessStyle.Render("Dismissed memory"), rec.ID,
			tui.UiSubstrateStyle.Render(rec.RepoID), tui.UiValueStyle.Render(rec.Topic),
			tui.UiMutedStyle.Render(string(rec.Status)))
	}
	return nil
}

func resolveDismissStaleTarget(project string) (string, string, error) {
	trimmed := strings.TrimSpace(project)
	if trimmed == "" {
		clean := filepath.Clean(resolveTargetDir(""))
		return clean, filepath.Base(clean), nil
	}
	if fi, err := os.Stat(trimmed); err == nil && fi.IsDir() {
		if abs, aErr := filepath.Abs(trimmed); aErr == nil {
			return abs, filepath.Base(abs), nil
		}
	}
	if curRoot, err := workspace.FindRepoRoot(""); err == nil {
		cleanCur := filepath.Clean(curRoot)
		if strings.EqualFold(filepath.Base(cleanCur), trimmed) {
			return cleanCur, filepath.Base(cleanCur), nil
		}
		sibling := filepath.Join(filepath.Dir(cleanCur), trimmed)
		if fi, sErr := os.Stat(sibling); sErr == nil && fi.IsDir() {
			return sibling, filepath.Base(sibling), nil
		}
	}
	return "", "", types.NewNomosError(types.ErrCodeValidationFailed, "repository checkout not found for %q", trimmed).
		WithRemedy("pass an active repository checkout directory or run inside the target repository")
}

func parseMemoryDismissIDs(rawArgs []string) ([]int, error) {
	seen := make(map[int]bool, len(rawArgs))
	var ids []int
	for _, raw := range rawArgs {
		for _, tok := range strings.Split(raw, ",") {
			clean := strings.TrimPrefix(strings.TrimSpace(tok), "#")
			if clean == "" {
				continue
			}
			id, err := strconv.Atoi(clean)
			if err != nil || id <= 0 {
				return nil, types.NewNomosError(types.ErrCodeValidationFailed, "invalid memory ID %q: must be a positive integer", tok).
					WithRemedy("run 'nomos mem list' to inspect valid numeric memory IDs")
			}
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil, types.NewNomosError(types.ErrCodeValidationFailed, "at least one numeric memory ID or --stale is required")
	}
	return ids, nil
}

func resolveMemListStatusFilter(raw string) (mem.MemoryStatus, error) {
	switch s := strings.ToLower(strings.TrimSpace(raw)); s {
	case "", string(mem.StatusActive):
		return mem.StatusActive, nil
	case string(mem.StatusSuperseded), string(mem.StatusTombstoned):
		return mem.MemoryStatus(s), nil
	case "all":
		return "", nil
	default:
		return "", types.NewNomosError(types.ErrCodeValidationFailed,
			"invalid memory status %q: expected active, superseded, tombstoned, or all", raw)
	}
}

// ResolveCurrentRepoID executes deterministic inspectcmd verification logic (@intent task_lifecycle_cli_spec.md).
func ResolveCurrentRepoID() string {
	if root := resolveTargetDir(""); root != "." {
		return filepath.Base(filepath.Clean(root))
	}
	return "nomos"
}
