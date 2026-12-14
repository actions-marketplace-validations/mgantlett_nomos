// @intent software_physics_engine_spec.md
package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type explicitSubagentLink struct {
	ParentID string
	Role     string
}

func bindExplicitTranscriptSubagents(rootOverride string, sessByID map[string]*AgentSession) {
	roots := collectBrainRootsForSubagentScan(rootOverride)
	if len(roots) == 0 {
		return
	}
	for parentID := range sessByID {
		links := scanSessionTranscriptSubagentLinks(roots, parentID)
		for childID, link := range links {
			child, ok := sessByID[childID]
			if !ok || childID == parentID {
				continue
			}
			if child.ParentSessionID == "" {
				child.ParentSessionID = parentID
			}
			if link.Role != "" && child.SubagentRole == "" {
				child.SubagentRole = link.Role
			}
		}
	}
}

func collectBrainRootsForSubagentScan(rootOverride string) []string {
	var roots []string
	for _, r := range NewProviderAGYIDE(rootOverride).ResolveRoots() {
		roots = appendExistingDir(roots, r)
	}
	for _, r := range NewProviderAGYCLI(rootOverride).roots() {
		roots = appendExistingDir(roots, r)
	}
	return roots
}

func scanSessionTranscriptSubagentLinks(roots []string, parentID string) map[string]explicitSubagentLink {
	dir, _, err := resolveBrainSessionAcrossRoots(roots, parentID)
	if err != nil {
		return nil
	}
	path := filepath.Join(dir, filepath.FromSlash(brainTranscriptRelPath))
	return extractExplicitSubagentLinksFromFile(path, parentID)
}

func extractExplicitSubagentLinksFromFile(path, parentID string) map[string]explicitSubagentLink {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	reader := bufio.NewReaderSize(f, 64*1024)
	invokeToken := []byte(`"invoke_subagent"`)
	convToken := []byte(`conversationId`)
	var pendingRoles []string
	var out map[string]explicitSubagentLink

	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			pendingRoles, out = consumeSubagentLinkLine(line, parentID, invokeToken, convToken, pendingRoles, out)
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return out
		}
	}
	return out
}

func consumeSubagentLinkLine(
	line []byte,
	parentID string,
	invokeToken, convToken []byte,
	pendingRoles []string,
	out map[string]explicitSubagentLink,
) ([]string, map[string]explicitSubagentLink) {
	if bytes.Contains(line, invokeToken) {
		roles := extractInvokeSubagentRoles(line)
		if len(roles) > 0 {
			pendingRoles = append(pendingRoles, roles...)
		}
		return pendingRoles, out
	}
	if !bytes.Contains(line, convToken) {
		return pendingRoles, out
	}
	var item transcriptLine
	if err := json.Unmarshal(line, &item); err != nil || item.Type != "GENERIC" {
		return pendingRoles, out
	}
	cid := extractSubagentIDFromOutput(item.Content)
	if cid == "" {
		return pendingRoles, out
	}
	role := ""
	if len(pendingRoles) > 0 {
		role = pendingRoles[0]
		pendingRoles = pendingRoles[1:]
	}
	if out == nil {
		out = make(map[string]explicitSubagentLink)
	}
	out[cid] = explicitSubagentLink{ParentID: parentID, Role: role}
	return pendingRoles, out
}

func extractInvokeSubagentRoles(line []byte) []string {
	var item transcriptLine
	if err := json.Unmarshal(line, &item); err != nil {
		return nil
	}
	var roles []string
	for _, tc := range item.ToolCalls {
		if tc.Name != "invoke_subagent" {
			continue
		}
		role := ""
		if tc.Args != nil && tc.Args["Role"] != nil {
			role = strings.Trim(fmt.Sprintf("%v", tc.Args["Role"]), "\" ")
		}
		roles = append(roles, role)
	}
	return roles
}
