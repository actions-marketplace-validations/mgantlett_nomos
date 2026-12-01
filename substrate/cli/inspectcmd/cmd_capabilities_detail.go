package inspectcmd

import (
	"encoding/json"
	"fmt"
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/intentlint"
	"github.com/spf13/cobra"
	"os"
	"path/filepath"
	"strings"
)

// CapabilityDetail models single-item capability, gate, and contract drill-down (#CapabilityDetail).
// @intent software_physics_engine_spec.md #CapabilityDetail
type CapabilityDetail struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Plane       string         `json:"plane"`
	Status      string         `json:"status"`
	Law         int            `json:"law,omitempty"`
	Ring        string         `json:"ring,omitempty"`
	Domain      string         `json:"domain,omitempty"`
	Invocation  string         `json:"invocation"`
	Description string         `json:"description"`
	Remedy      string         `json:"remedy,omitempty"`
	ProbeIDs    []string       `json:"probe_ids,omitempty"`
	Contract    *ContractSlice `json:"contract,omitempty"`
}

// ResolveCapabilityDetail resolves a capability, invariant cell, gate probe ID, or contract target.
// @intent software_physics_engine_spec.md #CapabilityDetail
func ResolveCapabilityDetail(catalog CapabilitiesCatalog, query string) (*CapabilityDetail, error) {
	repoRoot := ""
	if wd, err := os.Getwd(); err == nil {
		repoRoot = resolveInspectRepoRoot(wd)
	}
	return ResolveCapabilityDetailForRepo(repoRoot, catalog, query)
}

// ResolveCapabilityDetailInDir builds the capability catalog for repoRoot and resolves query in detail.
// @intent software_physics_engine_spec.md #CapabilityDetail
func ResolveCapabilityDetailInDir(repoRoot, query string) (*CapabilityDetail, error) {
	cleanRoot := resolveInspectRepoRoot(repoRoot)
	catalog := collectAllCapabilities(nil, cleanRoot)
	return ResolveCapabilityDetailForRepo(cleanRoot, catalog, query)
}

// ResolveCapabilityDetailForRepo resolves query against gates, catalog items, and repository intent contracts.
// @intent software_physics_engine_spec.md #CapabilityDetail
func ResolveCapabilityDetailForRepo(repoRoot string, catalog CapabilitiesCatalog, query string) (*CapabilityDetail, error) {
	target := strings.ToLower(strings.TrimSpace(query))
	if target == "" {
		return nil, types.NewNomosError(types.ErrCodeValidationFailed, "capability identifier cannot be empty").
			WithRemedy("run 'nomos capabilities' to list valid capability, cell, probe, or #Contract IDs")
	}

	if cellDetail := matchGateOrProbeDetail(target); cellDetail != nil {
		return cellDetail, nil
	}

	if itemDetail := matchCatalogItemDetail(catalog, target); itemDetail != nil {
		return itemDetail, nil
	}

	if contractDetail := ResolveContractCapabilityDetail(repoRoot, query); contractDetail != nil {
		return contractDetail, nil
	}

	return nil, types.NewNomosError(types.ErrCodeValidationFailed, "capability or gate probe %q not found", query).
		WithRemedy("run 'nomos capabilities', 'nomos capabilities --type=gate', or pass '#StructName' / 'TC-*'")
}

// resolveInspectRepoRoot resolves rawDir to the enclosing repository root when outside worktrees.
func resolveInspectRepoRoot(rawDir string) string {
	clean := filepath.ToSlash(strings.TrimSpace(rawDir))
	if clean == "" {
		return ""
	}
	if !strings.Contains(clean, "/worktrees/") && !strings.HasPrefix(clean, "worktrees/") {
		if rRoot, err := workspace.FindRepoRoot(rawDir); err == nil && rRoot != "" {
			return rRoot
		}
	}
	return rawDir
}

func matchGateOrProbeDetail(target string) *CapabilityDetail {
	cells := verify.DefaultBaselineCells()
	for _, cell := range cells {
		if strings.ToLower(cell.ID) == target || strings.ToLower(cell.Name) == target {
			return buildCellCapabilityDetail(cell, cell.ID)
		}
		for _, probe := range cell.ProbeIDs {
			if strings.ToLower(probe) == target {
				return buildCellCapabilityDetail(cell, probe)
			}
		}
	}
	return nil
}

