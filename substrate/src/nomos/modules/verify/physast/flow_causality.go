// Package physast implements 12-language dynamical software-physics AST scanners
// for flow causality, lock-order safety, error conservation, and fault bulkheads.
// @intent polyglot_ast_gate_spec.md
package physast

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

// FlowCausalityFinding describes an unbounded I/O stream, lock-order hazard, or unguarded async spawn (#FlowCausalityFinding).
type FlowCausalityFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
	Kind     string `json:"kind"`
	Detail   string `json:"detail"`
}

type flowFuncInfo struct {
	file           string
	lang           string
	name           string
	startLine      int
	directBlocking string
	callees        []string
	lockedCalls    []lockedCallSite
	lockOrderEdges []lockOrderEdge
	directFindings []FlowCausalityFinding
}

type lockedCallSite struct {
	line   int
	lock   string
	callee string
}

type lockOrderEdge struct {
	file   string
	dir    string
	fnName string
	line   int
	from   string
	to     string
}

const (
	kindUnboundedIO       = "unbounded_io_or_timeout"
	kindBlockingUnderLock = "blocking_under_lock"
	kindLockOrderCycle    = "lock_order_cycle"
	kindUnguardedAsync    = "unguarded_async_spawn"
	maxFlowCallHops       = 4
)

