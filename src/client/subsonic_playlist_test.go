package client

import (
	"testing"

	"explo/src/models"
)

func TestSubsonicPlaylistTrackIDParamsSkipsUnmatchedTracks(t *testing.T) {
	tracks := []*models.Track{
		{ID: "navidrome-1"},
		{ID: ""},
		nil,
		{ID: "navidrome/2"},
	}

	got, matched := subsonicPlaylistTrackIDParams(tracks)
	want := "&songId=navidrome-1&songId=navidrome%2F2"
	if got != want {
		t.Fatalf("params = %q, want %q", got, want)
	}
	if matched != 2 {
		t.Fatalf("matched = %d, want 2", matched)
	}
}

func TestSubsonicPlaylistTrackIDParamsEmptyWhenNoTracksMatch(t *testing.T) {
	got, matched := subsonicPlaylistTrackIDParams([]*models.Track{
		{ID: ""},
		nil,
	})
	if got != "" {
		t.Fatalf("params = %q, want empty", got)
	}
	if matched != 0 {
		t.Fatalf("matched = %d, want 0", matched)
	}
}


func TestValidateLibrarySongIDsRejectsEmptyIDWithoutRequest(t *testing.T) {
	c := &Subsonic{}
	if err := c.ValidateLibrarySongIDs([]string{""}); err == nil {
		t.Fatal("expected empty song ID to be rejected")
	}
}

func TestValidateLibrarySongIDsCapsBatchSize(t *testing.T) {
	ids := make([]string, 101)
	for i := range ids { ids[i] = "song-id" }
	c := &Subsonic{}
	if err := c.ValidateLibrarySongIDs(ids); err == nil {
		t.Fatal("expected oversized song ID batch to be rejected")
	}
}
