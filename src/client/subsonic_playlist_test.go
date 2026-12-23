package client

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"explo/src/models"
)

func TestUniqueSubsonicSongIDsPreservesOrderAndRejectsEmptyIDs(t *testing.T) {
	got, err := uniqueSubsonicSongIDs([]string{" song-1 ", "song-2", "song-1", "song-2", "song-3"})
	if err != nil { t.Fatal(err) }
	want := []string{"song-1", "song-2", "song-3"}
	if len(got) != len(want) { t.Fatalf("unique IDs = %#v, want %#v", got, want) }
	for i := range want { if got[i] != want[i] { t.Fatalf("unique IDs = %#v, want %#v", got, want) } }
	if _, err := uniqueSubsonicSongIDs([]string{"song-1", " "}); err == nil { t.Fatal("expected blank song ID to be rejected") }
}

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
	var playlist Playlist
	if err := json.Unmarshal([]byte(`{"entry":[{"id":"song-1","path":"/music/private/track.flac"}]}`), &playlist); err != nil { t.Fatal(err) }
	if got := playlist.Entry[0].Path; got != "/music/private/track.flac" { t.Fatalf("playlist path = %q, want decoded internal path", got) }
	encoded, err := json.Marshal(Playlist{Entry: []PlaylistSong{{ID: "song-1", Path: "/music/private/track.flac"}}})
	if err != nil { t.Fatal(err) }
	if strings.Contains(string(encoded), "/music/private/track.flac") { t.Fatalf("playlist response exposed a filesystem path: %s", encoded) }
}

func TestFindOwnedPlaylistIDDoesNotReuseAnotherAccountsPlaylist(t *testing.T) {
	playlists := []Playlist{
		{ID: "public-other", Name: "Daily Jams", Owner: "bob", Public: true},
		{ID: "own", Name: "Daily Jams", Owner: "alice"},
	}
	got, err := findOwnedPlaylistID(playlists, "alice", "", "Daily Jams")
	if err != nil {
		t.Fatal(err)
	}
	if got != "own" {
		t.Fatalf("playlist ID = %q, want own", got)
	}
}

func TestFindOwnedPlaylistIDRejectsNonOwnedConfiguredID(t *testing.T) {
	playlists := []Playlist{{ID: "private-bob", Name: "Daily Jams", Owner: "bob"}}
	if _, err := findOwnedPlaylistID(playlists, "alice", "private-bob", "Daily Jams"); err == nil {
		t.Fatal("expected a configured playlist owned by another account to be rejected")
	}
}

func TestFindOwnedPlaylistIDSkipsReadOnlyOwnedPlaylist(t *testing.T) {
	playlists := []Playlist{{ID: "smart", Name: "Daily Jams", Owner: "alice", ReadOnly: true}}
	got, err := findOwnedPlaylistID(playlists, "alice", "", "Daily Jams")
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Fatalf("playlist ID = %q, want no editable match", got)
	}
}


func TestBuildSubsonicRequestURL(t *testing.T) {
	auth := url.Values{"apiKey": {"secret"}, "v": {"1.16.1"}, "c": {"explo"}}
	tests := []struct {
		name, base, request, wantPath string
	}{
		{name: "server root", base: "http://navidrome:4533", request: "getPlaylists?f=json", wantPath: "/rest/getPlaylists"},
		{name: "bare LAN host and port", base: "192.168.2.14:4533", request: "getPlaylists?f=json", wantPath: "/rest/getPlaylists"},
		{name: "configured rest path", base: "https://music.example.test/rest/", request: "getPlaylists?f=json", wantPath: "/rest/getPlaylists"},
		{name: "reverse proxy base path", base: "https://music.example.test/navidrome", request: "getPlaylists?f=json", wantPath: "/navidrome/rest/getPlaylists"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildSubsonicRequestURL(tt.base, tt.request, auth)
			if err != nil { t.Fatal(err) }
			parsed, err := url.Parse(got)
			if err != nil { t.Fatal(err) }
			if parsed.Path != tt.wantPath { t.Fatalf("path = %q, want %q", parsed.Path, tt.wantPath) }
			if parsed.Query().Get("f") != "json" || parsed.Query().Get("apiKey") != "secret" {
				t.Fatalf("missing request or auth query parameters: %s", parsed.RawQuery)
			}
		})
	}
}

