package discovery

import "testing"

func TestPreferredEnglishAlias(t *testing.T) {
	aliases := []mbAlias{
		{Name: "最低界隈", Locale: "ja", Type: "Official"},
		{Name: "Saitei Kaiwai", Locale: "ja", Type: "Transliteration"},
		{Name: "Lowest Neighborhood", Locale: "en", Type: "Translated"},
	}
	if got := preferredEnglishAlias(aliases, "最低界隈"); got != "Lowest Neighborhood" {
		t.Fatalf("preferredEnglishAlias() = %q, want %q", got, "Lowest Neighborhood")
	}
}

func TestPreferredEnglishAliasIgnoresUntranslatedAliases(t *testing.T) {
	aliases := []mbAlias{
		{Name: "Saitei Kaiwai", Locale: "ja", Type: "Transliteration"},
		{Name: "さいてい界隈", Locale: "ja", Type: "Official"},
	}
	if got := preferredEnglishAlias(aliases, "最低界隈"); got != "" {
		t.Fatalf("preferredEnglishAlias() = %q, want empty", got)
	}
}

func TestIsLatinScript(t *testing.T) {
	if !isLatinScript("Saitei Kaiwai") {
		t.Fatal("expected romanised text to be Latin script")
	}
	if isLatinScript("最低界隈") {
		t.Fatal("expected Japanese text not to be Latin script")
	}
}
