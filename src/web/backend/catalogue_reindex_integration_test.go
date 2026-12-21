package backend

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"

	_ "github.com/go-sql-driver/mysql"
)

func TestCatalogueReindexRebuildsFromFiles(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_catalogue_reindex")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatal(err) }
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "non-curated", "Fresh Artist"), 0755); err != nil { t.Fatal(err) }
	writeIntegrationTestWAV(t, filepath.Join(root, "non-curated", "Fresh Artist", "Fresh Track.wav"))
	env := tenant.Environment{UserID:"reindex-success-user", Username:"reindex-success", DatabaseName:"reindex_success", MusicRoot:root, DataRoot:filepath.Join(root,"data"), WriteDB:db, ReadOnlyDB:db}

	if _, err := db.ExecContext(ctx, "INSERT INTO music_artists (name,normalized_name) VALUES ('Stale Artist','stale artist')"); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO music_playlists (name,source,source_id) VALUES ('Old playlist','explo','old-playlist')"); err != nil { t.Fatal(err) }
	manager := catalog.NewManager()
	if err := manager.StartReindex(env); err != nil { t.Fatalf("start reindex: %v", err) }
	waitForReindexStatus(t, manager, env.UserID, "completed")
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_tracks WHERE relative_path=?", "non-curated/Fresh Artist/Fresh Track.wav").Scan(&count); err != nil { t.Fatal(err) }
	if count != 1 { t.Fatalf("freshly indexed track count=%d; want 1", count) }
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_artists WHERE normalized_name='stale artist'").Scan(&count); err != nil { t.Fatal(err) }
	if count != 0 { t.Fatal("reindex retained stale artist identity") }
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_playlists").Scan(&count); err != nil { t.Fatal(err) }
	if count != 0 { t.Fatal("reindex retained playlist data that cannot be reconstructed from audio tags") }
}

func TestCatalogueReindexRestoresPreviousCatalogueOnFileFailure(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_catalogue_reindex_rollback")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatal(err) }
	root := t.TempDir()
	writeIntegrationTestWAV(t, filepath.Join(root, "valid.wav"))
	if err := os.WriteFile(filepath.Join(root, "invalid.mp3"), []byte("not an audio file"), 0600); err != nil { t.Fatal(err) }
	env := tenant.Environment{UserID:"reindex-rollback-user", Username:"reindex-rollback", DatabaseName:"reindex_rollback", MusicRoot:root, DataRoot:filepath.Join(root,"data"), WriteDB:db, ReadOnlyDB:db}
	if _, err := db.ExecContext(ctx, "INSERT INTO music_artists (name,normalized_name) VALUES ('Keep Artist','keep artist')"); err != nil { t.Fatal(err) }
	manager := catalog.NewManager()
	if err := manager.StartReindex(env); err != nil { t.Fatalf("start reindex: %v", err) }
	status := waitForReindexStatus(t, manager, env.UserID, "failed")
	if status.Error == "" { t.Fatal("failed reindex did not expose its reason") }
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_artists WHERE normalized_name='keep artist'").Scan(&count); err != nil { t.Fatal(err) }
	if count != 1 { t.Fatal("failed reindex did not restore the previous artist catalogue") }
}

func waitForReindexStatus(t *testing.T, manager *catalog.Manager, userID, expected string) *catalog.ReindexStatus {
	t.Helper()
	deadline := time.Now().Add(20*time.Second)
	for time.Now().Before(deadline) {
		status := manager.ReindexStatus(userID)
		if status != nil && status.Status == expected { return status }
		time.Sleep(25*time.Millisecond)
	}
	t.Fatalf("reindex did not reach %q; latest status: %#v", expected, manager.ReindexStatus(userID))
	return nil
}
