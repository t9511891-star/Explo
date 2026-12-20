package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"strings"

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


func TestMusicBrainzJSONMapsMultiDiscTrackPositions(t *testing.T) {
	const payload = `{
		"id": "recording-disc-two",
		"title": "Second Disc Song",
		"length": 206000,
		"first-release-date": "2021-11-19",
		"artist-credit": [{"name": "Artist", "artist": {"id": "artist-id", "name": "Artist", "sort-name": "Artist"}}],
		"releases": [{
			"id": "multi-disc-release",
			"title": "Complete Album",
			"country": "JP",
			"status": "Official",
			"artist-credit": [{"name": "Artist"}],
			"release-group": {"id": "release-group-id", "primary-type": "Album"},
			"media": [
				{"position": 1, "format": "CD", "track-count": 12, "tracks": [
					{"id": "disc-one-track", "number": "1", "position": 1, "recording": {"id": "another-recording"}}
				]},
				{"position": 2, "format": "CD", "track-count": 9, "tracks": [
					{"id": "disc-two-track", "number": "3", "position": 3, "recording": {"id": "recording-disc-two"}}
				]}
			]
		}]
	}`

	var details mbRecordingDetails
	if err := json.Unmarshal([]byte(payload), &details); err != nil {
		t.Fatalf("unmarshal MusicBrainz recording response: %v", err)
	}

	track := &models.Track{Title: "Second Disc Song", Artist: "Artist", MainArtist: "Artist"}
	mergeMissingMusicBrainzMetadata(track, &details)

	if track.TrackNumber != 3 || track.TrackTotal != 9 {
		t.Fatalf("expected track 3 of 9 on the matched medium, got %d of %d", track.TrackNumber, track.TrackTotal)
	}
	if track.DiscNumber != 2 || track.DiscTotal != 2 {
		t.Fatalf("expected disc 2 of 2, got %d of %d", track.DiscNumber, track.DiscTotal)
	}
	if track.Media != "CD" || track.MusicBrainzReleaseTrackID != "disc-two-track" {
		t.Fatalf("expected matched disc-two medium and release-track ID, got media=%q release-track=%q", track.Media, track.MusicBrainzReleaseTrackID)
	}
}

func TestMusicBrainzTrackNumberFallsBackToTrackNumberString(t *testing.T) {
	track := &models.Track{Title: "Song", Artist: "Artist", MainArtist: "Artist"}
	details := &mbRecordingDetails{
		ID: "recording-id",
		Releases: []ytMBRelease{{
			ID: "release-id",
			Title: "Album",
			Media: []mbMedia{{
				Position: 1,
				TrackCount: 8,
				Tracks: []mbTrack{{
					ID: "release-track-id",
					Number: "07",
					Position: 0,
					Recording: mbTrackRecording{ID: "recording-id"},
				}},
			}},
		}},
	}

	mergeMissingMusicBrainzMetadata(track, details)
	if track.TrackNumber != 7 {
		t.Fatalf("expected track number parsed from number field, got %d", track.TrackNumber)
	}
}

func TestMusicBrainzDoesNotAssignPositionsWithoutMatchedTrackListing(t *testing.T) {
	track := &models.Track{Title: "Song", Artist: "Artist", MainArtist: "Artist"}
	details := &mbRecordingDetails{
		ID: "recording-id",
		Releases: []ytMBRelease{{
			ID: "release-id",
			Title: "Album",
			Media: []mbMedia{{
				Position: 2,
				TrackCount: 10,
				Tracks: []mbTrack{{
					ID: "different-release-track",
					Position: 4,
					Recording: mbTrackRecording{ID: "different-recording"},
				}},
			}},
		}},
	}

	mergeMissingMusicBrainzMetadata(track, details)
	if track.TrackNumber != 0 || track.TrackTotal != 0 || track.DiscNumber != 0 || track.DiscTotal != 0 {
		t.Fatalf("unmatched recording must not inherit another track's positions: %+v", track)
	}
}


