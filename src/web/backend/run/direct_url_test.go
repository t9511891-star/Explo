package run

import (
	"strings"
	"testing"
)

func TestYoutubeVideoIDFromURL(t *testing.T) {
	cases := map[string]string{
		"https://music.youtube.com/watch?v=abcdefghijk": "abcdefghijk",
		"https://www.youtube.com/watch?v=abcdefghijk&list=PL123": "abcdefghijk",
		"https://youtu.be/abcdefghijk": "abcdefghijk",
		"https://www.youtube.com/shorts/abcdefghijk": "abcdefghijk",
		"https://youtube.com/embed/abcdefghijk": "abcdefghijk",
		"https://youtube.com/live/abcdefghijk": "abcdefghijk",
	}
	for raw, want := range cases {
		got, err := youtubeVideoIDFromURL(raw)
		if err != nil || got != want {
			t.Errorf("youtubeVideoIDFromURL(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestYoutubeVideoIDFromURLRejectsUnsupportedAndMalformedLinks(t *testing.T) {
	cases := []string{
		"http://youtube.com/watch?v=abcdefghijk",
		"https://youtube.com/watch?v=short",
		"https://youtube.com/playlist?list=PL123",
		"https://youtube.com/channel/UC123",
		"https://evil.example/watch?v=abcdefghijk",
		"https://youtube.com.evil.example/watch?v=abcdefghijk",
		"https://user:pass@youtube.com/watch?v=abcdefghijk",
		"https://youtube.com:443/watch?v=abcdefghijk",
		"not a URL",
	}
	for _, raw := range cases {
		if got, err := youtubeVideoIDFromURL(raw); err == nil {
			t.Errorf("youtubeVideoIDFromURL(%q) unexpectedly accepted ID %q", raw, got)
		}
	}
}

func TestValidateDirectURLMetadata(t *testing.T) {
	valid := map[string]string{
		"artist": "New Artist",
		"album": "New Album",
		"album_artist": "Album Artist",
		"musicbrainz_track_id": "12345678-1234-1234-1234-123456789abc",
		"composer": "Composer",
	}
	if err := validateDirectURLMetadata(valid); err != nil {
		t.Fatalf("valid direct URL metadata rejected: %v", err)
	}
	for _, invalid := range []map[string]string{
		{"filename": "../outside"},
		{"musicbrainz_track_id": "not-a-uuid"},
		{"artist": "line one\nline two"},
		{"artist": strings.Repeat("x", 301)},
		{"track": "0"},
		{"disc": "side one"},
	} {
		if err := validateDirectURLMetadata(invalid); err == nil {
			t.Errorf("invalid metadata was accepted: %#v", invalid)
		}
	}
}
