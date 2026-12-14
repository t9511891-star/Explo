package catalog

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"explo/src/web/backend/tenant"
)

// HandleDetail returns one catalogue entity and its immediate children. All
// reads are served from the authenticated tenant's read-only database.
func (m *Manager) HandleDetail(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id < 1 {
		http.Error(w, "invalid music catalogue item", http.StatusBadRequest)
		return
	}
	switch kind {
	case "track":
		var item map[string]any
		var bpm, trackGain, trackPeak, albumGain, albumPeak sql.NullFloat64
		var trackNumber, discNumber sql.NullInt64
		var recordingID, trackID sql.NullString
		item = make(map[string]any)
		err = env.ReadOnlyDB.QueryRowContext(r.Context(), `
			SELECT t.track_id, t.title, t.artist_credit, COALESCE(ma.name,''), COALESCE(a.title,''),
			       t.relative_path, t.curated, t.duration_ms, t.bpm,
			       t.track_number, t.disc_number, t.replaygain_track_gain, t.replaygain_track_peak,
			       t.replaygain_album_gain, t.replaygain_album_peak,
			       t.musicbrainz_recording_id, t.musicbrainz_track_id,
			       COALESCE(a.release_year,0), COALESCE(a.album_artist_credit,'')
			FROM music_tracks t
			LEFT JOIN music_albums a ON a.album_id=t.album_id
			LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id
			WHERE t.track_id=? AND t.is_missing=0`, id).Scan(
			&item["id"], &item["title"], &item["artistCredit"], &item["mainArtist"], &item["album"],
			&item["relativePath"], &item["curated"], &item["durationMs"], &bpm,
			&trackNumber, &discNumber, &trackGain, &trackPeak, &albumGain, &albumPeak,
			&recordingID, &trackID, &item["releaseYear"], &item["albumArtistCredit"])
		if err == sql.ErrNoRows { http.NotFound(w,r); return }
		if err != nil { http.Error(w,"could not load track details",http.StatusInternalServerError); return }
		putNull(item,"bpm",bpm); putNull(item,"trackNumber",trackNumber); putNull(item,"discNumber",discNumber)
		putNull(item,"replayGainTrackGain",trackGain); putNull(item,"replayGainTrackPeak",trackPeak)
		putNull(item,"replayGainAlbumGain",albumGain); putNull(item,"replayGainAlbumPeak",albumPeak)
		putNull(item,"musicBrainzRecordingId",recordingID); putNull(item,"musicBrainzTrackId",trackID)
		writeJSON(w,http.StatusOK,map[string]any{"item":item})
	case "album":
		var album AlbumSummary
		var mbRelease, mbGroup sql.NullString
		err = env.ReadOnlyDB.QueryRowContext(r.Context(), `
			SELECT a.album_id,a.title,a.album_artist_credit,COALESCE(ar.name,''),a.relative_path,
			       a.curated,COALESCE(a.release_year,0),COUNT(DISTINCT t.track_id),a.cover_path,
			       a.musicbrainz_release_id,a.musicbrainz_release_group_id
			FROM music_albums a LEFT JOIN music_artists ar ON ar.artist_id=a.album_artist_id
			LEFT JOIN music_tracks t ON t.album_id=a.album_id AND t.is_missing=0
			WHERE a.album_id=? AND a.is_missing=0 GROUP BY a.album_id`, id).Scan(
			&album.ID,&album.Title,&album.ArtistCredit,&album.MainArtist,&album.RelativePath,
			&album.Curated,&album.ReleaseYear,&album.TrackCount,&album.CoverPath,&mbRelease,&mbGroup)
		if err == sql.ErrNoRows { http.NotFound(w,r); return }
		if err != nil { http.Error(w,"could not load album details",http.StatusInternalServerError); return }
		tracks, err := albumTracks(r,env,id)
		if err != nil { http.Error(w,"could not load album tracks",http.StatusInternalServerError); return }
		writeJSON(w,http.StatusOK,map[string]any{"item":album,"musicBrainzReleaseId":nullableValue(mbRelease),"musicBrainzReleaseGroupId":nullableValue(mbGroup),"tracks":tracks})
	case "artist":
		var artist ArtistSummary
		var mbID sql.NullString
		err = env.ReadOnlyDB.QueryRowContext(r.Context(), `
			SELECT a.artist_id,a.name,a.sort_name,COUNT(DISTINCT ta.track_id),COUNT(DISTINCT aa.album_id),a.musicbrainz_artist_id
			FROM music_artists a
			LEFT JOIN music_track_artists ta ON ta.artist_id=a.artist_id
			LEFT JOIN music_tracks t ON t.track_id=ta.track_id AND t.is_missing=0
			LEFT JOIN music_album_artists aa ON aa.artist_id=a.artist_id
			LEFT JOIN music_albums al ON al.album_id=aa.album_id AND al.is_missing=0
			WHERE a.artist_id=? GROUP BY a.artist_id`,id).Scan(&artist.ID,&artist.Name,&artist.SortName,&artist.TrackCount,&artist.AlbumCount,&mbID)
		if err == sql.ErrNoRows { http.NotFound(w,r); return }
		if err != nil { http.Error(w,"could not load artist details",http.StatusInternalServerError); return }
		albums, err := artistAlbums(r,env,id)
		if err != nil { http.Error(w,"could not load artist albums",http.StatusInternalServerError); return }
		writeJSON(w,http.StatusOK,map[string]any{"item":artist,"musicBrainzArtistId":nullableValue(mbID),"albums":albums})
	default:
		http.Error(w,"invalid music catalogue item type",http.StatusBadRequest)
	}
}

