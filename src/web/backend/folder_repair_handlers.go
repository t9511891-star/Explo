package backend

import (
	"crypto/sha256"
	"encoding/json"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"explo/src/web/backend/folderrepair"
	"explo/src/web/backend/tenant"
)

func (s *Server) folderRepairService(r *http.Request) (folderrepair.Service,error) {
	env,err:=tenant.FromContext(r.Context())
	if err!=nil{return folderrepair.Service{},err}
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`SELECT t.relative_path,a.title,
		COALESCE(album_artist.name,artist.name,''),
		CASE WHEN a.release_type='Single' OR EXISTS (
			SELECT 1 FROM music_album_release_verifications v
			WHERE v.album_id=a.album_id AND v.decision='verified'
			  AND v.evidence_json IS NOT NULL AND JSON_VALID(v.evidence_json)
			  AND LOWER(JSON_UNQUOTE(JSON_EXTRACT(v.evidence_json,'$.releaseType'))) LIKE 'single%'
		) THEN 1 ELSE 0 END
		FROM music_tracks t JOIN music_albums a ON a.album_id=t.album_id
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
		if !trackPath.Valid||!albumTitle.Valid{continue}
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

func (s *Server) handleFolderRepairApply(w http.ResponseWriter,r *http.Request) {
	service,err:=s.folderRepairService(r)
	if err!=nil{http.Error(w,"tenant music library unavailable",http.StatusServiceUnavailable);return}
	var input struct {
		PlanID string `json:"plan_id"`
		OperationIDs []string `json:"operation_ids"`
	}
	decoder:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1<<20))
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&input);err!=nil||strings.TrimSpace(input.PlanID)==""||len(input.OperationIDs)==0{
		http.Error(w,"invalid folder repair selection",http.StatusBadRequest);return
	}
	if err:=decoder.Decode(&struct{}{});!errors.Is(err,io.EOF){
		http.Error(w,"request must contain exactly one JSON object",http.StatusBadRequest);return
	}
	result,err:=service.Apply(r.Context(),input.PlanID,input.OperationIDs)
	if err!=nil{
		status:=http.StatusBadRequest
		if errors.Is(err,folderrepair.ErrStalePlan){status=http.StatusConflict}
		http.Error(w,err.Error(),status);return
	}
	env,err:=tenant.FromContext(r.Context())
	if err!=nil {
		rollbackErr:=service.RollbackApplied(result.Operations)
		if rollbackErr!=nil { http.Error(w,"folder moves completed but tenant context failed and rollback needs attention: "+rollbackErr.Error(),http.StatusInternalServerError); return }
		http.Error(w,"tenant catalogue unavailable; folder moves were rolled back",http.StatusServiceUnavailable); return
	}
	tx,err:=env.WriteDB.BeginTx(r.Context(),nil)
	if err!=nil {
		rollbackErr:=service.RollbackApplied(result.Operations)
		if rollbackErr!=nil { http.Error(w,"catalogue transaction failed and folder rollback needs attention: "+rollbackErr.Error(),http.StatusInternalServerError); return }
		http.Error(w,"could not start catalogue update; folder moves were rolled back",http.StatusInternalServerError); return
	}
	rollbackCatalogueAndFiles:=func(message string) {
		_ = tx.Rollback()
		if rollbackErr:=service.RollbackApplied(result.Operations); rollbackErr!=nil {
			http.Error(w,message+"; filesystem rollback also needs attention: "+rollbackErr.Error(),http.StatusInternalServerError)
		} else { http.Error(w,message+"; folder moves were rolled back",http.StatusInternalServerError) }
	}
	for _,op:=range result.Operations {
		if op.Kind!="move_misplaced_track" { continue }
		oldPath:=filepath.ToSlash(op.Source)
		newPath:=filepath.ToSlash(op.Destination)
		var albumID sql.NullInt64
		if queryErr:=tx.QueryRowContext(r.Context(),"SELECT album_id FROM music_tracks WHERE relative_path=? AND is_missing=0 FOR UPDATE",oldPath).Scan(&albumID); queryErr!=nil {
			rollbackCatalogueAndFiles("the moved track no longer has a matching catalogue row"); return
		}
		pathHash:=sha256.Sum256([]byte(newPath))
		update,updateErr:=tx.ExecContext(r.Context(),"UPDATE music_tracks SET relative_path=?, path_hash=? WHERE relative_path=? AND is_missing=0",newPath,pathHash[:],oldPath)
		if updateErr!=nil { rollbackCatalogueAndFiles("could not update the moved track catalogue path"); return }
		if affected,_:=update.RowsAffected(); affected!=1 { rollbackCatalogueAndFiles("the moved track no longer matches exactly one catalogue row"); return }
		newAlbumDir:=filepath.ToSlash(filepath.Dir(filepath.FromSlash(newPath)))
		newParts:=strings.Split(newAlbumDir,"/")
		if albumID.Valid && len(newParts)>=3 {
			albumHash:=sha256.Sum256([]byte(newAlbumDir))
			if _,updateErr=tx.ExecContext(r.Context(),"UPDATE music_albums SET relative_path=?, path_hash=?, catalogue_identity_hash=CASE WHEN musicbrainz_release_id IS NOT NULL AND musicbrainz_release_id<>'' THEN catalogue_identity_hash ELSE ? END WHERE album_id=?",newAlbumDir,albumHash[:],albumHash[:],albumID.Int64); updateErr!=nil {
				rollbackCatalogueAndFiles("could not update the moved album catalogue path"); return
			}
		}
	}
	if err:=tx.Commit();err!=nil {
		rollbackErr:=service.RollbackApplied(result.Operations)
		if rollbackErr!=nil { http.Error(w,"catalogue commit failed and filesystem rollback needs attention: "+rollbackErr.Error(),http.StatusInternalServerError); return }
		http.Error(w,"catalogue commit failed; folder moves were rolled back",http.StatusInternalServerError); return
	}
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(result)
}
