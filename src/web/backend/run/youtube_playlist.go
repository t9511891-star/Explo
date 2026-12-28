package run

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"
)

type youtubePlaylistEntry struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Track     string   `json:"track"`
	Artist    string   `json:"artist"`
	Artists   []string `json:"artists"`
	Album     string   `json:"album"`
	Duration  float64  `json:"duration"`
	Thumbnail string   `json:"thumbnail"`
	Uploader  string   `json:"uploader"`
	Channel   string   `json:"channel"`
	Creator   string   `json:"creator"`
}

type youtubePlaylistDocument struct {
	ID      string                 `json:"id"`
	Title   string                 `json:"title"`
	Entries []youtubePlaylistEntry `json:"entries"`
}

type youtubePlaylistTrack struct {
	SearchTrackResult
	FullTitle string `json:"-"`
	AlreadyDownloaded       bool   `json:"alreadyDownloaded"`
	MetadataComplete        bool   `json:"metadataComplete"`
	PotentialMatch          bool   `json:"potentialMatch"`
	PotentialMatchTitle     string `json:"potentialMatchTitle,omitempty"`
	PotentialMatchArtist    string `json:"potentialMatchArtist,omitempty"`
	PotentialMatchPath      string `json:"potentialMatchPath,omitempty"`
	PotentialMatchConfidence string `json:"potentialMatchConfidence,omitempty"`
}

type youtubePlaylistPreview struct {
	PlaylistID string                 `json:"playlistId"`
	Title      string                 `json:"title"`
	Tracks     []youtubePlaylistTrack `json:"tracks"`
}

func youtubePlaylistIDFromURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", fmt.Errorf("enter a valid HTTPS YouTube Music playlist link")
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
	default:
		return "", fmt.Errorf("only YouTube and YouTube Music playlist links are supported")
	}
	if u.Path != "/playlist" && u.Path != "/watch" {
		return "", fmt.Errorf("the link must point to a YouTube playlist")
	}
	id := strings.TrimSpace(u.Query().Get("list"))
	if id == "" || len(id) > 256 || strings.ContainsAny(id, "/\\\\\x00\r\n") {
		return "", fmt.Errorf("the link does not contain a valid YouTube playlist ID")
	}
	return id, nil
}

