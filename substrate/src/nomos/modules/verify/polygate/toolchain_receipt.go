package polygate

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
)

const (
	receiptSchemaVersion    = "nomos-toolchain-receipt-v2"
	maxCachedReceipts       = 128
	coverProfileDirName     = ".tmp"
	coverProfileFileName    = "coverage.out"
	coverProfileRunFileName = "coverage-run.out"
	coverProfileModePrefix  = "mode:"
)

// ComputeWorkspaceSnapshotDigest computes a content-addressed SHA-256 tree digest across committed HEAD blobs and dirty tree edits.
func ComputeWorkspaceSnapshotDigest(ctx *vscope.VerifyContext, root, targetDir string) string {
	return ComputeWorkspaceSnapshotDigestWithPackages(ctx, root, targetDir, nil)
}

// ComputeWorkspaceSnapshotDigestWithPackages executes deterministic polyrun verification logic (@intent nomos_intent_traceability_spec.md).
func ComputeWorkspaceSnapshotDigestWithPackages(ctx *vscope.VerifyContext, root, targetDir string, pkgs []string) string {
	gitDir := resolveSnapshotGitDir(ctx, root)
	if gitDir == "" {
		return ""
	}
	entries, oidHexLen, ok := loadCommittedTreeEntries(gitDir)
	if !ok {
		return ""
	}
	overlayDirtyTreeEntries(gitDir, entries, oidHexLen)
	var buf strings.Builder
	buf.WriteString(receiptSchemaVersion + "\ntarget:" + canonicalTargetRelPath(gitDir, targetDir) + "\n")
	if len(pkgs) > 0 {
		sorted := append([]string(nil), pkgs...)
		sort.Strings(sorted)
		if len(sorted) != 1 || sorted[0] != "./..." {
			buf.WriteString("pkgs:" + strings.Join(sorted, ",") + "\n")
		}
	}
	appendVerifyConfigDigest(ctx, &buf)
	for _, rel := range sortedMapKeys(entries) {
		buf.WriteString(rel + "\x00" + entries[rel] + "\n")
	}
	sum := sha256.Sum256([]byte(buf.String()))
	return hex.EncodeToString(sum[:])
}

func resolveSnapshotGitDir(ctx *vscope.VerifyContext, root string) string {
	cand := ""
	if ctx != nil {
		cand = vscope.ResolveGitDir(ctx)
	}
	if cand == "" && vscope.HasGitMetadata(root) {
		cand = root
	}
	if cand == "" {
		return ""
	}
	if abs, err := filepath.Abs(cand); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(cand)
}

func canonicalTargetRelPath(gitDir, targetDir string) string {
	if targetDir == "" {
		return "."
	}
	absTarget := targetDir
	if abs, err := filepath.Abs(targetDir); err == nil {
		absTarget = abs
	}
	if rel, err := filepath.Rel(gitDir, filepath.Clean(absTarget)); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filepath.Clean(absTarget))
}

func loadCommittedTreeEntries(gitDir string) (map[string]string, int, bool) {
	out, err := workspace.RunSafeGit(gitDir, "ls-tree", "-r", "-z", constants.ValHead)
	if err != nil {
		return nil, 40, false
	}
	entries := make(map[string]string)
	oidHexLen := 40
	for _, tok := range strings.Split(string(out), "\x00") {
		tabIdx := strings.IndexByte(tok, '\t')
		if tabIdx <= 0 {
			continue
		}
		meta, rel := strings.Fields(tok[:tabIdx]), filepath.ToSlash(tok[tabIdx+1:])
		if len(meta) < 3 || isTransientSnapshotRelPath(rel) {
			continue
		}
		if len(meta[2]) == 64 {
			oidHexLen = 64
		}
		entries[rel] = normalizeTreeEntryMode(meta[0]) + ":" + meta[2]
	}
	return entries, oidHexLen, true
}

