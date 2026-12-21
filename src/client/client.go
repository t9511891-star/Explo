package client

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"
	"strings"

	"explo/src/config"
	"explo/src/models"
	"explo/src/util"
)

type SearchResult struct {
	ID string
	Title string
	Album string
	Artist string
	Artists []string
	Path string
	Duration int // seconds
	MBID string
	CoverArt string
	Score int
}

// filterSearchResultsToTenantRoot prevents a tenant from treating another
// user's Navidrome/Emby/Jellyfin/Plex library entry as one of its own tracks.
// Media-server APIs may return absolute paths or paths relative to either the
// shared music root or the tenant root; only existing files resolving beneath
// this tenant's allocated root are eligible matches.
func filterSearchResultsToTenantRoot(results []SearchResult, musicRoot string) []SearchResult {
	if strings.TrimSpace(musicRoot) == "" {
		return results
	}
	root, err := filepath.Abs(musicRoot)
	if err != nil {
		return nil
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	filtered := make([]SearchResult, 0, len(results))
	for _, result := range results {
		rawPath := strings.TrimSpace(result.Path)
		if rawPath == "" {
			continue
		}
		candidates := []string{rawPath}
		if !filepath.IsAbs(rawPath) {
			candidates = []string{
				filepath.Join(root, rawPath),
				filepath.Join(filepath.Dir(root), rawPath),
			}
		}
		// Subsonic servers often report paths relative to their own music mount,
		// which may have a different container mount point from Explo. Tenant
		// directories always contain curated/ and non-curated/ at their root, so
		// map that unique user-folder segment back into Explo's allocated root.
		parts := strings.Split(filepath.Clean(rawPath), string(filepath.Separator))
		tenantFolder := filepath.Base(root)
		for i := 0; i+1 < len(parts); i++ {
			if parts[i] == tenantFolder && (parts[i+1] == "curated" || parts[i+1] == "non-curated") {
				candidates = append(candidates, filepath.Join(root, filepath.Join(parts[i+1:]...)))
			}
		}
		for _, candidate := range candidates {
			resolved, resolveErr := filepath.EvalSymlinks(candidate)
			if resolveErr != nil {
				continue
			}
			relative, relErr := filepath.Rel(root, resolved)
			if relErr != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				continue
			}
			info, statErr := os.Stat(resolved)
			if statErr == nil && info.Mode().IsRegular() && info.Size() > 0 {
				filtered = append(filtered, result)
				break
			}
		}
	}
	return filtered
}

// filterSearchResultsForClient applies the tenant boundary before a media-server
// result can mark a track as already present. Legacy single-user deployments
// retain their previous unscoped behaviour; tenant mode fails closed if its
// allocated music root is missing or invalid.
func filterSearchResultsForClient(results []SearchResult, cfg config.ClientConfig) []SearchResult {
	if cfg.TenantMode && strings.TrimSpace(cfg.MusicRoot) == "" {
		slog.Error("tenant library lookup refused because EXPLO_MUSIC_ROOT is empty")
		return nil
	}
	return filterSearchResultsToTenantRoot(results, cfg.MusicRoot)
}

// canonicalDirectoryWithinRoot resolves both directories and verifies that the
// candidate is the tenant root or one of its descendants. It is used by local
// library clients such as MPD, which do not receive media-server result paths.
func canonicalDirectoryWithinRoot(root, candidate string) (string, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(candidate) == "" {
		return "", fmt.Errorf("tenant music root and library directory are required")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil { return "", fmt.Errorf("resolve tenant music root: %w", err) }
	rootResolved, err := filepath.EvalSymlinks(rootAbs)
	if err != nil { return "", fmt.Errorf("resolve tenant music root: %w", err) }
	rootInfo, err := os.Stat(rootResolved)
	if err != nil || !rootInfo.IsDir() { return "", fmt.Errorf("tenant music root is not an accessible directory") }
	candidateAbs, err := filepath.Abs(candidate)
	if err != nil { return "", fmt.Errorf("resolve tenant library directory: %w", err) }
	candidateResolved, err := filepath.EvalSymlinks(candidateAbs)
	if err != nil { return "", fmt.Errorf("resolve tenant library directory: %w", err) }
	candidateInfo, err := os.Stat(candidateResolved)
	if err != nil || !candidateInfo.IsDir() { return "", fmt.Errorf("tenant library directory is not an accessible directory") }
	relative, err := filepath.Rel(rootResolved, candidateResolved)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("tenant library directory is outside the allocated music root")
	}
	return candidateResolved, nil
}

