// Package inspectcmd implements capabilities, directives, status, diagnostics, session, memory, and MCP commands.
package inspectcmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/telemetry"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
	"github.com/spf13/cobra"
)

const (
	capTypeHook      = "hook"
	capTypeDirective = "directive"
	capTypeEngine    = "engine"
	capTypeGate      = "gate"
	capTypeCLI       = "cli"
	capPlaneSub      = "substrate"
	capStatusActive  = "ACTIVE"
)

// CapabilityItem represents a single authoritative capability in the Nomos ecosystem.
type CapabilityItem struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Type            string   `json:"type"`
	Plane           string   `json:"plane"`
	Invocation      string   `json:"invocation"`
	Description     string   `json:"description"`
	Status          string   `json:"status"`
	InvocationCount int      `json:"invocation_count"`
	LastAccessedAt  string   `json:"last_accessed_at,omitempty"`
	Tags            []string `json:"tags,omitempty"`
}

// CapabilitiesCatalog encapsulates the full set of ecosystem capabilities with summary counts.
type CapabilitiesCatalog struct {
	TotalCount      int              `json:"total_count"`
	HooksCount      int              `json:"hooks_count"`
	DirectivesCount int              `json:"directives_count"`
	EnginesCount    int              `json:"engines_count"`
	GatesCount      int              `json:"gates_count"`
	CLICount        int              `json:"cli_count"`
	Items           []CapabilityItem `json:"items"`
}

var capabilityTypeAliases = map[string]string{
	"hook": capTypeHook, "hooks": capTypeHook,
	"directive": capTypeDirective, "directives": capTypeDirective,
	"engine": capTypeEngine, "engines": capTypeEngine,
	"gate": capTypeGate, "gates": capTypeGate,
	"cli": capTypeCLI, "command": capTypeCLI, "commands": capTypeCLI,
}

// NewCapabilitiesCmd constructs the canonical 'nomos capabilities' command.
func NewCapabilitiesCmd() *cobra.Command {
	var jsonOutput bool
	var filterType string

	cmd := &cobra.Command{
		Use:   "capabilities [id]",
		Short: "List and inspect authoritative ambient hooks, directives, engines, and quality gates",
		Long: `Authoritative catalog of Nomos capabilities across Intent and Substrate planes.
Surfaces ambient lifecycle hooks, JIT phase directives, architectural engines,
the 7x3 Invariant Cells (Definition of Done quality gates), and top-level CLI commands.
Pass a capability, cell, or gate probe ID (e.g. 'nomos capabilities plane_separation') to inspect full remediation details.`,
		Example: tui.HelpCapabilitiesExample,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				return executeCapabilityDetail(cmd, args[0], jsonOutput)
			}
			return executeCapabilities(cmd, filterType, jsonOutput)
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, tui.FlagNameJSON, false, "Output capabilities catalog as machine-readable JSON")
	cmd.Flags().StringVar(&filterType, schemaKeyType, "", "Filter capabilities by type (hook, directive, engine, gate, cli, all)")
	return cmd
}

func resolveInspectWorkingRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", types.NewNomosError(types.ErrCodeBoundary, "failed resolving working directory: %v", err)
	}
	return resolveInspectRepoRoot(wd), nil
}

func executeCapabilities(cmd *cobra.Command, filterType string, jsonOutput bool) error {
	repoRoot, err := resolveInspectWorkingRoot()
	if err != nil {
		return err
	}
	catalog := collectAllCapabilities(cmd, repoRoot)
	filtered, fErr := filterCapabilities(catalog, filterType)
	if fErr != nil {
		return fErr
	}
	if jsonOutput {
		catalog.Items = filtered
		catalog.TotalCount = len(filtered)
		return writeIndentedJSON(cmd.OutOrStdout(), catalog)
	}
	renderCapabilitiesUI(cmd, catalog, filtered, filterType)
	return nil
}

func collectAllCapabilities(cmd *cobra.Command, repoRoot string) CapabilitiesCatalog {
	hooks := collectHookCapabilities(repoRoot)
	directives := collectDirectiveCapabilities(repoRoot)
	engines := collectEngineCapabilities(repoRoot)
	gates := collectGateCapabilities()
	clis := collectCLICapabilities(cmd)

	items := make([]CapabilityItem, 0, len(hooks)+len(directives)+len(engines)+len(gates)+len(clis))
	for _, group := range [][]CapabilityItem{hooks, directives, engines, gates, clis} {
		items = append(items, group...)
	}
	enrichCapabilityMetrics(items)

	return CapabilitiesCatalog{
		TotalCount:      len(items),
		HooksCount:      len(hooks),
		DirectivesCount: len(directives),
		EnginesCount:    len(engines),
		GatesCount:      len(gates),
		CLICount:        len(clis),
		Items:           items,
	}
}

func enrichCapabilityMetrics(items []CapabilityItem) {
	metrics, err := telemetry.GetCapabilityMetrics("")
	if err != nil || len(metrics) == 0 {
		return
	}
	for i := range items {
		if m, ok := metrics[items[i].ID]; ok {
			items[i].InvocationCount = m.InvocationCount
			items[i].LastAccessedAt = m.LastAccessedAt
		}
	}
}

type hookEntrySpec struct {
	Enabled      *bool             `json:"enabled"`
	SessionStart []hookCommandSpec `json:"SessionStart"`
	PreToolUse   []hookMatcherSpec `json:"PreToolUse"`
}

type hookMatcherSpec struct {
	Matcher string            `json:"matcher"`
	Hooks   []hookCommandSpec `json:"hooks"`
}

type hookCommandSpec struct {
	Command string `json:"command"`
}