func TestVerifyYTMusicArtistCreditAcceptsVerifiedCombinedArtist(t *testing.T) {
	track := &models.Track{Artist: "MYTH & ROID", MainArtist: "MYTH & ROID", Artists: []string{"MYTH & ROID"}}
	var calls []string
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, name string) (bool, error) {
		calls = append(calls, name)
		return normalizeMBText(name) == "myth & roid", nil
	})
	if review || reason != "" || len(calls) != 1 || calls[0] != "MYTH & ROID" || len(resolved) != 1 || resolved[0] != "MYTH & ROID" {
		t.Fatalf("verified combined artist should pass without splitting: review=%v reason=%q calls=%#v", review, reason, calls)
	}
}

func TestVerifyYTMusicArtistCreditFallsBackToVerifiedComponents(t *testing.T) {
	track := &models.Track{Artist: "MYTH & ROID", Artists: []string{"MYTH & ROID"}}
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, name string) (bool, error) {
		return normalizeMBText(name) == "myth" || normalizeMBText(name) == "roid", nil
	})
	if review || reason != "" || len(resolved) != 2 || resolved[0] != "MYTH" || resolved[1] != "ROID" {
		t.Fatalf("both verified component artists should pass: review=%v reason=%q", review, reason)
	}
}

func TestVerifyYTMusicArtistCreditFlagsUnverifiedComponent(t *testing.T) {
	track := &models.Track{Artist: "MYTH & ROID", Artists: []string{"MYTH & ROID"}}
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, name string) (bool, error) {
		return normalizeMBText(name) == "myth", nil
	})
	if !review || !strings.Contains(reason, "ROID") || len(resolved) != 1 || resolved[0] != "MYTH & ROID" {
		t.Fatalf("missing component artist should trigger review: review=%v reason=%q", review, reason)
	}
}

func TestVerifyYTMusicArtistCreditChecksFeaturingArtistsIndividually(t *testing.T) {
	track := &models.Track{Artist: "Ado feat. Guest Artist", Artists: []string{"Ado feat. Guest Artist"}}
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, name string) (bool, error) {
		return normalizeMBText(name) == "ado", nil
	})
	if !review || !strings.Contains(reason, "Guest Artist") || len(resolved) != 1 || resolved[0] != "Ado feat. Guest Artist" {
		t.Fatalf("unverified featured artist should preserve the original credit and trigger review: resolved=%#v review=%v reason=%q", resolved, review, reason)
	}
}


func TestMergeMusicBrainzMetadataPreservesVerifiedMultipleArtistCredits(t *testing.T) {
	track := &models.Track{
		Title: "Collaboration",
		Artist: "MYTH & ROID",
		OriginalArtist: "MYTH & ROID",
		MainArtist: "MYTH",
		Artists: []string{"MYTH", "ROID"},
	}
	details := &mbRecordingDetails{
		ID: "recording-id",
		Title: "Collaboration",
		ArtistCredit: []mbArtistCredit{
			{Name: "MYTH", JoinPhrase: " & ", Artist: mbArtist{ID: "myth-id", Name: "MYTH"}},
			{Name: "ROID", Artist: mbArtist{ID: "roid-id", Name: "ROID"}},
		},
	}
	mergeMissingMusicBrainzMetadata(track, details)
	if track.Artist != "MYTH & ROID" || track.MainArtist != "MYTH" || len(track.Artists) != 2 || track.Artists[0] != "MYTH" || track.Artists[1] != "ROID" {
		t.Fatalf("verified artist list should remain split while preserving the full credit: %+v", track)
	}
}


func TestVerifyYTMusicArtistCreditChecksSeparateYouTubeMusicArtistEntries(t *testing.T) {
	track := &models.Track{Artist: "Ado, Guest Artist", Artists: []string{"Ado", "Guest Artist"}}
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, name string) (bool, error) {
		return normalizeMBText(name) == "ado", nil
	})
	if !review || !strings.Contains(reason, "Guest Artist") || len(resolved) != 1 || resolved[0] != "Ado, Guest Artist" {
		t.Fatalf("an unverified provider artist entry must preserve the original joined credit: resolved=%#v review=%v reason=%q", resolved, review, reason)
	}
}


