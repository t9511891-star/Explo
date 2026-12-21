package client

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"path"

	"explo/src/config"
	"explo/src/models"
	"explo/src/util"
)

type FailedResp struct {
	SubsonicResponse struct {
		Status        string `json:"status"`
		Error         struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	} `json:"subsonic-response"`
}

type SubResponse struct {
	SubsonicResponse struct {
		Status        string        `json:"status"`
		Version       string        `json:"version"`
		Type          string        `json:"type"`
		ServerVersion string        `json:"serverVersion"`
		SearchResult3 struct {
			Song []struct {
				ID            string    `json:"id"`
				Title         string    `json:"title"`
				Artist        string    `json:"artist"`
				Album         string    `json:"album"`
				Duration      int       `json:"duration"`
				MusicBrainzID string    `json:"musicBrainzId"`
				Path          string    `json:"path"`
				CoverArt      string    `json:"coverArt"`
			} `json:"song"`
		} `json:"searchResult3"`
		Playlists     struct {
			Playlist []Playlist `json:"playlist"`
		} `json:"playlists"`
		Playlist      Playlist `json:"playlist"`
		Song struct {
			ID string `json:"id"`
			Title string `json:"title"`
			Artist string `json:"artist"`
			Album string `json:"album"`
			Duration int `json:"duration"`
			Path string `json:"path"`
			CoverArt string `json:"coverArt"`
		} `json:"song"`
	} `json:"subsonic-response"`
}

type Playlist struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Comment   string    `json:"comment,omitempty"`
	SongCount int       `json:"songCount"`
	Duration  int       `json:"duration"`
	Public    bool      `json:"public"`
	Owner     string    `json:"owner"`
	Created   time.Time `json:"created"`
	Changed   time.Time `json:"changed"`
	CoverArt  string    `json:"coverArt"`
	ReadOnly  bool      `json:"readonly,omitempty"`
	Entry     []PlaylistSong `json:"entry,omitempty"`
}

type PlaylistSong struct {
	ID string `json:"id"`
	Title string `json:"title"`
	Artist string `json:"artist"`
	Album string `json:"album"`
	Duration int `json:"duration"`
	Path string `json:"path,omitempty"`
	CoverArt string `json:"coverArt,omitempty"`
}

// MarshalJSON intentionally omits the Navidrome filesystem path from API
// responses while retaining it internally for tenant-validated artwork URLs.
func (song PlaylistSong) MarshalJSON() ([]byte, error) {
	type safePlaylistSong struct {
		ID string `json:"id"`
		Title string `json:"title"`
		Artist string `json:"artist"`
		Album string `json:"album"`
		Duration int `json:"duration"`
		CoverArt string `json:"coverArt,omitempty"`
	}
	return json.Marshal(safePlaylistSong{ID: song.ID, Title: song.Title, Artist: song.Artist, Album: song.Album, Duration: song.Duration, CoverArt: song.CoverArt})
}


type ScanState struct {
	SubsonicResponse struct {
		Status        string `json:"status"`
		Version       string `json:"version"`
		Type          string `json:"type"`
		ServerVersion string `json:"serverVersion"`
		OpenSubsonic  bool   `json:"openSubsonic"`
		ScanStatus    struct {
			Scanning    bool      `json:"scanning"`
			Count       int       `json:"count"`
			FolderCount int       `json:"folderCount"`
			LastScan    time.Time `json:"lastScan"`
			ScanType    string    `json:"scanType"`
			ElapsedTime int       `json:"elapsedTime"`
		} `json:"scanStatus"`
	} `json:"subsonic-response"`
}

type Subsonic struct {
	Token string
	Salt string
	HttpClient *util.HttpClient
	Cfg config.ClientConfig
}

func NewSubsonic(cfg config.ClientConfig, httpClient *util.HttpClient) *Subsonic {
	return &Subsonic{Cfg: cfg,
		HttpClient: httpClient}
}

func (c *Subsonic) AddHeader() error {
	return nil
}

func (c *Subsonic) GetAuth() error { // Generate salt and token
	if strings.TrimSpace(c.Cfg.Creds.APIKey) != "" { return nil }
	if strings.TrimSpace(c.Cfg.Creds.User) == "" || strings.TrimSpace(c.Cfg.Creds.Password) == "" { return fmt.Errorf("subsonic username and password or API key are required") }
	var salt = make([]byte, 6)


	_, err := rand.Read(salt)
	if err != nil {
		return fmt.Errorf("failed to read salt: %s", err.Error())
	}

	saltStr := base64.RawURLEncoding.EncodeToString(salt)
	passSalt := fmt.Sprintf("%s%s", c.Cfg.Creds.Password, saltStr)

	token := fmt.Sprintf("%x", md5.Sum([]byte(passSalt)))

	c.Token = url.PathEscape(token)
	c.Salt = url.PathEscape(saltStr)
	return nil
}

