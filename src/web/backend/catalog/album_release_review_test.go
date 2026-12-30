package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFindCoverReleaseTrackMatchesOriginalTitleWithoutCoverArtistCredit(t *testing.T) {
	tracks := []releaseTrackCandidate{
		{title: "Original Song", artist: "Original Artist", recordingID: "123e4567-e89b-12d3-a456-426614174000", discNumber: 1, trackNumber: 1},
		{title: "Other Song", artist: "Other Artist", discNumber: 1, trackNumber: 2},
	}
	index, method := findCoverReleaseTrack("Original Song", "", 0, 0, tracks)
	if index != 0 || method != "original-title" {
		t.Fatalf("cover match = (%d, %q), want (0, original-title)", index, method)
	}
}

func TestFindCoverReleaseTrackPrefersEnteredRecordingID(t *testing.T) {
	tracks := []releaseTrackCandidate{
		{title: "Local Cover Title", artist: "Cover Performer", recordingID: "123e4567-e89b-12d3-a456-426614174000", discNumber: 1, trackNumber: 1},
		{title: "Original Song", artist: "Original Artist", recordingID: "223e4567-e89b-12d3-a456-426614174000", discNumber: 1, trackNumber: 2},
	}
	index, method := findCoverReleaseTrack("Local Cover Title", "223e4567-e89b-12d3-a456-426614174000", 0, 0, tracks)
	if index != 1 || method != "recording-id" {
		t.Fatalf("recording ID override match = (%d, %q), want (1, recording-id)", index, method)
	}
}

func TestSafeCoverFilenamePreservesUnicodeAndRemovesPathSeparators(t *testing.T) {
	if got := safeCoverFilename("歌/Artist: Title"); got != "歌Artist-Title" {
		t.Fatalf("safe cover filename = %q", got)
	}
	long := strings.Repeat("歌", 80)
	got := safeCoverFilename(long)
	if len(got) > 180 || !utf8.ValidString(got) {
		t.Fatalf("truncated cover filename is not valid UTF-8 within the byte limit: len=%d value=%q", len(got), got)
	}
}

func TestFindCoverReleaseTrackRequiresUnambiguousTitle(t *testing.T) {
	tracks := []releaseTrackCandidate{
		{title: "Same Song", artist: "Artist One", discNumber: 1, trackNumber: 1},
		{title: "Same Song", artist: "Artist Two", discNumber: 1, trackNumber: 2},
	}
	if index, method := findCoverReleaseTrack("Same Song", "", 0, 0, tracks); index != -1 || method != "" {
		t.Fatalf("ambiguous cover match = (%d, %q), want no match", index, method)
	}
	if index, method := findCoverReleaseTrack("Same Song", "", 1, 2, tracks); index != 1 || method != "original-title-and-position" {
		t.Fatalf("position-disambiguated cover match = (%d, %q), want (1, original-title-and-position)", index, method)
	}
}

func TestNormalizeReleaseText(t *testing.T) {
	got := normalizedReleaseText("  MYTH & ROID — 東京  ")
	want := normalizedReleaseText("mythroid東京")
	if got != want { t.Fatalf("normalized release text = %q, want %q", got, want) }
}

func TestCreditTextPreservesJoinPhrases(t *testing.T) {
	credit := []mbCredit{
		{Name:"Aiobahn", Join:" +81 & "},
		{Name:"DEMONDICE"},
	}
	if got, want := creditText(credit), "Aiobahn +81 & DEMONDICE"; got != want {
		t.Fatalf("creditText() = %q, want %q", got, want)
	}
}

