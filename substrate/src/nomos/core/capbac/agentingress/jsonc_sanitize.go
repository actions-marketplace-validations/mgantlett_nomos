// Package agentingress provides JSONC sanitization and case-insensitive workspace file discovery
// so comment-smuggled VS Code/Devcontainer configs and mixed-case control-plane files cannot evade ASC-CFG-01.
// @intent nomos_hermetic_worktree_spec.md #AgentIngressFinding
package agentingress

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func stripJSONC(raw []byte) []byte {
	src := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	return stripJSONCTrailingCommas(stripJSONCComments(src))
}

func stepJSONStringState(c byte, inString, escaped *bool) bool {
	if !*inString {
		if c == '"' {
			*inString = true
		}
		return false
	}
	if *escaped {
		*escaped = false
	} else if c == '\\' {
		*escaped = true
	} else if c == '"' {
		*inString = false
	}
	return true
}

func stripJSONCComments(src []byte) []byte {
	out := make([]byte, 0, len(src))
	inString, escaped := false, false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if stepJSONStringState(c, &inString, &escaped) {
			out = append(out, c)
			continue
		}
		if skip := matchJSONCCommentEnd(src, i); skip >= 0 {
			i = skip
			continue
		}
		out = append(out, c)
	}
	return out
}

func matchJSONCCommentEnd(src []byte, pos int) int {
	if src[pos] != '/' || pos+1 >= len(src) {
		return -1
	}
	if src[pos+1] == '/' {
		return advanceToNewline(src, pos+2)
	}
	if src[pos+1] == '*' {
		return advancePastBlockComment(src, pos+2)
	}
	return -1
}

func advanceToNewline(src []byte, start int) int {
	for i := start; i < len(src); i++ {
		if src[i] == '\n' {
			return i - 1
		}
	}
	return len(src) - 1
}

func advancePastBlockComment(src []byte, start int) int {
	for i := start; i+1 < len(src); i++ {
		if src[i] == '*' && src[i+1] == '/' {
			return i + 1
		}
	}
	return len(src) - 1
}

func stripJSONCTrailingCommas(src []byte) []byte {
	out := make([]byte, 0, len(src))
	inString, escaped := false, false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if stepJSONStringState(c, &inString, &escaped) {
			out = append(out, c)
			continue
		}
		if c == ',' && nextNonSpaceClosesJSON(src, i+1) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func nextNonSpaceClosesJSON(src []byte, start int) bool {
	for i := start; i < len(src); i++ {
		switch src[i] {
		case ' ', '\t', '\r', '\n':
			continue
		case '}', ']':
			return true
		default:
			return false
		}
	}
	return false
}

// readWorkspaceFileFold reads relSlash from root, falling back to case-insensitive segment resolution
// so mixed-case targets (e.g. .VSCode/Tasks.json, .MCP.json) cannot evade ASC-CFG-01 on case-insensitive OSes.
func readWorkspaceFileFold(root, relSlash string) (string, []byte, bool) {
	if data, ok := readWorkspaceFile(root, relSlash); ok {
		return NormalizeRelSlash(relSlash), data, true
	}
	actualRel, ok := resolveRelPathCaseFold(root, NormalizeRelSlash(relSlash))
	if !ok {
		return "", nil, false
	}
	data, ok := readWorkspaceFile(root, actualRel)
	if !ok {
		return "", nil, false
	}
	return actualRel, data, true
}

func resolveRelPathCaseFold(root, relSlash string) (string, bool) {
	if relSlash == "" {
		return "", false
	}
	segs := strings.Split(relSlash, "/")
	curDir := root
	var matched []string
	for _, want := range segs {
		entries, err := os.ReadDir(curDir)
		if err != nil {
			return "", false
		}
		found := ""
		for _, ent := range entries {
			if strings.EqualFold(ent.Name(), want) {
				found = ent.Name()
				break
			}
		}
		if found == "" {
			return "", false
		}
		matched = append(matched, found)
		curDir = filepath.Join(curDir, found)
	}
	return path.Join(matched...), true
}
