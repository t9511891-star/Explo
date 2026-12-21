package catalog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"explo/src/web/backend/tenant"
)

type DuplicateAlbumIdentity struct {
	ID int64 `json:"id"`
	Title string `json:"title"`
	Path string `json:"path"`
	ArtistID int64 `json:"artistId,omitempty"`
	Artist string `json:"artist,omitempty"`
	MusicBrainzReleaseID string `json:"musicBrainzReleaseId,omitempty"`
	MusicBrainzReleaseGroupID string `json:"musicBrainzReleaseGroupId,omitempty"`
	TrackCount int `json:"trackCount"`
}

type DuplicateAlbumGroup struct {
	NormalizedTitle string `json:"normalizedTitle"`
	Albums []DuplicateAlbumIdentity `json:"albums"`
}

func (m *Manager) HandleAlbumDuplicateList(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), `
		SELECT a.normalized_title, a.album_id, a.title, a.relative_path,
		       COALESCE(a.album_artist_id, 0), COALESCE(ar.name, ''),
		       COALESCE(a.musicbrainz_release_id, ''), COALESCE(a.musicbrainz_release_group_id, ''),
		       (SELECT COUNT(*) FROM music_tracks t WHERE t.album_id=a.album_id AND t.is_missing=0)
		  FROM music_albums a LEFT JOIN music_artists ar ON ar.artist_id=a.album_artist_id
		 WHERE a.is_missing=0
		   AND a.normalized_title IN (SELECT normalized_title FROM music_albums WHERE is_missing=0 GROUP BY normalized_title HAVING COUNT(*)>1)
		 ORDER BY a.normalized_title, a.album_id`)
	if err != nil { http.Error(w, "could not load duplicate album identities", http.StatusInternalServerError); return }
	defer func() { _ = rows.Close() }()
	groups := make([]DuplicateAlbumGroup, 0)
	index := map[string]int{}
	for rows.Next() {
		var normalized string
		var album DuplicateAlbumIdentity
		if err := rows.Scan(&normalized, &album.ID, &album.Title, &album.Path, &album.ArtistID, &album.Artist, &album.MusicBrainzReleaseID, &album.MusicBrainzReleaseGroupID, &album.TrackCount); err != nil { http.Error(w, "could not read duplicate album identities", http.StatusInternalServerError); return }
		i, ok := index[normalized]
		if !ok { i=len(groups); index[normalized]=i; groups=append(groups, DuplicateAlbumGroup{NormalizedTitle:normalized, Albums:[]DuplicateAlbumIdentity{}}) }
		groups[i].Albums=append(groups[i].Albums, album)
	}
	if err := rows.Err(); err != nil { http.Error(w, "could not read duplicate album identities", http.StatusInternalServerError); return }
	writeJSON(w, http.StatusOK, map[string]any{"groups":groups,"total":len(groups)})
}

type reconcileAlbumRequest struct {
	SourceAlbumID int64 `json:"sourceAlbumId"`
	CanonicalAlbumID int64 `json:"canonicalAlbumId"`
	Confirm bool `json:"confirm"`
}

