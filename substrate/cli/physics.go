package cli

import (
	"encoding/json"
	"fmt"
	"github.com/mgantlett/nomos/substrate/cli/hookcmd"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mtpo"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/physast"
	"github.com/spf13/cobra"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ThreatLevel categorizes continuous collision proximity between concurrent worktrees (#ThreatLevel).
type ThreatLevel string

const (
	ThreatGreen  ThreatLevel = "GREEN"
	ThreatYellow ThreatLevel = "YELLOW"
	ThreatRed    ThreatLevel = "RED"
)

// FileMass asserts the structural mass and inertia of a source file (#FileMass).
type FileMass struct {
	Path                 string  `json:"path"`
	LOC                  int     `json:"loc"`
	CyclomaticComplexity int     `json:"cyclomatic_complexity"`
	ASTNodes             int     `json:"ast_nodes"`
	FanIn                int     `json:"fan_in"`
	FanOut               int     `json:"fan_out"`
	TotalMass            float64 `json:"total_mass"`
}

// CollisionVector defines real-time AST symbol or file intersection between two worktrees (#CollisionVector).
type CollisionVector struct {
	WorktreeA          string      `json:"worktree_a"`
	WorktreeB          string      `json:"worktree_b"`
	IntersectedSymbols []string    `json:"intersected_symbols"`
	IntersectedFiles   []string    `json:"intersected_files"`
	ThreatLevel        ThreatLevel `json:"threat_level"`
	TimestampEpochMs   int64       `json:"timestamp_epoch_ms"`
}

// WorktreeHull defines the bounding envelope and mutation surface of a worktree (#WorktreeHull).
// @intent software_physics_engine_spec.md #WorktreeHull
type WorktreeHull struct {
	MTPOSeq           int64    `json:"mtpo_seq,omitempty"`
	TaskKey           string   `json:"task_key"`
	WorktreePath      string   `json:"worktree_path"`
	Seat              string   `json:"seat,omitempty"`
	Phase             string   `json:"phase"`
	MutatedExports    []string `json:"mutated_exports"`
	ReadSymbols       []string `json:"read_symbols,omitempty"`
	ReferencedImports []string `json:"referenced_imports"`
	TouchedFiles      []string `json:"touched_files"`
	TotalMass         float64  `json:"total_mass"`
	MeanEntropy       float64  `json:"mean_entropy"`
}

// DetectCollision evaluates two worktree hulls for mutated file and symbol collisions.
// @intent software_physics_engine_spec.md #CollisionVector
func DetectCollision(a, b *WorktreeHull) *CollisionVector {
	if a == nil || b == nil || a.WorktreePath == b.WorktreePath {
		return nil
	}

	files := intersectScopePaths(a.TouchedFiles, b.TouchedFiles)
	symbols := unionUniqueStrings(
		intersectSymbolNames(a.MutatedExports, b.MutatedExports),
		intersectSymbolNames(a.MutatedExports, b.ReadSymbols),
		intersectSymbolNames(b.MutatedExports, a.ReadSymbols),
	)

	threat := ThreatGreen
	if len(files) > 0 || len(symbols) > 0 {
		threat = ThreatYellow
	}
	if len(symbols) > 0 {
		threat = ThreatRed
	}

	return &CollisionVector{
		WorktreeA:          a.WorktreePath,
		WorktreeB:          b.WorktreePath,
		IntersectedSymbols: symbols,
		IntersectedFiles:   files,
		ThreatLevel:        threat,
		TimestampEpochMs:   time.Now().UTC().UnixMilli(),
	}
}

func unionUniqueStrings(groups ...[]string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, grp := range groups {
		for _, item := range grp {
			if item != "" && !seen[item] {
				seen[item] = true
				out = append(out, item)
			}
		}
	}
	return out
}

func intersectStrings(s1, s2 []string) []string {
	set := make(map[string]bool, len(s1))
	for _, item := range s1 {
		set[item] = true
	}
	var res []string
	for _, item := range s2 {
		if set[item] {
			res = append(res, item)
		}
	}
	return res
}

// PhysicsReport models active worktree hulls and pairwise collision vectors (#WorktreeHull).
type PhysicsReport struct {
	RepoRoot        string                   `json:"repo_root"`
	Hulls           []WorktreeHull           `json:"hulls"`
	Collisions      []*CollisionVector       `json:"collisions"`
	DarkMatterPairs []physast.DarkMatterPair `json:"dark_matter_pairs,omitempty"`
	MaxThreat       ThreatLevel              `json:"max_threat"`
}

// NewPhysicsCmd constructs the canonical 'nomos physics' command.
// @intent software_physics_engine_spec.md
func NewPhysicsCmd() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:     "physics",
		Short:   "Inspect active worktree AST mass and real-time symbol/file collision vectors",
		Long:    tui.HelpPhysicsLong,
		Example: tui.HelpPhysicsExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			repoRoot, err := workspace.FindRepoRoot("")
			if err != nil || repoRoot == "" {
				repoRoot = "."
			}
			rep := CollectWorkspacePhysics(repoRoot)
			out := cmd.OutOrStdout()
			if jsonOutput {
				data, mErr := json.MarshalIndent(rep, "", "  ")
				if mErr != nil {
					return types.NewNomosError(types.ErrCodeCore, "failed marshaling physics report: %v", mErr)
				}
				fmt.Fprintln(out, string(data))
				return nil
			}
			renderPhysicsReport(out, rep)
			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, tui.FlagNameJSON, false, "Emit software physics report as structured JSON")
	return cmd
}

