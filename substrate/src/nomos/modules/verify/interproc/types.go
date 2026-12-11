// Package interproc implements 3rd-order inter-procedural call-effect, resource-lifecycle, retry-idempotency, cross-language wire, closure-race, and test-oracle physics across 12 languages.
// @intent software_physics_engine_spec.md
// @intent polyglot_ast_gate_spec.md
package interproc

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// EffectMask encodes direct and transitive I/O side-effect classes for static call-graph propagation.
type EffectMask uint8

const (
	EffectNone   EffectMask = 0
	EffectSQL    EffectMask = 1 << iota
	EffectNetIO
	EffectDiskIO
)

var effectNetRead EffectMask = 1 << 4

// String formats an EffectMask into a compact human-readable label.
func (m EffectMask) String() string {
	var parts []string
	if m&EffectSQL != 0 {
		parts = append(parts, "sql_io")
	}
	if m&EffectNetIO != 0 {
		parts = append(parts, "net_io")
	}
	if m&EffectDiskIO != 0 {
		parts = append(parts, "disk_io")
	}
	if len(parts) == 0 {
		return "io"
	}
	return strings.Join(parts, "|")
}

// Finding represents a single 3rd-order inter-procedural Software Physics defect (#InterprocFinding).
type Finding struct {
	File    string   `json:"file"`
	Line    int      `json:"line"`
	Kind    string   `json:"kind"`
	Symbol  string   `json:"symbol,omitempty"`
	Detail  string   `json:"detail"`
	Witness []string `json:"witness,omitempty"`
}

// SuiteReport aggregates all 6 3rd-order Software Physics probe results from a single shared CorpusIndex pass.
type SuiteReport struct {
	CallEffects       []Finding
	ResourceLeaks     []Finding
	RetryIdempotency  []Finding
	WireConservation  []Finding
	ClosureRaces      []Finding
	TestOracleSignals []Finding
}

// FormatFinding formats a Finding into canonical file:line diagnostic output.
func FormatFinding(f Finding) string {
	if len(f.Witness) > 0 {
		return fmt.Sprintf("%s:%d: %s (%s) [%s]", f.File, f.Line, f.Kind, f.Detail, strings.Join(f.Witness, " -> "))
	}
	if f.Symbol != "" {
		return fmt.Sprintf("%s:%d: %s (%s: %s)", f.File, f.Line, f.Kind, f.Symbol, f.Detail)
	}
	return fmt.Sprintf("%s:%d: %s (%s)", f.File, f.Line, f.Kind, f.Detail)
}

// ScanAll builds a single shared 12-language CorpusIndex and evaluates all 6 3rd-order Software Physics probes.
func ScanAll(sources map[string][]byte) SuiteReport {
	idx := BuildCorpusIndex(sources)
	var rep SuiteReport
	var wg sync.WaitGroup
	wg.Add(6)
	go func() { defer wg.Done(); rep.CallEffects = ScanCallEffectsAndLocks(idx) }()
	go func() { defer wg.Done(); rep.ResourceLeaks = ScanResourceLifecycles(idx) }()
	go func() { defer wg.Done(); rep.RetryIdempotency = ScanRetryIdempotency(idx) }()
	go func() { defer wg.Done(); rep.WireConservation = ScanWireConservation(idx) }()
	go func() { defer wg.Done(); rep.ClosureRaces = ScanClosureRaces(idx) }()
	go func() { defer wg.Done(); rep.TestOracleSignals = ScanTestOracles(idx) }()
	wg.Wait()
	return rep
}

// ScanCorpusCallEffects runs Probe 53 (call_effect_causality) across a 12-language source corpus.
func ScanCorpusCallEffects(sources map[string][]byte) []Finding {
	return ScanCallEffectsAndLocks(BuildCorpusIndex(sources))
}

// ScanCorpusResourceLifecycles runs Probe 54 (resource_lifecycle) across a 12-language source corpus.
func ScanCorpusResourceLifecycles(sources map[string][]byte) []Finding {
	return ScanResourceLifecycles(BuildCorpusIndex(sources))
}

// ScanCorpusRetryIdempotency runs Probe 55 (retry_idempotency) across a 12-language source corpus.
func ScanCorpusRetryIdempotency(sources map[string][]byte) []Finding {
	return ScanRetryIdempotency(BuildCorpusIndex(sources))
}

// ScanCorpusWireConservation runs Probe 56 (wire_conservation) across a 12-language source corpus.
func ScanCorpusWireConservation(sources map[string][]byte) []Finding {
	return ScanWireConservation(BuildCorpusIndex(sources))
}

// ScanCorpusClosureRaces runs Probe 57 (closure_race_safety) across a 12-language source corpus.
func ScanCorpusClosureRaces(sources map[string][]byte) []Finding {
	return ScanClosureRaces(BuildCorpusIndex(sources))
}

// ScanCorpusTestOracles runs Probe 58 (test_oracle_signal) across a 12-language source corpus.
func ScanCorpusTestOracles(sources map[string][]byte) []Finding {
	return ScanTestOracles(BuildCorpusIndex(sources))
}

func sortFindings(findings []Finding) []Finding {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		if findings[i].Kind != findings[j].Kind {
			return findings[i].Kind < findings[j].Kind
		}
		return findings[i].Detail < findings[j].Detail
	})
	return findings
}
