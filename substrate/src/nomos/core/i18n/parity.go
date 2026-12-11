package i18n

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var placeholderPattern = regexp.MustCompile(`\{\{([a-zA-Z0-9_]+)\}\}`)

var protectedIdentifiers = []string{"nomos verify", "nomos capabilities", "CapBAC", "INT-", "SUB-"}

// VerifyEmbeddedCatalogs validates parity across all embedded Go CLI catalogs (@intent go_ssot_and_json_schema_spec.md).
func VerifyEmbeddedCatalogs() []string {
	baseBytes, err := embeddedCatalogFS.ReadFile("catalogs/" + LocaleEN + ".json")
	if err != nil {
		return []string{fmt.Sprintf("missing embedded base catalog %s.json: %v", LocaleEN, err)}
	}
	var issues []string
	for _, target := range SupportedLocales() {
		if target == LocaleEN {
			continue
		}
		targetBytes, readErr := embeddedCatalogFS.ReadFile("catalogs/" + target + ".json")
		if readErr != nil {
			issues = append(issues, fmt.Sprintf("missing embedded target catalog %s.json: %v", target, readErr))
			continue
		}
		issues = append(issues, VerifyCatalogParity(LocaleEN, target, baseBytes, targetBytes)...)
	}
	return issues
}

// VerifyRepoI18nCatalogs validates on-disk Open-Core and UI locale catalogs under repoRoot (@intent go_ssot_and_json_schema_spec.md).
func VerifyRepoI18nCatalogs(repoRoot string) []string {
	var issues []string
	openCoreDir := filepath.Join(repoRoot, "substrate", "src", "nomos", "core", "i18n", "catalogs")
	cockpitDir := filepath.Join(repoRoot, "substrate", "cockpit-ui", "src", "lib", "i18n", "catalogs")
	issues = append(issues, verifyCatalogDir(openCoreDir, []string{LocalePL, LocalePTBR}, nil)...)
	issues = append(issues, verifyCatalogDir(cockpitDir, []string{LocalePL}, []string{LocalePTBR})...)
	return issues
}

func verifyCatalogDir(dir string, requiredTargets, optionalTargets []string) []string {
	enPath := filepath.Join(dir, LocaleEN+".json")
	enData, enErr := os.ReadFile(enPath)
	if os.IsNotExist(enErr) {
		return nil
	}
	if enErr != nil {
		return []string{fmt.Sprintf("unreadable base catalog %s: %v", enPath, enErr)}
	}
	var issues []string
	for _, loc := range requiredTargets {
		issues = append(issues, checkCatalogFilePair(enData, dir, loc, true)...)
	}
	for _, loc := range optionalTargets {
		issues = append(issues, checkCatalogFilePair(enData, dir, loc, false)...)
	}
	return issues
}

func checkCatalogFilePair(enData []byte, dir, targetLocale string, required bool) []string {
	targetPath := filepath.Join(dir, targetLocale+".json")
	targetData, err := os.ReadFile(targetPath)
	if os.IsNotExist(err) && !required {
		return nil
	}
	if err != nil {
		return []string{fmt.Sprintf("missing target catalog %s: %v", targetPath, err)}
	}
	return VerifyCatalogParity(LocaleEN, targetLocale, enData, targetData)
}

