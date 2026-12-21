package catalog

import (
	"encoding/json"
	"testing"
)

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

func TestReleaseArtistIDsPreserveCompleteOrderedCredit(t *testing.T) {
 credits := []mbCredit{
  {Name: "Artist One", Join: " & ", Artist: mbArtist{ID: "123e4567-e89b-12d3-a456-426614174000", Name: "Artist One"}},
  {Name: "Artist Two", Artist: mbArtist{ID: "223e4567-e89b-12d3-a456-426614174000", Name: "Artist Two"}},
 }
 got := releaseArtistIDs(credits)
 want := "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000"
 if got != want { t.Fatalf("releaseArtistIDs() = %q, want %q", got, want) }
 parsed := releaseArtistCredits(credits)
 if len(parsed) != 2 || parsed[0].ID != "123e4567-e89b-12d3-a456-426614174000" || parsed[0].JoinPhrase != " & " || parsed[1].Name != "Artist Two" {
  t.Fatalf("releaseArtistCredits() did not preserve the full ordered credit: %#v", parsed)
 }
}

func TestReleaseArtistIDsRejectIncompleteOrInvalidCredit(t *testing.T) {
 valid := mbCredit{Artist: mbArtist{ID: "123e4567-e89b-12d3-a456-426614174000"}}
 missing := mbCredit{Artist: mbArtist{Name: "Unknown ID"}}
 invalid := mbCredit{Artist: mbArtist{ID: "not-a-uuid"}}
 if got := releaseArtistIDs([]mbCredit{valid, missing}); got != "" { t.Fatalf("incomplete credit IDs = %q, want empty", got) }
 if got := releaseArtistIDs([]mbCredit{valid, invalid}); got != "" { t.Fatalf("invalid credit IDs = %q, want empty", got) }
 if got := releaseArtistIDs(nil); got != "" { t.Fatalf("empty credit IDs = %q, want empty", got) }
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

func TestParseMusicBrainzReleaseIncludesGroupAndTrackCredits(t *testing.T) {
	payload := []byte("{\"id\":\"123e4567-e89b-12d3-a456-426614174000\",\"title\":\"Example Album\",\"artist-credit\":[{\"name\":\"Artist\",\"artist\":{\"id\":\"artist-id\",\"name\":\"Artist\"}}],\"release-group\":{\"id\":\"group-id\",\"primary-type\":\"Album\",\"secondary-types\":[\"Compilation\"],\"first-release-date\":\"2001-02-03\"},\"media\":[{\"position\":1,\"track-count\":1,\"tracks\":[{\"position\":1,\"number\":\"1\",\"title\":\"Track\",\"recording\":{\"id\":\"recording-id\",\"title\":\"Track\",\"artist-credit\":[{\"name\":\"Artist\",\"artist\":{\"id\":\"artist-id\",\"name\":\"Artist\"}}]}}]}]}")
	var release mbRelease
	if err := json.Unmarshal(payload, &release); err != nil { t.Fatalf("unmarshal release: %v", err) }
	if release.ReleaseGroup.ID != "group-id" || release.ReleaseGroup.PrimaryType != "Album" || release.ReleaseGroup.FirstReleaseDate != "2001-02-03" { t.Fatalf("release group was not parsed: %#v", release.ReleaseGroup) }
	if len(release.Media) != 1 || len(release.Media[0].Tracks) != 1 { t.Fatalf("release track listing was not parsed: %#v", release.Media) }
	track := release.Media[0].Tracks[0]
	if track.Recording.ID != "recording-id" || creditText(track.Recording.Credit) != "Artist" { t.Fatalf("recording identity/credit was not parsed: %#v", track.Recording) }
}

func TestArtistCreditMatchesDifferentJoinPhrasesButPreservesOrderedNames(t *testing.T) {
	remote := []mbCredit{
		{Name: "Aiobahn +81", Join: " feat. ", Artist: mbArtist{Name: "Aiobahn +81"}},
		{Name: "DEMONDICE", Artist: mbArtist{Name: "DEMONDICE"}},
	}
	if !artistCreditMatches("Aiobahn +81 & DEMONDICE", remote) {
		t.Fatal("equivalent ordered artist names with a different join phrase should match")
	}
	if artistCreditMatches("DEMONDICE & Aiobahn +81", remote) {
		t.Fatal("artist credit with a different artist order must not match")
	}
}

func TestArtistCreditMatchesSingleArtistNameContainingAmpersand(t *testing.T) {
	remote := []mbCredit{{Name: "MYTH & ROID", Artist: mbArtist{Name: "MYTH & ROID"}}}
	if !artistCreditMatches("MYTH & ROID", remote) {
		t.Fatal("ampersand inside a single artist name must be preserved")
	}
}

func TestMatchAlbumTrackAcceptsEquivalentJoinPhrasesWithoutRecordingID(t *testing.T) {
	matched, evidence := matchAlbumTrack("DEMON'S SHOT", "Aiobahn +81 & DEMONDICE", "", "DEMON’S SHOT", "Aiobahn +81 feat. DEMONDICE", "", "")
	if !matched || evidence != "title-and-artist" {
		t.Fatalf("equivalent artist-credit join phrase = (%v, %q), want (true, title-and-artist)", matched, evidence)
	}
}