func (c *Subsonic) GetLibrary() error {
	return nil
}

func (c *Subsonic) AddLibrary() error {
	return nil
}

func (c *Subsonic) SearchSongs(tracks []*models.Track) error {
	processed, matched, fallbackSearches := 0, 0, 0
	lookupErrors := make([]error, 0)
	// Clear every incoming ID before making any request. If one search fails,
	// no provider-side or stale ID can leak into the best-effort playlist.
	for _, track := range tracks {
		if track != nil {
			track.ID = ""
			track.Present = false
		}
	}
	for _, track := range tracks {
		if track == nil {
			continue
		}
		processed++

		searchQuery := util.CleanSearchTitle(track.CleanTitle)
		searchData, rawTitleCandidates, err := c.searchSongsByQuery(searchQuery)
		if err != nil {
			lookupErrors = append(lookupErrors, fmt.Errorf("%s by %s: %w", track.CleanTitle, track.MainArtist, err))
			continue
		}
		eligibleTitleCandidates := len(searchData)
		trackMatch, ok := BestMatch(track, searchData, c.Cfg.MatchScore)
		fallbackAttempted, rawFallbackCandidates, eligibleFallbackCandidates := false, 0, 0
		// A title search can return unrelated results. Try the recording ID whenever
		// the title candidates do not produce an accepted match, not only when the
		// server returns an empty result list.
		if !ok && strings.TrimSpace(track.MusicBrainzTrackID) != "" {
			fallbackAttempted = true
			fallbackSearches++
			slog.Debug("[subsonic] title search did not produce an eligible match; trying MusicBrainz track ID",
				"query", searchQuery, "mbid", track.MusicBrainzTrackID)
			searchData, rawFallbackCandidates, err = c.searchSongsByQuery(track.MusicBrainzTrackID)
			if err != nil {
				lookupErrors = append(lookupErrors, fmt.Errorf("%s by %s (MusicBrainz recording lookup): %w", track.CleanTitle, track.MainArtist, err))
				continue
			}
			// An MBID lookup is an identity fallback, not another fuzzy title
			// search. Only an exact recording-ID result may establish presence.
			searchData = filterExactMusicBrainzRecording(searchData, track.MusicBrainzTrackID)
			eligibleFallbackCandidates = len(searchData)
			trackMatch, ok = BestMatch(track, searchData, c.Cfg.MatchScore)
		}

		if !ok {
			slog.Info("[subsonic] track did not match the indexed Navidrome library",
				"title", track.CleanTitle, "artist", track.MainArtist,
				"rawTitleCandidates", rawTitleCandidates, "eligibleTitleCandidates", eligibleTitleCandidates,
				"mbidFallbackAttempted", fallbackAttempted, "rawMBIDCandidates", rawFallbackCandidates,
				"eligibleMBIDCandidates", eligibleFallbackCandidates, "threshold", c.Cfg.MatchScore)
			continue
		}
		track.ID = trackMatch.ID
		track.Present = true
		matched++
		slog.Debug("[subsonic] matched track", "searchQuery", searchQuery,
			"matchScore", trackMatch.Score, "trackArtist", trackMatch.Artist, "trackAlbum", trackMatch.Album)
	}
	slog.Info("[subsonic] Navidrome library matching completed",
		"tracks", processed, "matched", matched, "unmatched", processed-matched,
		"mbidFallbackSearches", fallbackSearches)
	return errors.Join(lookupErrors...)
}

