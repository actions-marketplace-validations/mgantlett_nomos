// Package customgate executes declarative custom_gates commands under Nomos Subprocess Protocol v1.
package customgate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const customGateRing = "syntactic"

type customGateJSONEnvelope struct {
	Passed  *bool  `json:"passed"`
	Message string `json:"message"`
	Remedy  string `json:"remedy"`
}

// EvaluateCustomGates executes all configured governance.quality_gates.custom_gates entries.
// When custom_gates is empty, it returns nil so default repos preserve the 58-gate baseline.
func EvaluateCustomGates(ctx *vscope.VerifyContext) ([]*vscope.GateResult, error) {
	cfg := vscope.ResolveVerifyConfig(ctx)
	if cfg == nil || len(cfg.Governance.QualityGates.CustomGates) == 0 {
		return nil, nil
	}
	workDir := vscope.ResolveTargetRootOrDot(ctx)
	diffScoped := vscope.ResolveEffectiveVerifyScope(ctx) == config.VerifyScopeDiff
	var modified []string
	if diffScoped {
		modified = vscope.GetModifiedFilesInScope(ctx, workDir)
	}
	results := make([]*vscope.GateResult, 0, len(cfg.Governance.QualityGates.CustomGates))
	for _, gateCfg := range cfg.Governance.QualityGates.CustomGates {
		res := evaluateSingleCustomGate(ctx, cfg, workDir, diffScoped, modified, gateCfg)
		results = append(results, res)
	}
	return results, nil
}

// evaluateSingleCustomGate runs one custom gate command and maps output into a GateResult.
func evaluateSingleCustomGate(
	ctx *vscope.VerifyContext,
	cfg *config.EcosystemConfig,
	workDir string,
	diffScoped bool,
	modified []string,
	gateCfg config.CustomGateConfig,
) *vscope.GateResult {
	start := time.Now()
	probeID := "custom:" + strings.TrimSpace(gateCfg.ID)
	spec := vscope.GateIdentity{
		Name:    gateCfg.EffectiveName(),
		ProbeID: probeID,
		Law:     7,
		Ring:    customGateRing,
	}
	if diffScoped && len(gateCfg.ScopePaths) > 0 && !matchesAnyModified(gateCfg.ScopePaths, modified) {
		res := spec.Pass("no modified files match scope_paths; skipped in diff scope")
		res.Skipped = true
		res.DurationMicros = time.Since(start).Microseconds()
		return res
	}
	stdout, stderr, runErr := runCustomGateCommand(workDir, ctx.RepoRoot, gateCfg)
	res := buildCustomGateResult(spec, cfg, gateCfg, stdout, stderr, runErr)
	res.DurationMicros = time.Since(start).Microseconds()
	return res
}

// matchesAnyModified reports whether at least one modified file matches scopePaths.
func matchesAnyModified(scopePaths, modified []string) bool {
	for _, path := range modified {
		if config.MatchesAnyConfigGlob(scopePaths, path) {
			return true
		}
	}
	return false
}

// runCustomGateCommand executes gateCfg.Command with Nomos Subprocess Protocol v1 env variables.
func runCustomGateCommand(workDir, repoRoot string, gateCfg config.CustomGateConfig) (string, string, error) {
	timeout := time.Duration(gateCfg.EffectiveTimeoutSeconds()) * time.Second
	runCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := buildShellCommand(runCtx, gateCfg.Command)
	cmd.Dir = workDir
	root := repoRoot
	if strings.TrimSpace(root) == "" {
		root = workDir
	}
	cmd.Env = append(os.Environ(),
		"NOMOS_PLUGIN_PROTOCOL="+config.PluginProtocolVersion,
		"NOMOS_REPO_ROOT="+root,
	)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return strings.TrimSpace(outBuf.String()), strings.TrimSpace(errBuf.String()), err
}

// buildShellCommand creates a platform-appropriate shell invocation for a custom gate command.
func buildShellCommand(ctx context.Context, command string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.CommandContext(ctx, "cmd", "/C", command)
	}
	return exec.CommandContext(ctx, "sh", "-c", command)
}

// buildCustomGateResult translates JSON envelope or exit status into a fail-closed GateResult.
func buildCustomGateResult(
	spec vscope.GateIdentity,
	cfg *config.EcosystemConfig,
	gateCfg config.CustomGateConfig,
	stdout, stderr string,
	runErr error,
) *vscope.GateResult {
	remedy := strings.TrimSpace(gateCfg.Remedy)
	if remedy == "" {
		remedy = fmt.Sprintf("fix violations reported by custom gate %q", gateCfg.ID)
	}
	if env, ok := parseCustomGateJSON(stdout); ok {
		passed := runErr == nil
		if env.Passed != nil {
			passed = *env.Passed
		}
		msg := strings.TrimSpace(env.Message)
		if strings.TrimSpace(env.Remedy) != "" {
			remedy = strings.TrimSpace(env.Remedy)
		}
		if passed {
			if msg == "" {
				msg = fmt.Sprintf("custom gate %q passed", gateCfg.ID)
			}
			return spec.Pass(msg)
		}
		if msg == "" {
			msg = fmt.Sprintf("custom gate %q rejected verification", gateCfg.ID)
		}
		return finalizeCustomFailure(spec, cfg, gateCfg, msg, remedy)
	}
	if runErr == nil {
		return spec.Pass(fmt.Sprintf("custom gate %q passed", gateCfg.ID))
	}
	snippet := firstNonEmptySnippet(stderr, stdout, runErr.Error())
	msg := fmt.Sprintf("custom gate %q failed: %s", gateCfg.ID, snippet)
	return finalizeCustomFailure(spec, cfg, gateCfg, msg, remedy)
}

// finalizeCustomFailure respects brownfield warn severity when strict_mode is false.
func finalizeCustomFailure(
	spec vscope.GateIdentity,
	cfg *config.EcosystemConfig,
	gateCfg config.CustomGateConfig,
	msg, remedy string,
) *vscope.GateResult {
	if cfg != nil && !cfg.Governance.QualityGates.StrictMode && gateCfg.EffectiveSeverity() == config.ProbeSeverityWarn {
		res := spec.Pass(advisoryWarnPrefix + msg)
		res.DebtFlagged = true
		res.Remedy = remedy
		return res
	}
	return spec.Fail(msg, remedy)
}

// parseCustomGateJSON parses an optional single-line JSON protocol payload from stdout.
func parseCustomGateJSON(stdout string) (customGateJSONEnvelope, bool) {
	trimmed := strings.TrimSpace(stdout)
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return customGateJSONEnvelope{}, false
	}
	var env customGateJSONEnvelope
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		return customGateJSONEnvelope{}, false
	}
	if env.Passed == nil && strings.TrimSpace(env.Message) == "" && strings.TrimSpace(env.Remedy) == "" {
		return customGateJSONEnvelope{}, false
	}
	return env, true
}

// firstNonEmptySnippet selects and truncates the most informative diagnostic line.
func firstNonEmptySnippet(candidates ...string) string {
	for _, c := range candidates {
		trimmed := strings.TrimSpace(c)
		if trimmed == "" {
			continue
		}
		if len(trimmed) > 220 {
			return trimmed[:220] + "..."
		}
		return trimmed
	}
	return "non-zero exit status"
}
