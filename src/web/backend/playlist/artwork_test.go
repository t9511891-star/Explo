package playlist

import "testing"

func TestCoverReleaseMBIDSupportsVersionedCacheNames(t *testing.T) {
	const mbid = "12345678-1234-4abc-9def-1234567890ab"
	tests := []struct {
		name string
		want string
	}{
		{name: mbid + ".jpg", want: mbid},
		{name: mbid + "-front-1200.jpg", want: mbid},
		{name: mbid + "-12345-1200.jpg", want: mbid},
		{name: "spotify-image-hash.jpg", want: ""},
		{name: "not-a-release-id.jpg", want: ""},
	}
	for _, test := range tests {
		if got := coverReleaseMBID(test.name); got != test.want {
			t.Errorf("coverReleaseMBID(%q) = %q, want %q", test.name, got, test.want)
		}
	}
}
