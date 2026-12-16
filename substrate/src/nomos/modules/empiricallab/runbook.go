// Package empiricallab provides zero-LLM single-repository deterministic lab verifiers
// for executable Markdown runbooks and Pareto performance/cost autotuning ratchets.
// @intent task_lifecycle_cli_spec.md
package empiricallab

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// RunbookVerifySchemaVersion identifies Open-Core executable runbook verification receipts.
const RunbookVerifySchemaVersion = "nomos.empiricallab.runbook/v1"

const (
	maxRunbookOutputBytes = 4096
	maxRunnableBlocks     = 64
)

// RunnableBlock holds one tagged executable shell block extracted from a Markdown runbook.
type RunnableBlock struct {
	Index    int    `json:"index"`
	Line     int    `json:"line"`
	Language string `json:"language"`
	Command  string `json:"command"`
}

// RunbookCommandOutcome records the isolated execution result of one RunnableBlock.
type RunbookCommandOutcome struct {
	Block    RunnableBlock `json:"block"`
	ExitCode int           `json:"exit_code"`
	Passed   bool          `json:"passed"`
	Output   string        `json:"output,omitempty"`
}

// RunbookDriftFinding records a missing or escaped repo-relative file citation in Markdown.
type RunbookDriftFinding struct {
	Line      int    `json:"line"`
	CitedPath string `json:"cited_path"`
	DriftCode string `json:"drift_code"`
}

// RunbookVerifyReport summarizes runnable block outcomes and drifted reference checks.
type RunbookVerifyReport struct {
	SchemaVersion string                  `json:"schema_version"`
	DocPath       string                  `json:"doc_path"`
	BlocksTotal   int                     `json:"blocks_total"`
	BlocksPassed  int                     `json:"blocks_passed"`
	Outcomes      []RunbookCommandOutcome `json:"outcomes,omitempty"`
	DriftFindings []RunbookDriftFinding   `json:"drift_findings,omitempty"`
	Passed        bool                    `json:"passed"`
	ReceiptDigest string                  `json:"receipt_digest"`
}

// CommandRunner executes one shell snippet inside an isolated temporary directory.
type CommandRunner func(ctx context.Context, workDir, script string) (int, string, error)

var backtickPathRe = regexp.MustCompile("`((?:intent|substrate|docs|scripts|pkg|cmd|cli|src|internal)/[A-Za-z0-9_./-]+\\.[A-Za-z0-9]+)`")

// ExtractRunnableBlocks parses fenced blocks whose info string specifies sh/bash/shell
// alongside a runnable or verify execution tag, skipping passive documentation snippets.
func ExtractRunnableBlocks(markdown string) []RunnableBlock {
	lines := strings.Split(markdown, "\n")
	var blocks []RunnableBlock
	inFence, isRunnable := false, false
	lang, startLine := "", 0
	var buf []string

	for idx, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if !inFence {
			if strings.HasPrefix(trimmed, "```") {
				inFence = true
				lang, isRunnable = parseRunnableFenceHeader(strings.TrimPrefix(trimmed, "```"))
				startLine = idx + 1
				buf = nil
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			if isRunnable && len(blocks) < maxRunnableBlocks {
				if cmdText := strings.TrimSpace(strings.Join(buf, "\n")); cmdText != "" {
					blocks = append(blocks, RunnableBlock{
						Index: len(blocks) + 1, Line: startLine, Language: lang, Command: cmdText,
					})
				}
			}
			inFence, isRunnable = false, false
			continue
		}
		buf = append(buf, raw)
	}
	return blocks
}

func parseRunnableFenceHeader(header string) (string, bool) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(header)))
	if len(fields) < 2 {
		return "", false
	}
	lang := fields[0]
	if lang != "sh" && lang != "bash" && lang != "shell" {
		return "", false
	}
	for _, tok := range fields[1:] {
		if tok == "runnable" || tok == "verify" {
			return lang, true
		}
	}
	return "", false
}

// CheckRunbookDrift audits backtick-quoted repository file citations against repoRoot.
func CheckRunbookDrift(repoRoot, markdown string) []RunbookDriftFinding {
	existing, err := indexRepoFiles(repoRoot)
	if err != nil {
		return nil
	}
	var findings []RunbookDriftFinding
	lines := strings.Split(markdown, "\n")
	for idx, line := range lines {
		matches := backtickPathRe.FindAllStringSubmatch(line, -1)
		for _, m := range matches {
			if len(m) < 2 {
				continue
			}
			cited := m[1]
			cleaned := filepath.ToSlash(filepath.Clean(cited))
			if cleaned == "." || strings.HasPrefix(cleaned, "..") || strings.HasPrefix(cleaned, "/") || !existing[cleaned] {
				findings = append(findings, RunbookDriftFinding{
					Line: idx + 1, CitedPath: cited, DriftCode: "ERR_DRIFTED_REFERENCE",
				})
			}
		}
	}
	return findings
}

