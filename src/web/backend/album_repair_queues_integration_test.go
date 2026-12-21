package backend

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"

	_ "github.com/go-sql-driver/mysql"
)

func TestAlbumRepairQueuesReadMigratedCatalogue(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" {
		t.Skip("TEST_MARIADB_DSN is not configured")
	}
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_album_repair_queues")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatalf("apply tenant migrations: %v", err) }

	root := t.TempDir()
	env := tenant.Environment{
		UserID: "album-repair-test-user", Username: "album-repair-test",
		DatabaseName: "album_repair_test", MusicRoot: root,
		DataRoot: filepath.Join(root, "data"), WriteDB: db, ReadOnlyDB: db,
	}
	artist, err := db.ExecContext(ctx, "INSERT INTO music_artists (name,normalized_name) VALUES ('Queue Artist','queue artist')")
	if err != nil { t.Fatal(err) }
	artistID, err := artist.LastInsertId()
	if err != nil { t.Fatal(err) }
	hash := make([]byte, 32); hash[0] = 1
	album, err := db.ExecContext(ctx, "INSERT INTO music_albums (title,normalized_title,album_artist_id,album_artist_credit,relative_path,path_hash,original_date) VALUES ('Queue Album','queue album',?,'Queue Artist','Queue Artist/Queue Album',?,'2024-01-01')", artistID, hash)
	if err != nil { t.Fatal(err) }
	albumID, err := album.LastInsertId()
	if err != nil { t.Fatal(err) }
	trackHash := make([]byte, 32); trackHash[0] = 2
	_, err = db.ExecContext(ctx, "INSERT INTO music_tracks (title,normalized_title,album_id,main_artist_id,artist_credit,relative_path,path_hash) VALUES ('Queue Track','queue track',?,?,'Queue Artist','Queue Artist/Queue Album/01 - Queue Track.flac',?)", albumID, artistID, trackHash)
	if err != nil { t.Fatal(err) }

	manager := catalog.NewManager()
	groups := httptest.NewRecorder()
	manager.HandleAlbumRepairGroups(groups, httptest.NewRequest(http.MethodGet, "/api/ui/music/catalog/album-repair/groups", nil), env)
	if groups.Code != http.StatusOK { t.Fatalf("album metadata queue returned %d: %s", groups.Code, groups.Body.String()) }
	if !strings.Contains(groups.Body.String(), "Queue Album") { t.Fatalf("album metadata queue omitted inserted album: %s", groups.Body.String()) }

	candidates := httptest.NewRecorder()
	manager.HandleAlbumRepairCandidates(candidates, httptest.NewRequest(http.MethodGet, "/api/ui/music/catalog/album-repair/candidates", nil), env)
	if candidates.Code != http.StatusOK { t.Fatalf("single candidate queue returned %d: %s", candidates.Code, candidates.Body.String()) }
	if !strings.Contains(candidates.Body.String(), "Queue Track") { t.Fatalf("single candidate queue omitted inserted track: %s", candidates.Body.String()) }

	_, err = db.ExecContext(ctx, "INSERT INTO music_album_release_verifications (album_id,release_id,decision,release_title,release_artist_credit) VALUES (?,?,'verified','Queue Album','Queue Artist')", albumID, "00000000-0000-4000-8000-000000000001")
	if err != nil { t.Fatal(err) }
	hiddenVerified := httptest.NewRecorder()
	manager.HandleAlbumRepairCandidates(hiddenVerified, httptest.NewRequest(http.MethodGet, "/api/ui/music/catalog/album-repair/candidates", nil), env)
	if hiddenVerified.Code != http.StatusOK { t.Fatalf("default candidate queue returned %d: %s", hiddenVerified.Code, hiddenVerified.Body.String()) }
	if strings.Contains(hiddenVerified.Body.String(), "Queue Track") { t.Fatalf("default candidate queue unexpectedly displayed a verified release: %s", hiddenVerified.Body.String()) }
	shownVerified := httptest.NewRecorder()
	manager.HandleAlbumRepairCandidates(shownVerified, httptest.NewRequest(http.MethodGet, "/api/ui/music/catalog/album-repair/candidates?includeVerified=true", nil), env)
	if shownVerified.Code != http.StatusOK { t.Fatalf("verified candidate queue returned %d: %s", shownVerified.Code, shownVerified.Body.String()) }
	if !strings.Contains(shownVerified.Body.String(), "Queue Track") { t.Fatalf("Display Verified Releases omitted verified track: %s", shownVerified.Body.String()) }
}
