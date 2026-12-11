package i18n

import (
	"reflect"
	"testing"
)

// TestLocaleResolutionAndValidation verifies deterministic precedence (--lang > NOMOS_LANG > config > en) and normalization.
// @verifies TC-I18N-01
func TestLocaleResolutionAndValidation(t *testing.T) {
	t.Cleanup(func() { SetLocale(LocaleEN) })

	if got := ResolveLocale("pl", "en", "en"); got != LocalePL {
		t.Fatalf("expected flag to win over env/config, got %q", got)
	}
	if got := ResolveLocale("", "pl-PL", "en"); got != LocalePL {
		t.Fatalf("expected NOMOS_LANG=pl-PL to normalize to pl, got %q", got)
	}
	if got := ResolveLocale("", "", "pl_PL.UTF-8"); got != LocalePL {
		t.Fatalf("expected config locale pl_PL.UTF-8 to normalize to pl, got %q", got)
	}
	if got := ResolveLocale("", "", ""); got != LocaleEN {
		t.Fatalf("expected empty precedence chain to default to en, got %q", got)
	}
	if got := ResolveLocale("fr", "de", ""); got != LocaleEN {
		t.Fatalf("expected unsupported locales to fall back to en, got %q", got)
	}

	if !IsValidLocale("") || !IsValidLocale("en") || !IsValidLocale("pl") || !IsValidLocale("pl-PL") || !IsValidLocale("pt-br") || !IsValidLocale("pt") || !IsValidLocale("pt_BR.UTF-8") {
		t.Fatal("expected valid locales to pass IsValidLocale")
	}
	if IsValidLocale("zz") {
		t.Fatal("expected unsupported locale zz to fail IsValidLocale")
	}

	if !reflect.DeepEqual(SupportedLocales(), []string{"en", "pl", "pt-br"}) {
		t.Fatalf("unexpected SupportedLocales: %v", SupportedLocales())
	}

	if got := ResolveLocale("", "pt_BR.UTF-8", "en"); got != LocalePTBR {
		t.Fatalf("expected pt_BR.UTF-8 to normalize to pt-br, got %q", got)
	}
	if got := ResolveLocale("", "", "pt"); got != LocalePTBR {
		t.Fatalf("expected config locale pt to normalize to pt-br, got %q", got)
	}

	SetLocale("pl")
	if ActiveLocale() != LocalePL {
		t.Fatalf("expected ActiveLocale pl, got %q", ActiveLocale())
	}
	if got := T("cli.root.flag.lang"); got != "Język komunikatów CLI dla użytkownika (en, pl, pt-br)" {
		t.Fatalf("unexpected Polish translation: %q", got)
	}
	SetLocale("pt-BR")
	if ActiveLocale() != LocalePTBR {
		t.Fatalf("expected ActiveLocale pt-br, got %q", ActiveLocale())
	}
	if got := T("cli.root.flag.lang"); got != "Idioma de exibição para mensagens CLI voltadas ao usuário (en, pl, pt-br)" {
		t.Fatalf("unexpected Brazilian Portuguese translation: %q", got)
	}
	if got := T("missing.key.fallback"); got != "missing.key.fallback" {
		t.Fatalf("expected missing key fallback to return key, got %q", got)
	}

	if got := ExtractLangFlagFromArgs([]string{"verify", "--lang", "pl", "--json"}); got != "pl" {
		t.Fatalf("expected --lang pl extraction, got %q", got)
	}
	if got := ExtractLangFlagFromArgs([]string{"--lang=pl", "--help"}); got != "pl" {
		t.Fatalf("expected --lang=pl extraction, got %q", got)
	}
}

// TestPolishCLDRPluralizationAndInterpolation verifies 4-form Polish CLDR plural selection and placeholder substitution.
// @verifies TC-I18N-02
func TestPolishCLDRPluralizationAndInterpolation(t *testing.T) {
	t.Cleanup(func() { SetLocale(LocaleEN) })

	cases := []struct {
		count    int
		category string
		rendered string
	}{
		{0, "many", "0 plików"},
		{1, "one", "1 plik"},
		{2, "few", "2 pliki"},
		{3, "few", "3 pliki"},
		{4, "few", "4 pliki"},
		{5, "many", "5 plików"},
		{11, "many", "11 plików"},
		{12, "many", "12 plików"},
		{13, "many", "13 plików"},
		{14, "many", "14 plików"},
		{21, "many", "21 plików"},
		{22, "few", "22 pliki"},
		{24, "few", "24 pliki"},
		{25, "many", "25 plików"},
		{102, "few", "102 pliki"},
		{112, "many", "112 plików"},
	}

	SetLocale(LocalePL)
	for _, tc := range cases {
		if cat := PluralCategory(LocalePL, tc.count); cat != tc.category {
			t.Fatalf("count %d: expected Polish category %q, got %q", tc.count, tc.category, cat)
		}
		if got := Tn("count.files", tc.count, nil); got != tc.rendered {
			t.Fatalf("count %d: expected %q, got %q", tc.count, tc.rendered, got)
		}
	}

	SetLocale(LocalePTBR)
	for _, tc := range []struct {
		count    int
		rendered string
	}{
		{0, "0 arquivos"},
		{1, "1 arquivo"},
		{2, "2 arquivos"},
		{5, "5 arquivos"},
	} {
		if got := Tn("count.files", tc.count, nil); got != tc.rendered {
			t.Fatalf("pt-br count %d: expected %q, got %q", tc.count, tc.rendered, got)
		}
	}

	SetLocale(LocaleEN)
	if got := Tn("count.files", 1, nil); got != "1 file" {
		t.Fatalf("expected English singular '1 file', got %q", got)
	}
	if got := Tn("count.files", 3, nil); got != "3 files" {
		t.Fatalf("expected English plural '3 files', got %q", got)
	}
	if got := TF("verify.all_laws_enforced", map[string]string{"passed": "42", "total": "42"}); got != "✅ All Laws Enforced · 42/42 Gates Satisfied" {
		t.Fatalf("unexpected interpolated TF output: %q", got)
	}
}
