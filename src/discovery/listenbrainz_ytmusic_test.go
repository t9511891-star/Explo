package discovery

import "testing"

func TestExactYouTubeMusicMatch(t *testing.T) {
	results := []ytmusicSearchResult{
		{VideoID: "wrong-version", Title: "Africa", ResultType: "song", Duration: "4:20", Artists: []struct{Name string `json:"name"`}{{Name: "Toto"}}},
		{VideoID: "right", Title: "Africa", ResultType: "song", Duration: "4:21", Artists: []struct{Name string `json:"name"`}{{Name: "Toto"}}},
		{VideoID: "video-result", Title: "Africa", ResultType: "video", Duration: "4:21", Artists: []struct{Name string `json:"name"`}{{Name: "Toto"}}},
	}
	if got := exactYouTubeMusicMatch(results, "Africa", "Toto", 261000); got != "right" {
		t.Fatalf("exactYouTubeMusicMatch() = %q, want right", got)
	}
}

func TestExactYouTubeMusicMatchRejectsWrongArtistAndDuration(t *testing.T) {
	results := []ytmusicSearchResult{
		{VideoID: "wrong-artist", Title: "Africa", ResultType: "song", Duration: "4:21", Artists: []struct{Name string `json:"name"`}{{Name: "Weird Al"}}},
		{VideoID: "wrong-duration", Title: "Africa", ResultType: "song", Duration: "8:00", Artists: []struct{Name string `json:"name"`}{{Name: "Toto"}}},
	}
	if got := exactYouTubeMusicMatch(results, "Africa", "Toto", 261000); got != "" {
		t.Fatalf("expected no match, got %q", got)
	}
}

func TestExactYouTubeMusicMatchRejectsAmbiguousResults(t *testing.T) {
	results := []ytmusicSearchResult{
		{VideoID: "one", Title: "Africa", ResultType: "song", Duration: "4:21", Artists: []struct{Name string `json:"name"`}{{Name: "Toto"}}},
		{VideoID: "two", Title: "Africa", ResultType: "song", Duration: "4:21", Artists: []struct{Name string `json:"name"`}{{Name: "Toto"}}},
	}
	if got := exactYouTubeMusicMatch(results, "Africa", "Toto", 261000); got != "" {
		t.Fatalf("expected ambiguous result to be rejected, got %q", got)
	}
}

func TestParseYTMSearchDuration(t *testing.T) {
	if got := parseYTMSearchDuration("3:45"); got != 225000 {
		t.Fatalf("parseYTMSearchDuration() = %d, want 225000", got)
	}
	if got := parseYTMSearchDuration("unknown"); got != 0 {
		t.Fatalf("invalid duration should return zero, got %d", got)
	}
}
