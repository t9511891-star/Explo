package catalog

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"explo/src/web/backend/tenant"
)

var albumPreferenceUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var albumPreferenceSHA256Pattern = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

type albumNamePreference struct {
	PreferenceID string `json:"preferenceId"`
	AlbumID int64 `json:"albumId"`
	MusicBrainzReleaseID string `json:"musicBrainzReleaseId,omitempty"`
	CanonicalAlbumTitle string `json:"canonicalAlbumTitle"`
	CanonicalAlbumArtistCredit string `json:"canonicalAlbumArtistCredit"`
	PreferredName string `json:"preferredName"`
	ArtworkSource string `json:"artworkSource,omitempty"`
	ArtworkReference string `json:"artworkReference,omitempty"`
	ArtworkSHA256 string `json:"artworkSha256,omitempty"`
	ArtworkRelativePath string `json:"artworkRelativePath,omitempty"`
	Evidence json.RawMessage `json:"evidence,omitempty"`
}

func newAlbumPreferenceUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", err }
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:]), nil
}

func (m *Manager) HandleAlbumNamePreferences(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	switch r.Method {
	case http.MethodGet:
		albumID, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("albumId")), 10, 64)
		if err != nil || albumID <= 0 { http.Error(w, "a valid albumId is required", http.StatusBadRequest); return }
		var title, artist, releaseID, preferenceID string
		err = env.ReadOnlyDB.QueryRowContext(r.Context(), `SELECT title,COALESCE(album_artist_credit,''),COALESCE(musicbrainz_release_id,''),COALESCE(preferred_name_preference_id,'')
			FROM music_albums WHERE album_id=? AND is_missing=0`, albumID).Scan(&title,&artist,&releaseID,&preferenceID)
		if err == sql.ErrNoRows { http.Error(w, "album was not found", http.StatusNotFound); return }
		if err != nil { http.Error(w, "could not load album identity", http.StatusInternalServerError); return }
		result := albumNamePreference{AlbumID:albumID,MusicBrainzReleaseID:releaseID,CanonicalAlbumTitle:title,CanonicalAlbumArtistCredit:artist}
		if preferenceID != "" {
			var evidence string
			err = env.ReadOnlyDB.QueryRowContext(r.Context(), `SELECT preference_id,canonical_album_title,canonical_album_artist_credit,preferred_name,artwork_source,artwork_reference,artwork_sha256,artwork_relative_path,evidence_json
				FROM music_album_name_preferences WHERE preference_id=?`, preferenceID).Scan(&result.PreferenceID,&result.CanonicalAlbumTitle,&result.CanonicalAlbumArtistCredit,&result.PreferredName,&result.ArtworkSource,&result.ArtworkReference,&result.ArtworkSHA256,&result.ArtworkRelativePath,&evidence)
			if err != nil && err != sql.ErrNoRows { http.Error(w, "could not load preferred album name", http.StatusInternalServerError); return }
			if err == nil { result.Evidence = json.RawMessage(evidence) }
		}
		writeJSON(w,http.StatusOK,map[string]any{"preference":result})
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w,r.Body,16<<10)
		var input albumNamePreference
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil { http.Error(w,"invalid preferred album name request",http.StatusBadRequest); return }
		if input.AlbumID <= 0 { http.Error(w,"a valid albumId is required",http.StatusBadRequest); return }
		input.PreferredName = strings.TrimSpace(input.PreferredName)
		if input.PreferredName == "" || len([]rune(input.PreferredName)) > 512 { http.Error(w,"preferred album name must contain 1–512 characters",http.StatusBadRequest); return }
		for _, char := range input.PreferredName { if unicode.IsControl(char) { http.Error(w,"preferred album name cannot contain control characters",http.StatusBadRequest); return } }
		input.PreferenceID = strings.ToLower(strings.TrimSpace(input.PreferenceID))
		input.MusicBrainzReleaseID = strings.ToLower(strings.TrimSpace(input.MusicBrainzReleaseID))
		if input.MusicBrainzReleaseID != "" && !albumPreferenceUUIDPattern.MatchString(input.MusicBrainzReleaseID) { http.Error(w,"musicBrainzReleaseId must be a UUID when supplied",http.StatusBadRequest); return }
		if input.ArtworkSource != "" && input.ArtworkSource != "custom" && input.ArtworkSource != "musicbrainz" && input.ArtworkSource != "ytmusic" { http.Error(w,"artworkSource must be custom, musicbrainz, or ytmusic",http.StatusBadRequest); return }
		if len(input.ArtworkReference) > 2048 || len(input.ArtworkRelativePath) > 1024 { http.Error(w,"artwork reference is too long",http.StatusBadRequest); return }
		if input.ArtworkSHA256 != "" && !albumPreferenceSHA256Pattern.MatchString(input.ArtworkSHA256) { http.Error(w,"artworkSha256 must be a SHA-256 hex digest",http.StatusBadRequest); return }
		if len(input.Evidence) == 0 { input.Evidence = json.RawMessage(`{"source":"album-metadata-review"}`) }
		if !json.Valid(input.Evidence) { http.Error(w,"evidence must be valid JSON",http.StatusBadRequest); return }
		var currentTitle,currentArtist,currentRelease,currentPreferenceID string
		err := env.ReadOnlyDB.QueryRowContext(r.Context(),`SELECT title,COALESCE(album_artist_credit,''),COALESCE(musicbrainz_release_id,''),COALESCE(preferred_name_preference_id,'')
			FROM music_albums WHERE album_id=? AND is_missing=0`,input.AlbumID).Scan(&currentTitle,&currentArtist,&currentRelease,&currentPreferenceID)
		if err == sql.ErrNoRows { http.Error(w,"album was not found",http.StatusNotFound); return }
		if err != nil { http.Error(w,"could not verify album identity",http.StatusInternalServerError); return }
		if input.PreferenceID == "" {
			if currentPreferenceID != "" { input.PreferenceID = currentPreferenceID } else {
				input.PreferenceID, err = newAlbumPreferenceUUID()
				if err != nil { http.Error(w,"could not create preferred album identity",http.StatusInternalServerError); return }
			}
		} else if currentPreferenceID != "" && !strings.EqualFold(currentPreferenceID,input.PreferenceID) {
			http.Error(w,"album already has a different preferred-name identity; reload the review before saving",http.StatusConflict); return
		}
		if !albumPreferenceUUIDPattern.MatchString(input.PreferenceID) { http.Error(w,"preferenceId must be a UUID",http.StatusBadRequest); return }
		if input.CanonicalAlbumTitle == "" { input.CanonicalAlbumTitle = currentTitle }
		if input.CanonicalAlbumArtistCredit == "" { input.CanonicalAlbumArtistCredit = currentArtist }
		if input.MusicBrainzReleaseID == "" { input.MusicBrainzReleaseID = currentRelease }
		if input.MusicBrainzReleaseID != "" && currentRelease != "" && !strings.EqualFold(input.MusicBrainzReleaseID,currentRelease) {
			http.Error(w,"MusicBrainz release identity changed; reload the review before saving",http.StatusConflict); return
		}
		if _,err := env.WriteDB.ExecContext(r.Context(),`INSERT INTO music_album_name_preferences
			(preference_id,musicbrainz_release_id,canonical_album_title,canonical_album_artist_credit,preferred_name,artwork_source,artwork_reference,artwork_sha256,artwork_relative_path,evidence_json)
			VALUES (?,?,?,?,?,?,?,?,?,?)
			ON DUPLICATE KEY UPDATE preferred_name=VALUES(preferred_name),artwork_source=VALUES(artwork_source),artwork_reference=VALUES(artwork_reference),
			artwork_sha256=VALUES(artwork_sha256),artwork_relative_path=VALUES(artwork_relative_path),evidence_json=VALUES(evidence_json)`,
			input.PreferenceID,input.MusicBrainzReleaseID,input.CanonicalAlbumTitle,input.CanonicalAlbumArtistCredit,input.PreferredName,input.ArtworkSource,input.ArtworkReference,input.ArtworkSHA256,input.ArtworkRelativePath,string(input.Evidence)); err != nil {
			http.Error(w,"could not save preferred album name",http.StatusInternalServerError); return
		}
		if _,err := env.WriteDB.ExecContext(r.Context(),"UPDATE music_albums SET preferred_name_preference_id=? WHERE album_id=? AND is_missing=0",input.PreferenceID,input.AlbumID); err != nil {
			http.Error(w,"preferred album name was saved but catalogue association failed; retry the save",http.StatusInternalServerError); return
		}
		input.Evidence = json.RawMessage(input.Evidence)
		writeJSON(w,http.StatusOK,map[string]any{"saved":true,"preference":input})
	default:
		w.Header().Set("Allow","GET, POST")
		http.Error(w,"method not allowed",http.StatusMethodNotAllowed)
	}
}

type preferredAlbumNameRecord struct {
	PreferenceID string
	MusicBrainzReleaseID string
	CanonicalAlbumTitle string
	CanonicalAlbumArtistCredit string
	PreferredName string
}

func loadAllPreferredAlbumNames(ctx context.Context, db *sql.DB) ([]preferredAlbumNameRecord, error) {
	rows, err := db.QueryContext(ctx, `SELECT preference_id,musicbrainz_release_id,canonical_album_title,canonical_album_artist_credit,preferred_name
		FROM music_album_name_preferences`)
	if err != nil { return nil, err }
	defer func(){ _ = rows.Close() }()
	out := make([]preferredAlbumNameRecord,0)
	for rows.Next() {
		var item preferredAlbumNameRecord
		if err:=rows.Scan(&item.PreferenceID,&item.MusicBrainzReleaseID,&item.CanonicalAlbumTitle,&item.CanonicalAlbumArtistCredit,&item.PreferredName);err!=nil { return nil,err }
		item.PreferenceID=strings.ToLower(strings.TrimSpace(item.PreferenceID))
		item.MusicBrainzReleaseID=strings.ToLower(strings.TrimSpace(item.MusicBrainzReleaseID))
		out=append(out,item)
	}
	return out,rows.Err()
}
