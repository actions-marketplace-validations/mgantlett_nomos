// Package taskcmd implements task card parsing, commit message hydration, list filters, and binary recompilation.
package taskcmd

import (
	"github.com/mgantlett/nomos/substrate/cli/tui"
	"io"
	"os"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
	"github.com/spf13/cobra"
)

type TaskCardFlags struct {
	File        string
	Desc        string
	Project     string
	Scope       string
	IntScope    string
	SubScope    string
	Paths       []string
	Obligations []string
	AC          []string
	Verify      string
	DependsOn   []string
	Burden      int
	JSONOut     bool
}

// ResolvedCardIR holds the normalized Agent-to-Agent IR and derived Markdown description.
type ResolvedCardIR struct {
	Body               string
	Burden             int
	ScopePaths         []string
	Obligations        []string
	AcceptanceCriteria []string
	VerifyCmd          string
}

// BindTaskCardFlags registers common task-card creation flags (scope, acceptance criteria, verify command) on cmd (@intent task_lifecycle_cli_spec.md).
func BindTaskCardFlags(cmd *cobra.Command, f *TaskCardFlags, includePairScopes bool) {
	cmd.Flags().StringVarP(&f.File, "file", "F", "", "Path to 3-section Markdown card file (use '-' for stdin)")
	cmd.Flags().StringVarP(&f.Desc, "desc", "d", "", "3-section Markdown task description")
	cmd.Flags().StringVar(&f.Project, "project", "", "Repository project identifier (defaults to active repository)")
	cmd.Flags().StringVar(&f.Scope, "scope", "", "Target files/specs and problem context ('## Scope & Context')")
	cmd.Flags().StringSliceVar(&f.Paths, "paths", nil, "Target file/directory paths or globs for Agent-to-Agent scope_paths")
	cmd.Flags().StringSliceVar(&f.Obligations, "obligations", nil, "Required TC-* compliance vectors bound to this task")
	cmd.Flags().StringArrayVar(&f.AC, "ac", nil, "Deliverable checklist item for '## Acceptance Criteria' (repeatable)")
	cmd.Flags().StringVar(&f.Verify, "verify", "", "Test command or proof for '## Verification'")
	cmd.Flags().StringSliceVar(&f.DependsOn, "depends-on", nil, "Blocker task key(s) in causal DAG (comma-separated or repeatable)")
	cmd.Flags().IntVarP(&f.Burden, "burden", "b", 0, "Explicit cognitive burden 1-10 (0 = auto-derive from card density)")
	cmd.Flags().BoolVar(&f.JSONOut, tui.FlagNameJSON, false, "Emit structured JSON response")
	if includePairScopes {
		cmd.Flags().StringVar(&f.IntScope, "int-scope", "", "Intent-specific override for '## Scope & Context'")
		cmd.Flags().StringVar(&f.SubScope, "sub-scope", "", "Substrate-specific override for '## Scope & Context'")
	}
}

// ResolveValidatedDependencies parses comma-separated dependency task keys and verifies they exist without self-cycles (@intent task_lifecycle_cli_spec.md).
func ResolveValidatedDependencies(store task.TaskStore, raw []string, selfKeys ...string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	selfSet := make(map[string]bool, len(selfKeys))
	for _, sk := range selfKeys {
		selfSet[strings.ToUpper(strings.TrimSpace(sk))] = true
	}
	seen := make(map[string]bool, len(raw))
	var out []string
	for _, item := range raw {
		for _, part := range strings.Split(item, ",") {
			dep := strings.ToUpper(strings.TrimSpace(part))
			if dep == "" || seen[dep] {
				continue
			}
			if err := task.ValidateTaskKey(dep); err != nil {
				return nil, err
			}
			if selfSet[dep] {
				return nil, types.NewNomosError(types.ErrCodeValidationFailed, "task cannot depend on itself (%s)", dep)
			}
			if _, err := store.GetTask(dep); err != nil {
				return nil, types.NewNomosError(types.ErrCodeValidationFailed, "dependency task %s does not exist", dep)
			}
			seen[dep] = true
			out = append(out, dep)
		}
	}
	return out, nil
}

