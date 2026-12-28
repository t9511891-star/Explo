package backend

import (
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
