// @intent nomos_intent_traceability_spec.md
package sensorsummary

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

// IsTestFileDeletionApproved reports whether relPath matches a file-level entry in approved_test_deletions.
// Symbol-scoped entries (path::TestSymbol) do not approve deleting the entire suite file.
// @intent nomos_intent_traceability_spec.md #TestDeletionAudit
func IsTestFileDeletionApproved(relPath string, approvals []string) bool {
	normPath := normalizeApprovalRelPath(relPath)
	if normPath == "" {
		return false
	}
	for _, raw := range approvals {
		entry := strings.TrimSpace(raw)
		if entry == "" || strings.Contains(entry, "::") {
			continue
		}
		if matchApprovalPattern(normalizeApprovalRelPath(entry), normPath) {
			return true
		}
	}
	return false
}

// IsTestCaseDeletionApproved reports whether removing symbol from relPath is explicitly approved.
// @intent nomos_intent_traceability_spec.md #TestDeletionAudit
func IsTestCaseDeletionApproved(relPath, symbol string, approvals []string) bool {
	normPath := normalizeApprovalRelPath(relPath)
	cleanSym := strings.TrimSpace(symbol)
	if normPath == "" || cleanSym == "" {
		return false
	}
	if IsTestFileDeletionApproved(normPath, approvals) {
		return true
	}
	for _, raw := range approvals {
		entry := strings.TrimSpace(raw)
		idx := strings.Index(entry, "::")
		if idx <= 0 {
			continue
		}
		pathPat := normalizeApprovalRelPath(entry[:idx])
		symPat := strings.TrimSpace(entry[idx+2:])
		if pathPat == "" || symPat == "" {
			continue
		}
		if matchApprovalPattern(pathPat, normPath) && matchSymbolPattern(symPat, cleanSym) {
			return true
		}
	}
	return false
}

// ScanDeletedTestSuites inspects Git diff history relative to the baseline ref and rejects unapproved
// verification suite file deletions while permitting pure Git renames (-M50%).
// @intent nomos_intent_traceability_spec.md #TestDeletionAudit
func ScanDeletedTestSuites(ctx *vscope.VerifyContext, root string, approvals []string) []string {
	if root == "" || (ctx != nil && ctx.IsBaseline) {
		return nil
	}
	gitDir := resolveDeletionGitDir(ctx, root)
	if gitDir == "" {
		return nil
	}
	baseRef := resolveDeletionBaseRef(ctx, gitDir)
	if baseRef == "" {
		return nil
	}
	diff := listGitVerificationStatus(gitDir, baseRef)
	var violations []string
	for _, rel := range diff.deleted {
		if IsTestFileDeletionApproved(rel, approvals) {
			continue
		}
		if missing, migrated := auditDeletedGoSuiteMigration(gitDir, root, baseRef, rel); migrated {
			continue
		} else if len(missing) > 0 {
			violations = append(violations, fmt.Sprintf(
				"%s: test_file_deleted (missing migrated Go test symbol(s): %s)",
				rel, strings.Join(missing, ", "),
			))
			continue
		}
		violations = append(violations, fmt.Sprintf(
			"%s: test_file_deleted (verification suite deleted from baseline without test-deletion approval)",
			rel,
		))
	}
	return violations
}

// AuditGitTestDeletions collects unapproved deleted verification files, unapproved deleted test cases,
// and explicitly approved test deletions relative to baseRef for PR proof receipts and CI gates.
// @intent nomos_intent_traceability_spec.md #TestDeletionAudit
func AuditGitTestDeletions(repoRoot, baseRef string, approvals []string) (deletedFiles, deletedCases, approved []string) {
	if repoRoot == "" || !vscope.HasGitMetadata(repoRoot) {
		return nil, nil, nil
	}
	effBase := strings.TrimSpace(baseRef)
	if effBase == "" {
		effBase = resolveDeletionBaseRef(nil, repoRoot)
	}
	if effBase == "" {
		return nil, nil, nil
	}
	diff := listGitVerificationStatus(repoRoot, effBase)
	for _, rel := range diff.deleted {
		if IsTestFileDeletionApproved(rel, approvals) {
			approved = append(approved, rel)
			continue
		}
		if _, migrated := auditDeletedGoSuiteMigration(repoRoot, repoRoot, effBase, rel); migrated {
			continue
		}
		deletedFiles = append(deletedFiles, rel)
	}
	for _, rel := range diff.modified {
		cases, app := auditModifiedSuiteDeletions(repoRoot, effBase, rel, approvals)
		deletedCases = append(deletedCases, cases...)
		approved = append(approved, app...)
	}
	return sortUniqueStrings(deletedFiles), sortUniqueStrings(deletedCases), sortUniqueStrings(approved)
}

