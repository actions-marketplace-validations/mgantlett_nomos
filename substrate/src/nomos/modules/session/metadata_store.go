// @intent software_physics_engine_spec.md
package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
)

// SessionMetadata represents persistent, operator-assigned metadata stored in NOMOS_HOME (#SessionMetadata).
type SessionMetadata struct {
	ID        string    `json:"id"`
	Name      string    `json:"name,omitempty"`
	Pinned    bool      `json:"pinned,omitempty"`
	Archived  bool      `json:"archived,omitempty"`
	TaskKey   string    `json:"task_key,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SessionMetadataPatch describes an incremental update to Nomos-owned session metadata.
type SessionMetadataPatch struct {
	Name     *string `json:"name,omitempty"`
	Pinned   *bool   `json:"pinned,omitempty"`
	Archived *bool   `json:"archived,omitempty"`
	TaskKey  *string `json:"task_key,omitempty"`
}

// SessionMetaFileName defines the legacy read-only fallback filename for local session metadata.
const SessionMetaFileName = "session_meta.json"

// GetNomosSessionsDir returns the canonical Nomos-owned sessions root under NOMOS_HOME or XDG cache when HOME is uninitialized.
func GetNomosSessionsDir() string {
	if explicit := strings.TrimSpace(os.Getenv("NOMOS_HOME")); explicit != "" {
		return filepath.Join(explicit, "sessions")
	}
	nomosHome := config.GetNomosHome()
	if isDirPath(nomosHome) {
		return filepath.Join(nomosHome, "sessions")
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdg != "" {
		return filepath.Join(xdg, "nomos", "sessions")
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, "nomos", "sessions")
	}
	return filepath.Join(os.TempDir(), "nomos-sessions")
}

func resolveSessionMetaDir(rootOverride string) string {
	if trimmed := strings.TrimSpace(rootOverride); trimmed != "" {
		if isDirPath(filepath.Join(trimmed, "ledger")) || isDirPath(filepath.Join(trimmed, "meta")) {
			return filepath.Join(trimmed, "meta")
		}
	}
	return filepath.Join(GetNomosSessionsDir(), "meta")
}

func resolveSessionLedgerDir(rootOverride string) string {
	if trimmed := strings.TrimSpace(rootOverride); trimmed != "" {
		cand := filepath.Join(trimmed, "ledger")
		if isDirPath(cand) {
			return cand
		}
		return ""
	}
	return filepath.Join(GetNomosSessionsDir(), "ledger")
}

var safeSessionKeyRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`)

func sanitizeSessionKey(sessionID string) string {
	trimmed := strings.TrimSpace(sessionID)
	if trimmed == "" {
		return ""
	}
	if safeSessionKeyRe.MatchString(trimmed) && !strings.Contains(trimmed, "..") {
		return trimmed
	}
	sum := sha256.Sum256([]byte(trimmed))
	return "sid-" + hex.EncodeToString(sum[:12])
}

func sessionMetaPath(metaDir, sessionID string) string {
	key := sanitizeSessionKey(sessionID)
	if metaDir == "" || key == "" {
		return ""
	}
	return filepath.Join(metaDir, key+".json")
}

// ReadSessionMetadata loads Nomos-owned metadata for sessionID from NOMOS_HOME.
func ReadSessionMetadata(sessionID string) SessionMetadata {
	return readSessionMetadataFromDir(resolveSessionMetaDir(""), sessionID)
}