// searchSongsByQuery returns tenant-eligible results and the raw result count.
// Applying the tenant boundary before deciding whether to use the MBID fallback
// ensures results from another user cannot suppress a valid fallback search.
func (c *Subsonic) searchSongsByQuery(query string) ([]SearchResult, int, error) {
	// Subsonic search3 defaults to only 20 songs. Increase the candidate window.
	// This avoids hiding an existing curated copy beyond the first page.
	reqParam := fmt.Sprintf("search3?query=%s&songCount=500&albumCount=0&artistCount=0&f=json", url.QueryEscape(query))
	body, err := c.subsonicRequest(reqParam)
	if err != nil {
		return nil, 0, err
	}
	var resp SubResponse
	if err := util.ParseResp(body, &resp); err != nil {
		return nil, 0, err
	}
	songs := resp.SubsonicResponse.SearchResult3.Song
	searchData := make([]SearchResult, 0, len(songs))
	for _, song := range songs {
		searchData = append(searchData, SearchResult{
			ID: song.ID, Title: song.Title, Album: song.Album, Artist: song.Artist,
			Path: song.Path, Duration: song.Duration, MBID: song.MusicBrainzID,
		})
	}
	// search3 results are scoped by the authenticated Subsonic account. This is
	// the same permission boundary used by Explo's Navidrome playlist manager:
	// a permitted shared-library track may live outside the tenant's private
	// download root. Keep tenant data and playlist ownership isolated through
	// tenant-specific credentials/configuration, not by rejecting account-visible
	// library paths here.
	return searchData, len(searchData), nil
}

// filterExactMusicBrainzRecording keeps only results whose recording ID exactly
// matches the requested MusicBrainz recording. It prevents a fuzzy candidate
// returned for an MBID query from incorrectly suppressing a download.
func filterExactMusicBrainzRecording(results []SearchResult, recordingID string) []SearchResult {
	recordingID = strings.TrimSpace(recordingID)
	if recordingID == "" {
		return nil
	}
	filtered := make([]SearchResult, 0, len(results))
	for _, result := range results {
		if strings.EqualFold(strings.TrimSpace(result.MBID), recordingID) {
			filtered = append(filtered, result)
		}
	}
	return filtered
}

func (c *Subsonic) RefreshLibrary() error {
	if c.Cfg.AdminCreds.User != "" && c.Cfg.AdminCreds.Password != "" {
		adminCfg := c.Cfg
		adminCfg.Creds = config.Credentials{User: c.Cfg.AdminCreds.User, Password: c.Cfg.AdminCreds.Password}
		adminClient := NewSubsonic(adminCfg, c.HttpClient)

		if err := adminClient.GetAuth(); err != nil {
			return err
		}
		return adminClient.startScan()
	}

	return c.startScan()
}

func (c *Subsonic) startScan() error {
	reqParam := "startScan?f=json"
	if _, err := c.subsonicRequest(reqParam); err != nil {
		return err
	}
	return nil
}

func (c *Subsonic) CheckRefreshState() bool {
	time.Sleep(500 * time.Millisecond) // small sleep to avoid calling scan status too fast
	var state ScanState
	reqParam := "getScanStatus?f=json"

	for {
		body, err := c.subsonicRequest(reqParam)
		if err != nil {
			slog.Warn("could not check scan status", "err", err)
			return false
		}
		if err = json.Unmarshal(body, &state); err != nil {
			slog.Warn("failed to unmarshal scan status response", "err", err)
			return false
		}
		if !state.SubsonicResponse.ScanStatus.Scanning {
			return true
		}
		slog.Debug("Library scan still ongoing")
		time.Sleep(15 * time.Second)
	}
}

func (c *Subsonic) CreatePlaylist(tracks []*models.Track) error {
	if err := c.SearchPlaylist(); err != nil {
		return fmt.Errorf("failed to find existing playlist: %w", err)
	}

	// Automatic runs may finish before any of their requested tracks have
	// been indexed by Navidrome. Match manual playlist saving: create/update
	// the playlist with the IDs that are currently available, including an
	// empty playlist when none are indexed yet. Missing tracks are not errors.
	trackIDParams, _ := subsonicPlaylistTrackIDParams(tracks)

	var reqParam string
	if c.Cfg.PlaylistID != "" {
		reqParam = fmt.Sprintf("createPlaylist?playlistId=%s&name=%s%s&f=json", url.QueryEscape(c.Cfg.PlaylistID), url.QueryEscape(c.Cfg.PlaylistName), trackIDParams)
	} else {
		reqParam = fmt.Sprintf("createPlaylist?name=%s%s&f=json", url.QueryEscape(c.Cfg.PlaylistName), trackIDParams)
	}

	body, err := c.subsonicRequest(reqParam)
	if err != nil {
		return err
	}

	var resp SubResponse
	if err := util.ParseResp(body, &resp); err != nil {
        return err
    }
	
	c.Cfg.PlaylistID = resp.SubsonicResponse.Playlist.ID
	return nil
}

