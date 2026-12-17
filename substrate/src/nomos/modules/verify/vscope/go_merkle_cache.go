// @intent software_physics_engine_spec.md #GoPackageMerkleCache
package vscope

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	goPkgMerkleSchema      = "nomos-go-pkg-merkle-v1"
	maxPkgMerkleCacheFiles = 512
)

var (
	goTestOkCoverageRe = regexp.MustCompile(`(?m)^ok\s+(\S+)\s+[^\n]*?coverage:\s+([0-9.]+)%`)
	goTestNoFilesLine  = regexp.MustCompile(`(?m)^\?\s+(\S+)\s+\[no test files\]`)
)

// PackageTestReceipt stores the verified per-package full test result keyed by transitive Merkle AST digest (#GoPackageMerkleCache).
type PackageTestReceipt struct {
	Pkg          string  `json:"pkg"`
	MerkleSHA    string  `json:"merkle_sha"`
	Passed       bool    `json:"passed"`
	CoveragePct  float64 `json:"coverage_pct"`
	TimestampUTC string  `json:"timestamp_utc"`
}

// GoMerklePlan splits target package patterns into uncached packages to execute and cached coverage results.
type GoMerklePlan struct {
	Digests         map[string]string
	UncachedPkgs    []string
	CachedCoverages []float64
	ModPath         string
}

type discoveredGoPkg struct {
	relSpec     string
	absDir      string
	importPath  string
	srcFiles    []string
	testFiles   []string
	internalDep []string
}

// ComputeGoPackageMerkleDigests computes deterministic bottom-up SHA-256 digests per Go package across toolchain version, go.mod/go.sum, package files, and transitive internal imports (#GoPackageMerkleCache).
func ComputeGoPackageMerkleDigests(targetDir string) (map[string]string, error) {
	_, digests, err := discoverAndHashGoPackages(targetDir)
	return digests, err
}

// ExpandAndSplitCachedGoPackages resolves concrete Go packages, checks Merkle receipts in cacheDir, and returns uncached packages plus cached coverages.
func ExpandAndSplitCachedGoPackages(targetDir, cacheDir string, pkgs []string) (GoMerklePlan, error) {
	discovered, digests, err := discoverAndHashGoPackages(targetDir)
	if err != nil || len(digests) == 0 {
		return GoMerklePlan{UncachedPkgs: pkgs}, err
	}
	expanded := expandGoPkgPatterns(discovered, pkgs)
	plan := GoMerklePlan{Digests: digests, ModPath: readGoModulePath(targetDir)}
	if strings.TrimSpace(cacheDir) == "" {
		plan.UncachedPkgs = expanded
		return plan, nil
	}
	for _, pkg := range expanded {
		sha := digests[pkg]
		if rec := LoadPackageMerkleReceipt(cacheDir, sha); sha != "" && rec != nil && rec.Passed && rec.Pkg == pkg {
			plan.CachedCoverages = append(plan.CachedCoverages, rec.CoveragePct)
			continue
		}
		plan.UncachedPkgs = append(plan.UncachedPkgs, pkg)
	}
	return plan, nil
}

// SavePassingGoPackageMerkleReceipts parses go test -cover output and persists full-run Merkle receipts per passing package.
func SavePassingGoPackageMerkleReceipts(cacheDir string, plan GoMerklePlan, testOut, timestampUTC string) {
	if strings.TrimSpace(cacheDir) == "" || len(plan.Digests) == 0 {
		return
	}
	covs := ParseGoTestPackageCoverages(testOut, plan.ModPath)
	for _, pkg := range plan.UncachedPkgs {
		cov, ok := covs[pkg]
		if !ok {
			continue
		}
		if sha := plan.Digests[pkg]; sha != "" {
			SavePackageMerkleReceipt(cacheDir, PackageTestReceipt{
				Pkg: pkg, MerkleSHA: sha, Passed: true, CoveragePct: cov, TimestampUTC: timestampUTC,
			})
		}
	}
}

// ParseGoTestPackageCoverages maps concrete relative package specs (`.` or `./sub`) to coverage percentages from go test -cover output.
func ParseGoTestPackageCoverages(output, modPath string) map[string]float64 {
	res := make(map[string]float64)
	for _, m := range goTestOkCoverageRe.FindAllStringSubmatch(output, -1) {
		if val, err := strconv.ParseFloat(m[2], 64); err == nil {
			if rel := importPathToRelPkg(m[1], modPath); rel != "" {
				res[rel] = val
			}
		}
	}
	for _, m := range goTestNoFilesLine.FindAllStringSubmatch(output, -1) {
		if rel := importPathToRelPkg(m[1], modPath); rel != "" {
			if _, exists := res[rel]; !exists {
				res[rel] = 0
			}
		}
	}
	return res
}