func TestReleaseArtistIDsPreserveCompleteOrderedCredit(t *testing.T) {
 credits := []mbCredit{
  {Name: "Artist One", Join: " & ", Artist: mbArtist{ID: "123e4567-e89b-12d3-a456-426614174000", Name: "Artist One"}},
  {Name: "Artist Two", Artist: mbArtist{ID: "223e4567-e89b-12d3-a456-426614174000", Name: "Artist Two"}},
 }
 got := releaseArtistIDs(credits)
 want := "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000"
 if got != want { t.Fatalf("releaseArtistIDs() = %q, want %q", got, want) }
 parsed := releaseArtistCredits(credits)
 if len(parsed) != 2 || parsed[0].ID != "123e4567-e89b-12d3-a456-426614174000" || parsed[0].JoinPhrase != " & " || parsed[1].Name != "Artist Two" {
  t.Fatalf("releaseArtistCredits() did not preserve the full ordered credit: %#v", parsed)
 }
}

func TestReleaseArtistIDsRejectIncompleteOrInvalidCredit(t *testing.T) {
 valid := mbCredit{Artist: mbArtist{ID: "123e4567-e89b-12d3-a456-426614174000"}}
 missing := mbCredit{Artist: mbArtist{Name: "Unknown ID"}}
 invalid := mbCredit{Artist: mbArtist{ID: "not-a-uuid"}}
 if got := releaseArtistIDs([]mbCredit{valid, missing}); got != "" { t.Fatalf("incomplete credit IDs = %q, want empty", got) }
 if got := releaseArtistIDs([]mbCredit{valid, invalid}); got != "" { t.Fatalf("invalid credit IDs = %q, want empty", got) }
 if got := releaseArtistIDs(nil); got != "" { t.Fatalf("empty credit IDs = %q, want empty", got) }
}

func TestReleaseIDPattern(t *testing.T) {
	if !releaseIDPattern.MatchString("123e4567-e89b-12d3-a456-426614174000") { t.Fatal("valid release UUID rejected") }
	if releaseIDPattern.MatchString("not-a-release-id") { t.Fatal("invalid release ID accepted") }
}

func TestMatchAlbumTrackPrefersRecordingID(t *testing.T) {
	matched, evidence := matchAlbumTrack("Different local title", "Different local artist", "recording-123", "Release title", "Release artist", "recording-123", "Album artist")
	if !matched || evidence != "recording-id" {
		t.Fatalf("recording ID match = (%v, %q), want (true, recording-id)", matched, evidence)
	}
}

func TestMatchAlbumTrackRequiresCompatibleArtistForTextFallback(t *testing.T) {
	matched, evidence := matchAlbumTrack("Same title", "Wrong artist", "", "Same title", "Release artist", "", "Album artist")
	if matched || evidence != "" {
		t.Fatalf("incompatible artist text match = (%v, %q), want (false, empty)", matched, evidence)
	}
	matched, evidence = matchAlbumTrack("Same title", "Album artist", "", "Same title", "Release artist", "", "Album artist")
	if !matched || evidence != "title-and-artist" {
		t.Fatalf("album artist fallback = (%v, %q), want (true, title-and-artist)", matched, evidence)
	}
}

func TestParseMusicBrainzReleaseIncludesGroupAndTrackCredits(t *testing.T) {
	payload := []byte("{\"id\":\"123e4567-e89b-12d3-a456-426614174000\",\"title\":\"Example Album\",\"artist-credit\":[{\"name\":\"Artist\",\"artist\":{\"id\":\"artist-id\",\"name\":\"Artist\"}}],\"release-group\":{\"id\":\"group-id\",\"primary-type\":\"Album\",\"secondary-types\":[\"Compilation\"],\"first-release-date\":\"2001-02-03\"},\"media\":[{\"position\":1,\"track-count\":1,\"tracks\":[{\"id\":\"release-track-id\",\"position\":1,\"number\":\"1\",\"title\":\"Track\",\"recording\":{\"id\":\"recording-id\",\"title\":\"Track\",\"artist-credit\":[{\"name\":\"Artist\",\"artist\":{\"id\":\"artist-id\",\"name\":\"Artist\"}}]}}]}]}")
	var release mbRelease
	if err := json.Unmarshal(payload, &release); err != nil { t.Fatalf("unmarshal release: %v", err) }
	if release.ReleaseGroup.ID != "group-id" || release.ReleaseGroup.PrimaryType != "Album" || release.ReleaseGroup.FirstReleaseDate != "2001-02-03" { t.Fatalf("release group was not parsed: %#v", release.ReleaseGroup) }
	if len(release.Media) != 1 || len(release.Media[0].Tracks) != 1 { t.Fatalf("release track listing was not parsed: %#v", release.Media) }
	track := release.Media[0].Tracks[0]
	if track.ID != "release-track-id" || track.Recording.ID != "recording-id" || creditText(track.Recording.Credit) != "Artist" { t.Fatalf("recording identity/credit was not parsed: %#v", track.Recording) }
}

