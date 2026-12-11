package interproc

import (
	"fmt"
	"go/ast"
	"regexp"
	"strings"
)

var (
	retryLoopHeaderRe = regexp.MustCompile(`\b(?:attempt|retries|retry|maxRetries|maxAttempts)\b`)
	backoffWaitRe     = regexp.MustCompile(`\b(?:Sleep|After|NewTimer|Tick|backoff|Backoff|setTimeout|asyncio\.sleep|time\.sleep|thread::sleep|Thread\.sleep|Task\.Delay|usleep|sleep)\b`)
	rawInsertSQLRe    = regexp.MustCompile(`(?i)\bINSERT\s+INTO\b`)
	idempotentSQLRe   = regexp.MustCompile(`(?i)\b(?:ON\s+CONFLICT|OR\s+IGNORE|OR\s+REPLACE|ON\s+DUPLICATE\s+KEY|UPSERT|MERGE\s+INTO)\b`)
	idempotencyKeyRe  = regexp.MustCompile(`(?i)\b(?:idempotency|dedupe_key|dedupeKey|request_id|requestId)\b`)
)

// ScanRetryIdempotency executes Probe 55 (retry_idempotency): detects zero-backoff or unbounded
// network/SQL retry storms and non-idempotent INSERT/mutation sinks inside retry loops across 12 languages.
func ScanRetryIdempotency(idx *CorpusIndex) []Finding {
	summaries := propagateCallEffects(idx)
	var findings []Finding
	for _, f := range idx.Files {
		if f.GoAST != nil {
			findings = append(findings, scanGoRetryLoops(idx, f, summaries)...)
			continue
		}
		findings = append(findings, scanPolyglotRetryLoops(f)...)
	}
	return sortFindings(findings)
}

func scanGoRetryLoops(idx *CorpusIndex, f *IndexedFile, summaries map[string]*effectSummary) []Finding {
	var out []Finding
	for _, fn := range f.Funcs {
		if fn.GoDecl == nil || fn.GoDecl.Body == nil {
			continue
		}
		ast.Inspect(fn.GoDecl.Body, func(n ast.Node) bool {
			fl, ok := n.(*ast.ForStmt)
			if !ok || fl.Body == nil {
				return true
			}
			out = append(out, checkGoRetryLoop(idx, f, fn, fl, summaries)...)
			return true
		})
	}
	return out
}

func checkGoRetryLoop(idx *CorpusIndex, f *IndexedFile, fn *FuncNode, fl *ast.ForStmt, summaries map[string]*effectSummary) []Finding {
	startLine := f.GoFset.Position(fl.Pos()).Line
	endLine := f.GoFset.Position(fl.End()).Line
	if startLine < 1 || endLine > len(f.RawLines) {
		return nil
	}
	headerLine := f.Lines[startLine-1]
	rawBody := strings.Join(f.RawLines[startLine-1:endLine], "\n")
	strippedBody := strings.Join(f.Lines[startLine-1:endLine], "\n")
	if !retryLoopHeaderRe.MatchString(headerLine) {
		return nil
	}
	var out []Finding
	hasIO := loopTriggersIO(idx, fn, startLine, endLine, strippedBody, summaries)
	if hasIO && !backoffWaitRe.MatchString(strippedBody) {
		out = append(out, Finding{
			File: f.Path, Line: startLine, Kind: "retry_storm_no_backoff", Symbol: fn.Name,
			Detail: "retry loop invokes external I/O without backoff sleep or timer wait",
		})
	}
	if rawInsertSQLRe.MatchString(rawBody) && !idempotentSQLRe.MatchString(rawBody) && !idempotencyKeyRe.MatchString(rawBody) {
		out = append(out, Finding{
			File: f.Path, Line: startLine, Kind: "non_idempotent_retry", Symbol: fn.Name,
			Detail: "retry loop executes raw INSERT INTO without ON CONFLICT / UPSERT or idempotency key",
		})
	}
	return out
}

func loopTriggersIO(idx *CorpusIndex, fn *FuncNode, startLine, endLine int, strippedBody string, summaries map[string]*effectSummary) bool {
	if sqlSinkRe.MatchString(strippedBody) || netSinkRe.MatchString(strippedBody) {
		return true
	}
	for _, cs := range fn.Calls {
		if cs.Line < startLine || cs.Line > endLine || cs.InFanOut {
			continue
		}
		callee := resolveCallee(idx, fn, cs)
		if callee == nil {
			continue
		}
		if sub := summaries[callee.ID]; sub != nil && sub.Mask&(EffectSQL|EffectNetIO) != 0 {
			return true
		}
	}
	return false
}

func scanPolyglotRetryLoops(f *IndexedFile) []Finding {
	var out []Finding
	isIndent := f.Lang == "python" || f.Lang == "ruby"
	for _, fn := range f.Funcs {
		for i := fn.StartLine - 1; i < fn.EndLine && i < len(f.Lines); i++ {
			line := f.Lines[i]
			if !polyLoopLineRe.MatchString(line) || !retryLoopHeaderRe.MatchString(line) {
				continue
			}
			loopEnd := findPolyFuncEnd(f.Lines, i, isIndent)
			if loopEnd > fn.EndLine-1 {
				loopEnd = fn.EndLine - 1
			}
			stripped := strings.Join(f.Lines[i:loopEnd+1], "\n")
			raw := strings.Join(f.RawLines[i:loopEnd+1], "\n")
			out = append(out, evaluatePolyRetrySpan(f.Path, fn.Name, i+1, stripped, raw)...)
		}
	}
	return out
}

func evaluatePolyRetrySpan(file, fnName string, line int, stripped, raw string) []Finding {
	var out []Finding
	if (netSinkRe.MatchString(stripped) || sqlSinkRe.MatchString(stripped)) && !backoffWaitRe.MatchString(stripped) {
		out = append(out, Finding{
			File: file, Line: line, Kind: "retry_storm_no_backoff", Symbol: fnName,
			Detail: fmt.Sprintf("retry loop in %s invokes network/SQL I/O without backoff or sleep", fnName),
		})
	}
	if rawInsertSQLRe.MatchString(raw) && !idempotentSQLRe.MatchString(raw) && !idempotencyKeyRe.MatchString(raw) {
		out = append(out, Finding{
			File: file, Line: line, Kind: "non_idempotent_retry", Symbol: fnName,
			Detail: fmt.Sprintf("retry loop in %s executes non-idempotent INSERT INTO without conflict guard", fnName),
		})
	}
	return out
}
