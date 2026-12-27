package backend

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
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


func TestHistoricalVerifiedSinglesMigrateWithoutMergingDuplicateReleaseRows(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_historical_verified_singles")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatalf("apply current tenant migrations: %v", err) }

	// Recreate the version-4 schema so this test exercises the real version-5
	// upgrade path with historical verification evidence already present.
	_, err = db.ExecContext(ctx, `ALTER TABLE music_albums
		DROP INDEX uq_music_albums_catalogue_identity,
		DROP INDEX idx_music_albums_path_hash,
		DROP INDEX idx_music_albums_release_type,
		DROP COLUMN catalogue_identity_hash,
		DROP COLUMN release_type,
		ADD UNIQUE KEY uq_music_albums_path_hash (path_hash)`)
	if err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DELETE FROM music_schema_migrations WHERE version=5"); err != nil { t.Fatal(err) }

	artist, err := db.ExecContext(ctx, "INSERT INTO music_artists (name,normalized_name) VALUES ('Historical Artist','historical artist')")
	if err != nil { t.Fatal(err) }
	artistID, err := artist.LastInsertId()
	if err != nil { t.Fatal(err) }
	releaseID := "12345678-1234-4234-8234-123456789abc"
	releaseGroupID := "aaaaaaaa-1234-4234-8234-123456789abc"
	albumIDs := make([]int64, 0, 2)
	for index, folder := range []string{"Old Folder A", "Old Folder B"} {
		hash := make([]byte, 32)
		hash[0] = byte(index + 1)
		album, err := db.ExecContext(ctx, "INSERT INTO music_albums (title,normalized_title,album_artist_id,album_artist_credit,musicbrainz_release_id,relative_path,path_hash) VALUES ('Historical Single','historical single',?,'Historical Artist',?,?,?)", artistID, releaseID, "Historical Artist/"+folder, hash)
		if err != nil { t.Fatal(err) }
		albumID, err := album.LastInsertId()
		if err != nil { t.Fatal(err) }
		albumIDs = append(albumIDs, albumID)
		evidence := `{"releaseType":"Single","releaseId":"` + releaseID + `","releaseGroupId":"` + releaseGroupID + `"}`
		if _, err := db.ExecContext(ctx, "INSERT INTO music_album_release_verifications (album_id,release_id,decision,release_title,release_artist_credit,evidence_json) VALUES (?,?,'verified','Historical Single','Historical Artist',?)", albumID, releaseID, evidence); err != nil { t.Fatal(err) }
	}

	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatalf("apply historical Singles migration: %v", err) }
	identities := map[string]bool{}
	for _, albumID := range albumIDs {
		var gotReleaseID, gotGroupID, releaseType, identity string
		if err := db.QueryRowContext(ctx, "SELECT musicbrainz_release_id,musicbrainz_release_group_id,release_type,HEX(catalogue_identity_hash) FROM music_albums WHERE album_id=?", albumID).Scan(&gotReleaseID,&gotGroupID,&releaseType,&identity); err != nil { t.Fatal(err) }
		if gotReleaseID != releaseID || gotGroupID != releaseGroupID || releaseType != "Single" {
			t.Fatalf("historical verified Single was not restored: release=%q group=%q type=%q", gotReleaseID, gotGroupID, releaseType)
		}
		if identity == "" || identities[identity] { t.Fatalf("album row identity is missing or collided: %q", identity) }
		identities[identity] = true
	}
	if len(identities) != 2 { t.Fatalf("duplicate release rows were merged or assigned the same identity: %#v", identities) }
}


