package dynphys

import (
	"path/filepath"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/interproc"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

type interprocGateSpec struct {
	id         vscope.GateIdentity
	scan       func(map[string][]byte) []interproc.Finding
	passMsg    string
	failLabel  string
	remedy     string
	errPrefix  string
}

func evaluateInterprocGate(ctx *vscope.VerifyContext, g interprocGateSpec) (*vscope.GateResult, error) {
	if shouldSkipPhysicsGate(ctx) {
		return g.id.Pass(g.passMsg), nil
	}
	root := vscope.ResolveTargetRoot(ctx)
	corpus, scopeFiles, skip, err := loadPhysicsCorpusAndScope(ctx, root)
	if err != nil {
		return nil, types.NewNomosError(types.ErrCodeCore, "%s: %v", g.errPrefix, err)
	}
	if skip || len(corpus) == 0 {
		return g.id.Pass("no target files in scope for " + g.id.ProbeID), nil
	}
	findings := g.scan(corpus)
	if shouldRatchetNetNewPhysics(ctx, scopeFiles) && len(findings) > 0 {
		findings = g.filterNetNew(ctx, root, corpus, scopeFiles, findings)
	}
	violations := make([]string, 0, len(findings))
	for _, f := range findings {
		violations = append(violations, interproc.FormatFinding(f))
	}
	return vscope.NewGateOutcome(g.id, violations, g.passMsg, g.failLabel, g.remedy), nil
}

func buildBaselinePhysicsCorpus(
	ctx *vscope.VerifyContext,
	root string,
	corpus map[string][]byte,
	scopeFiles map[string]bool,
) (map[string][]byte, bool) {
	probeDone := false
	hasBaseline := false
	baseCorpus := make(map[string][]byte, len(corpus))
	for rel, raw := range corpus {
		cleanRel := filepath.ToSlash(filepath.Clean(rel))
		if len(scopeFiles) > 0 && !scopeFiles[cleanRel] {
			baseCorpus[rel] = raw
			continue
		}
		absPath := filepath.Join(root, filepath.FromSlash(cleanRel))
		if baseBytes, ok := polygate.LoadBaselineFileBytes(ctx, root, absPath); ok {
			baseCorpus[rel] = baseBytes
			hasBaseline = true
			continue
		}
		if !probeDone {
			probeDone = true
			_, gitErr := workspace.RunSafeGit(root, "rev-parse", "--verify", "HEAD")
			hasBaseline = gitErr == nil
		}
		if !hasBaseline {
			return nil, false
		}
	}
	return baseCorpus, true
}

func (g interprocGateSpec) filterNetNew(
	ctx *vscope.VerifyContext,
	root string,
	corpus map[string][]byte,
	scopeFiles map[string]bool,
	cur []interproc.Finding,
) []interproc.Finding {
	baseCorpus, ok := buildBaselinePhysicsCorpus(ctx, root, corpus, scopeFiles)
	if !ok {
		return cur
	}
	baseCounts := make(map[string]int)
	for _, bf := range g.scan(baseCorpus) {
		baseCounts[bf.File+"|"+bf.Kind+"|"+bf.Symbol]++
	}
	var netNew []interproc.Finding
	for _, f := range cur {
		k := f.File + "|" + f.Kind + "|" + f.Symbol
		if baseCounts[k] > 0 {
			baseCounts[k]--
			continue
		}
		netNew = append(netNew, f)
	}
	return netNew
}

// CallEffectCausalityGate detects k-hop transitive loop I/O, lock-held I/O, and ABBA lock cycles (Cell 1.1, Law 1).
type CallEffectCausalityGate struct{}

// Name returns the canonical display name of the call-effect causality gate.
func (g *CallEffectCausalityGate) Name() string {
	return "Inter-Procedural Call-Effect & Lock-Cycle Invariant"
}

// Evaluate verifies scoped 12-language sources introduce zero transitive loop I/O, lock-held I/O, or ABBA lock cycles.
// @intent polyglot_ast_gate_spec.md #XrayReport
func (g *CallEffectCausalityGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return evaluateInterprocGate(ctx, interprocGateSpec{
		id:        vscope.GateIdentity{Name: g.Name(), ProbeID: "call_effect_causality", Law: 1, Ring: ringSyntactic},
		scan:      interproc.ScanCorpusCallEffects,
		passMsg:   "zero inter-procedural loop I/O or lock-order cycle defects detected",
		failLabel: "inter-procedural call-effect violation(s)",
		remedy:    "hoist multi-hop SQL/HTTP calls out of loops, move transitive I/O outside mutex locks, and enforce a strict canonical lock acquisition order (Law 1)",
		errPrefix: "call-effect causality scan failed",
	})
}

// ResourceLifecycleGate enforces path-sensitive handle acquire/release conservation across 12 languages (Cell 7.2, Law 7).
type ResourceLifecycleGate struct{}

// Name returns the canonical display name of the resource lifecycle gate.
func (g *ResourceLifecycleGate) Name() string {
	return "Resource Lifecycle Conservation Invariant"
}

// Evaluate verifies acquired files, rows, HTTP bodies, contexts, tickers, and subscriptions are released or transferred.
// @intent polyglot_ast_gate_spec.md #XrayReport
func (g *ResourceLifecycleGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return evaluateInterprocGate(ctx, interprocGateSpec{
		id:        vscope.GateIdentity{Name: g.Name(), ProbeID: "resource_lifecycle", Law: 7, Ring: ringDynamic},
		scan:      interproc.ScanCorpusResourceLifecycles,
		passMsg:   "zero resource lifecycle leaks detected",
		failLabel: "resource lifecycle violation(s)",
		remedy:    "pair every local file, sql.Rows, HTTP body, ticker, cancel func, or UI listener with a dominating defer/Close/cancel/onDestroy release or explicit return (Law 7)",
		errPrefix: "resource lifecycle scan failed",
	})
}

// RetryIdempotencyGate blocks unbounded zero-backoff retry storms and non-idempotent INSERT retries (Cell 7.2, Law 7).
type RetryIdempotencyGate struct{}

// Name returns the canonical display name of the retry idempotency gate.
func (g *RetryIdempotencyGate) Name() string {
	return "Retry-Storm & Idempotency Physics Invariant"
}

// Evaluate verifies retry loops use explicit backoff waits and idempotent write guards.
// @intent polyglot_ast_gate_spec.md #XrayReport
func (g *RetryIdempotencyGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return evaluateInterprocGate(ctx, interprocGateSpec{
		id:        vscope.GateIdentity{Name: g.Name(), ProbeID: "retry_idempotency", Law: 7, Ring: ringDynamic},
		scan:      interproc.ScanCorpusRetryIdempotency,
		passMsg:   "zero retry-storm or non-idempotent retry violations detected",
		failLabel: "retry idempotency violation(s)",
		remedy:    "add bounded backoff sleep between network/SQL retry attempts and guard retried SQL writes with ON CONFLICT / UPSERT or idempotency keys (Law 7)",
		errPrefix: "retry idempotency scan failed",
	})
}

// WireConservationGate enforces cross-language HTTP producer DTO to consumer field parity (Cell 4.2, Law 4).
type WireConservationGate struct{}

// Name returns the canonical display name of the wire conservation gate.
func (g *WireConservationGate) Name() string {
	return "Cross-Language Wire Conservation Invariant"
}

// Evaluate verifies internal client field accesses match typed backend route response DTOs across 12 languages.
// @intent polyglot_ast_gate_spec.md #XrayReport
func (g *WireConservationGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return evaluateInterprocGate(ctx, interprocGateSpec{
		id:        vscope.GateIdentity{Name: g.Name(), ProbeID: "wire_conservation", Law: 4, Ring: ringDynamic},
		scan:      interproc.ScanCorpusWireConservation,
		passMsg:   "zero cross-language wire contract drifts detected",
		failLabel: "cross-language wire conservation violation(s)",
		remedy:    "align frontend/client JSON property reads with the serialized producer DTO fields for the matched /api/* route (Law 4)",
		errPrefix: "wire conservation scan failed",
	})
}

// ClosureRaceSafetyGate detects unsynchronized captured outer mutations inside spawned concurrent closures (Cell 3.2, Law 3).
type ClosureRaceSafetyGate struct{}

// Name returns the canonical display name of the closure race safety gate.
func (g *ClosureRaceSafetyGate) Name() string {
	return "Concurrent Closure-Capture Race Safety Invariant"
}

// Evaluate verifies spawned goroutines and threads do not mutate unsynchronized outer bindings.
// @intent polyglot_ast_gate_spec.md #XrayReport
func (g *ClosureRaceSafetyGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return evaluateInterprocGate(ctx, interprocGateSpec{
		id:        vscope.GateIdentity{Name: g.Name(), ProbeID: "closure_race_safety", Law: 3, Ring: ringDynamic},
		scan:      interproc.ScanCorpusClosureRaces,
		passMsg:   "zero concurrent closure-capture race hazards detected",
		failLabel: "closure-capture race violation(s)",
		remedy:    "guard shared outer variables and maps with a sync.Mutex/atomic, send results over a channel, or write to disjoint pre-allocated slice indices (Law 3)",
		errPrefix: "closure race safety scan failed",
	})
}

// TestOracleSignalGate detects mock-echo tautologies and hollow multi-mock test oracles (Cell 2.2, Law 2).
type TestOracleSignalGate struct{}

// Name returns the canonical display name of the test oracle signal gate.
func (g *TestOracleSignalGate) Name() string {
	return "Epistemic Test-Oracle Signal Invariant"
}

// Evaluate verifies unit tests invoke real production symbols and assert output state beyond mock echoes.
// @intent polyglot_ast_gate_spec.md #XrayReport
func (g *TestOracleSignalGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	return evaluateInterprocGate(ctx, interprocGateSpec{
		id:        vscope.GateIdentity{Name: g.Name(), ProbeID: "test_oracle_signal", Law: 2, Ring: ringDynamic},
		scan:      interproc.ScanCorpusTestOracles,
		passMsg:   "zero mock-echo or hollow multi-mock test oracles detected",
		failLabel: "test-oracle signal violation(s)",
		remedy:    "invoke real production code paths under test and assert concrete returned values or state transitions rather than mocking echoes or checking err==nil alone (Law 2)",
		errPrefix: "test-oracle signal scan failed",
	})
}