func buildCellCapabilityDetail(cell verify.InvariantCellSpec, matchedID string) *CapabilityDetail {
	lawDesc := fmt.Sprintf("Law %d (%s) · Ring: %s", cell.Law, cell.Domain, cell.Ring)
	if cell.Law >= 1 && cell.Law <= len(verify.CanonicalLaws) {
		lawInfo := verify.CanonicalLaws[cell.Law-1]
		lawDesc = fmt.Sprintf("Law %d (%s): %s", lawInfo.Law, lawInfo.Name, lawInfo.Description)
	}
	remedy := cell.Remedy
	if matchedID == "plane_separation" {
		remedy = intentlint.PlaneSeparationRemedy("SUB-1")
	}
	return &CapabilityDetail{
		ID:          matchedID,
		Name:        cell.Name,
		Type:        "gate",
		Plane:       "substrate",
		Status:      "ACTIVE",
		Law:         cell.Law,
		Ring:        cell.Ring,
		Domain:      cell.Domain,
		Invocation:  "nomos verify",
		Description: lawDesc,
		Remedy:      remedy,
		ProbeIDs:    cell.ProbeIDs,
	}
}

func matchCatalogItemDetail(catalog CapabilitiesCatalog, target string) *CapabilityDetail {
	for _, it := range catalog.Items {
		idLower := strings.ToLower(it.ID)
		nameLower := strings.ToLower(it.Name)
		trimmedID := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(idLower, "dir-"), "hook-"), "cli-")
		if idLower == target || nameLower == target || trimmedID == target || strings.HasPrefix(idLower, target) || strings.HasPrefix(trimmedID, target) {
			return &CapabilityDetail{
				ID:          it.ID,
				Name:        it.Name,
				Type:        it.Type,
				Plane:       it.Plane,
				Status:      it.Status,
				Invocation:  it.Invocation,
				Description: it.Description,
			}
		}
	}
	return nil
}

func executeCapabilityDetail(cmd *cobra.Command, query string, jsonOutput bool) error {
	wd, err := os.Getwd()
	if err != nil {
		return types.NewNomosError(types.ErrCodeBoundary, "failed resolving working directory: %v", err)
	}
	repoRoot := resolveInspectRepoRoot(wd)

	catalog := collectAllCapabilities(cmd, repoRoot)
	detail, dErr := ResolveCapabilityDetailForRepo(repoRoot, catalog, query)
	if dErr != nil {
		return dErr
	}

	out := cmd.OutOrStdout()
	if jsonOutput {
		data, mErr := json.MarshalIndent(detail, "", "  ")
		if mErr != nil {
			return types.NewNomosError(types.ErrCodeCore, "failed marshaling capability detail JSON: %v", mErr)
		}
		fmt.Fprintln(out, string(data))
		return nil
	}

	renderCapabilityDetailCard(cmd, detail)
	return nil
}

func renderCapabilityDetailCard(cmd *cobra.Command, d *CapabilityDetail) {
	out := cmd.OutOrStdout()
	fmt.Fprintln(out, tui.RenderBrandTitle("🔎 Nomos Capability & Invariant Inspector"))
	fmt.Fprintln(out, tui.UiRule(tui.RuleNarrow))
	fmt.Fprintln(out, tui.KvLine("ID", 11, tui.UiCommandStyle.Render(d.ID)))
	fmt.Fprintln(out, tui.KvLine("Name", 11, tui.UiBoldValueStyle.Render(d.Name)))
	typeLine := fmt.Sprintf("%s (%s plane) [%s]",
		tui.UiValueStyle.Render(d.Type),
		tui.StylePlane(d.Plane),
		tui.StyleSemanticBadge(d.Status))
	fmt.Fprintln(out, tui.KvLine("Type", 11, typeLine))
	if d.Law > 0 {
		fmt.Fprintln(out, tui.KvLine("Law & Ring", 11, fmt.Sprintf("Law %d · %s · %s",
			d.Law, tui.UiBoldValueStyle.Render(d.Domain), tui.UiMutedStyle.Render(d.Ring))))
	}
	fmt.Fprintln(out, tui.KvLine("Invocation", 11, tui.UiCommandStyle.Render(d.Invocation)))
	if d.Description != "" {
		fmt.Fprintln(out, tui.KvLine("Invariant", 11, tui.UiValueStyle.Render(d.Description)))
	}
	if len(d.ProbeIDs) > 0 {
		fmt.Fprintln(out, tui.KvLine("Probes", 11, tui.UiMutedStyle.Render(strings.Join(d.ProbeIDs, ", "))))
	}
	if d.Remedy != "" {
		fmt.Fprintln(out, tui.KvLine("Remedy", 11, tui.UiWarnStyle.Render(d.Remedy)))
	}
	renderContractSliceFields(out, d.Contract)
	fmt.Fprintln(out, tui.UiRule(tui.RuleNarrow))
}

