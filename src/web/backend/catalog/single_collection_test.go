package catalog

import "testing"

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
