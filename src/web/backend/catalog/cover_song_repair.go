package catalog

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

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
	RecordingID string `json:"recordingId,omitempty"`
	Verification string `json:"verification"`
	Verified bool `json:"verified"`
	VerifiedReleaseID string `json:"verifiedReleaseId,omitempty"`
}

const coverVerificationLookup = `SELECT v2.verification_id FROM music_cover_song_verifications v2
		WHERE v2.cover_relation_id IN (
			SELECT cr2.cover_relation_id FROM music_cover_song_relations cr2 WHERE cr2.source_track_id=t.track_id
			UNION
			SELECT NULLIF(t.cover_relation_id, '')
		)
		ORDER BY v2.verified_at DESC,v2.verification_id DESC
		LIMIT 1`
	
func (m *Manager) HandleCoverSongCandidates(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 { limit = 50 }; if limit > 100 { limit = 100 }
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset")); if offset < 0 { offset = 0 }
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	includeVerified := r.URL.Query().Get("includeVerified") == "true"
	includeVerifiedInt := 0; if includeVerified { includeVerifiedInt = 1 }
	pattern := "%" + search + "%"
	const fromAndFilter = `
		FROM music_tracks t
		LEFT JOIN music_albums a ON a.album_id=t.album_id
		LEFT JOIN music_artists artist ON artist.artist_id=t.main_artist_id
		LEFT JOIN music_cover_song_relations cr ON cr.cover_relation_id=(
			SELECT cr2.cover_relation_id FROM music_cover_song_relations cr2
			WHERE cr2.cover_relation_id=NULLIF(t.cover_relation_id, '') OR cr2.source_track_id=t.track_id
			ORDER BY (cr2.cover_relation_id=NULLIF(t.cover_relation_id, '')) DESC, cr2.updated_at DESC, cr2.created_at DESC
			LIMIT 1
		)
		LEFT JOIN music_cover_song_verifications v ON v.verification_id=(` + coverVerificationLookup + `)
		WHERE t.is_missing=0
		AND (?=1 OR COALESCE(v.decision,'unverified')<>'verified')
		AND (?='' OR LOWER(t.title) LIKE ? OR LOWER(t.artist_credit) LIKE ? OR LOWER(COALESCE(artist.name,'')) LIKE ? OR LOWER(COALESCE(a.title,'')) LIKE ? OR LOWER(t.relative_path) LIKE ?)`
	var total int
	if err := env.ReadOnlyDB.QueryRowContext(r.Context(), "SELECT COUNT(*) " + fromAndFilter, includeVerifiedInt, search, pattern, pattern, pattern, pattern, pattern).Scan(&total); err != nil {
		http.Error(w, "could not count cover-song candidates", http.StatusInternalServerError); return
	}
	query := `SELECT t.track_id,t.title,t.artist_credit,COALESCE(artist.name,''),CASE WHEN t.is_cover=1 OR cr.cover_relation_id IS NOT NULL OR NULLIF(t.cover_relation_id, '') IS NOT NULL THEN COALESCE(NULLIF(cr.cover_album_title,''),CONCAT('Covers - ',COALESCE(NULLIF(t.artist_credit,''),artist.name,''))) ELSE COALESCE(a.title,'') END,t.relative_path,LOWER(HEX(t.file_hash)),
		CASE WHEN t.is_cover=1 OR cr.cover_relation_id IS NOT NULL OR NULLIF(t.cover_relation_id, '') IS NOT NULL THEN 1 ELSE 0 END,
		COALESCE(cr.cover_relation_id,NULLIF(t.cover_relation_id, ''),''),
		COALESCE(NULLIF(t.cover_original_title, ''),cr.original_title,''),
		COALESCE(NULLIF(t.cover_original_artist_credit, ''),cr.original_artist_credit,''),
		COALESCE(NULLIF(t.cover_original_artist_ids, ''),cr.original_artist_ids,''),
		COALESCE(NULLIF(t.cover_original_recording_id, ''),cr.original_recording_id,''),
		COALESCE(v.decision,'unverified'),COALESCE(v.release_id,''),
		CASE WHEN v.decision='verified' THEN 1 ELSE 0 END,COALESCE(t.musicbrainz_recording_id,'') ` + fromAndFilter + ` ORDER BY CASE WHEN ?=1 AND v.decision='verified' THEN 0 ELSE 1 END,t.title,t.artist_credit,t.track_id LIMIT ? OFFSET ?`
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), query, includeVerifiedInt, search, pattern, pattern, pattern, pattern, pattern, includeVerifiedInt, limit, offset)
	if err != nil { http.Error(w, "could not load cover-song candidates", http.StatusInternalServerError); return }
	defer func() { _ = rows.Close() }()
	items := make([]coverSongCandidate, 0)
	for rows.Next() {
		var item coverSongCandidate
		if err := rows.Scan(&item.TrackID,&item.Title,&item.ArtistCredit,&item.MainArtist,&item.Album,&item.RelativePath,&item.FileHash,
			&item.IsCover,&item.CoverRelationID,&item.OriginalTitle,&item.OriginalArtistCredit,&item.OriginalArtistIDs,&item.OriginalRecordingID,
			&item.Verification,&item.VerifiedReleaseID,&item.Verified,&item.RecordingID); err != nil {
			http.Error(w, "could not read cover-song candidate", http.StatusInternalServerError); return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil { http.Error(w, "could not read cover-song candidates", http.StatusInternalServerError); return }
	writeJSON(w, http.StatusOK, map[string]any{"candidates":items,"total":total,"limit":limit,"offset":offset})
}
func safeCoverFilename(value string) string {
	value = strings.TrimSpace(value)
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == ' ' || r == '.' {
			if r == ' ' { if !lastDash { b.WriteByte('-'); lastDash = true }; continue }
			b.WriteRune(r)
			lastDash = r == '-'
		}
	}
	name := strings.Trim(b.String(), " .-_")
	if len(name)>180 {
		var bounded strings.Builder
		for _, r := range name { if bounded.Len()+len(string(r))>180 { break }; bounded.WriteRune(r) }
		name=strings.Trim(bounded.String()," .-_")
	}
	return name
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
		OriginalReleaseID string `json:"originalReleaseId,omitempty"`
		ReviewToken string `json:"reviewToken,omitempty"`
		CoveringArtist string `json:"coveringArtist,omitempty"`
		CoverTitle string `json:"coverTitle,omitempty"`
		NewRelativePath string `json:"newRelativePath,omitempty"`
		Evidence json.RawMessage `json:"evidence,omitempty"`
	}
	decoder:=json.NewDecoder(r.Body);decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&input);err!=nil { http.Error(w,"invalid cover-song relationship request",http.StatusBadRequest); return }
	input.OriginalTitle=strings.TrimSpace(input.OriginalTitle)
	input.OriginalArtistCredit=strings.TrimSpace(input.OriginalArtistCredit)
	input.OriginalArtistIDs=strings.TrimSpace(input.OriginalArtistIDs)
	input.OriginalRecordingID=strings.ToLower(strings.TrimSpace(input.OriginalRecordingID))
	input.OriginalReleaseID=strings.ToLower(strings.TrimSpace(input.OriginalReleaseID))
	input.ReviewToken=strings.TrimSpace(input.ReviewToken)
	input.CoveringArtist=strings.TrimSpace(input.CoveringArtist)
	input.CoverTitle=strings.TrimSpace(input.CoverTitle)
	if len(input.CoveringArtist)>1024 || len(input.CoverTitle)>512 { http.Error(w,"cover artist or cover title exceeds the supported length",http.StatusBadRequest); return }
	input.ExpectedFileHash=strings.ToLower(strings.TrimSpace(input.ExpectedFileHash))
	if input.TrackID<=0 || len(input.ExpectedFileHash)!=64 { http.Error(w,"trackId and the reviewed file SHA-256 are required",http.StatusBadRequest); return }
	if len(input.OriginalTitle)>512 || len(input.OriginalArtistCredit)>1024 { http.Error(w,"original song metadata exceeds the supported length",http.StatusBadRequest); return }
	if !albumPreferenceSHA256Pattern.MatchString(input.ExpectedFileHash) { http.Error(w,"expectedFileHash must be a SHA-256 hex digest",http.StatusBadRequest); return }
	if input.OriginalRecordingID!="" && !albumPreferenceUUIDPattern.MatchString(input.OriginalRecordingID) { http.Error(w,"originalRecordingId must be a MusicBrainz UUID when supplied",http.StatusBadRequest); return }
	if input.OriginalReleaseID!="" && !albumPreferenceUUIDPattern.MatchString(input.OriginalReleaseID) { http.Error(w,"originalReleaseId must be a MusicBrainz release UUID",http.StatusBadRequest); return }
	if input.NewRelativePath!="" && (input.ReviewToken=="" || input.OriginalReleaseID=="") { http.Error(w,"renamed cover persistence requires its original release ID and review token",http.StatusBadRequest); return }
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
	if !strings.EqualFold(fileHash,input.ExpectedFileHash) {
		if input.NewRelativePath!="" && filepath.ToSlash(filepath.Clean(filepath.FromSlash(input.NewRelativePath)))==relativePath {
			var relationExists,verificationExists int
			_ = env.ReadOnlyDB.QueryRowContext(r.Context(),"SELECT COUNT(*) FROM music_cover_song_relations WHERE cover_relation_id=? AND source_track_id=?",input.RelationID,input.TrackID).Scan(&relationExists)
			_ = env.ReadOnlyDB.QueryRowContext(r.Context(),"SELECT COUNT(*) FROM music_cover_song_verifications WHERE cover_relation_id=? AND release_id=? AND decision='verified'",input.RelationID,input.OriginalReleaseID).Scan(&verificationExists)
			target,pathErr:=tenant.ResolveWithinRoot(env.MusicRoot,relativePath)
			if pathErr==nil {
				digest,hashErr:=hashFile(r.Context(),target)
				if hashErr==nil && strings.EqualFold(hex.EncodeToString(digest[:]),fileHash) && relationExists==1 && verificationExists>0 {
					writeJSON(w,http.StatusOK,map[string]any{"saved":true,"coverRelationId":input.RelationID,"relativePath":relativePath,"fileHash":fileHash,"idempotent":true})
					return
				}
			}
		}
		http.Error(w,"the cover track changed after review; reload it before saving",http.StatusConflict)
		return
	}
	coveringArtist:=input.CoveringArtist;if coveringArtist=="" { coveringArtist=strings.TrimSpace(mainArtist) };if coveringArtist=="" { coveringArtist=strings.TrimSpace(artistCredit) }
	coveringArtistCredit:=input.CoveringArtist;if coveringArtistCredit=="" { coveringArtistCredit=strings.TrimSpace(artistCredit) };if coveringArtistCredit=="" { coveringArtistCredit=coveringArtist }
	if input.CoveringArtist!="" { artistIDs="" }
	if coveringArtist=="" { http.Error(w,"the cover track has no usable performing artist",http.StatusConflict); return }
	coverAlbumTitle:="Covers - "+coveringArtist
	newRelativePath:=strings.TrimSpace(input.NewRelativePath)
	newFileHash:=fileHash
	if newRelativePath!="" {
		cleanNew:=filepath.Clean(filepath.FromSlash(newRelativePath))
		cleanOld:=filepath.Clean(filepath.FromSlash(relativePath))
		if filepath.IsAbs(cleanNew) || cleanNew=="." || filepath.Dir(cleanNew)!=filepath.Dir(cleanOld) || filepath.Ext(cleanNew)!=filepath.Ext(cleanOld) {
			http.Error(w,"cover filename change must stay in the original directory and preserve the audio extension",http.StatusBadRequest); return
		}
		expectedBase:=safeCoverFilename(input.CoverTitle)
		if artistName:=safeCoverFilename(coveringArtist); artistName!="" { expectedBase+="-"+artistName }
		expectedBase+=filepath.Ext(cleanOld)
		if expectedBase==filepath.Ext(cleanOld) || filepath.Base(cleanNew)!=expectedBase {
			http.Error(w,"new cover path does not match the selected cover title and artist",http.StatusBadRequest); return
		}
		var pathOwners int
		if err:=env.ReadOnlyDB.QueryRowContext(r.Context(),"SELECT COUNT(*) FROM music_tracks WHERE relative_path=? AND track_id<>? AND is_missing=0",filepath.ToSlash(cleanNew),input.TrackID).Scan(&pathOwners);err!=nil || pathOwners>0 {
			http.Error(w,"the new cover filename is already assigned to another catalogue track",http.StatusConflict); return
		}
		target,pathErr:=tenant.ResolveWithinRoot(env.MusicRoot,filepath.ToSlash(cleanNew))
		if pathErr!=nil { http.Error(w,"new cover filename is not a safe path",http.StatusBadRequest); return }
		info,statErr:=os.Lstat(target)
		if statErr!=nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink!=0 { http.Error(w,"renamed cover file is missing or is not a regular file",http.StatusConflict); return }
		digest,hashErr:=hashFile(r.Context(),target)
		if hashErr!=nil { http.Error(w,"could not verify the renamed cover file",http.StatusConflict); return }
		newRelativePath=filepath.ToSlash(cleanNew)
		newFileHash=hex.EncodeToString(digest[:])
	} else { newRelativePath=relativePath }
	evidence:=map[string]any{"source":"album-repair-cover-review","relativePath":relativePath,"fileHash":fileHash,"coveringArtist":coveringArtist,"coveringArtistCredit":coveringArtistCredit,"coverTitle":input.CoverTitle,"userEvidence":json.RawMessage(input.Evidence)}
	evidenceJSON,err:=json.Marshal(evidence);if err!=nil { http.Error(w,"could not encode cover evidence",http.StatusInternalServerError); return }
	tx,err:=env.WriteDB.BeginTx(r.Context(),nil)
	if err!=nil { http.Error(w,"could not start cover relationship save",http.StatusInternalServerError); return }
	defer func(){ _=tx.Rollback() }()
	var existingSourceTrackID int64
	relationErr:=tx.QueryRowContext(r.Context(),"SELECT source_track_id FROM music_cover_song_relations WHERE cover_relation_id=? FOR UPDATE",input.RelationID).Scan(&existingSourceTrackID)
	if relationErr==nil && existingSourceTrackID!=input.TrackID {
		http.Error(w,"cover relation ID is already assigned to a different source track",http.StatusConflict); return
	}
	if relationErr!=nil && relationErr!=sql.ErrNoRows {
		http.Error(w,"could not verify existing cover relation ownership",http.StatusInternalServerError); return
	}
	_,err=tx.ExecContext(r.Context(),`INSERT INTO music_cover_song_relations
		(cover_relation_id,source_track_id,covering_recording_id,original_recording_id,covering_artist_credit,covering_artist_ids,
		 original_title,original_artist_credit,original_artist_ids,cover_album_title,evidence_json)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE source_track_id=VALUES(source_track_id),covering_recording_id=VALUES(covering_recording_id),
		 original_recording_id=VALUES(original_recording_id),covering_artist_credit=VALUES(covering_artist_credit),covering_artist_ids=VALUES(covering_artist_ids),
		 original_title=VALUES(original_title),original_artist_credit=VALUES(original_artist_credit),original_artist_ids=VALUES(original_artist_ids),
		 cover_album_title=VALUES(cover_album_title),evidence_json=VALUES(evidence_json)`,
		input.RelationID,input.TrackID,recordingID,input.OriginalRecordingID,coveringArtistCredit,artistIDs,input.OriginalTitle,input.OriginalArtistCredit,input.OriginalArtistIDs,coverAlbumTitle,string(evidenceJSON))
	if err!=nil { http.Error(w,"could not save cover-song relationship",http.StatusInternalServerError); return }
	var verificationExists int
	if input.ReviewToken!="" {
		if err:=tx.QueryRowContext(r.Context(),"SELECT COUNT(*) FROM music_cover_song_verifications WHERE cover_relation_id=? AND release_id=? AND decision='verified'",input.RelationID,input.OriginalReleaseID).Scan(&verificationExists);err!=nil {
			http.Error(w,"could not check existing cover verification",http.StatusInternalServerError); return
		}
		if verificationExists==0 {
			var reviewJSON string
			if err:=tx.QueryRowContext(r.Context(),"SELECT evidence_json FROM music_album_release_review_sessions WHERE review_token=? AND track_id=? AND release_id=? FOR UPDATE",input.ReviewToken,input.TrackID,input.OriginalReleaseID).Scan(&reviewJSON);err!=nil {
				http.Error(w,"the original-song review is no longer available; review it again before saving",http.StatusConflict); return
			}
			var review AlbumReleaseReview
			if err:=json.Unmarshal([]byte(reviewJSON),&review);err!=nil || !review.CoverMode || !review.Eligible || review.TrackID!=input.TrackID || !strings.EqualFold(review.ReleaseID,input.OriginalReleaseID) || len(review.Tracks)!=1 {
				http.Error(w,"the stored cover release review is invalid; review the original recording again",http.StatusConflict); return
			}
			matched:=review.Tracks[0]
			if matched.TrackID!=input.TrackID || !strings.EqualFold(matched.RelativePath,relativePath) || !strings.EqualFold(matched.FileHash,fileHash) || !strings.EqualFold(matched.RecordingID,input.OriginalRecordingID) || matched.ReleaseTrackTitle!=input.OriginalTitle || matched.ReleaseArtistCredit!=input.OriginalArtistCredit {
				http.Error(w,"the stored MusicBrainz match does not match the reviewed cover snapshot and submitted original-work metadata",http.StatusConflict); return
			}
			verificationEvidence,err:=json.Marshal(map[string]any{"source":"independent-covers-workflow","review":review,"coverTitle":input.CoverTitle,"coveringArtist":coveringArtist,"newRelativePath":newRelativePath,"newFileHash":newFileHash,"userEvidence":json.RawMessage(input.Evidence)})
			if err!=nil { http.Error(w,"could not encode cover verification evidence",http.StatusInternalServerError); return }
			if _,err=tx.ExecContext(r.Context(),"INSERT INTO music_cover_song_verifications (cover_relation_id,release_id,decision,evidence_json,provenance) VALUES (?,?,'verified',?,'musicbrainz_release_review')",input.RelationID,input.OriginalReleaseID,string(verificationEvidence));err!=nil {
				http.Error(w,"could not save the verified original-song match",http.StatusInternalServerError); return
			}
			if _,err=tx.ExecContext(r.Context(),"DELETE FROM music_album_release_review_sessions WHERE review_token=?",input.ReviewToken);err!=nil {
				http.Error(w,"could not consume the original-song review session",http.StatusInternalServerError); return
			}
		}
	}

	result,err:=tx.ExecContext(r.Context(),`UPDATE music_tracks SET title=?,artist_credit=?,relative_path=?,file_hash=UNHEX(?),cover_relation_id=?,is_cover=1,cover_original_title=?,cover_original_artist_credit=?,cover_original_artist_ids=?,cover_original_recording_id=?
		WHERE track_id=? AND file_hash=UNHEX(?) AND is_missing=0`,input.CoverTitle,coveringArtistCredit,newRelativePath,newFileHash,input.RelationID,input.OriginalTitle,input.OriginalArtistCredit,input.OriginalArtistIDs,input.OriginalRecordingID,input.TrackID,input.ExpectedFileHash)
	if err!=nil { http.Error(w,"cover relationship saved but catalogue association failed; retry the save",http.StatusInternalServerError); return }
	if affected,_:=result.RowsAffected();affected!=1 { http.Error(w,"cover track changed during relationship save; reload and reconcile it",http.StatusConflict); return }
	if err=tx.Commit();err!=nil { http.Error(w,"cover relationship transaction could not be committed; retry the save",http.StatusInternalServerError); return }
	writeJSON(w,http.StatusOK,map[string]any{"saved":true,"coverRelationId":input.RelationID,"coverAlbumTitle":coverAlbumTitle,"coveringArtist":coveringArtist,"coveringArtistCredit":coveringArtistCredit,"relativePath":newRelativePath,"fileHash":newFileHash})
}