func auditModifiedSuiteDeletions(repoRoot, baseRef, relPath string, approvals []string) (unapproved, approved []string) {
	showRef := strings.Split(baseRef, "..")[0]
	baseSrc, err := workspace.RunSafeGit(repoRoot, "show", showRef+":"+relPath)
	if err != nil || len(baseSrc) == 0 {
		return nil, nil
	}
	curSrc, rErr := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(relPath)))
	if rErr != nil || len(curSrc) == 0 {
		return nil, nil
	}
	if strings.HasSuffix(strings.ToLower(relPath), ".go") {
		return auditGoModifiedSuiteDeletions(repoRoot, relPath, baseSrc, curSrc, approvals)
	}
	return auditPolyglotModifiedSuiteDeletions(relPath, baseSrc, curSrc, approvals)
}

func auditGoModifiedSuiteDeletions(repoRoot, relPath string, baseSrc, curSrc []byte, approvals []string) (unapproved, approved []string) {
	baseMap, okBase := parseGoTestMetrics(baseSrc)
	curMap, okCur := parseGoTestMetrics(curSrc)
	if !okBase || !okCur || len(curMap) >= len(baseMap) || sumGoSubtests(curMap) > sumGoSubtests(baseMap) {
		return nil, nil
	}
	pkgMap := collectSurvivingGoPackageTestMetrics(repoRoot, filepath.Dir(filepath.FromSlash(relPath)))
	for _, name := range sortedGoTestNames(baseMap) {
		if _, exists := curMap[name]; exists || hasMigratedGoTestSymbol(pkgMap, name, baseMap[name]) {
			continue
		}
		token := relPath + "::" + name
		if IsTestCaseDeletionApproved(relPath, name, approvals) {
			approved = append(approved, token)
		} else {
			unapproved = append(unapproved, token)
		}
	}
	return unapproved, approved
}

func auditDeletedGoSuiteMigration(gitDir, root, baseRef, relPath string) ([]string, bool) {
	if !strings.HasSuffix(strings.ToLower(relPath), "_test.go") {
		return nil, false
	}
	showRef := strings.Split(baseRef, "..")[0]
	baseSrc, err := workspace.RunSafeGit(gitDir, "show", showRef+":"+relPath)
	if err != nil || len(baseSrc) == 0 {
		return nil, false
	}
	baseMap, okBase := parseGoTestMetrics(baseSrc)
	if !okBase || len(baseMap) == 0 {
		return nil, false
	}
	pkgMap := collectSurvivingGoPackageTestMetrics(root, filepath.Dir(filepath.FromSlash(relPath)))
	var missing []string
	for _, name := range sortedGoTestNames(baseMap) {
		if !hasMigratedGoTestSymbol(pkgMap, name, baseMap[name]) {
			missing = append(missing, relPath+"::"+name)
		}
	}
	return missing, len(missing) == 0
}

func collectSurvivingGoPackageTestMetrics(root, relDir string) map[string]goTestMetrics {
	pkgDir := filepath.Join(root, relDir)
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return nil
	}
	combined := make(map[string]goTestMetrics)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), "_test.go") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(pkgDir, entry.Name()))
		if rErr != nil {
			continue
		}
		if m, ok := parseGoTestMetrics(raw); ok {
			for k, v := range m {
				combined[k] = v
			}
		}
	}
	return combined
}

func hasMigratedGoTestSymbol(pkgMap map[string]goTestMetrics, name string, baseM goTestMetrics) bool {
	curM, exists := pkgMap[name]
	if !exists {
		return false
	}
	baseAsserts := baseM.directAsserts + baseM.helperAsserts
	curAsserts := curM.directAsserts + curM.helperAsserts
	return curAsserts >= baseAsserts && curM.subtests >= baseM.subtests
}