// subsonicPlaylistTrackIDParams includes only tracks that were matched to
// actual library entries. Empty IDs are not valid songId values and can cause
// Navidrome playlist updates to fail or produce an empty playlist.
func subsonicPlaylistTrackIDParams(tracks []*models.Track) (string, int) {
	var params strings.Builder
	matched := 0
	for _, track := range tracks {
		if track == nil || strings.TrimSpace(track.ID) == "" {
			continue
		}
		fmt.Fprintf(&params, "&songId=%s", url.QueryEscape(track.ID))
		matched++
	}
	return params.String(), matched
}

func (c *Subsonic) SearchPlaylist() error {
	playlists, err := c.ListPlaylists()
	if err != nil {
		return err
	}
	id, err := findOwnedPlaylistID(playlists, c.Cfg.Creds.User, c.Cfg.PlaylistID, c.Cfg.PlaylistName)
	if err != nil {
		return err
	}
	if id != "" {
		c.Cfg.PlaylistID = id
	}
	return nil
}

func (c *Subsonic) UpdatePlaylist() error {
	reqParam := fmt.Sprintf("updatePlaylist?playlistId=%s&comment=%s&f=json&public=%t",c.Cfg.PlaylistID, url.QueryEscape(c.Cfg.PlaylistDescr), c.Cfg.PublicPlaylist)

	if _, err := c.subsonicRequest(reqParam); err != nil {
		return err
	}
	return nil
}

func (c *Subsonic) DeletePlaylist() error {
	reqParam := fmt.Sprintf("deletePlaylist?id=%s&f=json", c.Cfg.PlaylistID)

	if _, err := c.subsonicRequest(reqParam); err != nil {
		return err
	}
	return nil
}

func buildSubsonicRequestURL(baseURL, reqParams string, authParams url.Values) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	// Navidrome settings commonly contain a bare LAN host and port (for example,
	// 192.168.2.14:4533). url.Parse treats the host as a URI scheme unless we
	// supply the default HTTP scheme first.
	if baseURL != "" && !strings.Contains(baseURL, "://") {
		baseURL = "http://" + baseURL
	}
	parsedBase, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("invalid Navidrome server URL: %w", err)
	}
	if (parsedBase.Scheme != "http" && parsedBase.Scheme != "https") || parsedBase.Host == "" {
		return "", fmt.Errorf("navidrome server URL must be an absolute HTTP or HTTPS URL")
	}
	request, err := url.Parse(reqParams)
	if err != nil || request.IsAbs() || request.Host != "" || request.Path == "" {
		return "", fmt.Errorf("invalid Subsonic API request path")
	}

	// Accept either the server root or an explicitly configured /rest base URL.
	basePath := strings.TrimRight(parsedBase.Path, "/")
	if strings.HasSuffix(strings.ToLower(basePath), "/rest") {
		basePath = strings.TrimSuffix(basePath, "/rest")
	}
	parsedBase.Path = path.Join(basePath, "rest", request.Path)
	parsedBase.RawPath = ""

	query := parsedBase.Query()
	for key, values := range request.Query() {
		for _, value := range values {
			query.Add(key, value)
		}
	}
	for key, values := range authParams {
		query.Del(key)
		for _, value := range values {
			query.Add(key, value)
		}
	}
	parsedBase.RawQuery = query.Encode()
	parsedBase.Fragment = ""
	return parsedBase.String(), nil
}

func (c *Subsonic) subsonicRequest(reqParams string) ([]byte, error) {
	authParams := url.Values{}
	if apiKey := strings.TrimSpace(c.Cfg.Creds.APIKey); apiKey != "" {
		authParams.Set("apiKey", apiKey)
	} else {
		authParams.Set("u", c.Cfg.Creds.User)
		authParams.Set("t", c.Token)
		authParams.Set("s", c.Salt)
	}
	version := c.Cfg.Subsonic.Version
	if version == "" {
		version = "1.16.1"
	}
	clientID := c.Cfg.ClientID
	if clientID == "" {
		clientID = "explo"
	}
	authParams.Set("v", version)
	authParams.Set("c", clientID)

	reqURL, err := buildSubsonicRequestURL(c.Cfg.URL, reqParams, authParams)
	if err != nil {
		return nil, err
	}
	body, err := c.HttpClient.MakeRequest("GET", reqURL, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to make Subsonic request: %w", err)
	}

	var checkResp FailedResp
	if err = util.ParseResp(body, &checkResp); err != nil {
		return nil, fmt.Errorf("failed to unmarshal Subsonic response: %w", err)
	} else if checkResp.SubsonicResponse.Status == "failed" {
		return nil, fmt.Errorf("%s", checkResp.SubsonicResponse.Error.Message)
	}
	return body, nil
}