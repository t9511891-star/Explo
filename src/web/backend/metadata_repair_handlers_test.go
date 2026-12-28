package backend

import (
	"testing"

	"explo/src/web/backend/metadatarepair"
)

func TestShouldStartMetadataRepairCatalogueScan(t *testing.T) {
	tests := []struct {
		name     string
		proposal metadatarepair.Proposal
		want     bool
	}{
		{
			name: "verified release imprint defers scan until evidence refresh",
			proposal: metadatarepair.Proposal{
				Proposed: map[string]string{
					"artist": "Verified Artist",
					"album_artist": "Verified Artist",
					"explo_verified": "1",
					"explo_verification_method": "musicbrainz-release-review",
				},
				Changes: []metadatarepair.Change{{Field: "artist"}, {Field: "album_artist"}},
			},
			want: false,
		},
		{
			name: "independent cover imprint defers scan until cover path and hash are committed",
			proposal: metadatarepair.Proposal{
				Proposed: map[string]string{"artist":"Cover Artist","album_artist":"Cover Artist","explo_is_cover":"1"},
				Changes: []metadatarepair.Change{{Field:"artist"},{Field:"album_artist"}},
			},
			want: false,
		},
		{
			name: "unchanged artist fields in proposed map do not trigger scan",
			proposal: metadatarepair.Proposal{
				Proposed: map[string]string{"artist": "Existing Artist", "album_artist": "Existing Artist", "album": "New Album"},
				Changes: []metadatarepair.Change{{Field: "album"}},
			},
			want: false,
		},
		{
			name: "manual artist change triggers scan",
			proposal: metadatarepair.Proposal{
				Proposed: map[string]string{"artist": "New Artist"},
				Changes: []metadatarepair.Change{{Field: "artist", Current: "Old Artist", Proposed: "New Artist"}},
			},
			want: true,
		},
		{
			name: "manual album artist change triggers scan",
			proposal: metadatarepair.Proposal{
				Proposed: map[string]string{"album_artist": "New Album Artist"},
				Changes: []metadatarepair.Change{{Field: "album_artist", Current: "Old Album Artist", Proposed: "New Album Artist"}},
			},
			want: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := shouldStartMetadataRepairCatalogueScan(test.proposal); got != test.want {
				t.Fatalf("shouldStartMetadataRepairCatalogueScan() = %v, want %v", got, test.want)
			}
		})
	}
}
