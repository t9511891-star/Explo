package backend

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	defer func() { if err := db.Close(); err != nil { t.Errorf("close tenant catalogue test database: %v", err) } }()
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
	env := tenant.Environment{
		UserID: "catalogue-test-user",
		Username: "catalogue-test",
		DatabaseName: "catalogue_test",
		MusicRoot: musicRoot,
		DataRoot: filepath.Join(musicRoot, "data"),
		WriteDB: db,
		ReadOnlyDB: db,
	}
	scanID, err := manager.StartScan(env)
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
	if _, err := db.ExecContext(ctx, "INSERT INTO music_album_artists (album_id, artist_id, artist_role, position) VALUES (?, ?, 'primary', 0)", albumID, mainArtistID); err != nil {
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

	albumsRecorder := httptest.NewRecorder()
	manager.HandleListAlbums(albumsRecorder, httptest.NewRequest(http.MethodGet, "/api/ui/music/catalog?view=albums", nil), env)
	if albumsRecorder.Code != http.StatusOK {
		t.Fatalf("album catalogue endpoint returned %d: %s", albumsRecorder.Code, albumsRecorder.Body.String())
	}
	var albumsResponse struct {
		Albums []catalog.AlbumSummary `json:"albums"`
		Total int `json:"total"`
	}
	if err := json.NewDecoder(albumsRecorder.Body).Decode(&albumsResponse); err != nil {
		t.Fatalf("decode album catalogue response: %v", err)
	}
	if albumsResponse.Total != 1 || len(albumsResponse.Albums) != 1 || albumsResponse.Albums[0].TrackCount != 1 {
		t.Fatalf("album catalogue response = %#v; want one album with one track", albumsResponse)
	}

	artistsRecorder := httptest.NewRecorder()
	manager.HandleListArtists(artistsRecorder, httptest.NewRequest(http.MethodGet, "/api/ui/music/catalog?view=artists", nil), env)
	if artistsRecorder.Code != http.StatusOK {
		t.Fatalf("artist catalogue endpoint returned %d: %s", artistsRecorder.Code, artistsRecorder.Body.String())
	}
	var artistsResponse struct {
		Artists []catalog.ArtistSummary `json:"artists"`
		Total int `json:"total"`
	}
	if err := json.NewDecoder(artistsRecorder.Body).Decode(&artistsResponse); err != nil {
		t.Fatalf("decode artist catalogue response: %v", err)
	}
	if artistsResponse.Total != 2 || len(artistsResponse.Artists) != 2 {
		t.Fatalf("artist catalogue response = %#v; want both primary and featured artists", artistsResponse)
	}

	potentialMatches, err := catalog.FindPotentialMatches(ctx, db, []catalog.SimilarTrackQuery{{
		Title: "Demons Shot", Artist: "aiobahn 81 & DEMONDICE", MainArtist: "aiobahn 81",
		Artists: []string{"aiobahn 81", "DEMONDICE"}, DurationMS: 210500,
	}})
	if err != nil {
		t.Fatalf("find potential duplicate tracks: %v", err)
	}
	if len(potentialMatches) != 1 || potentialMatches[0].ExistingTitle != "Demons Shot" || potentialMatches[0].Confidence != "High" {
		t.Fatalf("potential matches = %#v; want one high-confidence Demons Shot match", potentialMatches)
	}

	// A mixed scan may index files it can read, but must fail as a whole and
	// never mark older indexed tracks missing when any discovered file fails.
	writeIntegrationTestWAV(t, filepath.Join(musicRoot, "good.wav"))
	if err := os.WriteFile(filepath.Join(musicRoot, "bad.mp3"), []byte("not an MP3 file"), 0600); err != nil { t.Fatal(err) }
	failedScanID, err := manager.StartScan(env)
	if err != nil { t.Fatalf("start mixed-success catalogue scan: %v", err) }
	deadline = time.Now().Add(10 * time.Second)
	var failedStatus *catalog.ScanStatus
	for {
		failedStatus, err = catalog.LatestScan(ctx, db)
		if err != nil { t.Fatal(err) }
		if failedStatus != nil && failedStatus.ID == failedScanID && failedStatus.Status == "failed" { break }
		if time.Now().After(deadline) {
			manager.StopAll()
			t.Fatalf("mixed-success scan %d did not fail as expected: %#v", failedScanID, failedStatus)
		}
		time.Sleep(25 * time.Millisecond)
	}
	manager.StopAll()
	if !strings.Contains(failedStatus.Error, "bad.mp3") {
		t.Fatalf("failed scan did not identify the unreadable candidate: %q", failedStatus.Error)
	}
	var stillPresent int
	if err := db.QueryRowContext(ctx, "SELECT is_missing FROM music_tracks WHERE track_id = ?", trackID).Scan(&stillPresent); err != nil { t.Fatal(err) }
	if stillPresent != 0 {
		t.Fatal("failed scan incorrectly marked a previously indexed track as missing")
	}
	var goodTrackCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_tracks WHERE relative_path = ?", "good.wav").Scan(&goodTrackCount); err != nil { t.Fatal(err) }
	if goodTrackCount != 1 {
		t.Fatalf("successful file in mixed scan was not indexed: count=%d", goodTrackCount)
	}
}

func writeIntegrationTestWAV(t *testing.T, path string) {
	t.Helper()
	const sampleCount = 800
	const dataSize = sampleCount * 2
	wav := make([]byte, 44+dataSize)
	copy(wav[0:4], "RIFF")
	binary.LittleEndian.PutUint32(wav[4:8], uint32(36+dataSize))
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wav[16:20], 16)
	binary.LittleEndian.PutUint16(wav[20:22], 1)
	binary.LittleEndian.PutUint16(wav[22:24], 1)
	binary.LittleEndian.PutUint32(wav[24:28], 8000)
	binary.LittleEndian.PutUint32(wav[28:32], 16000)
	binary.LittleEndian.PutUint16(wav[32:34], 2)
	binary.LittleEndian.PutUint16(wav[34:36], 16)
	copy(wav[36:40], "data")
	binary.LittleEndian.PutUint32(wav[40:44], dataSize)
	if err := os.WriteFile(path, wav, 0600); err != nil { t.Fatal(err) }
}
