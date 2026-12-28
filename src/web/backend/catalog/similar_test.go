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

func TestCompareSimilarTrackUsesTranslatedRomanisedAndFullTitleVariants(t *testing.T) {
	tests := []struct {
		name string
		selected SimilarTrackQuery
		existing similarTrackCandidate
	}{
		{
			name: "translated or romanised title matches embedded alias",
			selected: SimilarTrackQuery{Title: "Otonoke", Artist: "Creepy Nuts", MainArtist: "Creepy Nuts"},
			existing: similarTrackCandidate{Title: "オトノケ", TitleRomanized: "Otonoke", Artist: "Creepy Nuts", MainArtist: "Creepy Nuts"},
		},
		{
			name: "full YouTube title contains the catalogue original title",
			selected: SimilarTrackQuery{Title: "Otonoke (English)", AlternateTitles: []string{"Creepy Nuts - Otonoke [Official Music Video]"}, Artist: "Creepy Nuts", MainArtist: "Creepy Nuts"},
			existing: similarTrackCandidate{Title: "オトノケ", TitleOriginal: "Otonoke", Artist: "Creepy Nuts", MainArtist: "Creepy Nuts"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			score, _, relevant, alternate, _, _ := compareSimilarTrackDetails(test.selected, test.existing)
			if !relevant {
				t.Fatalf("expected a partial match, got score %.3f", score)
			}
			if !alternate {
				t.Fatal("expected the match to be identified as an alternate-title match")
			}
		})
	}
}

func TestKanaRomanizedVariants(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "オトノケ", want: "otonoke"},
		{input: "けっかおーらい", want: "kekkaorai"},
		{input: "こっちのけんと", want: "kocchinokento"},
		{input: "キャット", want: "kyatto"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			variants := kanaRomanizedVariants(test.input)
			found := false
			for _, variant := range variants {
				if variant == test.want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("romanisation variants %#v do not include %q", variants, test.want)
			}
		})
	}
}

func TestCompareSimilarTrackMatchesKanaAndRomanizedTitlesAndArtists(t *testing.T) {
	tests := []struct {
		name     string
		selected SimilarTrackQuery
		existing similarTrackCandidate
	}{
		{
			name: "Kekka Orai with kana-only title and artist",
			selected: SimilarTrackQuery{Title: "Kekka Orai", Artist: "Kocchi no Kento", MainArtist: "Kocchi no Kento", DurationMS: 180000},
			existing: similarTrackCandidate{Title: "けっかおーらい", Artist: "こっちのけんと", MainArtist: "こっちのけんと", DurationMS: 181000},
		},
		{
			name: "Otonoke with katakana-only title",
			selected: SimilarTrackQuery{Title: "Otonoke", Artist: "Creepy Nuts", MainArtist: "Creepy Nuts", DurationMS: 175000},
			existing: similarTrackCandidate{Title: "オトノケ", Artist: "Creepy Nuts", MainArtist: "Creepy Nuts", DurationMS: 176000},
		},
		{
			name: "Otonoke embedded in a mixed-script playlist title",
			selected: SimilarTrackQuery{Title: "オトノケ(Otonoke)", Artist: "Creepy Nuts", MainArtist: "Creepy Nuts", DurationMS: 175000},
			existing: similarTrackCandidate{Title: "オトノケ", Artist: "Creepy Nuts", MainArtist: "Creepy Nuts", DurationMS: 176000},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			score, _, relevant, alternate, _, _ := compareSimilarTrackDetails(test.selected, test.existing)
			if !relevant {
				t.Fatalf("expected a cross-script partial match, got score %.3f", score)
			}
			if !alternate {
				t.Fatal("cross-script match must be marked as an alternate-title match")
			}
			_, _, _, _, kanaMatch, strongArtist := compareSimilarTrackDetails(test.selected, test.existing)
			if !kanaMatch {
				t.Fatal("expected deterministic kana romanisation to be identified")
			}
			if !strongArtist {
				t.Fatal("expected the equivalent artist identity to be recognised strongly")
			}
		})
	}
}

func TestCompareSimilarTrackMatchesKanaTitlesWithoutRomanizedTags(t *testing.T) {
	tests := []struct {
		name string
		selected SimilarTrackQuery
		existing similarTrackCandidate
	}{
		{
			name: "Kekka Orai with kana-only title and artist tags",
			selected: SimilarTrackQuery{Title: "Kekka Orai", Artist: "Kocchi no Kento", MainArtist: "Kocchi no Kento"},
			existing: similarTrackCandidate{Title: "けっかおーらい", Artist: "こっちのけんと", MainArtist: "こっちのけんと"},
		},
		{
			name: "HYURIRAPAPPA live with numeric artist suffix",
			selected: SimilarTrackQuery{Title: "HYURIRAPAPPA (Live)", Artist: "tuki.(17)", MainArtist: "tuki.(17)"},
			existing: similarTrackCandidate{Title: "ヒュリラパッパ (Live)", Artist: "tuki.", MainArtist: "tuki."},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			score, _, relevant, alternate, kanaMatch, strongArtist := compareSimilarTrackDetails(test.selected, test.existing)
			if !relevant {
				t.Fatalf("expected a deterministic cross-script match, got score %.3f", score)
			}
			if !alternate || !kanaMatch {
				t.Fatal("expected cross-script title to be marked for guarded kana matching")
			}
			if !strongArtist {
				t.Fatal("expected artist identity to match strongly")
			}
		})
	}
}

func TestNumericArtistQualifierIsRemovedBeforeCandidateLookup(t *testing.T) {
	if got := normalizeName(stripNumericArtistQualifier("tuki.(17)")); got != normalizeName("tuki.") {
		t.Fatalf("candidate lookup artist = %q, want canonical tuki. identity", got)
	}
}

func TestBestNameSimilarityHandlesNumericArtistQualifier(t *testing.T) {
	if score := bestNameSimilarity("tuki.(17)", "tuki.", ""); score != 1 {
		t.Fatalf("expected trailing numeric artist qualifier to be ignored for comparison, got %.3f", score)
	}
	if score := bestNameSimilarity("Kocchi no Kento", "こっちのけんと", ""); score != 1 {
		t.Fatalf("expected kana and romanised artist names to match, got %.3f", score)
	}
}

func TestNormalizedTitleVariantsDeduplicatesAliases(t *testing.T) {
	got := normalizedTitleVariants("Otonoke", []string{"OTONOKE", "オトノケ", ""})
	if len(got) != 2 {
		t.Fatalf("got %d normalized variants, want 2: %#v", len(got), got)
	}
}
