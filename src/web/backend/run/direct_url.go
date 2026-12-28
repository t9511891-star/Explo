package run

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

type directURLMetadata struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Artist   string   `json:"artist"`
	Artists  []string `json:"artists"`
	Album    string   `json:"album"`
	Duration float64  `json:"duration"`
	Thumbnail string  `json:"thumbnail"`
	Uploader string   `json:"uploader"`
	Channel  string   `json:"channel"`
}

// youtubeVideoIDFromURL accepts individual YouTube and YouTube Music videos
// only. Playlist URLs and arbitrary hosts are deliberately rejected.
func youtubeVideoIDFromURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", fmt.Errorf("enter a valid HTTPS YouTube or YouTube Music video link")
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be", "www.youtu.be":
	default:
		return "", fmt.Errorf("only YouTube and YouTube Music video links are supported")
	}

	var id string
	if host == "youtu.be" || host == "www.youtu.be" {
		id = strings.Trim(strings.TrimSpace(u.Path), "/")
	} else if u.Path == "/watch" {
		id = u.Query().Get("v")
	} else {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") {
			id = parts[1]
		}
	}
	if !youtubeMusicVideoID.MatchString(id) {
		return "", fmt.Errorf("the link must identify one valid YouTube video, not a playlist or channel")
	}
	return id, nil
}

func (mr *ManualRun) HandleDownloadFromURL(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	var input struct {
		URL string `json:"url"`
		FullTitleOverride string `json:"fullTitleOverride,omitempty"`
		MetadataOverrides map[string]string `json:"metadataOverrides,omitempty"`
		CoverURL string `json:"coverUrl,omitempty"`
		ConfirmPotentialMatches bool `json:"confirmPotentialMatches,omitempty"`
		AllowCoverDownloads bool `json:"allowCoverDownloads,omitempty"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid URL download request", http.StatusBadRequest)
		return
	}
	input.URL = strings.TrimSpace(input.URL)
	input.FullTitleOverride = strings.TrimSpace(input.FullTitleOverride)
	if input.CoverURL != "" && !isAllowedSearchArtworkURL(input.CoverURL) { http.Error(w, "unsupported artwork URL", http.StatusBadRequest); return }
	if err := validateFullTitleOverride(input.FullTitleOverride); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := validateDirectURLMetadata(input.MetadataOverrides); err != nil { http.Error(w, err.Error(), http.StatusBadRequest); return }
	videoID, err := youtubeVideoIDFromURL(input.URL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Extract metadata from the pasted URL itself. --no-playlist prevents
	// playlist expansion; the returned ID must match the validated URL ID.
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	// Match the tenant-isolated environment used by the existing search
	// endpoint; never inherit the web server's full environment in tenant mode.
	env := buildRunEnv(mr.cfg)
	args := []string{"--ignore-config", "--dump-single-json", "--skip-download", "--no-playlist", "--no-warnings"}
	// Reuse the user's configured cookies only when the file is a regular,
	// non-symlink file and (in tenant mode) remains inside that user's data root.
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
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
	args = append(args, input.URL)
	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	cmd.Env = env
	output, err := cmd.Output()
	if err != nil {
		http.Error(w, "could not read metadata from that YouTube video; check that the link is accessible and try again", http.StatusBadGateway)
		return
	}
	var metadata directURLMetadata
	if err := json.Unmarshal(output, &metadata); err != nil || metadata.ID != videoID {
		http.Error(w, "YouTube returned invalid or mismatched video metadata", http.StatusBadGateway)
		return
	}
	title := strings.TrimSpace(metadata.Title)
	artists := normalizeArtistNames(metadata.Artists)
	artist := strings.TrimSpace(metadata.Artist)
	if artist == "" && len(artists) > 0 {
		artist = strings.Join(artists, " & ")
	}
	if artist == "" {
		artist = strings.TrimSpace(metadata.Uploader)
	}
	if artist == "" {
		artist = strings.TrimSpace(metadata.Channel)
	}
	mainArtist := artist
	if len(artists) > 0 {
		mainArtist = artists[0]
	}
	if len(artists) == 0 && artist != "" {
		artists = []string{artist}
	}
	if title == "" || artist == "" {
		http.Error(w, "the linked video does not provide a usable title and artist/channel; use a track with complete video metadata", http.StatusBadRequest)
		return
	}
	durationMS := 0
	if metadata.Duration > 0 && metadata.Duration <= 24*60*60 {
		durationMS = int(metadata.Duration * 1000)
	}

	track := SearchTrackResult{
		VideoID: videoID,
		Title: title,
		Artist: artist,
		MainArtist: mainArtist,
		Artists: artists,
		Album: strings.TrimSpace(metadata.Album),
		DurationMS: durationMS,
		CoverURL: strings.TrimSpace(metadata.Thumbnail),
		FullTitleOverride: input.FullTitleOverride,
		MetadataOverrides: input.MetadataOverrides,
	}
	if strings.TrimSpace(input.CoverURL) != "" { track.CoverURL = strings.TrimSpace(input.CoverURL) }
	body, err := json.Marshal(struct {
		Tracks []SearchTrackResult `json:"tracks"`
		ConfirmPotentialMatches bool `json:"confirmPotentialMatches,omitempty"`
		AllowCoverDownloads bool `json:"allowCoverDownloads,omitempty"`
	}{Tracks: []SearchTrackResult{track}, ConfirmPotentialMatches: input.ConfirmPotentialMatches, AllowCoverDownloads: input.AllowCoverDownloads})
	if err != nil {
		http.Error(w, "could not prepare the direct video download", http.StatusInternalServerError)
		return
	}

	// Reuse the reviewed-search queue so direct URLs receive the same private
	// queue handling, tenant duplicate checks, run lock and managed download path.
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	mr.HandleDownloadSearchedTracks(w, r)
}