func TestArtistCreditMatchesDifferentJoinPhrasesButPreservesOrderedNames(t *testing.T) {
	remote := []mbCredit{
		{Name: "Aiobahn +81", Join: " feat. ", Artist: mbArtist{Name: "Aiobahn +81"}},
		{Name: "DEMONDICE", Artist: mbArtist{Name: "DEMONDICE"}},
	}
	if !artistCreditMatches("Aiobahn +81 & DEMONDICE", remote) {
		t.Fatal("equivalent ordered artist names with a different join phrase should match")
	}
	if artistCreditMatches("DEMONDICE & Aiobahn +81", remote) {
		t.Fatal("artist credit with a different artist order must not match")
	}
}

func TestArtistCreditMatchesSingleArtistNameContainingAmpersand(t *testing.T) {
	remote := []mbCredit{{Name: "MYTH & ROID", Artist: mbArtist{Name: "MYTH & ROID"}}}
	if !artistCreditMatches("MYTH & ROID", remote) {
		t.Fatal("ampersand inside a single artist name must be preserved")
	}
}

func TestMatchAlbumTrackAcceptsEquivalentJoinPhrasesWithoutRecordingID(t *testing.T) {
	matched, evidence := matchAlbumTrack("DEMON'S SHOT", "Aiobahn +81 & DEMONDICE", "", "DEMON’S SHOT", "Aiobahn +81 feat. DEMONDICE", "", "")
	if !matched || evidence != "title-and-artist" {
		t.Fatalf("equivalent artist-credit join phrase = (%v, %q), want (true, title-and-artist)", matched, evidence)
	}
}

func TestOriginalTitleForReleaseMatchUsesExplicitOriginalAndExactRomanisationSuffix(t *testing.T) {
 if got := originalTitleForReleaseMatch("原題 - Saitei Kaiwai", "別の原題", "Saitei Kaiwai"); got != "別の原題" {
  t.Fatalf("explicit original title = %q", got)
 }
 if got := originalTitleForReleaseMatch("原題 - Saitei Kaiwai", "", "Saitei Kaiwai"); got != "原題" {
  t.Fatalf("romanised suffix was not removed = %q", got)
 }
 if got := originalTitleForReleaseMatch("A - B", "", "Different Romanisation"); got != "A - B" {
  t.Fatalf("unrelated hyphenated title was modified = %q", got)
 }
}

func TestFindReleaseTrackPrefersRecordingIDThenUsesOriginalTitleAndPosition(t *testing.T) {
 tracks := []releaseTrackCandidate{
  {title:"同じ曲", artist:"Artist", recordingID:"recording-a", discNumber:1, trackNumber:1},
  {title:"同じ曲", artist:"Artist", recordingID:"recording-b", discNumber:1, trackNumber:2},
 }
 used := []bool{false,false}
 if got, by := findReleaseTrack("different local title", "different artist", "recording-b", 1, 2, tracks, used, "Artist"); got != 1 || by != "recording-id" {
  t.Fatalf("recording ID match = (%d, %q)", got, by)
 }
 used = []bool{false,false}
 originalTitle := originalTitleForReleaseMatch("同じ曲 - Onaji Kyoku", "", "Onaji Kyoku")
 if got, by := findReleaseTrack(originalTitle, "Artist", "", 1, 2, tracks, used, "Artist"); got != 1 || by != "original-title-artist-and-position" {
  t.Fatalf("original title/artist/position fallback = (%d, %q)", got, by)
 }
}

