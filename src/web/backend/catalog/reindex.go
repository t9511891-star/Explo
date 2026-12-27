package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"explo/src/audioformats"
	"explo/src/web/backend/tenant"
)

type ReindexStatus struct {
	Status string `json:"status"`
	TotalFiles int `json:"totalFiles"`
	ProcessedFiles int `json:"processedFiles"`
	Error string `json:"error,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
}

var reindexTables = []string{
	"music_album_release_verifications",
	"music_playlist_tracks",
	"music_track_artists",
	"music_album_artists",
	"music_tracks",
	"music_albums",
	"music_artists",
	"music_artist_single_collection_ids",
	"music_playlists",
	"music_deleted_tracks",
	"music_catalog_scans",
}

var reindexRestoreOrder = []string{
	"music_artists", "music_artist_single_collection_ids", "music_albums", "music_tracks", "music_track_artists",
	"music_album_artists", "music_playlists", "music_playlist_tracks",
	"music_deleted_tracks", "music_album_release_verifications", "music_catalog_scans",
}

// These tenant-owned decisions are not rebuildable catalogue data. The
// verified-release ledger is reconciled after the catalogue is rebuilt; artist
// name preferences remain untouched on success. Snapshot both so rollback
// restores the exact pre-reindex state if any later reconciliation fails.
var reindexPreservedTables = []string{
	"music_verified_album_releases",
	"music_artist_name_preferences",
	"music_album_name_preferences",
	"music_cover_song_relations",
	"music_cover_song_verifications",
}

func reindexSnapshotTables() []string {
	tables := append([]string{}, reindexPreservedTables...)
	return append(tables, reindexTables...)
}

func backupTableName(table string) string { return "music_reindex_backup_" + table }

func (m *Manager) StartReindex(env tenant.Environment) error {
	m.recoveryMu.Lock()
	defer m.recoveryMu.Unlock()
	if err := env.Validate(); err != nil { return err }
	m.mu.Lock()
	if _, exists := m.running[env.UserID]; exists {
		m.mu.Unlock()
		return ErrScanAlreadyRunning
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.running[env.UserID] = cancel
	m.done[env.UserID] = done
	if m.reindexStatus == nil { m.reindexStatus = make(map[string]*ReindexStatus) }
	delete(m.recoveryChecked, env.UserID)
	m.reindexStatus[env.UserID] = &ReindexStatus{Status:"preparing", StartedAt:time.Now().UTC()}
	m.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.running, env.UserID)
			delete(m.done, env.UserID)
			m.mu.Unlock()
			close(done)
		}()
		if err := m.runReindex(ctx, env); err != nil {
			slog.Error("tenant music catalogue reindex failed", "user_id", env.UserID, "database", env.DatabaseName, "err", err)
			m.setReindexStatus(env.UserID, "failed", err.Error(), nil)
		} else {
			now := time.Now().UTC()
			m.setReindexStatus(env.UserID, "completed", "", &now)
		}
	}()
	return nil
}

func (m *Manager) setReindexStatus(userID, status, message string, completed *time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.reindexStatus[userID]; current != nil {
		current.Status = status
		current.Error = message
		current.CompletedAt = completed
	}
}

func (m *Manager) ReindexStatus(userID string) *ReindexStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.reindexStatus[userID]
	if current == nil { return nil }
	copy := *current
	return &copy
}

func (m *Manager) runReindex(ctx context.Context, env tenant.Environment) error {
	files, _, traversalErrors, err := audioformats.WalkAudioFiles(ctx, env.MusicRoot)
	if err != nil { return fmt.Errorf("inspect music root before reindex: %w", err) }
	if len(traversalErrors) > 0 { return fmt.Errorf("refusing reindex because the music root could not be fully traversed: %s", formatScanFailureDetails(traversalErrors, len(traversalErrors))) }
	if len(files) == 0 { return fmt.Errorf("refusing reindex because no supported audio files were found; the existing catalogue was left untouched") }
	m.setReindexStatus(env.UserID, "backing-up", "", nil)
	snapshotTables := reindexSnapshotTables()
	created := make([]string, 0, len(snapshotTables))
	cleanup := func() { for _, table := range created { _, _ = env.WriteDB.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+table) } }
	for _, table := range snapshotTables {
		backup := backupTableName(table)
		var exists int
		if err := env.WriteDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?", backup).Scan(&exists); err != nil { cleanup(); return fmt.Errorf("check reindex backup table %s: %w", backup, err) }
		if exists != 0 { cleanup(); return fmt.Errorf("a previous reindex backup table %s exists; refusing to overwrite it", backup) }
		if _, err := env.WriteDB.ExecContext(ctx, "CREATE TABLE "+backup+" LIKE "+table); err != nil { cleanup(); return fmt.Errorf("create reindex backup for %s: %w", table, err) }
		created = append(created, backup)
		if _, err := env.WriteDB.ExecContext(ctx, "INSERT INTO "+backup+" SELECT * FROM "+table); err != nil { cleanup(); return fmt.Errorf("snapshot %s before reindex: %w", table, err) }
	}
	// Create the running marker before clearing the catalogue. The reset
	// transaction re-inserts this same scan ID after deleting scan history, so
	// crash recovery can distinguish a pre-reset snapshot from an interrupted
	// rebuild even if the process stops immediately after the reset commits.
	result, err := env.WriteDB.ExecContext(ctx, "INSERT INTO music_catalog_scans (status,started_at,total_files) VALUES ('running',NOW(),?)", len(files))
	if err != nil { cleanup(); return fmt.Errorf("create reindex scan record: %w", err) }
	scanID, err := result.LastInsertId()
	if err != nil {
		_, _ = env.WriteDB.ExecContext(context.Background(), "UPDATE music_catalog_scans SET status='failed',last_error=?,completed_at=NOW() WHERE status='running' AND total_files=?", "could not read reindex scan ID: "+err.Error(), len(files))
		cleanup()
		return fmt.Errorf("read reindex scan ID: %w", err)
	}

	m.setReindexStatus(env.UserID, "rebuilding", "", nil)
	tx, err := env.WriteDB.BeginTx(ctx, nil)
	if err != nil {
		_, _ = env.WriteDB.ExecContext(context.Background(), "UPDATE music_catalog_scans SET status='failed',last_error=?,completed_at=NOW() WHERE scan_id=?", "could not begin catalogue reset: "+err.Error(), scanID)
		cleanup()
		return fmt.Errorf("begin catalogue reset: %w", err)
	}
	for _, table := range reindexTables {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			_ = tx.Rollback()
			_, _ = env.WriteDB.ExecContext(context.Background(), "UPDATE music_catalog_scans SET status='failed',last_error=?,completed_at=NOW() WHERE scan_id=?", "catalogue reset failed: "+err.Error(), scanID)
			cleanup()
			return fmt.Errorf("clear %s for reindex: %w", table, err)
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO music_catalog_scans (scan_id,status,started_at,total_files) VALUES (?,'running',NOW(),?)", scanID, len(files)); err != nil {
		_ = tx.Rollback()
		_, _ = env.WriteDB.ExecContext(context.Background(), "UPDATE music_catalog_scans SET status='failed',last_error=?,completed_at=NOW() WHERE scan_id=?", "could not restore running reindex marker: "+err.Error(), scanID)
		cleanup()
		return fmt.Errorf("restore running reindex marker after catalogue reset: %w", err)
	}
	if err := tx.Commit(); err != nil { return fmt.Errorf("commit catalogue reset: %w; the recovery snapshot was retained in the tenant database", err) }

	rollback := func(cause error) error {
		restoreTx, beginErr := env.WriteDB.BeginTx(context.Background(), nil)
		if beginErr != nil { return fmt.Errorf("%v; additionally could not begin catalogue recovery: %w; database backup tables were retained", cause, beginErr) }
		for _, table := range reindexTables {
			if _, err := restoreTx.Exec("DELETE FROM "+table); err != nil { _ = restoreTx.Rollback(); return fmt.Errorf("%v; additionally could not clear partial table %s: %w; database backup tables were retained", cause, table, err) }
		}
		for _, table := range reindexRestoreOrder {
			if _, err := restoreTx.Exec("INSERT INTO "+table+" SELECT * FROM "+backupTableName(table)); err != nil { _ = restoreTx.Rollback(); return fmt.Errorf("%v; additionally could not restore %s: %w; database backup tables were retained", cause, table, err) }
		}
		for _, table := range reindexPreservedTables {
			if _, err := restoreTx.Exec("DELETE FROM "+table); err != nil { _ = restoreTx.Rollback(); return fmt.Errorf("%v; additionally could not clear preserved table %s: %w; database backup tables were retained", cause, table, err) }
			if _, err := restoreTx.Exec("INSERT INTO "+table+" SELECT * FROM "+backupTableName(table)); err != nil { _ = restoreTx.Rollback(); return fmt.Errorf("%v; additionally could not restore preserved table %s: %w; database backup tables were retained", cause, table, err) }
		}
		if err := restoreTx.Commit(); err != nil { return fmt.Errorf("%v; additionally catalogue recovery commit failed: %w; database backup tables were retained", cause, err) }
		for _, table := range created { if _, err := env.WriteDB.Exec("DROP TABLE IF EXISTS "+table); err != nil { slog.Error("could not remove restored reindex backup", "table", table, "err", err) } }
		_, _ = env.WriteDB.Exec("INSERT INTO music_catalog_scans (status,last_error,completed_at) VALUES ('failed',?,NOW())", cause.Error())
		return cause
	}

	m.mu.Lock()
	if current := m.reindexStatus[env.UserID]; current != nil { current.TotalFiles = len(files) }
	m.mu.Unlock()
	if err := m.runScan(ctx, env, scanID); err != nil { return rollback(fmt.Errorf("reindex scan failed; previous catalogue restored: %w", err)) }
	for _, table := range created {
		if _, err := env.WriteDB.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+table); err != nil {
			slog.Error("completed reindex but could not remove backup table", "table", table, "user_id", env.UserID, "err", err)
		}
	}
	return nil
}


// restoreVerifiedReleasesAfterReindex reconciles durable review evidence with
// the newly indexed catalogue. It never guesses from album names or stale IDs:
// every local track must match its prior relative path and SHA-256 snapshot,
// and all tracks in one review must resolve to one rebuilt album.
// upsertVerifiedArtistTx resolves the MusicBrainz ID first, then claims a
// single unambiguous legacy name-only row. Conflicting or ambiguous names are
// never merged by guesswork.
func upsertVerifiedArtistTx(ctx context.Context, tx *sql.Tx, name, musicBrainzID string) (int64, error) {
	name = strings.TrimSpace(name)
	musicBrainzID = strings.TrimSpace(musicBrainzID)
	if name == "" || !releaseIDPattern.MatchString(musicBrainzID) {
		return 0, errors.New("verified artist name and MusicBrainz UUID are required")
	}
	var artistID int64
	err := tx.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE musicbrainz_artist_id=? LIMIT 1 FOR UPDATE", musicBrainzID).Scan(&artistID)
	if err == nil {
		if _, err := tx.ExecContext(ctx, "UPDATE music_artists SET name=?,normalized_name=? WHERE artist_id=?", name, normalizeName(name), artistID); err != nil { return 0, err }
		return artistID, nil
	}
	if err != sql.ErrNoRows { return 0, err }

	rows, err := tx.QueryContext(ctx, "SELECT artist_id FROM music_artists WHERE normalized_name=? AND musicbrainz_artist_id IS NULL ORDER BY artist_id LIMIT 2 FOR UPDATE", normalizeName(name))
	if err != nil { return 0, err }
	var candidates []int64
	for rows.Next() {
		var candidate int64
		if err := rows.Scan(&candidate); err != nil { _ = rows.Close(); return 0, err }
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return 0, err }
	if err := rows.Close(); err != nil { return 0, err }
	if len(candidates) == 1 {
		result, err := tx.ExecContext(ctx, "UPDATE music_artists SET name=?,normalized_name=?,musicbrainz_artist_id=? WHERE artist_id=? AND musicbrainz_artist_id IS NULL", name, normalizeName(name), musicBrainzID, candidates[0])
		if err != nil { return 0, err }
		if affected, err := result.RowsAffected(); err != nil { return 0, err } else if affected == 1 { return candidates[0], nil }
		if err := tx.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE musicbrainz_artist_id=? LIMIT 1 FOR UPDATE", musicBrainzID).Scan(&artistID); err == nil { return artistID, nil }
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO music_artists (name,normalized_name,musicbrainz_artist_id) VALUES (?,?,?)", name, normalizeName(name), musicBrainzID)
	if err != nil {
		if lookupErr := tx.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE musicbrainz_artist_id=? LIMIT 1 FOR UPDATE", musicBrainzID).Scan(&artistID); lookupErr == nil { return artistID, nil }
		return 0, err
	}
	return result.LastInsertId()
}

// restoreVerifiedArtistCredits rebuilds ordered artist relationships only when
// the stored MusicBrainz credit contains a complete, valid ID for every artist.
// Incomplete credits are left to the ordinary file-metadata scanner; no names
// are split or guessed here.
func restoreVerifiedArtistCredits(ctx context.Context, tx *sql.Tx, ownerTable, ownerColumn string, ownerID int64, credits []MusicBrainzArtistCredit, creditText string) error {
	if len(credits) == 0 { return nil }
	for _, credit := range credits {
		if strings.TrimSpace(credit.Name) == "" || !releaseIDPattern.MatchString(strings.TrimSpace(credit.ID)) { return nil }
	}
	relationTable := ""
	switch ownerTable {
	case "music_tracks":
		if ownerColumn != "track_id" { return errors.New("invalid verified track artist relation target") }
		relationTable = "music_track_artists"
	case "music_albums":
		if ownerColumn != "album_id" { return errors.New("invalid verified album artist relation target") }
		relationTable = "music_album_artists"
	default:
		return errors.New("invalid verified artist relation owner")
	}
	type artistRelation struct { id int64; role string }
	relations := make([]artistRelation, 0, len(credits))
	ids := make([]string, 0, len(credits))
	for index, credit := range credits {
		artistID := strings.TrimSpace(credit.ID)
		id, err := upsertVerifiedArtistTx(ctx, tx, credit.Name, artistID)
		if err != nil { return fmt.Errorf("restore verified artist %q: %w", credit.Name, err) }
		if id <= 0 { return fmt.Errorf("restored verified artist %q has no catalogue ID", credit.Name) }
		// Every artist in an ordinary joined credit is a primary artist.
		// Only an explicit featuring join phrase makes the following artist
		// a featured contributor (for example, "Artist A feat. Artist B").
		role := "primary"
		if index > 0 && strings.Contains(strings.ToLower(credits[index-1].JoinPhrase), "feat") { role = "featured" }
		relations = append(relations, artistRelation{id:id, role:role})
		ids = append(ids, strings.ToLower(artistID))
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM "+relationTable+" WHERE "+ownerColumn+"=?", ownerID); err != nil {
		return fmt.Errorf("replace verified artist relationships: %w", err)
	}
	for position, relation := range relations {
		if _, err := tx.ExecContext(ctx, "INSERT INTO "+relationTable+" ("+ownerColumn+",artist_id,artist_role,position) VALUES (?,?,?,?)", ownerID, relation.id, relation.role, position); err != nil {
			return fmt.Errorf("save verified artist relationship at position %d: %w", position, err)
		}
	}
	if ownerTable == "music_tracks" {
		if _, err := tx.ExecContext(ctx, "UPDATE music_tracks SET main_artist_id=?,artist_credit=?,musicbrainz_artist_id=?,musicbrainz_artist_ids=? WHERE track_id=?", relations[0].id, creditText, ids[0], strings.Join(ids, ";"), ownerID); err != nil {
			return fmt.Errorf("restore verified track artist credit: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, "UPDATE music_albums SET album_artist_id=?,album_artist_credit=?,musicbrainz_album_artist_id=? WHERE album_id=?", relations[0].id, creditText, ids[0], ownerID); err != nil {
			return fmt.Errorf("restore verified album artist credit: %w", err)
		}
	}
	return nil
}

type reindexedTrackSnapshot struct {
	trackID, albumID int64
	fileHash, recordingID, releaseTrackID, relativePath string
}

// findReindexedVerifiedTrack prefers immutable MusicBrainz identities so a
// previously imprinted track can still be found after Folder Integrity moves
// it. If IDs are absent/ambiguous, it falls back to the exact prior path.
func findReindexedVerifiedTrack(ctx context.Context, db *sql.DB, old AlbumReleaseTrackReview) (reindexedTrackSnapshot, error) {
	queries:=make([]struct{query string; value string},0,3)
	if old.MusicBrainzReleaseTrackID!="" {
		queries=append(queries,struct{query,value string}{
			`SELECT track_id,COALESCE(album_id,0),COALESCE(LOWER(HEX(file_hash)),''),COALESCE(musicbrainz_recording_id,''),COALESCE(musicbrainz_release_track_id,''),relative_path
			FROM music_tracks WHERE musicbrainz_release_track_id=? AND is_missing=0 LIMIT 2`,
			old.MusicBrainzReleaseTrackID,
		})
	}
	if old.RecordingID!="" {
		queries=append(queries,struct{query,value string}{
			`SELECT track_id,COALESCE(album_id,0),COALESCE(LOWER(HEX(file_hash)),''),COALESCE(musicbrainz_recording_id,''),COALESCE(musicbrainz_release_track_id,''),relative_path
			FROM music_tracks WHERE musicbrainz_recording_id=? AND is_missing=0 LIMIT 2`,
			old.RecordingID,
		})
	}
	queries=append(queries,struct{query,value string}{
		`SELECT track_id,COALESCE(album_id,0),COALESCE(LOWER(HEX(file_hash)),''),COALESCE(musicbrainz_recording_id,''),COALESCE(musicbrainz_release_track_id,''),relative_path
		FROM music_tracks WHERE relative_path=? AND is_missing=0 LIMIT 2`,
		old.RelativePath,
	})
	for queryIndex, candidate:=range queries {
		rows,err:=db.QueryContext(ctx,candidate.query,candidate.value)
		if err!=nil{return reindexedTrackSnapshot{},err}
		var found reindexedTrackSnapshot
		count:=0
		for rows.Next(){
			count++
			if count==1 {
				if err:=rows.Scan(&found.trackID,&found.albumID,&found.fileHash,&found.recordingID,&found.releaseTrackID,&found.relativePath);err!=nil{_ = rows.Close();return reindexedTrackSnapshot{},err}
			}
		}
		rowErr:=rows.Err()
		closeErr:=rows.Close()
		if rowErr!=nil{return reindexedTrackSnapshot{},rowErr}
		if closeErr!=nil{return reindexedTrackSnapshot{},closeErr}
		if count==1{return found,nil}
		if count>1 {
			// A release-track ID should be unique. A recording may legitimately
			// appear more than once, so try the exact path in that case.
			if queryIndex==0{return reindexedTrackSnapshot{},fmt.Errorf("verified release-track identity is ambiguous")}
			continue
		}
	}
	return reindexedTrackSnapshot{},sql.ErrNoRows
}


func restoreVerifiedSingleAfterReindex(ctx context.Context, env tenant.Environment, recordID int64, review AlbumReleaseReview, originalEvidence string) error {
 if review.TrackID<=0 || len(review.Tracks)!=1 { return nil }
 old:=review.Tracks[0]
 if !old.Matched || (old.RelativePath=="" && old.RecordingID=="" && old.MusicBrainzReleaseTrackID=="") { return nil }
 current,err:=findReindexedVerifiedTrack(ctx,env.ReadOnlyDB,old)
 if err!=nil || current.trackID<=0 { slog.Warn("verified standalone single could not be mapped after reindex; durable evidence retained for repair","verification_id",recordID,"track_id",review.TrackID,"err",err); return nil }
 target,pathErr:=tenant.ResolveWithinRoot(env.MusicRoot,current.relativePath)
 if pathErr!=nil { slog.Warn("verified standalone single resolved to an unsafe path after reindex; evidence retained","verification_id",recordID,"track_id",review.TrackID); return nil }
 info,statErr:=os.Lstat(target)
 if statErr!=nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink!=0 { slog.Warn("verified standalone single resolved to a missing or non-regular file after reindex; evidence retained","verification_id",recordID,"track_id",review.TrackID); return nil }
 if old.RecordingID!="" && current.recordingID!="" && !strings.EqualFold(old.RecordingID,current.recordingID) { slog.Warn("verified standalone single recording identity conflicts after reindex; evidence retained","verification_id",recordID,"track_id",review.TrackID); return nil }
 if old.MusicBrainzReleaseTrackID!="" && current.releaseTrackID!="" && !strings.EqualFold(old.MusicBrainzReleaseTrackID,current.releaseTrackID) { slog.Warn("verified standalone single release-track identity conflicts after reindex; evidence retained","verification_id",recordID,"track_id",review.TrackID); return nil }
 // Rebind only the catalogue-local pointer and current path. Keep the old
 // SHA-256 evidence untouched so a changed file remains eligible for revalidation.
 review.TrackID=current.trackID
 review.Tracks[0].TrackID=current.trackID
 review.Tracks[0].RelativePath=current.relativePath
 evidence,err:=json.Marshal(review);if err!=nil{return fmt.Errorf("serialize reindexed standalone single evidence: %w",err)}
 result,updateErr:=env.WriteDB.ExecContext(ctx,"UPDATE music_verified_album_releases SET source_track_id=?,evidence_json=? WHERE verification_id=? AND source_album_id=0 AND decision='verified' AND evidence_json=?",current.trackID,string(evidence),recordID,originalEvidence)
 if updateErr!=nil{return fmt.Errorf("rebind durable standalone single verification after reindex: %w",updateErr)}
 affected,affectedErr:=result.RowsAffected()
 if affectedErr!=nil{return fmt.Errorf("check standalone single evidence compare-and-swap: %w",affectedErr)}
 if affected!=1{slog.Info("skipped stale standalone-single reconciliation because durable evidence changed during scan","verification_id",recordID);return nil}
 return nil
}

func restoreVerifiedReleasesAfterReindex(ctx context.Context, env tenant.Environment) error {
	rows, err := env.ReadOnlyDB.QueryContext(ctx, `SELECT verification_id, source_album_id, release_id,
		release_group_id, release_title, release_artist_credit, release_date,
		release_status, release_type, evidence_json, provenance, metadata_version, verified_at
		FROM music_verified_album_releases WHERE decision='verified' ORDER BY verification_id`)
	if err != nil { return fmt.Errorf("load durable verified release ledger: %w", err) }
	type durableRecord struct {
		id, sourceAlbumID int64
		releaseID, releaseGroupID, title, artist, date, status, releaseType, evidence, provenance string
		metadataVersion int
		verifiedAt time.Time
	}
	var records []durableRecord
	for rows.Next() {
		var item durableRecord
		if err := rows.Scan(&item.id, &item.sourceAlbumID, &item.releaseID, &item.releaseGroupID,
			&item.title, &item.artist, &item.date, &item.status, &item.releaseType,
			&item.evidence, &item.provenance, &item.metadataVersion, &item.verifiedAt); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read durable verified release ledger: %w", err)
		}
		records = append(records, item)
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }

	for _, record := range records {
		var review AlbumReleaseReview
		if err := json.Unmarshal([]byte(record.evidence), &review); err != nil {
			slog.Warn("retaining verified release evidence that cannot be parsed; manual reconciliation required", "verification_id", record.id, "release_id", record.releaseID, "err", err)
			continue
		}
		if len(review.Tracks) == 0 || review.LocalTrackCount != len(review.Tracks) {
			slog.Warn("retaining incomplete verified release evidence; manual reconciliation required", "verification_id", record.id, "release_id", record.releaseID)
			continue
		}
		if record.sourceAlbumID == 0 && review.TrackID > 0 {
			if err := restoreVerifiedSingleAfterReindex(ctx, env, record.id, review, record.evidence); err != nil { return err }
			continue
		}
		var activeForAlbum int
		if err := env.ReadOnlyDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM music_verified_album_releases
			WHERE decision='verified' AND (source_album_id=? OR CAST(JSON_UNQUOTE(JSON_EXTRACT(evidence_json,'$.albumId')) AS UNSIGNED)=?)`, record.sourceAlbumID, review.AlbumID).Scan(&activeForAlbum); err != nil {
			return fmt.Errorf("check for conflicting verified release evidence: %w", err)
		}
		if activeForAlbum > 1 {
			slog.Warn("multiple explicit verified releases exist for one prior album; retaining all evidence for manual selection", "verification_id", record.id, "album_id", review.AlbumID, "active_releases", activeForAlbum)
			continue
		}
		newTrackIDs := make([]int64, 0, len(review.Tracks))
		var rebuiltAlbumID int64
		pathsValid, snapshotsMatch, identitiesMatch := true, true, true
		for _, oldTrack := range review.Tracks {
			if !oldTrack.Matched || (oldTrack.RelativePath == "" && oldTrack.RecordingID == "" && oldTrack.MusicBrainzReleaseTrackID == "") {
				pathsValid = false
				break
			}
			current, lookupErr := findReindexedVerifiedTrack(ctx, env.ReadOnlyDB, oldTrack)
			if lookupErr != nil || current.albumID == 0 {
				pathsValid = false
				break
			}
			if oldTrack.FileHash == "" || !strings.EqualFold(current.fileHash, oldTrack.FileHash) { snapshotsMatch = false }
			// A missing tag is not an identity conflict: the durable review
			// evidence is specifically allowed to restore IDs that older Explo
			// versions did not imprint. A different non-empty ID is a conflict.
			if oldTrack.RecordingID != "" && current.recordingID != "" && !strings.EqualFold(current.recordingID, oldTrack.RecordingID) {
				identitiesMatch = false
			}
			if oldTrack.MusicBrainzReleaseTrackID != "" && current.releaseTrackID != "" && !strings.EqualFold(current.releaseTrackID, oldTrack.MusicBrainzReleaseTrackID) {
				identitiesMatch = false
			}
			if rebuiltAlbumID == 0 { rebuiltAlbumID = current.albumID } else if rebuiltAlbumID != current.albumID { pathsValid = false; break }
			review.Tracks[len(newTrackIDs)].RelativePath = current.relativePath
			newTrackIDs = append(newTrackIDs, current.trackID)
		}
		if !pathsValid || rebuiltAlbumID == 0 || len(newTrackIDs) != len(review.Tracks) {
			slog.Warn("verified release could not be safely mapped to current tracks; durable evidence retained for manual reconciliation", "verification_id", record.id, "release_id", record.releaseID)
			continue
		}
		var rebuiltTrackCount int
		if err := env.ReadOnlyDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_tracks WHERE album_id=? AND is_missing=0", rebuiltAlbumID).Scan(&rebuiltTrackCount); err != nil {
			return fmt.Errorf("count rebuilt tracks for verified release: %w", err)
		}
		if rebuiltTrackCount != len(review.Tracks) { snapshotsMatch = false }
		for index, trackID := range newTrackIDs { review.Tracks[index].TrackID = trackID }
		review.AlbumID = rebuiltAlbumID
		if !snapshotsMatch || !identitiesMatch {
			// Keep the verified evidence discoverable in the repair queue, but do
			// not recreate a verified catalogue relationship until it is reviewed
			// against the current files and current MusicBrainz release.
			evidence, marshalErr := json.Marshal(review)
			if marshalErr != nil { return fmt.Errorf("refresh mapped verified evidence for repair: %w", marshalErr) }
			result, updateErr := env.WriteDB.ExecContext(ctx, "UPDATE music_verified_album_releases SET evidence_json=? WHERE verification_id=? AND decision='verified' AND evidence_json=?", string(evidence), record.id, record.evidence)
			if updateErr != nil {
				return fmt.Errorf("retain mapped verified evidence for repair: %w", updateErr)
			}
			affected, affectedErr := result.RowsAffected()
			if affectedErr != nil { return fmt.Errorf("check mapped verified evidence compare-and-swap: %w", affectedErr) }
			if affected == 0 {
				slog.Info("skipped stale verified-release repair write because durable evidence changed during scan", "verification_id", record.id, "release_id", record.releaseID)
				continue
			}
			slog.Warn("verified release requires revalidation after reindex; mapped evidence retained for repair", "verification_id", record.id, "release_id", record.releaseID, "snapshots_match", snapshotsMatch, "recording_identities_match", identitiesMatch, "rebuilt_track_count", rebuiltTrackCount)
			continue
		}

		tx, err := env.WriteDB.BeginTx(ctx, nil)
		if err != nil { return fmt.Errorf("begin verified release reconciliation: %w", err) }
		primaryType := strings.TrimSpace(strings.SplitN(record.releaseType, " (", 2)[0])
		if _, err = tx.ExecContext(ctx, `UPDATE music_albums SET musicbrainz_release_id=?,
			musicbrainz_release_group_id=CASE WHEN ?<>'' THEN ? ELSE musicbrainz_release_group_id END,
			release_type=? WHERE album_id=?`,
			record.releaseID, record.releaseGroupID, record.releaseGroupID, primaryType, rebuiltAlbumID); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("restore verified release identity on rebuilt album %d: %w", rebuiltAlbumID, err)
		}
		if err = restoreVerifiedArtistCredits(ctx, tx, "music_albums", "album_id", rebuiltAlbumID, review.ReleaseArtistCredits, record.artist); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("restore verified album artist credit: %w", err)
		}
		identityRestoreValid := true
		for index, oldTrack := range review.Tracks {
			albumArtistMBID := ""
			if len(review.ReleaseArtistCredits) > 0 && releaseIDPattern.MatchString(strings.TrimSpace(review.ReleaseArtistCredits[0].ID)) {
				albumArtistMBID = strings.ToLower(strings.TrimSpace(review.ReleaseArtistCredits[0].ID))
			}
			if _, err = tx.ExecContext(ctx, `UPDATE music_tracks SET musicbrainz_album_id=?,
				musicbrainz_release_group_id=CASE WHEN ?<>'' THEN ? ELSE musicbrainz_release_group_id END,
				musicbrainz_album_artist_id=CASE WHEN ?<>'' THEN ? ELSE musicbrainz_album_artist_id END
				WHERE track_id=?`, record.releaseID, record.releaseGroupID, record.releaseGroupID, albumArtistMBID, albumArtistMBID, newTrackIDs[index]); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("restore verified release identity on rebuilt track %d: %w", newTrackIDs[index], err)
			}
			if len(oldTrack.ReleaseArtistCredits) > 0 {
				if err = restoreVerifiedArtistCredits(ctx, tx, "music_tracks", "track_id", newTrackIDs[index], oldTrack.ReleaseArtistCredits, oldTrack.ReleaseArtistCredit); err != nil {
					_ = tx.Rollback()
					return fmt.Errorf("restore verified artist credit for track %d: %w", newTrackIDs[index], err)
				}
			}
			if oldTrack.RecordingID != "" {
				if _, err = tx.ExecContext(ctx, `UPDATE music_tracks SET musicbrainz_recording_id=?,
					musicbrainz_track_id=? WHERE track_id=? AND (musicbrainz_recording_id IS NULL OR musicbrainz_recording_id=?)
					AND (musicbrainz_track_id IS NULL OR musicbrainz_track_id=?)`,
					oldTrack.RecordingID, oldTrack.RecordingID, newTrackIDs[index], oldTrack.RecordingID, oldTrack.RecordingID); err != nil {
					_ = tx.Rollback()
					return fmt.Errorf("restore verified recording identity for rebuilt track %d: %w", newTrackIDs[index], err)
				}
				var currentRecordingID, currentTrackID string
				if err = tx.QueryRowContext(ctx, "SELECT COALESCE(musicbrainz_recording_id,''),COALESCE(musicbrainz_track_id,'') FROM music_tracks WHERE track_id=?", newTrackIDs[index]).Scan(&currentRecordingID, &currentTrackID); err != nil {
					_ = tx.Rollback()
					return fmt.Errorf("validate restored recording identity: %w", err)
				}
				if !strings.EqualFold(currentRecordingID, oldTrack.RecordingID) || !strings.EqualFold(currentTrackID, oldTrack.RecordingID) {
					_ = tx.Rollback()
					identityRestoreValid = false
					break
				}
			}
			if oldTrack.MusicBrainzReleaseTrackID != "" {
				if _, err = tx.ExecContext(ctx, `UPDATE music_tracks SET musicbrainz_release_track_id=?
					WHERE track_id=? AND (musicbrainz_release_track_id IS NULL OR musicbrainz_release_track_id=?)`,
					oldTrack.MusicBrainzReleaseTrackID, newTrackIDs[index], oldTrack.MusicBrainzReleaseTrackID); err != nil {
					_ = tx.Rollback()
					return fmt.Errorf("restore verified release-track identity for rebuilt track %d: %w", newTrackIDs[index], err)
				}
				var currentReleaseTrackID string
				if err = tx.QueryRowContext(ctx, "SELECT COALESCE(musicbrainz_release_track_id,'') FROM music_tracks WHERE track_id=?", newTrackIDs[index]).Scan(&currentReleaseTrackID); err != nil {
					_ = tx.Rollback()
					return fmt.Errorf("validate restored release-track identity: %w", err)
				}
				if !strings.EqualFold(currentReleaseTrackID, oldTrack.MusicBrainzReleaseTrackID) {
					_ = tx.Rollback()
					identityRestoreValid = false
					break
				}
			}
			review.Tracks[index].TrackID = newTrackIDs[index]
		}
		if !identityRestoreValid {
			_ = tx.Rollback()
			slog.Warn("verified release recording identity conflicts with rebuilt metadata; evidence retained for repair", "verification_id", record.id, "release_id", record.releaseID)
			continue
		}
		review.AlbumID = rebuiltAlbumID
		evidence, marshalErr := json.Marshal(review)
		if marshalErr != nil { _ = tx.Rollback(); return marshalErr }
		if _, err = tx.ExecContext(ctx, `INSERT INTO music_album_release_verifications
			(album_id,release_id,decision,release_title,release_artist_credit,release_date,
			 release_track_count,matched_track_count,evidence_json,reviewed_at)
			VALUES (?,?,'verified',?,?,?,?,?,?,?)
			ON DUPLICATE KEY UPDATE decision='verified',release_title=VALUES(release_title),
			 release_artist_credit=VALUES(release_artist_credit),release_date=VALUES(release_date),
			 release_track_count=VALUES(release_track_count),matched_track_count=VALUES(matched_track_count),
			 evidence_json=VALUES(evidence_json),reviewed_at=VALUES(reviewed_at)`,
			rebuiltAlbumID, record.releaseID, record.title, record.artist, record.date,
			review.ReleaseTrackCount, review.MatchedTrackCount, string(evidence), record.verifiedAt); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("restore verified release decision on rebuilt album: %w", err)
		}
		// Lock and compare the exact ledger version loaded before reconciliation.
		// If Keep/Restore refreshed it while this scan was running, do not commit
		// catalogue relationships derived from the stale evidence snapshot.
		var currentEvidence string
		if err := tx.QueryRowContext(ctx, "SELECT evidence_json FROM music_verified_album_releases WHERE verification_id=? AND decision='verified' FOR UPDATE", record.id).Scan(&currentEvidence); err != nil {
			_ = tx.Rollback()
			if err == sql.ErrNoRows { continue }
			return fmt.Errorf("lock durable verified release evidence: %w", err)
		}
		if currentEvidence != record.evidence {
			_ = tx.Rollback()
			slog.Info("skipped stale verified-release reconciliation transaction because durable evidence changed during scan", "verification_id", record.id, "release_id", record.releaseID)
			continue
		}
		if _, err = tx.ExecContext(ctx, "UPDATE music_verified_album_releases SET evidence_json=? WHERE verification_id=? AND decision='verified'", string(evidence), record.id); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("refresh durable verified release snapshot: %w", err)
		}
		if err := tx.Commit(); err != nil { return fmt.Errorf("commit verified release reconciliation: %w", err) }
	}
	return nil
}

