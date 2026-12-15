package discovery

import (
	"testing"

	"explo/src/models"
)

func TestMergeMusicBrainzMetadataUsesMatchedAlbumRelease(t *testing.T) {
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

	if track.Title != "MusicBrainz title" || track.CleanTitle != "MusicBrainz title" ||
		track.Artist != "MusicBrainz artist" || track.MainArtist != "MusicBrainz artist" ||
		len(track.Artists) != 1 || track.Artists[0] != "MusicBrainz artist" ||
		track.Album != "Different release title" ||
		track.CoverURL != "https://example.test/yt-cover.jpg" || track.Duration != 182000 {
		t.Fatalf("expected verified MusicBrainz recording credits and matched release metadata: %+v", track)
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

func TestMusicBrainzArtistCreditPreservesJoinPhrases(t *testing.T) {
	names, credit := musicBrainzArtistCredit([]mbArtistCredit{
		{Name: "Artist One", JoinPhrase: " & "},
		{Name: "Artist Two"},
	})
	if len(names) != 2 || names[0] != "Artist One" || names[1] != "Artist Two" {
		t.Fatalf("unexpected artist names: %#v", names)
	}
	if credit != "Artist One & Artist Two" {
		t.Fatalf("expected join phrase to be preserved, got %q", credit)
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

func TestMergeMusicBrainzSingleKeepsReleaseTitleAsAlbumFolder(t *testing.T) {
	track := &models.Track{Title: "You Deserve It All", Artist: "John Legend", MainArtist: "John Legend", Album: "You Deserve It All"}
	details := &mbRecordingDetails{
		ID: "recording-id",
		Releases: []ytMBRelease{{
			ID: "single-release-id",
			Title: "You Deserve It All",
			ReleaseGroup: struct {
				ID string `json:"id"`
				PrimaryType string `json:"primary-type"`
			}{ID: "single-group-id", PrimaryType: "Single"},
			Media: []mbMedia{{Tracks: []mbTrack{{Recording: mbTrackRecording{ID: "recording-id"}}}}},
		}},
	}
	mergeMissingMusicBrainzMetadata(track, details)
	if track.Album != "You Deserve It All" {
		t.Fatalf("single release title should be retained as album folder, got album %q", track.Album)
	}
}

func TestMergeMusicBrainzEPKeepsReleaseTitleAsAlbumFolder(t *testing.T) {
	track := &models.Track{Title: "Song", Artist: "Artist", MainArtist: "Artist", Album: "Song"}
	details := &mbRecordingDetails{
		ID: "recording-id",
		Releases: []ytMBRelease{{
			ID: "ep-release-id",
			Title: "The EP",
			ReleaseGroup: struct {
				ID string `json:"id"`
				PrimaryType string `json:"primary-type"`
			}{ID: "ep-group-id", PrimaryType: "EP"},
			Media: []mbMedia{{Tracks: []mbTrack{{Recording: mbTrackRecording{ID: "recording-id"}}}}},
		}},
	}
	mergeMissingMusicBrainzMetadata(track, details)
	if track.Album != "The EP" {
		t.Fatalf("EP release title should be used as album folder, got %q", track.Album)
	}
}

func TestChooseMusicBrainzReleaseRequiresMatchedRecordingInRelease(t *testing.T) {
	releases := []ytMBRelease{
		{
			ID: "wrong-release",
			Title: "Song",
			Media: []mbMedia{{Tracks: []mbTrack{{Recording: mbTrackRecording{ID: "another-recording"}}}}},
		},
		{
			ID: "matching-release",
			Title: "Correct Album",
			Media: []mbMedia{{Tracks: []mbTrack{{Recording: mbTrackRecording{ID: "recording-id"}}}}},
		},
	}
	got := chooseMusicBrainzRelease(releases, "Song", "recording-id")
	if got == nil || got.ID != "matching-release" {
		t.Fatalf("expected release containing matched recording, got %#v", got)
	}
}


func TestHasCompleteMusicBrainzMetadataRequiresPositionsOnlyWhenReleaseStructureDoes(t *testing.T) {
	base := func() *models.Track {
		return &models.Track{
			MusicBrainzTrackID: "recording-id",
			OriginalDate: "2020-01-02",
			OriginalYear: 2020,
			Genres: "rock",
			MusicBrainzAlbumID: "release-id",
			MusicBrainzArtistID: "artist-id",
		}
	}

	t.Run("single-track single-disc release does not require positions", func(t *testing.T) {
		track := base()
		track.TrackTotal = 1
		track.DiscTotal = 1
		if !hasCompleteMusicBrainzMetadata(track) {
			t.Fatal("single-track single-disc release should not require track or disc numbers")
		}
	})

	t.Run("unknown release structure does not require positions", func(t *testing.T) {
		if !hasCompleteMusicBrainzMetadata(base()) {
			t.Fatal("unknown release structure should not make absent positions incomplete")
		}
	})

	t.Run("multiple tracks require a track number", func(t *testing.T) {
		track := base()
		track.TrackTotal = 8
		track.DiscTotal = 1
		if hasCompleteMusicBrainzMetadata(track) {
			t.Fatal("release with multiple tracks should require a track number")
		}
		track.TrackNumber = 3
		if !hasCompleteMusicBrainzMetadata(track) {
			t.Fatal("known track number should satisfy the multi-track requirement")
		}
	})

	t.Run("multiple discs require a disc number", func(t *testing.T) {
		track := base()
		track.TrackTotal = 1
		track.DiscTotal = 2
		track.TrackNumber = 1
		if hasCompleteMusicBrainzMetadata(track) {
			t.Fatal("multi-disc release should require a disc number")
		}
		track.DiscNumber = 2
		if !hasCompleteMusicBrainzMetadata(track) {
			t.Fatal("known disc number should satisfy the multi-disc requirement")
		}
	})

	t.Run("multiple discs also require a track number", func(t *testing.T) {
		track := base()
		track.TrackTotal = 1
		track.DiscTotal = 2
		track.DiscNumber = 1
		if hasCompleteMusicBrainzMetadata(track) {
			t.Fatal("multi-disc release has multiple entries and should require a track number")
		}
	})
}
