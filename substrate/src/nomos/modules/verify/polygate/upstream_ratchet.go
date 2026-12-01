package polygate

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

var (
	copyrightEmailRe     = regexp.MustCompile(`<([^<>\s]+@[^<>\s]+)>`)
	lineNumberStripRe    = regexp.MustCompile(`:[0-9]+(?:-[0-9]+)?`)
	embeddedCountStripRe = regexp.MustCompile(`\b[0-9]+\b`)
)

type upstreamBaseSnapshot struct {
	rel       string
	absPath   string
	baseBytes []byte
	curBytes  []byte
}

// IsUpstreamSurgicalRatchet reports whether upstream surgical ratchet mode is active.
func IsUpstreamSurgicalRatchet(ctx *vscope.VerifyContext) bool {
	if !vscope.IsBrownfieldRatchetActive(ctx) {
		return false
	}
	cfg := vscope.ResolveVerifyConfig(ctx)
	return cfg != nil && cfg.Governance.QualityGates.EffectiveRatchetMode() == config.RatchetModeUpstream
}

// EvaluateUpstreamSurgicalViolations blocks collateral baseline function extractions and mismatched copyright emails (@intent polyglot_ast_gate_spec.md #QualityGatesConfig).
func EvaluateUpstreamSurgicalViolations(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric) []string {
	if !IsUpstreamSurgicalRatchet(ctx) {
		return nil
	}
	newFiles, baseSnaps := partitionUpstreamFiles(ctx, root, metrics)
	if len(newFiles) == 0 {
		return nil
	}
	var violations []string
	gitEmail := ResolveGitAuthorEmail(ctx, root)
	newFnOwners := make(map[string]string)
	for _, rel := range SortedSetKeys(newFiles) {
		absPath := filepath.Join(root, filepath.FromSlash(rel))
		raw, err := os.ReadFile(absPath)
		if err != nil {
			continue
		}
		if v := CheckNetNewCopyrightEmail(rel, raw, gitEmail); v != "" {
			violations = append(violations, v)
		}
		for fnName := range ParseBaselineFunctions(absPath, rel, raw) {
			if _, exists := newFnOwners[fnName]; !exists {
				newFnOwners[fnName] = rel
			}
		}
	}
	return append(violations, detectCollateralFunctionMoves(newFnOwners, baseSnaps)...)
}

func partitionUpstreamFiles(ctx *vscope.VerifyContext, root string, metrics []astdebt.FileMetric) (map[string]bool, []upstreamBaseSnapshot) {
	newFiles := make(map[string]bool)
	var baseSnaps []upstreamBaseSnapshot
	for _, m := range metrics {
		absPath := filepath.Join(root, m.Name)
		baseBytes, ok := LoadBaselineFileBytes(ctx, root, absPath)
		if !ok {
			newFiles[filepath.ToSlash(m.Name)] = true
		} else if curBytes, err := os.ReadFile(absPath); err == nil && !bytes.Equal(curBytes, baseBytes) {
			baseSnaps = append(baseSnaps, upstreamBaseSnapshot{rel: filepath.ToSlash(m.Name), absPath: absPath, baseBytes: baseBytes, curBytes: curBytes})
		}
	}
	return newFiles, baseSnaps
}

func detectCollateralFunctionMoves(newFnOwners map[string]string, baseSnaps []upstreamBaseSnapshot) []string {
	if len(newFnOwners) == 0 {
		return nil
	}
	var violations []string
	for _, snap := range baseSnaps {
		baseFns := ParseBaselineFunctions(snap.absPath, snap.rel, snap.baseBytes)
		curFns := ParseBaselineFunctions(snap.absPath, snap.rel, snap.curBytes)
		for _, fnName := range sortedMapKeys(baseFns) {
			if _, retained := curFns[fnName]; !retained {
				if newOwner, moved := newFnOwners[fnName]; moved {
					violations = append(violations, fmt.Sprintf("%s: collateral extraction of baseline function %s into net-new file %s prohibited in ratchet_mode=upstream", snap.rel, fnName, newOwner))
				}
			}
		}
	}
	return violations
}

// ResolveGitAuthorEmail returns the git user.email configured for root.
func ResolveGitAuthorEmail(ctx *vscope.VerifyContext, root string) string {
	gitRoot := resolveGitTreeRootForPath(ctx, root, root)
	if gitRoot == "" {
		gitRoot = root
	}
	out, err := workspace.RunSafeGit(gitRoot, "config", "user.email")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// CheckNetNewCopyrightEmail flags mismatched third-party copyright emails in leading header comments.
func CheckNetNewCopyrightEmail(rel string, content []byte, gitEmail string) string {
	lines := strings.SplitN(string(content), "\n", 16)
	if len(lines) > 15 {
		lines = lines[:15]
	}
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if isCommentHeaderPrefix(line) && strings.Contains(strings.ToLower(line), "copyright") {
			if m := copyrightEmailRe.FindStringSubmatch(line); len(m) >= 2 {
				if headerEmail := strings.TrimSpace(m[1]); gitEmail == "" || !strings.EqualFold(headerEmail, gitEmail) {
					return fmt.Sprintf("%s: net-new file carries third-party copyright email <%s> (git user.email is <%s>) in ratchet_mode=upstream", rel, headerEmail, gitEmail)
				}
			}
		}
	}
	return ""
}

