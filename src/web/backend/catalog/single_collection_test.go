package catalog

import (
	"database/sql"
	"testing"
)

func TestSingleCollectionIdentityPrefersMusicBrainzArtistID(t *testing.T) {
	const mbid = "123e4567-e89b-12d3-a456-426614174000"
	if got := singleCollectionIdentity(mbid, 10); got != "mbid:"+mbid {
		t.Fatalf("MusicBrainz collection identity = %q", got)
	}
	if got := singleCollectionIdentity(mbid, 99); got != "mbid:"+mbid {
		t.Fatalf("MusicBrainz identity changed with local artist ID: %q", got)
	}
}

func TestSingleCollectionIdentityFallbackIsStableAndNotNameBased(t *testing.T) {
	first := singleCollectionIdentity("", 10)
	if first == "" || first != singleCollectionIdentity("", 10) {
		t.Fatalf("fallback collection identity is not stable: %q", first)
	}
	if first == singleCollectionIdentity("", 11) {
		t.Fatal("different artist identities received the same fallback ID")
	}
	if got := singleCollectionIdentity("not-a-uuid", 10); got != first {
		t.Fatalf("invalid MBID should use fallback: %q != %q", got, first)
	}
}

func TestSingleCollectionIDFromMetadataJSON(t *testing.T) {
	raw := `{"format":{"tags":{"EXPLO_SINGLE_COLLECTION_ID":"explo-artist:abcdef0123456789"}},"streams":[]}`
	if got := singleCollectionIDFromMetadataJSON(raw); got != "explo-artist:abcdef0123456789" {
		t.Fatalf("collection ID from ffprobe metadata = %q", got)
	}
	if got := singleCollectionIDFromMetadataJSON(`{"format":{"tags":{"title":"Song"}}}`); got != "" {
		t.Fatalf("missing collection tag should be empty, got %q", got)
	}
}


func TestVerifiedSingleCollectionIDRequiresCompleteVerificationMetadata(t *testing.T) {
	const releaseID = "123e4567-e89b-12d3-a456-426614174000"
	const collectionID = "mbid:123e4567-e89b-12d3-a456-426614174001"
	indexed := indexedAudio{
		ReleaseType: "Single",
		ExploVerified: "1",
		ExploVerificationMethod: "musicbrainz-release-review",
		MusicBrainzAlbumID: releaseID,
		ExploSingleCollectionID: collectionID,
	}
	got, ok, err := verifiedSingleCollectionID(indexed)
	if err != nil || !ok || got != collectionID {
		t.Fatalf("verified collection identity = %q, %v, %v", got, ok, err)
	}

	indexed.ExploVerified = "0"
	if _, ok, err := verifiedSingleCollectionID(indexed); err != nil || ok {
		t.Fatalf("unverified file must not seed collection identity: ok=%v err=%v", ok, err)
	}

	indexed.ExploVerified = "1"
	indexed.ExploSingleCollectionID = "explo-artist:not-a-valid-digest"
	if _, ok, err := verifiedSingleCollectionID(indexed); err == nil || !ok {
		t.Fatalf("malformed verified collection identity must be rejected: ok=%v err=%v", ok, err)
	}
}


func TestVerifiedSingleMayRemainUnassociatedWhenReleaseIDMatches(t *testing.T) {
	review := AlbumReleaseReview{ReleaseType: "Single (Compilation)", ReleaseID: "123e4567-e89b-12d3-a456-426614174000"}
	if !verifiedTrackAssociationMatches(review, 42, sql.NullInt64{}, review.ReleaseID) {
		t.Fatal("verified Single with matching per-track release ID should remain unassociated")
	}
	if verifiedTrackAssociationMatches(review, 42, sql.NullInt64{}, "123e4567-e89b-12d3-a456-426614174001") {
		t.Fatal("verified Single with a different release ID must be rejected")
	}
	if verifiedTrackAssociationMatches(review, 42, sql.NullInt64{Int64: 42, Valid: true}, "123e4567-e89b-12d3-a456-426614174001") {
		t.Fatal("verified Single attached to the expected album but carrying another track release ID must be rejected")
	}
	if verifiedTrackAssociationMatches(AlbumReleaseReview{ReleaseType: "Album", ReleaseID: review.ReleaseID}, 42, sql.NullInt64{}, review.ReleaseID) {
		t.Fatal("ordinary album must not use the standalone Single exception")
	}
	if verifiedTrackAssociationMatches(review, 42, sql.NullInt64{Int64: 99, Valid: true}, review.ReleaseID) {
		t.Fatal("a track attached to a different catalogue album must be rejected")
	}
}
