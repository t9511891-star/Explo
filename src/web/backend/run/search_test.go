package run

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeSearchQueries(t *testing.T) {
	queries, err := normalizeSearchQueries([]string{"  Artist   - Song ", "", "artist - song", "Other Song"})
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 || queries[0] != "Artist - Song" || queries[1] != "Other Song" {
		t.Fatalf("unexpected normalized queries: %#v", queries)
	}
}

func TestNormalizeSearchQueriesRejectsOversizedBatch(t *testing.T) {
	queries := make([]string, 26)
	for i := range queries {
		queries[i] = "song"
	}
	if _, err := normalizeSearchQueries(queries); err == nil {
		t.Fatal("expected batch size validation error")
	}
}

func TestDeduplicateSearchedTracks(t *testing.T) {
	input := []SearchTrackResult{
		{VideoID: "abcdefghijk", Title: "Song", Artist: "Artist", CoverURL: "https://lh3.googleusercontent.com/cover"},
		{VideoID: "abcdefghijk", Title: "Song (duplicate result)", Artist: "Artist"},
		{VideoID: "mnopqrstuvw", Title: "  SONG ", Artist: " artist "},
		{VideoID: "12345678901", Title: "Another Song", Artist: "Another Artist"},
	}
	got, duplicates, err := deduplicateSearchedTracks(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || duplicates != 1 {
		t.Fatalf("got %d tracks and %d duplicates; want 3 and 1", len(got), duplicates)
	}
	if got[0].MainArtist != "Artist" {
		t.Fatalf("main artist fallback not applied: %#v", got[0])
	}
}

func TestDeduplicateSearchedTracksPreservesIndividualArtists(t *testing.T) {
	input := []SearchTrackResult{{
		VideoID: "abcdefghijk",
		Title: "Demons Shot",
		Artist: "aiobahn 81 & DEMONDICE",
		Artists: []string{"aiobahn 81", "DEMONDICE", "aiobahn 81"},
	}}
	got, _, err := deduplicateSearchedTracks(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d tracks; want 1", len(got))
	}
	if got[0].MainArtist != "aiobahn 81" {
		t.Fatalf("main artist = %q; want aiobahn 81", got[0].MainArtist)
	}
	if len(got[0].Artists) != 2 || got[0].Artists[0] != "aiobahn 81" || got[0].Artists[1] != "DEMONDICE" {
		t.Fatalf("individual artist list was not normalized: %#v", got[0].Artists)
	}
}

func TestDeduplicateSearchedTracksRejectsInvalidIDsAndArtwork(t *testing.T) {
	cases := []SearchTrackResult{
		{VideoID: "../unsafe", Title: "Song", Artist: "Artist"},
		{VideoID: "abcdefghijk", Title: "Song", Artist: "Artist", CoverURL: "http://example.test/cover"},
		{VideoID: "abcdefghijk", Title: "Song", Artist: "Artist", CoverURL: "https://evil.example/cover"},
	}
	for _, track := range cases {
		if _, _, err := deduplicateSearchedTracks([]SearchTrackResult{track}); err == nil {
			t.Fatalf("expected validation error for %#v", track)
		}
	}
}

func TestDeduplicateSearchedTracksRequiresExplicitAlternativeApproval(t *testing.T) {
	unapproved := SearchTrackResult{
		VideoID: "abcdefghijk", Title: "オトノケ", Artist: "Creepy Nuts",
		TitleSuffix: "Otonoke", TitleSuffixType: "romanized",
	}
	if _, _, err := deduplicateSearchedTracks([]SearchTrackResult{unapproved}); err == nil {
		t.Fatal("unapproved title alternative must be rejected")
	}
	unapproved.TitleSuffixApproved = true
	if tracks, _, err := deduplicateSearchedTracks([]SearchTrackResult{unapproved}); err != nil || len(tracks) != 1 {
		t.Fatalf("explicitly approved title alternative should be accepted: tracks=%#v err=%v", tracks, err)
	}
}

func TestValidateFilenameOverride(t *testing.T) {
	for _, name := range []string{"Saitei Kaiwai", "最低界隈", "01 - Otonoke (Live)", "MYTH & ROID"} {
		if err := validateFilenameOverride(name); err != nil {
			t.Fatalf("valid filename %q rejected: %v", name, err)
		}
	}
	for _, name := range []string{"", "../escape", "..", "folder\\\\song", "folder/song", "song.mp3", strings.Repeat("x", 181), "song\nnext", "song\x00"} {
		if err := validateFilenameOverride(name); err == nil {
			t.Fatalf("unsafe filename %q was accepted", name)
		}
	}
}

func TestValidateFullTitleOverride(t *testing.T) {
	for _, title := range []string{
		"Saitei Kaiwai - 最低界隈",
		"最低界隈",
		"Otonoke",
	} {
		if err := validateFullTitleOverride(title); err != nil {
			t.Fatalf("valid full title %q rejected: %v", title, err)
		}
	}
	for _, title := range []string{strings.Repeat("x", 301), "title\nsecond line", "title\x00"} {
		if err := validateFullTitleOverride(title); err == nil {
			t.Fatalf("invalid full title %q was accepted", title)
		}
	}
}

func TestDeduplicateSearchedTracksPreservesFullTitleOverride(t *testing.T) {
	input := SearchTrackResult{
		VideoID: "abcdefghijk",
		Title: "原題",
		Artist: "Artist",
		FullTitleOverride: "Saitei Kaiwai - Original Full Title",
		FilenameOverride: "Saitei Kaiwai (custom)",
		TitleSuffix: "Romanised suffix",
		TitleSuffixType: "romanized",
		TitleSuffixApproved: true,
	}
	got, _, err := deduplicateSearchedTracks([]SearchTrackResult{input})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].FullTitleOverride != input.FullTitleOverride || got[0].FilenameOverride != input.FilenameOverride {
		t.Fatalf("full title override was not preserved: %#v", got)
	}
}

func TestIsAllowedSearchArtworkURL(t *testing.T) {
	if !isAllowedSearchArtworkURL("https://lh3.googleusercontent.com/example") {
		t.Fatal("expected Google-hosted artwork URL to be allowed")
	}
	if isAllowedSearchArtworkURL("https://user:pass@lh3.googleusercontent.com/example") {
		t.Fatal("credentials in artwork URL must be rejected")
	}
}


func TestSearchedTrackJSONPreservesRomanisationAndApproval(t *testing.T) {
	payload := `{"videoId":"abcdefghijk","title":"オトノケ","artist":"Creepy Nuts","titleRomanized":"Otonoke","artistRomanized":"Creepy Nuts","titleSuffix":"Otonoke","titleSuffixType":"romanized","titleSuffixApproved":true}`
	var track SearchTrackResult
	if err := json.Unmarshal([]byte(payload), &track); err != nil { t.Fatal(err) }
	if track.TitleRomanized != "Otonoke" || track.ArtistRomanized != "Creepy Nuts" {
		t.Fatalf("romanisation fields were lost: %#v", track)
	}
	if !track.TitleSuffixApproved {
		t.Fatal("explicit title approval flag was lost during JSON decoding")
	}
	got, _, err := deduplicateSearchedTracks([]SearchTrackResult{track})
	if err != nil || len(got) != 1 {
		t.Fatalf("approved romanised track should pass validation: tracks=%#v err=%v", got, err)
	}
}
