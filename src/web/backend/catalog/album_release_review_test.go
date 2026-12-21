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
