package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"explo/src/web/backend/tenant"
)

var preferredArtistUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func loadPreferredArtistNames(ctx context.Context, db *sql.DB, ids []string) (map[string]string, error) {
	out := make(map[string]string)
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.ToLower(strings.TrimSpace(raw))
		if !preferredArtistUUIDPattern.MatchString(id) { continue }
		if _, ok := seen[id]; ok { continue }
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 { return out, nil }
	placeholders := strings.TrimRight(strings.Repeat("?,", len(unique)), ",")
	args := make([]any, len(unique))
	for i := range unique { args[i] = unique[i] }
	rows, err := db.QueryContext(ctx, "SELECT musicbrainz_artist_id, preferred_name FROM music_artist_name_preferences WHERE musicbrainz_artist_id IN ("+placeholders+")", args...)
	if err != nil { return nil, err }
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil { return nil, err }
		out[strings.ToLower(id)] = name
	}
	return out, rows.Err()
}

func preferredArtistCredit(credits []MusicBrainzArtistCredit, preferences map[string]string) string {
	var result strings.Builder
	for _, credit := range credits {
		name := strings.TrimSpace(credit.Name)
		if preferred := strings.TrimSpace(preferences[strings.ToLower(strings.TrimSpace(credit.ID))]); preferred != "" { name = preferred }
		result.WriteString(name)
		result.WriteString(credit.JoinPhrase)
	}
	return result.String()
}

func (m *Manager) HandleArtistNamePreferences(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	switch r.Method {
	case http.MethodGet:
		ids := []string{}
		if rawIDs := strings.TrimSpace(r.URL.Query().Get("ids")); rawIDs != "" { ids = strings.Split(rawIDs, ",") }
		preferences, err := loadPreferredArtistNames(r.Context(), env.ReadOnlyDB, ids)
		if err != nil { http.Error(w, "could not load preferred artist names", http.StatusInternalServerError); return }
		writeJSON(w, http.StatusOK, map[string]any{"preferences": preferences})
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var input struct {
			MusicBrainzArtistID string `json:"musicBrainzArtistId"`
			PreferredName string `json:"preferredName"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil { http.Error(w, "invalid preferred artist name request", http.StatusBadRequest); return }
		id := strings.ToLower(strings.TrimSpace(input.MusicBrainzArtistID))
		name := strings.TrimSpace(input.PreferredName)
		if !preferredArtistUUIDPattern.MatchString(id) || name == "" || len([]rune(name)) > 512 {
			http.Error(w, "a valid MusicBrainz artist UUID and a preferred name of 1–512 characters are required", http.StatusBadRequest); return
		}
		for _, char := range name {
			if unicode.IsControl(char) { http.Error(w, "preferred artist names cannot contain control characters", http.StatusBadRequest); return }
		}
		if _, err := env.WriteDB.ExecContext(r.Context(), `INSERT INTO music_artist_name_preferences (musicbrainz_artist_id, preferred_name)
			VALUES (?, ?) ON DUPLICATE KEY UPDATE preferred_name=VALUES(preferred_name)`, id, name); err != nil {
			http.Error(w, "could not save preferred artist name", http.StatusInternalServerError); return
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": true, "musicBrainzArtistId": id, "preferredName": name})
	case http.MethodDelete:
		id := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("musicBrainzArtistId")))
		if !preferredArtistUUIDPattern.MatchString(id) { http.Error(w, "a valid MusicBrainz artist UUID is required", http.StatusBadRequest); return }
		if _, err := env.WriteDB.ExecContext(r.Context(), "DELETE FROM music_artist_name_preferences WHERE musicbrainz_artist_id=?", id); err != nil {
			http.Error(w, "could not remove preferred artist name", http.StatusInternalServerError); return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "musicBrainzArtistId": id})
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func loadAllPreferredArtistNames(ctx context.Context, db *sql.DB) (map[string]string, error) {
	out := make(map[string]string)
	rows, err := db.QueryContext(ctx, "SELECT musicbrainz_artist_id, preferred_name FROM music_artist_name_preferences")
	if err != nil { return nil, err }
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil { return nil, err }
		out[strings.ToLower(strings.TrimSpace(id))] = strings.TrimSpace(name)
	}
	return out, rows.Err()
}