func TestReleaseTitleMatchCandidatesRecognizesOriginalScriptAndRomanisedSuffix(t *testing.T) {
 got := releaseTitleMatchCandidates("九尾 - KYUBI")
 if len(got) != 2 || got[0] != "九尾 - KYUBI" || got[1] != "九尾" {
  t.Fatalf("release title candidates = %#v, want full title and original-script prefix", got)
 }
 if got := releaseTitleMatchCandidates("Song - Another Song"); len(got) != 1 {
  t.Fatalf("Latin-only hyphenated title must remain intact, got %#v", got)
 }
 if got := releaseTitleMatchCandidates("九尾 - 別の漢字"); len(got) != 1 {
  t.Fatalf("non-Latin suffix must not be stripped, got %#v", got)
 }
}

func TestFindReleaseTrackMatchesOriginalScriptBeforeRomanisedSuffix(t *testing.T) {
 tracks := []releaseTrackCandidate{{title:"九尾", artist:"9Lana", recordingID:"recording-kyubi", discNumber:1, trackNumber:1}}
 index, evidence := findReleaseTrack("九尾 - KYUBI", "9Lana", "", 1, 1, tracks, []bool{false}, "9Lana")
 if index != 0 || evidence != "original-script-title-and-artist" {
  t.Fatalf("original-script + romanisation match = (%d, %q), want (0, original-script-title-and-artist)", index, evidence)
 }
}

func TestFindReleaseTrackLeavesAmbiguousTitleArtistMatchesUnresolved(t *testing.T) {
 tracks := []releaseTrackCandidate{
  {title:"Same", artist:"Artist", recordingID:"a", discNumber:1, trackNumber:1},
  {title:"Same", artist:"Artist", recordingID:"b", discNumber:1, trackNumber:2},
 }
 if got, by := findReleaseTrack("Same", "Artist", "", 0, 0, tracks, []bool{false,false}, "Artist"); got != -1 || by != "" {
  t.Fatalf("ambiguous title/artist fallback = (%d, %q), want unresolved", got, by)
 }
}

func TestFindReleaseTrackAcceptsUniqueTitleArtistDespiteStalePosition(t *testing.T) {
 tracks := []releaseTrackCandidate{{title:"Same", artist:"Artist", recordingID:"recording", discNumber:1, trackNumber:3}}
 if got, by := findReleaseTrack("Same", "Artist", "", 1, 1, tracks, []bool{false}, "Artist"); got != 0 || by != "original-title-and-artist" {
  t.Fatalf("unique title/artist match with stale local position = (%d, %q), want (0, original-title-and-artist)", got, by)
 }
}

func TestAlbumReleaseEvidenceHashIgnoresLocalFileSnapshotChanges(t *testing.T) {
	review := AlbumReleaseReview{
		AlbumID: 1,
		ReleaseID: "123e4567-e89b-12d3-a456-426614174000",
		ReleaseTitle: "Verified release",
		ReleaseArtistCredits: []MusicBrainzArtistCredit{{Name:"Artist", ID:"223e4567-e89b-12d3-a456-426614174000"}},
		Tracks: []AlbumReleaseTrackReview{{
			TrackID: 10, RelativePath: "Artist/Album/Track.flac", LocalTitle: "Track",
			LocalArtist: "Artist", Matched: true, RecordingID: "323e4567-e89b-12d3-a456-426614174000",
			MusicBrainzReleaseTrackID: "423e4567-e89b-12d3-a456-426614174000",
			FileHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		}},
	}
	first, err := albumReleaseEvidenceHash(review)
	if err != nil { t.Fatal(err) }
	if review.Tracks[0].TrackID != 10 || review.Tracks[0].RelativePath != "Artist/Album/Track.flac" {
		t.Fatalf("evidence hashing mutated authoritative track identity: %#v", review.Tracks[0])
	}
	review.Tracks[0].TrackID = 99
	review.Tracks[0].RelativePath = "Artist/Album/Track-renamed.flac"
	review.Tracks[0].FileHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	second, err := albumReleaseEvidenceHash(review)
	if err != nil { t.Fatal(err) }
	if first != second { t.Fatalf("evidence hash changed with local file snapshot: %s != %s", first, second) }
	review.Tracks[0].RecordingID = "523e4567-e89b-12d3-a456-426614174000"
	third, err := albumReleaseEvidenceHash(review)
	if err != nil { t.Fatal(err) }
	if first == third { t.Fatal("evidence hash did not change when the MusicBrainz recording identity changed") }
	review.Tracks[0].RecordingID = "323e4567-e89b-12d3-a456-426614174000"
	review.ReleaseArtistCredits[0].ID = "623e4567-e89b-12d3-a456-426614174000"
	fourth, err := albumReleaseEvidenceHash(review)
	if err != nil { t.Fatal(err) }
	if first == fourth { t.Fatal("evidence hash did not change when a manually resolved album artist ID changed") }
}

