package backend

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"explo/src/web/backend/folderrepair"
	"explo/src/web/backend/tenant"
)


// A catalogue row cannot continue to own a destination path when its exact
// recorded file path is physically absent. Retire only that exact path claim;
// retain the row as a tombstone so playlist and artist relationships survive.
func staleTrackPathOwnerIsProvenMissing(stalePath, destinationPath string, destinationErr error) bool {
	return stalePath == destinationPath && os.IsNotExist(destinationErr)
}

func staleAlbumPathOwnerIsProvenMissing(stalePath, destinationPath string, destinationErr error) bool {
	return stalePath == destinationPath && os.IsNotExist(destinationErr)
}

type albumPathIdentity struct {
	Title string
	AlbumArtistID sql.NullInt64
	AlbumArtistCredit string
	ReleaseID string
	ReleaseGroupID string
	Curated bool
}

func normalizeAlbumIdentityText(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func sameAlbumPathIdentity(left, right albumPathIdentity) bool {
	if normalizeAlbumIdentityText(left.Title) == "" || normalizeAlbumIdentityText(left.Title) != normalizeAlbumIdentityText(right.Title) {
		return false
	}
	leftReleaseID := strings.TrimSpace(left.ReleaseID)
	rightReleaseID := strings.TrimSpace(right.ReleaseID)
	leftReleaseGroupID := strings.TrimSpace(left.ReleaseGroupID)
	rightReleaseGroupID := strings.TrimSpace(right.ReleaseGroupID)
	if left.Curated != right.Curated ||
		!strings.EqualFold(leftReleaseID, rightReleaseID) ||
		!strings.EqualFold(leftReleaseGroupID, rightReleaseGroupID) ||
		(leftReleaseID == "" && leftReleaseGroupID == "") {
		return false
	}
	if left.AlbumArtistID.Valid != right.AlbumArtistID.Valid {
		return false
	}
	if left.AlbumArtistID.Valid {
		return left.AlbumArtistID.Int64 == right.AlbumArtistID.Int64
	}
	return normalizeAlbumIdentityText(left.AlbumArtistCredit) != "" &&
		normalizeAlbumIdentityText(left.AlbumArtistCredit) == normalizeAlbumIdentityText(right.AlbumArtistCredit)
}

func (s *Server) folderRepairService(r *http.Request) (folderrepair.Service,error) {
	env,err:=tenant.FromContext(r.Context())
	if err!=nil{return folderrepair.Service{},err}
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`SELECT t.relative_path,COALESCE(a.title,''),
		COALESCE(album_artist.name,artist.name,''),
		CASE WHEN EXISTS (
			SELECT 1 FROM music_verified_album_releases verified
			WHERE verified.source_album_id=0 AND verified.source_track_id=t.track_id
				AND verified.decision='verified' AND LOWER(TRIM(SUBSTRING_INDEX(COALESCE(verified.release_type,''),' (',1)))='single'
		) THEN 1 ELSE 0 END
		FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id
		LEFT JOIN music_artists album_artist ON album_artist.artist_id=a.album_artist_id
		LEFT JOIN music_artists artist ON artist.artist_id=t.main_artist_id
		WHERE t.is_missing=0 ORDER BY t.track_id`)
	if err!=nil{return folderrepair.Service{},err}
	defer func(){ _ = rows.Close() }()
	tracks:=make([]folderrepair.TrackLocation,0)
	for rows.Next(){
		var trackPath,albumTitle,artistTitle sql.NullString
		var verifiedSingle bool
		if err:=rows.Scan(&trackPath,&albumTitle,&artistTitle,&verifiedSingle);err!=nil{return folderrepair.Service{},err}
		if !trackPath.Valid||(!albumTitle.Valid&&!verifiedSingle){continue}
		tracks=append(tracks,folderrepair.TrackLocation{RelativePath:trackPath.String,ArtistTitle:artistTitle.String,AlbumTitle:albumTitle.String,VerifiedSingle:verifiedSingle})
	}
	if err:=rows.Err();err!=nil{return folderrepair.Service{},err}
	if closeErr := rows.Close(); closeErr != nil { return folderrepair.Service{}, closeErr }
	excluded:=[]string{}
	configPath,pathErr:=tenant.ResolveWithinRoot(env.DataRoot,filepath.Join("config",".env"))
	if pathErr==nil {
		if data,readErr:=os.ReadFile(configPath);readErr==nil {
			for _,line:=range strings.Split(string(data),"\n") {
				key,value,ok:=strings.Cut(strings.TrimSpace(line),"=")
				if !ok||strings.TrimSpace(key)!="FOLDER_REPAIR_EXCLUSIONS"{continue}
				value=strings.TrimSpace(value)
				value=strings.Trim(value,"'\\\"")
				for _,item:=range strings.Split(value,","){if item=strings.TrimSpace(item);item!=""{excluded=append(excluded,item)}}
			}
		} else if !os.IsNotExist(readErr) { return folderrepair.Service{},readErr }
	}
	albumRows, albumErr := env.ReadOnlyDB.QueryContext(r.Context(), `SELECT a.album_id,a.relative_path,LOWER(HEX(a.path_hash)),COUNT(t.track_id)
		FROM music_albums a LEFT JOIN music_tracks t ON t.album_id=a.album_id AND t.is_missing=0
		WHERE a.is_missing=0 GROUP BY a.album_id,a.relative_path,a.path_hash ORDER BY a.album_id`)
	if albumErr != nil { return folderrepair.Service{}, albumErr }
	staleAlbums := make([]folderrepair.StaleAlbumOwner, 0)
	for albumRows.Next() {
		var owner folderrepair.StaleAlbumOwner
		if scanErr := albumRows.Scan(&owner.AlbumID,&owner.RelativePath,&owner.PathHash,&owner.LiveTrackCount); scanErr != nil { _ = albumRows.Close(); return folderrepair.Service{}, scanErr }
		staleAlbums = append(staleAlbums, owner)
	}
	if albumErr = albumRows.Err(); albumErr != nil { _ = albumRows.Close(); return folderrepair.Service{}, albumErr }
	_ = albumRows.Close()
	return folderrepair.Service{MusicRoot:env.MusicRoot,DataRoot:env.DataRoot,Tracks:tracks,StaleAlbumOwners:staleAlbums,ExcludedPaths:excluded},nil
}

