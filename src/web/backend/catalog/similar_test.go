package catalog

import "testing"

func TestCompareSimilarTrack(t *testing.T) {
	tests := []struct {
		name string
		selected SimilarTrackQuery
		existing similarTrackCandidate
		wantRelevant bool
		wantMinScore float64
	}{
		{
			name: "same recording metadata",
			selected: SimilarTrackQuery{Title: "Demons Shot", Artist: "aiobahn 81 & DEMONDICE", MainArtist: "aiobahn 81", DurationMS: 210000},
			existing: similarTrackCandidate{Title: "Demons Shot", Artist: "aiobahn 81 & DEMONDICE", MainArtist: "aiobahn 81", DurationMS: 211000},
			wantRelevant: true, wantMinScore: 0.9,
		},
		{
			name: "extended title with matching artist",
			selected: SimilarTrackQuery{Title: "DAMIDAMI", Artist: "Artist A", MainArtist: "Artist A", DurationMS: 180000},
			existing: similarTrackCandidate{Title: "Lucia EP DAMIDAMI", Artist: "Artist A", MainArtist: "Artist A", DurationMS: 181000},
			wantRelevant: true, wantMinScore: 0.8,
		},
		{
			name: "same title but unrelated artist",
			selected: SimilarTrackQuery{Title: "Demons Shot", Artist: "Different Artist", MainArtist: "Different Artist", DurationMS: 210000},
			existing: similarTrackCandidate{Title: "Demons Shot", Artist: "aiobahn 81", MainArtist: "aiobahn 81", DurationMS: 210000},
			wantRelevant: true, wantMinScore: 0.6,
		},
		{
			name: "remix or different title is not automatically considered a match",
			selected: SimilarTrackQuery{Title: "Demons Shot (Live)", Artist: "Other Artist", MainArtist: "Other Artist", DurationMS: 300000},
			existing: similarTrackCandidate{Title: "Demons Shot", Artist: "aiobahn 81", MainArtist: "aiobahn 81", DurationMS: 210000},
			wantRelevant: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			score, _, relevant := compareSimilarTrack(test.selected, test.existing)
			if relevant != test.wantRelevant {
				t.Fatalf("relevant = %v, want %v (score %.3f)", relevant, test.wantRelevant, score)
			}
			if relevant && score < test.wantMinScore {
				t.Fatalf("similarity = %.3f, want at least %.3f", score, test.wantMinScore)
			}
		})
	}
}

func TestTextSimilarity(t *testing.T) {
	if got := textSimilarity("demons shot", "demons shot"); got != 1 {
		t.Fatalf("exact title similarity = %v, want 1", got)
	}
	if got := textSimilarity("damidami", "lucia ep damidami"); got < 0.8 {
		t.Fatalf("contained title similarity = %v, want at least 0.8", got)
	}
}