func isCommentHeaderPrefix(line string) bool {
	return strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "/*") || strings.HasPrefix(line, "*")
}

// CheckGoSwitchDefaultOrder flags Go switch or type-switch blocks whose default clause precedes trailing case clauses (@intent polyglot_ast_gate_spec.md #GateEvaluationReport).
func CheckGoSwitchDefaultOrder(node *ast.File, fset *token.FileSet, relPath string) []string {
	if node == nil || fset == nil {
		return nil
	}
	var violations []string
	ast.Inspect(node, func(n ast.Node) bool {
		if body := extractSwitchBody(n); body != nil {
			for i, stmt := range body.List {
				if cc, ok := stmt.(*ast.CaseClause); ok && cc.List == nil && i < len(body.List)-1 {
					violations = append(violations, fmt.Sprintf("%s:%d: non-terminal default clause in switch block (move default: to final branch)", filepath.ToSlash(relPath), fset.Position(cc.Case).Line))
				}
			}
		}
		return true
	})
	return violations
}

func extractSwitchBody(n ast.Node) *ast.BlockStmt {
	switch s := n.(type) {
	case *ast.SwitchStmt:
		return s.Body
	case *ast.TypeSwitchStmt:
		return s.Body
	default:
		return nil
	}
}

// EvaluateGoSwitchIdiomViolations walks target Go files and flags non-terminal default clauses.
func EvaluateGoSwitchIdiomViolations(ctx *vscope.VerifyContext, root string) []string {
	var violations []string
	walkErr := vscope.WalkTargetFiles(ctx, root, func(path string, info os.FileInfo, wErr error) error {
		if wErr != nil || info == nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset, node, pErr := vscope.MemoizedParseGoFile(ctx, path, 0)
		if pErr == nil && node != nil {
			rel := RelativeOrFullPath(root, path)
			violations = append(violations, FilterNetNewLineViolations(ctx, root, path, CheckGoSwitchDefaultOrder(node, fset, rel), func(baseBytes []byte) []string {
				bFset := token.NewFileSet()
				if bNode, bErr := parser.ParseFile(bFset, path, baseBytes, 0); bErr == nil {
					return CheckGoSwitchDefaultOrder(bNode, bFset, rel)
				}
				return nil
			})...)
		}
		return nil
	})
	if walkErr != nil {
		return violations
	}
	return violations
}

// ResolveClosestTrunkBaseRef returns the closest protected trunk merge-base SHA for worktreeDir.
func ResolveClosestTrunkBaseRef(worktreeDir string) string {
	bestBase, bestDist := "", -1
	for _, trunk := range workspace.ProtectedTrunkBranches {
		if workspace.SafeGitCommand(worktreeDir, "rev-parse", "--verify", trunk).Run() != nil {
			continue
		}
		mbOut, err := workspace.SafeGitCommand(worktreeDir, "merge-base", trunk, "HEAD").Output()
		if mb := strings.TrimSpace(string(mbOut)); err == nil && mb != "" {
			if revOut, rErr := workspace.SafeGitCommand(worktreeDir, "rev-list", "--count", mb+"..HEAD").Output(); rErr == nil {
				if dist, cErr := strconv.Atoi(strings.TrimSpace(string(revOut))); cErr == nil && (bestBase == "" || dist < bestDist) {
					bestBase, bestDist = mb, dist
				}
			}
		}
	}
	return bestBase
}

// CollectChangedPathsAgainstBase lists tracked diff paths against baseRef plus untracked paths.
func CollectChangedPathsAgainstBase(worktreeDir, baseRef string) []string {
	seen := make(map[string]bool)
	for _, args := range [][]string{{"diff", "--name-only", baseRef}, {"ls-files", "--others", "--exclude-standard"}} {
		if out, err := workspace.SafeGitCommand(worktreeDir, args...).Output(); err == nil {
			for _, line := range NonEmptyLines(string(out)) {
				seen[filepath.ToSlash(line)] = true
			}
		}
	}
	return SortedSetKeys(seen)
}

// EvaluateBrownfieldArityRatchet evaluates parameter arity, nesting, and cognitive ratchets on modified files.
func EvaluateBrownfieldArityRatchet(ctx *vscope.VerifyContext, root string, funcs []astdebt.FunctionMetric, thresh astdebt.Thresholds) []string {
	if !vscope.IsBrownfieldRatchetActive(ctx) || IsUpstreamSurgicalRatchet(ctx) || (ctx != nil && (ctx.IsBaseline || ctx.AllFiles)) {
		return nil
	}
	seen := make(map[string]bool)
	for _, fn := range funcs {
		if fn.File != "" {
			seen[fn.File] = true
		}
	}
	var violations []string
	for _, rel := range SortedSetKeys(seen) {
		violations = append(violations, evaluateSingleFileArityRatchet(ctx, root, rel, thresh.MaxFuncParams)...)
	}
	return violations
}