func TestSameVerifiedTrackPathSetRequiresExactAlbumTrackSet(t *testing.T) {
	left := AlbumReleaseReview{Tracks: []AlbumReleaseTrackReview{
		{RelativePath:"Artist/Album/01.flac"},
		{RelativePath:"Artist/Album/02.flac"},
	}}
	sameOrderChanged := AlbumReleaseReview{Tracks: []AlbumReleaseTrackReview{
		{RelativePath:"Artist/Album/02.flac"},
		{RelativePath:"Artist/Album/01.flac"},
	}}
	if !sameVerifiedTrackPathSet(left,sameOrderChanged) { t.Fatal("same track path set should match regardless of order") }
	different := AlbumReleaseReview{Tracks: []AlbumReleaseTrackReview{
		{RelativePath:"Artist/Album/01.flac"},
		{RelativePath:"Artist/Album/03.flac"},
	}}
	if sameVerifiedTrackPathSet(left,different) { t.Fatal("different track set must not supersede a prior verification") }
	duplicate := AlbumReleaseReview{Tracks: []AlbumReleaseTrackReview{
		{RelativePath:"Artist/Album/01.flac"},
		{RelativePath:"Artist/Album/01.flac"},
	}}
	if sameVerifiedTrackPathSet(duplicate,duplicate) { t.Fatal("duplicate paths must not be treated as an exact verified track set") }
}


func TestReleaseReviewTrackCountsRequireValidatedLiveSnapshots(t *testing.T) {
 tracks := []AlbumReleaseTrackReview{
  {Matched: true, FileHash: strings.Repeat("a", 64)},
  // A stale catalogue hash does not reach FileHash: liveReviewFileSnapshot
  // returns an empty value when the on-disk bytes differ.
  {Matched: true, FileHash: ""},
  {Matched: false, FileHash: strings.Repeat("b", 64)},
 }
 matched, stable := releaseReviewTrackCounts(tracks)
 if matched != 2 || stable != 1 {
  t.Fatalf("release review track counts = (%d matched, %d stable), want (2, 1)", matched, stable)
 }
 eligible := matched == len(tracks) && stable == len(tracks)
 if eligible { t.Fatal("album review with a stale live-file snapshot must not be eligible") }
}

