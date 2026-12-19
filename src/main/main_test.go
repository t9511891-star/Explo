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
