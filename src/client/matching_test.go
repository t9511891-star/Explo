package client

import (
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
