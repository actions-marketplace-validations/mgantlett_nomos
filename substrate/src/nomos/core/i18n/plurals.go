// Package i18n provides deterministic embedded multi-language catalogs, CLDR pluralization,
// and fail-closed catalog parity verification for Nomos Open-Core.
// @intent go_ssot_and_json_schema_spec.md
package i18n

// PluralCategory returns the CLDR cardinal plural category for locale and count (@intent go_ssot_and_json_schema_spec.md).
func PluralCategory(locale string, count int) string {
	n := count
	if n < 0 {
		n = -n
	}
	switch NormalizeLocale(locale) {
	case LocalePL:
		return polishPluralCategory(n)
	case LocalePTBR:
		if n == 1 {
			return "one"
		}
		return "other"
	default:
		if n == 1 {
			return "one"
		}
		return "other"
	}
}

func polishPluralCategory(n int) string {
	if n == 1 {
		return "one"
	}
	mod10 := n % 10
	mod100 := n % 100
	if mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14) {
		return "few"
	}
	return "many"
}

// RequiredPluralCategories returns the mandatory CLDR plural map keys for a locale (@intent go_ssot_and_json_schema_spec.md).
func RequiredPluralCategories(locale string) []string {
	switch NormalizeLocale(locale) {
	case LocalePL:
		return []string{"one", "few", "many", "other"}
	case LocalePTBR:
		return []string{"one", "other"}
	default:
		return []string{"one", "other"}
	}
}
