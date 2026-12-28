package backend

import (
	"database/sql"
	"errors"
	"os"
	"testing"
)

func TestStaleTrackPathOwnerRequiresExactAbsentDestination(t *testing.T) {
	const destination = "curated/Artist/Album/Track.mp3"
	tests := []struct {
		name string
		stalePath string
		destinationPath string
		destinationErr error
		want bool
	}{
		{name: "exact path is physically absent", stalePath: destination, destinationPath: destination, destinationErr: os.ErrNotExist, want: true},
		{name: "different claimed path", stalePath: "curated/Artist/Other/Track.mp3", destinationPath: destination, destinationErr: os.ErrNotExist},
		{name: "destination file exists", stalePath: destination, destinationPath: destination, destinationErr: nil},
		{name: "destination inspection denied", stalePath: destination, destinationPath: destination, destinationErr: os.ErrPermission},
		{name: "destination inspection failed for another reason", stalePath: destination, destinationPath: destination, destinationErr: errors.New("I/O error")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := staleTrackPathOwnerIsProvenMissing(test.stalePath, test.destinationPath, test.destinationErr)
			if got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestStaleAlbumPathOwnerIsProvenMissing(t *testing.T) {
	if !staleAlbumPathOwnerIsProvenMissing("Artist/Album", "Artist/Album", os.ErrNotExist) {
		t.Fatal("expected an exact absent destination to prove stale album ownership")
	}
	if staleAlbumPathOwnerIsProvenMissing("Artist/Old Album", "Artist/Album", os.ErrNotExist) {
		t.Fatal("a different recorded path must not be retired")
	}
	if staleAlbumPathOwnerIsProvenMissing("Artist/Album", "Artist/Album", nil) {
		t.Fatal("an existing destination must not be retired")
	}
	if staleAlbumPathOwnerIsProvenMissing("Artist/Album", "Artist/Album", os.ErrPermission) {
		t.Fatal("an inaccessible destination must not be treated as absent")
	}
}

func TestSameAlbumPathIdentityAllowsOnlyExactStableAlbumMatch(t *testing.T) {
	artistID := sql.NullInt64{Int64: 42, Valid: true}
	base := albumPathIdentity{
		Title: "Pandæmonium",
		AlbumArtistID: artistID,
		AlbumArtistCredit: "Hakos Baelz",
		ReleaseID: "11111111-1111-4111-8111-111111111111",
		ReleaseGroupID: "22222222-2222-4222-8222-222222222222",
		Curated: true,
	}
	tests := []struct {
		name string
		other albumPathIdentity
		want bool
	}{
		{name: "same album identity", other: base, want: true},
		{name: "case-insensitive title does not split identity", other: albumPathIdentity{Title: "PANDÆMONIUM", AlbumArtistID: artistID, AlbumArtistCredit: "Hakos Baelz", ReleaseID: base.ReleaseID, ReleaseGroupID: base.ReleaseGroupID, Curated: true}, want: true},
		{name: "different release is not merged", other: albumPathIdentity{Title: base.Title, AlbumArtistID: artistID, AlbumArtistCredit: base.AlbumArtistCredit, ReleaseID: "33333333-3333-4333-8333-333333333333", ReleaseGroupID: base.ReleaseGroupID, Curated: true}},
		{name: "different album artist is not merged", other: albumPathIdentity{Title: base.Title, AlbumArtistID: sql.NullInt64{Int64: 43, Valid: true}, AlbumArtistCredit: base.AlbumArtistCredit, ReleaseID: base.ReleaseID, ReleaseGroupID: base.ReleaseGroupID, Curated: true}},
		{name: "different partition is not merged", other: albumPathIdentity{Title: base.Title, AlbumArtistID: artistID, AlbumArtistCredit: base.AlbumArtistCredit, ReleaseID: base.ReleaseID, ReleaseGroupID: base.ReleaseGroupID, Curated: false}},
		{name: "missing release identity is not silently equated", other: albumPathIdentity{Title: base.Title, AlbumArtistID: artistID, AlbumArtistCredit: base.AlbumArtistCredit, Curated: true}},
		{name: "two albums without durable release identity are not merged", other: albumPathIdentity{Title: base.Title, AlbumArtistID: artistID, AlbumArtistCredit: base.AlbumArtistCredit, Curated: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sameAlbumPathIdentity(base, test.other); got != test.want {
				t.Fatalf("sameAlbumPathIdentity() = %v, want %v", got, test.want)
			}
		})
	}
}
	withoutReleaseIdentity := base
	withoutReleaseIdentity.ReleaseID = ""
	withoutReleaseIdentity.ReleaseGroupID = ""
	if sameAlbumPathIdentity(withoutReleaseIdentity, withoutReleaseIdentity) {
		t.Fatal("albums without a shared MusicBrainz release or release-group identity must not be merged")
	}

