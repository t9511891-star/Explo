package backend

import (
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
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`SELECT t.relative_path,a.title,COALESCE(artist.name,'')
		FROM music_tracks t JOIN music_albums a ON a.album_id=t.album_id
		LEFT JOIN music_artists artist ON artist.artist_id=t.main_artist_id
		WHERE t.is_missing=0 ORDER BY t.track_id`)
	if err!=nil{return folderrepair.Service{},err}
	defer func(){ _ = rows.Close() }()
	tracks:=make([]folderrepair.TrackLocation,0)
	for rows.Next(){
		var trackPath,albumTitle,artistTitle sql.NullString
		if err:=rows.Scan(&trackPath,&albumTitle,&artistTitle);err!=nil{return folderrepair.Service{},err}
		if !trackPath.Valid||!albumTitle.Valid{continue}
		tracks=append(tracks,folderrepair.TrackLocation{RelativePath:trackPath.String,ArtistTitle:artistTitle.String,AlbumTitle:albumTitle.String})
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
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(result)
}
