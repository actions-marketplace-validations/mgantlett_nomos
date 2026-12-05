package i18n

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVerifyEmbeddedAndParityRejection verifies embedded en/pl catalog parity and fail-closed drift detection.
// @verifies TC-I18N-03
func TestVerifyEmbeddedAndParityRejection(t *testing.T) {
	if issues := VerifyEmbeddedCatalogs(); len(issues) != 0 {
		t.Fatalf("expected embedded en/pl catalogs to pass parity, got: %v", issues)
	}

	base := []byte(`{"greeting":"Hello {{name}}","files":{"one":"{{count}} file","other":"{{count}} files"},"cmd":"Run nomos verify"}`)

	missingKey := []byte(`{"greeting":"Cześć {{name}}","files":{"one":"{{count}} plik","few":"{{count}} pliki","many":"{{count}} plików","other":"{{count}} pliku"}}`)
	if issues := VerifyCatalogParity(LocaleEN, LocalePL, base, missingKey); len(issues) == 0 {
		t.Fatal("expected missing key to fail parity")
	}

	extraKey := []byte(`{"greeting":"Cześć {{name}}","files":{"one":"{{count}} plik","few":"{{count}} pliki","many":"{{count}} plików","other":"{{count}} pliku"},"cmd":"Uruchom nomos verify","orphan":"x"}`)
	if issues := VerifyCatalogParity(LocaleEN, LocalePL, base, extraKey); len(issues) == 0 {
		t.Fatal("expected orphan key to fail parity")
	}

	badPlaceholder := []byte(`{"greeting":"Cześć {{user}}","files":{"one":"{{count}} plik","few":"{{count}} pliki","many":"{{count}} plików","other":"{{count}} pliku"},"cmd":"Uruchom nomos verify"}`)
	if issues := VerifyCatalogParity(LocaleEN, LocalePL, base, badPlaceholder); len(issues) == 0 {
		t.Fatal("expected placeholder mismatch to fail parity")
	}

	missingPlural := []byte(`{"greeting":"Cześć {{name}}","files":{"one":"{{count}} plik","other":"{{count}} pliku"},"cmd":"Uruchom nomos verify"}`)
	if issues := VerifyCatalogParity(LocaleEN, LocalePL, base, missingPlural); len(issues) == 0 {
		t.Fatal("expected missing Polish plural forms to fail parity")
	}

	emDashTarget := []byte("{\"greeting\":\"Cześć {{name}} \u2014 witaj\",\"files\":{\"one\":\"{{count}} plik\",\"few\":\"{{count}} pliki\",\"many\":\"{{count}} plików\",\"other\":\"{{count}} pliku\"},\"cmd\":\"Uruchom nomos verify\"}")
	if issues := VerifyCatalogParity(LocaleEN, LocalePL, base, emDashTarget); len(issues) == 0 {
		t.Fatal("expected Unicode em-dash to fail parity")
	}

	droppedBrand := []byte(`{"greeting":"Cześć {{name}}","files":{"one":"{{count}} plik","few":"{{count}} pliki","many":"{{count}} plików","other":"{{count}} pliku"},"cmd":"Uruchom narzędzie"}`)
	if issues := VerifyCatalogParity(LocaleEN, LocalePL, base, droppedBrand); len(issues) == 0 {
		t.Fatal("expected dropped protected identifier to fail parity")
	}

	tmp := t.TempDir()
	catDir := filepath.Join(tmp, "substrate", "src", "nomos", "core", "i18n", "catalogs")
	if err := os.MkdirAll(catDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catDir, "en.json"), base, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catDir, "pl.json"), missingPlural, 0600); err != nil {
		t.Fatal(err)
	}
	validPtBr := []byte(`{"greeting":"Olá {{name}}","files":{"one":"{{count}} arquivo","other":"{{count}} arquivos"},"cmd":"Execute nomos verify"}`)
	if err := os.WriteFile(filepath.Join(catDir, "pt-br.json"), validPtBr, 0600); err != nil {
		t.Fatal(err)
	}
	repoIssues := VerifyRepoI18nCatalogs(tmp)
	if len(repoIssues) == 0 || !strings.Contains(strings.Join(repoIssues, "; "), "plural") {
		t.Fatalf("expected VerifyRepoI18nCatalogs to report missing Polish plural form, got %v", repoIssues)
	}

	if issues := VerifyCatalogParity(LocaleEN, LocalePTBR, base, validPtBr); len(issues) != 0 {
		t.Fatalf("expected valid pt-br catalog to pass parity, got %v", issues)
	}
}
