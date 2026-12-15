package catalog

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"explo/src/web/backend/tenant"
)

type TrackDetail struct {
	ID int64 `json:"id"`
	Title string `json:"title"`
	ArtistCredit string `json:"artistCredit"`
	MainArtist string `json:"mainArtist"`
	Album string `json:"album"`
	RelativePath string `json:"relativePath"`
	Curated bool `json:"curated"`
	DurationMS int64 `json:"durationMs"`
	BPM sql.NullInt64 `json:"-"`
	TrackNumber sql.NullInt64 `json:"-"`
	DiscNumber sql.NullInt64 `json:"-"`
	TrackGain sql.NullFloat64 `json:"-"`
	TrackPeak sql.NullFloat64 `json:"-"`
	AlbumGain sql.NullFloat64 `json:"-"`
	AlbumPeak sql.NullFloat64 `json:"-"`
	RecordingID sql.NullString `json:"-"`
	MusicBrainzTrackID sql.NullString `json:"-"`
	ReleaseYear int `json:"releaseYear"`
	AlbumArtistCredit string `json:"albumArtistCredit"`
	AlbumTranslated string
	AlbumRomanized string
	TitleTranslated string
	TitleRomanized string
	ArtistTranslated string
	ArtistRomanized string
	OriginalDate string
	Genres sql.NullString
	ISRCsJSON sql.NullString
	Media string
	TrackTotal sql.NullInt64
	DiscTotal sql.NullInt64
	MusicBrainzArtistID sql.NullString
	MusicBrainzAlbumID sql.NullString
	MusicBrainzReleaseGroupID sql.NullString
	MusicBrainzAlbumArtistID sql.NullString
	ArtistCreditNeedsReview bool
	ArtistCreditReviewReason sql.NullString
	MetadataJSON sql.NullString
}

