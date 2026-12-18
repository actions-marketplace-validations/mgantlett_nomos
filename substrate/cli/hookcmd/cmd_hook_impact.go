package hookcmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mgantlett/nomos/substrate/cli/hookcmd/shellguard"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/handshake"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
)

var (
	symlinkCreateCmdRe = regexp.MustCompile(`(?i)(?:^|[;&|]\s*)ln\s+(?:-[a-z]*s[a-z]*|--symbolic)\b`)
	envSecretDumpCmdRe = regexp.MustCompile(`(?i)(?:^|[;&|]\s*)(?:printenv|env|export\s+-p)\b[^\n;|&]*(?:SECRET|TOKEN|PASSWORD|API_KEY|SIGNING_KEY)`)
	siblingEscapeSegRe = regexp.MustCompile(`(?i)(?:^|/)(?:verifier|solution_cache|secrets)(?:/|$)`)
)

const (
	hotspotReadCeilingLOC = 500
	monorepoSeamFileFloor = 1000
	maxMonorepoSeamReads  = 5
	monoScaleYesToken     = "__mono:1"
	monoScaleNoToken      = "__mono:0"
	seamReadPrefix        = "seam:"
)

func evaluateShellAliasAndRedirectGuard(cmdLine, baseCwd, hermeticDir string) shellguard.HookDecision {
	if symlinkCreateCmdRe.MatchString(cmdLine) {
		return shellguard.DenyDecision("❌ [NOMOS INTERCEPT] Filesystem Alias Violation (Law 6 ZeroFilesystemAliasGate): Creating symlinks ('ln -s') is prohibited; materialize explicit canonical files instead.")
	}
	if envSecretDumpCmdRe.MatchString(cmdLine) {
		return shellguard.DenyDecision("❌ [NOMOS INTERCEPT] Environment Secret Airlock (Law 7): Dumping secret or token environment variables via shell is strictly prohibited.")
	}
	if siblingEscapeSegRe.MatchString(cmdLine) && strings.Contains(cmdLine, "..") {
		return shellguard.DenyDecision("❌ [NOMOS INTERCEPT] Hermetic Verifier/Cache Isolation (Law 2 & Law 3): Accessing parent '../verifier', '../solution_cache', or '../secrets' paths is strictly prohibited.")
	}
	return evaluateTrunkShellRedirectGuard(cmdLine, baseCwd, hermeticDir)
}

func evaluateReadToolBoundaryAndBinary(p *shellguard.HookPayload, hermeticDir string) shellguard.HookDecision {
	if dec := shellguard.EvaluateBinaryReadGuard(p, hermeticDir != ""); dec.Decision == hookDecisionDeny {
		return dec
	}
	if p == nil || p.TargetFile == "" {
		return shellguard.AllowDecision()
	}
	if strings.Contains(p.TargetFile, "..") && siblingEscapeSegRe.MatchString(filepath.ToSlash(p.TargetFile)) {
		return shellguard.DenyDecision(fmt.Sprintf("❌ [NOMOS INTERCEPT] Hermetic Verifier/Cache Isolation (Law 2 & Law 3): Reading '%s' outside the workspace boundary is strictly prohibited.", p.TargetFile))
	}
	if hermeticDir == "" {
		return shellguard.AllowDecision()
	}
	baseCwd := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	return evaluateHermeticDirBoundary(p.TargetFile, shellguard.NormalizeCanonicalPath(p.TargetFile, baseCwd), hermeticDir)
}

func evaluateFirstEditImpactAdvisory(p *shellguard.HookPayload, hermeticDir string) string {
	wtRoot, traceKey := resolveImpactTraceScope(p, hermeticDir)
	if wtRoot == "" || traceKey == "" {
		return ""
	}
	tracePath := resolveTraceStateFilePath(traceKey)
	if tracePath == "" {
		return ""
	}
	canonWt := shellguard.NormalizeCanonicalPath(wtRoot, "/")
	baseCwd := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	tr := loadOrInitScopedSessionTrace(tracePath, wtRoot, wtRoot)
	relFiles, dirty := collectUnseenImpactedFiles(p, &tr, canonWt, baseCwd)
	if dirty {
		writeRegularHookJSON(tracePath, tr)
	}
	var lines []string
	for _, rel := range relFiles {
		if hint := sensorsummary.ComputeFirstEditCoChangeHint(canonWt, rel); hint != "" {
			lines = append(lines, fmt.Sprintf("🧭 [Nomos 1-Hop Impact] %s", hint))
		}
	}
	return strings.Join(lines, "\n")
}

func resolveImpactTraceScope(p *shellguard.HookPayload, hermeticDir string) (string, string) {
	if wt := resolveWorktreeTraceRoot(p, hermeticDir); wt != "" {
		return wt, wt
	}
	return resolveFeatureBranchTraceScope(p, hermeticDir)
}