func TestVerifiedReleaseRepairPrefersIdentityWhenOldPathIsReused(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_verified_repair_identity")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatal(err) }

	root := t.TempDir()
	oldRelative := filepath.ToSlash(filepath.Join("Artist", "Old", "01 - Track.flac"))
	newRelative := filepath.ToSlash(filepath.Join("Artist", "New", "01 - Track.flac"))
	oldPath, newPath := filepath.Join(root, filepath.FromSlash(oldRelative)), filepath.Join(root, filepath.FromSlash(newRelative))
	if err := os.MkdirAll(filepath.Dir(oldPath), 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(filepath.Dir(newPath), 0755); err != nil { t.Fatal(err) }
	wrongBytes := []byte("a different track now occupies the old path")
	if err := os.WriteFile(oldPath, wrongBytes, 0600); err != nil { t.Fatal(err) }
	verifiedBytes := []byte("the original verified track, moved without modification")
	if err := os.WriteFile(newPath, verifiedBytes, 0600); err != nil { t.Fatal(err) }
	verifiedHash := sha256.Sum256(verifiedBytes)

	env := tenant.Environment{
		UserID: "verified-repair-identity-user", Username: "verified-repair-identity",
		DatabaseName: "verified_repair_identity", MusicRoot: root,
		DataRoot: filepath.Join(root, "data"), WriteDB: db, ReadOnlyDB: db,
	}
	artistResult, err := db.ExecContext(ctx, "INSERT INTO music_artists (name,normalized_name) VALUES ('Artist','artist')")
	if err != nil { t.Fatal(err) }
	artistID, err := artistResult.LastInsertId()
	if err != nil { t.Fatal(err) }

	insertAlbum := func(title, relative, releaseID string, pathByte byte) int64 {
		t.Helper()
		pathHash := make([]byte, 32); pathHash[0] = pathByte
		result, err := db.ExecContext(ctx, "INSERT INTO music_albums (title,normalized_title,album_artist_id,album_artist_credit,musicbrainz_release_id,relative_path,path_hash) VALUES (?,?,?,?,?,?,?)",
			title, strings.ToLower(title), artistID, "Artist", releaseID, filepath.ToSlash(filepath.Dir(relative)), pathHash)
		if err != nil { t.Fatal(err) }
		id, err := result.LastInsertId()
		if err != nil { t.Fatal(err) }
		return id
	}
	const releaseID = "123e4567-e89b-42d3-a456-426614174000"
	const unrelatedReleaseID = "223e4567-e89b-42d3-a456-426614174000"
	const recordingID = "323e4567-e89b-42d3-a456-426614174000"
	const releaseTrackID = "423e4567-e89b-42d3-a456-426614174000"
	oldAlbumID := insertAlbum("Old Album", filepath.ToSlash(filepath.Dir(oldRelative)), unrelatedReleaseID, 1)
	currentAlbumID := insertAlbum("Verified Album", filepath.ToSlash(filepath.Dir(newRelative)), releaseID, 2)

	insertTrack := func(albumID int64, title, relative, recording, releaseTrack string, bytes []byte) int64 {
		t.Helper()
		digest := sha256.Sum256(bytes)
		pathHash := sha256.Sum256([]byte(relative))
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil { t.Fatal(err) }
		result, err := db.ExecContext(ctx, "INSERT INTO music_tracks (title,normalized_title,album_id,main_artist_id,artist_credit,relative_path,path_hash,file_hash,file_size,file_modified_at,musicbrainz_recording_id,musicbrainz_release_track_id) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)",
			title, strings.ToLower(title), albumID, artistID, "Artist", relative,
			pathHash[:], digest[:], info.Size(), info.ModTime().UTC().Format("2006-01-02 15:04:05.000000"), recording, releaseTrack)
		if err != nil { t.Fatal(err) }
		id, err := result.LastInsertId()
		if err != nil { t.Fatal(err) }
		return id
	}
	// The old path is now occupied by an unrelated track. The verified recording
	// exists at its new path and retains the exact reviewed bytes and identities.
	wrongTrackID := insertTrack(oldAlbumID, "Replacement Track", oldRelative,
		"523e4567-e89b-42d3-a456-426614174000", "623e4567-e89b-42d3-a456-426614174000", wrongBytes)
	currentTrackID := insertTrack(currentAlbumID, "Track", newRelative, recordingID, releaseTrackID, verifiedBytes)
	if wrongTrackID == currentTrackID { t.Fatal("fixture track IDs unexpectedly collided") }

	review := catalog.AlbumReleaseReview{
		AlbumID: oldAlbumID, ReleaseID: releaseID, ReleaseTitle: "Verified Album",
		ReleaseArtistCredit: "Artist", LocalTrackCount: 1, MatchedTrackCount: 1,
		Tracks: []catalog.AlbumReleaseTrackReview{{
			TrackID: 999, RelativePath: oldRelative, LocalTitle: "Track", LocalArtist: "Artist",
			Matched: true, RecordingID: recordingID, MusicBrainzReleaseTrackID: releaseTrackID,
			FileHash: hex.EncodeToString(verifiedHash[:]),
		}},
	}
	evidence, err := json.Marshal(review)
	if err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO music_verified_album_releases (source_album_id,release_id,release_title,release_artist_credit,evidence_json,provenance,metadata_version,verified_at) VALUES (?,?,?,?,?,'explicit_review',1,NOW())",
		oldAlbumID, releaseID, review.ReleaseTitle, review.ReleaseArtistCredit, string(evidence)); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO music_album_release_verifications (album_id,release_id,decision,release_title,release_artist_credit,evidence_json,reviewed_at) VALUES (?,?,'verified',?,?,?,NOW())",
		currentAlbumID, releaseID, review.ReleaseTitle, review.ReleaseArtistCredit, string(evidence)); err != nil { t.Fatal(err) }

	manager := catalog.NewManager()
	response := httptest.NewRecorder()
	manager.HandleVerifiedReleaseRepairCandidates(response, httptest.NewRequest(http.MethodGet,
		"/api/ui/music/catalog/album-repair/verified-candidates?includeVerified=true", nil), env)
	if response.Code != http.StatusOK { t.Fatalf("verified repair queue returned %d: %s", response.Code, response.Body.String()) }
	var payload struct { Candidates []struct {
		TrackID int64 `json:"trackId"`
		ReleaseVerification string `json:"releaseVerification"`
		VerifiedReleaseID string `json:"verifiedReleaseId"`
		RelativePath string `json:"relativePath"`
	} `json:"candidates"` }
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil { t.Fatalf("decode repair queue: %v", err) }
	if len(payload.Candidates) != 1 { t.Fatalf("repair queue returned %d candidates: %s", len(payload.Candidates), response.Body.String()) }
	candidate := payload.Candidates[0]
	if candidate.TrackID != currentTrackID || candidate.TrackID == wrongTrackID {
		t.Fatalf("queue mapped reused old path to track %d; want moved verified track %d: %#v", candidate.TrackID, currentTrackID, candidate)
	}
	if candidate.ReleaseVerification != "verified" || candidate.VerifiedReleaseID != releaseID || candidate.RelativePath != newRelative {
		t.Fatalf("moved verified track was not recognized as unchanged and verified: %#v", candidate)
	}

	scanResponse := httptest.NewRecorder()
	manager.HandleAlbumRepairScan(scanResponse, httptest.NewRequest(http.MethodPost, "/api/ui/music/catalog/album-repair/scan", nil), env)
	if scanResponse.Code != http.StatusOK { t.Fatalf("Album Repair scan returned %d: %s", scanResponse.Code, scanResponse.Body.String()) }
	var scan struct {
		VerifiedCandidates int `json:"verifiedCandidates"`
		VerifiedAndConsistent int `json:"verifiedAndConsistent"`
		NeedsRevalidation int `json:"needsRevalidation"`
		NeedsReconciliation int `json:"needsReconciliation"`
		Issues []struct { Status string `json:"status"` } `json:"issues"`
	}
	if err := json.Unmarshal(scanResponse.Body.Bytes(), &scan); err != nil { t.Fatalf("decode Album Repair scan: %v", err) }
	if scan.VerifiedCandidates != 1 || scan.VerifiedAndConsistent != 1 || scan.NeedsRevalidation != 0 || scan.NeedsReconciliation != 0 {
		t.Fatalf("Album Repair scan did not report the healthy moved verified track: %#v", scan)
	}
	bytesAfterScan, err := os.ReadFile(newPath)
	if err != nil { t.Fatal(err) }
	if string(bytesAfterScan) != string(verifiedBytes) { t.Fatal("diagnostic Album Repair scan modified the verified audio file") }
}