func evaluateSingleFileArityRatchet(ctx *vscope.VerifyContext, root, rel string, maxParams int) []string {
	if maxParams <= 0 {
		maxParams = astdebt.MaxFunctionParams
	}
	absPath := filepath.Join(root, rel)
	src, err := os.ReadFile(absPath)
	if err != nil || len(src) == 0 {
		return nil
	}
	allowed, allowedNest, allowedCog := maxParams, astdebt.MaxFunctionNesting, astdebt.DefaultMaxCognitiveComplexity(rel)
	if baseBytes, ok := LoadBaselineFileBytes(ctx, root, absPath); ok {
		if !vscope.IsWorktreeContext(ctx, root) && bytes.Equal(src, baseBytes) {
			return nil
		}
		if baseMaxP, baseMaxN, baseHighA, baseDeepN := astdebt.SummarizeFileArityAndNesting(rel, baseBytes, maxParams, astdebt.MaxFunctionNesting); baseHighA >= 0 && baseDeepN >= 0 {
			allowed = MaxInt(maxParams, baseMaxP)
			allowedNest = MaxInt(astdebt.MaxFunctionNesting, baseMaxN)
		}
		allowedCog = MaxInt(allowedCog, astdebt.MaxFileCognitiveComplexity(rel, baseBytes))
	}
	out := astdebt.EvaluateParameterArityViolations(rel, src, allowed)
	out = append(out, astdebt.EvaluatePolyglotNestingViolations(rel, src, allowedNest)...)
	return append(out, astdebt.EvaluatePolyglotCognitiveViolations(rel, src, allowedCog)...)
}

// FilterNetNewLineViolations strips pre-existing baseline line violations using normalized multiset subtraction.
func FilterNetNewLineViolations(ctx *vscope.VerifyContext, root, absPath string, curViolations []string, scanBase func(baseBytes []byte) []string) []string {
	baseBytes, ok := LoadBaselineFileBytes(ctx, root, absPath)
	if len(curViolations) == 0 || !vscope.IsBrownfieldRatchetActive(ctx) || !ok {
		return curViolations
	}
	baseCounts := make(map[string]int)
	for _, v := range scanBase(baseBytes) {
		baseCounts[normalizeViolationKey(v)]++
	}
	var netNew []string
	for _, v := range curViolations {
		if key := normalizeViolationKey(v); !isBrownfieldModuleCapViolation(v) {
			if baseCounts[key] > 0 {
				baseCounts[key]--
			} else {
				netNew = append(netNew, v)
			}
		}
	}
	return netNew
}

func isBrownfieldModuleCapViolation(v string) bool {
	return strings.Contains(v, "multi-caller one-line return micro-helpers") ||
		strings.Contains(v, "repeats empty mutable default") ||
		strings.Contains(v, "repeats 'if not isinstance(...): return") ||
		strings.Contains(v, "repeats 'if (typeof ")
}

func normalizeViolationKey(v string) string {
	return embeddedCountStripRe.ReplaceAllString(lineNumberStripRe.ReplaceAllString(v, ""), "N")
}

// HasCoupledGoPackageTests verifies that *_test.go files in dir reference at least one declared package symbol.
func HasCoupledGoPackageTests(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	fset := token.NewFileSet()
	declared := make(map[string]bool)
	var testFiles []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), astdebt.ExtGo) {
			continue
		}
		parsed, pErr := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if pErr != nil {
			return true
		}
		if strings.HasSuffix(e.Name(), astdebt.SuffixGoTest) {
			testFiles = append(testFiles, parsed)
		} else {
			collectDeclaredGoSymbols(parsed, declared)
		}
	}
	return len(testFiles) > 0 && (len(declared) == 0 || anyGoTestReferencesDeclared(testFiles, declared))
}

func collectDeclaredGoSymbols(node *ast.File, declared map[string]bool) {
	recordIdent := func(id *ast.Ident) {
		if id != nil && id.Name != "_" && id.Name != "main" && id.Name != "init" {
			declared[id.Name] = true
		}
	}
	for _, d := range node.Decls {
		switch decl := d.(type) {
		case *ast.FuncDecl:
			recordIdent(decl.Name)
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					recordIdent(s.Name)
				case *ast.ValueSpec:
					for _, n := range s.Names {
						recordIdent(n)
					}
				}
			}
		}
	}
}

func anyGoTestReferencesDeclared(testFiles []*ast.File, declared map[string]bool) bool {
	matched := false
	for _, tf := range testFiles {
		ast.Inspect(tf, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && declared[id.Name] {
				matched = true
			}
			return !matched
		})
		if matched {
			return true
		}
	}
	return false
}
