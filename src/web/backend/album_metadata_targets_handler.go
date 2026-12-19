package backend

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"

	"explo/src/web/backend/tenant"
)

type albumMetadataTarget struct {
	TrackID int64 `json:"track_id"`
	AlbumID int64 `json:"album_id"`
	AlbumTitle string `json:"album_title"`
	RelativePath string `json:"relative_path"`
	Title string `json:"title"`
	Artist string `json:"artist"`
	Curated bool `json:"curated"`
}

func (s *Server) handleAlbumMetadataTargets(w http.ResponseWriter,r *http.Request) {
	env,err:=tenant.FromContext(r.Context())
	if err!=nil{http.Error(w,"tenant music library unavailable",http.StatusServiceUnavailable);return}
	rawID:=r.URL.Query().Get("album_id")
	albumID,err:=strconv.ParseInt(rawID,10,64)
	if err!=nil||albumID<1{http.Error(w,"invalid album ID",http.StatusBadRequest);return}
	var normalizedTitle,albumArtist,releaseID,releaseGroupID string
	err=env.ReadOnlyDB.QueryRowContext(r.Context(),`SELECT normalized_title,album_artist_credit,COALESCE(musicbrainz_release_id,''),COALESCE(musicbrainz_release_group_id,'')
		FROM music_albums WHERE album_id=? AND is_missing=0`,albumID).Scan(&normalizedTitle,&albumArtist,&releaseID,&releaseGroupID)
	if err==sql.ErrNoRows{http.NotFound(w,r);return}
	if err!=nil{http.Error(w,"could not load album identity",http.StatusInternalServerError);return}
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`SELECT t.track_id,a.album_id,a.title,t.relative_path,t.title,t.artist_credit,t.curated
		FROM music_tracks t JOIN music_albums a ON a.album_id=t.album_id
		WHERE t.is_missing=0 AND (
			a.album_id=? OR
			(?<>'' AND a.musicbrainz_release_id=?) OR
			(?<>'' AND ?<>'' AND a.normalized_title=? AND a.album_artist_credit=?)
		)
		ORDER BY a.curated DESC,a.title,t.disc_number,t.track_number,t.track_id`,
		albumID,releaseID,releaseID,normalizedTitle,albumArtist,normalizedTitle,albumArtist)
	if err!=nil{http.Error(w,"could not find matching album tracks",http.StatusInternalServerError);return}
	defer func(){_=rows.Close()}()
	targets:=make([]albumMetadataTarget,0)
	for rows.Next(){
		var target albumMetadataTarget
		if err:=rows.Scan(&target.TrackID,&target.AlbumID,&target.AlbumTitle,&target.RelativePath,&target.Title,&target.Artist,&target.Curated);err!=nil{http.Error(w,"could not read matching album tracks",http.StatusInternalServerError);return}
		targets=append(targets,target)
	}
	if err:=rows.Err();err!=nil{http.Error(w,"could not read matching album tracks",http.StatusInternalServerError);return}
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"album_id":albumID,"release_group_id":releaseGroupID,"targets":targets})
}
