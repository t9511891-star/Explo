package backend

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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


	var reviewSessionTableCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'music_album_release_review_sessions'").Scan(&reviewSessionTableCount); err != nil {
		t.Fatal(err)
	}
	if reviewSessionTableCount != 1 {
		t.Fatalf("release review session table exists %d times; want 1", reviewSessionTableCount)
	}
	var reviewSessionMigrationCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_schema_migrations WHERE version = 7").Scan(&reviewSessionMigrationCount); err != nil {
		t.Fatal(err)
	}
	if reviewSessionMigrationCount != 1 {
		t.Fatalf("migration version 7 recorded %d times; want 1", reviewSessionMigrationCount)
	}

	for _, version := range []uint{8, 9, 10, 11} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_schema_migrations WHERE version = ?", version).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 { t.Fatalf("migration version %d recorded %d times; want 1", version, count) }
	}
	var durableLedgerCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='music_verified_album_releases'").Scan(&durableLedgerCount); err != nil { t.Fatal(err) }
	if durableLedgerCount != 1 { t.Fatalf("durable verified release ledger exists %d times; want 1", durableLedgerCount) }
	var releaseTrackColumnCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='music_tracks' AND column_name='musicbrainz_release_track_id'").Scan(&releaseTrackColumnCount); err != nil { t.Fatal(err) }
	if releaseTrackColumnCount != 1 { t.Fatalf("release-track identity column exists %d times; want 1", releaseTrackColumnCount) }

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

	legacyAlbumPathHash := make([]byte, 32)
	legacyAlbumPathHash[0] = 9
	legacyResult, err := db.ExecContext(ctx, "INSERT INTO music_albums (title, normalized_title, album_artist_id, relative_path, path_hash, curated) VALUES (?, ?, ?, ?, ?, ?)", "Legacy Verified", "legacy verified", mainArtistID, "non-curated/aiobahn 81/Legacy Verified", legacyAlbumPathHash, false)
	if err != nil { t.Fatal(err) }
	legacyAlbumID, err := legacyResult.LastInsertId()
	if err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO music_album_artists (album_id, artist_id, artist_role, position) VALUES (?, ?, 'primary', 0)", legacyAlbumID, mainArtistID); err != nil { t.Fatal(err) }

	legacyEvidenceBytes, err := json.Marshal(map[string]any{
		"albumId": legacyAlbumID, "releaseId": "123e4567-e89b-12d3-a456-426614174000",
		"releaseGroupId": "223e4567-e89b-12d3-a456-426614174000", "releaseType": "Single",
		"tracks": []any{}, "localTrackCount": 0,
	})
	if err != nil { t.Fatal(err) }
	legacyEvidence := string(legacyEvidenceBytes)
	if _, err := db.ExecContext(ctx, `INSERT INTO music_album_release_verifications
		(album_id,release_id,decision,release_title,release_artist_credit,release_date,
		 release_track_count,matched_track_count,evidence_json,reviewed_at)
		VALUES (?,?,'verified','Legacy Verified','aiobahn 81','2026-01-01',1,1,?,NOW())`,
		legacyAlbumID, "123e4567-e89b-12d3-a456-426614174000", legacyEvidence); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DELETE FROM music_verified_album_releases"); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DELETE FROM music_schema_migrations WHERE version=8"); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatalf("reapply legacy verified-release import migration: %v", err) }
	var importedProvenance, importedGroup, importedType string
	if err := db.QueryRowContext(ctx, `SELECT provenance,release_group_id,release_type
		FROM music_verified_album_releases WHERE source_album_id=? AND release_id=?`,
		legacyAlbumID, "123e4567-e89b-12d3-a456-426614174000").Scan(&importedProvenance,&importedGroup,&importedType); err != nil { t.Fatalf("legacy verified decision was not imported: %v", err) }
	if importedProvenance != "legacy_database" || importedGroup != "223e4567-e89b-12d3-a456-426614174000" || importedType != "Single" {
		t.Fatalf("legacy verified release import = (%q,%q,%q)", importedProvenance, importedGroup, importedType)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO music_album_release_verifications
		(album_id,release_id,decision,release_title,release_artist_credit,release_date,
		 release_track_count,matched_track_count,evidence_json,reviewed_at)
		VALUES (?,?,'verified','Legacy Without Evidence','aiobahn 81','2026-01-01',1,1,'not-json',NOW())`,
		legacyAlbumID, "323e4567-e89b-12d3-a456-426614174000"); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DELETE FROM music_schema_migrations WHERE version=11"); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatalf("reapply legacy fallback import migration: %v", err) }
	var fallbackEvidence, fallbackProvenance string
	if err := db.QueryRowContext(ctx, "SELECT evidence_json,provenance FROM music_verified_album_releases WHERE source_album_id=? AND release_id=?", legacyAlbumID, "323e4567-e89b-12d3-a456-426614174000").Scan(&fallbackEvidence,&fallbackProvenance); err != nil { t.Fatalf("malformed legacy verification was not retained: %v", err) }
	var fallbackReview map[string]any
	if err := json.Unmarshal([]byte(fallbackEvidence), &fallbackReview); err != nil { t.Fatal(err) }
	if fallbackProvenance != "legacy_database" || fallbackReview["albumId"] == nil || len(fallbackReview["tracks"].([]any)) != 0 {
		t.Fatalf("malformed legacy evidence fallback = (%q,%#v)", fallbackProvenance, fallbackReview)
	}
	// The durable ledger intentionally has no FK to catalogue albums; remove
	// this isolated migration fixture so later catalogue assertions remain scoped.
	if _, err := db.ExecContext(ctx, "DELETE FROM music_albums WHERE album_id=?", legacyAlbumID); err != nil { t.Fatal(err) }
	// A legacy record without per-track evidence may only suggest a current
	// album when both its normalized title and artist-credit text match. It
	// must still require a fresh MusicBrainz review before any reattachment.
	currentLegacyPathHash := make([]byte, 32)
	currentLegacyPathHash[0] = 10
	currentLegacyResult, err := db.ExecContext(ctx, `INSERT INTO music_albums
		(title,normalized_title,album_artist_id,album_artist_credit,relative_path,path_hash,curated)
		VALUES (?,?,?,?,?,?,?)`, "Legacy Verified","legacy verified",mainArtistID,"aiobahn 81",
		"non-curated/aiobahn 81/Legacy Verified",currentLegacyPathHash,false)
	if err != nil { t.Fatal(err) }
	currentLegacyAlbumID, err := currentLegacyResult.LastInsertId()
	if err != nil { t.Fatal(err) }
	currentLegacyTrackPathHash := make([]byte,32)
	currentLegacyTrackPathHash[0] = 11
	if _, err := db.ExecContext(ctx, `INSERT INTO music_tracks
		(title,normalized_title,artist_credit,album_id,main_artist_id,relative_path,path_hash,duration_ms)
		VALUES (?,?,?,?,?,?,?,?)`, "Legacy Track","legacy track","aiobahn 81",currentLegacyAlbumID,mainArtistID,
		"non-curated/aiobahn 81/Legacy Verified/01 - Legacy Track.mp3",currentLegacyTrackPathHash,180000); err != nil { t.Fatal(err) }
	verifiedRepairRecorder := httptest.NewRecorder()
	manager.HandleVerifiedReleaseRepairCandidates(verifiedRepairRecorder, httptest.NewRequest(http.MethodGet, "/api/ui/music/catalog/album-repair/verified-ledger", nil), env)
	if verifiedRepairRecorder.Code != http.StatusOK { t.Fatalf("verified repair queue status = %d: %s", verifiedRepairRecorder.Code, verifiedRepairRecorder.Body.String()) }
	var verifiedRepairResult struct {
		Candidates []catalog.AlbumRepairCandidate `json:"candidates"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(verifiedRepairRecorder.Body.Bytes(), &verifiedRepairResult); err != nil { t.Fatal(err) }
	if verifiedRepairResult.Total != 2 || len(verifiedRepairResult.Candidates) != 2 {
		t.Fatalf("durable legacy verification repair candidates = %#v; want one manual candidate and one unresolved record", verifiedRepairResult)
	}
	var manualCandidate, unresolvedCandidate bool
	for _, candidate := range verifiedRepairResult.Candidates {
		if candidate.ReleaseVerification != "unresolved" {
			t.Fatalf("legacy verification candidate must remain unresolved until fresh review: %#v", candidate)
		}
		if candidate.AlbumID == currentLegacyAlbumID && candidate.TrackID > 0 &&
			strings.Contains(candidate.RepairReason,"not an automatic reattachment") {
			manualCandidate = true
		}
		if candidate.AlbumID == 0 && candidate.TrackID < 0 {
			unresolvedCandidate = true
		}
	}
	if !manualCandidate || !unresolvedCandidate {
		t.Fatalf("legacy repair did not expose both safe manual candidate and unresolved fallback: %#v", verifiedRepairResult.Candidates)
	}
	// The temporary suggestion album is only fixture data for the legacy
	// repair queue; remove it before the unrelated catalogue-list assertions.
	if _, err := db.ExecContext(ctx, `DELETE FROM music_track_artists WHERE track_id IN
		(SELECT track_id FROM music_tracks WHERE album_id=?)`, currentLegacyAlbumID); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DELETE FROM music_tracks WHERE album_id=?", currentLegacyAlbumID); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DELETE FROM music_album_artists WHERE album_id=?", currentLegacyAlbumID); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DELETE FROM music_albums WHERE album_id=?", currentLegacyAlbumID); err != nil { t.Fatal(err) }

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