func TestBuildSubsonicRequestURLDefaultsBareHostToHTTP(t *testing.T) {
	got, err := buildSubsonicRequestURL("192.168.2.14:4533", "getPlaylists?f=json", nil)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "http" || parsed.Host != "192.168.2.14:4533" {
		t.Fatalf("URL = %q, want http://192.168.2.14:4533", got)
	}
}

func TestBuildSubsonicRequestURLRejectsMalformedBase(t *testing.T) {
	if _, err := buildSubsonicRequestURL("http://navidrome:bad%zz", "getPlaylists?f=json", nil); err == nil {
		t.Fatal("expected malformed server URL to be rejected")
	}
}


func TestPlaylistAddTracksSearchValidateUpdateAndReload(t *testing.T) {
	musicRoot := t.TempDir()
	relativePath := filepath.Join("curated", "Example Artist", "Example Album", "Example Track.flac")
	fullPath := filepath.Join(musicRoot, relativePath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(fullPath, []byte("audio"), 0600); err != nil { t.Fatal(err) }

	playlistEntries := []string{}
	requests := []string{}
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/search3":
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"song-1","title":"Example Track","artist":"Example Artist","album":"Example Album","duration":180}]}}}`))
		case "/rest/getSong":
			if r.URL.Query().Get("id") != "song-1" { t.Errorf("getSong ID = %q", r.URL.Query().Get("id")) }
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","song":{"id":"song-1","title":"Example Track","artist":"Example Artist","album":"Example Album","duration":180,"path":"curated/Example Artist/Example Album/Example Track.flac"}}}`))
		case "/rest/updatePlaylist":
			if got := r.URL.Query().Get("playlistId"); got != "playlist-1" { t.Errorf("playlistId = %q", got) }
			if got := r.URL.Query().Get("songIdToAdd"); got != "song-1" { t.Errorf("songIdToAdd = %q, want song-1", got) }
			playlistEntries = append(playlistEntries, r.URL.Query().Get("songIdToAdd"))
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok"}}`))
		case "/rest/getPlaylist":
			entries := ""
			for _, id := range playlistEntries { entries += `{"id":"` + id + `","title":"Example Track","artist":"Example Artist","album":"Example Album"},` }
			entries = strings.TrimSuffix(entries, ",")
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","playlist":{"id":"playlist-1","name":"Mix","owner":"test","entry":[` + entries + `]}}}`))
		default:
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c.Cfg.TenantMode = true
	c.Cfg.MusicRoot = musicRoot

	results, err := c.SearchLibrary("Example Track")
	if err != nil { t.Fatalf("search: %v", err) }
	if len(results) != 1 || results[0].ID != "song-1" || results[0].Path != relativePath {
		t.Fatalf("search results = %#v", results)
	}
	if err := c.ValidateLibrarySongIDs([]string{results[0].ID}); err != nil { t.Fatalf("tenant song validation: %v", err) }
	if err := c.UpdateManagedPlaylist("playlist-1", "", nil, nil, []string{results[0].ID}, nil); err != nil { t.Fatalf("add track: %v", err) }
	updated, err := c.GetPlaylist("playlist-1")
	if err != nil { t.Fatalf("reload playlist: %v", err) }
	if len(updated.Entry) != 1 || updated.Entry[0].ID != "song-1" {
		t.Fatalf("reloaded playlist entries = %#v, want song-1", updated.Entry)
	}
	if len(requests) != 5 { t.Fatalf("Subsonic requests = %#v, want search, detail, validation, update and reload", requests) }
}