func readSessionMetadataFromDir(metaDir, sessionID string) SessionMetadata {
	path := sessionMetaPath(metaDir, sessionID)
	if path == "" {
		return SessionMetadata{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return SessionMetadata{}
	}
	var meta SessionMetadata
	if json.Unmarshal(data, &meta) != nil {
		return SessionMetadata{}
	}
	return meta
}

func applyMetadataOverlay(sess *AgentSession, meta SessionMetadata) {
	if sess == nil || meta.ID == "" {
		return
	}
	if strings.TrimSpace(meta.Name) != "" {
		sess.Name = strings.TrimSpace(meta.Name)
	}
	sess.Pinned = meta.Pinned
	sess.Archived = meta.Archived
	if bound := strings.TrimSpace(meta.TaskKey); bound != "" {
		sess.TaskKey = bound
		sess.TaskKeys = prependUniqueTaskKey(bound, sess.TaskKeys)
	}
}

func prependUniqueTaskKey(primary string, rest []string) []string {
	out := []string{primary}
	for _, k := range rest {
		if k != "" && k != primary {
			out = append(out, k)
		}
	}
	return out
}

func writeNomosSessionMetadata(metaDir, sessionID string, patch SessionMetadataPatch) (*SessionMetadata, error) {
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return nil, fmt.Errorf("session ID is required")
	}
	if err := os.MkdirAll(metaDir, 0o755); err != nil {
		return nil, fmt.Errorf("failed creating session metadata directory: %w", err)
	}
	meta := readSessionMetadataFromDir(metaDir, trimmedID)
	meta.ID = trimmedID
	applyMetadataPatchFields(&meta, patch)
	meta.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed marshaling session metadata: %w", err)
	}
	targetPath := sessionMetaPath(metaDir, trimmedID)
	tmpPath := targetPath + ".tmp"
	if wErr := os.WriteFile(tmpPath, data, 0o600); wErr != nil {
		return nil, fmt.Errorf("failed writing session metadata: %w", wErr)
	}
	if rErr := os.Rename(tmpPath, targetPath); rErr != nil {
		return nil, fmt.Errorf("failed committing session metadata: %w", rErr)
	}
	return &meta, nil
}

func applyMetadataPatchFields(meta *SessionMetadata, patch SessionMetadataPatch) {
	if patch.Name != nil {
		meta.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Pinned != nil {
		meta.Pinned = *patch.Pinned
	}
	if patch.Archived != nil {
		meta.Archived = *patch.Archived
	}
	if patch.TaskKey != nil {
		meta.TaskKey = strings.TrimSpace(*patch.TaskKey)
	}
}

// SaveSessionMetadata resolves sessionID across ledger and providers, writing metadata strictly under NOMOS_HOME.
func SaveSessionMetadata(rootOverride, sessionID string, patch SessionMetadataPatch) (*SessionMetadata, error) {
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return nil, fmt.Errorf("session ID is required")
	}
	resolvedID := resolveCanonicalSessionID(rootOverride, trimmedID)
	if resolvedID == "" {
		return nil, fmt.Errorf("session %q not found across active ledger or Tier 1 agent providers", sessionID)
	}
	return writeNomosSessionMetadata(resolveSessionMetaDir(rootOverride), resolvedID, patch)
}

func resolveCanonicalSessionID(rootOverride, sessionID string) string {
	if ledgerID := matchLedgerSessionID(resolveSessionLedgerDir(rootOverride), sessionID); ledgerID != "" {
		return ledgerID
	}
	for _, p := range DefaultProviders(rootOverride) {
		if matchedID := resolveProviderSessionID(p, sessionID); matchedID != "" {
			return matchedID
		}
	}
	if rootOverride == "" && len(sessionID) >= 6 {
		return sessionID
	}
	return ""
}

func resolveProviderSessionID(p SessionProvider, sessionID string) string {
	if agy, ok := p.(*ProviderAGYIDE); ok {
		if _, fullID, err := resolveBrainSessionAcrossRoots(agy.ResolveRoots(), sessionID); err == nil {
			return fullID
		}
	}
	if agyCLI, ok := p.(*ProviderAGYCLI); ok {
		if _, fullID, err := resolveBrainSessionAcrossRoots(agyCLI.roots(), sessionID); err == nil {
			return fullID
		}
	}
	sessions, err := p.Discover("", nil)
	if err != nil {
		return ""
	}
	lower := strings.ToLower(strings.TrimSpace(sessionID))
	for _, s := range sessions {
		if strings.EqualFold(s.ID, lower) {
			return s.ID
		}
	}
	for _, s := range sessions {
		if strings.HasPrefix(strings.ToLower(s.ID), lower) {
			return s.ID
		}
	}
	return ""
}

// SaveSessionName persists a custom session title strictly inside NOMOS_HOME without mutating vendor files.
func SaveSessionName(rootOverride, sessionID, name string) (*SessionMetadata, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return nil, fmt.Errorf("session title/name is required")
	}
	return SaveSessionMetadata(rootOverride, sessionID, SessionMetadataPatch{Name: &trimmedName})
}