// CollectWorkspacePhysics discovers active transient worktrees and evaluates collision proximity.
func CollectWorkspacePhysics(repoRoot string) *PhysicsReport {
	rep := &PhysicsReport{
		RepoRoot:   repoRoot,
		Hulls:      []WorktreeHull{},
		Collisions: []*CollisionVector{},
		MaxThreat:  ThreatGreen,
	}

	wtRoot := filepath.Join(repoRoot, "worktrees")
	localKeys := make(map[string]bool)
	if entries, err := os.ReadDir(wtRoot); err == nil {
		mtpoByKey := loadActiveMTPOMap(repoRoot)
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			wtPath := filepath.Join(wtRoot, e.Name())
			hull := buildWorktreeHull(wtPath, e.Name())
			if ledger, ok := mtpoByKey[hull.TaskKey]; ok {
				hull.MTPOSeq = ledger.Seq
				hull.MutatedExports = unionUniqueStrings(hull.MutatedExports, ledger.WriteSymbols)
				hull.ReadSymbols = unionUniqueStrings(hull.ReadSymbols, ledger.ReadSymbols)
				hull.ReferencedImports = unionUniqueStrings(hull.ReferencedImports, ledger.ReferencedImports)
			}
			if hull.TaskKey != "" {
				localKeys[hull.TaskKey] = true
			}
			rep.Hulls = append(rep.Hulls, hull)
		}
	}
	rep.Hulls = append(rep.Hulls, collectPeerClaimHulls(repoRoot, localKeys)...)

	for i := 0; i < len(rep.Hulls); i++ {
		for j := i + 1; j < len(rep.Hulls); j++ {
			col := DetectCollision(&rep.Hulls[i], &rep.Hulls[j])
			if col == nil {
				continue
			}
			rep.Collisions = append(rep.Collisions, col)
			if col.ThreatLevel == ThreatRed {
				rep.MaxThreat = ThreatRed
			} else if col.ThreatLevel == ThreatYellow && rep.MaxThreat == ThreatGreen {
				rep.MaxThreat = ThreatYellow
			}
		}
	}
	rep.DarkMatterPairs = physast.ScanDarkMatterCoChanges(repoRoot, nil)
	return rep
}

func buildWorktreeHull(wtPath, dirName string) WorktreeHull {
	taskKey := hookcmd.ExtractTaskKeyFromDirName(dirName)
	touched := impact.ListModifiedWorktreeFiles(wtPath, taskKey)
	sort.Strings(touched)

	exportsMap := map[string]bool{}
	importsMap := map[string]bool{}
	totalMass := 0.0

	for _, rel := range touched {
		fullPath := filepath.Join(wtPath, rel)
		fm := ComputeGoFileMass(fullPath, rel, exportsMap, importsMap)
		totalMass += fm.TotalMass
	}

	return WorktreeHull{
		TaskKey:           taskKey,
		WorktreePath:      wtPath,
		Phase:             "EDIT",
		MutatedExports:    tui.SortedMapKeys(exportsMap),
		ReferencedImports: tui.SortedMapKeys(importsMap),
		TouchedFiles:      touched,
		TotalMass:         totalMass,
	}
}

