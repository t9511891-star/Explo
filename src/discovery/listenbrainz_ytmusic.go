package discovery

import (
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"explo/src/models"
)

type ytmusicSearchResult struct {
	VideoID    string   `json:"videoId"`
	Title      string   `json:"title"`
	Artists    []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Duration string `json:"duration"`
	ResultType string `json:"resultType"`
}

// attachYouTubeMusicLinks adds a link only when a single YouTube Music song
// matches the ListenBrainz title, primary artist and duration. Lookup failures
// and uncertain matches are deliberately non-fatal.
func attachYouTubeMusicLinks(tracks []*models.Track, authFile string) {
	for _, track := range tracks {
		if track == nil || strings.TrimSpace(track.YoutubeID) != "" {
			continue
		}
		title := strings.TrimSpace(track.CleanTitle)
		if title == "" {
			title = strings.TrimSpace(track.Title)
		}
		artist := strings.TrimSpace(track.MainArtist)
		if artist == "" {
			artist = strings.TrimSpace(track.Artist)
		}
		if title == "" || artist == "" {
			continue
		}

		query := title + " " + artist
		args := []string{"search_ytmusic.py", query, "10"}
		if authFile != "" {
			if info, statErr := os.Lstat(authFile); statErr == nil && info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
				args = append(args, authFile)
			}
		}
		out, err := exec.Command("python3", args...).Output()
		if err != nil {
			continue
		}
		var results []ytmusicSearchResult
		if err := json.Unmarshal(out, &results); err != nil {
			continue
		}
		if videoID := exactYouTubeMusicMatch(results, title, artist, track.Duration); videoID != "" {
			track.YoutubeID = videoID
		}
	}
}

func exactYouTubeMusicMatch(results []ytmusicSearchResult, title, artist string, durationMS int) string {
	matchedID := ""
	bestDelta := int(^uint(0) >> 1)
	ambiguous := false
	for _, result := range results {
		if result.VideoID == "" || result.ResultType != "song" || normalizeYTMText(result.Title) != normalizeYTMText(title) {
			continue
		}
		artistMatch := false
		for _, candidate := range result.Artists {
			if normalizeYTMText(candidate.Name) == normalizeYTMText(artist) {
				artistMatch = true
				break
			}
		}
		if !artistMatch {
			continue
		}
		if durationMS > 0 {
			candidateDuration := parseYTMSearchDuration(result.Duration)
			if candidateDuration == 0 {
				continue
			}
			delta := candidateDuration - durationMS
			if delta < 0 {
				delta = -delta
			}
			if delta > 5000 {
				continue
			}
			if delta < bestDelta {
				matchedID, bestDelta, ambiguous = result.VideoID, delta, false
			} else if delta == bestDelta {
				ambiguous = true
			}
		} else {
			// Without a duration, accept only one exact title/artist result.
			if matchedID != "" {
				ambiguous = true
			} else {
				matchedID = result.VideoID
			}
		}
	}
	if ambiguous {
		return ""
	}
	return matchedID
}

func normalizeYTMText(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}

func parseYTMSearchDuration(value string) int {
	if strings.TrimSpace(value) == "" {
		return 0
	}
	parts := strings.Split(value, ":")
	seconds := 0
	for _, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return 0
		}
		seconds = seconds*60 + value
	}
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	return seconds * 1000
}

