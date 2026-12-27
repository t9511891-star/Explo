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
	"strconv"
	"time"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"
)

var youtubeMusicVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

type SearchTrackResult struct {
	VideoID   string `json:"videoId"`
	Title     string `json:"title"`
	Artist    string `json:"artist"`
	MainArtist string `json:"mainArtist"`
	Artists []string `json:"artists,omitempty"`
	Album     string `json:"album"`
	AlbumID string `json:"albumId,omitempty"`
	Year string `json:"year,omitempty"`
	IsExplicit bool `json:"isExplicit"`
	DurationMS int `json:"durationMs"`
	CoverURL  string `json:"coverUrl"`
	TitleRomanized string `json:"titleRomanized,omitempty"`
	ArtistRomanized string `json:"artistRomanized,omitempty"`
	CoverPath string `json:"coverPath,omitempty"`
	TitleSuffix string `json:"titleSuffix,omitempty"`
	TitleSuffixType string `json:"titleSuffixType,omitempty"`
	TitleSuffixApproved bool `json:"titleSuffixApproved,omitempty"`
	ArtistSuffix string `json:"artistSuffix,omitempty"`
	ArtistSuffixType string `json:"artistSuffixType,omitempty"`
	ArtistSuffixApproved bool `json:"artistSuffixApproved,omitempty"`
	MusicBrainzTrackID string `json:"musicBrainzTrackId,omitempty"`
	ResultType string `json:"resultType,omitempty"`
	FullTitleOverride string `json:"fullTitleOverride,omitempty"`
	FilenameOverride string `json:"filenameOverride,omitempty"`
	MetadataOverrides map[string]string `json:"metadataOverrides,omitempty"`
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
				if track.MainArtist != "" { track.Artists = []string{track.MainArtist} } else if track.Artist != "" { track.Artists = []string{track.Artist} }
			}
			if track.MainArtist == "" && len(track.Artists) > 0 { track.MainArtist = track.Artists[0] }
			if track.Artist == "" && len(track.Artists) > 0 { track.Artist = strings.Join(track.Artists, " & ") }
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
func normalizeCoverMatchText(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func isCoverPotentialMatch(selectedTitle, selectedArtist, existingTitle, existingArtist string) bool {
	selectedTitle = normalizeCoverMatchText(selectedTitle)
	existingTitle = normalizeCoverMatchText(existingTitle)
	selectedArtist = normalizeCoverMatchText(selectedArtist)
	existingArtist = normalizeCoverMatchText(existingArtist)
	return selectedTitle != "" && selectedTitle == existingTitle && selectedArtist != "" && existingArtist != "" && selectedArtist != existingArtist
}

func (mr *ManualRun) HandleDownloadSearchedTracks(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var body struct {
		Tracks []SearchTrackResult `json:"tracks"`
		ConfirmPotentialMatches bool `json:"confirmPotentialMatches"`
		AllowCoverDownloads bool `json:"allowCoverDownloads"`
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

	// Tenant users receive a non-destructive warning before queuing a result
	// that resembles something already indexed in their private library.
	if mr.cfg.MusicRoot != "" {
		env, err := tenant.FromContext(r.Context())
		if err != nil {
			http.Error(w, "tenant music catalogue is unavailable", http.StatusServiceUnavailable)
			return
		}
		selected := make([]catalog.SimilarTrackQuery, 0, len(tracks))
		for _, track := range tracks {
			// Duplicate checks use the source metadata, not the output filename/tag
			// override, so changing a title cannot hide an existing library match.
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
		coverMatchFound := false
		for _, candidate := range potentialMatches {
			if isCoverPotentialMatch(candidate.SelectedTitle,candidate.SelectedArtist,candidate.ExistingTitle,candidate.ExistingArtist) {
				coverMatchFound = true
				break
			}
		}
		if coverMatchFound && !body.AllowCoverDownloads {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "a possible cover of a song already in your library was found; enable Allow Cover Downloads and confirm explicitly", "potentialMatches": potentialMatches, "requiresCoverDownloadOverride": true})
			return
		}
		if coverMatchFound && !body.ConfirmPotentialMatches {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "confirm that you want to download a cover of the existing song", "potentialMatches": potentialMatches, "requiresCoverDownloadOverride": true})
			return
		}
		if len(potentialMatches) > 0 && !body.ConfirmPotentialMatches {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "potentially similar tracks already exist in your library", "potentialMatches": potentialMatches})
			return
		}
	}

	dataRoot, err := filepath.Abs(filepath.Clean(mr.cfg.WebDataDir))
	if err != nil {
		http.Error(w, "private data directory is unavailable", http.StatusServiceUnavailable)
		return
	}
	resolvedRoot, err := filepath.EvalSymlinks(dataRoot)
	if err != nil || resolvedRoot != dataRoot {
		http.Error(w, "private data directory must be canonical", http.StatusForbidden)
		return
	}
	cacheDir := filepath.Join(dataRoot, "cache")
	if err := os.Mkdir(cacheDir, 0700); err != nil && !os.IsExist(err) {
		http.Error(w, "could not prepare the private download queue", http.StatusInternalServerError)
		return
	}
	cacheInfo, statErr := os.Lstat(cacheDir)
	resolvedCache, resolveErr := filepath.EvalSymlinks(cacheDir)
	if statErr != nil || !cacheInfo.IsDir() || cacheInfo.Mode()&os.ModeSymlink != 0 || resolveErr != nil || resolvedCache != cacheDir {
		http.Error(w, "private download cache must not contain symlinks", http.StatusForbidden)
		return
	}
	if err := os.Chmod(cacheDir, 0700); err != nil {
		http.Error(w, "could not secure the private download queue", http.StatusInternalServerError)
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
		Artist     string `json:"artist"`
		MainArtist string `json:"mainArtist"`
		Artists []string `json:"artists,omitempty"`
		Release    string `json:"release"`
		CoverURL   string `json:"coverUrl"`
		CoverPath string `json:"coverPath,omitempty"`
		TitleRomanized string `json:"titleRomanized,omitempty"`
		ArtistRomanized string `json:"artistRomanized,omitempty"`
		YoutubeID  string `json:"youtubeId"`
		DurationMS int    `json:"durationMs"`
		StrictMatch bool `json:"strictMatch"`
		TitleSuffix string `json:"titleSuffix,omitempty"`
		FullTitleOverride string `json:"fullTitleOverride,omitempty"`
		FilenameOverride string `json:"filenameOverride,omitempty"`
		MetadataOverrides map[string]string `json:"metadataOverrides,omitempty"`
		TitleSuffixType string `json:"titleSuffixType,omitempty"`
		TitleSuffixApproved bool `json:"titleSuffixApproved,omitempty"`
		ArtistSuffix string `json:"artistSuffix,omitempty"`
		ArtistSuffixType string `json:"artistSuffixType,omitempty"`
		ArtistSuffixApproved bool `json:"artistSuffixApproved,omitempty"`
		MusicBrainzTrackID string `json:"musicBrainzTrackId,omitempty"`
	}
	cache := struct {
		Tracks []cachedTrack `json:"tracks"`
	}{Tracks: make([]cachedTrack, 0, len(tracks))}
	for _, track := range tracks {
		if err := validateUploadedCoverPath(mr.cfg.WebDataDir, track.CoverPath); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		cache.Tracks = append(cache.Tracks, cachedTrack{
			Title: track.Title, Artist: track.Artist, MainArtist: track.MainArtist, Artists: track.Artists,
			Release: track.Album, CoverURL: track.CoverURL, CoverPath: track.CoverPath,
			TitleRomanized: track.TitleRomanized, ArtistRomanized: track.ArtistRomanized,
			YoutubeID: track.VideoID, DurationMS: track.DurationMS, StrictMatch: true,
			TitleSuffix: track.TitleSuffix, FullTitleOverride: track.FullTitleOverride, FilenameOverride: track.FilenameOverride, MetadataOverrides: track.MetadataOverrides, TitleSuffixType: track.TitleSuffixType, TitleSuffixApproved: track.TitleSuffixApproved,
			ArtistSuffix: track.ArtistSuffix, ArtistSuffixType: track.ArtistSuffixType, ArtistSuffixApproved: track.ArtistSuffixApproved,
			MusicBrainzTrackID: track.MusicBrainzTrackID,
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

var directURLMetadataFields = map[string]bool{
	"title": true, "artist": true, "artist_credit": true, "album_artist_credit": true, "album": true, "album_artist": true,
	"date": true, "original_date": true, "genre": true, "language": true, "isrc": true, "release_country": true,
	"musicbrainz_track_id": true, "musicbrainz_album_id": true, "musicbrainz_artist_id": true,
	"musicbrainz_album_artist_id": true, "musicbrainz_release_group_id": true, "musicbrainz_release_track_id": true,
	"artist_sort": true, "album_artist_sort": true, "track": true, "track_total": true,
	"disc": true, "disc_total": true, "media": true, "release_type": true, "release_status": true,
	"composer": true, "performer": true, "conductor": true, "lyricist": true, "arranger": true,
	"remixer": true, "producer": true, "engineer": true, "writer": true, "orchestra": true,
	"ensemble": true, "soloist": true, "comment": true, "original_title": true,
	"title_romanized": true, "title_translated": true, "title_alternative": true,
	"original_artist": true, "artist_romanized": true, "artist_translated": true, "artist_alternative": true,
}

func validateDirectURLMetadata(metadata map[string]string) error {
	if len(metadata) > len(directURLMetadataFields) { return fmt.Errorf("too many metadata fields") }
	for field, value := range metadata {
		field = strings.ToLower(strings.TrimSpace(field))
		if !directURLMetadataFields[field] { return fmt.Errorf("unsupported metadata field: %s", field) }
		if len([]rune(value)) > 300 || strings.ContainsAny(value, "\x00\r\n") { return fmt.Errorf("invalid value for metadata field %s", field) }
		if value != "" && (field == "track" || field == "track_total" || field == "disc" || field == "disc_total") {
			number, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || number < 1 || number > 9999 { return fmt.Errorf("invalid numeric value for metadata field %s", field) }
		}
		if value != "" && strings.HasPrefix(field, "musicbrainz_") && !musicBrainzID.MatchString(value) {
			return fmt.Errorf("invalid value for metadata field %s: expected a MusicBrainz UUID", field)
		}
	}
	return nil
}

var musicBrainzID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validateReadableSuffix(value, kind string) error {
	value = strings.TrimSpace(value)
	if len([]rune(value)) > 300 || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("text must be 300 characters or fewer and contain no control line breaks")
	}
	if kind != "" && kind != "romanized" && kind != "romanised" && kind != "translated" && kind != "manual" {
		return fmt.Errorf("unsupported alternative type")
	}
	if value == "" && kind != "" { return fmt.Errorf("alternative type requires text") }
	return nil
}

func validateFilenameOverride(value string) error {
	value = strings.TrimSpace(value)
	if value == "" { return nil }
	if len([]rune(value)) > 180 || value == "." || value == ".." || strings.Contains(value, "..") || strings.ContainsAny(value, "/\\\\\x00\r\n") {
		return fmt.Errorf("filename override must be a safe basename of 180 characters or fewer, without an extension or path separators")
	}
	if filepath.Base(value) != value || filepath.Ext(value) != "" {
		return fmt.Errorf("filename override must be a filename without an extension")
	}
	return nil
}

func validateFullTitleOverride(value string) error {
	value = strings.TrimSpace(value)
	if len([]rune(value)) > 300 || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("full title override must be 300 characters or fewer and contain no control line breaks")
	}
	return nil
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
		track.Album = strings.TrimSpace(track.Album)
		track.CoverURL = strings.TrimSpace(track.CoverURL)
		track.FullTitleOverride = strings.TrimSpace(track.FullTitleOverride)
		track.FilenameOverride = strings.TrimSpace(track.FilenameOverride)
		if !youtubeMusicVideoID.MatchString(track.VideoID) {
			return nil, 0, fmt.Errorf("a selected result has an invalid YouTube Music video ID")
		}
		if track.Title == "" || track.Artist == "" || len([]rune(track.Title)) > 300 || len([]rune(track.Artist)) > 300 {
			return nil, 0, fmt.Errorf("selected results must include a valid title and artist")
		}
		if track.DurationMS < 0 || track.DurationMS > 24*60*60*1000 {
			return nil, 0, fmt.Errorf("a selected result has an invalid duration")
		}
		if err := validateReadableSuffix(track.TitleSuffix, track.TitleSuffixType); err != nil { return nil, 0, fmt.Errorf("invalid title alternative: %w", err) }
		if err := validateFullTitleOverride(track.FullTitleOverride); err != nil { return nil, 0, err }
		if err := validateFilenameOverride(track.FilenameOverride); err != nil { return nil, 0, err }
		if err := validateReadableSuffix(track.ArtistSuffix, track.ArtistSuffixType); err != nil { return nil, 0, fmt.Errorf("invalid artist alternative: %w", err) }
		if strings.TrimSpace(track.TitleSuffix) != "" && !track.TitleSuffixApproved { return nil, 0, fmt.Errorf("title alternative must be explicitly approved before download") }
		if strings.TrimSpace(track.ArtistSuffix) != "" && !track.ArtistSuffixApproved { return nil, 0, fmt.Errorf("artist alternative must be explicitly approved before download") }
		if track.TitleSuffixApproved && strings.TrimSpace(track.TitleSuffix) == "" { return nil, 0, fmt.Errorf("approved title alternative is empty") }
		if track.ArtistSuffixApproved && strings.TrimSpace(track.ArtistSuffix) == "" { return nil, 0, fmt.Errorf("approved artist alternative is empty") }
		if track.MusicBrainzTrackID != "" && !musicBrainzID.MatchString(track.MusicBrainzTrackID) {
			return nil, 0, fmt.Errorf("a selected result has an invalid MusicBrainz recording ID")
		}
		track.Artists = normalizeArtistNames(track.Artists)
		if len(track.Artists) == 0 { if track.MainArtist != "" { track.Artists = []string{track.MainArtist} } else if track.Artist != "" { track.Artists = []string{track.Artist} } }
		if track.MainArtist == "" && len(track.Artists) > 0 { track.MainArtist = track.Artists[0] }
		if track.Artist == "" && len(track.Artists) > 0 { track.Artist = strings.Join(track.Artists, " & ") }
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
		host == "ytimg.com" || strings.HasSuffix(host, ".ytimg.com") ||
		host == "coverartarchive.org" || strings.HasSuffix(host, ".coverartarchive.org")
}


func normalizeArtistNames(input []string) []string {
	seen := make(map[string]struct{}, len(input))
	artists := make([]string, 0, len(input))
	for _, artist := range input {
		artist = strings.TrimSpace(artist)
		if artist == "" { continue }
		key := strings.ToLower(artist)
		if _, exists := seen[key]; exists { continue }
		seen[key] = struct{}{}
		artists = append(artists, artist)
	}
	return artists
}
