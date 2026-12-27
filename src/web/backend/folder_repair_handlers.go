package backend

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"encoding/hex"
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


// mustDecodeSHA256 converts a previously generated folder-repair snapshot hash.
// Invalid plan hashes return nil and therefore cannot satisfy stale-owner proof.
func mustDecodeSHA256(value string) []byte {
	decoded, err := hex.DecodeString(value)
	if err != nil || len(decoded) != sha256.Size {
		return nil
	}
	return decoded
}

func staleTrackPathOwnerIsProvenMissing(staleMissing bool, stalePath, destinationPath string, staleFileHash, sourceCatalogueHash, sourceSnapshot []byte, destinationErr error) bool {
	return staleMissing &&
		stalePath == destinationPath &&
		len(staleFileHash) == sha256.Size &&
		bytes.Equal(staleFileHash, sourceCatalogueHash) &&
		bytes.Equal(sourceCatalogueHash, sourceSnapshot) &&
		os.IsNotExist(destinationErr)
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
	return folderrepair.Service{MusicRoot:env.MusicRoot,DataRoot:env.DataRoot,Tracks:tracks,ExcludedPaths:excluded},nil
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
	type moveIdentity struct { trackID int64; albumID sql.NullInt64; fileHash []byte }
	identities := make(map[string]moveIdentity)
	lockedAlbums := make(map[int64]bool)
	plannedTrackHashes := make(map[[32]byte]string)
	plannedAlbumHashes := make(map[[32]byte]int64)
	preflightFailure := func(status int, message string) {
		_ = tx.Rollback()
		http.Error(w, message, status)
	}
	for _, op := range selected {
		if op.Kind != "move_misplaced_track" { continue }
		oldPath := filepath.ToSlash(op.Source)
		newPath := filepath.ToSlash(op.Destination)
		var identity moveIdentity
		if err := tx.QueryRowContext(r.Context(), "SELECT track_id, album_id, file_hash FROM music_tracks WHERE relative_path=? AND is_missing=0 FOR UPDATE", oldPath).Scan(&identity.trackID, &identity.albumID, &identity.fileHash); err != nil {
			preflightFailure(http.StatusConflict, "the moved track no longer has exactly one live catalogue row; no files were moved")
			return
		}
		pathHash := sha256.Sum256([]byte(newPath))
		if previous, ok := plannedTrackHashes[pathHash]; ok && previous != oldPath {
			preflightFailure(http.StatusConflict, fmt.Sprintf("two selected tracks target the same catalogue path %q; no files were moved", newPath))
			return
		}
		plannedTrackHashes[pathHash] = oldPath
		var conflictID int64
		var conflictPath string
		var conflictMissing bool
		var conflictFileHash []byte
		err := tx.QueryRowContext(r.Context(), "SELECT track_id, relative_path, is_missing, file_hash FROM music_tracks WHERE path_hash=? AND track_id<>? LIMIT 1 FOR UPDATE", pathHash[:], identity.trackID).Scan(&conflictID, &conflictPath, &conflictMissing, &conflictFileHash)
		if err == nil {
			// A missing catalogue row may retain the destination's unique path
			// hash after its file was moved outside Explo. Reclaim it only when
			// the stale row points to this exact destination, its stored content
			// hash matches both the live source snapshot and the source catalogue
			// row, and the destination file is still physically absent. Keep the
			// old row (and its playlist/artist relationships) as a missing
			// tombstone instead of deleting catalogue history.
			destinationPath, pathErr := tenant.ResolveWithinRoot(env.MusicRoot, newPath)
			if pathErr != nil {
				preflightFailure(http.StatusConflict, "the destination path could not be safely verified; no files were moved")
				return
			}
			_, destinationErr := os.Lstat(destinationPath)
			safeStaleOwner := staleTrackPathOwnerIsProvenMissing(
				conflictMissing, conflictPath, newPath, conflictFileHash, identity.fileHash,
				mustDecodeSHA256(op.SourceSHA), destinationErr,
			)
			if !safeStaleOwner {
				preflightFailure(http.StatusConflict, fmt.Sprintf("destination track path %q is already claimed by catalogue track %d at %q; its ownership could not be proven stale, so no files were moved", newPath, conflictID, conflictPath))
				return
			}
			tombstonePath := filepath.ToSlash(filepath.Join("__stale_catalogue__", fmt.Sprintf("track-%d", conflictID)))
			tombstoneHash := sha256.Sum256([]byte(tombstonePath))
			retired, retireErr := tx.ExecContext(r.Context(), "UPDATE music_tracks SET relative_path=?, path_hash=? WHERE track_id=? AND relative_path=? AND is_missing=1 AND file_hash=?", tombstonePath, tombstoneHash[:], conflictID, conflictPath, conflictFileHash)
			if retireErr != nil {
				slog.Error("folder repair stale track ownership reconciliation failed", "track_id", conflictID, "destination", newPath, "err", retireErr)
				preflightFailure(http.StatusConflict, "the stale catalogue owner could not be safely reconciled; no files were moved")
				return
			}
			if affected, _ := retired.RowsAffected(); affected != 1 {
				preflightFailure(http.StatusConflict, "the stale catalogue owner changed during reconciliation; no files were moved")
				return
			}
			slog.Info("folder repair retired stale missing catalogue path owner", "stale_track_id", conflictID, "source_track_id", identity.trackID, "destination", newPath)
		} else if !errors.Is(err, sql.ErrNoRows) {
			slog.Error("folder repair track path preflight failed", "destination", newPath, "err", err)
			preflightFailure(http.StatusInternalServerError, "could not safely check the destination track path; no files were moved")
			return
		}
		newAlbumDir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(newPath)))
		newParts := strings.Split(newAlbumDir, "/")
		if identity.albumID.Valid && len(newParts) >= 3 {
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
			err := tx.QueryRowContext(r.Context(), "SELECT album_id, relative_path FROM music_albums WHERE path_hash=? AND album_id<>? LIMIT 1 FOR UPDATE", albumHash[:], identity.albumID.Int64).Scan(&conflictAlbumID, &conflictAlbumPath)
			if err == nil {
				preflightFailure(http.StatusConflict, fmt.Sprintf("destination album folder %q is already claimed by catalogue album %d at %q; resolve the stale catalogue entry before moving files", newAlbumDir, conflictAlbumID, conflictAlbumPath))
				return
			}
			if !errors.Is(err, sql.ErrNoRows) {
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
		update, updateErr := tx.ExecContext(r.Context(), "UPDATE music_tracks SET relative_path=?, path_hash=? WHERE track_id=? AND relative_path=? AND is_missing=0", newPath, pathHash[:], identity.trackID, oldPath)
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
