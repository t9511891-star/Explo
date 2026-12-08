package discovery

import (
	"strings"
	"testing"
)

func TestListenBrainzCoverURL(t *testing.T) {
	tests := []struct {
		name     string
		release  ReleaseMetadata
		size     string
		want     string
	}{
		{
			name: "specific CAA image",
			release: ReleaseMetadata{CaaReleaseMbid: "release-mbid", CaaID: 42},
			size: "500",
			want: "https://coverartarchive.org/release/release-mbid/42-500.jpg",
		},
		{
			name: "release front fallback",
			release: ReleaseMetadata{CaaReleaseMbid: "release-mbid"},
			size: "250",
			want: "https://coverartarchive.org/release/release-mbid/front-250",
		},
		{
			name: "no release artwork identifier",
			release: ReleaseMetadata{CaaID: 42},
			size: "500",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := listenBrainzCoverURL(tt.release, tt.size); got != tt.want {
				t.Fatalf("listenBrainzCoverURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestListenBrainzCoverURLDoesNotInventArtwork(t *testing.T) {
	got := listenBrainzCoverURL(ReleaseMetadata{}, "500")
	if strings.TrimSpace(got) != "" {
		t.Fatalf("expected no URL without a Cover Art Archive release MBID, got %q", got)
	}
}
