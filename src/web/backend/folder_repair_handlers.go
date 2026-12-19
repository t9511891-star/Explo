package backend

import (
	"encoding/json"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strings"

	"explo/src/web/backend/folderrepair"
	"explo/src/web/backend/tenant"
)

func (s *Server) folderRepairService(r *http.Request) (folderrepair.Service,error) {
	env,err:=tenant.FromContext(r.Context())
	if err!=nil{return folderrepair.Service{},err}
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`SELECT t.relative_path,a.relative_path
		FROM music_tracks t JOIN music_albums a ON a.album_id=t.album_id
		WHERE t.is_missing=0 ORDER BY t.track_id`)
	if err!=nil{return folderrepair.Service{},err}
	defer func(){ _ = rows.Close() }()
	tracks:=make([]folderrepair.TrackLocation,0)
	for rows.Next(){
		var trackPath,albumPath sql.NullString
		if err:=rows.Scan(&trackPath,&albumPath);err!=nil{return folderrepair.Service{},err}
		if !trackPath.Valid||!albumPath.Valid{continue}
		tracks=append(tracks,folderrepair.TrackLocation{RelativePath:trackPath.String,AlbumPath:albumPath.String})
	}
	if err:=rows.Err();err!=nil{return folderrepair.Service{},err}
	return folderrepair.Service{MusicRoot:env.MusicRoot,DataRoot:env.DataRoot,Tracks:tracks},nil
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
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(result)
}
