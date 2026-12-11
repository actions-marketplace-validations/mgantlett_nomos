package interproc

import (
	"regexp"
	"strings"
)

var (
	polyFuncDeclRe  = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?(?:pub(?:\([^)]*\))?\s+|public\s+|private\s+|protected\s+|static\s+|final\s+|override\s+|suspend\s+|virtual\s+)*(?:function\s+|def\s+|fn\s+|fun\s+)([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	polyMethodRe    = regexp.MustCompile(`^\s*(?:public|private|protected|internal|static|async|override|final)\s+[A-Za-z0-9_<>\[\]\?\.\s]+?\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^;]*\)\s*\{`)
	cFuncDeclRe     = regexp.MustCompile(`^\s*(?:static\s+|inline\s+|extern\s+|const\s+|unsigned\s+|signed\s+|struct\s+)*[A-Za-z_][A-Za-z0-9_:<>\*&\s]*?\s+\**([A-Za-z_][A-Za-z0-9_]*)\s*\([^;]*\)\s*\{`)
	polyCallExprRe  = regexp.MustCompile(`(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	polyLoopLineRe  = regexp.MustCompile(`\b(?:for|while)\b|\.(?:forEach|map|filter|flatMap|reduce)\s*\(`)
	polyFanOutRe    = regexp.MustCompile(`\b(?:Promise\.all|Promise\.allSettled|tokio::spawn|thread::spawn|asyncio\.gather|CompletableFuture\.runAsync|Task\.Run)\b`)
	polyPollLoopRe  = regexp.MustCompile(`\b(?:retry|retries|attempt|backoff|deadline|ticker|poll|sleep|timeout)\b`)
	polyLockEnterRe = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_\.]*)\.(?:lock|Lock|RLock|acquire)\s*\(|\b(?:synchronized|lock)\s*\(\s*([A-Za-z_][A-Za-z0-9_\.]+)\s*\)|\bwith\s+([A-Za-z_][A-Za-z0-9_\.]*lock[A-Za-z0-9_\.]*)\s*:`)
	polyLockExitRe  = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_\.]*)\.(?:unlock|Unlock|RUnlock|release)\s*\(`)
	sqlSinkRe       = regexp.MustCompile(`\b(?:Query|QueryRow|QueryContext|QueryRowContext|Exec|ExecContext|Select|execute|executemany|fetchone|fetchall|prepare)\s*\(`)
	netSinkRe       = regexp.MustCompile(`\b(?:http\.(?:Get|Post|PostForm|Head)|(?:client|httpClient|hc)\.Do|fetch|axios\.(?:get|post|put|patch|delete)|requests\.(?:get|post|put|patch|delete)|httpx\.(?:get|post|put|delete)|reqwest::(?:get|Client)|SendAsync|HttpClient)\s*\(`)
	diskSinkRe      = regexp.MustCompile(`\b(?:os\.(?:ReadFile|WriteFile|Open|OpenFile|Create|Stat)|fs\.(?:readFileSync|writeFileSync|readFile|writeFile|openSync)|File::open|File::create|fopen|file_get_contents|file_put_contents)\s*\(`)
	netReadSinkRe   = regexp.MustCompile(`\b(?:http\.(?:Get|Head)|fetch|axios\.get|requests\.get|httpx\.get|reqwest::get)\s*\(`)
	netWriteHintRe  = regexp.MustCompile(`(?i)\b(?:POST|PUT|PATCH|DELETE)\b|sendBeacon`)
	polyEventPumpRe = regexp.MustCompile(`\b(?:while\s*\(\s*true\s*\)|while\s+True\s*:)|reader\.read\s*\(`)
)

func indexPolyglotFileFuncs(f *IndexedFile) {
	isIndent := f.Lang == "python" || f.Lang == "ruby"
	for i := 0; i < len(f.Lines); i++ {
		name := matchPolyFuncName(f.Lang, f.Lines[i])
		if name == "" {
			continue
		}
		endIdx := findPolyFuncEnd(f.Lines, i, isIndent)
		fn := &FuncNode{
			ID:        f.Path + ":" + name,
			Name:      name,
			File:      f.Path,
			Lang:      f.Lang,
			StartLine: i + 1,
			EndLine:   endIdx + 1,
		}
		scanPolyFuncBody(f, fn, i, endIdx)
		appendFileFuncNode(fn, f)
	}
}

func matchPolyFuncName(lang, line string) string {
	if strings.IndexByte(line, '(') < 0 {
		return ""
	}
	if m := polyFuncDeclRe.FindStringSubmatch(line); len(m) > 1 {
		return m[1]
	}
	if m := polyMethodRe.FindStringSubmatch(line); len(m) > 1 && !callSkipTokens[m[1]] {
		return m[1]
	}
	if (lang == "c" || lang == "cpp") && !strings.HasPrefix(strings.TrimSpace(line), "return ") {
		if m := cFuncDeclRe.FindStringSubmatch(line); len(m) > 1 && !callSkipTokens[m[1]] {
			return m[1]
		}
	}
	return ""
}

func findPolyFuncEnd(lines []string, start int, isIndent bool) int {
	if isIndent {
		return findIndentBlockEnd(lines, start)
	}
	return findBraceBlockEnd(lines, start)
}

func findIndentBlockEnd(lines []string, start int) int {
	baseIndent := leadingSpaces(lines[start])
	end := start
	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			continue
		}
		if leadingSpaces(lines[i]) <= baseIndent && trimmed != "end" {
			break
		}
		end = i
		if trimmed == "end" && leadingSpaces(lines[i]) <= baseIndent {
			break
		}
	}
	return end
}

func findBraceBlockEnd(lines []string, start int) int {
	depth, seenBrace := 0, false
	for i := start; i < len(lines); i++ {
		depth, seenBrace = updateBraceDepth(lines[i], depth, seenBrace)
		if seenBrace && depth <= 0 {
			return i
		}
	}
	return min(len(lines)-1, start+60)
}

func updateBraceDepth(line string, depth int, seen bool) (int, bool) {
	for _, ch := range line {
		if ch == '{' {
			depth++
			seen = true
		} else if ch == '}' {
			depth--
		}
	}
	return depth, seen
}

func leadingSpaces(line string) int {
	n := 0
	for _, ch := range line {
		if ch == ' ' {
			n++
		} else if ch == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func scanPolyFuncBody(f *IndexedFile, fn *FuncNode, start, end int) {
	var held []string
	var loopFloors []int
	braceDepth, isEventPump := 0, false
	isIndent := f.Lang == "python" || f.Lang == "ruby"
	for i := start; i <= end && i < len(f.Lines); i++ {
		line := polyBodyLineSegment(f.Lines[i], i == start, f.Lang)
		if line == "" {
			continue
		}
		fn.DirectEffects |= detectPolyLineEffects(line, rawLineAt(f.RawLines, i))
		held = updatePolyLocks(fn, i+1, line, held)
		isLoopLine := polyLoopLineRe.MatchString(line)
		if isLoopLine && polyEventPumpRe.MatchString(line) {
			isEventPump = true
		}
		delta := countLineBraceDelta(line)
		if isLoopLine && (delta > 0 || isIndent) {
			loopFloors = append(loopFloors, braceDepth)
		}
		recordPolyLineCalls(fn, i+1, line, len(loopFloors) > 0 || isLoopLine, isEventPump, held)
		braceDepth += delta
		loopFloors, isEventPump = popClosedPolyLoops(loopFloors, braceDepth, isIndent, isEventPump)
	}
}

func rawLineAt(lines []string, idx int) string {
	if idx >= 0 && idx < len(lines) {
		return lines[idx]
	}
	return ""
}

func countLineBraceDelta(line string) int {
	delta := 0
	for _, ch := range line {
		if ch == '{' {
			delta++
		} else if ch == '}' {
			delta--
		}
	}
	return delta
}

func popClosedPolyLoops(floors []int, braceDepth int, isIndent, isEventPump bool) ([]int, bool) {
	if isIndent {
		return floors, isEventPump
	}
	for len(floors) > 0 && braceDepth <= floors[len(floors)-1] {
		floors = floors[:len(floors)-1]
	}
	if len(floors) == 0 {
		isEventPump = false
	}
	return floors, isEventPump
}

func polyBodyLineSegment(line string, isHeader bool, lang string) string {
	if !isHeader {
		return line
	}
	sep := "{"
	if lang == "python" {
		sep = ":"
	}
	if idx := strings.Index(line, sep); idx >= 0 && idx+1 < len(line) {
		return strings.TrimSpace(line[idx+1:])
	}
	return ""
}

func detectPolyLineEffects(line, rawLine string) EffectMask {
	if strings.IndexByte(line, '(') < 0 {
		return EffectNone
	}
	var eff EffectMask
	if sqlSinkRe.MatchString(line) {
		eff |= EffectSQL
	}
	if netSinkRe.MatchString(line) {
		eff |= EffectNetIO
		if netReadSinkRe.MatchString(line) && !netWriteHintRe.MatchString(rawLine) {
			eff |= effectNetRead
		}
	}
	if diskSinkRe.MatchString(line) {
		eff |= EffectDiskIO
	}
	return eff
}

func updatePolyLocks(fn *FuncNode, lineNum int, line string, held []string) []string {
	if strings.Contains(line, "lock") || strings.Contains(line, "Lock") || strings.Contains(line, "acquire") || strings.Contains(line, "synchronized") {
		if m := polyLockEnterRe.FindStringSubmatch(line); len(m) > 3 {
			lk := firstNonEmpty(m[1], m[2], m[3])
			for _, h := range held {
				if h != lk {
					fn.LockEdges = append(fn.LockEdges, LockEdge{Line: lineNum, Held: h, Target: lk})
				}
			}
			fn.DirectLocks = appendUniqueLock(fn.DirectLocks, lk)
			held = appendUniqueLock(held, lk)
		}
	}
	if strings.IndexByte(line, '(') >= 0 && (strings.Contains(line, "unlock") || strings.Contains(line, "Unlock") || strings.Contains(line, "release")) {
		if m := polyLockExitRe.FindStringSubmatch(line); len(m) > 1 {
			held = removeLockName(held, m[1])
		}
	}
	return held
}

func recordPolyLineCalls(fn *FuncNode, lineNum int, line string, inLoop, isEventPump bool, held []string) {
	if strings.IndexByte(line, '(') < 0 {
		return
	}
	inFanOut := polyFanOutRe.MatchString(line)
	inPoll := isEventPump || polyPollLoopRe.MatchString(line)
	for _, cm := range polyCallExprRe.FindAllStringSubmatch(line, -1) {
		callee := cm[2]
		if callSkipTokens[callee] || callee == fn.Name {
			continue
		}
		fn.Calls = append(fn.Calls, CallSite{
			Line: lineNum, Callee: callee, Qualifier: cm[1], IsSelector: cm[1] != "",
			InLoop: inLoop, InFanOut: inFanOut, InPollLoop: inPoll,
			HeldLocks: append([]string(nil), held...),
		})
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
