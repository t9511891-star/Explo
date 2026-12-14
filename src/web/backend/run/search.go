package run

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"
)

var youtubeMusicVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

type SearchTrackResult struct {
	VideoID   string `json:"videoId"`
	Title     string `json:"title"`
	Artist     string   `json:"artist"`
	Artists    []string `json:"artists,omitempty"`
	MainArtist string   `json:"mainArtist"`
	Album     string `json:"album"`
	DurationMS int `json:"durationMs"`
	CoverURL  string `json:"coverUrl"`
	ResultType string `json:"resultType,omitempty"`
}

type searchQueryResult struct {
	Query  string             `json:"query"`
	Tracks []SearchTrackResult `json:"tracks"`
	Error  string             `json:"error,omitempty"`
}

type searchRequest struct {
	Query   string   `json:"query,omitempty"`
	Queries []string `json:"queries,omitempty"`
}

// HandleSearchTracks searches YouTube Music for one or more user-entered queries.
// It runs inside the authenticated user's run controller so tenant credentials
// and environment are never shared with another account.
func (mr *ManualRun) HandleSearchTracks(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var body searchRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid search request", http.StatusBadRequest)
		return
	}
	queries := body.Queries
	if len(queries) == 0 && strings.TrimSpace(body.Query) != "" {
		queries = []string{body.Query}
	}
	queries, err := normalizeSearchQueries(queries)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	authFile := ""
	if mr.cfg.MusicRoot != "" {
		authFile = filepath.Join(mr.cfg.WebDataDir, "config", "browser.json")
	} else if value, ok := readEnvValue(mr.cfg.WebEnvPath, "YTMUSIC_AUTH_FILE"); ok {
		authFile = value
	} else if value := strings.TrimSpace(os.Getenv("YTMUSIC_AUTH_FILE")); value != "" {
		authFile = value
	}

	response := struct {
		Results []searchQueryResult `json:"results"`
	}{Results: make([]searchQueryResult, 0, len(queries))}
	for _, query := range queries {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		args := []string{"search_ytmusic.py", query, "10", authFile}
		cmd := exec.CommandContext(ctx, "python3", args...)
		cmd.Env = buildRunEnv(mr.cfg)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		output, searchErr := cmd.Output()
		cancel()
		item := searchQueryResult{Query: query, Tracks: []SearchTrackResult{}}
		if searchErr != nil {
			slog.Warn("YouTube Music search failed", "query", query, "err", searchErr, "stderr", strings.TrimSpace(stderr.String()))
			item.Error = "YouTube Music search failed. Check the account's browser authentication and try again."
			response.Results = append(response.Results, item)
			continue
		}
		if err := json.Unmarshal(output, &item.Tracks); err != nil {
			slog.Warn("YouTube Music search returned invalid JSON", "query", query, "err", err)
			item.Error = "YouTube Music returned an unreadable search response."
			response.Results = append(response.Results, item)
			continue
		}
		valid := item.Tracks[:0]
		for _, track := range item.Tracks {
			track.VideoID = strings.TrimSpace(track.VideoID)
			track.Title = strings.TrimSpace(track.Title)
			track.Artist = strings.TrimSpace(track.Artist)
			track.MainArtist = strings.TrimSpace(track.MainArtist)
			track.Artists = normalizeArtistNames(track.Artists)
			if len(track.Artists) == 0 {
				if track.MainArtist != "" {
					track.Artists = []string{track.MainArtist}
				} else if track.Artist != "" {
					track.Artists = []string{track.Artist}
				}
			}
			if track.MainArtist == "" && len(track.Artists) > 0 {
				track.MainArtist = track.Artists[0]
			}
			if track.Artist == "" && len(track.Artists) > 0 {
				track.Artist = strings.Join(track.Artists, " & ")
			}
			if track.VideoID == "" || track.Title == "" || track.Artist == "" {
				continue
			}
			valid = append(valid, track)
		}
		item.Tracks = valid
		response.Results = append(response.Results, item)
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Warn("failed to encode YouTube Music search response", "err", err)
	}
}

func normalizeArtistNames(input []string) []string {
	seen := make(map[string]struct{}, len(input))
	artists := make([]string, 0, len(input))
	for _, artist := range input {
		artist = strings.TrimSpace(artist)
		if artist == "" {
			continue
		}
		key := strings.ToLower(artist)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		artists = append(artists, artist)
	}
	return artists
}