// normalized track data for matching
type NormalisedTrack struct {
	CleanTitle string
	MainArtist string
	Album string
	File string
	Duration int
	MBTrackID string
	MBReleaseTrackID string
}

// Client manages interactions with the selected music system
type Client struct {
	System string
	Cfg    *config.ClientConfig
	API    APIClient
}

type APIClient interface {
	GetLibrary() error
	GetAuth() error
	AddHeader() error
	AddLibrary() error
	SearchSongs([]*models.Track) error
	RefreshLibrary() error
	CheckRefreshState() bool
	CreatePlaylist([]*models.Track) error
	SearchPlaylist() error
	UpdatePlaylist() error
	DeletePlaylist() error
}

// uploadPlaylistArtwork POSTs raw image bytes to a music app's artwork endpoint.
// Plex, Jellyfin, and Emby all accept the same format — POST + Content-Type: image/jpeg + raw body.
// The only per-client difference is the URL path, which each caller builds before invoking.
func uploadPlaylistArtwork(hc *util.HttpClient, endpoint, localPath string, headers map[string]string) error {
	data, err := os.ReadFile(localPath)
	if err != nil {
		return fmt.Errorf("read artwork: %w", err)
	}
	req, err := http.NewRequest("POST", endpoint, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("build artwork upload request")
	}
	req.Header.Set("Content-Type", "image/jpeg")
	req.ContentLength = int64(len(data))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := hc.Client.Do(req)
	if err != nil {
		return fmt.Errorf("artwork upload request failed")
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			slog.Warn("artwork upload: response body close failed", "err", cerr.Error())
		}
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("upload artwork: status %d", resp.StatusCode)
	}
	return nil
}

// ArtworkUploader is an optional capability for clients that support setting
// playlist artwork. Use a type assertion: if u, ok := c.API.(client.ArtworkUploader); ok {...}.
type ArtworkUploader interface {
	SetPlaylistArtwork(localPath string) error
}

// NewClient initializes a client and sets up authentication
func NewClient(cfg *config.Config) (*Client, error) {
	c := &Client{
		System: cfg.System,
		Cfg:    &cfg.ClientCfg,
	}
	// Create http client with timeout
	httpClient := util.NewHttp(util.HttpClientConfig{
		Timeout: cfg.ClientCfg.HTTPTimeout,
	})

	switch c.System {

	case "emby":
		c.API = NewEmby(cfg.ClientCfg, httpClient)

	case "jellyfin":
		c.API = NewJellyfin(cfg.ClientCfg, httpClient)

	case "mpd":
		c.API = NewMPD(cfg.ClientCfg)

	case "plex":
		c.API = NewPlex(cfg.ClientCfg, httpClient)

	case "subsonic":
		c.API = NewSubsonic(cfg.ClientCfg, httpClient)

	default:
		return nil, fmt.Errorf("unknown system: %s. Use a supported system (emby, jellyfin, mpd, plex, or subsonic)", c.System)
	}

	if err := c.systemSetup(); err != nil { // Run setup automatically
		return nil, fmt.Errorf("setup failed: %w", err)
	}

	return c, nil
}

// TriggerRefresh Runs a trigger to refresh the users app music library
// Useful for one-shot operations
func TriggerRefresh(cfg *config.Config) error {
	c, err := NewClient(cfg)
	if err != nil {
		return fmt.Errorf("client setup: %w", err)
	}
	return c.API.RefreshLibrary()
}