// CombineGoCoverageAverage averages newly executed coverages with cached Merkle package coverages.
func CombineGoCoverageAverage(cached []float64, freshAvg float64, freshCount int) float64 {
	total := len(cached) + freshCount
	if total == 0 {
		return freshAvg
	}
	sum := freshAvg * float64(freshCount)
	for _, c := range cached {
		sum += c
	}
	return sum / float64(total)
}

// LoadPackageMerkleReceipt loads a cached package Merkle receipt if valid.
func LoadPackageMerkleReceipt(cacheDir, merkleSHA string) *PackageTestReceipt {
	if len(merkleSHA) != 64 || strings.TrimSpace(cacheDir) == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(cacheDir, merkleSHA+".json"))
	if err != nil {
		return nil
	}
	var rec PackageTestReceipt
	if json.Unmarshal(data, &rec) != nil || rec.MerkleSHA != merkleSHA {
		return nil
	}
	return &rec
}

// SavePackageMerkleReceipt persists a package Merkle receipt under bounded LRU eviction.
func SavePackageMerkleReceipt(cacheDir string, rec PackageTestReceipt) {
	if len(rec.MerkleSHA) != 64 || !rec.Passed || strings.TrimSpace(cacheDir) == "" {
		return
	}
	if data, err := json.Marshal(rec); err == nil && os.MkdirAll(cacheDir, 0o755) == nil &&
		os.WriteFile(filepath.Join(cacheDir, rec.MerkleSHA+".json"), data, 0o644) == nil {
		PruneOldestCacheFiles(cacheDir, maxPkgMerkleCacheFiles)
	}
}

// PruneOldestCacheFiles evicts oldest cached JSON entries beyond maxEntries in cacheDir.
func PruneOldestCacheFiles(cacheDir string, maxEntries int) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil || maxEntries <= 0 || len(entries) <= maxEntries {
		return
	}
	type timedEntry struct {
		path    string
		modNano int64
	}
	var files []timedEntry
	for _, e := range entries {
		if fi, iErr := e.Info(); !e.IsDir() && iErr == nil {
			files = append(files, timedEntry{path: filepath.Join(cacheDir, e.Name()), modNano: fi.ModTime().UnixNano()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].modNano < files[j].modNano })
	for i := 0; i < len(files)-maxEntries; i++ {
		if rErr := os.Remove(files[i].path); rErr != nil {
			continue
		}
	}
}

func discoverAndHashGoPackages(targetDir string) (map[string]*discoveredGoPkg, map[string]string, error) {
	pkgs, err := scanDiscoveredGoPackages(targetDir, readGoModulePath(targetDir))
	if err != nil || len(pkgs) == 0 {
		return nil, nil, err
	}
	globalSeed := computeGoToolchainAndModSeed(targetDir)
	byImport := make(map[string]string, len(pkgs))
	for rel, p := range pkgs {
		if p.importPath != "" {
			byImport[p.importPath] = rel
		}
	}
	resolveInternalPackageDeps(pkgs, byImport)
	exportHashes := computeMemoizedExportHashes(pkgs, globalSeed)
	digests := make(map[string]string, len(pkgs))
	for rel, p := range pkgs {
		h := sha256.New()
		h.Write([]byte("full\x00" + exportHashes[rel] + "\x00"))
		hashSortedFileContents(h, p.absDir, p.testFiles)
		digests[rel] = hex.EncodeToString(h.Sum(nil))
	}
	return pkgs, digests, nil
}

func scanDiscoveredGoPackages(targetDir, modPath string) (map[string]*discoveredGoPkg, error) {
	pkgs := make(map[string]*discoveredGoPkg)
	err := filepath.WalkDir(targetDir, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			return skipNonPkgDir(targetDir, path, d.Name())
		}
		if strings.HasSuffix(d.Name(), ".go") {
			if ok, mErr := build.Default.MatchFile(filepath.Dir(path), d.Name()); mErr == nil && ok {
				recordDiscoveredGoFile(pkgs, targetDir, modPath, path, d.Name())
			}
		}
		return nil
	})
	for _, p := range pkgs {
		sort.Strings(p.srcFiles)
		sort.Strings(p.testFiles)
	}
	return pkgs, err
}