func (s *Server) handleFolderRepairScan(w http.ResponseWriter,r *http.Request) {
	service,err:=s.folderRepairService(r)
	if err!=nil{http.Error(w,"tenant music library unavailable",http.StatusServiceUnavailable);return}
	plan,err:=service.Scan(r.Context())
	if err!=nil{http.Error(w,err.Error(),http.StatusBadRequest);return}
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(plan)
}

func (s *Server) handleFolderRepairApply(w http.ResponseWriter, r *http.Request) {
	service, err := s.folderRepairService(r)
	if err != nil { http.Error(w, "tenant music library unavailable", http.StatusServiceUnavailable); return }
	var input struct {
		PlanID string `json:"plan_id"`
		OperationIDs []string `json:"operation_ids"`
		ConfirmStaleAlbumOwnerReconciliation bool `json:"confirm_stale_album_owner_reconciliation"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || strings.TrimSpace(input.PlanID) == "" || len(input.OperationIDs) == 0 {
		http.Error(w, "invalid folder repair selection", http.StatusBadRequest); return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "request must contain exactly one JSON object", http.StatusBadRequest); return
	}
	env, err := tenant.FromContext(r.Context())
	if err != nil { http.Error(w, "tenant catalogue unavailable", http.StatusServiceUnavailable); return }

	// Inspect the saved plan and lock the affected catalogue rows before any
	// filesystem move. A stale unique path_hash must be reported before a file
	// is moved, not discovered only after the move needs to be rolled back.
	selected, err := service.SelectedOperations(input.PlanID, input.OperationIDs)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, folderrepair.ErrStalePlan) { status = http.StatusConflict }
		http.Error(w, err.Error(), status); return
	}
	tx, err := env.WriteDB.BeginTx(r.Context(), nil)
	if err != nil { http.Error(w, "could not start catalogue preflight", http.StatusInternalServerError); return }
	type moveIdentity struct { trackID int64; albumID sql.NullInt64; targetAlbumID sql.NullInt64; reuseAlbumOwner bool }
	identities := make(map[string]moveIdentity)
	lockedAlbums := make(map[int64]bool)
	plannedTrackHashes := make(map[[32]byte]string)
	plannedAlbumHashes := make(map[[32]byte]int64)
	preflightFailure := func(status int, message string) {
		_ = tx.Rollback()
		http.Error(w, message, status)
	}
	preflightConfirmation := func(payload map[string]any) {
		_ = tx.Rollback()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(payload)
	}
	// Retire explicitly selected stale album path owners before checking track
	// moves. The update is transaction-scoped and is rolled back if any later
	// filesystem or catalogue operation fails.
	for _, op := range selected {
		if op.Kind != "clear_stale_album_entry" { continue }
		if op.CatalogueAlbumID <= 0 || op.CataloguePathHash == "" || filepath.ToSlash(filepath.Clean(filepath.FromSlash(op.Destination))) != op.Destination {
			preflightFailure(http.StatusConflict, "the stale album repair operation is incomplete or unsafe; no files were moved")
			return
		}
		var currentPath, currentHash string
		var isMissing bool
		if err := tx.QueryRowContext(r.Context(), "SELECT relative_path,LOWER(HEX(path_hash)),is_missing FROM music_albums WHERE album_id=? FOR UPDATE", op.CatalogueAlbumID).Scan(&currentPath,&currentHash,&isMissing); err != nil ||
			isMissing || currentPath != op.Destination || !strings.EqualFold(currentHash,op.CataloguePathHash) {
			preflightFailure(http.StatusConflict, "the stale album owner changed after the scan; rescan Folder Structure Repair")
			return
		}
		var liveTracks int64
		if err := tx.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM music_tracks WHERE album_id=? AND is_missing=0", op.CatalogueAlbumID).Scan(&liveTracks); err != nil || liveTracks != 0 {
			preflightFailure(http.StatusConflict, fmt.Sprintf("catalogue album %d now has live tracks and cannot be cleared as a stale folder entry", op.CatalogueAlbumID))
			return
		}
		tombstonePath := filepath.ToSlash(filepath.Join("__stale_catalogue__", fmt.Sprintf("album-%d", op.CatalogueAlbumID)))
		tombstoneHash := sha256.Sum256([]byte(tombstonePath))
		retired, retireErr := tx.ExecContext(r.Context(), "UPDATE music_albums SET relative_path=?,path_hash=?,is_missing=1 WHERE album_id=? AND relative_path=? AND path_hash=UNHEX(?) AND is_missing=0",
			tombstonePath,tombstoneHash[:],op.CatalogueAlbumID,op.Destination,op.CataloguePathHash)
		if retireErr != nil { preflightFailure(http.StatusConflict, "the stale catalogue album entry could not be cleared; no files were moved"); return }
		if affected, _ := retired.RowsAffected(); affected != 1 { preflightFailure(http.StatusConflict, "the stale catalogue album entry changed during reconciliation; rescan Folder Structure Repair"); return }
	}
	for _, op := range selected {
		if op.Kind != "move_misplaced_track" { continue }
		oldPath := filepath.ToSlash(op.Source)
		newPath := filepath.ToSlash(op.Destination)
		var identity moveIdentity
		if err := tx.QueryRowContext(r.Context(), "SELECT track_id, album_id FROM music_tracks WHERE relative_path=? AND is_missing=0 FOR UPDATE", oldPath).Scan(&identity.trackID, &identity.albumID); err != nil {
			preflightFailure(http.StatusConflict, "the moved track no longer has exactly one live catalogue row; no files were moved")
			return
		}
		identity.targetAlbumID = identity.albumID
		pathHash := sha256.Sum256([]byte(newPath))
		if previous, ok := plannedTrackHashes[pathHash]; ok && previous != oldPath {
			preflightFailure(http.StatusConflict, fmt.Sprintf("two selected tracks target the same catalogue path %q; no files were moved", newPath))
			return
		}
		plannedTrackHashes[pathHash] = oldPath
		var conflictID int64
		var conflictPath string
		var conflictFileHash []byte
		err := tx.QueryRowContext(r.Context(), "SELECT track_id, relative_path, file_hash FROM music_tracks WHERE path_hash=? AND track_id<>? LIMIT 1 FOR UPDATE", pathHash[:], identity.trackID).Scan(&conflictID, &conflictPath, &conflictFileHash)
		if err == nil {
			// A stale catalogue row may retain the destination's unique path hash
			// after its file was moved or removed outside Explo. The authoritative
			// proof for path ownership is that this row claims the exact planned
			// relative path and that the safely-resolved destination is absent.
			// Do not compare content hashes here: metadata-only edits and older
			// catalogue snapshots can legitimately differ. Keep the old row and
			// all relationships as a missing tombstone rather than deleting it.
			destinationPath, pathErr := tenant.ResolveWithinRoot(env.MusicRoot, newPath)
			if pathErr != nil {
				preflightFailure(http.StatusConflict, "the destination path could not be safely verified; no files were moved")
				return
			}
			_, destinationErr := os.Lstat(destinationPath)
			safeStaleOwner := staleTrackPathOwnerIsProvenMissing(conflictPath, newPath, destinationErr)
			if !safeStaleOwner {
				preflightFailure(http.StatusConflict, fmt.Sprintf("destination track path %q is already claimed by catalogue track %d at %q; its ownership could not be proven stale, so no files were moved", newPath, conflictID, conflictPath))
				return
			}
			tombstonePath := filepath.ToSlash(filepath.Join("__stale_catalogue__", fmt.Sprintf("track-%d", conflictID)))
			tombstoneHash := sha256.Sum256([]byte(tombstonePath))
			retired, retireErr := tx.ExecContext(r.Context(), "UPDATE music_tracks SET relative_path=?, path_hash=?, is_missing=1 WHERE track_id=? AND relative_path=? AND file_hash=?", tombstonePath, tombstoneHash[:], conflictID, conflictPath, conflictFileHash)
			if retireErr != nil {
				slog.Error("folder repair stale track ownership reconciliation failed", "track_id", conflictID, "destination", newPath, "err", retireErr)
				preflightFailure(http.StatusConflict, "the stale catalogue owner could not be safely reconciled; no files were moved")
				return
			}
			if affected, _ := retired.RowsAffected(); affected != 1 {
				preflightFailure(http.StatusConflict, "the stale catalogue owner changed during reconciliation; no files were moved")
				return
			}
			slog.Info("folder repair retired stale absent-path catalogue owner", "stale_track_id", conflictID, "source_track_id", identity.trackID, "destination", newPath)
		} else if !errors.Is(err, sql.ErrNoRows) {
			slog.Error("folder repair track path preflight failed", "destination", newPath, "err", err)
			preflightFailure(http.StatusInternalServerError, "could not safely check the destination track path; no files were moved")
			return
		}
		newAlbumDir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(newPath)))
		newParts := strings.Split(newAlbumDir, "/")
		if identity.albumID.Valid && len(newParts) >= 3 && !identity.reuseAlbumOwner {
			if !lockedAlbums[identity.albumID.Int64] {
				var currentAlbumPath string
				if err := tx.QueryRowContext(r.Context(), "SELECT relative_path FROM music_albums WHERE album_id=? FOR UPDATE", identity.albumID.Int64).Scan(&currentAlbumPath); err != nil {
					preflightFailure(http.StatusConflict, "the moved track's indexed album row is missing or could not be locked; no files were moved")
					return
				}
				lockedAlbums[identity.albumID.Int64] = true
			}
			albumHash := sha256.Sum256([]byte(newAlbumDir))
			if previousID, ok := plannedAlbumHashes[albumHash]; ok && previousID != identity.albumID.Int64 {
				preflightFailure(http.StatusConflict, fmt.Sprintf("two catalogue albums would claim destination folder %q; no files were moved", newAlbumDir))
				return
			}
			plannedAlbumHashes[albumHash] = identity.albumID.Int64
			var conflictAlbumID int64
			var conflictAlbumPath string
			var owner albumPathIdentity
			err := tx.QueryRowContext(r.Context(), `SELECT album_id,relative_path,title,album_artist_id,album_artist_credit,
				COALESCE(musicbrainz_release_id,''),COALESCE(musicbrainz_release_group_id,''),curated
				FROM music_albums WHERE path_hash=? AND album_id<>? LIMIT 1 FOR UPDATE`, albumHash[:], identity.albumID.Int64).Scan(
				&conflictAlbumID,&conflictAlbumPath,&owner.Title,&owner.AlbumArtistID,&owner.AlbumArtistCredit,
				&owner.ReleaseID,&owner.ReleaseGroupID,&owner.Curated)
			if err == nil {
				destinationPath, pathErr := tenant.ResolveWithinRoot(env.MusicRoot, newAlbumDir)
				if pathErr != nil {
					preflightFailure(http.StatusConflict, "the destination album folder could not be safely verified; no files were moved")
					return
				}
				_, destinationErr := os.Lstat(destinationPath)
				if destinationErr == nil {
					info, statErr := os.Lstat(destinationPath)
					if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
						preflightFailure(http.StatusConflict, fmt.Sprintf("catalogue album %d owns %q, but the existing destination is not a real directory; no files were moved", conflictAlbumID, newAlbumDir))
						return
					}
					if !identity.albumID.Valid {
						preflightFailure(http.StatusConflict, fmt.Sprintf("catalogue album %d owns the existing destination %q, but the moving track has no source album identity to compare; no files were moved", conflictAlbumID, newAlbumDir))
						return
					}
					var source albumPathIdentity
					sourceErr := tx.QueryRowContext(r.Context(), `SELECT title,album_artist_id,album_artist_credit,
						COALESCE(musicbrainz_release_id,''),COALESCE(musicbrainz_release_group_id,''),curated
						FROM music_albums WHERE album_id=? FOR UPDATE`, identity.albumID.Int64).Scan(
						&source.Title,&source.AlbumArtistID,&source.AlbumArtistCredit,&source.ReleaseID,&source.ReleaseGroupID,&source.Curated)
					if sourceErr != nil {
						preflightFailure(http.StatusConflict, "the moving track's source album identity could not be locked and checked; no files were moved")
						return
					}
					if !sameAlbumPathIdentity(source, owner) {
						preflightFailure(http.StatusConflict, fmt.Sprintf("destination folder %q is owned by catalogue album %d (%q, artist %q, release %q), which does not match the moving track's source album %d (%q, artist %q, release %q); no files were moved",
							newAlbumDir, conflictAlbumID, owner.Title, owner.AlbumArtistCredit, owner.ReleaseID,
							identity.albumID.Int64, source.Title, source.AlbumArtistCredit, source.ReleaseID))
						return
					}
					// The existing directory belongs to the same album identity.
					// Reuse its catalogue row for this track rather than treating a
					// valid destination directory as evidence of stale ownership.
					identity.targetAlbumID = sql.NullInt64{Int64: conflictAlbumID, Valid: true}
					identity.reuseAlbumOwner = true
				} else if os.IsNotExist(destinationErr) && staleAlbumPathOwnerIsProvenMissing(conflictAlbumPath, newAlbumDir, destinationErr) {
					var liveTrackID int64
					liveTrackErr := tx.QueryRowContext(r.Context(), "SELECT track_id FROM music_tracks WHERE album_id=? AND is_missing=0 LIMIT 1 FOR UPDATE", conflictAlbumID).Scan(&liveTrackID)
					if liveTrackErr == nil {
						preflightFailure(http.StatusConflict, fmt.Sprintf("catalogue album %d still has live track %d; its absent path ownership cannot be retired automatically", conflictAlbumID, liveTrackID))
						return
					}
					if !errors.Is(liveTrackErr, sql.ErrNoRows) {
						slog.Error("folder repair album owner live-track check failed", "album_id", conflictAlbumID, "destination", newAlbumDir, "err", liveTrackErr)
						preflightFailure(http.StatusInternalServerError, "could not verify whether the stale album owner still has live tracks; no files were moved")
						return
					}
					if !input.ConfirmStaleAlbumOwnerReconciliation {
						preflightConfirmation(map[string]any{
							"error": "a stale album path owner can be reconciled, but explicit confirmation is required",
							"requiresStaleAlbumOwnerReconciliationConfirmation": true,
							"staleAlbumOwner": map[string]any{"albumId": conflictAlbumID, "relativePath": conflictAlbumPath, "proposedTombstonePath": filepath.ToSlash(filepath.Join("__stale_catalogue__", fmt.Sprintf("album-%d", conflictAlbumID))), "liveTrackCount": 0},
							"message": "The exact destination folder is absent and catalogue album " + fmt.Sprint(conflictAlbumID) + " has no live tracks. Confirm to retain it as a missing tombstone and continue. No files have been moved yet.",
						})
						return
					}
					tombstonePath := filepath.ToSlash(filepath.Join("__stale_catalogue__", fmt.Sprintf("album-%d", conflictAlbumID)))
					tombstoneHash := sha256.Sum256([]byte(tombstonePath))
					retired, retireErr := tx.ExecContext(r.Context(), "UPDATE music_albums SET relative_path=?, path_hash=?, is_missing=1 WHERE album_id=? AND relative_path=? AND path_hash=?", tombstonePath, tombstoneHash[:], conflictAlbumID, conflictAlbumPath, albumHash[:])
					if retireErr != nil {
						slog.Error("folder repair stale album ownership reconciliation failed", "album_id", conflictAlbumID, "destination", newAlbumDir, "err", retireErr)
						preflightFailure(http.StatusConflict, "the stale catalogue album owner could not be safely reconciled; no files were moved")
						return
					}
					if affected, _ := retired.RowsAffected(); affected != 1 {
						preflightFailure(http.StatusConflict, "the stale catalogue album owner changed during reconciliation; no files were moved")
						return
					}
				} else {
					preflightFailure(http.StatusConflict, fmt.Sprintf("destination album folder %q is claimed by catalogue album %d at %q, but its filesystem state could not be proven safe; no files were moved", newAlbumDir, conflictAlbumID, conflictAlbumPath))
					return
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				slog.Error("folder repair album path preflight failed", "destination", newAlbumDir, "err", err)
				preflightFailure(http.StatusInternalServerError, "could not safely check the destination album folder; no files were moved")
				return
			}
		}
		identities[oldPath] = identity
	}

	result, err := service.Apply(r.Context(), input.PlanID, input.OperationIDs)
	if err != nil {
		_ = tx.Rollback()
		status := http.StatusBadRequest
		if errors.Is(err, folderrepair.ErrStalePlan) { status = http.StatusConflict }
		http.Error(w, err.Error(), status)
		return
	}
	rollbackCatalogueAndFiles := func(message string) {
		_ = tx.Rollback()
		if rollbackErr := service.RollbackApplied(result.Operations); rollbackErr != nil {
			http.Error(w, message+"; filesystem rollback also needs attention: "+rollbackErr.Error(), http.StatusInternalServerError)
		} else {
			http.Error(w, message+"; folder moves were rolled back", http.StatusInternalServerError)
		}
	}
	for _, op := range result.Operations {
		if op.Kind != "move_misplaced_track" { continue }
		oldPath := filepath.ToSlash(op.Source)
		newPath := filepath.ToSlash(op.Destination)
		identity, ok := identities[oldPath]
		if !ok {
			rollbackCatalogueAndFiles("the moved track was not included in the locked catalogue preflight")
			return
		}
		pathHash := sha256.Sum256([]byte(newPath))
		update, updateErr := tx.ExecContext(r.Context(), "UPDATE music_tracks SET relative_path=?, path_hash=?, album_id=? WHERE track_id=? AND relative_path=? AND is_missing=0 AND album_id <=> ?", newPath, pathHash[:], identity.targetAlbumID, identity.trackID, oldPath, identity.albumID)
		if updateErr != nil {
			slog.Error("folder repair track catalogue path update failed", "track_id", identity.trackID, "source", oldPath, "destination", newPath, "err", updateErr)
			rollbackCatalogueAndFiles("could not update the moved track catalogue path")
			return
		}
		if affected, _ := update.RowsAffected(); affected != 1 {
			rollbackCatalogueAndFiles("the moved track no longer matches exactly one catalogue row")
			return
		}
		newAlbumDir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(newPath)))
		newParts := strings.Split(newAlbumDir, "/")
		if identity.albumID.Valid && len(newParts) >= 3 {
			albumHash := sha256.Sum256([]byte(newAlbumDir))
			if _, updateErr = tx.ExecContext(r.Context(), "UPDATE music_albums SET relative_path=?, path_hash=? WHERE album_id=?", newAlbumDir, albumHash[:], identity.albumID.Int64); updateErr != nil {
				slog.Error("folder repair album catalogue path update failed", "album_id", identity.albumID.Int64, "destination", newAlbumDir, "err", updateErr)
				rollbackCatalogueAndFiles("could not update the moved album catalogue path")
				return
			}
		}
	}
	if err := tx.Commit(); err != nil {
		rollbackErr := service.RollbackApplied(result.Operations)
		if rollbackErr != nil {
			http.Error(w, "catalogue commit failed and filesystem rollback needs attention: "+rollbackErr.Error(), http.StatusInternalServerError)
			return
		}
		http.Error(w, "catalogue commit failed; folder moves were rolled back", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
