package inspectcmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/cli/tui"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/types"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify"
)

// Substrate anomaly classification and ring buffer constants.
const (
	AnomalyKindPanic          = "internal_panic"
	AnomalyKindSubstrateError = "substrate_error"
	anomalyKindGateSlow       = "gate_slow"
	anomalyKindGateThrash     = "gate_thrash"

	maxAnomalyRingEntries   = 32
	slowGateThresholdMicros = 5_000_000
	gateThrashStrikeFloor   = 4
)

// SubstrateAnomalyEvent records a scrubbed, local-only substrate anomaly or gate thrash event (#SubstrateAnomalyEvent).
type SubstrateAnomalyEvent struct {
	Timestamp      string `json:"timestamp"`
	NomosVersion   string `json:"nomos_version"`
	TaskKey        string `json:"task_key,omitempty"`
	Command        string `json:"command"`
	Kind           string `json:"kind"`
	Component      string `json:"component"`
	Summary        string `json:"summary"`
	Occurrences    int    `json:"occurrences"`
	DurationMillis int64  `json:"duration_ms,omitempty"`
	Surfaced       bool   `json:"surfaced,omitempty"`
}

type anomalyLedgerState struct {
	Events      []SubstrateAnomalyEvent   `json:"events"`
	GateStrikes map[string]map[string]int `json:"gate_strikes,omitempty"`
}

// RecordSubstrateAnomaly appends or coalesces a scrubbed substrate anomaly in the 0700 user cache ring buffer.
func RecordSubstrateAnomaly(repoRoot, taskKey, command, kind, component, summary string, durationMillis int64) {
	path := resolveAnomalyLedgerFilePath(repoRoot)
	if path == "" {
		return
	}
	st := loadAnomalyLedger(path)
	cleanTask := normalizeDiagnosticTaskKey(taskKey)
	cleanSummary := truncateRunes(SanitizeDiagnosticText(strings.TrimSpace(summary), repoRoot), 240)
	now := time.Now().UTC().Format(time.RFC3339)

	for i := len(st.Events) - 1; i >= 0; i-- {
		ev := &st.Events[i]
		if !ev.Surfaced && ev.TaskKey == cleanTask && ev.Kind == kind && ev.Component == component {
			ev.Timestamp = now
			ev.Occurrences++
			ev.DurationMillis = max(ev.DurationMillis, durationMillis)
			if cleanSummary != "" {
				ev.Summary = cleanSummary
			}
			saveAnomalyLedger(path, st)
			return
		}
	}
	st.Events = append(st.Events, SubstrateAnomalyEvent{
		Timestamp: now, NomosVersion: tui.ResolveAppVersion(), TaskKey: cleanTask,
		Command: strings.TrimSpace(command), Kind: kind, Component: strings.TrimSpace(component),
		Summary: cleanSummary, Occurrences: 1, DurationMillis: durationMillis,
	})
	if len(st.Events) > maxAnomalyRingEntries {
		st.Events = st.Events[len(st.Events)-maxAnomalyRingEntries:]
	}
	saveAnomalyLedger(path, st)
}

// RecordVerificationAnomalies captures internal pipeline errors, slow gates (>=5000ms), and >=4x gate thrash.
func RecordVerificationAnomalies(repoRoot, taskKey, command string, report *verify.PipelineReport, execErr error) {
	if execErr != nil {
		RecordSubstrateAnomaly(repoRoot, taskKey, command, AnomalyKindSubstrateError, "verify.Pipeline", execErr.Error(), 0)
		return
	}
	if report == nil {
		return
	}
	for _, res := range report.GateResults {
		if res != nil && res.DurationMicros >= slowGateThresholdMicros {
			ms := res.DurationMicros / 1000
			RecordSubstrateAnomaly(repoRoot, taskKey, command, anomalyKindGateSlow, res.GateName,
				fmt.Sprintf("gate evaluation took %dms", ms), ms)
		}
	}
	recordTaskGateThrash(repoRoot, taskKey, command, report)
}

func recordTaskGateThrash(repoRoot, taskKey, command string, report *verify.PipelineReport) {
	cleanTask := normalizeDiagnosticTaskKey(taskKey)
	path := resolveAnomalyLedgerFilePath(repoRoot)
	if cleanTask == "" || report == nil || path == "" {
		return
	}
	st := loadAnomalyLedger(path)
	if st.GateStrikes == nil {
		st.GateStrikes = make(map[string]map[string]int)
	}
	if report.Passed {
		saveAnomalyLedger(path, st)
		return
	}
	taskMap := st.GateStrikes[cleanTask]
	if taskMap == nil {
		taskMap = make(map[string]int)
		st.GateStrikes[cleanTask] = taskMap
	}
	var thrashed []string
	for _, res := range report.GateResults {
		if res != nil && !res.Passed && !res.Skipped {
			taskMap[res.GateName]++
			if taskMap[res.GateName] >= gateThrashStrikeFloor {
				thrashed = append(thrashed, res.GateName)
			}
		}
	}
	saveAnomalyLedger(path, st)
	for _, gateName := range thrashed {
		RecordSubstrateAnomaly(repoRoot, cleanTask, command, anomalyKindGateThrash, gateName,
			fmt.Sprintf("gate failed %d times during active task", taskMap[gateName]), 0)
	}
}