// TestPlaylistSearchUsesNavidromeAccountPermissionsForSharedLibraryTracks verifies
// that an account-visible track outside the tenant's private download root can
// still be selected for a Navidrome playlist.
func TestPlaylistSearchUsesNavidromeAccountPermissionsForSharedLibraryTracks(t *testing.T) {
	musicRoot := t.TempDir()
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/search3":
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"shared-song","title":"Shared Track","artist":"Shared Artist","album":"Shared Album","duration":180,"path":"/navidrome/shared/Shared Track.flac"}]}}}`))
		case "/rest/getSong":
			if got := r.URL.Query().Get("id"); got != "shared-song" {
				t.Errorf("getSong ID = %q, want shared-song", got)
			}
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","song":{"id":"shared-song","title":"Shared Track","artist":"Shared Artist","album":"Shared Album","duration":180,"path":"/navidrome/shared/Shared Track.flac"}}}`))
		default:
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c.Cfg.TenantMode = true
	c.Cfg.MusicRoot = musicRoot

	results, err := c.SearchLibrary("Shared Track")
	if err != nil {
		t.Fatalf("account-authorized shared-library search was rejected: %v", err)
	}
	if len(results) != 1 || results[0].ID != "shared-song" {
		t.Fatalf("shared-library results = %#v, want shared-song", results)
	}
	if err := c.ValidateLibrarySongIDs([]string{"shared-song"}); err != nil {
		t.Fatalf("account-authorized shared-library song failed validation: %v", err)
	}
}


// TestValidateLibrarySongIDsRejectsTracksHiddenFromNavidromeAccount verifies
// that a guessed song ID cannot bypass the configured account's library access.
func TestValidateLibrarySongIDsRejectsTracksHiddenFromNavidromeAccount(t *testing.T) {
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/rest/getSong" {
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if got := r.URL.Query().Get("id"); got != "private-song" {
			t.Errorf("getSong ID = %q, want private-song", got)
		}
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"failed","error":{"code":70,"message":"Not found"}}}`))
	})
	if err := c.ValidateLibrarySongIDs([]string{"private-song"}); err == nil {
		t.Fatal("song ID hidden from the authenticated Navidrome account was accepted")
	}
}


func TestCreateManagedPlaylistAllowsEmptyPlaylistForPendingDownloads(t *testing.T) {
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/createPlaylist" {
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if got := r.URL.Query().Get("name"); got != "Saved Jam" {
			t.Errorf("playlist name = %q, want Saved Jam", got)
		}
		if got := r.URL.Query()["songId"]; len(got) != 0 {
			t.Errorf("empty playlist unexpectedly included song IDs: %#v", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","playlist":{"id":"navidrome-playlist-1","name":"Saved Jam","owner":"alice"}}}`))
	})
	created, err := c.CreateManagedPlaylist("Saved Jam", nil)
	if err != nil {
		t.Fatalf("create empty playlist: %v", err)
	}
	if created.ID != "navidrome-playlist-1" {
		t.Fatalf("created playlist ID = %q, want navidrome-playlist-1", created.ID)
	}
}


func TestAutomaticPlaylistCreationAllowsOnlyCurrentlyIndexedTracks(t *testing.T) {
	requests := make([]string, 0)
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/getPlaylists":
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","playlists":{"playlist":[]}}}`))
		case "/rest/createPlaylist":
			if got := r.URL.Query()["songId"]; len(got) != 1 || got[0] != "available-song" {
				t.Errorf("automatic playlist song IDs = %#v, want only available-song", got)
			}
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","playlist":{"id":"created-playlist","name":"Automatic Mix"}}}`))
		case "/rest/updatePlaylist":
			if got := r.URL.Query().Get("playlistId"); got != "created-playlist" {
				t.Errorf("updated playlist ID = %q", got)
			}
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok"}}`))
		default:
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	tracks := []*models.Track{{ID: "available-song"}, {ID: ""}, nil}
	c.Cfg.PlaylistName = "Automatic Mix"
	if err := c.CreatePlaylist(tracks); err != nil {
		t.Fatalf("automatic playlist creation should omit unavailable tracks: %v", err)
	}
	if c.Cfg.PlaylistID != "created-playlist" {
		t.Fatalf("playlist ID = %q, want created-playlist", c.Cfg.PlaylistID)
	}
	if len(requests) != 2 {
		t.Fatalf("Subsonic requests = %#v, want list/create", requests)
	}
}