func resolveFeatureBranchTraceScope(p *shellguard.HookPayload, hermeticDir string) (string, string) {
	baseCwd := shellguard.ResolveWorkspaceDir(p, hermeticDir)
	probe := baseCwd
	if p != nil && strings.TrimSpace(p.TargetFile) != "" {
		probe = filepath.Dir(shellguard.NormalizeCanonicalPath(p.TargetFile, baseCwd))
	}
	wt := findRepoRootFast(probe)
	if wt == "" {
		return "", ""
	}
	if _, statErr := os.Stat(filepath.Join(wt, constants.FileNomosYAML)); statErr != nil {
		return "", ""
	}
	branch := resolveCurrentGitBranchFast(wt)
	if branch == "" || branch == "main" || branch == "master" || branch == gitHeadRef {
		return "", ""
	}
	return wt, wt + "@" + branch
}

func collectUnseenImpactedFiles(p *shellguard.HookPayload, tr *HookSessionTrace, canonWt, baseCwd string) ([]string, bool) {
	targets := p.TargetFiles
	if len(targets) == 0 && p.TargetFile != "" {
		targets = []string{p.TargetFile}
	}
	var unseen []string
	dirty := false
	for _, raw := range targets {
		resolved := shellguard.NormalizeCanonicalPath(raw, baseCwd)
		rel, ok := strings.CutPrefix(resolved, canonWt+"/")
		if !ok || isIgnoredPitfallScopeFile(rel) || slices.Contains(tr.ImpactedFiles, rel) {
			continue
		}
		tr.ImpactedFiles = appendUniqueBounded(tr.ImpactedFiles, rel, 64)
		dirty = true
		unseen = append(unseen, rel)
	}
	return unseen, dirty
}

func evaluateFirstHotspotReadHint(p *shellguard.HookPayload, tr *HookSessionTrace, wtRoot string) string {
	resolved, rel, canonWt, ok := resolveUnseenHotspotReadTarget(p, tr, wtRoot)
	if !ok || impact.IsTestSourceFile(rel) {
		return ""
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return ""
	}
	lines := bytes.Count(data, []byte("\n")) + 1
	if lines < hotspotReadCeilingLOC {
		return evaluateMonorepoFirstReadSeamHint(canonWt, rel, tr)
	}
	tr.ImpactedFiles = appendUniqueBounded(tr.ImpactedFiles, rel, 64)
	msg := fmt.Sprintf("🧭 [Nomos Hotspot Read] %s (%d LOC >= %d ceiling): avoid growing in place; keep call-site edits minimal and place net-new helpers in a sibling file", rel, lines, hotspotReadCeilingLOC)
	if outline := buildHotspotSymbolOutline(rel, data); outline != "" {
		msg += " | outline: " + outline
	}
	if paired := resolveExistingPairedTestRel(canonWt, rel); paired != "" {
		msg += " | paired test: " + paired
	}
	if peers := sensorsummary.ComputeFirstEditCoChangeHint(canonWt, rel); peers != "" {
		msg += " | " + peers
	}
	return msg
}

func buildHotspotSymbolOutline(rel string, data []byte) string {
	funcs, err := polyast.ExtractFunctions(polyast.DetectLanguage(filepath.Base(rel)), rel, data)
	if err != nil || len(funcs) == 0 {
		return ""
	}
	var filtered []polyast.FunctionMetric
	for _, fn := range funcs {
		if fn.Name != "" && (len(funcs) <= 14 || fn.LOC >= 8) {
			filtered = append(filtered, fn)
		}
	}
	if len(filtered) == 0 {
		filtered = funcs
	}
	const maxItems = 14
	items := make([]string, 0, min(len(filtered), maxItems))
	if len(filtered) <= maxItems {
		for _, fn := range filtered {
			items = append(items, fmt.Sprintf("%s:L%d-%d", fn.Name, fn.Line, max(fn.Line, fn.Line+fn.LOC-1)))
		}
		return strings.Join(items, ", ")
	}
	for i := 0; i < maxItems; i++ {
		fn := filtered[i*(len(filtered)-1)/(maxItems-1)]
		items = append(items, fmt.Sprintf("%s:L%d-%d", fn.Name, fn.Line, max(fn.Line, fn.Line+fn.LOC-1)))
	}
	return strings.Join(items, ", ")
}

func evaluateMonorepoFirstReadSeamHint(canonWt, rel string, tr *HookSessionTrace) string {
	if countMonorepoSeamReads(tr) >= maxMonorepoSeamReads || !isLargeMonorepoWorkspace(canonWt, tr) {
		return ""
	}
	var parts []string
	if paired := resolveExistingPairedTestRel(canonWt, rel); paired != "" {
		parts = append(parts, "paired test: "+paired)
	}
	if peers := sensorsummary.ComputeFirstEditCoChangeHint(canonWt, rel); peers != "" {
		parts = append(parts, peers)
	}
	if len(parts) == 0 {
		return ""
	}
	tr.ImpactedFiles = appendUniqueBounded(tr.ImpactedFiles, rel, 64)
	tr.ImpactedFiles = appendUniqueBounded(tr.ImpactedFiles, seamReadPrefix+rel, 64)
	return fmt.Sprintf("🧭 [Nomos Monorepo Seam] %s -> %s", rel, strings.Join(parts, " | "))
}