func normalizeSearchQueries(queries []string) ([]string, error) {
	if len(queries) == 0 {
		return nil, errors.New("enter at least one track to search for")
	}
	if len(queries) > 25 {
		return nil, errors.New("search up to 25 tracks at a time")
	}
	seen := make(map[string]bool, len(queries))
	result := make([]string, 0, len(queries))
	for _, query := range queries {
		query = strings.Join(strings.Fields(query), " ")
		if query == "" {
			continue
		}
		if len([]rune(query)) > 200 {
			return nil, errors.New("each search query must be 200 characters or fewer")
		}
		key := strings.ToLower(query)
		if !seen[key] {
			seen[key] = true
			result = append(result, query)
		}
	}
	if len(result) == 0 {
		return nil, errors.New("enter at least one non-empty track query")
	}
	return result, nil
}

// HandleDownloadSearchedTracks queues reviewed search results through the same
// CLI download and MusicBrainz enrichment path used by YouTube Music discovery.
func (mr *ManualRun) HandleDownloadSearchedTracks(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var body struct {
		Tracks                  []SearchTrackResult `json:"tracks"`
		ConfirmPotentialMatches bool                 `json:"confirmPotentialMatches"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid download request", http.StatusBadRequest)
		return
	}
	if len(body.Tracks) == 0 {
		http.Error(w, "select at least one search result", http.StatusBadRequest)
		return
	}
	if len(body.Tracks) > 100 {
		http.Error(w, "download up to 100 tracks in one batch", http.StatusBadRequest)
		return
	}
	tracks, duplicates, err := deduplicateSearchedTracks(body.Tracks)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(tracks) == 0 {
		http.Error(w, "no unique tracks remain selected", http.StatusBadRequest)
		return
	}

	// Tenant users get a metadata-based duplicate warning before a search
	// download is queued. A confirmation only bypasses this warning; it never
	// changes or removes existing library files.
	if mr.cfg.MusicRoot != "" {
		env, err := tenant.FromContext(r.Context())
		if err != nil {
			http.Error(w, "tenant music catalogue is unavailable", http.StatusServiceUnavailable)
			return
		}
		selected := make([]catalog.SimilarTrackQuery, 0, len(tracks))
		for _, track := range tracks {
			selected = append(selected, catalog.SimilarTrackQuery{
				Title: track.Title, Artist: track.Artist, MainArtist: track.MainArtist,
				Artists: track.Artists, Album: track.Album, DurationMS: int64(track.DurationMS),
			})
		}
		potentialMatches, matchErr := catalog.FindPotentialMatches(r.Context(), env.ReadOnlyDB, selected)
		if matchErr != nil {
			slog.Error("search download: duplicate check failed", "err", matchErr)
			http.Error(w, "could not check the existing music library for similar tracks", http.StatusInternalServerError)
			return
		}
		if len(potentialMatches) > 0 && !body.ConfirmPotentialMatches {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "potentially similar tracks already exist in your library",
				"potentialMatches": potentialMatches,
			})
			return
		}
	}

	cacheDir := filepath.Join(mr.cfg.WebDataDir, "cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		http.Error(w, "could not prepare the private download queue", http.StatusInternalServerError)
		return
	}
	randomID := make([]byte, 12)
	if _, err := rand.Read(randomID); err != nil {
		http.Error(w, "could not create a private download queue", http.StatusInternalServerError)
		return
	}
	temporaryID := "custom-" + hex.EncodeToString(randomID)
	temporaryPath := filepath.Join(cacheDir, temporaryID+".json")

	type cachedTrack struct {
		Title      string `json:"title"`
		Artist     string   `json:"artist"`
		Artists    []string `json:"artists,omitempty"`
		MainArtist string   `json:"mainArtist"`
		Release    string   `json:"release"`
		CoverURL   string `json:"coverUrl"`
		YoutubeID  string `json:"youtubeId"`
		DurationMS int    `json:"durationMs"`
		StrictMatch bool `json:"strictMatch"`
	}
	cache := struct {
		Tracks []cachedTrack `json:"tracks"`
	}{Tracks: make([]cachedTrack, 0, len(tracks))}
	for _, track := range tracks {
		cache.Tracks = append(cache.Tracks, cachedTrack{
			Title: track.Title, Artist: track.Artist, Artists: track.Artists, MainArtist: track.MainArtist,
			Release: track.Album, CoverURL: track.CoverURL,
			YoutubeID: track.VideoID, DurationMS: track.DurationMS, StrictMatch: true,
		})
	}
	data, err := json.Marshal(cache)
	if err != nil {
		http.Error(w, "could not prepare selected tracks", http.StatusInternalServerError)
		return
	}
	file, err := os.OpenFile(temporaryPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		http.Error(w, "could not reserve a private download queue", http.StatusInternalServerError)
		return
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(temporaryPath)
		http.Error(w, "could not save selected tracks", http.StatusInternalServerError)
		return
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(temporaryPath)
		http.Error(w, "could not finish saving selected tracks", http.StatusInternalServerError)
		return
	}

	args := buildArgs(temporaryID, "normal", mr.cfg.WebEnvPath, false)
	args = append(args, "--download-only")
	if err := mr.startRunWithEnv(args, map[string]string{"DISCOVERY_SERVICE": "ytmusic"}); err != nil {
		_ = os.Remove(temporaryPath)
		if errors.Is(err, errRunAlreadyStarted) {
			http.Error(w, "a download or discovery run is already in progress", http.StatusConflict)
			return
		}
		http.Error(w, "could not start the download: "+err.Error(), http.StatusInternalServerError)
		return
	}

	go func() {
		deadline := time.Now().Add(2 * time.Hour)
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for time.Now().Before(deadline) && mr.currentRunStatus().Running {
			<-ticker.C
		}
		if err := os.Remove(temporaryPath); err != nil && !os.IsNotExist(err) {
			slog.Warn("search download: failed to remove temporary queue", "err", err)
		}
	}()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": "started", "selected": len(tracks), "duplicates_removed": duplicates,
	})
}

func deduplicateSearchedTracks(input []SearchTrackResult) ([]SearchTrackResult, int, error) {
	seenIDs := make(map[string]bool, len(input))
	result := make([]SearchTrackResult, 0, len(input))
	duplicates := 0
	for _, track := range input {
		track.VideoID = strings.TrimSpace(track.VideoID)
		track.Title = strings.TrimSpace(track.Title)
		track.Artist = strings.TrimSpace(track.Artist)
		track.MainArtist = strings.TrimSpace(track.MainArtist)
		track.Artists = normalizeArtistNames(track.Artists)
		if len(track.Artists) == 0 {
			if track.MainArtist != "" {
				track.Artists = []string{track.MainArtist}
			} else if track.Artist != "" {
				track.Artists = []string{track.Artist}
			}
		}
		if track.MainArtist == "" && len(track.Artists) > 0 {
			track.MainArtist = track.Artists[0]
		}
		track.Album = strings.TrimSpace(track.Album)
		track.CoverURL = strings.TrimSpace(track.CoverURL)
		if !youtubeMusicVideoID.MatchString(track.VideoID) {
			return nil, 0, fmt.Errorf("a selected result has an invalid YouTube Music video ID")
		}
		if track.Title == "" || track.Artist == "" || len([]rune(track.Title)) > 300 || len([]rune(track.Artist)) > 300 {
			return nil, 0, fmt.Errorf("selected results must include a valid title and artist")
		}
		if track.DurationMS < 0 || track.DurationMS > 24*60*60*1000 {
			return nil, 0, fmt.Errorf("a selected result has an invalid duration")
		}
		if track.MainArtist == "" {
			track.MainArtist = track.Artist
		}
		if track.CoverURL != "" && !isAllowedSearchArtworkURL(track.CoverURL) {
			return nil, 0, fmt.Errorf("a selected result contains an unsupported artwork URL")
		}
		// Different video IDs may represent intentional alternate recordings
		// (live, remix, radio edit, etc.). Only collapse the exact same source ID.
		if seenIDs[track.VideoID] {
			duplicates++
			continue
		}
		seenIDs[track.VideoID] = true
		result = append(result, track)
	}
	return result, duplicates, nil
}

func isAllowedSearchArtworkURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "googleusercontent.com" || strings.HasSuffix(host, ".googleusercontent.com") ||
		host == "ggpht.com" || strings.HasSuffix(host, ".ggpht.com") ||
		host == "ytimg.com" || strings.HasSuffix(host, ".ytimg.com")
}
