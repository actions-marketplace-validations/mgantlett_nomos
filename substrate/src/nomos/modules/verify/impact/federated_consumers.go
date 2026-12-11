// @intent software_physics_engine_spec.md #FederatedConsumerSignal
package impact

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	federatedScanDeadline       = 2 * time.Second
	maxFederatedFileBytes       = 512 * 1024
	maxFederatedConsumerSignals = 25
)

// FederatedConsumerSignal identifies a sibling consumer repository reference to a modified exported template, script, or Go package (#FederatedConsumerSignal).
type FederatedConsumerSignal struct {
	ConsumerRepo    string `json:"consumer_repo"`
	ConsumerFile    string `json:"consumer_file"`
	ReferencedToken string `json:"referenced_token"`
	SourceFile      string `json:"source_file"`
	Summary         string `json:"summary"`
}

// DetectFederatedConsumerImpacts scans registered sibling consumer repositories under a bounded 2s deadline for references to modified templates, scripts, or Go packages (#FederatedConsumerSignal).
func DetectFederatedConsumerImpacts(worktreeDir string, modifiedFiles []string) []FederatedConsumerSignal {
	consumers := resolveFederatedConsumerDirs(worktreeDir)
	if len(consumers) == 0 || len(modifiedFiles) == 0 {
		return nil
	}
	tokens := collectFederatedMatchTokens(worktreeDir, modifiedFiles)
	if len(tokens) == 0 {
		return nil
	}
	scanCtx, cancel := context.WithTimeout(context.Background(), federatedScanDeadline)
	defer cancel()

	var signals []FederatedConsumerSignal
	for _, consumerDir := range consumers {
		if scanCtx.Err() != nil {
			break
		}
		signals = append(signals, scanConsumerRepoForTokens(scanCtx, consumerDir, tokens)...)
	}
	sort.Slice(signals, func(i, j int) bool {
		if signals[i].ConsumerRepo != signals[j].ConsumerRepo {
			return signals[i].ConsumerRepo < signals[j].ConsumerRepo
		}
		if signals[i].ConsumerFile != signals[j].ConsumerFile {
			return signals[i].ConsumerFile < signals[j].ConsumerFile
		}
		return signals[i].ReferencedToken < signals[j].ReferencedToken
	})
	if len(signals) > maxFederatedConsumerSignals {
		return signals[:maxFederatedConsumerSignals]
	}
	return signals
}

func resolveFederatedConsumerDirs(worktreeDir string) []string {
	var raw []string
	if cfg, err := config.LoadConfig(worktreeDir); err == nil && cfg != nil {
		raw = append(raw, cfg.Governance.QualityGates.FederatedConsumers...)
	}
	if env := strings.TrimSpace(os.Getenv("NOMOS_FEDERATED_CONSUMERS")); env != "" {
		raw = append(raw, strings.Split(env, ",")...)
	}
	seen, dirs := make(map[string]bool), make([]string, 0, len(raw))
	for _, entry := range raw {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		cand := filepath.Clean(trimmed)
		if !filepath.IsAbs(cand) {
			cand = filepath.Clean(filepath.Join(worktreeDir, cand))
		}
		if info, err := os.Stat(cand); err == nil && info.IsDir() && !seen[cand] {
			seen[cand] = true
			dirs = append(dirs, cand)
		}
	}
	sort.Strings(dirs)
	return dirs
}

func collectFederatedMatchTokens(worktreeDir string, modifiedFiles []string) map[string]string {
	tokens := make(map[string]string)
	for _, rawRel := range modifiedFiles {
		rel := filepath.ToSlash(strings.TrimSpace(rawRel))
		if rel == "" || IsTestSourceFile(rel) || isDocumentationFile(rel) {
			continue
		}
		addFederatedTokensForPath(worktreeDir, rel, tokens)
	}
	if out, err := workspace.SafeGitCommand(worktreeDir, "diff", "--name-only", "--diff-filter=DR", "HEAD").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if rel := filepath.ToSlash(strings.TrimSpace(line)); rel != "" {
				addFederatedTokensForPath(worktreeDir, rel, tokens)
			}
		}
	}
	return tokens
}

func addFederatedTokensForPath(worktreeDir, rel string, tokens map[string]string) {
	base := filepath.Base(rel)
	if strings.HasSuffix(base, ".tmpl") || strings.HasSuffix(base, ".sh") || strings.Contains(rel, "/templates/") {
		if len(base) >= 5 {
			tokens[base] = rel
		}
	}
	if strings.HasSuffix(rel, ".go") {
		if imp := resolveExactGoImportPath(worktreeDir, filepath.ToSlash(filepath.Dir(rel))); imp != "" {
			tokens[imp] = rel
		}
	}
}

func scanConsumerRepoForTokens(ctx context.Context, consumerDir string, tokens map[string]string) []FederatedConsumerSignal {
	tokenStrs := sortedTokenKeys(tokens)
	repoLabel := filepath.Base(consumerDir)
	var out []FederatedConsumerSignal
	wErr := filepath.WalkDir(consumerDir, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil || len(out) >= maxFederatedConsumerSignals {
			return fs.SkipAll
		}
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if path != consumerDir && IsSkippableSecurityDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		out = appendConsumerFileSignals(consumerDir, repoLabel, path, d, tokenStrs, tokens, out)
		return nil
	})
	if wErr != nil {
		return out
	}
	return out
}

func sortedTokenKeys(tokens map[string]string) []string {
	keys := make([]string, 0, len(tokens))
	for tok := range tokens {
		keys = append(keys, tok)
	}
	sort.Strings(keys)
	return keys
}

func appendConsumerFileSignals(consumerDir, repoLabel, path string, d fs.DirEntry, tokenStrs []string, tokens map[string]string, out []FederatedConsumerSignal) []FederatedConsumerSignal {
	if !isFederatedConsumerScannableFile(d.Name()) {
		return out
	}
	info, iErr := d.Info()
	if iErr != nil || info.Size() > maxFederatedFileBytes || (info.Mode()&os.ModeSymlink != 0) {
		return out
	}
	data, rErr := os.ReadFile(path)
	if rErr != nil || len(data) == 0 {
		return out
	}
	relConsumer := relativeSlashOrFull(consumerDir, path)
	for _, tok := range tokenStrs {
		if len(out) >= maxFederatedConsumerSignals {
			break
		}
		if bytes.Contains(data, []byte(tok)) {
			out = append(out, FederatedConsumerSignal{
				ConsumerRepo: repoLabel, ConsumerFile: relConsumer,
				ReferencedToken: tok, SourceFile: tokens[tok],
				Summary: "consumer references " + tok,
			})
		}
	}
	return out
}

func relativeSlashOrFull(baseDir, path string) string {
	if rel, err := filepath.Rel(baseDir, path); err == nil {
		return filepath.ToSlash(rel)
	}
	return path
}

func isFederatedConsumerScannableFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == ".yml" || ext == ".yaml" || ext == ".json" || ext == ".sh" || ext == ".md" || ext == ".tmpl" {
		return true
	}
	return workspace.LanguageByExt(ext) != ""
}