// ComputeGoFileMass calculates structural AST mass and extracts exported symbols for a file.
func ComputeGoFileMass(fullPath, relPath string, exports, imports map[string]bool) FileMass {
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return FileMass{Path: relPath}
	}
	loc := strings.Count(string(data), "\n") + 1
	fm := FileMass{Path: relPath, LOC: loc, TotalMass: float64(loc)}
	if !strings.HasSuffix(fullPath, ".go") {
		return fm
	}

	fset := token.NewFileSet()
	node, pErr := parser.ParseFile(fset, fullPath, data, 0)
	if pErr != nil {
		return fm
	}

	for _, imp := range node.Imports {
		imports[strings.Trim(imp.Path.Value, `"`)] = true
		fm.FanOut++
	}
	ast.Inspect(node, func(n ast.Node) bool {
		if n != nil {
			fm.ASTNodes++
		}
		if fn, ok := n.(*ast.FuncDecl); ok && fn.Name.IsExported() {
			exports[node.Name.Name+"."+fn.Name.Name] = true
			fm.CyclomaticComplexity += astdebt.CalculateCyclomaticComplexity(fn)
		}
		return true
	})
	fm.TotalMass = float64(fm.LOC) + float64(fm.CyclomaticComplexity*4) + float64(fm.FanOut*2)
	return fm
}

func renderPhysicsReport(out io.Writer, rep *PhysicsReport) {
	fmt.Fprintln(out, tui.RenderBrandTitle("Nomos Software Physics & Worktree Collision Radar"))
	if len(rep.DarkMatterPairs) > 0 {
		fmt.Fprintf(out, "  Dark Matter Pairs  %d entangled co-change pair(s) with 0 AST edges\n", len(rep.DarkMatterPairs))
		for i := 0; i < len(rep.DarkMatterPairs) && i < 3; i++ {
			dm := rep.DarkMatterPairs[i]
			fmt.Fprintf(out, "    • %s <-> %s (%d co-commits · %d%% coupling)\n", dm.FileA, dm.FileB, dm.CoCommits, dm.CouplingPct)
		}
		fmt.Fprintln(out, tui.UiRule(tui.RuleStandard))
	}
	fmt.Fprintln(out, tui.KvLine("Active Worktrees", 18, tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", len(rep.Hulls)))))
	fmt.Fprintln(out, tui.KvLine("Collision Threat", 18, tui.StyleSemanticBadge(string(rep.MaxThreat))))
	for _, h := range rep.Hulls {
		seqTag := tui.UiCommandStyle.Render(fmt.Sprintf("seq=#%d", h.MTPOSeq))
		stats := fmt.Sprintf("files=%s exports=%s mass=%s",
			tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", len(h.TouchedFiles))),
			tui.UiBoldValueStyle.Render(fmt.Sprintf("%d", len(h.MutatedExports))),
			tui.UiSubstrateStyle.Render(fmt.Sprintf("%.1f", h.TotalMass)))
		fmt.Fprintf(out, "  • [%s] %s %s (%s)\n",
			tui.StyleTaskKey(h.TaskKey), seqTag, stats, tui.UiMutedStyle.Render(h.WorktreePath))
	}
	for _, c := range rep.Collisions {
		if c.ThreatLevel != ThreatGreen {
			pair := fmt.Sprintf("%s <-> %s",
				tui.UiCommandStyle.Render(filepath.Base(c.WorktreeA)),
				tui.UiCommandStyle.Render(filepath.Base(c.WorktreeB)))
			fmt.Fprintf(out, "  %s %s %s %s files=%v symbols=%v\n",
				tui.UiWarnStyle.Render("!"),
				tui.StyleSemanticBadge(string(c.ThreatLevel)),
				pair,
				tui.UiMutedStyle.Render("|"),
				c.IntersectedFiles,
				c.IntersectedSymbols)
		}
	}
	if len(rep.DarkMatterPairs) > 0 {
		fmt.Fprintf(out, "  Dark Matter Pairs : %d entangled co-change pair(s) with 0 AST edges\n", len(rep.DarkMatterPairs))
		for i := 0; i < len(rep.DarkMatterPairs) && i < 3; i++ {
			dm := rep.DarkMatterPairs[i]
			fmt.Fprintf(out, "    • %s <-> %s (%d co-commits · %d%% coupling)\n", dm.FileA, dm.FileB, dm.CoCommits, dm.CouplingPct)
		}
	}
	fmt.Fprintln(out, tui.UiRule(tui.RuleStandard))
	tui.RenderNextActions(out, []types.ActionAffordance{
		{Command: "nomos status", Summary: "Inspect workspace lifecycle state and active leases"},
		{Command: "nomos verify --impact", Summary: "Inspect 1-hop AST blast-radius map for modified files"},
	})
}

func loadActiveMTPOMap(repoRoot string) map[string]mtpo.MTPOLedgerEntry {
	out := make(map[string]mtpo.MTPOLedgerEntry)
	entries, err := mtpo.ListActiveEntries("", repoRoot)
	if err != nil {
		return out
	}
	for _, e := range entries {
		out[e.TaskKey] = e
	}
	return out
}
