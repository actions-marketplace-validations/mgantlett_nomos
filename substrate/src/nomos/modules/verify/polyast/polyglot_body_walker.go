package polyast

import (
	"fmt"
	"strings"
)

type bodyBounds struct {
	bodyLine   int
	bodyCol    int
	endIdx     int
	isExprBody bool
	found      bool
}

type linePos struct {
	line int
	col  int
}

type delimCounts [4]int

var delimByteDelta = map[byte][2]int{
	'(': {0, 1}, ')': {0, -1},
	'{': {1, 1}, '}': {1, -1},
	'[': {2, 1}, ']': {2, -1},
	'<': {3, 1}, '>': {3, -1},
}

func (d *delimCounts) step(ch byte) {
	if op, ok := delimByteDelta[ch]; ok {
		d[op[0]] = max(0, d[op[0]]+op[1])
	}
}

func (d delimCounts) isFlat() bool { return d == delimCounts{} }

func locateTSFuncBody(cleanLines []string, startIdx int) (bodyBounds, error) {
	pos, isExpr, ok := findTSBodyStart(cleanLines, startIdx)
	if !ok {
		return bodyBounds{bodyLine: startIdx, endIdx: startIdx}, nil
	}
	if isExpr {
		return bodyBounds{
			bodyLine:   pos.line,
			bodyCol:    pos.col,
			endIdx:     walkExpressionArrowEnd(cleanLines, pos),
			isExprBody: true,
			found:      true,
		}, nil
	}
	endPos, closed := walkBalancedPair(cleanLines, pos, '{', '}')
	if !closed {
		return bodyBounds{}, fmt.Errorf("unclosed block in typescript/javascript (syntax error)")
	}
	return bodyBounds{
		bodyLine: pos.line,
		bodyCol:  pos.col,
		endIdx:   endPos.line,
		found:    true,
	}, nil
}

func locateBraceFuncBody(cleanLines []string, startIdx int) bodyBounds {
	pos, ok := findBraceBodyStart(cleanLines, startIdx)
	if !ok {
		return bodyBounds{bodyLine: startIdx, endIdx: startIdx}
	}
	endPos, closed := walkBalancedPair(cleanLines, pos, '{', '}')
	if !closed {
		endPos.line = len(cleanLines) - 1
	}
	return bodyBounds{
		bodyLine: pos.line,
		bodyCol:  pos.col,
		endIdx:   endPos.line,
		found:    true,
	}
}

func findTSBodyStart(cleanLines []string, startIdx int) (linePos, bool, bool) {
	pos := advancePastTSAssignPrefix(cleanLines, startIdx)
	nextPos, hitArrow, ok := advancePastTSParams(cleanLines, pos)
	if !ok {
		return linePos{}, false, false
	}
	if hitArrow {
		return classifyArrowBodyStart(cleanLines, nextPos)
	}
	return advancePastTSReturnTypeToBody(cleanLines, nextPos)
}

var tsVarDeclPrefixes = []string{"const ", "let ", "var ", "export const ", "export let ", "export var "}

func advancePastTSAssignPrefix(cleanLines []string, startIdx int) linePos {
	isVarDecl := matchesAnyAffix(strings.TrimSpace(cleanLines[startIdx]), tsVarDeclPrefixes, true)
	var dc delimCounts
	for l := startIdx; l < min(len(cleanLines), startIdx+16); l++ {
		line := cleanLines[l]
		for c := 0; c < len(line); c++ {
			if dc.isFlat() {
				if !isVarDecl && line[c] == '(' {
					return linePos{line: startIdx}
				}
				if isSimpleAssignAt(line, c) {
					return nextCharPos(cleanLines, linePos{line: l, col: c + 1})
				}
			}
			dc.step(line[c])
		}
	}
	return linePos{line: startIdx}
}

func advancePastTSParams(cleanLines []string, start linePos) (linePos, bool, bool) {
	l, c := start.line, start.col
	for l < min(len(cleanLines), start.line+16) {
		line := cleanLines[l]
		for c < len(line) {
			if line[c] == '(' {
				after, ok := skipBalancedPair(cleanLines, linePos{line: l, col: c}, '(', ')')
				return after, false, ok
			}
			if isArrowAt(line, c) {
				return nextCharPos(cleanLines, linePos{line: l, col: c + 2}), true, true
			}
			if line[c] == '{' || line[c] == ';' {
				return linePos{}, false, false
			}
			c++
		}
		l, c = l+1, 0
	}
	return linePos{}, false, false
}

type returnTypeState struct {
	inReturnType bool
	expectType   bool
	dc           delimCounts
}

