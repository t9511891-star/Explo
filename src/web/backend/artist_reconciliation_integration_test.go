package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"

	_ "github.com/go-sql-driver/mysql"
)

func newArtistReconciliationTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	db, err := sql.Open("mysql", isolatedBackendTestDSN(t, dsn, "explo_test_artist_reconcile"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(context.Background()); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(context.Background(), db); err != nil { t.Fatalf("apply tenant migrations: %v", err) }
	return db
}

func TestArtistReconciliationTransfersReferencesAndMBIDAtomically(t *testing.T) {
	db := newArtistReconciliationTestDB(t)
	ctx := context.Background()
	targetResult, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name, sort_name) VALUES ('9Lana', '9lana', '9Lana')")
	if err != nil { t.Fatal(err) }
	targetID, _ := targetResult.LastInsertId()
	sourceResult, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name, sort_name, musicbrainz_artist_id) VALUES ('9Lana', '9lana', '9Lana', '11111111-1111-4111-8111-111111111111')")
	if err != nil { t.Fatal(err) }
	sourceID, _ := sourceResult.LastInsertId()
	albumResult, err := db.ExecContext(ctx, "INSERT INTO music_albums (title, normalized_title, album_artist_id, relative_path, path_hash) VALUES ('BALALAIKA', 'balalaika', ?, 'curated/9Lana/BALALAIKA', UNHEX(SHA2('album', 256)))", sourceID)
	if err != nil { t.Fatal(err) }
	albumID, _ := albumResult.LastInsertId()
	trackResult, err := db.ExecContext(ctx, "INSERT INTO music_tracks (title, normalized_title, album_id, main_artist_id, relative_path, path_hash) VALUES ('BALALAIKA', 'balalaika', ?, ?, 'curated/9Lana/BALALAIKA/BALALAIKA.mp3', UNHEX(SHA2('track', 256)))", albumID, sourceID)
	if err != nil { t.Fatal(err) }
	trackID, _ := trackResult.LastInsertId()
	if _, err := db.ExecContext(ctx, "INSERT INTO music_track_artists (track_id, artist_id, artist_role, position) VALUES (?, ?, 'primary', 0)", trackID, sourceID); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO music_album_artists (album_id, artist_id, artist_role, position) VALUES (?, ?, 'primary', 0)", albumID, sourceID); err != nil { t.Fatal(err) }

	body, _ := json.Marshal(map[string]any{"sourceArtistId": sourceID, "canonicalArtistId": targetID, "confirm": true})
	req := httptest.NewRequest(http.MethodPost, "/api/ui/music/catalog/artist-duplicates/reconcile", strings.NewReader(string(body)))
	recorder := httptest.NewRecorder()
	env := tenant.Environment{WriteDB: db, ReadOnlyDB: db}
	catalog.NewManager().HandleArtistDuplicateReconcile(recorder, req, env)
	if recorder.Code != http.StatusOK { t.Fatalf("reconcile status = %d, body=%s", recorder.Code, recorder.Body.String()) }

	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_artists WHERE artist_id=?", sourceID).Scan(&count); err != nil { t.Fatal(err) }
	if count != 0 { t.Fatalf("source artist remains after reconciliation") }
	var mbid string
	if err := db.QueryRowContext(ctx, "SELECT musicbrainz_artist_id FROM music_artists WHERE artist_id=?", targetID).Scan(&mbid); err != nil { t.Fatal(err) }
	if mbid != "11111111-1111-4111-8111-111111111111" { t.Fatalf("canonical MBID = %q", mbid) }
	for _, query := range []string{
		"SELECT COUNT(*) FROM music_tracks WHERE track_id=? AND main_artist_id=?",
		"SELECT COUNT(*) FROM music_albums WHERE album_id=? AND album_artist_id=?",
		"SELECT COUNT(*) FROM music_track_artists WHERE track_id=? AND artist_id=?",
		"SELECT COUNT(*) FROM music_album_artists WHERE album_id=? AND artist_id=?",
	} {
		var got int
		first := any(trackID)
		if query == "SELECT COUNT(*) FROM music_albums WHERE album_id=? AND album_artist_id=?" || query == "SELECT COUNT(*) FROM music_album_artists WHERE album_id=? AND artist_id=?" { first = albumID }
		if err := db.QueryRowContext(ctx, query, first, targetID).Scan(&got); err != nil { t.Fatal(err) }
		if got != 1 { t.Errorf("relationship query %q returned %d rows, want 1", query, got) }
	}
}

func TestArtistReconciliationRejectsConflictingMBIDsWithoutChanges(t *testing.T) {
	db := newArtistReconciliationTestDB(t)
	ctx := context.Background()
	a, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name, musicbrainz_artist_id) VALUES ('Example', 'example', '11111111-1111-4111-8111-111111111111')")
	if err != nil { t.Fatal(err) }
	aID, _ := a.LastInsertId()
	b, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name, musicbrainz_artist_id) VALUES ('Example', 'example', '22222222-2222-4222-8222-222222222222')")
	if err != nil { t.Fatal(err) }
	bID, _ := b.LastInsertId()
	body, _ := json.Marshal(map[string]any{"sourceArtistId": aID, "canonicalArtistId": bID, "confirm": true})
	req := httptest.NewRequest(http.MethodPost, "/api/ui/music/catalog/artist-duplicates/reconcile", strings.NewReader(string(body)))
	recorder := httptest.NewRecorder()
	catalog.NewManager().HandleArtistDuplicateReconcile(recorder, req, tenant.Environment{WriteDB: db, ReadOnlyDB: db})
	if recorder.Code != http.StatusConflict { t.Fatalf("status = %d, want conflict; body=%s", recorder.Code, recorder.Body.String()) }
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_artists WHERE normalized_name='example'").Scan(&count); err != nil { t.Fatal(err) }
	if count != 2 { t.Fatalf("artist count = %d, want both identities retained", count) }
}