func TestVerifyYTMusicArtistCreditPreservesProviderArtistArrayBoundaries(t *testing.T) {
	track := &models.Track{Artist: "Earth, Wind & Fire, Another Artist", Artists: []string{"Earth, Wind & Fire", "Another Artist"}}
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, name string) (bool, error) {
		return normalizeMBText(name) == "earth, wind & fire" || normalizeMBText(name) == "another artist", nil
	})
	if review || reason != "" || len(resolved) != 2 || resolved[0] != "Earth, Wind & Fire" || resolved[1] != "Another Artist" {
		t.Fatalf("provider artist boundaries must be preserved: resolved=%#v review=%v reason=%q", resolved, review, reason)
	}
}


func TestVerifyYTMusicArtistCreditPreservesOriginalCreditWhenMusicBrainzUnavailable(t *testing.T) {
	track := &models.Track{
		Artist: "Aiobahn +81 & DEMONDICE",
		MainArtist: "Aiobahn +81",
		Artists: []string{"Aiobahn", "81", "DEMONDICE"},
	}
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, _ string) (bool, error) {
		return false, fmt.Errorf("MusicBrainz returned HTTP 503")
	})
	if !review || len(resolved) != 1 || resolved[0] != track.Artist {
		t.Fatalf("MusicBrainz outage must preserve the full original credit: resolved=%#v review=%v", resolved, review)
	}
	if !strings.Contains(reason, "temporarily unavailable") || !strings.Contains(reason, "503") {
		t.Fatalf("expected a temporary-unavailability explanation, got %q", reason)
	}
}

func TestVerifyYTMusicArtistCreditPrefersVerifiedGroupedArtistNames(t *testing.T) {
	track := &models.Track{
		Artist: "Aiobahn +81 & DEMONDICE",
		MainArtist: "Aiobahn +81",
		Artists: []string{"Aiobahn", "81", "DEMONDICE"},
	}
	verified := map[string]bool{
		"aiobahn +81": true,
		"demondice": true,
		"aiobahn": true,
		"81": true,
	}
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, name string) (bool, error) {
		return verified[normalizeMBText(name)], nil
	})
	if review || reason != "" || len(resolved) != 2 || resolved[0] != "Aiobahn +81" || resolved[1] != "DEMONDICE" {
		t.Fatalf("expected verified grouped artist name to win over premature splitting: resolved=%#v review=%v reason=%q", resolved, review, reason)
	}
}

func TestVerifyYTMusicArtistCreditPrefersFullVerifiedPunctuationName(t *testing.T) {
	track := &models.Track{Artist: "MYTH & ROID", Artists: []string{"MYTH", "ROID"}}
	resolved, review, reason := verifyYTMusicArtistCreditWithLookup(context.Background(), track, func(_ context.Context, name string) (bool, error) {
		return normalizeMBText(name) == "myth & roid" || normalizeMBText(name) == "myth" || normalizeMBText(name) == "roid", nil
	})
	if review || reason != "" || len(resolved) != 1 || resolved[0] != "MYTH & ROID" {
		t.Fatalf("verified full artist name should take priority: resolved=%#v review=%v reason=%q", resolved, review, reason)
	}
}


func TestMergeMusicBrainzMetadataPreservesManualFullTitleOverride(t *testing.T) {
	const override = "Saitei Kaiwai - 最低界隈"
	track := &models.Track{
		Title: override,
		TitleManualOverride: override,
		OriginalTitle: "オトノケ",
		CleanTitle: "オトノケ",
		TitleRomanized: "Otonoke",
		Artist: "Creepy Nuts",
		MainArtist: "Creepy Nuts",
	}
	details := &mbRecordingDetails{
		ID: "recording-id",
		Title: "MusicBrainz canonical title",
	}
	mergeMissingMusicBrainzMetadata(track, details)
	if track.Title != override {
		t.Fatalf("MusicBrainz enrichment replaced the manual full title: got %q, want %q", track.Title, override)
	}
	if track.OriginalTitle != "オトノケ" || track.CleanTitle != "MusicBrainz canonical title" || track.TitleRomanized != "Otonoke" {
		t.Fatalf("original title and romanisation metadata should remain available: %+v", track)
	}
}
