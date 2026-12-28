package catalog

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"explo/src/web/backend/tenant"
)

type coverSongCandidate struct {
	TrackID int64 `json:"trackId"`
	Title string `json:"title"`
	ArtistCredit string `json:"artistCredit"`
	MainArtist string `json:"mainArtist"`
	Album string `json:"album"`
	RelativePath string `json:"relativePath"`
	FileHash string `json:"fileHash"`
	IsCover bool `json:"isCover"`
	CoverRelationID string `json:"coverRelationId,omitempty"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	OriginalArtistCredit string `json:"originalArtistCredit,omitempty"`
	OriginalArtistIDs string `json:"originalArtistIds,omitempty"`
	OriginalRecordingID string `json:"originalRecordingId,omitempty"`
	Verification string `json:"verification"`
	VerifiedReleaseID string `json:"verifiedReleaseId,omitempty"`
}

func (m *Manager) HandleCoverSongCandidates(w http.ResponseWriter,r *http.Request,env tenant.Environment) {
	limit,_:=strconv.Atoi(r.URL.Query().Get("limit"))
	if limit<=0 { limit=50 }; if limit>100 { limit=100 }
	offset,_:=strconv.Atoi(r.URL.Query().Get("offset")); if offset<0 { offset=0 }
	search:=strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	includeVerified := r.URL.Query().Get("includeVerified") == "true"
	pattern:="%"+search+"%"
	var total int
	if err:=env.ReadOnlyDB.QueryRowContext(r.Context(),`SELECT COUNT(*) FROM music_tracks t
		LEFT JOIN music_albums a ON a.album_id=t.album_id
		LEFT JOIN music_artists artist ON artist.artist_id=t.main_artist_id
		WHERE t.is_missing=0 AND (?=1 OR t.is_cover=0 OR COALESCE((SELECT v.decision FROM music_cover_song_verifications v WHERE v.cover_relation_id=t.cover_relation_id ORDER BY v.verification_id DESC LIMIT 1),'unverified')<>'verified') AND (?='' OR LOWER(t.title) LIKE ? OR LOWER(t.artist_credit) LIKE ? OR LOWER(COALESCE(artist.name,'')) LIKE ? OR LOWER(COALESCE(a.title,'')) LIKE ? OR LOWER(t.relative_path) LIKE ?)`,
		boolToInt(includeVerified),search,pattern,pattern,pattern,pattern,pattern).Scan(&total);err!=nil { http.Error(w,"could not count cover-song candidates",http.StatusInternalServerError); return }
	rows,err:=env.ReadOnlyDB.QueryContext(r.Context(),`SELECT t.track_id,t.title,t.artist_credit,COALESCE(artist.name,''),COALESCE(a.title,''),t.relative_path,LOWER(HEX(t.file_hash)),
		t.is_cover,COALESCE(t.cover_relation_id,''),COALESCE(t.cover_original_title,''),COALESCE(t.cover_original_artist_credit,''),
		COALESCE(t.cover_original_artist_ids,''),COALESCE(t.cover_original_recording_id,''),
		COALESCE((SELECT v.decision FROM music_cover_song_verifications v WHERE v.cover_relation_id=t.cover_relation_id ORDER BY v.verification_id DESC LIMIT 1),'unverified'),
		COALESCE((SELECT v.release_id FROM music_cover_song_verifications v WHERE v.cover_relation_id=t.cover_relation_id ORDER BY v.verification_id DESC LIMIT 1),'')
		FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id
		LEFT JOIN music_artists artist ON artist.artist_id=t.main_artist_id
		WHERE t.is_missing=0 AND (?=1 OR t.is_cover=0 OR COALESCE((SELECT v.decision FROM music_cover_song_verifications v WHERE v.cover_relation_id=t.cover_relation_id ORDER BY v.verification_id DESC LIMIT 1),'unverified')<>'verified') AND (?='' OR LOWER(t.title) LIKE ? OR LOWER(t.artist_credit) LIKE ? OR LOWER(COALESCE(artist.name,'')) LIKE ? OR LOWER(COALESCE(a.title,'')) LIKE ? OR LOWER(t.relative_path) LIKE ?)
		ORDER BY t.title,t.artist_credit,t.track_id LIMIT ? OFFSET ?`,boolToInt(includeVerified),search,pattern,pattern,pattern,pattern,pattern,limit,offset)
	if err!=nil { http.Error(w,"could not load cover-song candidates",http.StatusInternalServerError); return }
	defer func(){ _=rows.Close() }()
	items:=make([]coverSongCandidate,0)
	for rows.Next() {
		var item coverSongCandidate
		if err:=rows.Scan(&item.TrackID,&item.Title,&item.ArtistCredit,&item.MainArtist,&item.Album,&item.RelativePath,&item.FileHash,
			&item.IsCover,&item.CoverRelationID,&item.OriginalTitle,&item.OriginalArtistCredit,&item.OriginalArtistIDs,&item.OriginalRecordingID,
			&item.Verification,&item.VerifiedReleaseID);err!=nil { http.Error(w,"could not read cover-song candidate",http.StatusInternalServerError); return }
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil { http.Error(w,"could not read cover-song candidates",http.StatusInternalServerError); return }
	writeJSON(w,http.StatusOK,map[string]any{"candidates":items,"total":total,"limit":limit,"offset":offset})
}

func (m *Manager) HandleSaveCoverSongRelation(w http.ResponseWriter,r *http.Request,env tenant.Environment) {
	r.Body=http.MaxBytesReader(w,r.Body,32<<10)
	var input struct {
		TrackID int64 `json:"trackId"`
		ExpectedFileHash string `json:"expectedFileHash"`
		RelationID string `json:"coverRelationId,omitempty"`
		OriginalTitle string `json:"originalTitle"`
		OriginalArtistCredit string `json:"originalArtistCredit"`
		OriginalArtistIDs string `json:"originalArtistIds,omitempty"`
		OriginalRecordingID string `json:"originalRecordingId,omitempty"`
		Evidence json.RawMessage `json:"evidence,omitempty"`
	}
	decoder:=json.NewDecoder(r.Body);decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&input);err!=nil { http.Error(w,"invalid cover-song relationship request",http.StatusBadRequest); return }
	input.OriginalTitle=strings.TrimSpace(input.OriginalTitle)
	input.OriginalArtistCredit=strings.TrimSpace(input.OriginalArtistCredit)
	input.OriginalArtistIDs=strings.TrimSpace(input.OriginalArtistIDs)
	input.OriginalRecordingID=strings.ToLower(strings.TrimSpace(input.OriginalRecordingID))
	input.ExpectedFileHash=strings.ToLower(strings.TrimSpace(input.ExpectedFileHash))
	if input.TrackID<=0 || len(input.ExpectedFileHash)!=64 { http.Error(w,"trackId and the reviewed file SHA-256 are required",http.StatusBadRequest); return }
	if input.OriginalTitle=="" || input.OriginalArtistCredit=="" || len(input.OriginalTitle)>512 || len(input.OriginalArtistCredit)>1024 { http.Error(w,"original song title and original artist are required",http.StatusBadRequest); return }
	if !albumPreferenceSHA256Pattern.MatchString(input.ExpectedFileHash) { http.Error(w,"expectedFileHash must be a SHA-256 hex digest",http.StatusBadRequest); return }
	if input.OriginalRecordingID!="" && !albumPreferenceUUIDPattern.MatchString(input.OriginalRecordingID) { http.Error(w,"originalRecordingId must be a MusicBrainz UUID when supplied",http.StatusBadRequest); return }
	if input.OriginalArtistIDs!="" {
		ids:=strings.FieldsFunc(input.OriginalArtistIDs,func(r rune)bool{return r==';'||r==','})
		if len(ids)==0||len(ids)>100 { http.Error(w,"originalArtistIds must contain at most 100 UUIDs",http.StatusBadRequest); return }
		for _,id:=range ids { if !albumPreferenceUUIDPattern.MatchString(strings.TrimSpace(id)) { http.Error(w,"every originalArtistIds entry must be a MusicBrainz UUID",http.StatusBadRequest); return } }
	}
	if input.RelationID=="" {
		var err error
		input.RelationID,err=newAlbumPreferenceUUID()
		if err!=nil { http.Error(w,"could not create cover-song identity",http.StatusInternalServerError); return }
	}
	input.RelationID=strings.ToLower(strings.TrimSpace(input.RelationID))
	if !albumPreferenceUUIDPattern.MatchString(input.RelationID) { http.Error(w,"coverRelationId must be a UUID",http.StatusBadRequest); return }
	if len(input.Evidence)==0 { input.Evidence=json.RawMessage(`{"source":"album-repair-cover-review"}`) }
	if !json.Valid(input.Evidence) { http.Error(w,"evidence must be valid JSON",http.StatusBadRequest); return }

	var relativePath,fileHash,recordingID,artistCredit,mainArtist,artistIDs string
	err:=env.ReadOnlyDB.QueryRowContext(r.Context(),`SELECT t.relative_path,LOWER(HEX(t.file_hash)),COALESCE(t.musicbrainz_recording_id,''),COALESCE(t.artist_credit,''),
		COALESCE(artist.name,''),COALESCE(t.musicbrainz_artist_ids,'')
		FROM music_tracks t LEFT JOIN music_artists artist ON artist.artist_id=t.main_artist_id
		WHERE t.track_id=? AND t.is_missing=0`,input.TrackID).Scan(&relativePath,&fileHash,&recordingID,&artistCredit,&mainArtist,&artistIDs)
	if err==sql.ErrNoRows { http.Error(w,"cover track was not found",http.StatusNotFound); return }
	if err!=nil { http.Error(w,"could not verify the cover track",http.StatusInternalServerError); return }
	if !strings.EqualFold(fileHash,input.ExpectedFileHash) { http.Error(w,"the cover track changed after review; reload it before saving",http.StatusConflict); return }
	coveringArtist:=strings.TrimSpace(mainArtist);if coveringArtist=="" { coveringArtist=strings.TrimSpace(artistCredit) }
	coveringArtistCredit:=strings.TrimSpace(artistCredit);if coveringArtistCredit=="" { coveringArtistCredit=coveringArtist }
	if coveringArtist=="" { http.Error(w,"the cover track has no usable performing artist",http.StatusConflict); return }
	coverAlbumTitle:="Covers - "+coveringArtist
	evidence:=map[string]any{"source":"album-repair-cover-review","relativePath":relativePath,"fileHash":fileHash,"coveringArtist":coveringArtist,"coveringArtistCredit":coveringArtistCredit,"userEvidence":json.RawMessage(input.Evidence)}
	evidenceJSON,err:=json.Marshal(evidence);if err!=nil { http.Error(w,"could not encode cover evidence",http.StatusInternalServerError); return }
	_,err=env.WriteDB.ExecContext(r.Context(),`INSERT INTO music_cover_song_relations
		(cover_relation_id,source_track_id,covering_recording_id,original_recording_id,covering_artist_credit,covering_artist_ids,
		 original_title,original_artist_credit,original_artist_ids,cover_album_title,evidence_json)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE source_track_id=VALUES(source_track_id),covering_recording_id=VALUES(covering_recording_id),
		 original_recording_id=VALUES(original_recording_id),covering_artist_credit=VALUES(covering_artist_credit),covering_artist_ids=VALUES(covering_artist_ids),
		 original_title=VALUES(original_title),original_artist_credit=VALUES(original_artist_credit),original_artist_ids=VALUES(original_artist_ids),
		 cover_album_title=VALUES(cover_album_title),evidence_json=VALUES(evidence_json)`,
		input.RelationID,input.TrackID,recordingID,input.OriginalRecordingID,coveringArtistCredit,artistIDs,input.OriginalTitle,input.OriginalArtistCredit,input.OriginalArtistIDs,coverAlbumTitle,string(evidenceJSON))
	if err!=nil { http.Error(w,"could not save cover-song relationship",http.StatusInternalServerError); return }
	result,err:=env.WriteDB.ExecContext(r.Context(),`UPDATE music_tracks SET cover_relation_id=?,is_cover=1,cover_original_title=?,cover_original_artist_credit=?,cover_original_artist_ids=?,cover_original_recording_id=?
		WHERE track_id=? AND file_hash=UNHEX(?) AND is_missing=0`,input.RelationID,input.OriginalTitle,input.OriginalArtistCredit,input.OriginalArtistIDs,input.OriginalRecordingID,input.TrackID,input.ExpectedFileHash)
	if err!=nil { http.Error(w,"cover relationship saved but catalogue association failed; retry the save",http.StatusInternalServerError); return }
	if affected,_:=result.RowsAffected();affected!=1 { http.Error(w,"cover track changed during relationship save; reload and reconcile it",http.StatusConflict); return }
	writeJSON(w,http.StatusOK,map[string]any{"saved":true,"coverRelationId":input.RelationID,"coverAlbumTitle":coverAlbumTitle,"coveringArtist":coveringArtist,"coveringArtistCredit":coveringArtistCredit})
}

func (m *Manager) HandleCoverSongVerification(w http.ResponseWriter,r *http.Request,env tenant.Environment) {
	r.Body=http.MaxBytesReader(w,r.Body,32<<10)
	var input struct {
		RelationID string `json:"coverRelationId"`
		ReleaseID string `json:"releaseId,omitempty"`
		Decision string `json:"decision"`
		Evidence json.RawMessage `json:"evidence"`
	}
	decoder:=json.NewDecoder(r.Body);decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&input);err!=nil { http.Error(w,"invalid cover release verification request",http.StatusBadRequest); return }
	input.RelationID=strings.ToLower(strings.TrimSpace(input.RelationID))
	input.ReleaseID=strings.ToLower(strings.TrimSpace(input.ReleaseID))
	input.Decision=strings.ToLower(strings.TrimSpace(input.Decision))
	if !albumPreferenceUUIDPattern.MatchString(input.RelationID) { http.Error(w,"coverRelationId must be a UUID",http.StatusBadRequest); return }
	if input.ReleaseID!=""&&!albumPreferenceUUIDPattern.MatchString(input.ReleaseID) { http.Error(w,"releaseId must be a MusicBrainz UUID when supplied",http.StatusBadRequest); return }
	if input.Decision!="verified"&&input.Decision!="rejected"&&input.Decision!="unresolved" { http.Error(w,"decision must be verified, rejected, or unresolved",http.StatusBadRequest); return }
	if len(input.Evidence)==0||!json.Valid(input.Evidence) { http.Error(w,"release verification requires valid evidence JSON",http.StatusBadRequest); return }
	var exists int
	if err:=env.ReadOnlyDB.QueryRowContext(r.Context(),"SELECT COUNT(*) FROM music_cover_song_relations WHERE cover_relation_id=?",input.RelationID).Scan(&exists);err!=nil||exists!=1 { http.Error(w,"cover-song relationship was not found",http.StatusNotFound); return }
	if _,err:=env.WriteDB.ExecContext(r.Context(),`INSERT INTO music_cover_song_verifications (cover_relation_id,release_id,decision,evidence_json,provenance)
		VALUES (?,?,?,?, 'explicit_review')`,input.RelationID,input.ReleaseID,input.Decision,string(input.Evidence));err!=nil { http.Error(w,"could not save cover release verification",http.StatusInternalServerError); return }
	writeJSON(w,http.StatusOK,map[string]any{"saved":true,"coverRelationId":input.RelationID,"decision":input.Decision,"releaseId":input.ReleaseID})
}
