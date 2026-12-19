package catalog

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"explo/src/web/backend/tenant"
)

const deletedTrackRetentionDays = 30

type purgeTrack struct {
	ID int64 `json:"id"`
	Title string `json:"title"`
	Artist string `json:"artist"`
	Path string `json:"-"`
	AlbumID sql.NullInt64 `json:"-"`
}

func (m *Manager) lockCuration(w http.ResponseWriter, env tenant.Environment) bool {
	m.mu.Lock()
	if _, running := m.running[env.UserID]; running {
		m.mu.Unlock()
		http.Error(w, "wait for the music library scan to finish before changing curated music", http.StatusConflict)
		return false
	}
	return true
}

// HandlePurgePreview returns the complete, tenant-scoped set that the bulk purge
// would remove. IDs are returned for an exact-set confirmation on submission.
func (m *Manager) HandlePurgePreview(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if env.Validate() != nil {
		http.Error(w, "music library unavailable", http.StatusServiceUnavailable)
		return
	}
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), `
		SELECT track_id, title, artist_credit
		FROM music_tracks WHERE curated = 0 AND is_missing = 0
		ORDER BY artist_credit, title, track_id`)
	if err != nil { http.Error(w, "could not prepare non-curated track list", http.StatusInternalServerError); return }
	defer func() { _ = rows.Close() }()
	tracks := make([]map[string]any, 0)
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		var title, artist string
		if err := rows.Scan(&id, &title, &artist); err != nil { http.Error(w, "could not read non-curated track list", http.StatusInternalServerError); return }
		ids = append(ids, id)
		tracks = append(tracks, map[string]any{"id": id, "title": title, "artist": artist})
	}
	if err := rows.Err(); err != nil { http.Error(w, "could not read non-curated track list", http.StatusInternalServerError); return }
	writeJSON(w, http.StatusOK, map[string]any{"tracks": tracks, "trackIds": ids, "total": len(tracks)})
}