var (
	goUnboundedBodyReadRe  = regexp.MustCompile(`\b(?:io|ioutil)\.ReadAll\s*\(\s*(?:resp|res|r|req)\.Body\b`)
	goBodyBoundHintRe      = regexp.MustCompile(`\b(?:LimitReader|MaxBytesReader)\b`)
	pyUnboundedHTTPRe      = regexp.MustCompile(`\b(?:requests\.(?:get|post|put|delete|patch|request)|urllib\.request\.urlopen)\s*\(([^)\n]*)\)`)
	explicitZeroTimeoutRe  = regexp.MustCompile(`(?:\b[Tt]imeout\s*:\s*0\b|\bsetSoTimeout\s*\(\s*0\s*\)|\bTimeout\.InfiniteTimeSpan\b|\bCURLOPT_TIMEOUT\s*,\s*0\b|\bread_timeout\s*=\s*nil\b|\.timeout\s*\(\s*Duration::ZERO\s*\))`)
	externalBlockingCallRe = regexp.MustCompile(`\b(?:http\.(?:Get|Post|Head|NewRequest(?:WithContext)?)|axios\.(?:get|post|put|delete)|requests\.(?:get|post|put|delete)|urllib\.request\.urlopen|reqwest::(?:blocking::)?get|curl_exec|Net::HTTP\.get|exec\.Command(?:Context)?|SafeGitCommand|subprocess\.(?:run|Popen|check_output)|child_process\.execSync|Command::new|Runtime\.getRuntime\(\)\.exec|Process\.Start|shell_exec|time\.Sleep|time\.sleep|Thread\.[Ss]leep|std::thread::sleep|usleep)\s*\(|\bfetch\s*\(`)
	goLockAcquireRe        = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_.]*)\.(?:R?Lock)\s*\(\s*\)`)
	goLockUnlockRe         = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_.]*)\.(?:R?Unlock)\s*\(\s*\)`)
	polyLockAcquireRe      = regexp.MustCompile(`(?:synchronized|lock)\s*\(\s*([A-Za-z_][A-Za-z0-9_.]*)\s*\)|\b([A-Za-z_][A-Za-z0-9_.]*)\.(?:lock|acquire|synchronize)\s*(?:\(|do\b)|\bstd::(?:lock_guard|unique_lock)\s*<[^>]+>\s*\w+\s*\(\s*([A-Za-z_][A-Za-z0-9_.]*)\s*\)|\bpthread_mutex_lock\s*\(\s*&?([A-Za-z_][A-Za-z0-9_.]*)\s*\)|\bwith\s+([A-Za-z_][A-Za-z0-9_.]*(?:lock|mutex)[A-Za-z0-9_.]*)\s*:`)
	rustRWLockWriteRe      = regexp.MustCompile(`(?i)\b([A-Za-z_][A-Za-z0-9_.]*(?:lock|rw|mu)[A-Za-z0-9_.]*)\.write\s*\(\s*\)`)
	polyLockReleaseRe      = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_.]*)\.(?:unlock|release)\s*\(|\bpthread_mutex_unlock\s*\(\s*&?([A-Za-z_][A-Za-z0-9_.]*)\s*\)`)
	flowCallTokenRe        = regexp.MustCompile(`(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	csAsyncVoidRe          = regexp.MustCompile(`\basync\s+void\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	jsAsyncTimerRe         = regexp.MustCompile(`\bset(?:Timeout|Interval)\s*\(\s*async\b`)
	pyThreadTargetRe       = regexp.MustCompile(`\bthreading\.Thread\s*\([^)]*target\s*=\s*([A-Za-z_][A-Za-z0-9_]*)`)
)

var flowSkipCallees = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "return": true, "func": true,
	"lock": true, "rlock": true, "unlock": true, "runlock": true, "defer": true, "make": true,
	"len": true, "cap": true, "append": true, "delete": true, "new": true, "string": true,
}

// ScanCorpusFlowCausality scans 12-language sources for unbounded I/O streams, lock-order hazards, and unguarded async spawns (@intent polyglot_ast_gate_spec.md #FlowCausalityFinding).
func ScanCorpusFlowCausality(sources map[string][]byte) []FlowCausalityFinding {
	if len(sources) == 0 {
		return nil
	}
	perFile := mapCodeSourcesParallel(sources, extractFileFlowInfos)
	var allFuncs []*flowFuncInfo
	byName := make(map[string][]*flowFuncInfo)
	for _, infos := range perFile {
		for _, info := range infos {
			allFuncs = append(allFuncs, info)
			key := strings.ToLower(info.name)
			byName[key] = append(byName[key], info)
		}
	}
	findings := assembleFlowFindings(allFuncs, byName)
	sortFlowFindings(findings)
	return findings
}

// FormatFlowCausalityFinding renders a FlowCausalityFinding into a diagnostic string.
func FormatFlowCausalityFinding(f FlowCausalityFinding) string {
	return fmt.Sprintf("%s:%d: %s in %s (%s)", f.File, f.Line, f.Kind, f.Function, f.Detail)
}

func extractFileFlowInfos(rel, lang string, content []byte) []*flowFuncInfo {
	funcs, err := polyast.ExtractFunctions(lang, rel, content)
	if err != nil || len(funcs) == 0 {
		return nil
	}
	lines := strings.Split(polyast.StripSourceForPhysics(lang, string(content)), "\n")
	rawLines := strings.Split(string(content), "\n")
	infos := make([]*flowFuncInfo, 0, len(funcs))
	byLocal := make(map[string]string, len(funcs))
	for _, fn := range funcs {
		if fn.Line < 1 || fn.LOC < 1 || fn.Line > len(lines) {
			continue
		}
		endIdx := min(len(lines), fn.Line-1+fn.LOC)
		body := lines[fn.Line-1 : endIdx]
		byLocal[fn.Name] = strings.Join(body, "\n")
		infos = append(infos, analyzeFlowFuncBody(rel, lang, fn.Name, fn.Line, body, rawLines[fn.Line-1:min(len(rawLines), endIdx)]))
	}
	if lang == "python" {
		checkPythonThreadTargets(infos, byLocal)
	}
	return infos
}

func analyzeFlowFuncBody(rel, lang, name string, startLine int, cleanLines, rawLines []string) *flowFuncInfo {
	info := &flowFuncInfo{file: rel, lang: lang, name: name, startLine: startLine}
	bodyText := strings.Join(cleanLines, "\n")
	hasBodyCap := goBodyBoundHintRe.MatchString(bodyText)
	if lang == "csharp" && csAsyncVoidRe.MatchString(bodyText) && !strings.Contains(bodyText, "try") {
		info.directFindings = append(info.directFindings, FlowCausalityFinding{
			File: rel, Line: startLine, Function: name, Kind: kindUnguardedAsync,
			Detail: "async void method lacks try/catch containment",
		})
	}
	checkUnguardedSpawnBlock(info, lang, bodyText)
	scanFlowBodyLines(info, lang, name, startLine, cleanLines, rawLines, hasBodyCap)
	return info
}

func scanFlowBodyLines(info *flowFuncInfo, lang, name string, startLine int, cleanLines, rawLines []string, hasBodyCap bool) {
	var heldLocks []string
	calleeSet := make(map[string]bool)
	for idx, line := range cleanLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		lineNo := startLine + idx
		hasParen := strings.IndexByte(trimmed, '(') >= 0
		checkLineUnboundedIO(info, lang, lineNo, trimmed, safeLineAt(rawLines, idx), hasBodyCap, hasParen)
		if info.directBlocking == "" && hasParen && externalBlockingCallRe.MatchString(trimmed) {
			info.directBlocking = trimmed
		}
		heldLocks = stepFuncLocks(info, lang, lineNo, trimmed, heldLocks)
		calls := extractFlowCallees(trimmed, name)
		appendUniqueFlowCallees(info, calleeSet, calls)
		if len(heldLocks) > 0 {
			recordLockedOperations(info, lineNo, trimmed, heldLocks[len(heldLocks)-1], calls)
		}
	}
}

func safeLineAt(lines []string, idx int) string {
	if idx < len(lines) {
		return strings.TrimSpace(lines[idx])
	}
	return ""
}

func appendUniqueFlowCallees(info *flowFuncInfo, seen map[string]bool, calls []string) {
	for _, c := range calls {
		if !seen[c] {
			seen[c] = true
			info.callees = append(info.callees, c)
		}
	}
}

func checkLineUnboundedIO(info *flowFuncInfo, lang string, lineNo int, trimmed, rawTrim string, hasBodyCap, hasParen bool) {
	if lang == "go" && !hasBodyCap && hasParen && strings.Contains(trimmed, "ReadAll") && goUnboundedBodyReadRe.MatchString(trimmed) {
		info.directFindings = append(info.directFindings, FlowCausalityFinding{
			File: info.file, Line: lineNo, Function: info.name, Kind: kindUnboundedIO,
			Detail: "unbounded HTTP body read without io.LimitReader or http.MaxBytesReader",
		})
	}
	if lang == "python" && hasParen {
		if m := pyUnboundedHTTPRe.FindStringSubmatch(rawTrim); len(m) == 2 && !strings.Contains(m[1], "timeout=") {
			info.directFindings = append(info.directFindings, FlowCausalityFinding{
				File: info.file, Line: lineNo, Function: info.name, Kind: kindUnboundedIO,
				Detail: "Python outbound HTTP call omits explicit timeout=",
			})
		}
	}
	if containsAnySubstr(trimmed, []string{"0", "nil", "ZERO", "Infinite"}) && explicitZeroTimeoutRe.MatchString(trimmed) {
		info.directFindings = append(info.directFindings, FlowCausalityFinding{
			File: info.file, Line: lineNo, Function: info.name, Kind: kindUnboundedIO,
			Detail: "explicit zero or infinite network timeout disables backpressure",
		})
	}
}

func checkPythonThreadTargets(infos []*flowFuncInfo, byLocal map[string]string) {
	for _, info := range infos {
		for _, m := range pyThreadTargetRe.FindAllStringSubmatch(byLocal[info.name], -1) {
			tBody := byLocal[m[1]]
			if strings.Contains(tBody, "raise ") && !strings.Contains(tBody, "try:") {
				info.directFindings = append(info.directFindings, FlowCausalityFinding{
					File: info.file, Line: info.startLine, Function: info.name, Kind: kindUnguardedAsync,
					Detail: "threading.Thread target " + m[1] + " raises uncaught exception without try/except",
				})
			}
		}
	}
}

func recordLockedOperations(info *flowFuncInfo, lineNo int, trimmed, lockName string, calls []string) {
	if externalBlockingCallRe.MatchString(trimmed) {
		info.directFindings = append(info.directFindings, FlowCausalityFinding{
			File: info.file, Line: lineNo, Function: info.name, Kind: kindBlockingUnderLock,
			Detail: "blocking external I/O or sleep while holding mutex " + lockName,
		})
	}
	for _, c := range calls {
		info.lockedCalls = append(info.lockedCalls, lockedCallSite{line: lineNo, lock: lockName, callee: c})
	}
}

func assembleFlowFindings(allFuncs []*flowFuncInfo, byName map[string][]*flowFuncInfo) []FlowCausalityFinding {
	var out []FlowCausalityFinding
	seen := make(map[string]bool)
	edgesByDir := make(map[string][]lockOrderEdge)
	for _, fn := range allFuncs {
		for _, f := range fn.directFindings {
			out = appendUniqueFlowFinding(out, seen, f)
		}
		for _, lc := range fn.lockedCalls {
			if hit, ok := resolveTransitiveBlockingUnderLock(fn, lc, byName); ok {
				out = appendUniqueFlowFinding(out, seen, hit)
			}
		}
		for _, e := range fn.lockOrderEdges {
			edgesByDir[e.dir] = append(edgesByDir[e.dir], e)
		}
	}
	for _, f := range detectLockOrderCycles(edgesByDir) {
		out = appendUniqueFlowFinding(out, seen, f)
	}
	return out
}

func extractFlowCallees(line, selfName string) []string {
	if strings.IndexByte(line, '(') < 0 {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, m := range flowCallTokenRe.FindAllStringSubmatch(line, -1) {
		qual, id := m[1], m[2]
		if len(id) < 2 || flowSkipCallees[strings.ToLower(id)] || strings.EqualFold(id, selfName) {
			continue
		}
		tok := id
		if qual != "" && qual != "this" && qual != "self" {
			tok = qual + "." + id
		}
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}

func appendUniqueFlowFinding(out []FlowCausalityFinding, seen map[string]bool, f FlowCausalityFinding) []FlowCausalityFinding {
	k := fmt.Sprintf("%s:%d:%s:%s", f.File, f.Line, f.Kind, f.Detail)
	if !seen[k] {
		seen[k] = true
		return append(out, f)
	}
	return out
}

func sortFlowFindings(findings []FlowCausalityFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Kind < findings[j].Kind
	})
}