func (m *Manager) HandleDetail(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id < 1 { http.Error(w,"invalid music catalogue item",http.StatusBadRequest); return }
	switch kind {
	case "track":
		var t TrackDetail
		err = env.ReadOnlyDB.QueryRowContext(r.Context(), `
			SELECT t.track_id,t.title,t.artist_credit,COALESCE(ma.name,''),COALESCE(a.title,''),
			       t.relative_path,t.curated,t.duration_ms,t.bpm,t.track_number,t.disc_number,
			       t.replaygain_track_gain,t.replaygain_track_peak,t.replaygain_album_gain,t.replaygain_album_peak,
			       t.musicbrainz_recording_id,t.musicbrainz_track_id,COALESCE(a.release_year,0),
			       COALESCE(a.album_artist_credit,''),COALESCE(a.title_translated,''),COALESCE(a.title_romanized,''),t.title_translated,t.title_romanized,t.artist_translated,t.artist_romanized,
			       t.original_date,t.genres,t.isrcs_json,t.media,t.track_total,t.disc_total,t.musicbrainz_artist_id,
			       t.musicbrainz_album_id,t.musicbrainz_release_group_id,t.musicbrainz_album_artist_id,
			       t.artist_credit_needs_review,t.artist_credit_review_reason,t.metadata_json
			FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id
			LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id
			WHERE t.track_id=? AND t.is_missing=0`,id).Scan(
			&t.ID,&t.Title,&t.ArtistCredit,&t.MainArtist,&t.Album,&t.RelativePath,&t.Curated,&t.DurationMS,
			&t.BPM,&t.TrackNumber,&t.DiscNumber,&t.TrackGain,&t.TrackPeak,&t.AlbumGain,&t.AlbumPeak,
			&t.RecordingID,&t.MusicBrainzTrackID,&t.ReleaseYear,&t.AlbumArtistCredit,
			&t.AlbumTranslated,&t.AlbumRomanized,&t.TitleTranslated,&t.TitleRomanized,&t.ArtistTranslated,&t.ArtistRomanized,&t.OriginalDate,&t.Genres,&t.ISRCsJSON,
			&t.Media,&t.TrackTotal,&t.DiscTotal,&t.MusicBrainzArtistID,&t.MusicBrainzAlbumID,&t.MusicBrainzReleaseGroupID,
			&t.MusicBrainzAlbumArtistID,&t.ArtistCreditNeedsReview,&t.ArtistCreditReviewReason,&t.MetadataJSON)
		if err==sql.ErrNoRows { http.NotFound(w,r); return }
		if err!=nil { http.Error(w,"could not load track details",http.StatusInternalServerError); return }
		artistCredits, err := trackArtistCredits(r, env, t.ID)
		if err != nil { http.Error(w,"could not load track artist credits",http.StatusInternalServerError); return }
		albumArtists, err := trackAlbumArtistCredits(r, env, t.ID)
		if err != nil { http.Error(w,"could not load track album artist credits",http.StatusInternalServerError); return }
		writeJSON(w,http.StatusOK,map[string]any{"item":map[string]any{
			"id":t.ID,"title":t.Title,"artistCredit":t.ArtistCredit,"mainArtist":t.MainArtist,"album":t.Album,
			"relativePath":t.RelativePath,"curated":t.Curated,"durationMs":t.DurationMS,"releaseYear":t.ReleaseYear,
			"albumArtistCredit":t.AlbumArtistCredit,"bpm":nullInt(t.BPM),"trackNumber":nullInt(t.TrackNumber),
			"discNumber":nullInt(t.DiscNumber),"replayGainTrackGain":nullFloat(t.TrackGain),
			"replayGainTrackPeak":nullFloat(t.TrackPeak),"replayGainAlbumGain":nullFloat(t.AlbumGain),
			"replayGainAlbumPeak":nullFloat(t.AlbumPeak),"musicBrainzRecordingId":nullString(t.RecordingID),
			"musicBrainzTrackId":nullString(t.MusicBrainzTrackID),
			"titleTranslated":t.TitleTranslated,"titleRomanized":t.TitleRomanized,"albumTranslated":t.AlbumTranslated,"albumRomanized":t.AlbumRomanized,"artistTranslated":t.ArtistTranslated,
			"artistRomanized":t.ArtistRomanized,"originalDate":t.OriginalDate,"genres":nullString(t.Genres),
			"isrcs":decodeJSONField(t.ISRCsJSON),"media":t.Media,"trackTotal":nullInt(t.TrackTotal),"discTotal":nullInt(t.DiscTotal),
			"musicBrainzArtistId":nullString(t.MusicBrainzArtistID),"musicBrainzAlbumId":nullString(t.MusicBrainzAlbumID),
			"musicBrainzReleaseGroupId":nullString(t.MusicBrainzReleaseGroupID),"musicBrainzAlbumArtistId":nullString(t.MusicBrainzAlbumArtistID),
			"artistCreditNeedsReview":t.ArtistCreditNeedsReview,"artistCreditReviewReason":nullString(t.ArtistCreditReviewReason),
			"artistCredits":artistCredits,"albumArtistCredits":albumArtists,"audioMetadata":decodeJSONField(t.MetadataJSON),
		}})
	case "album":
		var a AlbumSummary
		var releaseID, groupID sql.NullString
		err=env.ReadOnlyDB.QueryRowContext(r.Context(),`
			SELECT a.album_id,a.title,a.album_artist_credit,COALESCE(ar.name,''),a.relative_path,
			       a.curated,COALESCE(a.release_year,0),COUNT(DISTINCT t.track_id),a.cover_path,
			       a.musicbrainz_release_id,a.musicbrainz_release_group_id
			FROM music_albums a LEFT JOIN music_artists ar ON ar.artist_id=a.album_artist_id
			LEFT JOIN music_tracks t ON t.album_id=a.album_id AND t.is_missing=0
			WHERE a.album_id=? AND a.is_missing=0 GROUP BY a.album_id`,id).Scan(
			&a.ID,&a.Title,&a.ArtistCredit,&a.MainArtist,&a.RelativePath,&a.Curated,&a.ReleaseYear,&a.TrackCount,&a.CoverPath,&releaseID,&groupID)
		if err==sql.ErrNoRows { http.NotFound(w,r); return }
		if err!=nil { http.Error(w,"could not load album details",http.StatusInternalServerError); return }
		tracks,err:=albumTracks(r,env,id); if err!=nil { http.Error(w,"could not load album tracks",http.StatusInternalServerError); return }
		writeJSON(w,http.StatusOK,map[string]any{"item":a,"musicBrainzReleaseId":nullString(releaseID),"musicBrainzReleaseGroupId":nullString(groupID),"tracks":tracks})
	case "artist":
		var a ArtistSummary
		var mbID sql.NullString
		err=env.ReadOnlyDB.QueryRowContext(r.Context(),`
			SELECT a.artist_id,a.name,a.sort_name,COUNT(DISTINCT t.track_id),COUNT(DISTINCT al.album_id),a.musicbrainz_artist_id
			FROM music_artists a
			LEFT JOIN music_track_artists ta ON ta.artist_id=a.artist_id
			LEFT JOIN music_tracks t ON t.track_id=ta.track_id AND t.is_missing=0
			LEFT JOIN music_album_artists aa ON aa.artist_id=a.artist_id
			LEFT JOIN music_albums al ON al.album_id=aa.album_id AND al.is_missing=0
			WHERE a.artist_id=? GROUP BY a.artist_id`,id).Scan(&a.ID,&a.Name,&a.SortName,&a.TrackCount,&a.AlbumCount,&mbID)
		if err==sql.ErrNoRows { http.NotFound(w,r); return }
		if err!=nil { http.Error(w,"could not load artist details",http.StatusInternalServerError); return }
		albums,err:=artistAlbums(r,env,id); if err!=nil { http.Error(w,"could not load artist albums",http.StatusInternalServerError); return }
		writeJSON(w,http.StatusOK,map[string]any{"item":a,"musicBrainzArtistId":nullString(mbID),"albums":albums})
	default:
		http.Error(w,"invalid music catalogue item type",http.StatusBadRequest)
	}
}