// HandlePurgeNonCurated permanently removes the exact track set shown by the
// preview. A changed catalogue returns 409 and requires a fresh review.
func (m *Manager) HandlePurgeNonCurated(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	if r.Method != http.MethodPost { http.Error(w, "method not allowed", http.StatusMethodNotAllowed); return }
	if env.Validate() != nil { http.Error(w, "music library unavailable", http.StatusServiceUnavailable); return }
	if !m.lockCuration(w, env) { return }
	defer m.mu.Unlock()

	var req struct { TrackIDs []int64 `json:"trackIds"` }
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || len(req.TrackIDs) == 0 || len(req.TrackIDs) > 100000 {
		http.Error(w, "invalid purge confirmation", http.StatusBadRequest); return
	}
	sort.Slice(req.TrackIDs, func(i,j int) bool { return req.TrackIDs[i] < req.TrackIDs[j] })
	for i,id := range req.TrackIDs { if id < 1 || (i > 0 && req.TrackIDs[i-1] == id) { http.Error(w, "invalid purge confirmation", http.StatusBadRequest); return } }

	tx, err := env.WriteDB.BeginTx(r.Context(), nil)
	if err != nil { http.Error(w, "could not begin music purge", http.StatusInternalServerError); return }
	defer func(){ _ = tx.Rollback() }()
	rows, err := tx.QueryContext(r.Context(), `
		SELECT track_id, title, artist_credit, relative_path, album_id
		FROM music_tracks WHERE curated = 0 AND is_missing = 0
		ORDER BY track_id FOR UPDATE`)
	if err != nil { http.Error(w, "could not load non-curated tracks", http.StatusInternalServerError); return }
	tracks := make([]purgeTrack,0)
	for rows.Next() {
		var t purgeTrack
		if err := rows.Scan(&t.ID,&t.Title,&t.Artist,&t.Path,&t.AlbumID); err != nil { _ = rows.Close(); http.Error(w,"could not read non-curated tracks",500); return }
		tracks=append(tracks,t)
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); http.Error(w,"could not read non-curated tracks",500); return }
	_ = rows.Close()
	if len(tracks) != len(req.TrackIDs) { http.Error(w,"the non-curated library changed after review; refresh the list before purging",http.StatusConflict); return }
	for i,t := range tracks { if t.ID != req.TrackIDs[i] { http.Error(w,"the non-curated library changed after review; refresh the list before purging",http.StatusConflict); return } }

	type target struct { file string; exists bool }
	files := make([]target,0,len(tracks))
	albumDirs := map[string]struct{}{}
	artistDirs := map[string]struct{}{}
	for _,t := range tracks {
		file, exists, err := resolveTrackFile(env.MusicRoot,t.Path)
		if err != nil { http.Error(w,"a non-curated track has an unsafe path; nothing was purged",http.StatusForbidden); return }
		files=append(files,target{file,exists})
		parts := strings.Split(filepath.ToSlash(t.Path),"/")
		if len(parts)>=4 && parts[0]=="non-curated" {
			albumDirs[filepath.ToSlash(filepath.Join(parts[0],parts[1],parts[2]))]=struct{}{}
			artistDirs[filepath.ToSlash(filepath.Join(parts[0],parts[1]))]=struct{}{}
		}
	}
	stageDir,err:=os.MkdirTemp(env.MusicRoot,".explo-purge-")
	if err!=nil { http.Error(w,"could not prepare the purge operation",http.StatusInternalServerError); return }
	type stagedFile struct { original string; staged string }
	staged:=make([]stagedFile,0,len(files))
	committed:=false
	defer func(){
		if !committed {
			for i:=len(staged)-1;i>=0;i-- { _ = os.Rename(staged[i].staged,staged[i].original) }
		}
		_ = os.RemoveAll(stageDir)
	}()
	for i,f:=range files {
		if !f.exists { continue }
		stagedPath:=filepath.Join(stageDir,strconv.Itoa(i))
		if err:=os.Rename(f.file,stagedPath);err!=nil { http.Error(w,"could not stage "+tracks[i].Title+" for deletion; no catalogue changes were committed",http.StatusInternalServerError); return }
		staged=append(staged,stagedFile{original:f.file,staged:stagedPath})
	}
	for _,t := range tracks {
		if _,err := tx.ExecContext(r.Context(),`INSERT INTO music_deleted_tracks (title,artist,deleted_at,expires_at) VALUES (?,?,NOW(),DATE_ADD(NOW(), INTERVAL ? DAY))`,t.Title,t.Artist,deletedTrackRetentionDays); err != nil {
			http.Error(w,"audio files were removed but deletion history could not be recorded",http.StatusInternalServerError); return
		}
		if _,err := tx.ExecContext(r.Context(),"DELETE FROM music_tracks WHERE track_id = ?",t.ID); err != nil {
			http.Error(w,"audio files were removed but catalogue purge failed",http.StatusInternalServerError); return
		}
	}
	if _,err := tx.ExecContext(r.Context(),`DELETE FROM music_albums WHERE NOT EXISTS (SELECT 1 FROM music_tracks t WHERE t.album_id=music_albums.album_id)`); err != nil {
		http.Error(w,"audio files were removed but empty album records could not be purged",http.StatusInternalServerError); return
	}
	if _,err := tx.ExecContext(r.Context(),`
		DELETE FROM music_artists
		WHERE NOT EXISTS (SELECT 1 FROM music_tracks t WHERE t.main_artist_id=music_artists.artist_id)
		  AND NOT EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.artist_id=music_artists.artist_id)
		  AND NOT EXISTS (SELECT 1 FROM music_albums a WHERE a.album_artist_id=music_artists.artist_id)
		  AND NOT EXISTS (SELECT 1 FROM music_album_artists aa WHERE aa.artist_id=music_artists.artist_id)`); err != nil {
		http.Error(w,"audio files were removed but unused artist records could not be purged",http.StatusInternalServerError); return
	}
	if _,err := tx.ExecContext(r.Context(),"DELETE FROM music_deleted_tracks WHERE expires_at <= NOW()"); err != nil {
		http.Error(w,"audio files were removed but expired deletion history could not be cleaned",http.StatusInternalServerError); return
	}
	if err := tx.Commit(); err != nil { http.Error(w,"catalogue purge failed; staged audio files will be restored",http.StatusInternalServerError); return }
	committed=true
	if err:=os.RemoveAll(stageDir);err!=nil { http.Error(w,"catalogue purge completed but temporary staged files could not be cleaned up",http.StatusInternalServerError); return }

	// Remove each non-curated album directory only after confirming no live track
	// remains beneath it. This also removes stale album artwork sidecars.
	for rel := range albumDirs {
		dir,err := tenant.ResolveWithinRoot(env.MusicRoot,rel)
		if err != nil { continue }
		var remaining int
		_ = env.ReadOnlyDB.QueryRowContext(r.Context(),"SELECT COUNT(*) FROM music_tracks WHERE relative_path LIKE ?",strings.TrimSuffix(rel,"/")+"/%").Scan(&remaining)
		if remaining==0 { _ = os.RemoveAll(dir) }
	}
	for rel := range artistDirs {
		dir,err := tenant.ResolveWithinRoot(env.MusicRoot,rel)
		if err==nil { _ = os.Remove(dir) } // only remove an empty artist folder; artwork or curated content keeps it.
	}
	writeJSON(w,http.StatusOK,map[string]any{"purged":true,"deleted":len(tracks),"historyRetentionDays":deletedTrackRetentionDays})
}

