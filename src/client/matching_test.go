package client

import (
	"os"
	"path/filepath"
	"testing"

	"explo/src/config"
	"explo/src/models"
)

func TestStrictMatchAcceptsSameTitleArtistDifferentVersion(t *testing.T) {
	track := &models.Track{
		CleanTitle: "Example Song",
		MainArtist: "Example Artist",
		Album: "Studio Album",
		Duration: 210000,
		StrictMatch: true,
	}
	candidate := SearchResult{
		Title: "Example Song",
		Artist: "example artist",
		Album: "Live Album",
		Duration: 265,
	}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 60); !ok {
		t.Fatal("same normalized title and artist should be treated as already present even when album and duration differ")
	}
}

func TestStrictMatchAcceptsTitleAndArtistWithoutAlbumOrDuration(t *testing.T) {
	track := &models.Track{
		CleanTitle: "Example Song",
		MainArtist: "Example Artist",
		StrictMatch: true,
	}
	candidate := SearchResult{Title: "Example Song", Artist: "Example Artist"}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 60); !ok {
		t.Fatal("matching title and artist should suppress a duplicate download without album or duration metadata")
	}
}

func TestStrictMatchAcceptsExactMusicBrainzRecording(t *testing.T) {
	track := &models.Track{
		CleanTitle: "Example Song",
		MainArtist: "Example Artist",
		MusicBrainzTrackID: "recording-id",
		StrictMatch: true,
	}
	candidate := SearchResult{Title: "Different Display Title", MBID: "recording-id"}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 60); !ok {
		t.Fatal("matching MusicBrainz recording ID should be definitive")
	}
}

func TestStrictMatchAcceptsMatchingTitleArtistAndDuration(t *testing.T) {
	track := &models.Track{
		CleanTitle: "Example Song",
		MainArtist: "Example Artist",
		Album: "Original Album",
		Duration: 210000,
		StrictMatch: true,
	}
	candidate := SearchResult{
		Title: "Example Song",
		Artist: "Example Artist",
		Album: "Compilation",
		Duration: 210,
	}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 60); !ok {
		t.Fatal("matching title, artist and duration should be accepted")
	}
}

func TestNonStrictMatchKeepsExistingFuzzyBehaviour(t *testing.T) {
	track := &models.Track{
		CleanTitle: "Example Song",
		MainArtist: "Example Artist",
	}
	candidate := SearchResult{Title: "Example Song", Artist: "Example Artist"}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 60); !ok {
		t.Fatal("non-strict matching should retain existing behaviour")
	}
}

