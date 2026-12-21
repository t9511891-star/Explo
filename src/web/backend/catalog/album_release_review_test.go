package catalog

import "testing"

func TestNormalizeReleaseText(t *testing.T) {
	got := normalizedReleaseText("  MYTH & ROID — 東京  ")
	want := normalizedReleaseText("mythroid東京")
	if got != want { t.Fatalf("normalized release text = %q, want %q", got, want) }
}

func TestCreditTextPreservesJoinPhrases(t *testing.T) {
	credit := []mbCredit{
		{Name:"Aiobahn", Join:" +81 & "},
		{Name:"DEMONDICE"},
	}
	if got, want := creditText(credit), "Aiobahn +81 & DEMONDICE"; got != want {
		t.Fatalf("creditText() = %q, want %q", got, want)
	}
}

func TestReleaseIDPattern(t *testing.T) {
	if !releaseIDPattern.MatchString("123e4567-e89b-12d3-a456-426614174000") { t.Fatal("valid release UUID rejected") }
	if releaseIDPattern.MatchString("not-a-release-id") { t.Fatal("invalid release ID accepted") }
}
