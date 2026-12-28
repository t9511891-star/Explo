package catalog

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"explo/src/web/backend/tenant"
)

type albumRepairTrackTarget struct {
	TrackID int64 `json:"trackId"`
	Title string `json:"title"`
	ArtistCredit string `json:"artistCredit"`
	RelativePath string `json:"relativePath"`
	FileHash string `json:"fileHash"`
}

func (m *Manager) HandleAlbumRepairTracks(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	albumID, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("albumId")),10,64)
	if err != nil || albumID <= 0 { http.Error(w,"a valid albumId is required",http.StatusBadRequest); return }
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`SELECT track_id,title,artist_credit,relative_path,LOWER(HEX(file_hash))
		FROM music_tracks WHERE album_id=? AND is_missing=0 ORDER BY disc_number,track_number,track_id`,albumID)
	if err!=nil { http.Error(w,"could not load tracks for album metadata review",http.StatusInternalServerError); return }
	defer func(){ _ = rows.Close() }()
	tracks:=make([]albumRepairTrackTarget,0)
	for rows.Next() {
		var item albumRepairTrackTarget
		var path sql.NullString
		if err:=rows.Scan(&item.TrackID,&item.Title,&item.ArtistCredit,&path,&item.FileHash);err!=nil { http.Error(w,"could not read album tracks",http.StatusInternalServerError); return }
		if path.Valid { item.RelativePath=path.String }
		if item.RelativePath!="" { tracks=append(tracks,item) }
	}
	if err:=rows.Err();err!=nil { http.Error(w,"could not read album tracks",http.StatusInternalServerError); return }
	writeJSON(w,http.StatusOK,map[string]any{"albumId":albumID,"tracks":tracks,"total":len(tracks)})
}