func overlayDirtyTreeEntries(gitDir string, entries map[string]string, oidHexLen int) {
	out, err := workspace.RunSafeGit(gitDir, "status", "--porcelain", "-z", "-uall")
	if err != nil {
		return
	}
	tokens := strings.Split(string(out), "\x00")
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if len(tok) < 4 || tok[2] != ' ' {
			continue
		}
		applyDirtyIfScoped(gitDir, tok[3:], entries, oidHexLen)
		if (tok[0] == 'R' || tok[0] == 'C' || tok[1] == 'R' || tok[1] == 'C') && i+1 < len(tokens) {
			i++
			applyDirtyIfScoped(gitDir, tokens[i], entries, oidHexLen)
		}
	}
}

func applyDirtyIfScoped(gitDir, rawRel string, entries map[string]string, oidHexLen int) {
	if rel := strings.TrimSuffix(filepath.ToSlash(rawRel), "/"); rel != "" && !isTransientSnapshotRelPath(rel) {
		applyDirtyWorkspaceEntry(gitDir, rel, entries, oidHexLen)
	}
}

func isTransientSnapshotRelPath(rel string) bool {
	return strings.HasPrefix(rel, ".tmp/") || rel == ".tmp" || strings.HasPrefix(rel, "worktrees/") || rel == "worktrees"
}

func normalizeTreeEntryMode(mode string) string {
	if mode == "120000" || mode == "160000" || mode == "100755" {
		return mode
	}
	return "100644"
}

func applyDirtyWorkspaceEntry(gitDir, rel string, entries map[string]string, oidHexLen int) {
	full := filepath.Join(gitDir, filepath.FromSlash(rel))
	info, err := os.Lstat(full)
	if err != nil {
		delete(entries, rel)
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		linkTarget, lErr := os.Readlink(full)
		if lErr != nil {
			linkTarget = ""
		}
		entries[rel] = "120000:" + computeGitBlobOID([]byte(linkTarget), oidHexLen)
		return
	}
	if !info.IsDir() {
		data, rErr := os.ReadFile(full)
		if rErr != nil {
			entries[rel] = "unreadable"
			return
		}
		mode := "100644"
		if info.Mode()&0o111 != 0 {
			mode = "100755"
		}
		entries[rel] = mode + ":" + computeGitBlobOID(data, oidHexLen)
	}
}

func computeGitBlobOID(data []byte, oidHexLen int) string {
	raw := append([]byte("blob "+strconv.Itoa(len(data))+"\x00"), data...)
	if oidHexLen == 64 {
		sum := sha256.Sum256(raw)
		return hex.EncodeToString(sum[:])
	}
	sum := sha1.Sum(raw)
	return hex.EncodeToString(sum[:])
}

func appendVerifyConfigDigest(ctx *vscope.VerifyContext, buf *strings.Builder) {
	if ctx == nil {
		return
	}
	cfgPath := vscope.HasLocalConfig(ctx.WorktreePath)
	if cfgPath == "" {
		cfgPath = vscope.HasLocalConfig(ctx.RepoRoot)
	}
	if cfgPath != "" {
		if data, err := os.ReadFile(cfgPath); err == nil {
			sum := sha256.Sum256(data)
			buf.WriteString("cfg:" + hex.EncodeToString(sum[:]) + "\n")
		}
	}
}

func loadToolchainReceipt(snapshotKey string) *ToolchainSuiteReceipt {
	if len(snapshotKey) != 64 {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(config.GetNomosVerifyCacheDir(), snapshotKey+".json"))
	if err != nil {
		return nil
	}
	var rec ToolchainSuiteReceipt
	if json.Unmarshal(data, &rec) != nil || rec.SnapshotSHA256 != snapshotKey {
		return nil
	}
	return &rec
}

func saveToolchainReceipt(snapshotKey string, rec *ToolchainSuiteReceipt) {
	if len(snapshotKey) != 64 || rec == nil || !rec.GoPassed {
		return
	}
	cacheDir := config.GetNomosVerifyCacheDir()
	data, err := json.Marshal(rec)
	if err == nil && os.MkdirAll(cacheDir, 0755) == nil && os.WriteFile(filepath.Join(cacheDir, snapshotKey+".json"), data, 0644) == nil {
		pruneVerifyReceiptCache(cacheDir)
	}
}