func advancePastTSReturnTypeToBody(cleanLines []string, start linePos) (linePos, bool, bool) {
	var st returnTypeState
	l, c := start.line, start.col
	limit := min(len(cleanLines), start.line+16)
	for l < limit {
		line := cleanLines[l]
		for c < len(line) {
			if isHorizontalSpace(line[c]) {
				c++
				continue
			}
			pos, isExpr, done, ok, jump := stepReturnTypeChar(cleanLines, l, c, &st)
			if done {
				return pos, isExpr, ok
			}
			if jump.line > l || jump.col > c {
				l, c = jump.line, jump.col
				if l >= limit {
					return linePos{}, false, false
				}
				line = cleanLines[l]
				continue
			}
			c++
		}
		l, c = l+1, 0
	}
	return linePos{}, false, false
}

func stepReturnTypeChar(
	cleanLines []string,
	l, c int,
	st *returnTypeState,
) (linePos, bool, bool, bool, linePos) {
	line := cleanLines[l]
	ch := line[c]
	if !st.dc.isFlat() {
		st.dc.step(ch)
		return linePos{}, false, false, false, linePos{line: l, col: c}
	}
	if isArrowAt(line, c) {
		p, isExpr, ok := classifyArrowBodyStart(cleanLines, nextCharPos(cleanLines, linePos{line: l, col: c + 2}))
		return p, isExpr, true, ok, linePos{}
	}
	if ch == '{' {
		if !st.expectType {
			return linePos{line: l, col: c}, false, true, true, linePos{}
		}
		after, ok := skipBalancedPair(cleanLines, linePos{line: l, col: c}, '{', '}')
		st.expectType = false
		return linePos{}, false, !ok, false, after
	}
	if ch == ';' {
		return linePos{}, false, true, false, linePos{}
	}
	if ch == ':' && !st.inReturnType {
		st.inReturnType, st.expectType = true, true
		return linePos{}, false, false, false, linePos{line: l, col: c}
	}
	if st.inReturnType {
		st.expectType = ch == '|' || ch == '&'
	}
	st.dc.step(ch)
	return linePos{}, false, false, false, linePos{line: l, col: c}
}

func classifyArrowBodyStart(cleanLines []string, start linePos) (linePos, bool, bool) {
	pos, ok := skipWhitespacePos(cleanLines, start, 4)
	if !ok {
		return linePos{}, false, false
	}
	return pos, cleanLines[pos.line][pos.col] != '{', true
}

func findBraceBodyStart(cleanLines []string, startIdx int) (linePos, bool) {
	l, c, foundParen := startIdx, 0, false
	limit := min(len(cleanLines), startIdx+16)
	for l < limit {
		line := cleanLines[l]
		for c < len(line) {
			if !foundParen && line[c] == '(' {
				after, ok := skipBalancedPair(cleanLines, linePos{line: l, col: c}, '(', ')')
				if !ok || after.line >= limit {
					return linePos{}, false
				}
				l, c, foundParen, line = after.line, after.col, true, cleanLines[after.line]
				continue
			}
			if foundParen && (line[c] == '{' || line[c] == ';') {
				return linePos{line: l, col: c}, line[c] == '{'
			}
			c++
		}
		l, c = l+1, 0
	}
	return linePos{}, false
}

func skipBalancedPair(cleanLines []string, openPos linePos, openCh, closeCh byte) (linePos, bool) {
	endPos, ok := walkBalancedPair(cleanLines, openPos, openCh, closeCh)
	if !ok {
		return linePos{}, false
	}
	return nextCharPos(cleanLines, linePos{line: endPos.line, col: endPos.col + 1}), true
}

func walkBalancedPair(cleanLines []string, openPos linePos, openCh, closeCh byte) (linePos, bool) {
	depth := 0
	l, c := openPos.line, openPos.col
	for l < len(cleanLines) {
		line := cleanLines[l]
		for c < len(line) {
			if line[c] == openCh {
				depth++
			} else if line[c] == closeCh {
				depth--
				if depth == 0 {
					return linePos{line: l, col: c}, true
				}
			}
			c++
		}
		l, c = l+1, 0
	}
	return linePos{line: len(cleanLines) - 1}, false
}

func walkExpressionArrowEnd(cleanLines []string, start linePos) int {
	var dc delimCounts
	for l := start.line; l < len(cleanLines); l++ {
		c := 0
		if l == start.line {
			c = start.col
		}
		for ; c < len(cleanLines[l]); c++ {
			if ch := cleanLines[l][c]; ch != '<' && ch != '>' {
				dc.step(ch)
			}
		}
		if dc[0] == 0 && dc[1] == 0 && dc[2] == 0 {
			return l
		}
	}
	return start.line
}

func skipWhitespacePos(cleanLines []string, start linePos, maxLines int) (linePos, bool) {
	l, c := start.line, start.col
	for l < min(len(cleanLines), start.line+maxLines) {
		for c < len(cleanLines[l]) {
			if !isHorizontalSpace(cleanLines[l][c]) {
				return linePos{line: l, col: c}, true
			}
			c++
		}
		l, c = l+1, 0
	}
	return linePos{}, false
}

func nextCharPos(cleanLines []string, p linePos) linePos {
	for p.line < len(cleanLines) && p.col >= len(cleanLines[p.line]) {
		p.line, p.col = p.line+1, 0
	}
	return p
}
