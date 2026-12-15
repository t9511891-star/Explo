package catalog

import (
	"net/http"
	"strconv"
	"strings"

	"explo/src/web/backend/tenant"
)

func listParams(r *http.Request) (string, string, string, int, int, bool) {
	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope == "" {
		scope = "all"
	}
	if scope != "all" && scope != "curated" && scope != "non-curated" {
		return "", "", "", 0, 0, false
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	limit := 50
	if value, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && value > 0 {
		limit = value
	}
	if limit > 100 {
		limit = 100
	}
	offset := 0
	if value, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && value > 0 {
		offset = value
	}
	return scope, search, "%" + search + "%", limit, offset, true
}

func (m *Manager) HandleListAlbums(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	scope, search, pattern, limit, offset, ok := listParams(r)
	if !ok {
		http.Error(w, "invalid music library scope", http.StatusBadRequest)
		return
	}
	where := "a.is_missing = 0 AND (? = 'all' OR (? = 'curated' AND a.curated = 1) OR (? = 'non-curated' AND a.curated = 0)) AND (? = '' OR a.title LIKE ? OR a.album_artist_credit LIKE ? OR ar.name LIKE ?)"
	args := []any{scope, scope, scope, search, pattern, pattern, pattern}

	var total int
	if err := env.ReadOnlyDB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM music_albums a LEFT JOIN music_artists ar ON ar.artist_id = a.album_artist_id WHERE "+where, args...).Scan(&total); err != nil {
		http.Error(w, "could not count music library albums", http.StatusInternalServerError)
		return
	}
	query := "SELECT a.album_id, a.title, a.album_artist_credit, COALESCE(ar.name, ''), a.relative_path, a.curated, COALESCE(a.release_year, 0), COUNT(DISTINCT t.track_id), a.cover_path FROM music_albums a LEFT JOIN music_artists ar ON ar.artist_id = a.album_artist_id LEFT JOIN music_tracks t ON t.album_id = a.album_id AND t.is_missing = 0 WHERE " + where + " GROUP BY a.album_id ORDER BY a.title, a.album_id LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), query, queryArgs...)
	if err != nil {
		http.Error(w, "could not load music library albums", http.StatusInternalServerError)
		return
	}
	defer func() { _ = rows.Close() }()

	albums := make([]AlbumSummary, 0)
	for rows.Next() {
		var album AlbumSummary
		if err := rows.Scan(&album.ID, &album.Title, &album.ArtistCredit, &album.MainArtist, &album.RelativePath, &album.Curated, &album.ReleaseYear, &album.TrackCount, &album.CoverPath); err != nil {
			http.Error(w, "could not read music library albums", http.StatusInternalServerError)
			return
		}
		albums = append(albums, album)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "could not read music library albums", http.StatusInternalServerError)
		return
	}
	scan, _ := LatestScan(r.Context(), env.ReadOnlyDB)
	writeJSON(w, http.StatusOK, ListResponse{Albums: albums, Total: total, Scan: scan})
}

func (m *Manager) HandleListArtists(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	scope, search, pattern, limit, offset, ok := listParams(r)
	if !ok {
		http.Error(w, "invalid music library scope", http.StatusBadRequest)
		return
	}
	trackScope := "t.is_missing = 0 AND (? = 'all' OR (? = 'curated' AND t.curated = 1) OR (? = 'non-curated' AND t.curated = 0))"
	albumScope := "al.is_missing = 0 AND (? = 'all' OR (? = 'curated' AND al.curated = 1) OR (? = 'non-curated' AND al.curated = 0))"
	joins := " FROM music_artists a LEFT JOIN music_track_artists ta ON ta.artist_id = a.artist_id LEFT JOIN music_tracks t ON t.track_id = ta.track_id AND " + trackScope + " LEFT JOIN music_album_artists aa ON aa.artist_id = a.artist_id LEFT JOIN music_albums al ON al.album_id = aa.album_id AND " + albumScope
	where := " WHERE (? = '' OR a.name LIKE ?)"
	having := " GROUP BY a.artist_id HAVING COUNT(DISTINCT t.track_id) > 0 OR COUNT(DISTINCT al.album_id) > 0"
	args := []any{scope, scope, scope, scope, scope, scope, search, pattern}

	countQuery := "SELECT COUNT(*) FROM (SELECT a.artist_id" + joins + where + having + ") AS artist_results"
	var total int
	if err := env.ReadOnlyDB.QueryRowContext(r.Context(), countQuery, args...).Scan(&total); err != nil {
		http.Error(w, "could not count music library artists", http.StatusInternalServerError)
		return
	}
	query := "SELECT a.artist_id, a.name, a.sort_name, COUNT(DISTINCT t.track_id), COUNT(DISTINCT al.album_id)" + joins + where + having + " ORDER BY a.name, a.artist_id LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), query, queryArgs...)
	if err != nil {
		http.Error(w, "could not load music library artists", http.StatusInternalServerError)
		return
	}
	defer func() { _ = rows.Close() }()

	artists := make([]ArtistSummary, 0)
	for rows.Next() {
		var artist ArtistSummary
		if err := rows.Scan(&artist.ID, &artist.Name, &artist.SortName, &artist.TrackCount, &artist.AlbumCount); err != nil {
			http.Error(w, "could not read music library artists", http.StatusInternalServerError)
			return
		}
		artists = append(artists, artist)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "could not read music library artists", http.StatusInternalServerError)
		return
	}
	scan, _ := LatestScan(r.Context(), env.ReadOnlyDB)
	writeJSON(w, http.StatusOK, ListResponse{Artists: artists, Total: total, Scan: scan})
}
