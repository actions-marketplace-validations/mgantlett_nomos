// @intent task_lifecycle_cli_spec.md
package empiricallab

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// AutotuneSchemaVersion identifies Open-Core performance and cost Pareto autotuning scorecards.
const AutotuneSchemaVersion = "nomos.empiricallab.autotune/v1"

// AutotuneSample captures correctness and performance/cost measurements for one candidate commit.
type AutotuneSample struct {
	Label        string  `json:"label"`
	CommitSHA    string  `json:"commit_sha,omitempty"`
	LatencyMs    float64 `json:"latency_ms"`
	AllocBytes   int64   `json:"alloc_bytes"`
	TokensUsed   int     `json:"tokens_used"`
	CostUSD      float64 `json:"cost_usd"`
	VerifyPassed bool    `json:"verify_passed"`
	PPABreaches  int     `json:"ppa_breaches"`
}

// AutotuneTolerance bounds acceptable percentage regression across non-target dimensions.
type AutotuneTolerance struct {
	MaxLatencyRegressionPct float64 `json:"max_latency_regression_pct"`
	MaxAllocRegressionPct   float64 `json:"max_alloc_regression_pct"`
	MaxCostRegressionPct    float64 `json:"max_cost_regression_pct"`
	RequireStrictGain       bool    `json:"require_strict_gain"`
}

// AutotuneRatchetReport records the fail-closed Pareto verdict and SHA-256 scorecard digest.
type AutotuneRatchetReport struct {
	SchemaVersion   string            `json:"schema_version"`
	BenchmarkID     string            `json:"benchmark_id"`
	SpecTaskKey     string            `json:"spec_task_key"`
	Baseline        AutotuneSample    `json:"baseline"`
	Candidate       AutotuneSample    `json:"candidate"`
	Tolerance       AutotuneTolerance `json:"tolerance"`
	LatencyDeltaPct float64           `json:"latency_delta_pct"`
	AllocDeltaPct   float64           `json:"alloc_delta_pct"`
	CostDeltaPct    float64           `json:"cost_delta_pct"`
	ParetoImproved  bool              `json:"pareto_improved"`
	Accepted        bool              `json:"accepted"`
	Violations      []string          `json:"violations,omitempty"`
	EvaluatedAt     string            `json:"evaluated_at"`
	ScorecardDigest string            `json:"scorecard_digest"`
}

// DefaultAutotuneTolerance returns conservative non-regression bounds requiring strict Pareto gain.
func DefaultAutotuneTolerance() AutotuneTolerance {
	return AutotuneTolerance{
		MaxLatencyRegressionPct: 2.0,
		MaxAllocRegressionPct:   2.0,
		MaxCostRegressionPct:    1.0,
		RequireStrictGain:       true,
	}
}

// EvaluateAutotuneRatchet enforces correctness gates and Pareto non-regression across latency,
// allocation, and cost before promoting an autotuning candidate.
func EvaluateAutotuneRatchet(
	benchmarkID, specTaskKey string,
	baseline, candidate AutotuneSample,
	tol AutotuneTolerance,
) (*AutotuneRatchetReport, error) {
	if err := validateAutotuneInputs(benchmarkID, specTaskKey, baseline, candidate); err != nil {
		return nil, err
	}
	latDelta := computeDeltaPct(baseline.LatencyMs, candidate.LatencyMs)
	allocDelta := computeDeltaPct(float64(baseline.AllocBytes), float64(candidate.AllocBytes))
	costDelta := computeDeltaPct(baseline.CostUSD, candidate.CostUSD)

	noRegress := latDelta <= tol.MaxLatencyRegressionPct && allocDelta <= tol.MaxAllocRegressionPct && costDelta <= tol.MaxCostRegressionPct
	strictGain := latDelta < 0 || allocDelta < 0 || costDelta < 0
	paretoImproved := noRegress && strictGain

	violations := collectAutotuneViolations(candidate, latDelta, allocDelta, costDelta, tol, paretoImproved)
	rep := AutotuneRatchetReport{
		SchemaVersion:   AutotuneSchemaVersion,
		BenchmarkID:     strings.TrimSpace(benchmarkID),
		SpecTaskKey:     strings.TrimSpace(specTaskKey),
		Baseline:        baseline,
		Candidate:       candidate,
		Tolerance:       tol,
		LatencyDeltaPct: latDelta,
		AllocDeltaPct:   allocDelta,
		CostDeltaPct:    costDelta,
		ParetoImproved:  paretoImproved,
		Accepted:        len(violations) == 0,
		Violations:      violations,
		EvaluatedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	rep.ScorecardDigest = ComputeAutotuneScorecardDigest(rep)
	return &rep, nil
}

func validateAutotuneInputs(benchmarkID, specTaskKey string, baseline, candidate AutotuneSample) error {
	if strings.TrimSpace(benchmarkID) == "" || strings.TrimSpace(specTaskKey) == "" {
		return errors.New("benchmark_id and spec_task_key are required")
	}
	if strings.TrimSpace(baseline.Label) == "" || strings.TrimSpace(candidate.Label) == "" {
		return errors.New("baseline and candidate labels are required")
	}
	if baseline.LatencyMs < 0 || candidate.LatencyMs < 0 || baseline.AllocBytes < 0 || candidate.AllocBytes < 0 || baseline.CostUSD < 0 || candidate.CostUSD < 0 {
		return errors.New("autotune metrics must be non-negative")
	}
	return nil
}

func collectAutotuneViolations(
	candidate AutotuneSample,
	latDelta, allocDelta, costDelta float64,
	tol AutotuneTolerance,
	paretoImproved bool,
) []string {
	var violations []string
	if !candidate.VerifyPassed {
		violations = append(violations, "ERR_CORRECTNESS_GATE_FAILED")
	}
	if candidate.PPABreaches > 0 {
		violations = append(violations, fmt.Sprintf("ERR_PPA_BUDGET_BREACHED(%d)", candidate.PPABreaches))
	}
	if latDelta > tol.MaxLatencyRegressionPct {
		violations = append(violations, fmt.Sprintf("ERR_LATENCY_REGRESSION(%.2f>%.2f)", latDelta, tol.MaxLatencyRegressionPct))
	}
	if allocDelta > tol.MaxAllocRegressionPct {
		violations = append(violations, fmt.Sprintf("ERR_ALLOC_REGRESSION(%.2f>%.2f)", allocDelta, tol.MaxAllocRegressionPct))
	}
	if costDelta > tol.MaxCostRegressionPct {
		violations = append(violations, fmt.Sprintf("ERR_COST_REGRESSION(%.2f>%.2f)", costDelta, tol.MaxCostRegressionPct))
	}
	if tol.RequireStrictGain && !paretoImproved {
		violations = append(violations, "ERR_NO_PARETO_GAIN")
	}
	return violations
}

func computeDeltaPct(base, cand float64) float64 {
	if base <= 0 {
		if cand <= 0 {
			return 0
		}
		return 100.0
	}
	return math.Round(((cand-base)/base)*10000) / 100
}

// ComputeAutotuneScorecardDigest returns a deterministic sha256:<hex> digest excluding EvaluatedAt.
func ComputeAutotuneScorecardDigest(rep AutotuneRatchetReport) string {
	rep.EvaluatedAt = ""
	rep.ScorecardDigest = ""
	return computeCanonicalSHA256(rep)
}