func indexRepoFiles(repoRoot string) (map[string]bool, error) {
	absRoot, err := filepath.Abs(strings.TrimSpace(repoRoot))
	if err != nil {
		return nil, err
	}
	files := make(map[string]bool)
	walkErr := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "worktrees" {
				return filepath.SkipDir
			}
			return nil
		}
		if rel, rErr := filepath.Rel(absRoot, path); rErr == nil {
			files[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	return files, walkErr
}

// DefaultTempDirRunner executes a shell snippet in workDir with fail-fast flags (`sh -eu -c`).
func DefaultTempDirRunner(ctx context.Context, workDir, script string) (int, string, error) {
	cmd := exec.CommandContext(ctx, "sh", "-eu", "-c", script)
	cmd.Dir = workDir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
		}
	}
	outText := strings.TrimSpace(out.String())
	if len(outText) > maxRunbookOutputBytes {
		outText = outText[:maxRunbookOutputBytes]
	}
	return exitCode, outText, nil
}

// VerifyExecutableRunbook executes tagged runnable blocks inside an isolated temp directory
// and fails closed on non-zero exit codes or drifted repository file citations.
func VerifyExecutableRunbook(
	ctx context.Context,
	repoRoot, docPath string,
	runner CommandRunner,
) (*RunbookVerifyReport, error) {
	raw, relDoc, err := readConfinedRunbook(repoRoot, docPath)
	if err != nil {
		return nil, err
	}
	if runner == nil {
		runner = DefaultTempDirRunner
	}
	md := string(raw)
	blocks := ExtractRunnableBlocks(md)
	driftFindings := CheckRunbookDrift(repoRoot, md)

	tempDir, err := os.MkdirTemp("", "nomos-runbook-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if rmErr := os.RemoveAll(tempDir); rmErr != nil && err == nil {
			err = rmErr
		}
	}()

	outcomes, passedCount := executeRunbookBlocks(ctx, tempDir, blocks, runner)
	rep := &RunbookVerifyReport{
		SchemaVersion: RunbookVerifySchemaVersion,
		DocPath:       relDoc,
		BlocksTotal:   len(blocks),
		BlocksPassed:  passedCount,
		Outcomes:      outcomes,
		DriftFindings: driftFindings,
		Passed:        passedCount == len(blocks) && len(driftFindings) == 0,
	}
	rep.ReceiptDigest = computeCanonicalSHA256(rep)
	return rep, nil
}

func readConfinedRunbook(repoRoot, docPath string) ([]byte, string, error) {
	cleanRoot := strings.TrimSpace(repoRoot)
	cleanDoc := strings.TrimSpace(docPath)
	if cleanRoot == "" || cleanDoc == "" {
		return nil, "", errors.New("repoRoot and docPath are required")
	}
	absRoot, err := canonicalizeConfinementPath(cleanRoot)
	if err != nil {
		return nil, "", err
	}
	target := cleanDoc
	if !filepath.IsAbs(target) {
		target = filepath.Join(absRoot, target)
	}
	absDoc, err := canonicalizeConfinementPath(target)
	if err != nil {
		return nil, "", err
	}
	rel, err := filepath.Rel(absRoot, absDoc)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, "", errors.New("docPath escapes repoRoot")
	}
	raw, err := os.ReadFile(absDoc)
	if err != nil {
		return nil, "", err
	}
	return raw, filepath.ToSlash(rel), nil
}

// canonicalizeConfinementPath resolves absolute paths, symlinks (e.g. macOS /var -> /private/var),
// and Windows 8.3 short paths so repo confinement checks compare canonical filesystem roots.
func canonicalizeConfinementPath(raw string) (string, error) {
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	resolved, eErr := filepath.EvalSymlinks(abs)
	if eErr == nil {
		return resolved, nil
	}
	if !os.IsNotExist(eErr) {
		return "", eErr
	}
	parentResolved, pErr := filepath.EvalSymlinks(filepath.Dir(abs))
	if pErr == nil {
		return filepath.Join(parentResolved, filepath.Base(abs)), nil
	}
	return abs, nil
}

func executeRunbookBlocks(
	ctx context.Context,
	tempDir string,
	blocks []RunnableBlock,
	runner CommandRunner,
) ([]RunbookCommandOutcome, int) {
	outcomes := make([]RunbookCommandOutcome, 0, len(blocks))
	passedCount := 0
	for _, blk := range blocks {
		exitCode, out, runErr := runner(ctx, tempDir, blk.Command)
		ok := runErr == nil && exitCode == 0
		if ok {
			passedCount++
		}
		if runErr != nil && out == "" {
			out = runErr.Error()
		}
		outcomes = append(outcomes, RunbookCommandOutcome{
			Block: blk, ExitCode: exitCode, Passed: ok, Output: out,
		})
	}
	return outcomes, passedCount
}

func computeCanonicalSHA256(payload any) string {
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
