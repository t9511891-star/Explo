package util

import "testing"

func TestCoverCacheIDUsesUniqueYouTubeArtworkURLs(t *testing.T) {
	urls := []string{
		"https://yt3.googleusercontent.com/first-track=s900-c-k-c0x00ffffff-no-rj",
		"https://yt3.googleusercontent.com/second-track=s900-c-k-c0x00ffffff-no-rj",
		"https://yt3.googleusercontent.com/third-track=s900-c-k-c0x00ffffff-no-rj",
	}

	ids := make(map[string]bool, len(urls))
	for _, artworkURL := range urls {
		id := coverCacheID(artworkURL)
		if id == "" {
			t.Fatalf("coverCacheID(%q) returned an empty ID", artworkURL)
		}
		if ids[id] {
			t.Fatalf("different artwork URL %q produced a duplicate cache ID %q", artworkURL, id)
		}
		ids[id] = true

		if got := coverCacheID(artworkURL); got != id {
			t.Errorf("coverCacheID(%q) is not deterministic: got %q, want %q", artworkURL, got, id)
		}
	}
}

func TestCoverCacheIDKeepsCoverArtArchiveResolutionsSeparate(t *testing.T) {
	urls := []string{
		"https://coverartarchive.org/release/release-mbid/front",
		"https://coverartarchive.org/release/release-mbid/front-500",
		"https://coverartarchive.org/release/release-mbid/front-1200",
	}
	ids := make(map[string]bool, len(urls))
	for _, artworkURL := range urls {
		id := coverCacheID(artworkURL)
		if id == "" || ids[id] {
			t.Fatalf("Cover Art Archive resolution %q did not receive a unique cache ID: %q", artworkURL, id)
		}
		ids[id] = true
	}
}

func TestCoverCacheIDPreservesKnownProviderIDs(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "Cover Art Archive thumbnail",
			url:  "https://coverartarchive.org/release/release-mbid/front-250",
			want: "release-mbid-front-250",
		},
		{
			name: "Cover Art Archive high-resolution image",
			url:  "https://coverartarchive.org/release/release-mbid/12345-1200.jpg",
			want: "release-mbid-12345-1200",
		},
		{
			name: "Spotify",
			url:  "https://i.scdn.co/image/spotify-image-hash",
			want: "spotify-image-hash",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := coverCacheID(tt.url); got != tt.want {
				t.Errorf("coverCacheID(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}
