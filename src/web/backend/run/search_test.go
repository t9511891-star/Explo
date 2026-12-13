package run

import "testing"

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
	if len(got) != 2 || duplicates != 2 {
		t.Fatalf("got %d tracks and %d duplicates; want 2 and 2", len(got), duplicates)
	}
	if got[0].MainArtist != "Artist" {
		t.Fatalf("main artist fallback not applied: %#v", got[0])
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

func TestIsAllowedSearchArtworkURL(t *testing.T) {
	if !isAllowedSearchArtworkURL("https://lh3.googleusercontent.com/example") {
		t.Fatal("expected Google-hosted artwork URL to be allowed")
	}
	if isAllowedSearchArtworkURL("https://user:pass@lh3.googleusercontent.com/example") {
		t.Fatal("credentials in artwork URL must be rejected")
	}
}