// renderContractSliceFields prints resolved ContractSlice fields inside the capability detail card.
func renderContractSliceFields(out interface{ Write([]byte) (int, error) }, c *ContractSlice) {
	if c == nil {
		return
	}
	fmt.Fprintln(out, tui.KvLine("Spec File", 11, tui.UiValueStyle.Render(c.SpecFile)))
	if len(c.SpecSHA256) >= 16 {
		fmt.Fprintln(out, tui.KvLine("SHA-256", 11, tui.UiMutedStyle.Render(c.SpecSHA256[:16]+"...")))
	}
	if len(c.SourceFiles) > 0 {
		fmt.Fprintln(out, tui.KvLine("Sources", 11, tui.UiValueStyle.Render(strings.Join(c.SourceFiles, ", "))))
	}
	if len(c.VerifyingTests) > 0 {
		fmt.Fprintln(out, tui.KvLine("Tests", 11, tui.UiSuccessStyle.Render(strings.Join(c.VerifyingTests, ", "))))
	}
	if c.ContractBlock != "" {
		fmt.Fprintf(out, "\n%s\n", c.ContractBlock)
	}
}

func renderCapabilitiesUI(cmd *cobra.Command, catalog CapabilitiesCatalog, items []CapabilityItem, filter string) {
	out := cmd.OutOrStdout()
	fmt.Fprintln(out, tui.RenderBrandTitle("⚡ Nomos Substrate & Intent Capabilities Catalog"))
	fmt.Fprintln(out, tui.UiRule(tui.RuleNarrow))

	if filter != "" && filter != "all" {
		fmt.Fprintf(out, "  Filtered by type: %s %s\n",
			tui.UiBoldValueStyle.Render(fmt.Sprintf("%q", filter)),
			tui.UiMutedStyle.Render(fmt.Sprintf("(%d matched of %d total)", len(items), catalog.TotalCount)))
	} else {
		fmt.Fprintf(out, "  %s %d %s %s %d %s %s %d %s %s %d %s %s %d %s %s %d\n",
			tui.UiLabelStyle.Render("Total:"), catalog.TotalCount, tui.UiMutedStyle.Render("|"),
			tui.UiLabelStyle.Render("Hooks:"), catalog.HooksCount, tui.UiMutedStyle.Render("|"),
			tui.UiLabelStyle.Render("Directives:"), catalog.DirectivesCount, tui.UiMutedStyle.Render("|"),
			tui.UiLabelStyle.Render("Engines:"), catalog.EnginesCount, tui.UiMutedStyle.Render("|"),
			tui.UiLabelStyle.Render("Gates:"), catalog.GatesCount, tui.UiMutedStyle.Render("|"),
			tui.UiLabelStyle.Render("CLI:"), catalog.CLICount)
	}

	grouped := make(map[string][]CapabilityItem)
	for _, it := range items {
		grouped[it.Type] = append(grouped[it.Type], it)
	}

	renderSection(cmd, "🪝 Ambient Lifecycle Hooks", grouped["hook"])
	renderSection(cmd, "📋 JIT Phase Directives", grouped["directive"])
	renderSection(cmd, "🏛️ Architectural Engines", grouped["engine"])
	renderSection(cmd, "🛡️ Invariant Quality Gates (7x3 DoD)", grouped["gate"])
	renderSection(cmd, "⌨️ Core CLI Commands", grouped["cli"])

	fmt.Fprintln(out)
	fmt.Fprintln(out, tui.UiRule(tui.RuleNarrow))
	fmt.Fprintln(out, tui.UiFooterStyle.Render("  Tip: Run 'nomos capabilities <id>' for gate/probe remediation, or use --json / --type=<hook|directive|engine|gate|cli>."))
}

func renderSection(cmd *cobra.Command, title string, items []CapabilityItem) {
	if len(items) == 0 {
		return
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "\n  %s %s:\n", tui.UiHeaderStyle.Render(title), tui.UiMutedStyle.Render(fmt.Sprintf("(%d)", len(items))))
	for _, it := range items {
		statusStr := tui.UiSuccessStyle.Render("[" + it.Status + "]")
		if it.Status == "DISABLED" || it.Status == "UNGROUNDED" {
			statusStr = tui.UiWarnStyle.Render("[" + it.Status + "]")
		}
		inv := it.Invocation
		if inv == "" {
			inv = "-"
		}
		runsStr := ""
		if it.InvocationCount > 0 {
			runsStr = " " + tui.UiMutedStyle.Render(fmt.Sprintf("(%d runs)", it.InvocationCount))
		}
		fmt.Fprintf(out, "    %s %s %s %s%s\n",
			tui.UiSubstrateStyle.Render("•"),
			tui.PadStyled(it.Name, 32, tui.UiBoldValueStyle),
			tui.PadStyled(inv, 26, tui.UiCommandStyle),
			statusStr,
			runsStr)
		if it.Description != "" {
			fmt.Fprintf(out, "      %s\n", tui.UiMutedStyle.Render(it.Description))
		}
	}
}
