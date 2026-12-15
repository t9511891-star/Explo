package catalog

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"explo/src/web/backend/tenant"
)

type TrackSummary struct {
	ID                  int64   `json:"id"`
	Title               string  `json:"title"`
	ArtistCredit        string  `json:"artistCredit"`
	MainArtist          string  `json:"mainArtist"`
	Album               string  `json:"album"`
	RelativePath        string  `json:"relativePath"`
	Curated             bool    `json:"curated"`
	DurationMS          int64   `json:"durationMs"`
	BPM                 int     `json:"bpm"`
	ReplayGainTrackGain float64 `json:"replayGainTrackGain,omitempty"`
	ReplayGainAlbumGain float64 `json:"replayGainAlbumGain,omitempty"`
	CoverPath           string  `json:"coverPath,omitempty"`
	ArtistCreditNeedsReview bool `json:"artistCreditNeedsReview"`
	ArtistCreditReviewReason string `json:"artistCreditReviewReason,omitempty"`
}

type AlbumSummary struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	ArtistCredit string `json:"artistCredit"`
	MainArtist   string `json:"mainArtist"`
	RelativePath string `json:"relativePath"`
	Curated      bool   `json:"curated"`
	ReleaseYear  int    `json:"releaseYear"`
	TrackCount   int    `json:"trackCount"`
	CoverPath    string `json:"coverPath,omitempty"`
}

type ArtistSummary struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	SortName   string `json:"sortName"`
	TrackCount int    `json:"trackCount"`
	AlbumCount int    `json:"albumCount"`
}

type ListResponse struct {
	Tracks  []TrackSummary  `json:"tracks,omitempty"`
	Albums  []AlbumSummary  `json:"albums,omitempty"`
	Artists []ArtistSummary `json:"artists,omitempty"`
	Total   int              `json:"total"`
	Scan    *ScanStatus      `json:"scan"`
}

func (m *Manager) HandleStartScan(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	scanID, err := m.StartScan(env)
	if errors.Is(err, ErrScanAlreadyRunning) {
		http.Error(w, "a music library scan is already running", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "could not start music library scan", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"scanId": scanID, "status": "queued"})
}

func (m *Manager) HandleScanStatus(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	status, err := LatestScan(r.Context(), env.ReadOnlyDB)
	if err != nil {
		http.Error(w, "could not load music library scan status", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"scan": status})
}

func (m *Manager) HandleListTracks(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("view"))) {
	case "albums":
		m.HandleListAlbums(w, r, env)
		return
	case "artists":
		m.HandleListArtists(w, r, env)
		return
	}
	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope == "" {
		scope = "all"
	}
	if scope != "all" && scope != "curated" && scope != "non-curated" {
		http.Error(w, "invalid music library scope", http.StatusBadRequest)
		return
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
	pattern := "%" + search + "%"
	where := "t.is_missing = 0 AND (? = 'all' OR (? = 'curated' AND t.curated = 1) OR (? = 'non-curated' AND t.curated = 0)) AND (? = '' OR t.title LIKE ? OR t.artist_credit LIKE ? OR a.title LIKE ? OR ma.name LIKE ?)"
	args := []any{scope, scope, scope, search, pattern, pattern, pattern, pattern}

	var total int
	if err := env.ReadOnlyDB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM music_tracks t LEFT JOIN music_albums a ON a.album_id = t.album_id LEFT JOIN music_artists ma ON ma.artist_id = t.main_artist_id WHERE "+where, args...).Scan(&total); err != nil {
		http.Error(w, "could not count music library tracks", http.StatusInternalServerError)
		return
	}

	query := "SELECT t.track_id, t.title, t.artist_credit, COALESCE(ma.name, ''), COALESCE(a.title, ''), t.relative_path, t.curated, t.duration_ms, COALESCE(t.bpm, 0), COALESCE(t.replaygain_track_gain, 0), COALESCE(t.replaygain_album_gain, 0), COALESCE(a.cover_path, ''), t.artist_credit_needs_review, COALESCE(t.artist_credit_review_reason, '') FROM music_tracks t LEFT JOIN music_albums a ON a.album_id = t.album_id LEFT JOIN music_artists ma ON ma.artist_id = t.main_artist_id WHERE " + where + " ORDER BY t.title, t.track_id LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), query, queryArgs...)
	if err != nil {
		http.Error(w, "could not load music library tracks", http.StatusInternalServerError)
		return
	}
	defer func() { _ = rows.Close() }()

	tracks := make([]TrackSummary, 0)
	for rows.Next() {
		var track TrackSummary
		if err := rows.Scan(&track.ID, &track.Title, &track.ArtistCredit, &track.MainArtist, &track.Album, &track.RelativePath, &track.Curated, &track.DurationMS, &track.BPM, &track.ReplayGainTrackGain, &track.ReplayGainAlbumGain, &track.CoverPath, &track.ArtistCreditNeedsReview, &track.ArtistCreditReviewReason); err != nil {
			http.Error(w, "could not read music library tracks", http.StatusInternalServerError)
			return
		}
		tracks = append(tracks, track)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "could not read music library tracks", http.StatusInternalServerError)
		return
	}
	scan, _ := LatestScan(r.Context(), env.ReadOnlyDB)
	writeJSON(w, http.StatusOK, ListResponse{Tracks: tracks, Total: total, Scan: scan})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
