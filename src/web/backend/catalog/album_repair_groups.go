package catalog

import (
 "fmt"
 "net/http"
 "log/slog"
 "strings"
 "explo/src/web/backend/tenant"
)

type AlbumRepairAlbumIdentity struct {
 AlbumID int64 `json:"albumId"`
 Title string `json:"title"`
 ArtistCredit string `json:"artistCredit"`
 RelativePath string `json:"relativePath"`
 ReleaseID string `json:"releaseId,omitempty"`
 ReleaseGroupID string `json:"releaseGroupId,omitempty"`
 AlbumArtistMusicBrainzID string `json:"albumArtistMusicBrainzId,omitempty"`
 ReleaseYear int `json:"releaseYear,omitempty"`
 ReleaseDate string `json:"originalDate,omitempty"`
 TrackCount int `json:"trackCount"`
 Verification string `json:"verification"`
 VerifiedReleaseID string `json:"verifiedReleaseId,omitempty"`
}
type AlbumRepairAlbumGroup struct {
 Key string `json:"key"`
 NormalizedTitle string `json:"normalizedTitle"`
 AlbumArtistID int64 `json:"albumArtistId,omitempty"`
 AlbumArtistCredit string `json:"albumArtistCredit"`
 Albums []AlbumRepairAlbumIdentity `json:"albums"`
}

func albumRepairVerifiedFlag(value bool) int { if value { return 1 }; return 0 }

func (m *Manager) HandleAlbumRepairGroups(w http.ResponseWriter,r *http.Request,env tenant.Environment) {
 includeVerified := r.URL.Query().Get("includeVerified") == "true"
 rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`
 SELECT a.normalized_title,COALESCE(a.album_artist_id,0),a.album_artist_credit,a.album_id,a.title,a.relative_path,
        COALESCE(a.musicbrainz_release_id,''),COALESCE(a.musicbrainz_release_group_id,''),COALESCE(a.musicbrainz_album_artist_id,''),COALESCE(a.release_year,0),COALESCE(a.original_date,''),
        (SELECT COUNT(*) FROM music_tracks t WHERE t.album_id=a.album_id AND t.is_missing=0),
        CASE WHEN EXISTS(SELECT 1 FROM music_album_release_verifications v WHERE v.album_id=a.album_id AND v.decision='verified') OR EXISTS(SELECT 1 FROM music_verified_album_releases d WHERE d.source_album_id=a.album_id AND d.source_track_id=0 AND d.decision='verified') THEN 'verified'
             WHEN COALESCE(a.musicbrainz_release_id,'')='' THEN 'no-release-id'
             ELSE COALESCE((SELECT v.decision FROM music_album_release_verifications v WHERE v.album_id=a.album_id AND v.release_id=a.musicbrainz_release_id),'unverified') END,
        COALESCE((SELECT v.release_id FROM music_album_release_verifications v WHERE v.album_id=a.album_id AND v.decision='verified' ORDER BY v.reviewed_at DESC LIMIT 1),(SELECT d.release_id FROM music_verified_album_releases d WHERE d.source_album_id=a.album_id AND d.source_track_id=0 AND d.decision='verified' ORDER BY d.verified_at DESC LIMIT 1),'')
   FROM music_albums a
  WHERE a.is_missing=0 AND LOWER(TRIM(a.title))<>'single'
    AND EXISTS(SELECT 1 FROM music_tracks t WHERE t.album_id=a.album_id AND t.is_missing=0)
    AND (?=1 OR (NOT EXISTS(SELECT 1 FROM music_album_release_verifications v WHERE v.album_id=a.album_id AND v.decision='verified') AND NOT EXISTS(SELECT 1 FROM music_verified_album_releases d WHERE d.source_album_id=a.album_id AND d.source_track_id=0 AND d.decision='verified')))
    AND (?=1 OR (COALESCE(a.musicbrainz_release_id,'')='' OR COALESCE(a.musicbrainz_release_group_id,'')='' OR COALESCE(a.musicbrainz_album_artist_id,'')='' OR COALESCE(a.album_artist_credit,'')='' OR COALESCE(a.release_year,0)=0 OR (NOT EXISTS(SELECT 1 FROM music_album_release_verifications v WHERE v.album_id=a.album_id AND v.decision='verified') AND NOT EXISTS(SELECT 1 FROM music_verified_album_releases d WHERE d.source_album_id=a.album_id AND d.source_track_id=0 AND d.decision='verified'))))
  ORDER BY a.normalized_title,a.album_artist_id,a.album_artist_credit,a.title,a.album_id`, albumRepairVerifiedFlag(includeVerified), albumRepairVerifiedFlag(includeVerified))
 if err!=nil{slog.Error("album metadata consistency query failed","user_id",env.UserID,"database",env.DatabaseName,"err",err);http.Error(w,"could not load album metadata consistency queue",http.StatusInternalServerError);return}
 defer func(){_ = rows.Close()}()
 groups:=[]AlbumRepairAlbumGroup{};index:=map[string]int{}
 for rows.Next(){
  var normalized,credit string;var artistID int64;var album AlbumRepairAlbumIdentity
  if err:=rows.Scan(&normalized,&artistID,&credit,&album.AlbumID,&album.Title,&album.RelativePath,&album.ReleaseID,&album.ReleaseGroupID,&album.AlbumArtistMusicBrainzID,&album.ReleaseYear,&album.ReleaseDate,&album.TrackCount,&album.Verification,&album.VerifiedReleaseID);err!=nil{slog.Error("album metadata consistency row scan failed","user_id",env.UserID,"database",env.DatabaseName,"album_id",album.AlbumID,"err",err);http.Error(w,"could not read album metadata consistency queue",500);return}
  identity:=fmt.Sprintf("artist:%d",artistID);if artistID==0{identity="credit:"+normalizedReleaseText(credit)}
  key:=strings.TrimSpace(normalized)+"|"+identity
  i,ok:=index[key];if !ok{i=len(groups);index[key]=i;groups=append(groups,AlbumRepairAlbumGroup{Key:key,NormalizedTitle:normalized,AlbumArtistID:artistID,AlbumArtistCredit:credit,Albums:[]AlbumRepairAlbumIdentity{}})}
  groups[i].Albums=append(groups[i].Albums,album)
 }
 if err:=rows.Err();err!=nil{slog.Error("album metadata consistency row iteration failed","user_id",env.UserID,"database",env.DatabaseName,"err",err);http.Error(w,"could not read album metadata consistency queue",500);return}
 writeJSON(w,http.StatusOK,map[string]any{"groups":groups,"total":len(groups)})
}
