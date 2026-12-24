package catalog

import "testing"

func TestPreferredArtistCreditUsesPerArtistOverridesWithoutChangingCreditOrder(t *testing.T) {
	credits := []MusicBrainzArtistCredit{
		{Name: "Calliope Mori", ID: "123e4567-e89b-12d3-a456-426614174000", JoinPhrase: " & "},
		{Name: "DEMONDICE", ID: "223e4567-e89b-12d3-a456-426614174000"},
	}
	preferences := map[string]string{
		"123e4567-e89b-12d3-a456-426614174000": "Mori Calliope",
	}
	got := preferredArtistCredit(credits, preferences)
	want := "Mori Calliope & DEMONDICE"
	if got != want {
		t.Fatalf("preferredArtistCredit() = %q, want %q", got, want)
	}
}

func TestPreferredArtistCreditFallsBackToMusicBrainzNames(t *testing.T) {
	credits := []MusicBrainzArtistCredit{
		{Name: "Calliope Mori", ID: "123e4567-e89b-12d3-a456-426614174000"},
	}
	if got := preferredArtistCredit(credits, nil); got != "Calliope Mori" {
		t.Fatalf("preferredArtistCredit() = %q, want canonical MusicBrainz name", got)
	}
}