func TestLiveReviewFileSnapshotComparesActualBytesWithCatalogueHash(t *testing.T) {
	root := t.TempDir()
	relative := filepath.ToSlash(filepath.Join("Artist", "Track.flac"))
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil { t.Fatal(err) }
	original := []byte("same-size original bytes")
	if err := os.WriteFile(path, original, 0600); err != nil { t.Fatal(err) }
	originalHash := sha256.Sum256(original)

	got, status := liveReviewFileSnapshot(context.Background(), root, relative, hex.EncodeToString(originalHash[:]))
	if status != "stable" || got != hex.EncodeToString(originalHash[:]) {
		t.Fatalf("unchanged live snapshot = (%q, %q), want matching stable hash", got, status)
	}

	changed := []byte("same-size changed bytes!")
	if len(changed) != len(original) { t.Fatalf("test fixture must retain equal file size: %d != %d", len(changed), len(original)) }
	if err := os.WriteFile(path, changed, 0600); err != nil { t.Fatal(err) }
	got, status = liveReviewFileSnapshot(context.Background(), root, relative, hex.EncodeToString(originalHash[:]))
	if got != "" || status != "catalogue-hash-stale" {
		t.Fatalf("same-size live file mutation = (%q, %q), want empty hash and catalogue-hash-stale", got, status)
	}

	// Once the post-imprint snapshot is persisted, the exact same live file
	// must become reviewable again. This models the metadata-only tag rewrite
	// followed by the durable evidence/catalogue snapshot refresh.
	refreshedHash := sha256.Sum256(changed)
	got, status = liveReviewFileSnapshot(context.Background(), root, relative, hex.EncodeToString(refreshedHash[:]))
	if status != "stable" || got != hex.EncodeToString(refreshedHash[:]) {
		t.Fatalf("refreshed post-imprint snapshot = (%q, %q), want matching stable hash", got, status)
	}
}

func TestLiveReviewFileSnapshotReportsUnsafeAndMissingPaths(t *testing.T) {
	root := t.TempDir()
	if got, status := liveReviewFileSnapshot(context.Background(), root, "../outside.flac", strings.Repeat("a", 64)); got != "" || status != "unsafe-path" {
		t.Fatalf("traversal path = (%q, %q), want unsafe-path", got, status)
	}
	if got, status := liveReviewFileSnapshot(context.Background(), root, "missing.flac", strings.Repeat("a", 64)); got != "" || status != "missing-file" {
		t.Fatalf("missing path = (%q, %q), want missing-file", got, status)
	}
	if got, status := liveReviewFileSnapshot(context.Background(), root, "missing.flac", ""); got != "" || status != "missing-file" {
		t.Fatalf("missing file without catalogue hash = (%q, %q), want missing-file", got, status)
	}
	present := filepath.Join(root, "present.flac")
	if err := os.WriteFile(present, []byte("present audio"), 0600); err != nil { t.Fatal(err) }
	if got, status := liveReviewFileSnapshot(context.Background(), root, "present.flac", ""); got != "" || status != "catalogue-hash-missing" {
		t.Fatalf("present file without catalogue hash = (%q, %q), want catalogue-hash-missing", got, status)
	}
}


func TestReleaseTrackArtistCreditUsesTrackRecordingThenReleaseFallback(t *testing.T) {
	releaseCredit := []mbCredit{{
		Name: "Release Artist",
		Artist: mbArtist{ID: "123e4567-e89b-12d3-a456-426614174000", Name: "Release Artist"},
	}}
	recordingCredit := []mbCredit{{
		Name: "Recording Artist",
		Artist: mbArtist{ID: "223e4567-e89b-12d3-a456-426614174000", Name: "Recording Artist"},
	}}
	trackCredit := []mbCredit{{
		Name: "Track Artist",
		Artist: mbArtist{ID: "323e4567-e89b-12d3-a456-426614174000", Name: "Track Artist"},
	}}

	if got := creditText(releaseTrackArtistCredits(mbTrack{}, releaseCredit)); got != "Release Artist" {
		t.Fatalf("missing track and recording credit fallback = %q", got)
	}
	if got := creditText(releaseTrackArtistCredits(mbTrack{Recording: mbRecording{Credit: recordingCredit}}, releaseCredit)); got != "Recording Artist" {
		t.Fatalf("recording credit fallback = %q", got)
	}
	if got := creditText(releaseTrackArtistCredits(mbTrack{Credit: trackCredit, Recording: mbRecording{Credit: recordingCredit}}, releaseCredit)); got != "Track Artist" {
		t.Fatalf("track-level credit precedence = %q", got)
	}
}