func skipNonPkgDir(targetDir, path, name string) error {
	if path == targetDir {
		return nil
	}
	if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
		return filepath.SkipDir
	}
	if workspace.IsIgnoredScanDir(name) || strings.EqualFold(name, "testdata") || FileExists(filepath.Join(path, "go.mod")) {
		return filepath.SkipDir
	}
	return nil
}
func recordDiscoveredGoFile(pkgs map[string]*discoveredGoPkg, targetDir, modPath, path, name string) {
	absDir := filepath.Dir(path)
	relSpec := relPkgSpec(targetDir, absDir)
	p, ok := pkgs[relSpec]
	if !ok {
		p = &discoveredGoPkg{relSpec: relSpec, absDir: absDir, importPath: joinModImport(modPath, relSpec)}
		pkgs[relSpec] = p
	}
	if strings.HasSuffix(name, "_test.go") {
		p.testFiles = append(p.testFiles, name)
	} else {
		p.srcFiles = append(p.srcFiles, name)
	}
}
func computeMemoizedExportHashes(pkgs map[string]*discoveredGoPkg, globalSeed string) map[string]string {
	memo, active := make(map[string]string, len(pkgs)), make(map[string]bool, len(pkgs))
	var compute func(rel string) string
	compute = func(rel string) string {
		if v, ok := memo[rel]; ok {
			return v
		}
		if active[rel] {
			return "cycle:" + rel
		}
		active[rel] = true
		p := pkgs[rel]
		h := sha256.New()
		h.Write([]byte(goPkgMerkleSchema + "\x00" + globalSeed + "\x00" + rel + "\x00"))
		hashSortedFileContents(h, p.absDir, p.srcFiles)
		for _, dep := range p.internalDep {
			h.Write([]byte("dep:" + dep + "=" + compute(dep) + "\x00"))
		}
		res := hex.EncodeToString(h.Sum(nil))
		memo[rel] = res
		delete(active, rel)
		return res
	}
	for rel := range pkgs {
		compute(rel)
	}
	return memo
}

func resolveInternalPackageDeps(pkgs map[string]*discoveredGoPkg, byImport map[string]string) {
	fset := token.NewFileSet()
	for _, p := range pkgs {
		seen := make(map[string]bool)
		for _, name := range append(append([]string(nil), p.srcFiles...), p.testFiles...) {
			node, err := parser.ParseFile(fset, filepath.Join(p.absDir, name), nil, parser.ImportsOnly)
			if err != nil || node == nil {
				continue
			}
			for _, imp := range node.Imports {
				if imp.Path == nil {
					continue
				}
				if depRel, ok := byImport[strings.Trim(imp.Path.Value, `"`)]; ok && depRel != p.relSpec {
					seen[depRel] = true
				}
			}
		}
		for dep := range seen {
			p.internalDep = append(p.internalDep, dep)
		}
		sort.Strings(p.internalDep)
	}
}

func computeGoToolchainAndModSeed(targetDir string) string {
	h := sha256.New()
	h.Write([]byte(runtime.Version() + "\x00"))
	for _, name := range []string{"go.mod", "go.sum"} {
		if data, err := os.ReadFile(filepath.Join(targetDir, name)); err == nil {
			h.Write([]byte(name + "\x00"))
			h.Write(data)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func hashSortedFileContents(h interface{ Write([]byte) (int, error) }, dir string, names []string) {
	for _, name := range names {
		h.Write([]byte("file:" + name + "\x00"))
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			h.Write(data)
		}
		h.Write([]byte{0})
	}
}

func readGoModulePath(targetDir string) string {
	data, err := os.ReadFile(filepath.Join(targetDir, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if fields := strings.Fields(strings.TrimSpace(line)); len(fields) >= 2 && fields[0] == "module" {
			return fields[1]
		}
	}
	return ""
}
func relPkgSpec(targetDir, absDir string) string {
	if rel, err := filepath.Rel(targetDir, absDir); err == nil && rel != "." && rel != "" {
		return "./" + filepath.ToSlash(rel)
	}
	return "."
}
func joinModImport(modPath, relSpec string) string {
	if modPath == "" || relSpec == "." {
		return modPath
	}
	return modPath + "/" + strings.TrimPrefix(relSpec, "./")
}
func importPathToRelPkg(impPath, modPath string) string {
	if modPath == "" {
		return impPath
	}
	if impPath == modPath {
		return "."
	}
	if rest, ok := strings.CutPrefix(impPath, modPath+"/"); ok {
		return "./" + rest
	}
	return ""
}
func expandGoPkgPatterns(pkgs map[string]*discoveredGoPkg, patterns []string) []string {
	matched := make(map[string]bool)
	for _, pat := range patterns {
		if pat == "./..." {
			for rel := range pkgs {
				matched[rel] = true
			}
		} else if pfx, ok := strings.CutSuffix(pat, "/..."); ok {
			for rel := range pkgs {
				if rel == pfx || strings.HasPrefix(rel, pfx+"/") {
					matched[rel] = true
				}
			}
		} else if _, ok := pkgs[pat]; ok {
			matched[pat] = true
		}
	}
	out := make([]string, 0, len(matched))
	for rel := range matched {
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}