func putNull(target map[string]any,key string,value any) {
	switch v:=value.(type) {
	case sql.NullFloat64: if v.Valid { target[key]=v.Float64 }
	case sql.NullInt64: if v.Valid { target[key]=v.Int64 }
	case sql.NullString: if v.Valid { target[key]=v.String }
	}
}
func nullableValue(v sql.NullString) any { if v.Valid { return v.String }; return nil }

func albumTracks(r *http.Request, env tenant.Environment, albumID int64) ([]TrackSummary,error) {
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`
		SELECT t.track_id,t.title,t.artist_credit,COALESCE(ma.name,''),COALESCE(a.title,''),
		       t.relative_path,t.curated,t.duration_ms,COALESCE(t.bpm,0),
		       COALESCE(t.replaygain_track_gain,0),COALESCE(t.replaygain_album_gain,0),COALESCE(a.cover_path,'')
		FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id
		LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id
		WHERE t.album_id=? AND t.is_missing=0 ORDER BY COALESCE(t.disc_number,1),COALESCE(t.track_number,65535),t.title,t.track_id`,albumID)
	if err!=nil{return nil,err}; defer rows.Close()
	items:=make([]TrackSummary,0)
	for rows.Next(){var t TrackSummary;if err:=rows.Scan(&t.ID,&t.Title,&t.ArtistCredit,&t.MainArtist,&t.Album,&t.RelativePath,&t.Curated,&t.DurationMS,&t.BPM,&t.ReplayGainTrackGain,&t.ReplayGainAlbumGain,&t.CoverPath);err!=nil{return nil,err};items=append(items,t)}
	return items,rows.Err()
}
func artistAlbums(r *http.Request, env tenant.Environment, artistID int64) ([]AlbumSummary,error) {
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`
		SELECT DISTINCT a.album_id,a.title,a.album_artist_credit,COALESCE(ar.name,''),a.relative_path,
		       a.curated,COALESCE(a.release_year,0),
		       (SELECT COUNT(*) FROM music_tracks t WHERE t.album_id=a.album_id AND t.is_missing=0),a.cover_path
		FROM music_albums a
		LEFT JOIN music_album_artists aa ON aa.album_id=a.album_id
		LEFT JOIN music_artists ar ON ar.artist_id=a.album_artist_id
		WHERE a.is_missing=0 AND (aa.artist_id=? OR a.album_artist_id=?)
		ORDER BY COALESCE(a.release_year,0),a.title,a.album_id`,artistID,artistID)
	if err!=nil{return nil,err}; defer rows.Close()
	items:=make([]AlbumSummary,0)
	for rows.Next(){var a AlbumSummary;if err:=rows.Scan(&a.ID,&a.Title,&a.ArtistCredit,&a.MainArtist,&a.RelativePath,&a.Curated,&a.ReleaseYear,&a.TrackCount,&a.CoverPath);err!=nil{return nil,err};items=append(items,a)}
	return items,rows.Err()
}