func auditPolyglotModifiedSuiteDeletions(relPath string, baseSrc, curSrc []byte, approvals []string) (unapproved, approved []string) {
	baseM := countPolyglotTestMetrics(baseSrc)
	curM := countPolyglotTestMetrics(curSrc)
	if curM.cases >= baseM.cases {
		return nil, nil
	}
	label := fmt.Sprintf("%s (cases %d->%d)", relPath, baseM.cases, curM.cases)
	if IsTestFileDeletionApproved(relPath, approvals) {
		return nil, []string{relPath}
	}
	return []string{label}, nil
}

func resolveDeletionGitDir(ctx *vscope.VerifyContext, root string) string {
	if vscope.HasGitMetadata(root) {
		return root
	}
	if ctx != nil && ctx.WorktreePath != "" && vscope.HasGitMetadata(ctx.WorktreePath) {
		return ctx.WorktreePath
	}
	if ctx != nil && ctx.RepoRoot != "" && vscope.HasGitMetadata(ctx.RepoRoot) {
		return ctx.RepoRoot
	}
	return ""
}

func resolveDeletionBaseRef(ctx *vscope.VerifyContext, gitDir string) string {
	if ctx != nil && strings.TrimSpace(ctx.CommitRange) != "" {
		return strings.TrimSpace(ctx.CommitRange)
	}
	for _, candidate := range workspace.DefaultBaseBranchRefs() {
		out, err := workspace.RunSafeGit(gitDir, "merge-base", "HEAD", candidate)
		if err == nil {
			sha := strings.TrimSpace(string(out))
			if sha != "" {
				return sha
			}
		}
	}
	if out, err := workspace.RunSafeGit(gitDir, "rev-parse", "--verify", "HEAD"); err == nil && strings.TrimSpace(string(out)) != "" {
		return "HEAD"
	}
	return ""
}

type gitVerificationDiff struct {
	deleted  []string
	modified []string
}

func listGitVerificationStatus(gitDir, baseRef string) gitVerificationDiff {
	raw, err := workspace.RunSafeGit(gitDir, "diff", "--find-renames=50%", "--name-status", baseRef, "--")
	if err != nil || len(raw) == 0 {
		return gitVerificationDiff{}
	}
	var deleted, modified []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		status := strings.TrimSpace(fields[0])
		rel := normalizeApprovalRelPath(fields[1])
		if !isAssertionRatchetTarget(rel) {
			continue
		}
		if status == "D" {
			deleted = append(deleted, rel)
		} else if status == "M" {
			modified = append(modified, rel)
		}
	}
	return gitVerificationDiff{
		deleted:  sortUniqueStrings(deleted),
		modified: sortUniqueStrings(modified),
	}
}

func normalizeApprovalRelPath(rel string) string {
	clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(rel)))
	clean = strings.TrimPrefix(clean, "./")
	if clean == "." {
		return ""
	}
	return clean
}

func matchApprovalPattern(pattern, relPath string) bool {
	if pattern == "" || relPath == "" {
		return false
	}
	if pattern == relPath {
		return true
	}
	if strings.Contains(pattern, "**") {
		parts := strings.SplitN(pattern, "**", 2)
		prefix := strings.TrimSuffix(parts[0], "/")
		suffix := strings.TrimPrefix(parts[1], "/")
		if prefix != "" && !strings.HasPrefix(relPath, prefix+"/") && relPath != prefix {
			return false
		}
		if suffix == "" {
			return true
		}
		if matched, err := path.Match(suffix, path.Base(relPath)); err == nil && matched {
			return true
		}
		return strings.HasSuffix(relPath, "/"+suffix) || relPath == suffix
	}
	matched, err := path.Match(pattern, relPath)
	return err == nil && matched
}

func matchSymbolPattern(pattern, symbol string) bool {
	if pattern == symbol {
		return true
	}
	matched, err := path.Match(pattern, symbol)
	return err == nil && matched
}

func sortUniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}
