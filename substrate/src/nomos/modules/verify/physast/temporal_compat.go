package physast

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

// TemporalCompatFinding describes a breaking wire, schema, CLI flag, or SQLite change since baseline ref (#TemporalCompatFinding).
type TemporalCompatFinding struct {
	File    string `json:"file"`
	Surface string `json:"surface"`
	Symbol  string `json:"symbol"`
	BaseRef string `json:"base_ref"`
	Detail  string `json:"detail"`
}

type temporalDiffEntry struct {
	status string
	oldRel string
	newRel string
}

var semverVersionRe = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

// ScanTemporalCompatibility checks backward compatibility against explicitBaseRef (or latest local release tag / main) across wire DTOs, JSON Schemas, CLI flags, and SQLite tables (@intent polyglot_ast_gate_spec.md #TemporalCompatFinding).
func ScanTemporalCompatibility(repoRoot, explicitBaseRef string, allowIntentAuth bool) ([]TemporalCompatFinding, string) {
	if strings.TrimSpace(repoRoot) == "" {
		return nil, ""
	}
	gitRoot, relSubdir := resolveTemporalGitScope(repoRoot)
	baseRef := resolveTemporalBaseRef(gitRoot, explicitBaseRef)
	if baseRef == "" {
		return nil, ""
	}
	entries := collectTemporalDiffEntries(gitRoot, baseRef)
	if relSubdir != "" {
		entries = filterTemporalEntriesBySubdir(entries, relSubdir)
	}
	if len(entries) == 0 {
		return nil, baseRef
	}
	if isBreakingAuthorized(gitRoot, baseRef, entries, allowIntentAuth) {
		return nil, baseRef
	}
	var out []TemporalCompatFinding
	out = append(out, auditTemporalJSONSchemas(gitRoot, baseRef, entries)...)
	out = append(out, auditTemporalGoAndSQLContracts(gitRoot, baseRef, entries)...)
	sortTemporalFindings(out)
	return out, baseRef
}

// FormatTemporalCompatFinding renders a TemporalCompatFinding for gate diagnostics.
func FormatTemporalCompatFinding(f TemporalCompatFinding) string {
	return fmt.Sprintf("%s: breaking %s removal %s vs %s (%s)", f.File, f.Surface, f.Symbol, f.BaseRef, f.Detail)
}

func resolveTemporalGitScope(targetPath string) (string, string) {
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return targetPath, ""
	}
	out, err := workspace.SafeGitCommand(absTarget, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return absTarget, ""
	}
	gitRoot := strings.TrimSpace(string(out))
	if gitRoot == "" {
		return absTarget, ""
	}
	evalRoot, err1 := filepath.EvalSymlinks(gitRoot)
	evalTarget, err2 := filepath.EvalSymlinks(absTarget)
	if err1 == nil && err2 == nil {
		gitRoot, absTarget = evalRoot, evalTarget
	}
	rel, err := filepath.Rel(gitRoot, absTarget)
	if err != nil {
		return gitRoot, ""
	}
	relSlash := filepath.ToSlash(rel)
	if relSlash == "." || relSlash == "" || strings.HasPrefix(relSlash, "..") {
		return gitRoot, ""
	}
	return gitRoot, strings.TrimSuffix(relSlash, "/")
}

func filterTemporalEntriesBySubdir(entries []temporalDiffEntry, relSubdir string) []temporalDiffEntry {
	prefix := relSubdir + "/"
	var out []temporalDiffEntry
	for _, e := range entries {
		if strings.HasPrefix(e.oldRel, prefix) || strings.HasPrefix(e.newRel, prefix) || e.oldRel == relSubdir || e.newRel == relSubdir {
			out = append(out, e)
		}
	}
	return out
}

func resolveTemporalBaseRef(repoRoot, explicitBaseRef string) string {
	if ref := strings.TrimSpace(explicitBaseRef); ref != "" {
		if err := workspace.SafeGitCommand(repoRoot, "rev-parse", "--verify", ref).Run(); err == nil {
			return ref
		}
		return ""
	}
	if out, err := workspace.SafeGitCommand(repoRoot, "describe", "--tags", "--abbrev=0").Output(); err == nil {
		if tag := strings.TrimSpace(string(out)); tag != "" {
			return tag
		}
	}
	for _, candidate := range []string{"main", "master"} {
		if out, err := workspace.SafeGitCommand(repoRoot, "merge-base", "HEAD", candidate).Output(); err == nil {
			if sha := strings.TrimSpace(string(out)); sha != "" {
				return sha
			}
		}
	}
	return ""
}