func TestArtistReconciliationRejectsOrderedCreditCollisionWithoutChanges(t *testing.T) {
	db := newArtistReconciliationTestDB(t)
	ctx := context.Background()
	a, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name) VALUES ('Example', 'example')")
	if err != nil { t.Fatal(err) }
	aID, _ := a.LastInsertId()
	b, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name) VALUES ('Example', 'example')")
	if err != nil { t.Fatal(err) }
	bID, _ := b.LastInsertId()
	al, err := db.ExecContext(ctx, "INSERT INTO music_albums (title, normalized_title, relative_path, path_hash) VALUES ('Album', 'album', 'Album', UNHEX(SHA2('album2', 256)))")
	if err != nil { t.Fatal(err) }
	albumID, _ := al.LastInsertId()
	tr, err := db.ExecContext(ctx, "INSERT INTO music_tracks (title, normalized_title, album_id, relative_path, path_hash) VALUES ('Track', 'track', ?, 'Album/Track.mp3', UNHEX(SHA2('track2', 256)))", albumID)
	if err != nil { t.Fatal(err) }
	trackID, _ := tr.LastInsertId()
	if _, err := db.ExecContext(ctx, "INSERT INTO music_track_artists (track_id, artist_id, artist_role, position) VALUES (?, ?, 'primary', 0), (?, ?, 'featured', 1)", trackID, aID, trackID, bID); err != nil { t.Fatal(err) }
	body, _ := json.Marshal(map[string]any{"sourceArtistId": aID, "canonicalArtistId": bID, "confirm": true})
	req := httptest.NewRequest(http.MethodPost, "/api/ui/music/catalog/artist-duplicates/reconcile", strings.NewReader(string(body)))
	recorder := httptest.NewRecorder()
	catalog.NewManager().HandleArtistDuplicateReconcile(recorder, req, tenant.Environment{WriteDB: db, ReadOnlyDB: db})
	if recorder.Code != http.StatusConflict { t.Fatalf("status = %d, want conflict; body=%s", recorder.Code, recorder.Body.String()) }
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_track_artists WHERE track_id=?", trackID).Scan(&count); err != nil { t.Fatal(err) }
	if count != 2 { t.Fatalf("credit rows = %d, want unchanged two rows", count) }
}


func TestArtistDuplicateListIncludesAffectedTrackAndAlbumPreview(t *testing.T) {
	db := newArtistReconciliationTestDB(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name) VALUES ('9Lana', '9lana')"); err != nil { t.Fatal(err) }
	}
	artistID, err := func() (int64, error) {
		var id int64
		err := db.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE normalized_name='9lana' ORDER BY artist_id LIMIT 1").Scan(&id)
		return id, err
	}()
	if err != nil { t.Fatal(err) }
	albumResult, err := db.ExecContext(ctx, "INSERT INTO music_albums (title, normalized_title, album_artist_id, relative_path, path_hash) VALUES ('BALALAIKA', 'balalaika', ?, 'curated/9Lana/BALALAIKA', UNHEX(SHA2('preview-album', 256)))", artistID)
	if err != nil { t.Fatal(err) }
	albumID, _ := albumResult.LastInsertId()
	trackResult, err := db.ExecContext(ctx, "INSERT INTO music_tracks (title, normalized_title, album_id, main_artist_id, relative_path, path_hash) VALUES ('BALALAIKA', 'balalaika', ?, ?, 'curated/9Lana/BALALAIKA/BALALAIKA.mp3', UNHEX(SHA2('preview-track', 256)))", albumID, artistID)
	if err != nil { t.Fatal(err) }
	trackID, _ := trackResult.LastInsertId()

	req := httptest.NewRequest(http.MethodGet, "/api/ui/music/catalog/artist-duplicates", nil)
	recorder := httptest.NewRecorder()
	catalog.NewManager().HandleArtistDuplicateList(recorder, req, tenant.Environment{ReadOnlyDB: db, WriteDB: db})
	if recorder.Code != http.StatusOK { t.Fatalf("list status = %d, body=%s", recorder.Code, recorder.Body.String()) }
	var response struct {
		Groups []struct {
			Artists []struct {
				ID int64 `json:"id"`
				Tracks []struct { ID int64 `json:"id"`; Title string `json:"title"`; Path string `json:"path"` } `json:"tracks"`
				Albums []struct { ID int64 `json:"id"`; Title string `json:"title"`; Path string `json:"path"` } `json:"albums"`
			} `json:"artists"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil { t.Fatal(err) }
	if len(response.Groups) != 1 { t.Fatalf("groups = %d, want 1", len(response.Groups)) }
	var previewFound bool
	for _, artist := range response.Groups[0].Artists {
		if artist.ID != artistID { continue }
		if len(artist.Tracks) != 1 || artist.Tracks[0].ID != trackID || artist.Tracks[0].Title != "BALALAIKA" {
			t.Fatalf("track preview = %#v", artist.Tracks)
		}
		if len(artist.Albums) != 1 || artist.Albums[0].ID != albumID || artist.Albums[0].Title != "BALALAIKA" {
			t.Fatalf("album preview = %#v", artist.Albums)
		}
		previewFound = true
	}
	if !previewFound { t.Fatal("affected artist identity was not included in duplicate group") }
}