func pruneVerifyReceiptCache(cacheDir string) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) <= maxCachedReceipts {
		return
	}
	type timedFile struct {
		path    string
		modNano int64
	}
	var files []timedFile
	for _, e := range entries {
		if fi, iErr := e.Info(); !e.IsDir() && iErr == nil {
			files = append(files, timedFile{path: filepath.Join(cacheDir, e.Name()), modNano: fi.ModTime().UnixNano()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].modNano < files[j].modNano })
	for i := 0; i < len(files)-maxCachedReceipts; i++ {
		if rErr := os.Remove(files[i].path); rErr != nil {
			continue
		}
	}
}

func prepareGoCoverProfileRunPath(root string) string {
	tmpDir := filepath.Join(root, coverProfileDirName)
	if strings.TrimSpace(root) != "" && os.MkdirAll(tmpDir, 0755) == nil {
		if absRun, err := filepath.Abs(filepath.Join(tmpDir, coverProfileRunFileName)); err == nil {
			return absRun
		}
	}
	return ""
}

func cleanupRunCoverProfile(runProfilePath string) {
	if runProfilePath != "" && os.Remove(runProfilePath) != nil {
		return
	}
}

func persistGoCoverProfile(ctx *vscope.VerifyContext, root, runProfilePath string, pkgs []string) {
	if runProfilePath == "" || strings.TrimSpace(root) == "" {
		return
	}
	defer cleanupRunCoverProfile(runProfilePath)
	runBytes, err := os.ReadFile(runProfilePath)
	if err != nil || len(runBytes) == 0 {
		return
	}
	destPath := filepath.Join(root, coverProfileDirName, coverProfileFileName)
	if len(pkgs) != 1 || pkgs[0] != "./..." {
		if baseBytes := loadBaselineCoverProfileBytes(ctx, root, destPath); len(baseBytes) > 0 {
			runBytes = MergeGoCoverProfiles(baseBytes, runBytes)
		}
	}
	if os.MkdirAll(filepath.Dir(destPath), 0755) == nil {
		if wErr := os.WriteFile(destPath, runBytes, 0644); wErr != nil {
			return
		}
	}
}

func loadBaselineCoverProfileBytes(ctx *vscope.VerifyContext, root, destPath string) []byte {
	cands := []string{destPath}
	if ctx != nil && ctx.RepoRoot != "" && filepath.Clean(ctx.RepoRoot) != filepath.Clean(root) {
		cands = append(cands, filepath.Join(ctx.RepoRoot, coverProfileDirName, coverProfileFileName))
	}
	for _, p := range cands {
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			return data
		}
	}
	return nil
}

// MergeGoCoverProfiles overlays updated file block entries onto an existing Go coverprofile.
func MergeGoCoverProfiles(base, overlay []byte) []byte {
	overlayCov, baseCov := parseCoverProfileLines(string(overlay)), parseCoverProfileLines(string(base))
	modeLine := overlayCov.mode
	if modeLine == "" {
		modeLine = baseCov.mode
	}
	if modeLine == "" {
		modeLine = "mode: set"
	}
	var b strings.Builder
	b.WriteString(modeLine + "\n")
	for _, line := range baseCov.blocks {
		if fk := extractCoverLineFile(line); fk != "" && !overlayCov.files[fk] {
			b.WriteString(line + "\n")
		}
	}
	for _, line := range overlayCov.blocks {
		b.WriteString(line + "\n")
	}
	return []byte(b.String())
}

type parsedCoverProfile struct {
	mode   string
	blocks []string
	files  map[string]bool
}

func parseCoverProfileLines(raw string) parsedCoverProfile {
	res := parsedCoverProfile{files: make(map[string]bool)}
	for _, line := range NonEmptyLines(raw) {
		if strings.HasPrefix(line, coverProfileModePrefix) {
			res.mode = line
		} else if fk := extractCoverLineFile(line); fk != "" {
			res.blocks = append(res.blocks, line)
			res.files[fk] = true
		}
	}
	return res
}

func extractCoverLineFile(line string) string {
	if idx := strings.LastIndex(line, ":"); idx > 0 {
		return line[:idx]
	}
	return ""
}
