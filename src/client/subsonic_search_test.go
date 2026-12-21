package client

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"explo/src/config"
	"explo/src/models"
	"explo/src/util"
)

func newSubsonicSearchTestClient(t *testing.T, handler http.HandlerFunc) *Subsonic {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	return NewSubsonic(config.ClientConfig{
		URL: server.URL,
		Creds: config.Credentials{User: "test", Password: "test"},
		Subsonic: config.SubsonicConfig{Version: "1.16.1"},
		ClientID: "explo-test",
	}, &util.HttpClient{Client: server.Client()})
}

func TestSubsonicSearchSongsClearsProviderIDWhenNoLibraryMatch(t *testing.T) {
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[]}}}`))
	})

	track := &models.Track{
		CleanTitle: "Example Track",
		ID:         "youtube-video-id",
		YoutubeID:  "youtube-video-id",
		Present:    true,
	}
	if err := c.SearchSongs([]*models.Track{track}); err != nil {
		t.Fatalf("SearchSongs returned error: %v", err)
	}
	if track.ID != "" {
		t.Fatalf("track.ID = %q, want empty when no Navidrome match exists", track.ID)
	}
	if track.Present {
		t.Fatal("track.Present = true, want false when no Navidrome match exists")
	}
	if track.YoutubeID != "youtube-video-id" {
		t.Fatalf("track.YoutubeID = %q, want provider ID preserved", track.YoutubeID)
	}
}

func TestSubsonicSearchSongsUsesFreshNavidromeID(t *testing.T) {
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"navidrome-song-42","title":"Example Track","artist":"Example Artist","album":"Example Album","duration":180}]}}}`))
	})

	track := &models.Track{
		CleanTitle: "Example Track",
		MainArtist: "Example Artist",
		Album:      "Example Album",
		Duration:   180000,
		ID:         "stale-youtube-video-id",
		YoutubeID:  "youtube-video-id",
	}
	if err := c.SearchSongs([]*models.Track{track}); err != nil {
		t.Fatalf("SearchSongs returned error: %v", err)
	}
	if track.ID != "navidrome-song-42" {
		t.Fatalf("track.ID = %q, want fresh Navidrome ID", track.ID)
	}
	if !track.Present {
		t.Fatal("track.Present = false, want true for a fresh library match")
	}
}

func TestSubsonicSearchSongsFallsBackToMBIDWhenTitleCandidatesAreRejected(t *testing.T) {
	requests := 0
	const recordingID = "mbid-example-123"
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("query") == recordingID {
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"navidrome-song-99","title":"Example Track","artist":"Example Artist","album":"Example Album","duration":180,"musicBrainzId":"mbid-example-123"}]}}}`))
			return
		}
		// Navidrome returned candidates for the title query, but none are the
		// requested recording. This must not prevent the MBID fallback.
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"unrelated-song","title":"Different Track","artist":"Other Artist","album":"Other Album","duration":240}]}}}`))
	})
	c.Cfg.MatchScore = 70
	track := &models.Track{
		CleanTitle: "Example Track",
		MainArtist: "Example Artist",
		Album: "Example Album",
		Duration: 180000,
		MusicBrainzTrackID: recordingID,
	}
	if err := c.SearchSongs([]*models.Track{track}); err != nil {
		t.Fatalf("SearchSongs returned error: %v", err)
	}
	if requests != 2 {
		t.Fatalf("search requests = %d, want title search plus MBID fallback", requests)
	}
	if track.ID != "navidrome-song-99" || !track.Present {
		t.Fatalf("track match = (%q, %v), want (navidrome-song-99, true)", track.ID, track.Present)
	}
}


func TestSubsonicSearchRequestsExpandedSongCandidateWindow(t *testing.T) {
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("songCount"); got != "500" {
			t.Errorf("songCount = %q, want 500", got)
		}
		if got := r.URL.Query().Get("albumCount"); got != "0" {
			t.Errorf("albumCount = %q, want 0", got)
		}
		if got := r.URL.Query().Get("artistCount"); got != "0" {
			t.Errorf("artistCount = %q, want 0", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[]}}}`))
	})
	if _, _, err := c.searchSongsByQuery("Example Track"); err != nil {
		t.Fatalf("searchSongsByQuery returned error: %v", err)
	}
}

func TestSubsonicMBIDFallbackRequiresExactRecordingID(t *testing.T) {
	requests := 0
	const recordingID = "mbid-example-123"
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("query") == recordingID {
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"wrong-recording","title":"Example Track","artist":"Example Artist","album":"Example Album","duration":180}]}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[]}}}`))
	})
	c.Cfg.MatchScore = 60
	track := &models.Track{
		CleanTitle: "Example Track",
		MainArtist: "Example Artist",
		Album: "Example Album",
		Duration: 180000,
		MusicBrainzTrackID: recordingID,
	}
	if err := c.SearchSongs([]*models.Track{track}); err != nil {
		t.Fatalf("SearchSongs returned error: %v", err)
	}
	if requests != 2 {
		t.Fatalf("search requests = %d, want title plus MBID fallback", requests)
	}
	if track.Present || track.ID != "" {
		t.Fatalf("non-matching recording was accepted: ID=%q Present=%v", track.ID, track.Present)
	}
}