// RecoverInterruptedReindex restores the snapshot if the process stopped after
// clearing the catalogue but before a successful scan completed. It is called
// before tenant catalogue requests when no in-process maintenance job is active.
func (m *Manager) RecoverInterruptedReindex(env tenant.Environment) (result error) {
	m.mu.Lock()
	checked := m.recoveryChecked[env.UserID]
	m.mu.Unlock()
	if checked || m.IsRunning(env.UserID) { return nil }
	m.recoveryMu.Lock()
	defer m.recoveryMu.Unlock()
	if m.IsRunning(env.UserID) { return nil }
	defer func() {
		if result == nil {
			m.mu.Lock()
			m.recoveryChecked[env.UserID] = true
			m.mu.Unlock()
		}
	}()

	present := 0
	preservedBackupPresent := make(map[string]bool,len(reindexPreservedTables))
	for _, table := range reindexSnapshotTables() {
		var exists int
		if err := env.WriteDB.QueryRow("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?", backupTableName(table)).Scan(&exists); err != nil {
			return fmt.Errorf("inspect interrupted reindex snapshot: %w", err)
		}
		if exists > 0 {
			present++
			for _, preserved := range reindexPreservedTables { if table == preserved { preservedBackupPresent[preserved] = true } }
		}
	}
	if present == 0 { return nil }

	// A complete old-format snapshot may exist from a pre-ledger-backup build.
	// It is still sufficient to restore the catalogue; the durable ledger was
	// not modified by that older reindex implementation.
	legacyCompleteSnapshot := present == len(reindexTables)
	for _, table := range reindexPreservedTables { if preservedBackupPresent[table] { legacyCompleteSnapshot = false } }
	if present < len(reindexSnapshotTables()) && !legacyCompleteSnapshot {
		for _, table := range reindexSnapshotTables() { _, _ = env.WriteDB.Exec("DROP TABLE IF EXISTS "+backupTableName(table)) }
		slog.Warn("removed incomplete pre-reindex snapshots; live catalogue was not reset", "user_id", env.UserID)
		return nil
	}

	latest, err := LatestScan(context.Background(), env.ReadOnlyDB)
	if err != nil { return fmt.Errorf("inspect catalogue state after interrupted reindex: %w", err) }
	if latest != nil && latest.Status == "completed" {
		for _, table := range reindexSnapshotTables() { if _, err := env.WriteDB.Exec("DROP TABLE IF EXISTS "+backupTableName(table)); err != nil { return fmt.Errorf("remove completed reindex snapshot %s: %w", table, err) } }
		return nil
	}

	tx, err := env.WriteDB.BeginTx(context.Background(), nil)
	if err != nil { return fmt.Errorf("begin interrupted reindex recovery: %w", err) }
	for _, table := range reindexTables {
		if _, err := tx.Exec("DELETE FROM "+table); err != nil { _ = tx.Rollback(); return fmt.Errorf("clear partial catalogue table %s during recovery: %w", table, err) }
	}
	for _, table := range reindexRestoreOrder {
		if _, err := tx.Exec("INSERT INTO "+table+" SELECT * FROM "+backupTableName(table)); err != nil { _ = tx.Rollback(); return fmt.Errorf("restore interrupted catalogue table %s: %w", table, err) }
	}
	for _, table := range reindexPreservedTables {
		if preservedBackupPresent[table] {
			if _, err := tx.Exec("DELETE FROM "+table); err != nil { _ = tx.Rollback(); return fmt.Errorf("clear preserved table %s during interrupted recovery: %w", table, err) }
			if _, err := tx.Exec("INSERT INTO "+table+" SELECT * FROM "+backupTableName(table)); err != nil { _ = tx.Rollback(); return fmt.Errorf("restore preserved table %s during interrupted recovery: %w", table, err) }
		}
	}
	if err := tx.Commit(); err != nil { return fmt.Errorf("commit interrupted catalogue recovery: %w", err) }
	for _, table := range reindexSnapshotTables() {
		if _, err := env.WriteDB.Exec("DROP TABLE IF EXISTS "+backupTableName(table)); err != nil { return fmt.Errorf("remove recovered reindex snapshot %s: %w", table, err) }
	}
	slog.Warn("restored previous tenant music catalogue after interrupted reindex", "user_id", env.UserID, "database", env.DatabaseName)
	return nil
}

func (m *Manager) HandleStartReindex(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	if r.Method != http.MethodPost { http.Error(w, "method not allowed", http.StatusMethodNotAllowed); return }
	if err := m.StartReindex(env); err != nil {
		if err == ErrScanAlreadyRunning { http.Error(w, err.Error(), http.StatusConflict); return }
		http.Error(w, "could not start catalogue reindex", http.StatusInternalServerError); return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status":"preparing"})
}

func (m *Manager) HandleReindexStatus(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	status := m.ReindexStatus(env.UserID)
	if status == nil { writeJSON(w, http.StatusOK, map[string]any{"reindex":nil}); return }
	if status.Status == "rebuilding" {
		if scan, err := LatestScan(r.Context(), env.ReadOnlyDB); err == nil && scan != nil {
			status.TotalFiles = scan.TotalFiles
			status.ProcessedFiles = scan.ProcessedFiles
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"reindex":status})
}
