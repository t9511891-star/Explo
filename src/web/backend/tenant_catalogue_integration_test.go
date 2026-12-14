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

func TestTenantMusicCatalogueMigrations(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" {
		t.Skip("TEST_MARIADB_DSN is not configured")
	}
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_music_catalogue")
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}

	if err := tenant.ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("apply tenant catalogue migration: %v", err)
	}
	if err := tenant.ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("second tenant catalogue migration should be idempotent: %v", err)
	}

	musicRoot := t.TempDir()
	manager := catalog.NewManager()
	scanID, err := manager.StartScan(tenant.Environment{
		UserID: "catalogue-test-user",
		Username: "catalogue-test",
		DatabaseName: "catalogue_test",
		MusicRoot: musicRoot,
		DataRoot: filepath.Join(musicRoot, "data"),
		WriteDB: db,
		ReadOnlyDB: db,
	})
	if err != nil {
		t.Fatalf("start empty music catalogue scan: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, err := catalog.LatestScan(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if status != nil && status.ID == scanID && status.Status == "completed" {
			break
		}
		if time.Now().After(deadline) {
			manager.StopAll()
			t.Fatalf("catalogue scan %d did not complete: %#v", scanID, status)
		}
		time.Sleep(25 * time.Millisecond)
	}
	manager.StopAll()

	var migrationCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_schema_migrations WHERE version = 1").Scan(&migrationCount); err != nil {
		t.Fatal(err)
	}
	if migrationCount != 1 {
		t.Fatalf("migration version 1 recorded %d times; want 1", migrationCount)
	}

	result, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name) VALUES (?, ?)", "aiobahn 81", "aiobahn 81")
	if err != nil {
		t.Fatal(err)
	}
	mainArtistID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	result, err = db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name) VALUES (?, ?)", "DEMONDICE", "demondice")
	if err != nil {
		t.Fatal(err)
	}
	featuredArtistID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}

	albumPathHash := make([]byte, 32)
	albumPathHash[0] = 1
	result, err = db.ExecContext(ctx, "INSERT INTO music_albums (title, normalized_title, album_artist_id, relative_path, path_hash, curated) VALUES (?, ?, ?, ?, ?, ?)", "Demons Shot", "demons shot", mainArtistID, "non-curated/aiobahn 81/Demons Shot", albumPathHash, false)
	if err != nil {
		t.Fatal(err)
	}
	albumID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}

	trackPathHash := make([]byte, 32)
	trackPathHash[0] = 2
	result, err = db.ExecContext(ctx, "INSERT INTO music_tracks (title, normalized_title, album_id, main_artist_id, relative_path, path_hash, duration_ms, bpm) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", "Demons Shot", "demons shot", albumID, mainArtistID, "non-curated/aiobahn 81/Demons Shot/01 - Demons Shot.mp3", trackPathHash, 210000, 128)
	if err != nil {
		t.Fatal(err)
	}
	trackID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO music_track_artists (track_id, artist_id, artist_role, position) VALUES (?, ?, 'primary', 0), (?, ?, 'contributor', 1)", trackID, mainArtistID, trackID, featuredArtistID); err != nil {
		t.Fatal(err)
	}

	var artistCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_track_artists ta INNER JOIN music_artists a ON a.artist_id = ta.artist_id WHERE ta.track_id = ?", trackID).Scan(&artistCount); err != nil {
		t.Fatal(err)
	}
	if artistCount != 2 {
		t.Fatalf("track has %d artist relationships; want 2", artistCount)
	}
}