// MaterializeCardStdin reads task card content from stdin when '-' is passed as a body flag (@intent task_lifecycle_cli_spec.md).
func MaterializeCardStdin(stdin io.Reader, f *TaskCardFlags) error {
	if strings.TrimSpace(f.File) != "-" {
		return nil
	}
	if stdin == nil {
		stdin = os.Stdin
	}
	data, err := io.ReadAll(stdin)
	if err != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "failed reading task card from stdin: %v", err)
	}
	f.Desc = string(data)
	f.File = ""
	return nil
}

// ResolveCardBodyAndBurden assembles a structured task card body and calculates its proof-burden score (@intent task_lifecycle_cli_spec.md).
func ResolveCardBodyAndBurden(stdin io.Reader, subcommand, title, plane string, f TaskCardFlags, scopeOverride string) (string, int, error) {
	ir, err := ResolveCardIR(stdin, subcommand, title, plane, f)
	if scopeOverride != "" {
		fCopy := f
		fCopy.Scope = scopeOverride
		ir, err = ResolveCardIR(stdin, subcommand, title, plane, fCopy)
	}
	if err != nil {
		return "", 0, err
	}
	return ir.Body, ir.Burden, nil
}

// ResolveCardIR normalizes structured Agent-to-Agent flags or Markdown input into a complete ResolvedCardIR.
func ResolveCardIR(stdin io.Reader, subcommand, title, plane string, f TaskCardFlags) (*ResolvedCardIR, error) {
	paths := task.NormalizeScopePaths(f.Paths)
	obligations, oErr := task.NormalizeObligations(f.Obligations)
	if oErr != nil {
		return nil, AttachCardRemedy(oErr, subcommand, title, plane)
	}
	effectiveScope := strings.TrimSpace(f.Scope)
	hasStructured := effectiveScope != "" || len(f.AC) > 0 || strings.TrimSpace(f.Verify) != ""

	var body string
	var err error
	if hasStructured {
		body, err = task.RenderTaskCardBody(task.TaskCardInput{
			Scope:              effectiveScope,
			ScopePaths:         paths,
			Obligations:        obligations,
			AcceptanceCriteria: f.AC,
			Verification:       f.Verify,
		})
	} else {
		body, err = readRawCardBody(stdin, f.File, f.Desc)
		if err == nil {
			err = task.ValidateTaskCardBody(body)
		}
	}
	if err != nil {
		return nil, AttachCardRemedy(err, subcommand, title, plane)
	}
	burden, bErr := task.DeriveTaskBurden(f.Burden, body)
	if bErr != nil {
		return nil, bErr
	}
	ac, verifyCmd := task.ExtractCardIRFromBody(body)
	return &ResolvedCardIR{
		Body:               body,
		Burden:             burden,
		ScopePaths:         paths,
		Obligations:        obligations,
		AcceptanceCriteria: ac,
		VerifyCmd:          verifyCmd,
	}, nil
}

func readRawCardBody(stdin io.Reader, fileFlag, descFlag string) (string, error) {
	trimmedFile := strings.TrimSpace(fileFlag)
	if trimmedFile == "-" {
		if stdin == nil {
			stdin = os.Stdin
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return "", types.NewNomosError(types.ErrCodeValidationFailed, "failed reading task card from stdin: %v", err)
		}
		return string(data), nil
	}
	if trimmedFile != "" {
		data, err := os.ReadFile(trimmedFile)
		if err != nil {
			return "", types.NewNomosError(types.ErrCodeValidationFailed, "failed reading task card file %q: %v", trimmedFile, err)
		}
		return string(data), nil
	}
	return descFlag, nil
}

// AttachCardRemedy wraps a task-card validation error with an actionable CLI invocation hint (@intent task_lifecycle_cli_spec.md).
func AttachCardRemedy(err error, subcommand, title, plane string) error {
	remedy := task.TaskCardRemedy(subcommand, title, plane)
	if nErr, ok := err.(*types.NomosError); ok {
		return nErr.WithRemedy(remedy)
	}
	return types.NewNomosError(types.ErrCodeValidationFailed, "%v", err).WithRemedy(remedy)
}

// NormalizePlaneInput normalizes shorthand INT/SUB plane flags against optional explicit task keys (@intent task_lifecycle_cli_spec.md).
func NormalizePlaneInput(plane, customKey string) string {
	switch strings.ToLower(strings.TrimSpace(plane)) {
	case "sub", "substrate":
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(customKey)), "INT-") {
			return "intent"
		}
		return "substrate"
	case "int", "intent":
		return "intent"
	default:
		return strings.ToLower(strings.TrimSpace(plane))
	}
}