func (m *Manager) HandleAlbumDuplicateReconcile(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	r.Body=http.MaxBytesReader(w,r.Body,4096)
	var input reconcileAlbumRequest
	decoder:=json.NewDecoder(r.Body); decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&input); err!=nil || input.SourceAlbumID<=0 || input.CanonicalAlbumID<=0 || input.SourceAlbumID==input.CanonicalAlbumID { http.Error(w,"sourceAlbumId and canonicalAlbumId must be different positive IDs",http.StatusBadRequest); return }
	if !input.Confirm { http.Error(w,"explicit confirmation is required to reconcile album identities",http.StatusBadRequest); return }
	tx,err:=env.WriteDB.BeginTx(r.Context(),nil); if err!=nil { http.Error(w,"could not begin album reconciliation",http.StatusInternalServerError); return }; defer func(){ _=tx.Rollback() }()
	type identity struct { id int64; normalized string; artist int64; mbid,group string }
	load:=func(id int64)(identity,error){ var a identity; err:=tx.QueryRowContext(r.Context(),`SELECT album_id,normalized_title,COALESCE(album_artist_id,0),COALESCE(musicbrainz_release_id,''),COALESCE(musicbrainz_release_group_id,'') FROM music_albums WHERE album_id=? AND is_missing=0 FOR UPDATE`,id).Scan(&a.id,&a.normalized,&a.artist,&a.mbid,&a.group); return a,err }
	source,err:=load(input.SourceAlbumID); if err!=nil { http.Error(w,"source album was not found",http.StatusNotFound); return }
	target,err:=load(input.CanonicalAlbumID); if err!=nil { http.Error(w,"canonical album was not found",http.StatusNotFound); return }
	if strings.TrimSpace(source.normalized)=="" || source.normalized!=target.normalized { http.Error(w,"only albums with the same normalized title can be reconciled",http.StatusBadRequest); return }
	if source.artist!=target.artist { http.Error(w,"albums have different album-artist identities; reconcile or correct their artist credits first",http.StatusConflict); return }
	if source.mbid!="" && target.mbid!="" && !strings.EqualFold(source.mbid,target.mbid) { http.Error(w,"albums have conflicting MusicBrainz release IDs",http.StatusConflict); return }
	if source.group!="" && target.group!="" && !strings.EqualFold(source.group,target.group) { http.Error(w,"albums have conflicting MusicBrainz release-group IDs",http.StatusConflict); return }
	// Preserve every track and ordered artist credit. Only the album identity
	// foreign key is redirected; files and folders are never moved by a merge.
	if _,err:=tx.ExecContext(r.Context(),"UPDATE music_tracks SET album_id=? WHERE album_id=?",target.id,source.id); err!=nil { http.Error(w,"could not transfer album tracks",http.StatusInternalServerError); return }
	if _,err:=tx.ExecContext(r.Context(),`INSERT INTO music_album_artists (album_id,artist_id,position,artist_role)
		SELECT ?,s.artist_id,s.position,s.artist_role FROM music_album_artists s
		WHERE s.album_id=? AND NOT EXISTS (SELECT 1 FROM music_album_artists t WHERE t.album_id=? AND t.artist_id=s.artist_id AND t.position=s.position)`,target.id,source.id,target.id); err!=nil { http.Error(w,"could not transfer album artist credits",http.StatusInternalServerError); return }
	if target.mbid=="" && source.mbid!="" { if _,err:=tx.ExecContext(r.Context(),"UPDATE music_albums SET musicbrainz_release_id=? WHERE album_id=?",source.mbid,target.id); err!=nil { http.Error(w,"could not transfer MusicBrainz release ID",http.StatusInternalServerError); return } }
	if target.group=="" && source.group!="" { if _,err:=tx.ExecContext(r.Context(),"UPDATE music_albums SET musicbrainz_release_group_id=? WHERE album_id=?",source.group,target.id); err!=nil { http.Error(w,"could not transfer MusicBrainz release-group ID",http.StatusInternalServerError); return } }
	if _,err:=tx.ExecContext(r.Context(),"DELETE FROM music_album_artists WHERE album_id=?",source.id); err!=nil { http.Error(w,"could not remove source album credits",http.StatusInternalServerError); return }
	if _,err:=tx.ExecContext(r.Context(),"DELETE FROM music_albums WHERE album_id=?",source.id); err!=nil { http.Error(w,"could not remove source album identity",http.StatusInternalServerError); return }
	if err:=tx.Commit(); err!=nil { http.Error(w,fmt.Sprintf("could not commit album reconciliation: %v",err),http.StatusInternalServerError); return }
	writeJSON(w,http.StatusOK,map[string]any{"reconciled":true,"sourceAlbumId":source.id,"canonicalAlbumId":target.id,"message":"Album identity merged. Track files and folders were left untouched."})
}