func TestTenantMusicCatalogueTrackDeletion(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" {
		t.Skip("TEST_MARIADB_DSN is not configured")
	}
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_track_deletion")
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close track deletion test database: %v", err)
		}
	}()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tenant.ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("apply tenant catalogue migrations: %v", err)
	}

	musicRoot := t.TempDir()
	env := tenant.Environment{
		UserID: "track-delete-user",
		Username: "track-delete",
		DatabaseName: "track_delete_test",
		MusicRoot: musicRoot,
		DataRoot: filepath.Join(musicRoot, "data"),
		WriteDB: db,
		ReadOnlyDB: db,
	}
	manager := catalog.NewManager()

	insertTrack := func(name, relativePath string, seed byte) (int64, int64, int64) {
		t.Helper()
		artistResult, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name) VALUES (?, ?)", name+" artist", name+" artist")
		if err != nil {
			t.Fatal(err)
		}
		artistID, err := artistResult.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		albumHash := make([]byte, 32)
		albumHash[0] = seed
		albumResult, err := db.ExecContext(ctx, "INSERT INTO music_albums (title, normalized_title, album_artist_id, album_artist_credit, relative_path, path_hash) VALUES (?, ?, ?, ?, ?, ?)", name+" album", name+" album", artistID, name+" artist", name, albumHash)
		if err != nil {
			t.Fatal(err)
		}
		albumID, err := albumResult.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO music_album_artists (album_id, artist_id, artist_role, position) VALUES (?, ?, 'primary', 0)", albumID, artistID); err != nil {
			t.Fatal(err)
		}
		trackHash := make([]byte, 32)
		trackHash[0] = seed + 10
		trackResult, err := db.ExecContext(ctx, "INSERT INTO music_tracks (title, normalized_title, album_id, main_artist_id, relative_path, path_hash) VALUES (?, ?, ?, ?, ?, ?)", name, name, albumID, artistID, relativePath, trackHash)
		if err != nil {
			t.Fatal(err)
		}
		trackID, err := trackResult.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO music_track_artists (track_id, artist_id, artist_role, position) VALUES (?, ?, 'primary', 0)", trackID, artistID); err != nil {
			t.Fatal(err)
		}
		return trackID, albumID, artistID
	}

	normalPath := "normal/keep-metadata.flac"
	if err := os.MkdirAll(filepath.Join(musicRoot, "normal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(musicRoot, filepath.FromSlash(normalPath)), []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	normalTrackID, _, _ := insertTrack("normal", normalPath, 1)
	normalRequest := httptest.NewRequest(http.MethodPost, "/api/ui/music/catalog/delete", strings.NewReader(`{"trackId":`+strconv.FormatInt(normalTrackID, 10)+`, "purgeFromDatabase":false}`))
	normalResponse := httptest.NewRecorder()
	manager.HandleDeleteTrack(normalResponse, normalRequest, env)
	if normalResponse.Code != http.StatusOK {
		t.Fatalf("normal track deletion returned %d: %s", normalResponse.Code, normalResponse.Body.String())
	}
	if _, err := os.Stat(filepath.Join(musicRoot, filepath.FromSlash(normalPath))); !os.IsNotExist(err) {
		t.Fatalf("normal deletion did not remove the audio file: %v", err)
	}
	var missing bool
	if err := db.QueryRowContext(ctx, "SELECT is_missing FROM music_tracks WHERE track_id = ?", normalTrackID).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if !missing {
		t.Fatal("normal deletion should retain the catalogue row marked as missing")
	}

	purgePath := "purge/remove-entirely.flac"
	if err := os.MkdirAll(filepath.Join(musicRoot, "purge"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(musicRoot, filepath.FromSlash(purgePath)), []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	purgeTrackID, purgeAlbumID, purgeArtistID := insertTrack("purge", purgePath, 2)
	playlistResult, err := db.ExecContext(ctx, "INSERT INTO music_playlists (name, source, source_id) VALUES (?, 'explo', ?)", "Deletion test", "track-delete-playlist")
	if err != nil {
		t.Fatal(err)
	}
	playlistID, err := playlistResult.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO music_playlist_tracks (playlist_id, track_id, position) VALUES (?, ?, 0)", playlistID, purgeTrackID); err != nil {
		t.Fatal(err)
	}
	purgeRequest := httptest.NewRequest(http.MethodPost, "/api/ui/music/catalog/delete", strings.NewReader(`{"trackId":`+strconv.FormatInt(purgeTrackID, 10)+`, "purgeFromDatabase":true}`))
	purgeResponse := httptest.NewRecorder()
	manager.HandleDeleteTrack(purgeResponse, purgeRequest, env)
	if purgeResponse.Code != http.StatusOK {
		t.Fatalf("database-purge deletion returned %d: %s", purgeResponse.Code, purgeResponse.Body.String())
	}
	if _, err := os.Stat(filepath.Join(musicRoot, filepath.FromSlash(purgePath))); !os.IsNotExist(err) {
		t.Fatalf("database-purge deletion did not remove the audio file: %v", err)
	}
	for _, check := range []struct {
		query string
		id int64
		label string
	}{
		{"SELECT COUNT(*) FROM music_tracks WHERE track_id = ?", purgeTrackID, "track"},
		{"SELECT COUNT(*) FROM music_playlist_tracks WHERE track_id = ?", purgeTrackID, "playlist membership"},
		{"SELECT COUNT(*) FROM music_albums WHERE album_id = ?", purgeAlbumID, "orphaned album"},
		{"SELECT COUNT(*) FROM music_artists WHERE artist_id = ?", purgeArtistID, "orphaned artist"},
	} {
		var count int
		if err := db.QueryRowContext(ctx, check.query, check.id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("database purge left %d %s record(s)", count, check.label)
		}
	}
}


func TestTenantMusicCurationAndNonCuratedPurge(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_music_curation")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func(){ if err:=db.Close();err!=nil{t.Errorf("close curation test database: %v",err)} }()
	ctx:=context.Background()
	if err:=db.PingContext(ctx);err!=nil{t.Fatal(err)}
	if err:=tenant.ApplyMigrations(ctx,db);err!=nil{t.Fatalf("apply tenant catalogue migrations: %v",err)}
	root:=t.TempDir()
	env:=tenant.Environment{UserID:"curation-test-user",Username:"curation-test",DatabaseName:"curation_test",MusicRoot:root,DataRoot:filepath.Join(root,"data"),WriteDB:db,ReadOnlyDB:db}
	manager:=catalog.NewManager()

	insert:=func(artist,album,title,relative string,curated bool,seed byte)(int64,int64,int64){
		t.Helper()
		ar,err:=db.ExecContext(ctx,"INSERT INTO music_artists (name,normalized_name) VALUES (?,?)",artist,strings.ToLower(artist));if err!=nil{t.Fatal(err)}
		artistID,err:=ar.LastInsertId();if err!=nil{t.Fatal(err)}
		albumPath:=filepath.ToSlash(filepath.Dir(relative))
		albumHash:=make([]byte,32);albumHash[0]=seed
		al,err:=db.ExecContext(ctx,"INSERT INTO music_albums (title,normalized_title,album_artist_id,album_artist_credit,relative_path,path_hash,curated) VALUES (?,?,?,?,?,?,?)",album,strings.ToLower(album),artistID,artist,albumPath,albumHash,curated);if err!=nil{t.Fatal(err)}
		albumID,err:=al.LastInsertId();if err!=nil{t.Fatal(err)}
		trackHash:=make([]byte,32);trackHash[0]=seed+50
		tr,err:=db.ExecContext(ctx,"INSERT INTO music_tracks (title,normalized_title,album_id,main_artist_id,artist_credit,relative_path,path_hash,curated) VALUES (?,?,?,?,?,?,?,?)",title,strings.ToLower(title),albumID,artistID,artist,relative,trackHash,curated);if err!=nil{t.Fatal(err)}
		trackID,err:=tr.LastInsertId();if err!=nil{t.Fatal(err)}
		return trackID,albumID,artistID
	}

	purgeRel:="non-curated/Purge Artist/Purge Album/purge-song.flac"
	purgeDir:=filepath.Join(root,"non-curated","Purge Artist","Purge Album")
	if err:=os.MkdirAll(purgeDir,0755);err!=nil{t.Fatal(err)}
	if err:=os.MkdirAll(filepath.Join(root,"non-curated","Purge Artist"),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(purgeDir,"purge-song.flac"),[]byte("purge-audio"),0600);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(purgeDir,"cover.jpg"),[]byte("album-art"),0600);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(root,"non-curated","Purge Artist","artist.jpg"),[]byte("artist-art"),0600);err!=nil{t.Fatal(err)}
	purgeTrackID,_,_:=insert("Purge Artist","Purge Album","Purge Song",purgeRel,false,1)
	pl,err:=db.ExecContext(ctx,"INSERT INTO music_playlists (name,source,source_id) VALUES ('Purge test','explo','curation-purge-test')");if err!=nil{t.Fatal(err)}
	playlistID,err:=pl.LastInsertId();if err!=nil{t.Fatal(err)}
	if _,err:=db.ExecContext(ctx,"INSERT INTO music_playlist_tracks (playlist_id,track_id,position) VALUES (?,?,0)",playlistID,purgeTrackID);err!=nil{t.Fatal(err)}

	preview:=httptest.NewRecorder()
	manager.HandlePurgePreview(preview,httptest.NewRequest(http.MethodGet,"/api/ui/music/catalog/purge-preview",nil),env)
	if preview.Code!=http.StatusOK{t.Fatalf("purge preview returned %d: %s",preview.Code,preview.Body.String())}
	var previewData struct{TrackIDs []int64 `json:"trackIds"`;Total int `json:"total"`}
	if err:=json.NewDecoder(preview.Body).Decode(&previewData);err!=nil{t.Fatal(err)}
	if previewData.Total!=1||len(previewData.TrackIDs)!=1||previewData.TrackIDs[0]!=purgeTrackID{t.Fatalf("purge preview = %#v; want exactly the non-curated track",previewData)}

	purgeBody,_:=json.Marshal(map[string]any{"trackIds":previewData.TrackIDs})
	purgeResponse:=httptest.NewRecorder()
	manager.HandlePurgeNonCurated(purgeResponse,httptest.NewRequest(http.MethodPost,"/api/ui/music/catalog/purge-non-curated",strings.NewReader(string(purgeBody))),env)
	if purgeResponse.Code!=http.StatusOK{t.Fatalf("bulk purge returned %d: %s",purgeResponse.Code,purgeResponse.Body.String())}
	if _,err:=os.Stat(filepath.Join(purgeDir,"purge-song.flac"));!os.IsNotExist(err){t.Fatalf("purge left audio file: %v",err)}
	if _,err:=os.Stat(purgeDir);!os.IsNotExist(err){t.Fatalf("purge left empty album folder/artwork: %v",err)}
	var remaining int
	if err:=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM music_tracks WHERE track_id=?",purgeTrackID).Scan(&remaining);err!=nil{t.Fatal(err)}
	if remaining!=0{t.Fatal("bulk purge left the track catalogue row")}
	if err:=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM music_playlist_tracks WHERE track_id=?",purgeTrackID).Scan(&remaining);err!=nil{t.Fatal(err)}
	if remaining!=0{t.Fatal("bulk purge left playlist membership")}
	if err:=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM music_deleted_tracks WHERE title='Purge Song' AND artist='Purge Artist' AND expires_at>NOW()").Scan(&remaining);err!=nil{t.Fatal(err)}
	if remaining!=1{t.Fatalf("deletion history contains %d matching entries; want 1",remaining)}

	curateRel:="non-curated/Curate Artist/Curate Album/curate-song.flac"
	curateDir:=filepath.Join(root,"non-curated","Curate Artist","Curate Album")
	if err:=os.MkdirAll(curateDir,0755);err!=nil{t.Fatal(err)}
	if err:=os.MkdirAll(filepath.Join(root,"non-curated","Curate Artist"),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(curateDir,"curate-song.flac"),[]byte("curate-audio"),0600);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(curateDir,"cover.jpg"),[]byte("album-cover"),0600);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(root,"non-curated","Curate Artist","artist.jpg"),[]byte("artist-cover"),0600);err!=nil{t.Fatal(err)}
	curateTrackID,albumID,_:=insert("Curate Artist","Curate Album","Curate Song",curateRel,false,2)
	secondTrackHash:=make([]byte,32);secondTrackHash[0]=99
	if _,err:=db.ExecContext(ctx,"INSERT INTO music_tracks (title,normalized_title,album_id,relative_path,path_hash,curated) VALUES ('Second Song','second song',?,?,?,0)",albumID,"non-curated/Curate Artist/Curate Album/second-song.flac",secondTrackHash);err!=nil{t.Fatal(err)}
	curateBody,_:=json.Marshal(map[string]any{"trackId":curateTrackID})
	curateResponse:=httptest.NewRecorder()
	manager.HandleCurateTrack(curateResponse,httptest.NewRequest(http.MethodPost,"/api/ui/music/catalog/curate",strings.NewReader(string(curateBody))),env)
	if curateResponse.Code!=http.StatusOK{t.Fatalf("curate track returned %d: %s",curateResponse.Code,curateResponse.Body.String())}
	newRel:="curated/Curate Artist/Curate Album/curate-song.flac"
	for _,path:=range []string{newRel,"curated/Curate Artist/artist.jpg","curated/Curate Artist/Curate Album/cover.jpg"}{
		if _,err:=os.Stat(filepath.Join(root,filepath.FromSlash(path)));err!=nil{t.Errorf("curation did not copy %s: %v",path,err)}
	}
	if _,err:=os.Stat(filepath.Join(root,filepath.FromSlash(curateRel)));!os.IsNotExist(err){t.Errorf("curation left source audio file: %v",err)}
	var storedPath string
	var curated bool
	if err:=db.QueryRowContext(ctx,"SELECT relative_path,curated FROM music_tracks WHERE track_id=?",curateTrackID).Scan(&storedPath,&curated);err!=nil{t.Fatal(err)}
	if storedPath!=newRel||!curated{t.Fatalf("curated track = (%q,%v); want (%q,true)",storedPath,curated,newRel)}
	if err:=db.QueryRowContext(ctx,"SELECT relative_path,curated FROM music_albums WHERE album_id=?",albumID).Scan(&storedPath,&curated);err!=nil{t.Fatal(err)}
	if storedPath!="non-curated/Curate Artist/Curate Album"||curated{t.Fatalf("source album = (%q,%v); expected it to remain non-curated while another track remains",storedPath,curated)}
	var curatedAlbumID int64
	if err:=db.QueryRowContext(ctx,"SELECT album_id FROM music_albums WHERE relative_path=? AND curated=1","curated/Curate Artist/Curate Album").Scan(&curatedAlbumID);err!=nil{t.Fatalf("curated album catalogue entry was not created: %v",err)}
	if err:=db.QueryRowContext(ctx,"SELECT album_id FROM music_tracks WHERE track_id=?",curateTrackID).Scan(&albumID);err!=nil{t.Fatal(err)}
	if albumID!=curatedAlbumID{t.Fatalf("curated track references album %d; want curated album %d",albumID,curatedAlbumID)}
}