// LoadRecentAnomalies returns recorded local substrate anomalies for repoRoot in chronological order.
func LoadRecentAnomalies(repoRoot string) []SubstrateAnomalyEvent {
	path := resolveAnomalyLedgerFilePath(repoRoot)
	if path == "" {
		return nil
	}
	st := loadAnomalyLedger(path)
	out := make([]SubstrateAnomalyEvent, len(st.Events))
	copy(out, st.Events)
	return out
}

// ClearSubstrateAnomalies removes recorded anomaly entries for repoRoot.
func ClearSubstrateAnomalies(repoRoot string) error {
	path := resolveAnomalyLedgerFilePath(repoRoot)
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// RenderTaskSyncAnomalyAlert prints a deterministic warning during 'nomos task sync' when unsurfaced anomalies occurred.
func RenderTaskSyncAnomalyAlert(out io.Writer, repoRoot, taskKey string) {
	path := resolveAnomalyLedgerFilePath(repoRoot)
	if path == "" || out == nil {
		return
	}
	st := loadAnomalyLedger(path)
	cleanTask := normalizeDiagnosticTaskKey(taskKey)
	matchedCount := 0
	kindSet := make(map[string]bool)
	var kinds []string
	for i := range st.Events {
		ev := &st.Events[i]
		if !ev.Surfaced && (ev.TaskKey == cleanTask || ev.TaskKey == "") {
			matchedCount++
			ev.Surfaced = true
			if !kindSet[ev.Kind] {
				kindSet[ev.Kind] = true
				kinds = append(kinds, ev.Kind)
			}
		}
	}
	if st.GateStrikes != nil && cleanTask != "" {
		delete(st.GateStrikes, cleanTask)
	}
	if matchedCount == 0 {
		return
	}
	saveAnomalyLedger(path, st)
	fmt.Fprintf(out, "⚠️  %s %d anomaly event(s) recorded during %s (%s)\n    %s\n",
		tui.UiWarnStyle.Render("Substrate Diagnostics:"), matchedCount, tui.StyleTaskKey(cleanTask), strings.Join(kinds, ", "),
		tui.UiMutedStyle.Render("Inspect & export a scrubbed offline report: nomos issue \"Anomaly during "+cleanTask+"\""))
}

func resolveAnomalyLedgerFilePath(repoRoot string) string {
	dir := resolveDiagnosticsCacheDir()
	if dir == "" {
		return ""
	}
	seed := strings.TrimSpace(repoRoot)
	if seed == "" || seed == "." {
		if cwd, err := os.Getwd(); err == nil {
			seed = cwd
		}
	}
	if abs, err := filepath.Abs(seed); err == nil {
		seed = filepath.ToSlash(abs)
	}
	sum := sha256.Sum256([]byte(seed))
	return filepath.Join(dir, fmt.Sprintf("anomalies-%s.json", hex.EncodeToString(sum[:8])))
}

func resolveDiagnosticsCacheDir() string {
	baseDir := strings.TrimSpace(os.Getenv("NOMOS_DIAGNOSTICS_CACHE_DIR"))
	if baseDir == "" {
		baseDir = strings.TrimSpace(os.Getenv("XDG_CACHE_HOME"))
		if baseDir == "" {
			if uDir, err := os.UserCacheDir(); err == nil && uDir != "" {
				baseDir = uDir
			} else {
				baseDir = filepath.Join(os.TempDir(), fmt.Sprintf("nomos-cache-%d", os.Getuid()))
			}
		}
		baseDir = filepath.Join(baseDir, "nomos", "diagnostics")
	}
	if mkErr := os.MkdirAll(baseDir, 0700); mkErr != nil {
		return ""
	}
	if fi, statErr := os.Lstat(baseDir); statErr != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return ""
	}
	return baseDir
}

func loadAnomalyLedger(path string) anomalyLedgerState {
	var st anomalyLedgerState
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return st
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &st) != nil {
		return anomalyLedgerState{}
	}
	return st
}

func saveAnomalyLedger(path string, st anomalyLedgerState) {
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return
	}
	if data, err := json.Marshal(st); err == nil {
		if wErr := os.WriteFile(path, data, 0600); wErr != nil {
			return
		}
	}
}

func normalizeDiagnosticTaskKey(taskKey string) string {
	clean := strings.ToUpper(strings.TrimSpace(taskKey))
	if strings.HasPrefix(clean, "INT-") || strings.HasPrefix(clean, "SUB-") {
		return clean
	}
	return ""
}

func truncateRunes(s string, maxLen int) string {
	if runes := []rune(s); len(runes) > maxLen {
		return string(runes[:maxLen]) + "..."
	}
	return s
}