func collectTemporalDiffEntries(repoRoot, baseRef string) []temporalDiffEntry {
	out, err := workspace.SafeGitCommand(repoRoot, "diff", "--name-status", baseRef).Output()
	if err != nil {
		return nil
	}
	var entries []temporalDiffEntry
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		st := fields[0]
		if strings.HasPrefix(st, "R") && len(fields) >= 3 {
			entries = append(entries, temporalDiffEntry{status: "R", oldRel: filepath.ToSlash(fields[1]), newRel: filepath.ToSlash(fields[2])})
		} else if st == "A" || st == "M" || st == "D" {
			entries = append(entries, temporalDiffEntry{status: st, oldRel: filepath.ToSlash(fields[1]), newRel: filepath.ToSlash(fields[1])})
		}
	}
	return entries
}

func isBreakingAuthorized(repoRoot, baseRef string, entries []temporalDiffEntry, allowIntentAuth bool) bool {
	if allowIntentAuth {
		for _, e := range entries {
			if strings.HasPrefix(e.newRel, "intent/") && strings.HasSuffix(e.newRel, ".md") {
				return true
			}
		}
	}
	for _, vf := range []string{"VERSION", "package.json"} {
		oldRaw := gitShowFileBytes(repoRoot, baseRef, vf)
		newRaw, err := os.ReadFile(filepath.Join(repoRoot, vf))
		if err == nil && len(oldRaw) > 0 && hasBreakingVersionBump(string(oldRaw), string(newRaw)) {
			return true
		}
	}
	return false
}

func hasBreakingVersionBump(oldText, newText string) bool {
	om := semverVersionRe.FindStringSubmatch(oldText)
	nm := semverVersionRe.FindStringSubmatch(newText)
	if len(om) != 4 || len(nm) != 4 {
		return false
	}
	oMaj, err1 := strconv.Atoi(om[1])
	nMaj, err2 := strconv.Atoi(nm[1])
	oMin, err3 := strconv.Atoi(om[2])
	nMin, err4 := strconv.Atoi(nm[2])
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return false
	}
	return nMaj > oMaj || (oMaj == 0 && nMaj == 0 && nMin > oMin)
}

func auditTemporalJSONSchemas(repoRoot, baseRef string, entries []temporalDiffEntry) []TemporalCompatFinding {
	var out []TemporalCompatFinding
	for _, e := range entries {
		if !strings.HasSuffix(e.oldRel, ".schema.json") {
			continue
		}
		oldRaw := gitShowFileBytes(repoRoot, baseRef, e.oldRel)
		if len(oldRaw) == 0 {
			continue
		}
		newRaw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(e.newRel)))
		if err != nil {
			out = append(out, TemporalCompatFinding{
				File: e.oldRel, Surface: "json_schema", Symbol: e.oldRel, BaseRef: baseRef,
				Detail: "JSON schema file removed",
			})
			continue
		}
		oldProps, oldReq := extractSchemaContractSets(oldRaw)
		newProps, newReq := extractSchemaContractSets(newRaw)
		for prop := range oldProps {
			if !newProps[prop] {
				out = append(out, TemporalCompatFinding{File: e.newRel, Surface: "json_schema", Symbol: prop, BaseRef: baseRef, Detail: "schema property removed"})
			}
		}
		for reqKey := range newReq {
			parent := strings.SplitN(reqKey, ":", 2)[0]
			if !oldReq[reqKey] && (parent == "" || oldProps[parent]) {
				out = append(out, TemporalCompatFinding{File: e.newRel, Surface: "json_schema", Symbol: reqKey, BaseRef: baseRef, Detail: "new required constraint added on existing schema object"})
			}
		}
	}
	return out
}

func extractSchemaContractSets(raw []byte) (map[string]bool, map[string]bool) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil
	}
	props, reqs := make(map[string]bool), make(map[string]bool)
	walkSchemaNode("", doc, props, reqs)
	return props, reqs
}

func walkSchemaNode(prefix string, node map[string]any, props, reqs map[string]bool) {
	if reqList, ok := node["required"].([]any); ok {
		for _, r := range reqList {
			if name, ok := r.(string); ok {
				reqs[prefix+":"+name] = true
			}
		}
	}
	if pMap, ok := node["properties"].(map[string]any); ok {
		for k, rawChild := range pMap {
			full := k
			if prefix != "" {
				full = prefix + "." + k
			}
			props[full] = true
			if child, ok := rawChild.(map[string]any); ok {
				walkSchemaNode(full, child, props, reqs)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		walkSchemaNode(prefix+"[]", items, props, reqs)
	}
}

func gitShowFileBytes(repoRoot, baseRef, rel string) []byte {
	out, err := workspace.SafeGitCommand(repoRoot, "show", baseRef+":"+rel).Output()
	if err != nil {
		return nil
	}
	return out
}

func sortedMapKeysStr(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortTemporalFindings(findings []TemporalCompatFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Surface != findings[j].Surface {
			return findings[i].Surface < findings[j].Surface
		}
		return findings[i].Symbol < findings[j].Symbol
	})
}
