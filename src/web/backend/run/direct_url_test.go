package run

import "testing"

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
