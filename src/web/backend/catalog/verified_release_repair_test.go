package catalog

import "testing"

func TestShouldIncludeVerifiedRepairCandidate(t *testing.T) {
	tests := []struct {
		name string
		status string
		includeVerified bool
		want bool
	}{
		{name: "hide consistent verified by default", status: "verified", want: false},
		{name: "show consistent verified when requested", status: "verified", includeVerified: true, want: true},
		{name: "keep revalidation findings visible by default", status: "needs-revalidation", want: true},
		{name: "keep reconciliation findings visible by default", status: "unresolved", want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := shouldIncludeVerifiedRepairCandidate(AlbumRepairCandidate{ReleaseVerification: test.status}, test.includeVerified)
			if got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}
