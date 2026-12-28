package run

import (
	"testing"

	"explo/src/web/backend/catalog"
)

func TestYouTubePlaylistIDFromURL(t *testing.T) {
	tests := []struct {
		name string
		raw string
		want string
		wantErr bool
	}{
		{name: "music playlist", raw: "https://music.youtube.com/playlist?list=PLabc_123", want: "PLabc_123"},
		{name: "youtube playlist", raw: "https://www.youtube.com/playlist?list=PLabc_123&si=ignored", want: "PLabc_123"},
		{name: "watch URL with playlist", raw: "https://youtube.com/watch?v=abcdefghijk&list=PLabc_123", want: "PLabc_123"},
		{name: "missing list", raw: "https://music.youtube.com/playlist", wantErr: true},
		{name: "video only", raw: "https://music.youtube.com/watch?v=abcdefghijk", wantErr: true},
		{name: "foreign host", raw: "https://example.com/playlist?list=PLabc", wantErr: true},
		{name: "http rejected", raw: "http://music.youtube.com/playlist?list=PLabc", wantErr: true},
		{name: "credentials rejected", raw: "https://user:pass@music.youtube.com/playlist?list=PLabc", wantErr: true},
		{name: "port rejected", raw: "https://music.youtube.com:8443/playlist?list=PLabc", wantErr: true},
		{name: "path traversal rejected", raw: "https://music.youtube.com/playlist?list=../etc/passwd", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := youtubePlaylistIDFromURL(test.raw)
			if test.wantErr {
				if err == nil { t.Fatalf("expected error, got playlist ID %q", got) }
				return
			}
			if err != nil { t.Fatal(err) }
			if got != test.want { t.Fatalf("got %q, want %q", got, test.want) }
		})
	}
}

func TestPlaylistTrackKeyNormalizesWhitespaceAndCase(t *testing.T) {
	left := playlistTrackKey("  PSYCHO  ", "Hakos   Baelz")
	right := playlistTrackKey("psycho", "hakos baelz")
	if left != right { t.Fatalf("equivalent title/artist keys differ: %q != %q", left, right) }
	if left == playlistTrackKey("PSYCHO", "Another Artist") { t.Fatal("different artists must not share a duplicate key") }
}

func TestPlaylistVersionMarkersPreventUnsafeAutomaticSkip(t *testing.T) {
	tests := []struct {
		name string
		selected string
		existing string
		want bool
	}{
		{name: "same live version", selected: "HYURIRAPAPPA (Live)", existing: "HYURIRAPAPPA Live", want: true},
		{name: "live differs from studio", selected: "HYURIRAPAPPA (Live)", existing: "HYURIRAPAPPA", want: false},
		{name: "plain title variants", selected: "syudou - Gambling", existing: "Gambling", want: true},
		{name: "remix differs from original", selected: "Song Remix", existing: "Song", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := playlistVersionMarkersCompatible(test.selected, test.existing); got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestPlaylistAlternateTitleMatchesRemainPossible(t *testing.T) {
	candidate := catalog.PotentialTrackMatch{Confidence: "High", MatchedByAlternateTitle: true}
	if playlistCandidateIsAutomaticDuplicate(candidate, "Otonoke", "オトノケ") {
		t.Fatal("a translated/romanised/original/full-title match must remain a possible match")
	}
	candidate.MatchedByAlternateTitle = false
	if !playlistCandidateIsAutomaticDuplicate(candidate, "Song (Live)", "Song Live") {
		t.Fatal("a high-confidence primary-title match with compatible version markers should retain existing auto-skip behavior")
	}
	candidate.MatchedByAlternateTitle = true
	candidate.MatchedByKanaRomanization = true
	candidate.MatchedByStrongArtist = true
	if !playlistCandidateIsAutomaticDuplicate(candidate, "Kekka Orai", "けっかおーらい") {
		t.Fatal("a high-confidence deterministic kana romanisation match with a strong artist identity should be auto-skipped")
	}
	candidate.MatchedByStrongArtist = false
	if playlistCandidateIsAutomaticDuplicate(candidate, "Kekka Orai", "けっかおーらい") {
		t.Fatal("a kana title match without a strong artist identity must remain a possible match")
	}
}

func TestPlaylistAlternateTitlesPreservesFullYouTubeTitle(t *testing.T) {
	got := playlistAlternateTitles("Otonoke", "Creepy Nuts - Otonoke [Official Music Video]")
	if len(got) != 1 || got[0] != "Creepy Nuts - Otonoke [Official Music Video]" {
		t.Fatalf("unexpected full-title alternatives: %#v", got)
	}
	if got := playlistAlternateTitles("Otonoke", " otonoke "); got != nil {
		t.Fatalf("identical full title should not be duplicated: %#v", got)
	}
}