func (mr *ManualRun) readYouTubePlaylist(ctx context.Context, raw string) (youtubePlaylistPreview, error) {
	playlistID, err := youtubePlaylistIDFromURL(raw)
	if err != nil {
		return youtubePlaylistPreview{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	env := buildRunEnv(mr.cfg)
	args := []string{"--ignore-config", "--flat-playlist", "--dump-single-json", "--skip-download", "--no-warnings", "--no-call-home"}
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if !ok || key != "COOKIES_PATH" || value == "" {
			continue
		}
		info, statErr := os.Lstat(value)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if mr.cfg.MusicRoot != "" && !tenantPathWithin(mr.cfg.WebDataDir, value) {
			continue
		}
		args = append(args, "--cookies", value)
		break
	}
	args = append(args, raw)
	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	cmd.Env = env
	var stderr strings.Builder
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return youtubePlaylistPreview{}, fmt.Errorf("could not read the YouTube Music playlist; check that it is accessible and try again")
	}
	if len(output) > 16<<20 {
		return youtubePlaylistPreview{}, fmt.Errorf("the playlist metadata response is too large to process safely")
	}
	var document youtubePlaylistDocument
	if err := json.Unmarshal(output, &document); err != nil || document.ID != playlistID {
		return youtubePlaylistPreview{}, fmt.Errorf("YouTube returned invalid or mismatched playlist metadata")
	}
	if len(document.Entries) == 0 {
		return youtubePlaylistPreview{}, fmt.Errorf("the playlist is empty or its tracks are unavailable")
	}
	if len(document.Entries) > 1000 {
		return youtubePlaylistPreview{}, fmt.Errorf("this playlist contains more than 1000 entries; narrow the playlist before importing it")
	}

	preview := youtubePlaylistPreview{PlaylistID: playlistID, Title: strings.TrimSpace(document.Title), Tracks: make([]youtubePlaylistTrack, 0, len(document.Entries))}
	queries := make([]catalog.SimilarTrackQuery, 0, len(document.Entries))
	for _, entry := range document.Entries {
		title := strings.TrimSpace(entry.Track)
		if title == "" {
			title = strings.TrimSpace(entry.Title)
		}
		artists := normalizeArtistNames(entry.Artists)
		artist := strings.TrimSpace(entry.Artist)
		if artist == "" && len(artists) > 0 {
			artist = strings.Join(artists, " & ")
		}
		if artist == "" {
			artist = strings.TrimSpace(entry.Uploader)
		}
		if artist == "" {
			artist = strings.TrimSpace(entry.Channel)
		}
		if artist == "" {
			artist = strings.TrimSpace(entry.Creator)
		}
		if len(artists) == 0 && artist != "" {
			artists = []string{artist}
		}
		mainArtist := artist
		if len(artists) > 0 {
			mainArtist = artists[0]
		}
		durationMS := 0
		if entry.Duration > 0 && entry.Duration <= 24*60*60 {
			durationMS = int(entry.Duration * 1000)
		}
		videoID := strings.TrimSpace(entry.ID)
		if !youtubeMusicVideoID.MatchString(videoID) {
			videoID = ""
		}
			track := youtubePlaylistTrack{
			FullTitle: strings.TrimSpace(entry.Title),
			SearchTrackResult: SearchTrackResult{
				VideoID: videoID, Title: title, Artist: artist, MainArtist: mainArtist,
				Artists: artists, Album: strings.TrimSpace(entry.Album), DurationMS: durationMS,
				CoverURL: strings.TrimSpace(entry.Thumbnail),
			},
			MetadataComplete: title != "" && artist != "" && videoID != "",
		}
		preview.Tracks = append(preview.Tracks, track)
		if track.MetadataComplete {
			queries = append(queries, catalog.SimilarTrackQuery{Title: title, AlternateTitles: playlistAlternateTitles(title, track.FullTitle), Artist: artist, MainArtist: mainArtist, Artists: artists, Album: track.Album, DurationMS: int64(durationMS)})
		}
	}

	if mr.cfg.MusicRoot != "" && len(queries) > 0 {
		env, err := tenantEnvironmentFromContext(ctx)
		if err != nil {
			return youtubePlaylistPreview{}, fmt.Errorf("tenant music catalogue is unavailable")
		}
		exact, matchErr := catalog.FindExactTrackMatches(ctx, env.ReadOnlyDB, queries)
		if matchErr != nil {
			return youtubePlaylistPreview{}, fmt.Errorf("could not check the existing music library for playlist duplicates")
		}
		unmatched := make([]catalog.SimilarTrackQuery, 0, len(queries))
		for i := range preview.Tracks {
			track := &preview.Tracks[i]
			track.AlreadyDownloaded = exact[playlistTrackKey(track.Title, track.Artist)]
			if !track.AlreadyDownloaded && track.MetadataComplete {
				unmatched = append(unmatched, catalog.SimilarTrackQuery{
					Title: track.Title, AlternateTitles: playlistAlternateTitles(track.Title, track.FullTitle), Artist: track.Artist, MainArtist: track.MainArtist,
					Artists: track.Artists, Album: track.Album, DurationMS: int64(track.DurationMS),
				})
			}
		}
		// Playlist titles often include uploader/artist prefixes, MV labels,
		// punctuation, or a version suffix that differs from the local tag.
		// Reuse the catalogue's ranked similarity matcher for those cases.
		// High-confidence matches are skipped automatically only when version
		// markers agree; weaker or version-conflicting candidates stay selectable
		// and are surfaced to the user instead of silently suppressing a download.
		if len(unmatched) > 0 {
			potential, potentialErr := catalog.FindPotentialMatches(ctx, env.ReadOnlyDB, unmatched)
			if potentialErr != nil {
				return youtubePlaylistPreview{}, fmt.Errorf("could not compare playlist tracks with similar titles in your library")
			}
			for _, candidate := range potential {
				key := playlistTrackKey(candidate.SelectedTitle, candidate.SelectedArtist)
				for i := range preview.Tracks {
					track := &preview.Tracks[i]
					if playlistTrackKey(track.Title, track.Artist) != key || track.AlreadyDownloaded {
						continue
					}
					if isCoverPotentialMatch(candidate.SelectedTitle,candidate.SelectedArtist,candidate.ExistingTitle,candidate.ExistingArtist) {
						track.AlreadyDownloaded = false
						track.PotentialMatch = true
						track.PotentialMatchTitle = candidate.ExistingTitle
						track.PotentialMatchArtist = candidate.ExistingArtist
						track.PotentialMatchPath = candidate.ExistingRelativePath
						track.PotentialMatchConfidence = candidate.Confidence
						continue
					}
					if playlistCandidateIsAutomaticDuplicate(candidate, track.Title, candidate.ExistingTitle) {
						track.AlreadyDownloaded = true
						track.PotentialMatch = false
						track.PotentialMatchTitle = candidate.ExistingTitle
						track.PotentialMatchArtist = candidate.ExistingArtist
						track.PotentialMatchPath = candidate.ExistingRelativePath
						track.PotentialMatchConfidence = candidate.Confidence
						continue
					}
					if !track.PotentialMatch {
						track.PotentialMatch = true
						track.PotentialMatchTitle = candidate.ExistingTitle
						track.PotentialMatchArtist = candidate.ExistingArtist
						track.PotentialMatchPath = candidate.ExistingRelativePath
						track.PotentialMatchConfidence = candidate.Confidence
					}
				}
			}
		}
	}
	return preview, nil
}