// systemSetup checks needed credentials and initializes the selected system
func (c *Client) systemSetup() error {
	switch c.System {
	case "subsonic":
		if c.Cfg.Creds.User == "" || c.Cfg.Creds.Password == "" {
			return fmt.Errorf("Subsonic USER and PASSWORD are required")
		}
		return c.API.GetAuth()

	case "jellyfin":
		if c.Cfg.Creds.APIKey == "" && c.Cfg.AdminCreds.APIKey == "" {
			return fmt.Errorf("Jellyfin API_KEY or ADMIN_API_KEY is required")
		}
		if c.Cfg.Creds.User == "" {
			slog.Warn("It is recommended to set SYSTEM_USERNAME for Jellyfin")
		}
		if err := c.API.AddHeader(); err != nil {
			return err
		}
		return c.API.GetLibrary()

	case "mpd":
		if c.Cfg.PlaylistDir == "" {
			return fmt.Errorf("MPD PLAYLIST_DIR is required")
		}
		return nil

	case "plex":
		if (c.Cfg.Creds.User == "" || c.Cfg.Creds.Password == "") && c.Cfg.Creds.APIKey == "" {
			return fmt.Errorf("Plex USER/PASSWORD or API_KEY is required")
		}
		if err := c.API.AddHeader(); err != nil {
			return err
		}

		if c.Cfg.Creds.APIKey == "" {
			if err := c.API.GetAuth(); err != nil {
				return err
			}
		}

		if err := c.API.AddHeader(); err != nil {
			return err
		}
		return c.API.GetLibrary()

	case "emby":
		if c.Cfg.Creds.APIKey == "" {
			return fmt.Errorf("Emby API_KEY is required")
		}
		if err := c.API.AddHeader(); err != nil {
			return err
		}
		return c.API.GetLibrary()

	default:
		return fmt.Errorf("unknown system: %s. Use a supported system (emby, jellyfin, mpd, plex, or subsonic)", c.System)
	}
}

func (c *Client) CheckTracks(tracks []*models.Track) error {
	if err := c.API.SearchSongs(tracks); err != nil {
		return fmt.Errorf("SearchSongs failed: %s", err.Error())
	}
	return nil
}

func (c *Client) CreatePlaylist(tracks []*models.Track) error {
	if c.System == "" {
		return fmt.Errorf("could not get music system")
	}

	// Library scanning is optional for playlist management. Some Subsonic
	// accounts can search the library and manage playlists but cannot start a
	// server-wide scan. Do not let that optional permission block playlist sync.
	if err := c.API.RefreshLibrary(); err != nil {
		slog.Warn("library refresh could not be started; continuing with the currently indexed library", "system", c.System, "err", err)
	} else {
		slog.Info("Refreshing library...", "system", c.System)
		if !c.API.CheckRefreshState() {
			slog.Debug("could not check library refresh state, either the client doesn't support it or threw an error")
			slog.Debug("falling back on SLEEP env variable")
			time.Sleep(time.Duration(c.Cfg.Sleep) * time.Minute)
		}
	}

	// Resolve the tracks that are currently visible in the connected library.
	// Playlist creation is intentionally best-effort: unavailable tracks are
	// omitted, while every already-downloaded or existing track is retained.
	if err := c.API.SearchSongs(tracks); err != nil {
		slog.Warn("SearchSongs failed; playlist will contain only tracks currently resolvable in the connected library", "context", err)
	}
	if err := c.API.CreatePlaylist(tracks); err != nil {
		return fmt.Errorf("[%s] failed to create playlist: %s", c.System, err.Error())
	}

	if err := c.API.UpdatePlaylist(); err != nil {
		return fmt.Errorf("[%s] failed to update playlist: %s", c.System, err.Error())
	}
	return nil
}

func (c *Client) DeletePlaylist() error {
	if err := c.API.SearchPlaylist(); err != nil {
		return fmt.Errorf("SearchPlaylist failed: %v", err)
	}
	if err := c.API.DeletePlaylist(); err != nil {
		return fmt.Errorf("[%s] failed to delete playlist: %s", c.System, err.Error())
	}
	return nil
}

