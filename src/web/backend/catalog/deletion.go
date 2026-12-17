package catalog

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"explo/src/web/backend/tenant"
)

// HandleDeleteTrack removes one track from the authenticated tenant's music root.
// By default the catalogue row is retained as missing; purgeFromDatabase removes
// the track row and all FK-cascaded track associations from the tenant catalogue.
func (m *Manager) HandleDeleteTrack(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := env.Validate(); err != nil {
		http.Error(w, "tenant music library is unavailable", http.StatusServiceUnavailable)
		return
	}

	// Do not mutate files while a catalogue scan is traversing the same tenant root.
	m.mu.Lock()
	if _, running := m.running[env.UserID]; running {
		m.mu.Unlock()
		http.Error(w, "wait for the music library scan to finish before deleting a track", http.StatusConflict)
		return
	}
	defer m.mu.Unlock()

	var request struct {
		TrackID           int64 `json:"trackId"`
		PurgeFromDatabase bool  `json:"purgeFromDatabase"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || request.TrackID < 1 {
		http.Error(w, "invalid track deletion request", http.StatusBadRequest)
		return
	}

	tx, err := env.WriteDB.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "could not begin track deletion", http.StatusInternalServerError)
		return
	}
	defer func() { _ = tx.Rollback() }()

	var relativePath string
	var albumID sql.NullInt64
	err = tx.QueryRowContext(r.Context(), `
		SELECT relative_path, album_id
		FROM music_tracks
		WHERE track_id = ? AND is_missing = 0
		FOR UPDATE
	`, request.TrackID).Scan(&relativePath, &albumID)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "could not locate the selected track", http.StatusInternalServerError)
		return
	}

	filePath, exists, err := resolveTrackFile(env.MusicRoot, relativePath)
	if err != nil {
		http.Error(w, "selected track path is unsafe or unavailable", http.StatusForbidden)
		return
	}
	if exists {
		if err := os.Remove(filePath); err != nil {
			http.Error(w, "could not delete the selected audio file", http.StatusInternalServerError)
			return
		}
	}

	if request.PurgeFromDatabase {
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM music_tracks WHERE track_id = ?", request.TrackID); err != nil {
			http.Error(w, "audio file was deleted but its catalogue record could not be purged", http.StatusInternalServerError)
			return
		}
		if albumID.Valid {
			if _, err := tx.ExecContext(r.Context(), `
				DELETE FROM music_albums
				WHERE album_id = ?
				  AND NOT EXISTS (SELECT 1 FROM music_tracks WHERE album_id = ?)
			`, albumID.Int64, albumID.Int64); err != nil {
				http.Error(w, "audio file was deleted but orphaned album metadata could not be cleaned up", http.StatusInternalServerError)
				return
			}
		}
		// Remove only artist records no longer referenced by any remaining track or album.
		if _, err := tx.ExecContext(r.Context(), `
			DELETE FROM music_artists
			WHERE NOT EXISTS (SELECT 1 FROM music_tracks t WHERE t.main_artist_id = music_artists.artist_id)
			  AND NOT EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.artist_id = music_artists.artist_id)
			  AND NOT EXISTS (SELECT 1 FROM music_albums a WHERE a.album_artist_id = music_artists.artist_id)
			  AND NOT EXISTS (SELECT 1 FROM music_album_artists aa WHERE aa.artist_id = music_artists.artist_id)
		`); err != nil {
			http.Error(w, "audio file was deleted but unused artist metadata could not be cleaned up", http.StatusInternalServerError)
			return
		}
	} else {
		if _, err := tx.ExecContext(r.Context(), "UPDATE music_tracks SET is_missing = 1 WHERE track_id = ?", request.TrackID); err != nil {
			http.Error(w, "audio file was deleted but its catalogue entry could not be updated", http.StatusInternalServerError)
			return
		}
		if albumID.Valid {
			if _, err := tx.ExecContext(r.Context(), `
				UPDATE music_albums
				SET is_missing = 1
				WHERE album_id = ?
				  AND NOT EXISTS (SELECT 1 FROM music_tracks WHERE album_id = ? AND is_missing = 0)
			`, albumID.Int64, albumID.Int64); err != nil {
				http.Error(w, "audio file was deleted but its album status could not be updated", http.StatusInternalServerError)
				return
			}
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "audio file was deleted but the catalogue update could not be committed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"purgedFromDatabase": request.PurgeFromDatabase,
		"fileExisted": exists,
	})
}

// resolveTrackFile only returns a regular file beneath the tenant's allocated
// music root. Missing files are allowed so stale catalogue rows can be removed.
func resolveTrackFile(root, relative string) (string, bool, error) {
	relative = strings.TrimSpace(relative)
	if relative == "" || filepath.IsAbs(relative) {
		return "", false, errors.New("track path must be relative")
	}
	clean := filepath.Clean(filepath.FromSlash(relative))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false, errors.New("track path escapes tenant root")
	}
	resolved, err := tenant.ResolveWithinRoot(root, clean)
	if err != nil {
		return "", false, err
	}
	info, err := os.Lstat(resolved)
	if errors.Is(err, os.ErrNotExist) {
		return resolved, false, nil
	}
	if err != nil {
		return "", false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", false, errors.New("track path is not a regular file")
	}
	return resolved, true, nil
}