func TestFilterExactMusicBrainzRecording(t *testing.T) {
	got := filterExactMusicBrainzRecording([]SearchResult{
		{ID: "exact", MBID: "recording-id"},
		{ID: "case-exact", MBID: "RECORDING-ID"},
		{ID: "missing"},
		{ID: "different", MBID: "another-recording"},
	}, "recording-id")
	if len(got) != 2 {
		t.Fatalf("got %d exact recording candidates, want 2: %#v", len(got), got)
	}
}


func TestSearchLibraryResolvesMissingSearchResultPathBeforeTenantFiltering(t *testing.T) {
	musicRoot := t.TempDir()
	relativePath := filepath.Join("curated", "Example Artist", "Example Album", "Example Track.flac")
	fullPath := filepath.Join(musicRoot, relativePath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}

	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/search3":
			// Some compatible servers omit path from searchResult3 song objects.
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"navidrome-song-42","title":"Example Track","artist":"Example Artist","album":"Example Album","duration":180}]}}}`))
		case "/rest/getSong":
			if got := r.URL.Query().Get("id"); got != "navidrome-song-42" {
				t.Errorf("getSong id = %q, want navidrome-song-42", got)
			}
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","song":{"id":"navidrome-song-42","title":"Example Track","artist":"Example Artist","album":"Example Album","duration":180,"path":"curated/Example Artist/Example Album/Example Track.flac"}}}`))
		default:
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c.Cfg.TenantMode = true
	c.Cfg.MusicRoot = musicRoot

	results, err := c.SearchLibrary("Example Track")
	if err != nil {
		t.Fatalf("SearchLibrary returned error: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("SearchLibrary returned %d results, want 1", len(results))
	}
	if results[0].ID != "navidrome-song-42" {
		t.Fatalf("result ID = %q, want navidrome-song-42", results[0].ID)
	}
	if results[0].Path != relativePath {
		t.Fatalf("result path = %q, want %q", results[0].Path, relativePath)
	}
}

func TestSearchLibraryReportsNavidromeHitsThatCannotBeTenantVerified(t *testing.T) {
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/search3":
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"song-1","title":"Found by Navidrome","artist":"Example Artist"}]}}}`))
		case "/rest/getSong":
			// Simulate a server that returns no usable detail for a search hit.
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","song":{"id":"song-1","title":"Found by Navidrome"}}}`))
		default:
			t.Errorf("unexpected endpoint %q", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c.Cfg.TenantMode = true
	c.Cfg.MusicRoot = t.TempDir()

	results, err := c.SearchLibrary("Found by Navidrome")
	if err == nil {
		t.Fatalf("SearchLibrary returned %d results without a verifiable tenant path; want diagnostic error", len(results))
	}
	if !strings.Contains(err.Error(), "navidrome found 1 song(s)") || !strings.Contains(err.Error(), "path lookups failed: 1") {
		t.Fatalf("unexpected diagnostic: %v", err)
	}
}


func TestSubsonicSearchSongsUsesAuthenticatedAccountLibraryOutsideTenantRoot(t *testing.T) {
	musicRoot := t.TempDir()
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/search3" {
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"shared-library-song","title":"BLUE MOON","artist":"9Lana","album":"Other Album","duration":203,"path":"/shared/navidrome/music/curated/9Lana/BLUE_MOON-9Lana.mp3"}]}}}`))
	})
	c.Cfg.TenantMode = true
	c.Cfg.MusicRoot = musicRoot

	track := &models.Track{CleanTitle: "BLUE MOON", MainArtist: "9Lana", Album: "Different Album", Duration: 204000}
	if err := c.SearchSongs([]*models.Track{track}); err != nil {
		t.Fatalf("SearchSongs returned error: %v", err)
	}
	if !track.Present || track.ID != "shared-library-song" {
		t.Fatalf("account-visible shared-library match was rejected: Present=%v ID=%q", track.Present, track.ID)
	}
}


func TestSubsonicSearchContinuesAfterOneTrackLookupFailsAndClearsAllStaleIDs(t *testing.T) {
	c := newSubsonicSearchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/search3":
			if r.URL.Query().Get("query") == "Broken Track" {
				_, _ = w.Write([]byte(`{"subsonic-response":{"status":"failed","error":{"code":0,"message":"temporary search failure"}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":"navidrome-good","title":"Good Track","artist":"Good Artist","album":"Good Album","duration":180}]}}}`))
		default:
			t.Errorf("unexpected Subsonic endpoint %q", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	tracks := []*models.Track{
		{ID: "provider-id-broken", CleanTitle: "Broken Track", MainArtist: "Broken Artist"},
		{ID: "provider-id-good", CleanTitle: "Good Track", MainArtist: "Good Artist"},
	}
	if err := c.SearchSongs(tracks); err == nil {
		t.Fatal("expected the first track lookup failure to be reported")
	}
	if tracks[0].ID != "" || tracks[0].Present {
		t.Fatalf("failed lookup retained a stale ID: %#v", tracks[0])
	}
	if tracks[1].ID != "navidrome-good" || !tracks[1].Present {
		t.Fatalf("later successful lookup was not retained: %#v", tracks[1])
	}
}