func BestMatch(track *models.Track, results []SearchResult, minScore int) (SearchResult, bool) {
	if track == nil {
		return SearchResult{}, false
	}
	// Preserve an exact MusicBrainz recording match as the strongest identity
	// signal, then accept an exact normalized title + primary artist pair. The
	// latter is the cross-run duplicate guard and intentionally ignores album,
	// duration and the configurable fuzzy-match threshold.
	for _, result := range results {
		if track.MusicBrainzTrackID != "" && result.MBID == track.MusicBrainzTrackID {
			result.Score = definitiveMatchScore
			return result, true
		}
	}
	for _, result := range results {
		if sameNormalizedTitleAndArtist(track, result) {
			result.Score = definitiveMatchScore
			return result, true
		}
	}

	bestScore := -1
	var best SearchResult
	nmTrack := NormalisedTrack{
		CleanTitle: util.NormalizeTitle(track.CleanTitle),
		MainArtist: track.MainArtist,
		Album: track.Album,
		File: filepath.Base(track.File),
		Duration: track.Duration,
		MBTrackID: track.MusicBrainzTrackID,
		MBReleaseTrackID: track.MusicBrainzReleaseTrackID}

	for _, r := range results {
		score := rankResult(nmTrack, r)
		if score > bestScore {
			bestScore = score
			best = r
		}
		if bestScore == definitiveMatchScore {
			break
		}
	}
	if bestScore < minScore || (track.StrictMatch && !strongSameRecordingMatch(track, best)) {
		return SearchResult{}, false
	}
	best.Score = bestScore
	return best, true
}


func strongSameRecordingMatch(track *models.Track, result SearchResult) bool {
	if track == nil {
		return false
	}
	if track.MusicBrainzTrackID != "" && result.MBID != "" {
		return track.MusicBrainzTrackID == result.MBID
	}

	return sameNormalizedTitleAndArtist(track, result)
}

// sameNormalizedTitleAndArtist is the deliberately permissive duplicate rule
// shared by every music-server client's automatic-run library check.
func sameNormalizedTitleAndArtist(track *models.Track, result SearchResult) bool {
	if track == nil {
		return false
	}
	title := util.NormalizeTitle(track.CleanTitle)
	if title == "" || title != util.NormalizeTitle(result.Title) {
		return false
	}
	artist := normalizeArtistCredit(track.MainArtist)
	if artist == "" {
		artist = normalizeArtistCredit(track.Artist)
	}
	if artist == "" {
		return false
	}
	if normalizeArtistCredit(result.Artist) == artist {
		return true
	}
	for _, candidate := range result.Artists {
		if normalizeArtistCredit(candidate) == artist {
			return true
		}
	}
	return false
}

func normalizeArtistCredit(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

const definitiveMatchScore = 1000
func rankResult(track NormalisedTrack, r SearchResult) int {
	score := 0

	resultTitle := util.NormalizeTitle(r.Title)

	if (track.MBTrackID != "" && r.MBID == track.MBTrackID) || (track.MBReleaseTrackID != "" && r.MBID == track.MBReleaseTrackID) {
		return definitiveMatchScore // definitive match
	}
	if track.CleanTitle == resultTitle {
		score += 45
	} else if len(track.CleanTitle) > 3 && (strings.Contains(resultTitle, track.CleanTitle) || strings.Contains(track.CleanTitle, resultTitle)) {
		score += 25
	}
	if strings.EqualFold(track.Album, r.Album) {
		score += 20
	} else if util.ContainsFold(track.Album, r.Album) || util.ContainsFold(r.Album, track.Album) {
		score += 15
	}
	if strings.EqualFold(track.MainArtist, r.Artist) || (len(r.Artists) > 0 && strings.EqualFold(r.Artists[0], track.MainArtist)) {
		score += 30
	} else if (util.ContainsFold(track.MainArtist, r.Artist) || util.ContainsFold(r.Artist, track.MainArtist)) || (len(r.Artists) > 0 && util.ContainsFold(r.Artists[0], track.MainArtist)) {
		score += 15
	}

	resultFile := filepath.Base(r.Path)

	if track.File != "" && strings.EqualFold(track.File, resultFile) {
		score += 50
	}
	durationSet := track.Duration != 0 && r.Duration != 0
	if durationSet {
		durationDiff := util.Abs(r.Duration-track.Duration/1000)
		switch {
		case durationDiff < 3:
			score += 10
		case durationDiff < 10:
			score += 5
		case durationDiff > 30:
			score -= 10
		}
}
	return score
}
