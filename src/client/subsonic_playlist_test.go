package client

import (
	"encoding/json"
	"strings"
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

func TestSubsonicSongPathIsDecodedButPlaylistPathIsNotExposed(t *testing.T) {
	var response SubResponse
	payload := []byte(`{"subsonic-response":{"song":{"id":"song-1","path":"/music/private/track.flac"}}}`)
	if err := json.Unmarshal(payload, &response); err != nil { t.Fatal(err) }
	if got := response.SubsonicResponse.Song.Path; got != "/music/private/track.flac" { t.Fatalf("song path = %q, want decoded path", got) }
	encoded, err := json.Marshal(Playlist{Entry: []PlaylistSong{{ID: "song-1", Path: "/music/private/track.flac"}}})
	if err != nil { t.Fatal(err) }
	if strings.Contains(string(encoded), "/music/private/track.flac") { t.Fatalf("playlist response exposed a filesystem path: %s", encoded) }
}