// ValidateSyncWalkthroughFlags enforces mutually exclusive -F/--file vs -m/--message walkthrough inputs.
// @intent task_lifecycle_cli_spec.md
func ValidateSyncWalkthroughFlags(key, walkthroughPath, inlineSummary string) error {
	hasFile := strings.TrimSpace(walkthroughPath) != ""
	hasMsg := strings.TrimSpace(inlineSummary) != ""
	if hasFile && hasMsg {
		return types.NewNomosError(types.ErrCodeValidationFailed, "-F / --file and -m / --message are mutually exclusive").
			WithRemedy(fmt.Sprintf("pass either 'nomos task sync %s -m \"<summary>\"' or 'nomos task sync %s -F .tmp/walkthrough-%s.md'", key, key, key))
	}
	if !hasFile && !hasMsg {
		return types.NewNomosError(types.ErrCodeValidationFailed, "walkthrough summary is mandatory (-m \"<summary>\" or -F <file>)").
			WithRemedy(fmt.Sprintf("run 'nomos task sync %s -m \"<summary>\"' (1-turn fast sync) or 'nomos task sync %s -F .tmp/walkthrough-%s.md'", key, key, key))
	}
	return nil
}

// SanitizeAndValidateWalkthrough normalizes workspace paths, scrubs host directories, and rejects live credentials or prohibited packages.
// @intent intent.md task_lifecycle_cli_spec.md #ReleaseNotePayload
func SanitizeAndValidateWalkthrough(repoRoot, wtPath, raw string, touchedFiles []string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	if secretKind := detectRawCredentialInWalkthrough(raw); secretKind != "" {
		return "", types.NewNomosError(types.ErrCodeBoundary, "walkthrough contains raw credential material (%s)", secretKind).
			WithRemedy("remove all tokens, API keys, and private keys from the walkthrough file before running 'nomos task sync'")
	}
	scrubbed := NormalizeAndScrubWalkthrough(repoRoot, wtPath, raw)
	if err := checkWalkthroughProhibitedPackages(repoRoot, scrubbed, touchedFiles); err != nil {
		return "", err
	}
	return scrubbed, nil
}

// NormalizeAndScrubWalkthrough normalizes workspace paths and scrubs host user directories and secrets.
func NormalizeAndScrubWalkthrough(repoRoot, wtPath, raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	out := stripWorkspacePrefixVariants(stripWorkspacePrefixVariants(raw, wtPath), repoRoot)
	dashReplacer := strings.NewReplacer(" \u2014 ", " - ", "\u2014", " - ", " \u2013 ", " - ", "\u2013", "-")
	return SanitizeDiagnosticText(dashReplacer.Replace(out), repoRoot)
}

func detectRawCredentialInWalkthrough(raw string) string {
	switch {
	case pemBlockRe.MatchString(raw) || pemHeaderRe.MatchString(raw):
		return "PEM private key"
	case ghTokenRe.MatchString(raw):
		return "GitHub personal access token"
	case cloudKeyRe.MatchString(raw):
		return "cloud API key"
	default:
		return ""
	}
}

func stripWorkspacePrefixVariants(text, rootPath string) string {
	clean := strings.TrimSpace(rootPath)
	if clean == "" || clean == "." || clean == "/" {
		return text
	}
	abs := clean
	if resolved, err := filepath.Abs(clean); err == nil && resolved != "" {
		abs = resolved
	}
	slash := strings.TrimRight(filepath.ToSlash(abs), "/")
	if slash == "" {
		return text
	}
	out := strings.ReplaceAll(text, "file://"+slash+"/", "")
	out = strings.ReplaceAll(out, "file://"+slash, "")
	out = strings.ReplaceAll(out, slash+"/", "")
	return strings.ReplaceAll(out, slash, ".")
}

func checkWalkthroughProhibitedPackages(repoRoot, scrubbed string, touchedFiles []string) error {
	if strings.TrimSpace(repoRoot) == "" {
		return nil
	}
	cfg, err := config.LoadConfig(repoRoot)
	if err != nil || cfg == nil || !cfg.Governance.Boundary.Enforce {
		return nil
	}
	for _, pkg := range cfg.Governance.Boundary.ProhibitedPackages {
		trimmed := strings.TrimSpace(pkg)
		if trimmed != "" && strings.Contains(scrubbed, trimmed) && !touchedFilesJustifyToken(touchedFiles, trimmed) {
			return types.NewNomosError(types.ErrCodeBoundary, "walkthrough references prohibited boundary package %q (Law 7)", trimmed).
				WithRemedy("remove prohibited internal package references from the walkthrough summary before running 'nomos task sync'")
		}
	}
	return nil
}

func touchedFilesJustifyToken(touchedFiles []string, token string) bool {
	for _, rel := range touchedFiles {
		if cleanRel := filepath.Clean(rel); !strings.HasPrefix(cleanRel, "..") && strings.Contains(filepath.ToSlash(cleanRel), token) {
			return true
		}
	}
	return false
}