func trackArtistCredits(r *http.Request, env tenant.Environment, trackID int64) ([]map[string]any, error) {
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), `
		SELECT a.name, ta.artist_role, ta.position, a.musicbrainz_artist_id
		FROM music_track_artists ta JOIN music_artists a ON a.artist_id=ta.artist_id
		WHERE ta.track_id=? ORDER BY ta.position`, trackID)
	if err != nil { return nil, err }
	defer func() { _ = rows.Close() }()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var name, role string
		var position int
		var mbID sql.NullString
		if err := rows.Scan(&name, &role, &position, &mbID); err != nil { return nil, err }
		items = append(items, map[string]any{"name":name,"role":role,"position":position,"musicBrainzArtistId":nullString(mbID)})
	}
	return items, rows.Err()
}

func trackAlbumArtistCredits(r *http.Request, env tenant.Environment, trackID int64) ([]map[string]any, error) {
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), `
		SELECT a.name, aa.artist_role, aa.position, a.musicbrainz_artist_id
		FROM music_tracks t JOIN music_album_artists aa ON aa.album_id=t.album_id
		JOIN music_artists a ON a.artist_id=aa.artist_id
		WHERE t.track_id=? ORDER BY aa.position`, trackID)
	if err != nil { return nil, err }
	defer func() { _ = rows.Close() }()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var name, role string
		var position int
		var mbID sql.NullString
		if err := rows.Scan(&name, &role, &position, &mbID); err != nil { return nil, err }
		items = append(items, map[string]any{"name":name,"role":role,"position":position,"musicBrainzArtistId":nullString(mbID)})
	}
	return items, rows.Err()
}

func decodeJSONField(value sql.NullString) any {
	if !value.Valid || strings.TrimSpace(value.String) == "" { return nil }
	var decoded any
	if err := json.Unmarshal([]byte(value.String), &decoded); err != nil { return value.String }
	return decoded
}

func nullInt(v sql.NullInt64) any { if v.Valid{return v.Int64}; return nil }
func nullFloat(v sql.NullFloat64) any { if v.Valid{return v.Float64}; return nil }
func nullString(v sql.NullString) any { if v.Valid{return v.String}; return nil }

func albumTracks(r *http.Request, env tenant.Environment, albumID int64) ([]TrackSummary,error) {
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`
		SELECT t.track_id,t.title,t.artist_credit,COALESCE(ma.name,''),COALESCE(a.title,''),
		       t.relative_path,t.curated,t.duration_ms,COALESCE(t.bpm,0),
		       COALESCE(t.replaygain_track_gain,0),COALESCE(t.replaygain_album_gain,0),COALESCE(a.cover_path,''),t.artist_credit_needs_review,COALESCE(t.artist_credit_review_reason,'')
		FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id
		LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id
		WHERE t.album_id=? AND t.is_missing=0
		ORDER BY COALESCE(t.disc_number,1),COALESCE(t.track_number,65535),t.title,t.track_id`,albumID)
	if err!=nil{return nil,err}; defer func() { _ = rows.Close() }()
	items:=make([]TrackSummary,0)
	for rows.Next(){var t TrackSummary;if err:=rows.Scan(&t.ID,&t.Title,&t.ArtistCredit,&t.MainArtist,&t.Album,&t.RelativePath,&t.Curated,&t.DurationMS,&t.BPM,&t.ReplayGainTrackGain,&t.ReplayGainAlbumGain,&t.CoverPath,&t.ArtistCreditNeedsReview,&t.ArtistCreditReviewReason);err!=nil{return nil,err};items=append(items,t)}
	return items,rows.Err()
}
func artistAlbums(r *http.Request, env tenant.Environment, artistID int64) ([]AlbumSummary,error) {
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`
		SELECT DISTINCT a.album_id,a.title,a.album_artist_credit,COALESCE(ar.name,''),a.relative_path,
		       a.curated,COALESCE(a.release_year,0),
		       (SELECT COUNT(*) FROM music_tracks t WHERE t.album_id=a.album_id AND t.is_missing=0),a.cover_path
		FROM music_albums a LEFT JOIN music_album_artists aa ON aa.album_id=a.album_id
		LEFT JOIN music_artists ar ON ar.artist_id=a.album_artist_id
		WHERE a.is_missing=0 AND (aa.artist_id=? OR a.album_artist_id=?)
		ORDER BY COALESCE(a.release_year,0),a.title,a.album_id`,artistID,artistID)
	if err!=nil{return nil,err}; defer func() { _ = rows.Close() }()
	items:=make([]AlbumSummary,0)
	for rows.Next(){var a AlbumSummary;if err:=rows.Scan(&a.ID,&a.Title,&a.ArtistCredit,&a.MainArtist,&a.RelativePath,&a.Curated,&a.ReleaseYear,&a.TrackCount,&a.CoverPath);err!=nil{return nil,err};items=append(items,a)}
	return items,rows.Err()
}
