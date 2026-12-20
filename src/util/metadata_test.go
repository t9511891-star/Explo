package util

import (
	"testing"

	"explo/src/models"
)

func TestBuildFFmpegMetadataIncludesBPM(t *testing.T) {
	tests := []struct {
		name string
		file string
		want string
	}{
		{name: "MP3 uses ID3 TBPM", file: "track.mp3", want: "TBPM=128"},
		{name: "FLAC uses Vorbis BPM", file: "track.flac", want: "BPM=128"},
		{name: "Opus uses Vorbis BPM", file: "track.opus", want: "BPM=128"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := BuildffmpegMetadata(models.Track{File: test.file, BPM: 128})
			found := false
			for _, tag := range metadata {
				if tag == test.want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("metadata %#v does not contain %q", metadata, test.want)
			}
		})
	}
}

func TestBuildFFmpegMetadataPreservesIndividualArtists(t *testing.T) {
	metadata := BuildffmpegMetadata(models.Track{
		File: "track.flac",
		Artist: "aiobahn 81 & DEMONDICE",
		Artists: []string{"aiobahn 81", "DEMONDICE"},
	})
	artistFound := false
	creditFound := false
	for _, tag := range metadata {
		if tag == "artist=aiobahn 81; DEMONDICE" {
			artistFound = true
		}
		if tag == "ARTIST_CREDIT=aiobahn 81 & DEMONDICE" {
			creditFound = true
		}
	}
	if !artistFound {
		t.Fatal("individual artist names were not written")
	}
	if !creditFound {
		t.Fatal("original artist credit was not preserved")
	}
}

func TestManualMetadataWritesMusicBrainzReleaseTrackID(t *testing.T) {
	track := models.Track{File: "track.flac", MetadataOverrides: map[string]string{
		"musicbrainz_release_track_id": "12345678-1234-1234-1234-123456789abc",
	}}
	for _, tag := range BuildffmpegMetadata(track) {
		if tag == "MusicBrainz_ReleaseTrackId=12345678-1234-1234-1234-123456789abc" { return }
	}
	t.Fatal("MusicBrainz release-track ID override was not written")
}

func TestBuildFFmpegMetadataIncludesManualOverrides(t *testing.T) {
	track := models.Track{
		File: "track.flac",
		MetadataOverrides: map[string]string{
			"composer": "Composer Name",
			"performer": "Guest Performer",
			"artist_credit": "Primary Artist feat. Guest",
			"album_artist_credit": "Primary Artist",
			"language": "jpn",
		},
	}
	got := BuildffmpegMetadata(track)
	wanted := []string{
		"composer=Composer Name",
		"performer=Guest Performer",
		"ARTIST_CREDIT=Primary Artist feat. Guest",
		"ALBUMARTIST_CREDIT=Primary Artist",
		"language=jpn",
	}
	for _, want := range wanted {
		found := false
		for _, tag := range got { if tag == want { found = true; break } }
		if !found { t.Errorf("manual metadata %#v does not contain %q", got, want) }
	}
}

func TestBuildFFmpegMetadataUsesID3ArtistCreditFrameNames(t *testing.T) {
	metadata := BuildffmpegMetadata(models.Track{
		File: "track.mp3",
		Artist: "Track Artist",
		AlbumArtist: "Album Artist",
		MetadataOverrides: map[string]string{
			"artist_credit": "Track Artist feat. Guest",
			"album_artist_credit": "Album Artist",
		},
	})
	wanted := []string{"ARTIST_CREDIT=Track Artist feat. Guest", "ALBUM_ARTIST_CREDIT=Album Artist"}
	for _, want := range wanted {
		found := false
		for _, tag := range metadata { if tag == want { found = true; break } }
		if !found { t.Errorf("MP3 metadata %#v does not contain %q", metadata, want) }
	}
}
