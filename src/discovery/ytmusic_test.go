package discovery

import "testing"

func TestTracksFromYTMusic(t *testing.T) {
	recommendations := []ytmusicRecommendation{
		{
			VideoID:    "video-1",
			Title:      "  Example Song  ",
			Artists:    []string{" Example Artist ", "Featured Artist"},
			Album:      " Example Album ",
			DurationMS: 182000,
			CoverURL:   "https://example.com/cover.jpg",
		},
		{VideoID: "video-1", Title: "Duplicate", Artists: []string{"Artist"}},
		{VideoID: "video-2", Title: "Missing artist"},
	}

	tracks := tracksFromYTMusic(recommendations)
	if len(tracks) != 1 {
		t.Fatalf("expected 1 track, got %d", len(tracks))
	}

	track := tracks[0]
	if track.Title != "Example Song" || track.CleanTitle != "Example Song" {
		t.Fatalf("unexpected title mapping: %#v", track)
	}
	if track.MainArtist != "Example Artist" || track.Artist != "Example Artist, Featured Artist" {
		t.Fatalf("unexpected artist mapping: %#v", track)
	}
	if track.Album != "Example Album" || track.Duration != 182000 {
		t.Fatalf("unexpected album/duration mapping: %#v", track)
	}
	if track.YoutubeID != "video-1" || track.CoverURL != "https://example.com/cover.jpg" {
		t.Fatalf("unexpected YouTube ID/artwork mapping: %#v", track)
	}
}
