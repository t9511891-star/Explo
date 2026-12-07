package discovery

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"

	cfg "explo/src/config"
	"explo/src/models"
)

type ytmusicRecommendation struct {
	VideoID    string   `json:"video_id"`
	Title      string   `json:"title"`
	Artists    []string `json:"artists"`
	Album      string   `json:"album"`
	DurationMS int      `json:"duration_ms"`
	CoverURL   string   `json:"cover_url"`
}

type YTMusicDiscovery struct {
	cfg cfg.YtMusicConfig
}

func NewYTMusic(config cfg.YtMusicConfig) *YTMusicDiscovery {
	return &YTMusicDiscovery{cfg: config}
}

func (c *YTMusicDiscovery) QueryTracks() ([]*models.Track, error) {
	authType := strings.ToLower(strings.TrimSpace(c.cfg.AuthType))
	if authType == "" {
		authType = "oauth"
	}
	if authType != "browser" && authType != "oauth" {
		return nil, fmt.Errorf("unsupported YouTube Music authentication type %q (supported: browser, oauth)", authType)
	}
	dutchFilter := strings.ToLower(strings.TrimSpace(c.cfg.DutchFilter))
	if dutchFilter == "" {
		dutchFilter = "off"
	}
	switch dutchFilter {
	case "off", "language", "artists", "both":
	default:
		return nil, fmt.Errorf("unsupported YTMUSIC_DUTCH_FILTER %q (supported: off, language, artists, both)", dutchFilter)
	}
	if authType == "oauth" && (strings.TrimSpace(c.cfg.ClientID) == "" || strings.TrimSpace(c.cfg.ClientSecret) == "") {
		return nil, fmt.Errorf("YouTube Music OAuth is not configured: set YTMUSIC_CLIENT_ID and YTMUSIC_CLIENT_SECRET")
	}

	rows := c.cfg.HomeRows
	if rows < 1 {
		rows = 5
	}

	cmd := exec.Command("python3", "recommendations_ytmusic.py", c.cfg.AuthFile, strconv.Itoa(rows))
	cmd.Env = append(os.Environ(),
		"YTMUSIC_AUTH_TYPE="+authType,
		"YTMUSIC_CLIENT_ID="+c.cfg.ClientID,
		"YTMUSIC_CLIENT_SECRET="+c.cfg.ClientSecret,
		"YTMUSIC_DUTCH_FILTER="+dutchFilter,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			return nil, fmt.Errorf("YouTube Music recommendations failed: %w", err)
		}
		return nil, fmt.Errorf("YouTube Music recommendations failed: %w: %s", err, detail)
	}

	var recommendations []ytmusicRecommendation
	if err := json.Unmarshal(out, &recommendations); err != nil {
		return nil, fmt.Errorf("failed to parse YouTube Music recommendations: %w", err)
	}

	tracks := tracksFromYTMusic(recommendations)
	if len(tracks) == 0 {
		return nil, fmt.Errorf("YouTube Music returned no individual song recommendations; try increasing YTMUSIC_HOME_ROWS")
	}

	slog.Info("loaded YouTube Music recommendations", "tracks", len(tracks), "rows", rows, "auth_type", authType)
	return tracks, nil
}

func tracksFromYTMusic(recommendations []ytmusicRecommendation) []*models.Track {
	tracks := make([]*models.Track, 0, len(recommendations))
	seen := make(map[string]struct{}, len(recommendations))

	for _, recommendation := range recommendations {
		videoID := strings.TrimSpace(recommendation.VideoID)
		title := strings.TrimSpace(recommendation.Title)
		if videoID == "" || title == "" {
			continue
		}
		if _, exists := seen[videoID]; exists {
			continue
		}

		artists := make([]string, 0, len(recommendation.Artists))
		for _, artist := range recommendation.Artists {
			if artist = strings.TrimSpace(artist); artist != "" {
				artists = append(artists, artist)
			}
		}
		if len(artists) == 0 {
			continue
		}

		seen[videoID] = struct{}{}
		tracks = append(tracks, &models.Track{
			Title:      title,
			CleanTitle: title,
			Artist:     strings.Join(artists, ", "),
			Artists:    artists,
			MainArtist: artists[0],
			Album:      strings.TrimSpace(recommendation.Album),
			Duration:   recommendation.DurationMS,
			CoverURL:   recommendation.CoverURL,
			YoutubeID:  videoID,
		})
	}

	return tracks
}
