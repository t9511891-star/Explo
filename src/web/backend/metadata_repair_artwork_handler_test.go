package backend

import (
	"bytes"
	"context"
	"database/sql"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"explo/src/web/backend/tenant"
)

func requestMetadataRepairArtwork(t *testing.T, root, relative string) *httptest.ResponseRecorder {
	t.Helper()
	env := tenant.Environment{
		UserID: "test-user", Username: "test", DatabaseName: "test_db",
		MusicRoot: root, DataRoot: t.TempDir(),
		WriteDB: &sql.DB{}, ReadOnlyDB: &sql.DB{},
	}
	ctx, err := tenant.WithContext(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "/api/ui/metadata/repair/artwork?path="+url.QueryEscape(relative), nil).WithContext(ctx)
	response := httptest.NewRecorder()
	(&Server{}).handleMetadataRepairArtwork(response, request)
	return response
}

func TestMetadataRepairArtworkServesFolderSidecarWhenTrackHasNoEmbeddedCover(t *testing.T) {
	root := t.TempDir()
	album := filepath.Join(root, "Artist", "Album")
	if err := os.MkdirAll(album, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(album, "track.mp3"), []byte("not an audio file"), 0600); err != nil {
		t.Fatal(err)
	}
	cover := []byte("sidecar-cover-bytes")
	if err := os.WriteFile(filepath.Join(album, "cover.jpg"), cover, 0600); err != nil {
		t.Fatal(err)
	}

	response := requestMetadataRepairArtwork(t, root, "Artist/Album/track.mp3")
	if response.Code != 200 {
		t.Fatalf("expected sidecar response, got %d: %s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("expected image/jpeg, got %q", got)
	}
	if !bytes.Equal(response.Body.Bytes(), cover) {
		t.Fatalf("response did not contain the sidecar artwork")
	}
}

func TestMetadataRepairArtworkRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	response := requestMetadataRepairArtwork(t, root, "../outside.mp3")
	if response.Code != 400 {
		t.Fatalf("expected traversal to be rejected with 400, got %d", response.Code)
	}
}

func TestMetadataRepairArtworkRejectsSymlinkTrack(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.mp3")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "track.mp3")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	response := requestMetadataRepairArtwork(t, root, "track.mp3")
	if response.Code != 404 {
		t.Fatalf("expected symlink track to be rejected with 404, got %d", response.Code)
	}
}