// HandleDeletedTrackHistory exposes only title and artist, plus retention dates.
func (m *Manager) HandleDeletedTrackHistory(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	if r.Method != http.MethodGet { http.Error(w,"method not allowed",http.StatusMethodNotAllowed); return }
	if env.Validate()!=nil { http.Error(w,"music library unavailable",http.StatusServiceUnavailable); return }
	_,_ = env.WriteDB.ExecContext(r.Context(),"DELETE FROM music_deleted_tracks WHERE expires_at <= NOW()")
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),"SELECT title,artist,deleted_at,expires_at FROM music_deleted_tracks WHERE expires_at>NOW() ORDER BY deleted_at DESC")
	if err!=nil { http.Error(w,"could not load deleted music history",500); return }
	defer func() { _ = rows.Close() }()
	type entry struct { Title string `json:"title"`; Artist string `json:"artist"`; DeletedAt time.Time `json:"deletedAt"`; ExpiresAt time.Time `json:"expiresAt"` }
	entries:=make([]entry,0)
	for rows.Next(){ var e entry; if err:=rows.Scan(&e.Title,&e.Artist,&e.DeletedAt,&e.ExpiresAt);err!=nil{http.Error(w,"could not read deleted music history",500);return}; entries=append(entries,e) }
	if err:=rows.Err();err!=nil{http.Error(w,"could not read deleted music history",500);return}
	writeJSON(w,http.StatusOK,map[string]any{"entries":entries,"retentionDays":deletedTrackRetentionDays})
}