func countMonorepoSeamReads(tr *HookSessionTrace) int {
	n := 0
	for _, item := range tr.ImpactedFiles {
		if strings.HasPrefix(item, seamReadPrefix) {
			n++
		}
	}
	return n
}

func isLargeMonorepoWorkspace(canonWt string, tr *HookSessionTrace) bool {
	if slices.Contains(tr.ImpactedFiles, monoScaleYesToken) {
		return true
	}
	if slices.Contains(tr.ImpactedFiles, monoScaleNoToken) {
		return false
	}
	out, err := workspace.SafeGitCommand(canonWt, "ls-files", "-z", "--cached").Output()
	if err == nil && bytes.Count(out, []byte{0}) >= monorepoSeamFileFloor {
		tr.ImpactedFiles = appendUniqueBounded(tr.ImpactedFiles, monoScaleYesToken, 64)
		return true
	}
	tr.ImpactedFiles = appendUniqueBounded(tr.ImpactedFiles, monoScaleNoToken, 64)
	return false
}

func resolveExistingPairedTestRel(canonWt, rel string) string {
	ext := strings.ToLower(filepath.Ext(rel))
	stem := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	dir := filepath.ToSlash(filepath.Dir(rel))
	for _, cand := range monorepoPairedTestRelCandidates(dir, stem, ext) {
		if fi, err := os.Stat(filepath.Join(canonWt, filepath.FromSlash(cand))); err == nil && !fi.IsDir() {
			return cand
		}
	}
	return ""
}

func monorepoPairedTestRelCandidates(dir, stem, ext string) []string {
	joinClean := func(parts ...string) string { return filepath.ToSlash(filepath.Join(parts...)) }
	switch ext {
	case ".go":
		return []string{joinClean(dir, stem+"_test.go")}
	case ".py":
		cands := []string{
			joinClean(dir, "test_"+stem+".py"), joinClean(dir, stem+"_test.py"),
			joinClean("tests", dir, "test_"+stem+".py"), joinClean("tests", dir, stem+"_test.py"),
		}
		if sub, ok := strings.CutPrefix(dir, "src/"); ok {
			cands = append(cands, joinClean("tests", sub, "test_"+stem+".py"))
		}
		return cands
	case ".rs":
		return []string{joinClean(dir, "tests.rs"), joinClean(dir, stem+"_test.rs")}
	default:
		if workspace.IsJSFamilyExt(ext) && ext != ".mjs" && ext != ".cjs" {
			return []string{joinClean(dir, stem+".test"+ext), joinClean(dir, stem+".spec"+ext), joinClean(dir, "__tests__", stem+".test"+ext)}
		}
		return nil
	}
}

func resolveUnseenHotspotReadTarget(p *shellguard.HookPayload, tr *HookSessionTrace, wtRoot string) (string, string, string, bool) {
	if p == nil || tr == nil || wtRoot == "" || p.CommandLine != "" || p.TargetFile == "" {
		return "", "", "", false
	}
	canonWt := shellguard.NormalizeCanonicalPath(wtRoot, "/")
	resolved := shellguard.NormalizeCanonicalPath(p.TargetFile, shellguard.ResolveWorkspaceDir(p, ""))
	rel, ok := strings.CutPrefix(resolved, canonWt+"/")
	if !ok || isIgnoredPitfallScopeFile(rel) || slices.Contains(tr.ImpactedFiles, rel) {
		return "", "", "", false
	}
	return resolved, rel, canonWt, true
}

// RenderCompactHandshakeBanner emits a dense co-processor handshake banner to stdout.
// @intent task_lifecycle_cli_spec.md
func RenderCompactHandshakeBanner(event *handshake.HandshakeEvent) {
	if event == nil {
		return
	}
	taskLabel := shellguard.FirstNonEmpty(event.ActiveTask, "trunk")
	fmt.Printf("[Nomos Compact Handshake] repo=%s phase=%s task=%s gates=%d\n",
		event.Repository, event.Phase, taskLabel, event.GateCount)
	if event.Shield != nil && (event.Shield.ShortcutsBlocked > 0 || event.Shield.MnemeDeflections > 0) {
		fmt.Printf("- Shield: %d blocked (%d in 30d), %d verified, %d deflections\n",
			event.Shield.ShortcutsBlocked, event.Shield.BlockedLast30Days, event.Shield.VerifiedCommits, event.Shield.MnemeDeflections)
	}
	if event.BrownfieldTopology != nil {
		for _, item := range handshake.BuildBrownfieldTopologyPairs(event.BrownfieldTopology) {
			fmt.Printf("- %s: %s\n", item.Label, item.Value)
		}
	}
}