func playlistCandidateIsAutomaticDuplicate(candidate catalog.PotentialTrackMatch, selectedTitle, existingTitle string) bool {
	return candidate.Confidence == "High" && (!candidate.MatchedByAlternateTitle || (candidate.MatchedByKanaRomanization && candidate.MatchedByStrongArtist)) &&
		playlistVersionMarkersCompatible(selectedTitle, existingTitle)
}

func playlistAlternateTitles(trackTitle, fullTitle string) []string {
	fullTitle = strings.TrimSpace(fullTitle)
	if fullTitle == "" || strings.EqualFold(fullTitle, strings.TrimSpace(trackTitle)) {
		return nil
	}
	return []string{fullTitle}
}

func playlistVersionMarkersCompatible(selectedTitle, existingTitle string) bool {
	markers := []string{"live", "remix", "acoustic", "instrumental", "karaoke", "cover", "sped up", "slowed", "nightcore", "radio edit", "extended", "demo", "remaster", "re-recorded", "re recorded"}
	selected := strings.ToLower(selectedTitle)
	existing := strings.ToLower(existingTitle)
	for _, marker := range markers {
		if strings.Contains(selected, marker) != strings.Contains(existing, marker) {
			return false
		}
	}
	return true
}

func playlistTrackKey(title, artist string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(title)), " ")) + "\x00" +
		strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(artist)), " "))
}

func tenantEnvironmentFromContext(ctx context.Context) (tenant.Environment, error) {
	return tenant.FromContext(ctx)
}

func (mr *ManualRun) HandlePreviewYouTubePlaylist(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	var input struct {
		URL string `json:"url"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid playlist preview request", http.StatusBadRequest)
		return
	}
	preview, err := mr.readYouTubePlaylist(r.Context(), strings.TrimSpace(input.URL))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(preview)
}

func (mr *ManualRun) HandleDownloadYouTubePlaylist(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	var input struct {
		URL string `json:"url"`
		VideoIDs []string `json:"videoIds"`
		ConfirmPotentialMatches bool `json:"confirmPotentialMatches,omitempty"`
		AllowCoverDownloads bool `json:"allowCoverDownloads,omitempty"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || len(input.VideoIDs) == 0 || len(input.VideoIDs) > 100 {
		http.Error(w, "select between 1 and 100 playlist tracks", http.StatusBadRequest)
		return
	}
	selected := make(map[string]bool, len(input.VideoIDs))
	for _, id := range input.VideoIDs {
		id = strings.TrimSpace(id)
		if !youtubeMusicVideoID.MatchString(id) || selected[id] {
			http.Error(w, "playlist selection contains an invalid or duplicate video ID", http.StatusBadRequest)
			return
		}
		selected[id] = true
	}
	preview, err := mr.readYouTubePlaylist(r.Context(), strings.TrimSpace(input.URL))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	tracks := make([]SearchTrackResult, 0, len(selected))
	skippedAlreadyDownloaded := 0
	found := make(map[string]bool, len(selected))
	for _, entry := range preview.Tracks {
		if !selected[entry.VideoID] {
			continue
		}
		found[entry.VideoID] = true
		if entry.AlreadyDownloaded {
			skippedAlreadyDownloaded++
			continue
		}
		if !entry.MetadataComplete {
			http.Error(w, "a selected playlist entry is missing a usable video ID, title or artist; deselect it or correct the playlist metadata", http.StatusBadRequest)
			return
		}
		tracks = append(tracks, entry.SearchTrackResult)
	}
	if len(found) != len(selected) {
		http.Error(w, "the playlist changed after it was loaded; load it again before downloading", http.StatusConflict)
		return
	}
	if len(tracks) == 0 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "skipped", "selected": 0, "already_downloaded_skipped": skippedAlreadyDownloaded})
		return
	}
	body, err := json.Marshal(struct {
		Tracks []SearchTrackResult `json:"tracks"`
		ConfirmPotentialMatches bool `json:"confirmPotentialMatches"`
		AllowCoverDownloads bool `json:"allowCoverDownloads"`
	}{Tracks: tracks, ConfirmPotentialMatches: input.ConfirmPotentialMatches, AllowCoverDownloads: input.AllowCoverDownloads})
	if err != nil {
		http.Error(w, "could not prepare selected playlist tracks", http.StatusInternalServerError)
		return
	}
	recorder := httptest.NewRecorder()
	request := r.Clone(r.Context())
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	mr.HandleDownloadSearchedTracks(recorder, request)
	var payload map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err == nil {
		payload["already_downloaded_skipped"] = skippedAlreadyDownloaded
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(recorder.Code)
		_ = json.NewEncoder(w).Encode(payload)
		return
	}
	w.WriteHeader(recorder.Code)
	_, _ = w.Write(recorder.Body.Bytes())
}
