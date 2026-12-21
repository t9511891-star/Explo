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

func TestMatchAlbumTrackPrefersRecordingID(t *testing.T) {
	matched, evidence := matchAlbumTrack("Different local title", "Different local artist", "recording-123", "Release title", "Release artist", "recording-123", "Album artist")
	if !matched || evidence != "recording-id" {
		t.Fatalf("recording ID match = (%v, %q), want (true, recording-id)", matched, evidence)
	}
}

func TestMatchAlbumTrackRequiresCompatibleArtistForTextFallback(t *testing.T) {
	matched, evidence := matchAlbumTrack("Same title", "Wrong artist", "", "Same title", "Release artist", "", "Album artist")
	if matched || evidence != "" {
		t.Fatalf("incompatible artist text match = (%v, %q), want (false, empty)", matched, evidence)
	}
	matched, evidence = matchAlbumTrack("Same title", "Album artist", "", "Same title", "Release artist", "", "Album artist")
	if !matched || evidence != "title-and-artist" {
		t.Fatalf("album artist fallback = (%v, %q), want (true, title-and-artist)", matched, evidence)
	}
}
