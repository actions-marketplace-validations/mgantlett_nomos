package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/prproof"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/xray"
	"github.com/spf13/cobra"
)

type xrayCLIOptions struct {
	diffBaseRef    string
	topHotspots    int
	maxFileLOC     int
	maxFuncLOC     int
	maxComplexity  int
	functionsMode  bool
	jsonOutput     bool
	markdownOutput bool
	sarifOutput    bool
	badgeOutput    bool
	badgeSVGOutput bool
}

// NewXrayCmd constructs the zero-init read-only 'nomos xray' command (@intent task_lifecycle_cli_spec.md).
func NewXrayCmd() *cobra.Command {
	var opts xrayCLIOptions

	cmd := &cobra.Command{
		Use:     "xray [dir|paths...]",
		Short:   "Run zero-init read-only brownfield AI-hangover & structural debt diagnostics",
		Long:    tui.HelpXrayLong,
		Example: tui.HelpXrayExample,
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateXrayOutputFlags(opts); err != nil {
				return err
			}
			if opts.functionsMode {
				return executeXrayFunctions(cmd.OutOrStdout(), args, opts)
			}
			if len(args) > 1 {
				return types.NewNomosError(types.ErrCodeValidationFailed, "nomos xray accepts at most 1 directory argument unless --functions is set").
					WithRemedy("pass a single directory or add --functions for multi-path function inspection")
			}
			targetDir, err := resolveXrayTargetDir(args)
			if err != nil {
				return err
			}
			return executeXray(cmd.OutOrStdout(), targetDir, opts)
		},
	}

	cmd.Flags().StringVar(&opts.diffBaseRef, "diff", "", "Restrict X-Ray scan to files added or modified since the given Git ref plus untracked files")
	cmd.Flags().BoolVar(&opts.functionsMode, "functions", false, "Emit compact per-function complexity table (cognitive, cyclomatic, nesting, npath, exits, wrappers)")
	cmd.Flags().BoolVar(&opts.jsonOutput, tui.FlagNameJSON, false, "Emit structured XrayReport as JSON")
	cmd.Flags().BoolVar(&opts.markdownOutput, "markdown", false, "Emit shareable GitHub Markdown diagnostic card")
	cmd.Flags().BoolVar(&opts.sarifOutput, "sarif", false, "Emit OASIS SARIF 2.1.0 JSON report for GitHub Code Scanning")
	cmd.Flags().BoolVar(&opts.badgeOutput, "badge", false, "Emit a shareable Shields.io Markdown score badge snippet")
	cmd.Flags().BoolVar(&opts.badgeSVGOutput, "badge-svg", false, "Emit a standalone deterministic SVG score badge")
	cmd.Flags().IntVar(&opts.topHotspots, "top", xray.DefaultTopHotspots, "Maximum number of ranked structural hotspots to display")
	cmd.Flags().IntVar(&opts.maxFileLOC, "max-file-loc", 0, "Override monolith file LOC threshold (defaults to nomos.yaml or 400)")
	cmd.Flags().IntVar(&opts.maxFuncLOC, "max-func-loc", 0, "Override oversized function LOC threshold (defaults to nomos.yaml or 60)")
	cmd.Flags().IntVar(&opts.maxComplexity, "max-complexity", 0, "Override function cyclomatic complexity threshold (defaults to nomos.yaml or 15)")
	return cmd
}

func validateXrayOutputFlags(opts xrayCLIOptions) error {
	if opts.maxFileLOC < 0 || opts.maxFuncLOC < 0 || opts.maxComplexity < 0 {
		return types.NewNomosError(types.ErrCodeValidationFailed, "threshold overrides (--max-file-loc, --max-func-loc, --max-complexity) must be non-negative").
			WithRemedy("pass positive integers (or omit to use nomos.yaml / canonical defaults)")
	}
	count := 0
	for _, set := range []bool{opts.jsonOutput, opts.markdownOutput, opts.sarifOutput, opts.badgeOutput, opts.badgeSVGOutput} {
		if set {
			count++
		}
	}
	if count > 1 {
		return types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine --json, --markdown, --sarif, --badge, and --badge-svg on nomos xray").
			WithRemedy("specify at most one output flag (--json, --markdown, --sarif, --badge, or --badge-svg)")
	}
	return nil
}

func resolveXrayTargetDir(args []string) (string, error) {
	target := "."
	if len(args) > 0 && args[0] != "" {
		target = args[0]
	} else if cwd, err := os.Getwd(); err == nil {
		target = cwd
	}
	absDir, err := filepath.Abs(target)
	if err != nil {
		return "", types.NewNomosError(types.ErrCodeBoundary, "failed resolving target directory %s: %v", target, err)
	}
	return absDir, nil
}

func executeXrayFunctions(out io.Writer, args []string, opts xrayCLIOptions) error {
	rep, err := xray.ScanFunctions(args, xray.FunctionScanOptions{Top: opts.topHotspots})
	if err != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "xray --functions scan failed: %v", err)
	}
	if opts.jsonOutput {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if eErr := enc.Encode(rep); eErr != nil {
			return eErr
		}
	} else if _, wErr := fmt.Fprint(out, xray.RenderFunctionsTable(rep)); wErr != nil {
		return wErr
	}
	if !rep.Passed {
		return types.NewNomosError(types.ErrCodeInvariant, "xray --functions opt-in gate failed (%d violation(s))", len(rep.Violations))
	}
	return nil
}

func executeXray(out io.Writer, targetDir string, opts xrayCLIOptions) error {
	rep, err := xray.ScanRepository(targetDir, xray.XrayScanOptions{
		TopHotspots:   opts.topHotspots,
		DiffBaseRef:   opts.diffBaseRef,
		MaxFileLOC:    opts.maxFileLOC,
		MaxFuncLOC:    opts.maxFuncLOC,
		MaxComplexity: opts.maxComplexity,
	})
	if err != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "xray scan failed: %v", err).
			WithRemedy("pass an existing repository or valid Git ref to 'nomos xray [dir] [--diff <ref>]'")
	}
	if opts.jsonOutput {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	if opts.sarifOutput {
		raw, sErr := prproof.MarshalSarifIndent(prproof.SarifFromXrayReport(rep, RootCmdVersion))
		if sErr != nil {
			return sErr
		}
		_, wErr := fmt.Fprintln(out, string(raw))
		return wErr
	}
	if opts.badgeOutput {
		_, wErr := fmt.Fprintln(out, xray.FormatBadgeMarkdown(rep))
		return wErr
	}
	if opts.badgeSVGOutput {
		_, wErr := fmt.Fprintln(out, xray.FormatBadgeSVG(rep))
		return wErr
	}
	if opts.markdownOutput {
		_, wErr := fmt.Fprint(out, xray.FormatMarkdown(rep))
		return wErr
	}
	_, wErr := fmt.Fprint(out, tui.RenderXrayTerminal(rep))
	return wErr
}
