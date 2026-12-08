package discovery

import (
	"testing"

	"explo/src/models"
)

func TestMergeMissingMusicBrainzMetadataPreservesYouTubeMusicFields(t *testing.T) {
	track := &models.Track{
		Title: "YouTube title",
		Artist: "YouTube artist",
		MainArtist: "YouTube artist",
		Album: "YouTube album",
		CoverURL: "https://example.test/yt-cover.jpg",
		Duration: 182000,
	}
	details := &mbRecordingDetails{
		ID: "recording-id",
		Title: "MusicBrainz title",
		Length: 181000,
		FirstReleaseDate: "2018-04-20",
		ISRCs: []string{"USAAA1800001"},
		Tags: []mbTag{{Name: "pop", Count: 8}, {Name: "electronic", Count: 4}},
		ArtistCredit: []mbArtistCredit{{
			Name: "MusicBrainz artist",
			Artist: mbArtist{ID: "artist-id", Name: "MusicBrainz artist", SortName: "Artist, MusicBrainz"},
		}},
		Releases: []ytMBRelease{{
			ID: "release-id",
			Title: "Different release title",
			Country: "US",
			Status: "Official",
			ArtistCredit: []mbArtistCredit{{Name: "Album artist"}},
			ReleaseGroup: struct {
				ID string `json:"id"`
				PrimaryType string `json:"primary-type"`
			}{ID: "release-group-id", PrimaryType: "Album"},
			Media: []mbMedia{{
				Position: 1,
				Format: "Digital Media",
				TrackCount: 10,
				Tracks: []mbTrack{{
					ID: "release-track-id",
					Number: "4",
					Position: 4,
					Recording: mbTrackRecording{ID: "recording-id"},
				}},
			}},
		}},
	}

	mergeMissingMusicBrainzMetadata(track, details)

	if track.Title != "YouTube title" || track.Artist != "YouTube artist" ||
		track.MainArtist != "YouTube artist" || track.Album != "YouTube album" ||
		track.CoverURL != "https://example.test/yt-cover.jpg" || track.Duration != 182000 {
		t.Fatalf("YouTube Music metadata was overwritten: %+v", track)
	}
	if track.MusicBrainzTrackID != "recording-id" || track.MusicBrainzArtistID != "artist-id" ||
		track.MusicBrainzAlbumID != "release-id" || track.MusicBrainzReleaseGroupID != "release-group-id" {
		t.Fatalf("expected MusicBrainz identifiers to be filled: %+v", track)
	}
	if track.OriginalDate != "2018-04-20" || track.OriginalYear != 2018 ||
		track.Genres != "pop; electronic" || track.TrackNumber != 4 ||
		track.TrackTotal != 10 || track.DiscNumber != 1 || track.DiscTotal != 1 ||
		track.Media != "Digital Media" || track.MusicBrainzReleaseTrackID != "release-track-id" {
		t.Fatalf("expected missing tags to be filled: %+v", track)
	}
	if track.AlbumArtist != "Album artist" || track.ArtistSort != "Artist, MusicBrainz" {
		t.Fatalf("expected album artist and sort name to be filled: %+v", track)
	}
	if len(track.ISRCs) != 1 || track.ISRCs[0] != "USAAA1800001" {
		t.Fatalf("expected ISRC to be filled: %+v", track.ISRCs)
	}
}

func TestFindMusicBrainzRecordingRequiresExactTitleArtistAndCompatibleDuration(t *testing.T) {
	track := &models.Track{Title: "Song", Artist: "Artist", MainArtist: "Artist", Duration: 180000}
	response := mbRecordingSearchResponse{Recordings: []mbRecordingSearchResult{
		{ID: "wrong-artist", Title: "Song", Length: 180000, ArtistCredit: []mbArtistCredit{{Name: "Other"}}},
		{ID: "wrong-duration", Title: "Song", Length: 220000, ArtistCredit: []mbArtistCredit{{Name: "Artist"}}},
		{ID: "wrong-title", Title: "Song (Live)", Length: 180000, ArtistCredit: []mbArtistCredit{{Name: "Artist"}}},
		{ID: "correct", Title: "Song", Length: 181000, ArtistCredit: []mbArtistCredit{{Name: "Artist"}}},
	}}
	if got := bestMusicBrainzSearchResult(response.Recordings, track); got != "correct" {
		t.Fatalf("expected exact recording match, got %q", got)
	}
}

func TestFindMusicBrainzRecordingDoesNotGuessAmbiguousVersion(t *testing.T) {
	track := &models.Track{Title: "Song", Artist: "Artist", MainArtist: "Artist"}
	response := []mbRecordingSearchResult{
		{ID: "one", Title: "Song", ArtistCredit: []mbArtistCredit{{Name: "Artist"}}},
		{ID: "two", Title: "Song", ArtistCredit: []mbArtistCredit{{Name: "Artist"}}},
	}
	if got := bestMusicBrainzSearchResult(response, track); got != "" {
		t.Fatalf("expected ambiguous match to be rejected, got %q", got)
	}
}

func TestBestMusicBrainzCoverArtURLPrefersOriginalFrontCover(t *testing.T) {
	images := []mbCoverArtArchiveImage{
		{Image: "https://example.test/back.jpg", Front: false},
		{Image: "https://example.test/front-original.jpg", Front: true, Thumbnails: map[string]string{"large": "https://example.test/front-500.jpg"}},
	}
	if got := bestMusicBrainzCoverArtURL(images); got != "https://example.test/front-original.jpg" {
		t.Fatalf("expected original front cover, got %q", got)
	}
}

func TestBestMusicBrainzCoverArtURLFallsBackToAvailableImage(t *testing.T) {
	images := []mbCoverArtArchiveImage{{Thumbnails: map[string]string{"large": "https://example.test/large.jpg"}}}
	if got := bestMusicBrainzCoverArtURL(images); got != "https://example.test/large.jpg" {
		t.Fatalf("expected large thumbnail fallback, got %q", got)
	}
}

func TestBestMusicBrainzCoverArtURLReturnsEmptyWhenNoArtwork(t *testing.T) {
	if got := bestMusicBrainzCoverArtURL(nil); got != "" {
		t.Fatalf("expected empty URL for missing artwork, got %q", got)
	}
}