func TestAutomaticPlaylistCreationAllowsEmptyPlaylistWhileTracksArePending(t *testing.T) {
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/getPlaylists":
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","playlists":{"playlist":[]}}}`))
		case "/rest/createPlaylist":
			if got := r.URL.Query()["songId"]; len(got) != 0 {
				t.Errorf("pending playlist unexpectedly contains song IDs: %#v", got)
			}
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","playlist":{"id":"empty-pending-playlist","name":"Pending Mix"}}}`))
		case "/rest/updatePlaylist":
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok"}}`))
		default:
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c.Cfg.PlaylistName = "Pending Mix"
	if err := c.CreatePlaylist([]*models.Track{{ID: ""}}); err != nil {
		t.Fatalf("automatic playlist creation should allow an empty pending playlist: %v", err)
	}
	if c.Cfg.PlaylistID != "empty-pending-playlist" {
		t.Fatalf("playlist ID = %q, want empty-pending-playlist", c.Cfg.PlaylistID)
	}
}

func TestGetCoverArtUsesAuthenticatedSubsonicEndpoint(t *testing.T) {
 expected := []byte("\x89PNG\r\n\x1a\n")
 c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
  if r.URL.Path != "/rest/getCoverArt" { t.Errorf("endpoint = %q", r.URL.Path) }
  if r.URL.Query().Get("id") != "cover/id:one" { t.Errorf("cover art ID = %q", r.URL.Query().Get("id")) }
  if r.URL.Query().Get("u") != "test" || r.URL.Query().Get("t") == "" || r.URL.Query().Get("s") == "" {
   t.Errorf("authenticated Subsonic credentials missing from cover-art request")
  }
  _, _ = w.Write(expected)
 })
 if err := c.GetAuth(); err != nil { t.Fatal(err) }
 body, contentType, err := c.GetCoverArt("cover/id:one")
 if err != nil { t.Fatal(err) }
 if contentType != "image/png" { t.Fatalf("content type = %q, want image/png", contentType) }
 if string(body) != string(expected) { t.Fatalf("cover-art bytes = %v, want %v", body, expected) }
}

func TestGetCoverArtRejectsBlankOrOversizedIDs(t *testing.T) {
 c := &Subsonic{}
 if _, _, err := c.GetCoverArt(" "); err == nil { t.Fatal("blank cover-art ID was accepted") }
 if _, _, err := c.GetCoverArt(strings.Repeat("x", 513)); err == nil { t.Fatal("oversized cover-art ID was accepted") }
}

func TestSearchLibraryResolvesCoverArtIDWhenSearchResultAlreadyHasPath(t *testing.T) {
 c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
  w.Header().Set("Content-Type", "application/json")
  switch r.URL.Path {
  case "/rest/search3":
   _, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"song-cover","title":"Track","artist":"Artist","album":"Album","duration":180,"path":"Artist/Album/Track.flac"}]}}}`))
  case "/rest/getSong":
   _, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","song":{"id":"song-cover","title":"Track","artist":"Artist","album":"Album","duration":180,"path":"Artist/Album/Track.flac","coverArt":"cover-42"}}}`))
  default:
   t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
   http.NotFound(w, r)
  }
 })
 results, err := c.SearchLibrary("Track")
 if err != nil { t.Fatal(err) }
 if len(results) != 1 || results[0].CoverArt != "cover-42" {
  t.Fatalf("search result cover art = %#v, want cover-42", results)
 }
}
