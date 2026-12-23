package discovery

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"explo/src/models"
	"explo/src/util"
)

const musicBrainzRequestInterval = 1500 * time.Millisecond
const musicBrainzMaxAttempts = 2
const musicBrainzCooldownDuration = 30 * time.Second
const musicBrainzCacheTTL = 15 * time.Minute
const musicBrainzCacheMaxEntries = 512

var musicBrainzRequestMu sync.Mutex
var musicBrainzLastRequest time.Time
var musicBrainzCooldownUntil time.Time
var musicBrainzCooldownStatus int

type musicBrainzCacheEntry struct {
	body      []byte
	expiresAt time.Time
}

// The cache is protected by musicBrainzRequestMu. Keeping it under the same
// lock as the outbound queue also provides request coalescing: concurrent
// identical lookups wait for the first request and then reuse its response.
var musicBrainzResponseCache = make(map[string]musicBrainzCacheEntry)
var musicBrainzCacheOrder []string

func cachedMusicBrainzResponse(endpoint string, now time.Time) ([]byte, bool) {
	entry, ok := musicBrainzResponseCache[endpoint]
	if !ok { return nil, false }
	if !now.Before(entry.expiresAt) {
		delete(musicBrainzResponseCache, endpoint)
		for i := 0; i < len(musicBrainzCacheOrder); i++ {
			if musicBrainzCacheOrder[i] == endpoint {
				musicBrainzCacheOrder = append(musicBrainzCacheOrder[:i], musicBrainzCacheOrder[i+1:]...)
				break
			}
		}
		return nil, false
	}
	return append([]byte(nil), entry.body...), true
}

func cacheMusicBrainzResponse(endpoint string, body []byte, now time.Time) {
	if _, exists := musicBrainzResponseCache[endpoint]; !exists {
		musicBrainzCacheOrder = append(musicBrainzCacheOrder, endpoint)
	}
	musicBrainzResponseCache[endpoint] = musicBrainzCacheEntry{
		body: append([]byte(nil), body...), expiresAt: now.Add(musicBrainzCacheTTL),
	}
	for len(musicBrainzResponseCache) > musicBrainzCacheMaxEntries && len(musicBrainzCacheOrder) > 0 {
		oldest := musicBrainzCacheOrder[0]
		musicBrainzCacheOrder = musicBrainzCacheOrder[1:]
		delete(musicBrainzResponseCache, oldest)
	}
}

// makeMusicBrainzRequest is the single outbound gateway for MusicBrainz WS
// requests. It serializes every lookup, enforces a 1.5-second minimum between
// request starts, caches successful responses, and coalesces identical calls.
func makeMusicBrainzRequest(ctx context.Context, client *util.HttpClient, endpoint string) ([]byte, error) {
	queuedAt := time.Now()
	musicBrainzRequestMu.Lock()
	defer musicBrainzRequestMu.Unlock()
	queueWait := time.Since(queuedAt)
	now := time.Now()
	if body, ok := cachedMusicBrainzResponse(endpoint, now); ok {
		slog.Debug("MusicBrainz response cache hit", "endpoint", requestEndpointForMusicBrainz(endpoint),
			"queue_wait_ms", queueWait.Milliseconds(), "cache_entries", len(musicBrainzResponseCache))
		return body, nil
	}
	if now.Before(musicBrainzCooldownUntil) {
		remaining := time.Until(musicBrainzCooldownUntil).Round(time.Second)
		return nil, fmt.Errorf("MusicBrainz is temporarily cooling down after HTTP %d; retry in about %s", musicBrainzCooldownStatus, remaining)
	}
	waitForSlot := func(ctx context.Context) error {
		if !musicBrainzLastRequest.IsZero() {
			wait := musicBrainzRequestInterval - time.Since(musicBrainzLastRequest)
			if wait > 0 {
				if err := sleepMusicBrainzContext(ctx, wait); err != nil { return err }
			}
		}
		musicBrainzLastRequest = time.Now()
		return nil
	}
	started := time.Now()
	body, err := makeMusicBrainzRequestWithRetry(ctx, client, endpoint, waitForSlot, sleepMusicBrainzContext)
	if err == nil {
		cacheMusicBrainzResponse(endpoint, body, time.Now())
	} else if status := musicBrainzStatusFromError(err); status != 0 {
		musicBrainzCooldownStatus = status
		musicBrainzCooldownUntil = time.Now().Add(musicBrainzCooldownDuration)
		slog.Warn("MusicBrainz circuit breaker activated", "status", status, "cooldown_seconds", int(musicBrainzCooldownDuration.Seconds()))
	}
	slog.Debug("MusicBrainz request completed", "endpoint", requestEndpointForMusicBrainz(endpoint),
		"queue_wait_ms", queueWait.Milliseconds(), "request_duration_ms", time.Since(started).Milliseconds(),
		"cache_hit", false, "success", err == nil, "cache_entries", len(musicBrainzResponseCache))
	return body, err
}

func sleepMusicBrainzContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 { return nil }
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done(): return ctx.Err()
	case <-timer.C: return nil
	}
}

func makeMusicBrainzRequestWithRetry(
	ctx context.Context,
	client *util.HttpClient,
	endpoint string,
	waitForSlot func(context.Context) error,
	sleep func(context.Context, time.Duration) error,
) ([]byte, error) {
	if client == nil || client.Client == nil { return nil, fmt.Errorf("MusicBrainz HTTP client is unavailable") }
	if waitForSlot == nil || sleep == nil { return nil, fmt.Errorf("MusicBrainz request pacing is unavailable") }
	for attempt := 1; attempt <= musicBrainzMaxAttempts; attempt++ {
		if err := waitForSlot(ctx); err != nil { return nil, err }
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil { return nil, fmt.Errorf("failed to initialize MusicBrainz request: %w", err) }
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", client.UserAgent)
		resp, err := client.Client.Do(req)
		if err != nil { return nil, fmt.Errorf("MusicBrainz request failed: %w", err) }
		body, readErr := io.ReadAll(resp.Body)
		closeErr := resp.Body.Close()
		if readErr != nil { return nil, fmt.Errorf("failed to read MusicBrainz response: %w", readErr) }
		if closeErr != nil { return nil, fmt.Errorf("failed to close MusicBrainz response: %w", closeErr) }
		if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices { return body, nil }
		if !isRetryableMusicBrainzStatus(resp.StatusCode) || attempt == musicBrainzMaxAttempts {
			return nil, fmt.Errorf("MusicBrainz returned HTTP %d from %s", resp.StatusCode, requestEndpointForMusicBrainz(endpoint))
		}
		delay := musicBrainzRetryDelay(resp.StatusCode)
		retryAfter := musicBrainzRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		if retryAfter > delay { delay = retryAfter }
		slog.Warn("MusicBrainz temporary response; retrying through shared request queue",
			"endpoint", requestEndpointForMusicBrainz(endpoint), "status", resp.StatusCode,
			"attempt", attempt, "max_attempts", musicBrainzMaxAttempts,
			"retry_after_ms", retryAfter.Milliseconds(), "backoff_ms", delay.Milliseconds())
		if err := sleep(ctx, delay); err != nil { return nil, err }
	}
	return nil, fmt.Errorf("MusicBrainz request attempts exhausted")
}

func musicBrainzRetryDelay(status int) time.Duration {
	switch status {
	case http.StatusTooManyRequests:
		return 30 * time.Second
	case http.StatusServiceUnavailable:
		return 15 * time.Second
	case http.StatusBadGateway, http.StatusGatewayTimeout:
		return 5 * time.Second
	default:
		return 0
	}
}

func musicBrainzStatusFromError(err error) int {
	if err == nil { return 0 }
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout} {
		if strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", status)) { return status }
	}
	return 0
}

func isRetryableMusicBrainzStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable ||
		status == http.StatusBadGateway || status == http.StatusGatewayTimeout
}

func musicBrainzRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" { return 0 }
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 { return time.Duration(seconds) * time.Second }
	if when, err := http.ParseTime(value); err == nil && when.After(now) { return when.Sub(now) }
	return 0
}

func requestEndpointForMusicBrainz(raw string) string {
	u, err := url.Parse(raw)
	if err != nil { return "remote endpoint" }
	u.RawQuery = ""
	u.ForceQuery = false
	return u.String()
}

