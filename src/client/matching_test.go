package client

import (
	"os"
	"path/filepath"
	"testing"

	"explo/src/models"
)

func TestStrictMatchRejectsSameTitleArtistDifferentVersion(t *testing.T) {
	track := &models.Track{
		CleanTitle: "Example Song",
		MainArtist: "Example Artist",
		Album: "Studio Album",
		Duration: 210000,
		StrictMatch: true,
	}
	candidate := SearchResult{
		Title: "Example Song",
		Artist: "Example Artist",
		Album: "Live Album",
		Duration: 265,
	}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 60); ok {
		t.Fatal("different recording should not be treated as already present")
	}
}

func TestStrictMatchRejectsTitleAndArtistWithoutRecordingEvidence(t *testing.T) {
	track := &models.Track{
		CleanTitle: "Example Song",
		MainArtist: "Example Artist",
		StrictMatch: true,
	}
	candidate := SearchResult{Title: "Example Song", Artist: "Example Artist"}
	if _, ok := BestMatch(track, []SearchResult{candidate}, 60); ok {
		t.Fatal("title and artist alone must not establish recording identity")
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
