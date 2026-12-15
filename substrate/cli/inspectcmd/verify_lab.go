// @intent task_lifecycle_cli_spec.md nomos_intent_traceability_spec.md #VerifiedReceipt
package inspectcmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mgantlett/nomos/substrate/pkg/receipt"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/empiricallab"
	"github.com/spf13/cobra"
)

// VerifyLabFlags configures single-repo empirical lab and offline receipt verification modes on `nomos verify`.
type VerifyLabFlags struct {
	RunbookPath       string
	SkipRunbookExec   bool
	AutotuneInputPath string
	CheckReceiptPath  string
	ExpectCommit      string
}

// AutotuneVerifyPayload is the JSON input schema for `nomos verify --autotune`.
type AutotuneVerifyPayload struct {
	BenchmarkID string                          `json:"benchmark_id"`
	SpecTaskKey string                          `json:"spec_task_key"`
	Baseline    empiricallab.AutotuneSample     `json:"baseline"`
	Candidate   empiricallab.AutotuneSample     `json:"candidate"`
	Tolerance   *empiricallab.AutotuneTolerance `json:"tolerance,omitempty"`
}

// BindVerifyLabFlags attaches --runbook, --skip-exec, --autotune, --check-receipt, and --expect-commit onto `nomos verify`.
// @intent task_lifecycle_cli_spec.md nomos_intent_traceability_spec.md #VerifiedReceipt
func BindVerifyLabFlags(cmd *cobra.Command, f *VerifyLabFlags) {
	cmd.Flags().StringVar(&f.RunbookPath, "runbook", "", "Execute tagged Markdown runbook commands in an isolated temp directory and audit citation drift")
	cmd.Flags().BoolVar(&f.SkipRunbookExec, "skip-exec", false, "Audit runbook citation drift and block extraction without executing shell blocks")
	cmd.Flags().StringVar(&f.AutotuneInputPath, "autotune", "", "Evaluate single-repo Pareto autotuning ratchet JSON payload (or '-' for stdin)")
	cmd.Flags().StringVar(&f.CheckReceiptPath, "check-receipt", "", "Verify a PRProofReceipt JSON or Markdown file (or '-' for stdin) offline in ~2ms")
	cmd.Flags().StringVar(&f.ExpectCommit, "expect-commit", "", "Require --check-receipt head_commit to match the given Git SHA or >=7-char prefix")
}

// MaybeRunEmpiricalLabVerify executes --check-receipt, --runbook, or --autotune verification when requested.
// @intent task_lifecycle_cli_spec.md nomos_intent_traceability_spec.md #VerifiedReceipt
func MaybeRunEmpiricalLabVerify(cmd *cobra.Command, targetDir string, f VerifyLabFlags, jsonOutput bool) (bool, error) {
	if checkPath := strings.TrimSpace(f.CheckReceiptPath); checkPath != "" {
		return true, runVerifyCheckReceipt(cmd, checkPath, strings.TrimSpace(f.ExpectCommit), jsonOutput)
	}
	runbook := strings.TrimSpace(f.RunbookPath)
	autotune := strings.TrimSpace(f.AutotuneInputPath)
	if runbook == "" && autotune == "" {
		return false, nil
	}
	if runbook != "" && autotune != "" {
		return true, types.NewNomosError(types.ErrCodeValidationFailed, "cannot combine --runbook and --autotune on nomos verify")
	}
	if runbook != "" {
		return true, runVerifyRunbook(cmd, targetDir, runbook, f.SkipRunbookExec, jsonOutput)
	}
	return true, runVerifyAutotune(cmd, autotune, jsonOutput)
}