// MusicBrainzPreview is a read-only metadata lookup for the manual search UI.
// It deliberately does not call EnrichYTMusicMetadata or modify a track.
type MusicBrainzPreview struct {
	Found    bool              `json:"found"`
	RecordingID string         `json:"recordingId,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	CoverURL string            `json:"coverUrl,omitempty"`
	TitleTranslated string `json:"titleTranslated,omitempty"`
	ArtistTranslated string `json:"artistTranslated,omitempty"`
}

func preferredEnglishAlias(aliases []mbAlias, original string) string {
	for _, alias := range aliases {
		name := strings.TrimSpace(alias.Name)
		if name == "" || strings.EqualFold(name, original) || !isLatinScript(name) { continue }
		if strings.HasPrefix(strings.ToLower(alias.Locale), "en") || strings.EqualFold(alias.Type, "translated") {
			return name
		}
	}
	return ""
}

func isLatinScript(value string) bool {
	for _, r := range value {
		if unicode.IsLetter(r) && !unicode.In(r, unicode.Latin) { return false }
	}
	return true
}

func LookupMusicBrainzPreview(ctx context.Context, client *util.HttpClient, title, artist, album string, durationMS int) (MusicBrainzPreview, error) {
	title = strings.TrimSpace(title)
	artist = strings.TrimSpace(artist)
	if client == nil || title == "" || artist == "" {
		return MusicBrainzPreview{}, fmt.Errorf("title and artist are required")
	}
	track := &models.Track{Title:title, CleanTitle:title, Artist:artist, MainArtist:artist, Album:strings.TrimSpace(album), Duration:durationMS}
	query := fmt.Sprintf(`recording:"%s" AND artist:"%s"`, title, artist)
	endpoint := "https://musicbrainz.org/ws/2/recording/?query=" + url.QueryEscape(query) + "&fmt=json&limit=10"
	body, err := makeMusicBrainzRequest(ctx, client, endpoint)
	if err != nil { return MusicBrainzPreview{}, err }
	var response mbRecordingSearchResponse
	if err := util.ParseResp(body, &response); err != nil { return MusicBrainzPreview{}, err }
	id := bestMusicBrainzSearchResult(response.Recordings, track)
	if id == "" { return MusicBrainzPreview{Found:false}, nil }

	details, err := fetchMusicBrainzRecordingContext(ctx, client, id)
	if err != nil { return MusicBrainzPreview{}, err }
	out := MusicBrainzPreview{Found:true, RecordingID:id, Metadata:map[string]string{}}
	put := func(key, value string) { if strings.TrimSpace(value) != "" { out.Metadata[key] = strings.TrimSpace(value) } }
	put("title", details.Title)
	_, credit := musicBrainzArtistCredit(details.ArtistCredit)
	put("artist", credit)
	out.TitleTranslated = preferredEnglishAlias(details.Aliases, title)
	if len(details.ArtistCredit) > 0 {
		out.ArtistTranslated = preferredEnglishAlias(details.ArtistCredit[0].Artist.Aliases, artist)
	}
	put("title_translated", out.TitleTranslated)
	put("artist_translated", out.ArtistTranslated)
	put("date", details.FirstReleaseDate)
	if details.Length > 0 { put("duration_ms", fmt.Sprintf("%d", details.Length)) }
	if len(details.ISRCs)>0 { put("isrc", strings.Join(details.ISRCs, "; ")) }
	put("genre", musicBrainzGenres(details.Tags, 10))
	if len(details.ArtistCredit)>0 {
		put("musicbrainz_artist_id", details.ArtistCredit[0].Artist.ID)
		put("artist_sort", details.ArtistCredit[0].Artist.SortName)
	}
	if release := chooseMusicBrainzRelease(details.Releases, album, details.ID); release != nil {
		put("album", release.Title)
		put("musicbrainz_album_id", release.ID)
		put("release_country", release.Country)
		put("release_status", release.Status)
		put("release_type", release.ReleaseGroup.PrimaryType)
		put("musicbrainz_release_group_id", release.ReleaseGroup.ID)
		if len(release.ArtistCredit)>0 {
			_, albumArtist := musicBrainzArtistCredit(release.ArtistCredit)
			put("album_artist", albumArtist)
		}
		for _, medium := range release.Media {
			for _, item := range medium.Tracks {
				if item.Recording.ID == details.ID || item.ID == details.ID {
					if item.Position>0 { put("track_number", fmt.Sprintf("%d",item.Position)) }
					if medium.TrackCount>0 { put("track_total",fmt.Sprintf("%d",medium.TrackCount)) }
					if medium.Position>0 { put("disc_number",fmt.Sprintf("%d",medium.Position)) }
					if medium.Format!="" { put("media",medium.Format) }
					put("musicbrainz_release_track_id",item.ID)
					break
				}
			}
		}
		// Cover Art Archive is independent from the enrichment pipeline. A
		// single explicit lookup happens only when the user opens this panel.
		cover, coverErr := fetchMusicBrainzCoverArt(client, release.ID)
		if coverErr == nil { out.CoverURL = cover }
	}
	put("musicbrainz_track_id", details.ID)
	return out,nil
}