// VerifyCatalogParity checks key parity, placeholders, CLDR plurals, protected tokens, and dash hygiene (@intent go_ssot_and_json_schema_spec.md).
func VerifyCatalogParity(baseLocale, targetLocale string, baseJSON, targetJSON []byte) []string {
	baseMap, err := parseCatalogBytes(baseJSON)
	if err != nil {
		return []string{fmt.Sprintf("invalid %s catalog JSON: %v", baseLocale, err)}
	}
	targetMap, err := parseCatalogBytes(targetJSON)
	if err != nil {
		return []string{fmt.Sprintf("invalid %s catalog JSON: %v", targetLocale, err)}
	}

	var issues []string
	baseKeys := sortedCatalogKeys(baseMap)
	for _, key := range baseKeys {
		targetEntry, exists := targetMap[key]
		if !exists {
			issues = append(issues, fmt.Sprintf("missing %s key %q", targetLocale, key))
			continue
		}
		issues = append(issues, compareCatalogEntries(targetLocale, key, baseMap[key], targetEntry)...)
	}
	for _, key := range sortedCatalogKeys(targetMap) {
		if _, exists := baseMap[key]; !exists {
			issues = append(issues, fmt.Sprintf("orphaned %s key %q absent from %s", targetLocale, key, baseLocale))
		}
	}
	return issues
}

func compareCatalogEntries(targetLocale, key string, base, target catalogEntry) []string {
	if base.isPlural != target.isPlural {
		return []string{fmt.Sprintf("plural shape mismatch for key %q in %s", key, targetLocale)}
	}
	if !base.isPlural {
		return checkTranslatedString(key, base.text, target.text)
	}
	var issues []string
	baseVars := extractPlaceholderSet(pluralReferenceText(base.plurals))
	for _, form := range RequiredPluralCategories(targetLocale) {
		val, ok := target.plurals[form]
		if !ok || strings.TrimSpace(val) == "" {
			issues = append(issues, fmt.Sprintf("missing %s plural form %q for key %q", targetLocale, form, key))
			continue
		}
		if dashIssue := checkPunctuationAndBrand(key+"."+form, pluralReferenceText(base.plurals), val); dashIssue != "" {
			issues = append(issues, dashIssue)
		}
		if !equalStringSlices(baseVars, extractPlaceholderSet(val)) {
			issues = append(issues, fmt.Sprintf("placeholder mismatch for key %q (%s): expected %v, got %v", key, form, baseVars, extractPlaceholderSet(val)))
		}
	}
	return issues
}

func checkTranslatedString(key, baseText, targetText string) []string {
	var issues []string
	if strings.TrimSpace(targetText) == "" {
		issues = append(issues, fmt.Sprintf("empty translation for key %q", key))
		return issues
	}
	baseVars := extractPlaceholderSet(baseText)
	targetVars := extractPlaceholderSet(targetText)
	if !equalStringSlices(baseVars, targetVars) {
		issues = append(issues, fmt.Sprintf("placeholder mismatch for key %q: expected %v, got %v", key, baseVars, targetVars))
	}
	if msg := checkPunctuationAndBrand(key, baseText, targetText); msg != "" {
		issues = append(issues, msg)
	}
	return issues
}

func checkPunctuationAndBrand(key, baseText, targetText string) string {
	if strings.ContainsRune(targetText, '\u2014') || strings.ContainsRune(targetText, '\u2013') {
		return fmt.Sprintf("forbidden em-dash or en-dash in key %q", key)
	}
	if strings.Contains(strings.ToLower(baseText), "nomos") && !strings.Contains(strings.ToLower(targetText), "nomos") {
		return fmt.Sprintf("protected brand Nomos missing in key %q", key)
	}
	for _, token := range protectedIdentifiers {
		if strings.Contains(baseText, token) && !strings.Contains(targetText, token) {
			return fmt.Sprintf("protected identifier %q missing in key %q", token, key)
		}
	}
	return ""
}

func pluralReferenceText(forms map[string]string) string {
	if v, ok := forms["other"]; ok {
		return v
	}
	for _, k := range sortedStringMapKeys(forms) {
		return forms[k]
	}
	return ""
}

func extractPlaceholderSet(s string) []string {
	matches := placeholderPattern.FindAllStringSubmatch(s, -1)
	seen := make(map[string]bool, len(matches))
	var out []string
	for _, m := range matches {
		if len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	sort.Strings(out)
	return out
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sortedCatalogKeys(m map[string]catalogEntry) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedStringMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