// HandleCurateTrack copies one non-curated audio file and its artist/album artwork
// sidecars into the curated tree, reusing existing destination folders and files.
func (m *Manager) HandleCurateTrack(w http.ResponseWriter,r *http.Request,env tenant.Environment) {
	if r.Method!=http.MethodPost { http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return }
	if env.Validate()!=nil { http.Error(w,"music library unavailable",http.StatusServiceUnavailable);return }
	if !m.lockCuration(w,env){return}; defer m.mu.Unlock()
	var req struct { TrackID int64 `json:"trackId"` }
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));dec.DisallowUnknownFields()
	if err:=dec.Decode(&req);err!=nil||req.TrackID<1{http.Error(w,"invalid curation request",400);return}
	tx,err:=env.WriteDB.BeginTx(r.Context(),nil);if err!=nil{http.Error(w,"could not begin curation",500);return};defer func(){_=tx.Rollback()}()
	var oldPath string;var albumID sql.NullInt64
	err=tx.QueryRowContext(r.Context(),"SELECT relative_path,album_id FROM music_tracks WHERE track_id=? AND curated=0 AND is_missing=0 FOR UPDATE",req.TrackID).Scan(&oldPath,&albumID)
	if errors.Is(err,sql.ErrNoRows){http.NotFound(w,r);return};if err!=nil{http.Error(w,"could not locate track",500);return}
	oldClean:=filepath.Clean(filepath.FromSlash(oldPath))
	if !strings.HasPrefix(filepath.ToSlash(oldClean),"non-curated/"){http.Error(w,"track is not inside the non-curated library",http.StatusForbidden);return}
	newPath:=filepath.ToSlash(filepath.Join("curated",strings.TrimPrefix(filepath.ToSlash(oldClean),"non-curated/")))
	source,exists,err:=resolveTrackFile(env.MusicRoot,oldPath);if err!=nil||!exists{http.Error(w,"source audio file is missing or unsafe",http.StatusForbidden);return}
	destination,err:=tenant.ResolveWithinRoot(env.MusicRoot,newPath);if err!=nil{http.Error(w,"curated destination is unsafe",http.StatusForbidden);return}
	if _,err:=os.Lstat(destination);err==nil{http.Error(w,"a file already exists at the curated destination; resolve the filename conflict first",http.StatusConflict);return}else if !errors.Is(err,os.ErrNotExist){http.Error(w,"could not inspect curated destination",500);return}
	if err:=os.MkdirAll(filepath.Dir(destination),0755);err!=nil{http.Error(w,"could not create curated folders",500);return}
	if err:=copyRegularFile(source,destination);err!=nil{http.Error(w,"could not copy audio file into curated library: "+err.Error(),500);return}
	// Copy direct image sidecars from the artist and album folders when absent.
	parts:=strings.Split(filepath.ToSlash(oldClean),"/")
	if len(parts)>=4 {
		for _,depth:=range []int{2,3} {
			sourceRel:=filepath.ToSlash(filepath.Join(parts[:depth]...))
			destinationRel:=filepath.ToSlash(filepath.Join(append([]string{"curated"},parts[1:depth]...)...))
			srcDir,resolveErr:=tenant.ResolveWithinRoot(env.MusicRoot,sourceRel)
			if resolveErr!=nil { _=os.Remove(destination); http.Error(w,"artist or album artwork folder is unsafe",http.StatusForbidden); return }
			dstDir,resolveErr:=tenant.ResolveWithinRoot(env.MusicRoot,destinationRel)
			if resolveErr!=nil { _=os.Remove(destination); http.Error(w,"curated artwork destination is unsafe",http.StatusForbidden); return }
			if copyErr:=copyArtworkSidecars(srcDir,dstDir);copyErr!=nil && !errors.Is(copyErr,os.ErrNotExist) { _=os.Remove(destination); http.Error(w,"could not copy artist or album artwork: "+copyErr.Error(),http.StatusInternalServerError); return }
		}
	}
	hash:=sha256.Sum256([]byte(newPath))
	if _,err:=tx.ExecContext(r.Context(),"UPDATE music_tracks SET relative_path=?,path_hash=?,curated=1 WHERE track_id=?",newPath,hash[:],req.TrackID);err!=nil{_=os.Remove(destination);http.Error(w,"audio copied but catalogue update failed",500);return}
	if albumID.Valid {
		var oldAlbumPath string
		err=tx.QueryRowContext(r.Context(),"SELECT relative_path FROM music_albums WHERE album_id=?",albumID.Int64).Scan(&oldAlbumPath)
		if err!=nil { _=os.Remove(destination); http.Error(w,"could not load source album",http.StatusInternalServerError); return }
		if strings.HasPrefix(filepath.ToSlash(oldAlbumPath),"non-curated/") {
			newAlbumPath:=filepath.ToSlash(filepath.Join("curated",strings.TrimPrefix(filepath.ToSlash(oldAlbumPath),"non-curated/")))
			albumHash:=sha256.Sum256([]byte(newAlbumPath))
			var curatedAlbumID int64
			lookupErr:=tx.QueryRowContext(r.Context(),"SELECT album_id FROM music_albums WHERE path_hash=? LIMIT 1",albumHash[:]).Scan(&curatedAlbumID)
			if lookupErr==nil {
				if _,err:=tx.ExecContext(r.Context(),"UPDATE music_tracks SET album_id=? WHERE track_id=?",curatedAlbumID,req.TrackID);err!=nil{_=os.Remove(destination);http.Error(w,"could not link track to existing curated album",500);return}
			} else if errors.Is(lookupErr,sql.ErrNoRows) {
				var remaining int
				if err:=tx.QueryRowContext(r.Context(),"SELECT COUNT(*) FROM music_tracks WHERE album_id=? AND curated=0 AND track_id<>?",albumID.Int64,req.TrackID).Scan(&remaining);err!=nil{_=os.Remove(destination);http.Error(w,"could not verify remaining album tracks",500);return}
				if remaining==0 {
					if _,err:=tx.ExecContext(r.Context(),"UPDATE music_albums SET relative_path=?,path_hash=?,cover_path=REPLACE(cover_path,'non-curated/','curated/'),curated=1 WHERE album_id=?",newAlbumPath,albumHash[:],albumID.Int64);err!=nil{_=os.Remove(destination);http.Error(w,"could not update curated album",500);return}
				} else {
					result,err:=tx.ExecContext(r.Context(),`INSERT INTO music_albums (title,normalized_title,album_artist_id,album_artist_credit,musicbrainz_release_id,musicbrainz_release_group_id,release_year,relative_path,path_hash,cover_path,curated,is_missing,last_seen_scan_id,title_translated,title_romanized,original_date,musicbrainz_album_artist_id,metadata_json)
						SELECT title,normalized_title,album_artist_id,album_artist_credit,musicbrainz_release_id,musicbrainz_release_group_id,release_year,?,?,REPLACE(cover_path,'non-curated/','curated/'),1,is_missing,last_seen_scan_id,title_translated,title_romanized,original_date,musicbrainz_album_artist_id,metadata_json FROM music_albums WHERE album_id=?`,newAlbumPath,albumHash[:],albumID.Int64)
					if err!=nil{_=os.Remove(destination);http.Error(w,"could not create curated album catalogue entry",500);return}
					curatedAlbumID,err=result.LastInsertId();if err!=nil{_=os.Remove(destination);http.Error(w,"could not identify curated album catalogue entry",500);return}
					if _,err:=tx.ExecContext(r.Context(),"INSERT INTO music_album_artists (album_id,artist_id,artist_role,position) SELECT ?,artist_id,artist_role,position FROM music_album_artists WHERE album_id=?",curatedAlbumID,albumID.Int64);err!=nil{_=os.Remove(destination);http.Error(w,"could not copy curated album artist credits",500);return}
					if _,err:=tx.ExecContext(r.Context(),"UPDATE music_tracks SET album_id=? WHERE track_id=?",curatedAlbumID,req.TrackID);err!=nil{_=os.Remove(destination);http.Error(w,"could not link track to curated album",500);return}
				}
			} else { _=os.Remove(destination);http.Error(w,"could not check for an existing curated album",500);return }
		}
	}

	if err:=tx.Commit();err!=nil{http.Error(w,"audio copied but catalogue update could not be committed",500);return}
	if err:=os.Remove(source);err!=nil{http.Error(w,"track was curated but the original non-curated file could not be removed",500);return}
	if len(parts)>=4 {
		oldAlbumRel:=filepath.ToSlash(filepath.Join(parts[0],parts[1],parts[2]))
		prefix:=oldAlbumRel+"/"
		var remaining int
		if err:=env.ReadOnlyDB.QueryRowContext(r.Context(),"SELECT COUNT(*) FROM music_tracks WHERE LEFT(relative_path,CHAR_LENGTH(?))=?",prefix,prefix).Scan(&remaining);err==nil && remaining==0 {
			if oldAlbumDir,resolveErr:=tenant.ResolveWithinRoot(env.MusicRoot,oldAlbumRel);resolveErr==nil {
				_ = os.Remove(oldAlbumDir) // Remove only an empty directory; never recursively delete unindexed files or artwork.
			}
		}
	}
	writeJSON(w,200,map[string]any{"curated":true,"trackId":req.TrackID,"relativePath":newPath})
}


 // HandleUncurateTrack moves one curated audio file back into the non-curated
 // tree. The authenticated tenant environment is the only filesystem/database
 // scope used by this operation.
 func (m *Manager) HandleUncurateTrack(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
  if r.Method != http.MethodPost { http.Error(w, "method not allowed", http.StatusMethodNotAllowed); return }
  if env.Validate() != nil { http.Error(w, "music library unavailable", http.StatusServiceUnavailable); return }
  if !m.lockCuration(w, env) { return }
  defer m.mu.Unlock()

  var req struct { TrackID int64 `json:"trackId"` }
  dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
  dec.DisallowUnknownFields()
  if err := dec.Decode(&req); err != nil || req.TrackID < 1 { http.Error(w, "invalid curation removal request", http.StatusBadRequest); return }

  tx, err := env.WriteDB.BeginTx(r.Context(), nil)
  if err != nil { http.Error(w, "could not begin curation removal", http.StatusInternalServerError); return }
  defer func() { _ = tx.Rollback() }()

  var oldPath string
  var albumID sql.NullInt64
  err = tx.QueryRowContext(r.Context(), "SELECT relative_path, album_id FROM music_tracks WHERE track_id=? AND curated=1 AND is_missing=0 FOR UPDATE", req.TrackID).Scan(&oldPath, &albumID)
  if errors.Is(err, sql.ErrNoRows) { http.NotFound(w, r); return }
  if err != nil { http.Error(w, "could not locate curated track", http.StatusInternalServerError); return }

  oldClean := filepath.Clean(filepath.FromSlash(oldPath))
  oldSlash := filepath.ToSlash(oldClean)
  if !strings.HasPrefix(oldSlash, "curated/") { http.Error(w, "track is not inside the curated library", http.StatusForbidden); return }
  newPath := filepath.ToSlash(filepath.Join("non-curated", strings.TrimPrefix(oldSlash, "curated/")))
  source, exists, err := resolveTrackFile(env.MusicRoot, oldPath)
  if err != nil || !exists { http.Error(w, "source audio file is missing or unsafe", http.StatusForbidden); return }
  destination, err := tenant.ResolveWithinRoot(env.MusicRoot, newPath)
  if err != nil { http.Error(w, "non-curated destination is unsafe", http.StatusForbidden); return }
  if _, err := os.Lstat(destination); err == nil { http.Error(w, "a file already exists at the non-curated destination; resolve the filename conflict first", http.StatusConflict); return
  } else if !errors.Is(err, os.ErrNotExist) { http.Error(w, "could not inspect non-curated destination", http.StatusInternalServerError); return }
  if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil { http.Error(w, "could not create non-curated folders", http.StatusInternalServerError); return }
  if err := copyRegularFile(source, destination); err != nil { http.Error(w, "could not copy audio file into non-curated library: "+err.Error(), http.StatusInternalServerError); return }

  parts := strings.Split(oldSlash, "/")
  if len(parts) >= 4 {
   for _, depth := range []int{2, 3} {
    sourceRel := filepath.ToSlash(filepath.Join(parts[:depth]...))
    destinationRel := filepath.ToSlash(filepath.Join(append([]string{"non-curated"}, parts[1:depth]...)...))
    srcDir, resolveErr := tenant.ResolveWithinRoot(env.MusicRoot, sourceRel)
    if resolveErr != nil { _ = os.Remove(destination); http.Error(w, "artist or album artwork folder is unsafe", http.StatusForbidden); return }
    dstDir, resolveErr := tenant.ResolveWithinRoot(env.MusicRoot, destinationRel)
    if resolveErr != nil { _ = os.Remove(destination); http.Error(w, "non-curated artwork destination is unsafe", http.StatusForbidden); return }
    if copyErr := copyArtworkSidecars(srcDir, dstDir); copyErr != nil && !errors.Is(copyErr, os.ErrNotExist) { _ = os.Remove(destination); http.Error(w, "could not copy artist or album artwork: "+copyErr.Error(), http.StatusInternalServerError); return }
   }
  }

  hash := sha256.Sum256([]byte(newPath))
  if _, err := tx.ExecContext(r.Context(), "UPDATE music_tracks SET relative_path=?, path_hash=?, curated=0 WHERE track_id=?", newPath, hash[:], req.TrackID); err != nil { _ = os.Remove(destination); http.Error(w, "audio copied but catalogue update failed", http.StatusInternalServerError); return }

  if albumID.Valid {
   var oldAlbumPath string
   if err := tx.QueryRowContext(r.Context(), "SELECT relative_path FROM music_albums WHERE album_id=?", albumID.Int64).Scan(&oldAlbumPath); err != nil { _ = os.Remove(destination); http.Error(w, "could not load curated album", http.StatusInternalServerError); return }
   if strings.HasPrefix(filepath.ToSlash(oldAlbumPath), "curated/") {
    newAlbumPath := filepath.ToSlash(filepath.Join("non-curated", strings.TrimPrefix(filepath.ToSlash(oldAlbumPath), "curated/")))
    albumHash := sha256.Sum256([]byte(newAlbumPath))
    var nonCuratedAlbumID int64
    lookupErr := tx.QueryRowContext(r.Context(), "SELECT album_id FROM music_albums WHERE path_hash=? LIMIT 1", albumHash[:]).Scan(&nonCuratedAlbumID)
    if lookupErr == nil {
     if _, err := tx.ExecContext(r.Context(), "UPDATE music_tracks SET album_id=? WHERE track_id=?", nonCuratedAlbumID, req.TrackID); err != nil { _ = os.Remove(destination); http.Error(w, "could not link track to existing non-curated album", http.StatusInternalServerError); return }
    } else if errors.Is(lookupErr, sql.ErrNoRows) {
     var remaining int
     if err := tx.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM music_tracks WHERE album_id=? AND curated=1 AND track_id<>?", albumID.Int64, req.TrackID).Scan(&remaining); err != nil { _ = os.Remove(destination); http.Error(w, "could not verify remaining curated album tracks", http.StatusInternalServerError); return }
     if remaining == 0 {
      if _, err := tx.ExecContext(r.Context(), "UPDATE music_albums SET relative_path=?, path_hash=?, cover_path=REPLACE(cover_path,'curated/','non-curated/'), curated=0 WHERE album_id=?", newAlbumPath, albumHash[:], albumID.Int64); err != nil { _ = os.Remove(destination); http.Error(w, "could not update non-curated album", http.StatusInternalServerError); return }
     } else {
      result, err := tx.ExecContext(r.Context(), `INSERT INTO music_albums (title,normalized_title,album_artist_id,album_artist_credit,musicbrainz_release_id,musicbrainz_release_group_id,release_year,relative_path,path_hash,cover_path,curated,is_missing,last_seen_scan_id,title_translated,title_romanized,original_date,musicbrainz_album_artist_id,metadata_json)
       SELECT title,normalized_title,album_artist_id,album_artist_credit,musicbrainz_release_id,musicbrainz_release_group_id,release_year,?,?,REPLACE(cover_path,'curated/','non-curated/'),0,is_missing,last_seen_scan_id,title_translated,title_romanized,original_date,musicbrainz_album_artist_id,metadata_json FROM music_albums WHERE album_id=?`, newAlbumPath, albumHash[:], albumID.Int64)
      if err != nil { _ = os.Remove(destination); http.Error(w, "could not create non-curated album catalogue entry", http.StatusInternalServerError); return }
      nonCuratedAlbumID, err = result.LastInsertId()
      if err != nil { _ = os.Remove(destination); http.Error(w, "could not identify non-curated album catalogue entry", http.StatusInternalServerError); return }
      if _, err := tx.ExecContext(r.Context(), "INSERT INTO music_album_artists (album_id,artist_id,artist_role,position) SELECT ?,artist_id,artist_role,position FROM music_album_artists WHERE album_id=?", nonCuratedAlbumID, albumID.Int64); err != nil { _ = os.Remove(destination); http.Error(w, "could not copy non-curated album artist credits", http.StatusInternalServerError); return }
      if _, err := tx.ExecContext(r.Context(), "UPDATE music_tracks SET album_id=? WHERE track_id=?", nonCuratedAlbumID, req.TrackID); err != nil { _ = os.Remove(destination); http.Error(w, "could not link track to non-curated album", http.StatusInternalServerError); return }
     }
    } else { _ = os.Remove(destination); http.Error(w, "could not check for an existing non-curated album", http.StatusInternalServerError); return }
   }
  }

  if err := tx.Commit(); err != nil { _ = os.Remove(destination); http.Error(w, "catalogue update could not be committed; source file was retained", http.StatusInternalServerError); return }
  if err := os.Remove(source); err != nil { http.Error(w, "curation was removed in the catalogue, but the original curated file could not be removed; both copies were retained", http.StatusInternalServerError); return }
  writeJSON(w, http.StatusOK, map[string]any{"curated": false, "trackId": req.TrackID, "relativePath": newPath})
}