func TestTenantLibraryMatchesAreRestrictedToAllocatedMusicRoot(t *testing.T) {
	parent := t.TempDir()
	tenantRoot := filepath.Join(parent, "tim2")
	otherRoot := filepath.Join(parent, "admin-library")
	if err := os.MkdirAll(filepath.Join(tenantRoot, "non-curated"), 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(otherRoot, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(filepath.Join(otherRoot, "non-curated"), 0755); err != nil { t.Fatal(err) }
	ownFile := filepath.Join(tenantRoot, "non-curated", "own.mp3")
	otherFile := filepath.Join(otherRoot, "other.mp3")
	mappedOtherFile := filepath.Join(otherRoot, "non-curated", "other.mp3")
	if err := os.WriteFile(ownFile, []byte("own"), 0644); err != nil { t.Fatal(err) }
	if err := os.WriteFile(otherFile, []byte("other"), 0644); err != nil { t.Fatal(err) }
	if err := os.WriteFile(mappedOtherFile, []byte("other mapped"), 0644); err != nil { t.Fatal(err) }

	navidromePath := filepath.Join(string(filepath.Separator), "navidrome", "music", "explo-ytmusic-test", "tim2", "non-curated", "own.mp3")
	otherNavidromePath := filepath.Join(string(filepath.Separator), "navidrome", "music", "explo-ytmusic-test", "admin-library", "non-curated", "other.mp3")
	results := []SearchResult{
		{ID: "own", Path: ownFile},
		{ID: "other", Path: otherFile},
		{ID: "relative-own", Path: filepath.Join("non-curated", "own.mp3")},
		{ID: "shared-root-relative", Path: filepath.Join("tim2", "non-curated", "own.mp3")},
		{ID: "mapped-own", Path: navidromePath},
		{ID: "mapped-other", Path: otherNavidromePath},
	}
	got := filterSearchResultsToTenantRoot(results, tenantRoot)
	if len(got) != 4 {
		t.Fatalf("got %d tenant matches, want 4: %#v", len(got), got)
	}
	for _, result := range got {
		if result.ID == "other" || result.ID == "mapped-other" {
			t.Fatal("another tenant's library file was accepted")
		}
	}
}

func TestTenantLibraryMatchRejectsPathlessAndMissingResults(t *testing.T) {
	root := t.TempDir()
	got := filterSearchResultsToTenantRoot([]SearchResult{
		{ID: "no-path"},
		{ID: "missing", Path: filepath.Join(root, "missing.mp3")},
	}, root)
	if len(got) != 0 {
		t.Fatalf("expected no tenant matches, got %#v", got)
	}
}


func TestTenantLibraryLookupFailsClosedWithoutMusicRoot(t *testing.T) {
	results := []SearchResult{{ID: "other-user-copy", Path: "/shared/music/other-user/song.mp3"}}
	if got := filterSearchResultsForClient(results, config.ClientConfig{TenantMode: true}); len(got) != 0 {
		t.Fatalf("tenant lookup without a music root accepted results: %#v", got)
	}
	if got := filterSearchResultsForClient(results, config.ClientConfig{}); len(got) != 1 {
		t.Fatalf("legacy single-user lookup changed unexpectedly: %#v", got)
	}
}

func TestTenantCanDownloadTrackOwnedOnlyByAnotherTenant(t *testing.T) {
	parent := t.TempDir()
	userA := filepath.Join(parent, "user-a")
	userB := filepath.Join(parent, "user-b")
	if err := os.MkdirAll(userA, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(userB, 0755); err != nil { t.Fatal(err) }
	otherCopy := filepath.Join(userA, "song.mp3")
	if err := os.WriteFile(otherCopy, []byte("user A copy"), 0644); err != nil { t.Fatal(err) }
	track := &models.Track{CleanTitle: "Example Song", MainArtist: "Example Artist"}
	serverResults := []SearchResult{{ID: "user-a-song", Title: "Example Song", Artist: "Example Artist", Path: otherCopy}}
	visibleToUserB := filterSearchResultsForClient(serverResults, config.ClientConfig{TenantMode: true, MusicRoot: userB})
	if _, matched := BestMatch(track, visibleToUserB, 60); matched {
		t.Fatal("user B was prevented from downloading a song that exists only in user A's library")
	}
}

func TestTenantMPDRejectsLibraryDirectoryOutsideOwnMusicRoot(t *testing.T) {
	parent := t.TempDir()
	userRoot := filepath.Join(parent, "user-b")
	otherRoot := filepath.Join(parent, "user-a")
	if err := os.MkdirAll(userRoot, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(otherRoot, 0755); err != nil { t.Fatal(err) }
	otherSong := filepath.Join(otherRoot, "song.mp3")
	if err := os.WriteFile(otherSong, []byte("user A copy"), 0644); err != nil { t.Fatal(err) }
	mpd := NewMPD(config.ClientConfig{TenantMode: true, MusicRoot: userRoot, DownloadDir: otherRoot})
	track := &models.Track{File: "song.mp3"}
	if err := mpd.SearchSongs([]*models.Track{track}); err == nil {
		t.Fatal("tenant MPD lookup should reject another user's library directory")
	}
	if track.Present { t.Fatal("tenant MPD lookup marked another user's song as present") }
}

func TestTenantMPDRejectsMissingMusicRoot(t *testing.T) {
	root := t.TempDir()
	mpd := NewMPD(config.ClientConfig{TenantMode: true, DownloadDir: root})
	track := &models.Track{File: "song.mp3"}
	if err := mpd.SearchSongs([]*models.Track{track}); err == nil {
		t.Fatal("tenant MPD lookup should fail when its music root is missing")
	}
}


func TestTenantLibraryMatchesCuratedFilesAndRejectsOtherTenantCuratedFiles(t *testing.T) {
	parent := t.TempDir()
	tenantRoot := filepath.Join(parent, "tim2")
	otherRoot := filepath.Join(parent, "admin-library")
	if err := os.MkdirAll(filepath.Join(tenantRoot, "curated", "Artist", "Album"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(otherRoot, "curated", "Artist", "Album"), 0755); err != nil {
		t.Fatal(err)
	}
	ownFile := filepath.Join(tenantRoot, "curated", "Artist", "Album", "own.flac")
	otherFile := filepath.Join(otherRoot, "curated", "Artist", "Album", "other.flac")
	if err := os.WriteFile(ownFile, []byte("own"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherFile, []byte("other"), 0644); err != nil {
		t.Fatal(err)
	}

	navidromeOwn := filepath.Join(string(filepath.Separator), "navidrome", "music", "explo-test", "tim2", "curated", "Artist", "Album", "own.flac")
	navidromeOther := filepath.Join(string(filepath.Separator), "navidrome", "music", "explo-test", "admin-library", "curated", "Artist", "Album", "other.flac")
	results := []SearchResult{
		{ID: "own", Path: ownFile},
		{ID: "mapped-own", Path: navidromeOwn},
		{ID: "other", Path: otherFile},
		{ID: "mapped-other", Path: navidromeOther},
	}
	got := filterSearchResultsToTenantRoot(results, tenantRoot)
	if len(got) != 2 {
		t.Fatalf("got %d tenant curated matches, want 2: %#v", len(got), got)
	}
	for _, result := range got {
		if result.ID == "other" || result.ID == "mapped-other" {
			t.Fatalf("another tenant's curated file was accepted: %#v", result)
		}
	}
}


func TestExactTitleArtistMatchBypassesConfiguredFuzzyThreshold(t *testing.T) {
	track := &models.Track{CleanTitle: "BLUE MOON", MainArtist: "9Lana", StrictMatch: true}
	candidate := SearchResult{ID: "existing", Title: "Blue Moon", Artist: "9lana"}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 1000); !ok {
		t.Fatal("exact title and artist should match even when the fuzzy threshold is higher than the normal score")
	}
}

func TestExactTitleArtistMatchDoesNotIgnoreDifferentArtist(t *testing.T) {
	track := &models.Track{CleanTitle: "BLUE MOON", MainArtist: "9Lana", StrictMatch: true}
	candidate := SearchResult{Title: "BLUE MOON", Artist: "Another Artist"}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 60); ok {
		t.Fatal("matching title with a different artist must not be treated as a duplicate")
	}
}
