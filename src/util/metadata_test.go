package util

import (
	"strings"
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
	for _, tag := range metadata {
		if strings.HasPrefix(tag, "artist=") && tag != "artist=aiobahn 81; DEMONDICE" {
			t.Fatalf("artist metadata = %q", tag)
		}
		if tag == "ARTIST_CREDIT=aiobahn 81 & DEMONDICE" {
			return
		}
	}
	t.Fatal("original artist credit metadata was not written")
}
