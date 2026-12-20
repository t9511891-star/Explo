package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadCustomTracksPreservesRomanisationAndApprovedSuffix(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil { t.Fatal(err) }
	cache := `{"tracks":[{"title":"オトノケ","artist":"Creepy Nuts","mainArtist":"Creepy Nuts","release":"LEGION","titleRomanized":"Otonoke","artistRomanized":"Creepy Nuts","youtubeId":"abcdefghijk","titleSuffix":"Otonoke","titleSuffixType":"romanized","titleSuffixApproved":true}]}`
	if err := os.WriteFile(filepath.Join(cacheDir, "custom-test.json"), []byte(cache), 0600); err != nil { t.Fatal(err) }
	tracks, _, err := loadCustomTracks(root, "custom-test")
	if err != nil { t.Fatal(err) }
	if len(tracks) != 1 { t.Fatalf("got %d tracks; want 1", len(tracks)) }
	track := tracks[0]
	if track.TitleRomanized != "Otonoke" { t.Fatalf("TitleRomanized = %q; want Otonoke", track.TitleRomanized) }
	if track.ArtistRomanized != "Creepy Nuts" { t.Fatalf("ArtistRomanized = %q; want Creepy Nuts", track.ArtistRomanized) }
	if track.OriginalTitle != "オトノケ" || track.Title != "オトノケ - Otonoke" {
		t.Fatalf("unexpected original/display title: original=%q title=%q", track.OriginalTitle, track.Title)
	}
}


func TestLoadCustomTracksAppliesDirectMetadataOverridesToTagsAndFolders(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil { t.Fatal(err) }
	cache := `{"tracks":[{"title":"Provider title","artist":"Provider artist","mainArtist":"Provider artist","release":"Provider album","youtubeId":"abcdefghijk","metadataOverrides":{"title":"Manual title","artist":"Manual artist","album":"Manual album","album_artist":"Album artist","composer":"Composer Name","musicbrainz_track_id":"12345678-1234-1234-1234-123456789abc","track":"4"}}]}`
	if err := os.WriteFile(filepath.Join(cacheDir, "custom-metadata.json"), []byte(cache), 0600); err != nil { t.Fatal(err) }
	tracks, _, err := loadCustomTracks(root, "custom-metadata")
	if err != nil { t.Fatal(err) }
	if len(tracks) != 1 { t.Fatalf("got %d tracks; want 1", len(tracks)) }
	track := tracks[0]
	if track.Title != "Manual title" || track.Artist != "Manual artist" || track.MainArtist != "Manual artist" || track.Album != "Manual album" || track.AlbumArtist != "Album artist" {
		t.Fatalf("manual metadata was not applied to track identity and path fields: %#v", track)
	}
	if track.MetadataOverrides["composer"] != "Composer Name" || track.MusicBrainzTrackID != "12345678-1234-1234-1234-123456789abc" || track.TrackNumber != 4 {
		t.Fatalf("manual metadata tags were not restored: %#v", track)
	}
}
func TestLoadCustomTracksUsesArtistCreditAsFolderArtistWhenTrackArtistIsNotOverridden(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil { t.Fatal(err) }
	cache := `{"tracks":[{"title":"Provider title","artist":"Provider artist","mainArtist":"Provider artist","release":"Provider album","youtubeId":"abcdefghijk","metadataOverrides":{"artist_credit":"Manual artist credit","album":"Manual album"}}]}`
	if err := os.WriteFile(filepath.Join(cacheDir, "credit-only.json"), []byte(cache), 0600); err != nil { t.Fatal(err) }
	tracks, _, err := loadCustomTracks(root, "credit-only")
	if err != nil { t.Fatal(err) }
	if len(tracks) != 1 { t.Fatalf("got %d tracks; want 1", len(tracks)) }
	if tracks[0].Artist != "Manual artist credit" || tracks[0].MainArtist != "Manual artist credit" || tracks[0].Album != "Manual album" {
		t.Fatalf("artist-credit override did not drive final track/folder metadata: %#v", tracks[0])
	}
}

func TestLoadCustomTracksUsesFullTitleOverrideWithoutSuffixConcatenation(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		t.Fatal(err)
	}
	cache := `{"tracks":[{"title":"オトノケ","artist":"Creepy Nuts","mainArtist":"Creepy Nuts","release":"LEGION","titleRomanized":"Otonoke","youtubeId":"abcdefghijk","titleSuffix":"Otonoke","titleSuffixType":"romanized","titleSuffixApproved":true,"fullTitleOverride":"Saitei Kaiwai - 最低界隈","filenameOverride":"saitei-custom-name"}]}`
	if err := os.WriteFile(filepath.Join(cacheDir, "custom-title.json"), []byte(cache), 0600); err != nil {
		t.Fatal(err)
	}
	tracks, _, err := loadCustomTracks(root, "custom-title")
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 {
		t.Fatalf("got %d tracks; want 1", len(tracks))
	}
	track := tracks[0]
	if track.Title != "Saitei Kaiwai - 最低界隈" {
		t.Fatalf("full title override was combined with another title: %q", track.Title)
	}
	if track.FilenameManualOverride != "saitei-custom-name" {
		t.Fatalf("filename override was not restored from the queue: %q", track.FilenameManualOverride)
	}
	if track.CleanTitle != "オトノケ" || track.OriginalTitle != "オトノケ" || track.TitleRomanized != "Otonoke" {
		t.Fatalf("original metadata was not preserved: %#v", track)
	}
}