func TestInheritVerifiedReleaseArtistIDsOnlyForMatchingOrderedTrackCredits(t *testing.T) {
	review := AlbumReleaseReview{
		ReleaseArtistCredits: []MusicBrainzArtistCredit{
			{Name: "Aiobahn +81", ID: "123e4567-e89b-42d3-a456-426614174000", JoinPhrase: " & "},
			{Name: "DEMONDICE", ID: "223e4567-e89b-42d3-a456-426614174000"},
		},
		Tracks: []AlbumReleaseTrackReview{
			{ReleaseArtistCredits: []MusicBrainzArtistCredit{
				{Name: "Aiobahn +81", JoinPhrase: " & "},
				{Name: "DEMONDICE"},
			}},
			{ReleaseArtistCredits: []MusicBrainzArtistCredit{
				{Name: "DEMONDICE"},
				{Name: "Aiobahn +81"},
			}},
			{ReleaseArtistCredits: []MusicBrainzArtistCredit{
				{Name: "Aiobahn +81", ID: "323e4567-e89b-42d3-a456-426614174000", JoinPhrase: " & "},
				{Name: "DEMONDICE"},
			}},
		},
	}
	inheritVerifiedReleaseArtistIDs(&review)
	want := "123e4567-e89b-42d3-a456-426614174000;223e4567-e89b-42d3-a456-426614174000"
	if review.Tracks[0].ReleaseArtistIDs != want || review.Tracks[0].ReleaseArtistCredits[0].ID != "123e4567-e89b-42d3-a456-426614174000" {
		t.Fatalf("matching ordered track credit did not inherit IDs: %#v", review.Tracks[0])
	}
	if review.Tracks[1].ReleaseArtistIDs != "" || review.Tracks[1].ReleaseArtistCredits[0].ID != "" {
		t.Fatalf("reordered artist credit incorrectly inherited IDs: %#v", review.Tracks[1])
	}
	if review.Tracks[2].ReleaseArtistIDs != "" || review.Tracks[2].ReleaseArtistCredits[0].ID != "323e4567-e89b-42d3-a456-426614174000" {
		t.Fatalf("conflicting non-empty artist ID was overwritten: %#v", review.Tracks[2])
	}
}

func TestTrackScopedReleaseReviewRetainsTrackIdentityWithoutAlbum(t *testing.T) {
	review := AlbumReleaseReview{
		TrackID: 42,
		ReleaseID: "123e4567-e89b-12d3-a456-426614174000",
		ReleaseType: "Single",
		Tracks: []AlbumReleaseTrackReview{{
			TrackID: 42,
			RelativePath: "Artist/Singles/Track.flac",
			Matched: true,
			FileHash: strings.Repeat("a", 64),
		}},
		LocalTrackCount: 1,
		MatchedTrackCount: 1,
		SafeFileHashCount: 1,
		Eligible: true,
	}
	raw, err := json.Marshal(review)
	if err != nil { t.Fatal(err) }
	var restored AlbumReleaseReview
	if err := json.Unmarshal(raw, &restored); err != nil { t.Fatal(err) }
	if restored.AlbumID != 0 || restored.TrackID != 42 || len(restored.Tracks) != 1 || restored.Tracks[0].TrackID != 42 {
		t.Fatalf("standalone single review did not round-trip its track-only identity: %#v", restored)
	}
}

func TestTrackScopedReleaseEvidenceHashIgnoresCatalogueTrackID(t *testing.T) {
	review := AlbumReleaseReview{
		TrackID: 42,
		ReleaseID: "123e4567-e89b-12d3-a456-426614174000",
		ReleaseType: "Single",
		Tracks: []AlbumReleaseTrackReview{{
			TrackID: 42,
			RelativePath: "Artist/Singles/Track.flac",
			Matched: true,
			RecordingID: "223e4567-e89b-12d3-a456-426614174000",
		}},
	}
	first, err := albumReleaseEvidenceHash(review)
	if err != nil { t.Fatal(err) }
	review.TrackID = 99
	review.Tracks[0].TrackID = 99
	second, err := albumReleaseEvidenceHash(review)
	if err != nil { t.Fatal(err) }
	if first != second { t.Fatalf("evidence digest changed with catalogue-local track IDs: %s != %s", first, second) }
}