func runVerifyCheckReceipt(cmd *cobra.Command, checkPath, expectCommit string, jsonOutput bool) error {
	opts := receipt.ReceiptVerifyOptions{ExpectCommit: expectCommit}
	var (
		verified *receipt.VerifiedReceipt
		err      error
	)
	if checkPath == "-" {
		verified, err = receipt.VerifyReader(cmd.InOrStdin(), opts)
	} else {
		verified, err = receipt.VerifyFile(checkPath, opts)
	}
	if err != nil {
		return types.NewNomosError(types.ErrCodeInvariant, "receipt verification failed: %v", err).
			WithRemedy("regenerate an untampered passing receipt via 'nomos verify --pr --json'")
	}
	if jsonOutput {
		return writeIndentedJSON(cmd.OutOrStdout(), verified)
	}
	_, wErr := fmt.Fprintf(
		cmd.OutOrStdout(),
		"✓ PR Proof Receipt Verified · %s @ %s · %d/%d gates · sha256:%s\n",
		verified.ProjectName, verified.HeadCommit, verified.GatesPassed, verified.GatesTotal, verified.ReceiptSHA256,
	)
	return wErr
}

func runVerifyRunbook(cmd *cobra.Command, repoRoot, docPath string, skipExec, jsonOutput bool) error {
	var runner empiricallab.CommandRunner
	if skipExec {
		runner = func(_ context.Context, _, _ string) (int, string, error) {
			return 0, "skipped (--skip-exec)", nil
		}
	}
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	rep, err := empiricallab.VerifyExecutableRunbook(ctx, repoRoot, docPath, runner)
	if err != nil {
		return types.NewNomosError(types.ErrCodeInvariant, "runbook verification failed: %v", err)
	}
	if err := writeRunbookReport(cmd.OutOrStdout(), rep, jsonOutput); err != nil {
		return err
	}
	if !rep.Passed {
		return types.NewNomosError(
			types.ErrCodeInvariant,
			"runbook verification rejected: %d/%d blocks passed, %d drift finding(s)",
			rep.BlocksPassed, rep.BlocksTotal, len(rep.DriftFindings),
		)
	}
	return nil
}

func writeRunbookReport(out io.Writer, rep *empiricallab.RunbookVerifyReport, jsonOutput bool) error {
	if jsonOutput {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	_, err := fmt.Fprintf(
		out,
		"Runbook Verify [%s] Passed: %v | Blocks: %d/%d | Drift: %d | Digest: %s\n",
		rep.DocPath, rep.Passed, rep.BlocksPassed, rep.BlocksTotal, len(rep.DriftFindings), rep.ReceiptDigest,
	)
	return err
}

func runVerifyAutotune(cmd *cobra.Command, inputPath string, jsonOutput bool) error {
	var raw []byte
	var err error
	if inputPath == "-" {
		raw, err = io.ReadAll(io.LimitReader(cmd.InOrStdin(), 4<<20))
	} else {
		raw, err = os.ReadFile(inputPath)
	}
	if err != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "read autotune input %q: %v", inputPath, err)
	}
	var payload AutotuneVerifyPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "decode autotune JSON %q: %v", inputPath, err)
	}
	tol := empiricallab.DefaultAutotuneTolerance()
	if payload.Tolerance != nil {
		tol = *payload.Tolerance
	}
	rep, err := empiricallab.EvaluateAutotuneRatchet(payload.BenchmarkID, payload.SpecTaskKey, payload.Baseline, payload.Candidate, tol)
	if err != nil {
		return types.NewNomosError(types.ErrCodeValidationFailed, "autotune evaluation failed: %v", err)
	}
	if err := writeAutotuneReport(cmd.OutOrStdout(), rep, jsonOutput); err != nil {
		return err
	}
	if !rep.Accepted {
		return types.NewNomosError(types.ErrCodeInvariant, "autotune ratchet rejected: %s", strings.Join(rep.Violations, ", "))
	}
	return nil
}

func writeAutotuneReport(out io.Writer, rep *empiricallab.AutotuneRatchetReport, jsonOutput bool) error {
	if jsonOutput {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	_, err := fmt.Fprintf(
		out,
		"Autotune Ratchet [%s] Accepted: %v | Lat: %.2f%% | Alloc: %.2f%% | Cost: %.2f%% | Digest: %s\n",
		rep.BenchmarkID, rep.Accepted, rep.LatencyDeltaPct, rep.AllocDeltaPct, rep.CostDeltaPct, rep.ScorecardDigest,
	)
	return err
}