func copyRegularFile(source,destination string) error {
	in,err:=os.Open(source);if err!=nil{return err};defer func(){ _ = in.Close() }()
	info,err:=in.Stat();if err!=nil||!info.Mode().IsRegular(){return errors.New("source is not a regular file")}
	out,err:=os.OpenFile(destination,os.O_WRONLY|os.O_CREATE|os.O_EXCL,info.Mode().Perm());if err!=nil{return err}
	_,copyErr:=io.Copy(out,in);closeErr:=out.Close();if copyErr!=nil{_ = os.Remove(destination);return copyErr};return closeErr
}

func copyArtworkSidecars(sourceDir,destinationDir string) error {
	sourceInfo,err:=os.Lstat(sourceDir)
	if err!=nil{return err}
	if !sourceInfo.IsDir() || sourceInfo.Mode()&os.ModeSymlink!=0{return errors.New("artwork source is not a regular directory")}
	if destinationInfo,statErr:=os.Lstat(destinationDir);statErr==nil {
		if !destinationInfo.IsDir() || destinationInfo.Mode()&os.ModeSymlink!=0{return errors.New("artwork destination is not a regular directory")}
	} else if !errors.Is(statErr,os.ErrNotExist) { return statErr }
	entries,err:=os.ReadDir(sourceDir);if err!=nil{return err}
	for _,entry:=range entries{
		if entry.IsDir()||entry.Type()&os.ModeSymlink!=0{continue}
		ext:=strings.ToLower(filepath.Ext(entry.Name()))
		switch ext{case ".jpg",".jpeg",".png",".webp",".avif",".gif":default:continue}
		src:=filepath.Join(sourceDir,entry.Name());dst:=filepath.Join(destinationDir,entry.Name())
		if _,err:=os.Lstat(dst);err==nil{continue}else if !errors.Is(err,os.ErrNotExist){return err}
		if err:=os.MkdirAll(destinationDir,0755);err!=nil{return err}
		if err:=copyRegularFile(src,dst);err!=nil{return err}
	}
	return nil
}
