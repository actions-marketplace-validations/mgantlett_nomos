// Package polyast provides pure-Go polyglot AST verification and Cognitive Debt Scoring across 12 languages.
// @intent polyglot_ast_gate_spec.md
package polyast

// FunctionMetric captures per-function complexity and line count metrics.
type FunctionMetric struct {
	File           string `json:"file"`
	Line           int    `json:"line"`
	Name           string `json:"name"`
	Complexity     int    `json:"complexity"`
	Cognitive      int    `json:"cognitive,omitempty"`
	MaxNesting     int    `json:"max_nesting,omitempty"`
	NPath          int    `json:"npath,omitempty"`
	Exits          int    `json:"exits,omitempty"`
	TrivialWrapper bool   `json:"trivial_wrapper,omitempty"`
	LOC            int    `json:"loc"`
	Documented     bool   `json:"documented"`
	EmptyBlock     bool   `json:"empty_block,omitempty"`
}

// FileMetric captures per-file line count and cognitive debt metrics.
type FileMetric struct {
	Name         string `json:"name"`
	LOC          int    `json:"loc"`
	CDS          int    `json:"cds"`
	WrapperBurst bool   `json:"wrapper_burst,omitempty"`
}

// GateEvaluationReport aggregates polyglot AST verification findings.
type GateEvaluationReport struct {
	Functions       []FunctionMetric `json:"functions"`
	Files           []FileMetric     `json:"files"`
	Documented      int              `json:"documented"`
	Total           int              `json:"total"`
	Density         int              `json:"density"`
	EmptyBlocks     []string         `json:"empty_blocks,omitempty"`
	SkippedTests    []string         `json:"skipped_tests,omitempty"`
	HeadingLevels   []int            `json:"heading_levels,omitempty"`
	OutlineVerified bool             `json:"outline_verified,omitempty"`
	Passed          bool             `json:"pass"`
}

// EngineThresholds holds DoD thresholds for polyglot evaluation (#EngineThresholds).
type EngineThresholds struct {
	MaxComplexity        int
	MaxFuncLOC           int
	MaxFileLOC           int
	MaxCDS               int
	MinDocstringDensity  int
	MaxNPath             int
	BlockTrivialWrappers bool
}

// DefaultEngineThresholds returns canonical DoD thresholds.
func DefaultEngineThresholds() EngineThresholds {
	return EngineThresholds{
		MaxComplexity:       15,
		MaxFuncLOC:          60,
		MaxFileLOC:          400,
		MaxCDS:              45,
		MinDocstringDensity: 10,
	}
}

// CalculateCDS computes the mathematical Cognitive Debt Score for a file:
// CDS(S) = sum(max(0, M(F) - 10) * 2.0 + max(0, LOC(F) - 30) * 0.5) + max(0, 100 - Density) * 0.2
// @intent polyglot_ast_gate_spec.md #PolyglotASTEngine
func CalculateCDS(functions []FunctionMetric, density int) int {
	var debt float64
	for _, fn := range functions {
		if fn.Complexity > 10 {
			debt += float64(fn.Complexity-10) * 2.0
		}
		if fn.LOC > 30 {
			debt += float64(fn.LOC-30) * 0.5
		}
	}
	if density < 100 {
		debt += float64(100-density) * 0.2
	}
	return int(debt)
}