func collectHookCapabilities(repoRoot string) []CapabilityItem {
	if repoRoot != "" {
		if data, err := os.ReadFile(filepath.Join(repoRoot, ".agents", "hooks.json")); err == nil {
			if items := parseHookManifest(data); len(items) > 0 {
				return items
			}
		}
	}
	if data, err := tui.ReadEmbeddedTemplate("templates/hooks/hooks.json"); err == nil {
		return parseHookManifest(data)
	}
	return nil
}

func parseHookManifest(data []byte) []CapabilityItem {
	var raw map[string]hookEntrySpec
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	items := make([]CapabilityItem, 0, len(raw))
	for name, spec := range raw {
		status := capStatusActive
		if spec.Enabled != nil && !*spec.Enabled {
			status = "DISABLED"
		}
		event, desc := describeHookSpec(spec)
		items = append(items, CapabilityItem{
			ID: "hook-" + name, Name: name, Type: capTypeHook, Plane: capPlaneSub,
			Invocation: event, Description: desc, Status: status, Tags: []string{"ambient_hook"},
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

func describeHookSpec(spec hookEntrySpec) (string, string) {
	if len(spec.SessionStart) > 0 {
		return "SessionStart", "Script: " + spec.SessionStart[0].Command
	}
	if len(spec.PreToolUse) > 0 && len(spec.PreToolUse[0].Hooks) > 0 {
		return "PreToolUse (" + spec.PreToolUse[0].Matcher + ")", "Script: " + spec.PreToolUse[0].Hooks[0].Command
	}
	return "LifecycleHook", "Ambient lifecycle defense hook"
}

func collectDirectiveCapabilities(repoRoot string) []CapabilityItem {
	dirs, err := handshake.ListDirectives(repoRoot)
	if err != nil {
		return nil
	}
	items := make([]CapabilityItem, 0, len(dirs))
	for _, d := range dirs {
		base := strings.TrimSuffix(d.Name, filepath.Ext(d.Name))
		tags := make([]string, 0, len(d.Phases))
		for _, p := range d.Phases {
			tags = append(tags, "phase:"+string(p))
		}
		items = append(items, CapabilityItem{
			ID: "dir-" + base, Name: d.Title, Type: capTypeDirective, Plane: contractPlaneIntent,
			Invocation: "nomos directive " + base, Description: d.Summary, Status: capStatusActive, Tags: tags,
		})
	}
	return items
}

func collectEngineCapabilities(repoRoot string) []CapabilityItem {
	engines := verify.AuditArchitecturalEngines(repoRoot)
	fi, statErr := os.Stat(filepath.Join(repoRoot, "substrate"))
	inSourceTree := repoRoot != "" && statErr == nil && fi.IsDir()

	slugReplacer := strings.NewReplacer(" ", "-", "(", "", ")", "")
	items := make([]CapabilityItem, 0, len(engines))
	for _, eng := range engines {
		status := contractStatusGround
		if inSourceTree && !eng.IsImplemented {
			status = "UNGROUNDED"
		}
		items = append(items, CapabilityItem{
			ID:          "eng-" + slugReplacer.Replace(strings.ToLower(eng.Name)),
			Name:        eng.Name,
			Type:        capTypeEngine,
			Plane:       capPlaneSub,
			Invocation:  eng.EnforcedBy,
			Description: "Charter: " + eng.IntentSpec,
			Status:      status,
			Tags:        []string{"spec:" + eng.IntentSpec},
		})
	}
	return items
}

func collectGateCapabilities() []CapabilityItem {
	cells := verify.DefaultBaselineCells()
	items := make([]CapabilityItem, 0, len(cells))
	for _, cell := range cells {
		items = append(items, CapabilityItem{
			ID:          cell.ID,
			Name:        cell.Name,
			Type:        capTypeGate,
			Plane:       capPlaneSub,
			Invocation:  fmt.Sprintf("nomos verify --law %d", cell.Law),
			Description: fmt.Sprintf("Law %d (%s) Ring: %s", cell.Law, cell.Domain, cell.Ring),
			Status:      capStatusActive,
			Tags:        []string{fmt.Sprintf("law:%d", cell.Law), "ring:" + cell.Ring, "phase:" + cell.Phase},
		})
	}
	return items
}

func collectCLICapabilities(cmd *cobra.Command) []CapabilityItem {
	if cmd == nil {
		return nil
	}
	var items []CapabilityItem
	for _, sub := range cmd.Root().Commands() {
		if (sub.Hidden && sub.GroupID == "") || sub.Name() == "help" || sub.Name() == "completion" {
			continue
		}
		items = append(items, CapabilityItem{
			ID: "cli-" + sub.Name(), Name: sub.Name(), Type: capTypeCLI, Plane: capPlaneSub,
			Invocation: "nomos " + sub.Name(), Description: sub.Short, Status: capStatusActive,
			Tags: []string{"group:" + sub.GroupID},
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

func filterCapabilities(catalog CapabilitiesCatalog, filter string) ([]CapabilityItem, error) {
	norm := strings.ToLower(strings.TrimSpace(filter))
	if norm == "" || norm == "all" {
		return catalog.Items, nil
	}
	canon, ok := capabilityTypeAliases[norm]
	if !ok {
		return nil, types.NewNomosError(
			types.ErrCodeValidationFailed,
			"unknown capability type %q (valid types: hook, directive, engine, gate, cli, all)",
			filter,
		)
	}
	var matched []CapabilityItem
	for _, it := range catalog.Items {
		if it.Type == canon {
			matched = append(matched, it)
		}
	}
	return matched, nil
}
