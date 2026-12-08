package playlist

import "testing"

func TestSuffixRegexRemovalAlwaysNormalizesAppleMusicAlbumNames(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "Example Album - EP", want: "Example Album"},
		{input: "Example Album – Single", want: "Example Album"},
		{input: "Example Album", want: "Example Album"},
		{input: "The EP Collection", want: "The EP Collection"},
	}
	for _, test := range tests {
		if got := suffixRegexRemoval(test.input); got != test.want {
			t.Errorf("suffixRegexRemoval(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}
