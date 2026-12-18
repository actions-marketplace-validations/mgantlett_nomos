package i18n

import (
	"embed"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
)

const (
	// LocaleEN is the canonical English base locale identifier.
	LocaleEN = "en"
	// LocalePL is the Polish target locale identifier.
	LocalePL = "pl"
	// LocalePTBR is the Brazilian Portuguese target locale identifier.
	LocalePTBR = "pt-br"
	// EnvNomosLang is the environment variable overriding the configured display locale.
	EnvNomosLang = "NOMOS_LANG"
)

//go:embed catalogs/en.json catalogs/pl.json catalogs/pt-br.json
var embeddedCatalogFS embed.FS

type catalogEntry struct {
	text     string
	plurals  map[string]string
	isPlural bool
}

var (
	localeMu     sync.RWMutex
	activeLocale = LocaleEN
	catalogCache = loadEmbeddedCatalogs()
)

func loadEmbeddedCatalogs() map[string]map[string]catalogEntry {
	supported := SupportedLocales()
	out := make(map[string]map[string]catalogEntry, len(supported))
	for _, loc := range supported {
		raw, err := embeddedCatalogFS.ReadFile("catalogs/" + loc + ".json")
		if err != nil {
			out[loc] = map[string]catalogEntry{}
			continue
		}
		parsed, pErr := parseCatalogBytes(raw)
		if pErr != nil {
			out[loc] = map[string]catalogEntry{}
			continue
		}
		out[loc] = parsed
	}
	return out
}

func parseCatalogBytes(data []byte) (map[string]catalogEntry, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	entries := make(map[string]catalogEntry, len(raw))
	for key, msg := range raw {
		var str string
		if err := json.Unmarshal(msg, &str); err == nil {
			entries[key] = catalogEntry{text: str}
			continue
		}
		var plurals map[string]string
		if err := json.Unmarshal(msg, &plurals); err != nil {
			return nil, err
		}
		entries[key] = catalogEntry{plurals: plurals, isPlural: true}
	}
	return entries, nil
}

// SupportedLocales returns the canonical list of supported display locales (@intent go_ssot_and_json_schema_spec.md).
func SupportedLocales() []string {
	return []string{LocaleEN, LocalePL, LocalePTBR}
}

// NormalizeLocale normalizes a BCP-47 or POSIX locale tag to a supported base code (@intent go_ssot_and_json_schema_spec.md).
func NormalizeLocale(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	if idx := strings.IndexByte(trimmed, '.'); idx > 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = strings.ReplaceAll(trimmed, "_", "-")
	if trimmed == LocalePTBR || trimmed == "pt" {
		return LocalePTBR
	}
	if idx := strings.IndexByte(trimmed, '-'); idx > 0 {
		trimmed = trimmed[:idx]
	}
	switch trimmed {
	case LocaleEN, LocalePL:
		return trimmed
	default:
		return ""
	}
}

// IsValidLocale reports whether raw is empty or maps to a supported display locale (@intent go_ssot_and_json_schema_spec.md).
func IsValidLocale(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return true
	}
	return NormalizeLocale(raw) != ""
}

// ResolveLocale resolves the active locale using precedence: flag > env > config > en (@intent go_ssot_and_json_schema_spec.md).
func ResolveLocale(flagVal, envVal, configVal string) string {
	for _, candidate := range []string{flagVal, envVal, configVal} {
		if norm := NormalizeLocale(candidate); norm != "" {
			return norm
		}
	}
	return LocaleEN
}

// SetLocale updates the active process display locale and returns the normalized result (@intent go_ssot_and_json_schema_spec.md).
func SetLocale(locale string) string {
	norm := NormalizeLocale(locale)
	if norm == "" {
		norm = LocaleEN
	}
	localeMu.Lock()
	activeLocale = norm
	localeMu.Unlock()
	return norm
}

// ActiveLocale returns the active process display locale (@intent go_ssot_and_json_schema_spec.md).
func ActiveLocale() string {
	localeMu.RLock()
	loc := activeLocale
	localeMu.RUnlock()
	if loc == "" {
		return LocaleEN
	}
	return loc
}

// T looks up a localized template by key in the active locale with English fallback (@intent go_ssot_and_json_schema_spec.md).
func T(key string) string {
	return TF(key, nil)
}

// TF looks up a localized template by key and interpolates {{name}} placeholders (@intent go_ssot_and_json_schema_spec.md).
func TF(key string, vars map[string]string) string {
	loc := ActiveLocale()
	tmpl, ok := lookupSimple(loc, key)
	if !ok && loc != LocaleEN {
		tmpl, ok = lookupSimple(LocaleEN, key)
	}
	if !ok {
		return key
	}
	return interpolateVars(tmpl, vars)
}

// Tn looks up a pluralized localized template for count and interpolates placeholders (@intent go_ssot_and_json_schema_spec.md).
func Tn(key string, count int, vars map[string]string) string {
	loc := ActiveLocale()
	tmpl, ok := lookupPlural(loc, key, count)
	if !ok && loc != LocaleEN {
		tmpl, ok = lookupPlural(LocaleEN, key, count)
	}
	if !ok {
		return key
	}
	merged := make(map[string]string, len(vars)+1)
	for k, v := range vars {
		merged[k] = v
	}
	if _, exists := merged["count"]; !exists {
		merged["count"] = strconv.Itoa(count)
	}
	return interpolateVars(tmpl, merged)
}

func lookupSimple(locale, key string) (string, bool) {
	cat := catalogCache[locale]
	entry, ok := cat[key]
	if !ok || entry.isPlural {
		return "", false
	}
	return entry.text, true
}

func lookupPlural(locale, key string, count int) (string, bool) {
	cat := catalogCache[locale]
	entry, ok := cat[key]
	if !ok || !entry.isPlural {
		return "", false
	}
	form := PluralCategory(locale, count)
	if val, exists := entry.plurals[form]; exists {
		return val, true
	}
	if val, exists := entry.plurals["other"]; exists {
		return val, true
	}
	return "", false
}

func interpolateVars(tmpl string, vars map[string]string) string {
	if len(vars) == 0 || !strings.Contains(tmpl, "{{") {
		return tmpl
	}
	out := tmpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

// ExtractLangFlagFromArgs scans raw CLI arguments for --lang value overrides before Cobra dispatch (@intent task_lifecycle_cli_spec.md).
func ExtractLangFlagFromArgs(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "--lang=") {
			return strings.TrimPrefix(arg, "--lang=")
		}
		if arg == "--lang" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}