func (m *Manager) HandleCoverSongVerification(w http.ResponseWriter,r *http.Request,env tenant.Environment) {
	r.Body=http.MaxBytesReader(w,r.Body,32<<10)
	var input struct {
		RelationID string `json:"coverRelationId"`
		ReleaseID string `json:"releaseId"`
		ReviewToken string `json:"reviewToken"`
		Decision string `json:"decision"`
		Evidence json.RawMessage `json:"evidence"`
	}
	decoder:=json.NewDecoder(r.Body);decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&input);err!=nil { http.Error(w,"invalid cover release verification request",http.StatusBadRequest); return }
	input.RelationID=strings.ToLower(strings.TrimSpace(input.RelationID))
	input.ReleaseID=strings.ToLower(strings.TrimSpace(input.ReleaseID))
	input.ReviewToken=strings.TrimSpace(input.ReviewToken)
	input.Decision=strings.ToLower(strings.TrimSpace(input.Decision))
	if !albumPreferenceUUIDPattern.MatchString(input.RelationID) || !albumPreferenceUUIDPattern.MatchString(input.ReleaseID) { http.Error(w,"cover relation and MusicBrainz release UUIDs are required",http.StatusBadRequest); return }
	if len(input.ReviewToken)!=64 || input.Decision!="verified" { http.Error(w,"a current cover release review token and verified decision are required",http.StatusBadRequest); return }
	if len(input.Evidence)==0||!json.Valid(input.Evidence) { http.Error(w,"release verification requires valid evidence JSON",http.StatusBadRequest); return }
	tx,err:=env.WriteDB.BeginTx(r.Context(),nil);if err!=nil { http.Error(w,"could not start cover release verification",http.StatusInternalServerError); return };defer func(){ _=tx.Rollback() }()
	var reviewJSON string
	if err:=tx.QueryRowContext(r.Context(),`SELECT evidence_json FROM music_album_release_review_sessions WHERE review_token=? AND track_id IS NOT NULL AND album_id IS NULL AND release_id=? AND expires_at>NOW() FOR UPDATE`,input.ReviewToken,input.ReleaseID).Scan(&reviewJSON);err!=nil { http.Error(w,"the cover release review expired; review the release again",http.StatusConflict); return }
	var review AlbumReleaseReview
	if err:=json.Unmarshal([]byte(reviewJSON),&review);err!=nil || !review.CoverMode || review.TrackID<=0 || len(review.Tracks)!=1 || !review.Eligible || !strings.EqualFold(review.ReleaseID,input.ReleaseID) { http.Error(w,"the stored cover release review is invalid or incomplete; review the release again",http.StatusConflict); return }
	track:=review.Tracks[0]
	if track.TrackID!=review.TrackID || track.FileHash=="" || track.ReleaseTrackTitle=="" || track.ReleaseArtistCredit=="" { http.Error(w,"the cover release review did not identify one complete original-song recording",http.StatusConflict); return }
	var sourceTrackID int64
	if err:=tx.QueryRowContext(r.Context(),"SELECT source_track_id FROM music_cover_song_relations WHERE cover_relation_id=? FOR UPDATE",input.RelationID).Scan(&sourceTrackID);err!=nil || sourceTrackID!=review.TrackID { http.Error(w,"the reviewed track is not the track assigned to this cover relationship",http.StatusConflict); return }
	var currentPath,currentHash string
	if err:=tx.QueryRowContext(r.Context(),"SELECT relative_path,COALESCE(LOWER(HEX(file_hash)),'') FROM music_tracks WHERE track_id=? AND is_missing=0 FOR UPDATE",review.TrackID).Scan(&currentPath,&currentHash);err!=nil || currentPath!=track.RelativePath || !strings.EqualFold(currentHash,track.FileHash) { http.Error(w,"the cover track path or catalogue snapshot changed after release review",http.StatusConflict); return }
	target,pathErr:=tenant.ResolveWithinRoot(env.MusicRoot,currentPath);if pathErr!=nil { http.Error(w,"the reviewed cover path is no longer safe; review again",http.StatusConflict); return }
	info,statErr:=os.Lstat(target);if statErr!=nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink!=0 { http.Error(w,"the reviewed cover file is missing or is no longer a regular file",http.StatusConflict); return }
	digest,hashErr:=hashFile(r.Context(),target);if hashErr!=nil || !strings.EqualFold(hex.EncodeToString(digest[:]),track.FileHash) { http.Error(w,"the cover file changed after release review; review again",http.StatusConflict); return }
	verifiedEvidence:=map[string]any{"review":review,"userEvidence":json.RawMessage(input.Evidence),"matchMethod":track.MatchedBy}
	evidenceJSON,err:=json.Marshal(verifiedEvidence);if err!=nil { http.Error(w,"could not encode cover release evidence",http.StatusInternalServerError); return }
	if _,err=tx.ExecContext(r.Context(),`INSERT INTO music_cover_song_verifications (cover_relation_id,release_id,decision,evidence_json,provenance) VALUES (?,?, 'verified', ?, 'musicbrainz_release_review')`,input.RelationID,input.ReleaseID,string(evidenceJSON));err!=nil { http.Error(w,"could not save verified cover release evidence",http.StatusInternalServerError); return }
	if _,err=tx.ExecContext(r.Context(),"DELETE FROM music_album_release_review_sessions WHERE review_token=?",input.ReviewToken);err!=nil { http.Error(w,"could not consume the cover release review session",http.StatusInternalServerError); return }
	if err=tx.Commit();err!=nil { http.Error(w,"could not commit cover release verification",http.StatusInternalServerError); return }
	writeJSON(w,http.StatusOK,map[string]any{"saved":true,"coverRelationId":input.RelationID,"decision":"verified","releaseId":input.ReleaseID,"review":review})
}