func TestVerifiedEvidenceLookupsUseDurableScopeColumns(t *testing.T) {
	// Album and track confirmations are inserted with distinct relational
	// source scopes. Snapshot refresh must query those same keys rather than
	// infer scope from a JSON payload that may have been written by older
	// Explo versions.
	if !strings.Contains(verifiedTrackEvidenceForUpdateSQL, "source_album_id=0 AND source_track_id=? AND release_id=?") {
		t.Fatalf("track evidence lookup does not use its durable source scope: %s", verifiedTrackEvidenceForUpdateSQL)
	}
	if !strings.Contains(verifiedAlbumEvidenceForUpdateSQL, "source_album_id=? AND source_track_id=0 AND release_id=?") {
		t.Fatalf("album evidence lookup does not use its durable source scope: %s", verifiedAlbumEvidenceForUpdateSQL)
	}
	if strings.Contains(verifiedAlbumEvidenceForUpdateSQL, "JSON_EXTRACT") || strings.Contains(verifiedTrackEvidenceForUpdateSQL, "JSON_EXTRACT") {
		t.Fatal("durable evidence lookup must not depend on fields inside evidence_json")
	}
}


func TestVerifiedSinglePathMayFollowOnlyMatchingImmutableIdentity(t *testing.T) {
	track := AlbumReleaseTrackReview{
		RelativePath: "Artist/Singles/Old Title.mp3",
		RecordingID: "123e4567-e89b-12d3-a456-426614174000",
		MusicBrainzReleaseTrackID: "223e4567-e89b-12d3-a456-426614174000",
	}
	if !verifiedSinglePathMayFollowCatalogueRename(track, track.RecordingID, track.MusicBrainzReleaseTrackID) {
		t.Fatal("matching recording and release-track IDs should permit following a catalogue rename")
	}
	if verifiedSinglePathMayFollowCatalogueRename(track, track.RecordingID, "323e4567-e89b-12d3-a456-426614174000") {
		t.Fatal("a conflicting release-track ID must block path reconciliation")
	}
	if verifiedSinglePathMayFollowCatalogueRename(track, "", "") {
		t.Fatal("missing current immutable IDs must block path reconciliation")
	}
	legacy := AlbumReleaseTrackReview{RelativePath: "Artist/Singles/Old Title.mp3"}
	if verifiedSinglePathMayFollowCatalogueRename(legacy, "", "") {
		t.Fatal("legacy evidence without immutable IDs must not follow a changed path")
	}
}

func TestVerifiedSinglePathRenameRequiresAtLeastOneSavedImmutableID(t *testing.T) {
	track := AlbumReleaseTrackReview{RecordingID: "123e4567-e89b-12d3-a456-426614174000"}
	if !verifiedSinglePathMayFollowCatalogueRename(track, track.RecordingID, "") {
		t.Fatal("a matching saved recording ID is sufficient to follow a safe rename")
	}
	if verifiedSinglePathMayFollowCatalogueRename(track, "223e4567-e89b-12d3-a456-426614174000", "") {
		t.Fatal("a changed recording ID must block path reconciliation")
	}
}

func TestCoverVerificationLookupIncludesEveryRelationForSourceTrack(t *testing.T) {
	if !strings.Contains(coverVerificationLookup, "FROM music_cover_song_relations cr2 WHERE cr2.source_track_id=t.track_id") {
		t.Fatal("cover verification lookup must include every durable relation belonging to the source track")
	}
	if !strings.Contains(coverVerificationLookup, "SELECT NULLIF(t.cover_relation_id, '')") {
		t.Fatal("cover verification lookup must also include the track's embedded relation ID")
	}
	if !strings.Contains(coverVerificationLookup, "ORDER BY v2.verified_at DESC,v2.verification_id DESC") {
		t.Fatal("cover verification lookup must select the latest decision across all matching relation IDs")
	}
}
