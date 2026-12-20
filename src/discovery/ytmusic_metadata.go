package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"sync"
	"strconv"
	"strings"
	"time"

	"explo/src/models"
	"explo/src/util"
)

var ytmusicFeatureSeparator = regexp.MustCompile(`(?i)\s+(?:feat(?:uring)?\.?|ft\.?|with|w/)\s+`)
var ytmusicCollaborationSeparator = regexp.MustCompile(`(?i)(?:\s*(?:&|,|\+|×)\s*|\s+(?:and|x|vs\.?|versus)\s+)`)

var musicBrainzArtistLookupCache sync.Map
var musicBrainzArtistLookupMu sync.Mutex
var musicBrainzArtistLastLookup time.Time

func VerifyMusicBrainzArtistName(ctx context.Context, client *util.HttpClient, name string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" { return false, nil }
	key := normalizeMBText(name)
	if cached, ok := musicBrainzArtistLookupCache.Load(key); ok { return cached.(bool), nil }

	// MusicBrainz requires a low request rate. Serialize artist lookups and
	// maintain a one-second interval across concurrent tracks and tenants.
	musicBrainzArtistLookupMu.Lock()
	defer musicBrainzArtistLookupMu.Unlock()
	if cached, ok := musicBrainzArtistLookupCache.Load(key); ok { return cached.(bool), nil }
	if wait := time.Until(musicBrainzArtistLastLookup.Add(time.Second)); wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false, ctx.Err()
		case <-timer.C:
		}
	}
	musicBrainzArtistLastLookup = time.Now()
	found, err := verifyMusicBrainzArtistName(ctx, client, name)
	if err == nil { musicBrainzArtistLookupCache.Store(key, found) }
	return found, err
}

type mbArtistSearchResponse struct {
	Artists []struct { Name string `json:"name"` } `json:"artists"`
}

func verifyMusicBrainzArtistName(ctx context.Context, client *util.HttpClient, name string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" { return false, nil }
	query := url.QueryEscape(`artist:"` + name + `"`)
	endpoint := "https://musicbrainz.org/ws/2/artist/?query=" + query + "&fmt=json&limit=10"
	body, err := makeMusicBrainzRequest(ctx, client, endpoint)
	if err != nil { return false, err }
	var response mbArtistSearchResponse
	if err := util.ParseResp(body, &response); err != nil { return false, err }
	for _, candidate := range response.Artists {
		if normalizeMBText(candidate.Name) == normalizeMBText(name) { return true, nil }
	}
	return false, nil
}

// ResearchMusicBrainzArtistCredit evaluates possible artist groupings without
// changing the supplied credit. It returns the original credit whenever
// MusicBrainz cannot complete verification.
func ResearchMusicBrainzArtistCredit(ctx context.Context, client *util.HttpClient, credit string) ([]string, bool, string) {
	credit = strings.TrimSpace(credit)
	if credit == "" { return nil, false, "" }
	track := &models.Track{Artist: credit, MainArtist: credit, Artists: []string{credit}}
	return verifyYTMusicArtistCredit(ctx, client, track)
}

// verifyYTMusicArtistCredit never assumes a separator means multiple artists.
// It first checks the complete name, then checks each component only when the
// combined name is not present in MusicBrainz.
func verifyYTMusicArtistCredit(ctx context.Context, client *util.HttpClient, track *models.Track) ([]string, bool, string) {
	return verifyYTMusicArtistCreditWithLookup(ctx, track, func(ctx context.Context, name string) (bool, error) {
		return VerifyMusicBrainzArtistName(ctx, client, name)
	})
}

func verifyYTMusicArtistCreditWithLookup(ctx context.Context, track *models.Track, verify func(context.Context, string) (bool, error)) ([]string, bool, string) {
	if track == nil {
		return nil, false, ""
	}
	joinedCredit := strings.TrimSpace(track.Artist)
	if joinedCredit == "" && len(track.Artists) == 0 {
		return nil, false, ""
	}

	// Keep the provider's original joined credit as the source of truth for
	// punctuation. Its pre-split Artists array may already have split a real
	// artist name (for example, "Aiobahn +81") into separate entries.
	sources := []string{joinedCredit}
	if joinedCredit == "" {
		sources = append([]string(nil), track.Artists...)
	}
	if len(sources) == 1 && len(track.Artists) > 1 && !ytmusicCollaborationSeparator.MatchString(joinedCredit) {
		sources = append([]string(nil), track.Artists...)
	}

	reasons := make([]string, 0)
	hadLookupError := false
	lookupCache := make(map[string]struct {
		found bool
		err error
	})
	lookup := func(name string) (bool, error) {
		name = strings.TrimSpace(name)
		key := normalizeMBText(name)
		if cached, ok := lookupCache[key]; ok {
			return cached.found, cached.err
		}
		found, err := verify(ctx, name)
		lookupCache[key] = struct {
			found bool
			err error
		}{found: found, err: err}
		if err != nil {
			hadLookupError = true
			reasons = append(reasons, "MusicBrainz could not verify artist "+name+": "+err.Error())
		}
		return found, err
	}

	// A complete, MusicBrainz-verified credit always takes precedence over
	// punctuation-based segmentation. This is essential for legitimate names
	// such as "MYTH & ROID" that contain collaboration-looking separators.
	if len(sources) == 1 && !ytmusicFeatureSeparator.MatchString(joinedCredit) {
		if found, err := lookup(joinedCredit); found && err == nil {
			return []string{joinedCredit}, false, ""
		}
	}

	// Find the segmentation with the fewest verified artists. Candidate
	// names are reconstructed with their exact original join phrases, so
	// "Aiobahn +81" is tested as a single name before "Aiobahn" and "81".
	resolvePunctuationCredit := func(credit string) ([]string, bool) {
		matches := ytmusicCollaborationSeparator.FindAllStringIndex(credit, -1)
		if len(matches) == 0 {
			found, err := lookup(credit)
			return []string{credit}, found && err == nil
		}
		parts := make([]string, 0, len(matches)+1)
		joins := make([]string, 0, len(matches))
		last := 0
		for _, match := range matches {
			parts = append(parts, strings.TrimSpace(credit[last:match[0]]))
			joins = append(joins, credit[match[0]:match[1]])
			last = match[1]
		}
		parts = append(parts, strings.TrimSpace(credit[last:]))
		for _, part := range parts {
			if part == "" {
				return nil, false
			}
		}

		type solution struct {
			names []string
			ok bool
		}
		memo := make(map[int]solution)
		visited := make(map[int]bool)
		var solve func(int) solution
		solve = func(index int) solution {
			if index == len(parts) {
				return solution{ok: true}
			}
			if visited[index] {
				return memo[index]
			}
			visited[index] = true
			best := solution{}
			for next := len(parts); next > index; next-- {
				candidate := parts[index]
				for joinIndex := index; joinIndex < next-1; joinIndex++ {
					candidate += joins[joinIndex] + parts[joinIndex+1]
				}
				found, err := lookup(candidate)
				if err != nil || !found {
					continue
				}
				tail := solve(next)
				if !tail.ok {
					continue
				}
				names := append([]string{candidate}, tail.names...)
				if !best.ok || len(names) < len(best.names) {
					best = solution{names: names, ok: true}
				}
			}
			memo[index] = best
			return best
		}
		result := solve(0)
		return result.names, result.ok
	}

	resolved := make([]string, 0)
	for _, source := range sources {
		source = strings.TrimSpace(source)
		if source == "" {
			continue
		}
		featureParts := ytmusicFeatureSeparator.Split(source, -1)
		for _, rawPart := range featureParts {
			part := strings.TrimSpace(rawPart)
			if part == "" {
				continue
			}
			if ytmusicCollaborationSeparator.MatchString(part) {
				names, ok := resolvePunctuationCredit(part)
				if !ok {
					reasons = append(reasons, "MusicBrainz could not verify a complete artist-credit segmentation for "+part)
					if hadLookupError {
						message := "MusicBrainz artist verification was temporarily unavailable; the original artist credit was preserved"
						if len(reasons) > 0 { message += ": " + strings.Join(reasons, "; ") }
						if joinedCredit != "" { return []string{joinedCredit}, true, message }
						return append([]string(nil), track.Artists...), true, message
					}
					if joinedCredit != "" {
						return []string{joinedCredit}, true, strings.Join(reasons, "; ")
					}
					return []string{part}, true, strings.Join(reasons, "; ")
				}
				resolved = append(resolved, names...)
				continue
			}
			// A featured entry or a provider-supplied separate artist must
			// be verified; a lone, unsplit provider credit remains untouched.
			mustVerify := len(featureParts) > 1 || len(sources) > 1 || len(track.Artists) > 1
			if mustVerify {
				found, err := lookup(part)
				if err != nil || !found {
					if err == nil {
						reasons = append(reasons, "MusicBrainz could not find artist "+part)
					}
					if joinedCredit != "" {
						return []string{joinedCredit}, true, strings.Join(reasons, "; ")
					}
					return []string{part}, true, strings.Join(reasons, "; ")
				}
			}
			resolved = append(resolved, part)
		}
	}

	// A provider outage (including HTTP 503) is not evidence that an artist
	// name is invalid. Preserve the complete source credit and require review
	// rather than accepting a partial segmentation based on incomplete lookups.
	if hadLookupError {
		message := "MusicBrainz artist verification was temporarily unavailable; the original artist credit was preserved"
		if len(reasons) > 0 { message += ": " + strings.Join(reasons, "; ") }
		if joinedCredit != "" { return []string{joinedCredit}, true, message }
		return append([]string(nil), track.Artists...), true, message
	}

	unique := make([]string, 0, len(resolved))
	seen := map[string]bool{}
	for _, name := range resolved {
		key := normalizeMBText(name)
		if key != "" && !seen[key] {
			seen[key] = true
			unique = append(unique, name)
		}
	}
	if hadLookupError && len(unique) == 0 {
		return []string{joinedCredit}, true, strings.Join(reasons, "; ")
	}
	return unique, false, ""
}

type mbRecordingSearchResponse struct {
	Recordings []mbRecordingSearchResult `json:"recordings"`
}

type mbRecordingSearchResult struct {
	ID               string              `json:"id"`
	Title            string              `json:"title"`
	Length           int                 `json:"length"`
	ArtistCredit     []mbArtistCredit    `json:"artist-credit"`
	FirstReleaseDate string              `json:"first-release-date"`
}

type mbArtistCredit struct {
	Name       string   `json:"name"`
	JoinPhrase string   `json:"joinphrase"`
	Artist     mbArtist `json:"artist"`
}

type mbArtist struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	SortName string `json:"sort-name"`
	Aliases []mbAlias `json:"aliases"`
}

type mbAlias struct {
	Name string `json:"name"`
	Locale string `json:"locale"`
	Type string `json:"type"`
	Primary bool `json:"primary"`
}

type mbRecordingDetails struct {
	ID               string          `json:"id"`
	Title            string          `json:"title"`
	Length           int             `json:"length"`
	FirstReleaseDate string          `json:"first-release-date"`
	ISRCs            []string        `json:"isrcs"`
	Tags             []mbTag         `json:"tags"`
	Aliases []mbAlias `json:"aliases"`
	ArtistCredit     []mbArtistCredit `json:"artist-credit"`
	Releases         []ytMBRelease     `json:"releases"`
}

type mbTag struct {
	Count int    `json:"count"`
	Name  string `json:"name"`
}

type ytMBRelease struct {
	ID           string          `json:"id"`
	Title        string          `json:"title"`
	Date         string          `json:"date"`
	Country      string          `json:"country"`
	Status       string          `json:"status"`
	ArtistCredit []mbArtistCredit `json:"artist-credit"`
	ReleaseGroup struct {
		ID          string `json:"id"`
		PrimaryType string `json:"primary-type"`
	} `json:"release-group"`
	Media []mbMedia `json:"media"`
}

type mbCoverArtArchiveResponse struct {
	Images []mbCoverArtArchiveImage `json:"images"`
}

type mbCoverArtArchiveImage struct {
	Front bool `json:"front"`
	Image string `json:"image"`
	Thumbnails map[string]string `json:"thumbnails"`
}

type mbMedia struct {
	Position   int       `json:"position"`
	Format     string    `json:"format"`
	TrackCount int       `json:"track-count"`
	Tracks     []mbTrack `json:"tracks"`
}

type mbTrack struct {
	ID       string         `json:"id"`
	Number   string         `json:"number"`
	Position int            `json:"position"`
	Recording mbTrackRecording `json:"recording"`
}

type mbTrackRecording struct {
	ID string `json:"id"`
}

// EnrichYTMusicMetadata enriches YouTube Music tracks with verified MusicBrainz metadata.
// A reliable recording match is authoritative for release-level album and artwork data.
func EnrichYTMusicMetadata(httpClient *util.HttpClient, tracks []*models.Track) {
	if httpClient == nil {
		return
	}
	enriched := 0
	for _, track := range tracks {
		if track == nil || strings.TrimSpace(track.Title) == "" || strings.TrimSpace(track.Artist) == "" {
			continue
		}
		if needsArtistCreditVerification(track) {
			resolvedArtists, needsReview, reason := verifyYTMusicArtistCredit(context.Background(), httpClient, track)
			if len(resolvedArtists) > 0 {
				track.Artists = resolvedArtists
				track.MainArtist = resolvedArtists[0]
			}
			track.ArtistCreditNeedsReview = needsReview
			track.ArtistCreditReviewReason = reason
			if needsReview {
				slog.Warn("artist credit may contain mistakes", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID, "reason", reason)
			}
		}
		if hasCompleteMusicBrainzMetadata(track) {
			continue
		}

		slog.Info("enriching YouTube Music track metadata", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID)

		// Reuse a known recording ID; otherwise find an exact, version-safe match.
		mbid := track.MusicBrainzTrackID
		if mbid == "" {
			var err error
			mbid, err = findMusicBrainzRecording(httpClient, track)
			// MusicBrainz permits one request per second, including unsuccessful searches.
			time.Sleep(time.Second)
			if err != nil {
				slog.Debug("MusicBrainz match not found for YouTube Music track", "title", track.Title, "artist", track.Artist, "err", err)
				continue
			}
		}
		details, err := fetchMusicBrainzRecording(httpClient, mbid)
		time.Sleep(time.Second)
		if err != nil {
			slog.Warn("MusicBrainz metadata lookup failed", "title", track.Title, "artist", track.Artist, "err", err)
			continue
		}
		mergeMissingMusicBrainzMetadata(track, details)
		if release := chooseMusicBrainzRelease(details.Releases, track.Album, details.ID); release != nil {
			coverURL, coverErr := fetchMusicBrainzCoverArt(httpClient, release.ID)
			time.Sleep(time.Second)
			if coverErr != nil {
				slog.Debug("MusicBrainz cover art lookup failed", "release_id", release.ID, "err", coverErr)
			} else if coverURL != "" {
				track.CoverURL = coverURL
			}
		}
		enriched++
	}
	slog.Info("MusicBrainz missing-tag enrichment finished", "enriched_tracks", enriched, "checked_tracks", len(tracks))
}

func needsArtistCreditVerification(track *models.Track) bool {
	if track == nil { return false }
	credits := append([]string(nil), track.Artists...)
	if len(credits) == 0 { credits = []string{track.Artist} }
	if len(track.Artists) > 1 { return true }
	if ytmusicFeatureSeparator.MatchString(track.Artist) || ytmusicCollaborationSeparator.MatchString(track.Artist) { return true }
	for _, credit := range credits {
		if ytmusicFeatureSeparator.MatchString(credit) || ytmusicCollaborationSeparator.MatchString(credit) { return true }
	}
	return false
}

func hasCompleteMusicBrainzMetadata(track *models.Track) bool {
	if track == nil {
		return false
	}

	// TrackTotal is the number of entries on the matched medium. DiscTotal is
	// the number of media in the matched release. Require positions only when
	// MusicBrainz confirms that the release structure makes them meaningful.
	trackNumberRequired := track.TrackTotal > 1 || track.DiscTotal > 1
	discNumberRequired := track.DiscTotal > 1

	return track.MusicBrainzTrackID != "" && track.OriginalDate != "" && track.OriginalYear != 0 &&
		(!trackNumberRequired || track.TrackNumber != 0) &&
		(!discNumberRequired || track.DiscNumber != 0) &&
		track.Genres != "" && track.MusicBrainzAlbumID != "" &&
		track.MusicBrainzArtistID != ""
}

func findMusicBrainzRecording(httpClient *util.HttpClient, track *models.Track) (string, error) {
	artist := track.MainArtist
	if artist == "" {
		artist = track.Artist
	}
	query := fmt.Sprintf(`recording:"%s" AND artist:"%s"`, track.Title, artist)
	endpoint := "https://musicbrainz.org/ws/2/recording/?query=" + url.QueryEscape(query) + "&fmt=json&limit=10"
	body, err := makeMusicBrainzRequest(context.Background(), httpClient, endpoint)
	if err != nil {
		return "", err
	}
	var response mbRecordingSearchResponse
	if err := util.ParseResp(body, &response); err != nil {
		return "", err
	}

	bestID := bestMusicBrainzSearchResult(response.Recordings, track)
	if bestID == "" {
		return "", fmt.Errorf("no unambiguous exact title, artist and duration match found")
	}
	return bestID, nil
}


func bestMusicBrainzSearchResult(candidates []mbRecordingSearchResult, track *models.Track) string {
	if track == nil {
		return ""
	}
	artist := track.MainArtist
	if artist == "" {
		artist = track.Artist
	}
	bestID := ""
	bestDurationDelta := int(^uint(0) >> 1)
	ambiguous := false
	for _, candidate := range candidates {
		if candidate.ID == "" || normalizeMBText(candidate.Title) != normalizeMBText(track.Title) {
			continue
		}
		if !musicBrainzArtistMatches(candidate.ArtistCredit, artist) {
			continue
		}
		durationDelta := 0
		if track.Duration > 0 && candidate.Length > 0 {
			durationDelta = absInt(track.Duration - candidate.Length)
			// Reject likely live/remix/alternate recordings rather than enriching
			// a different version of the song.
			if durationDelta > 15000 {
				continue
			}
		}
		if bestID == "" || durationDelta < bestDurationDelta {
			bestID = candidate.ID
			bestDurationDelta = durationDelta
			ambiguous = false
		} else if durationDelta == bestDurationDelta {
			ambiguous = true
		}
	}
	if ambiguous {
		return ""
	}
	return bestID
}

func fetchMusicBrainzRecording(httpClient *util.HttpClient, mbid string) (*mbRecordingDetails, error) {
	return fetchMusicBrainzRecordingContext(context.Background(), httpClient, mbid)
}

func fetchMusicBrainzRecordingContext(ctx context.Context, httpClient *util.HttpClient, mbid string) (*mbRecordingDetails, error) {
	endpoint := "https://musicbrainz.org/ws/2/recording/" + url.PathEscape(mbid) +
		"?inc=artists+releases+artist-credits+tags+isrcs+media+release-groups+aliases&fmt=json"
	body, err := makeMusicBrainzRequest(ctx, httpClient, endpoint)
	if err != nil {
		return nil, err
	}
	var details mbRecordingDetails
	if err := util.ParseResp(body, &details); err != nil {
		return nil, err
	}
	return &details, nil
}

// fetchMusicBrainzCoverArt returns the original-resolution front image for a
// specific MusicBrainz release. An absent archive image leaves provider art intact.
func fetchMusicBrainzCoverArt(httpClient *util.HttpClient, releaseID string) (string, error) {
	if httpClient == nil || strings.TrimSpace(releaseID) == "" {
		return "", nil
	}
	endpoint := "https://coverartarchive.org/release/" + url.PathEscape(releaseID)
	body, err := httpClient.MakeRequest("GET", endpoint, nil, nil)
	if err != nil {
		return "", err
	}
	var response mbCoverArtArchiveResponse
	if err := util.ParseResp(body, &response); err != nil {
		return "", err
	}
	return bestMusicBrainzCoverArtURL(response.Images), nil
}

func bestMusicBrainzCoverArtURL(images []mbCoverArtArchiveImage) string {
	for _, image := range images {
		if image.Front {
			if value := strings.TrimSpace(image.Image); value != "" { return value }
			if value := strings.TrimSpace(image.Thumbnails["large"]); value != "" { return value }
			if value := strings.TrimSpace(image.Thumbnails["500"]); value != "" { return value }
		}
	}
	for _, image := range images {
		if value := strings.TrimSpace(image.Image); value != "" { return value }
		if value := strings.TrimSpace(image.Thumbnails["large"]); value != "" { return value }
		if value := strings.TrimSpace(image.Thumbnails["500"]); value != "" { return value }
	}
	return ""
}

func firstNonEmptyMetadataAlternative(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" { return value }
	}
	return ""
}

func mergeMissingMusicBrainzMetadata(track *models.Track, details *mbRecordingDetails) {
	if track == nil || details == nil {
		return
	}
	if track.MusicBrainzTrackID == "" {
		track.MusicBrainzTrackID = details.ID
	}
	originalTitle := firstNonEmptyMetadataAlternative(track.OriginalTitle, track.CleanTitle, track.Title)
	originalArtist := firstNonEmptyMetadataAlternative(track.OriginalArtist, track.Artist)
	if track.TitleTranslated == "" {
		track.TitleTranslated = preferredEnglishAlias(details.Aliases, originalTitle)
	}
	if len(details.ArtistCredit) > 0 && track.ArtistTranslated == "" {
		track.ArtistTranslated = preferredEnglishAlias(details.ArtistCredit[0].Artist.Aliases, originalArtist)
	}
	// The recording has already passed exact title, artist and duration
	// matching, so use MusicBrainz's canonical recording title and artist
	// credit for the embedded tags.
	if title := strings.TrimSpace(details.Title); title != "" {
		if override := strings.TrimSpace(track.TitleManualOverride); override != "" {
			// A user's explicit complete-title override outranks provider and
			// MusicBrainz titles; enrichment may fill other tags but must not
			// silently rewrite the manually approved title.
			track.Title = override
		} else if track.OriginalTitle != "" {
			track.Title = track.OriginalTitle
			if suffix := strings.TrimSpace(track.TitleDisplaySuffix); suffix != "" {
				track.Title += " - " + suffix
			}
		} else {
			track.Title = title
		}
		track.CleanTitle = title
	}
	if names, credit := musicBrainzArtistCredit(details.ArtistCredit); len(names) > 0 {
		if track.OriginalArtist != "" {
			track.Artist = track.OriginalArtist
			if suffix := strings.TrimSpace(track.ArtistDisplaySuffix); suffix != "" {
				track.Artist += " - " + suffix
			}
		} else {
			track.Artist = credit
		}
		track.Artists = append([]string(nil), names...)
		// Keep the full joined artist credit for tags/display, but use the
		// first MusicBrainz-verified artist as the main artist for storage paths.
		track.MainArtist = names[0]
	}
	if track.OriginalDate == "" {
		track.OriginalDate = details.FirstReleaseDate
	}
	if track.OriginalYear == 0 && len(details.FirstReleaseDate) >= 4 {
		if year, err := strconv.Atoi(details.FirstReleaseDate[:4]); err == nil {
			track.OriginalYear = year
		}
	}
	if track.Duration == 0 {
		track.Duration = details.Length
	}
	if len(track.ISRCs) == 0 {
		track.ISRCs = append([]string(nil), details.ISRCs...)
	}
	if track.Genres == "" {
		track.Genres = musicBrainzGenres(details.Tags, 3)
	}
	if len(details.ArtistCredit) > 0 {
		primary := details.ArtistCredit[0].Artist
		if track.MusicBrainzArtistID == "" {
			track.MusicBrainzArtistID = primary.ID
		}
		if track.MainArtistID == "" {
			track.MainArtistID = primary.ID
		}
		if track.ArtistSort == "" {
			track.ArtistSort = primary.SortName
		}
	}
	if len(details.Releases) == 0 {
		return
	}

	release := chooseMusicBrainzRelease(details.Releases, track.Album, details.ID)
	if release == nil {
		return
	}
	// Keep the matched release title as the album value regardless of
	// release type. Singles may therefore have their own album-named folder;
	// avoiding release-type classification keeps folder placement predictable.
	if strings.TrimSpace(release.Title) != "" {
		track.Album = release.Title
	}
	if track.MusicBrainzAlbumID == "" {
		track.MusicBrainzAlbumID = release.ID
	}
	if track.ReleaseCountry == "" {
		track.ReleaseCountry = release.Country
	}
	if track.ReleaseStatus == "" {
		track.ReleaseStatus = release.Status
	}
	if track.ReleaseType == "" {
		track.ReleaseType = release.ReleaseGroup.PrimaryType
	}
	if track.MusicBrainzReleaseGroupID == "" {
		track.MusicBrainzReleaseGroupID = release.ReleaseGroup.ID
	}
	if names, credit := musicBrainzArtistCredit(release.ArtistCredit); len(names) > 0 {
		track.AlbumArtist = credit
	}
	for _, media := range release.Media {
		for _, item := range media.Tracks {
			if item.Recording.ID != details.ID && item.ID != details.ID {
				continue
			}
			if track.TrackNumber == 0 {
				track.TrackNumber = item.Position
				if track.TrackNumber == 0 {
					track.TrackNumber, _ = strconv.Atoi(item.Number)
				}
			}
			if track.DiscNumber == 0 {
				track.DiscNumber = media.Position
			}
			if track.TrackTotal == 0 {
				track.TrackTotal = media.TrackCount
			}
			if track.DiscTotal == 0 {
				track.DiscTotal = len(release.Media)
			}
			if track.Media == "" {
				track.Media = media.Format
			}
			if track.MusicBrainzReleaseTrackID == "" {
				track.MusicBrainzReleaseTrackID = item.ID
			}
			return
		}
	}
}

func chooseMusicBrainzRelease(releases []ytMBRelease, album, recordingID string) *ytMBRelease {
	var fallback *ytMBRelease
	for i := range releases {
		release := &releases[i]
		containsRecording := false
		for _, media := range release.Media {
			for _, track := range media.Tracks {
				if track.Recording.ID == recordingID {
					containsRecording = true
					break
				}
			}
			if containsRecording {
				break
			}
		}
		// Only use a release when its track listing confirms this recording.
		if !containsRecording {
			continue
		}
		if album != "" && normalizeMBText(release.Title) == normalizeMBText(album) {
			return release
		}
		if fallback == nil {
			fallback = release
		}
	}
	return fallback
}

func musicBrainzArtistCredit(credits []mbArtistCredit) ([]string, string) {
	names := make([]string, 0, len(credits))
	var credit strings.Builder
	for _, item := range credits {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = strings.TrimSpace(item.Artist.Name)
		}
		if name == "" {
			continue
		}
		names = append(names, name)
		credit.WriteString(name)
		credit.WriteString(item.JoinPhrase)
	}
	return names, strings.TrimSpace(credit.String())
}

func musicBrainzArtistMatches(credits []mbArtistCredit, artist string) bool {
	artist = normalizeMBText(artist)
	for _, credit := range credits {
		if normalizeMBText(credit.Name) == artist || normalizeMBText(credit.Artist.Name) == artist {
			return true
		}
	}
	return false
}

func musicBrainzGenres(tags []mbTag, limit int) string {
	if len(tags) == 0 {
		return ""
	}
	ordered := append([]mbTag(nil), tags...)
	for i := 0; i < len(ordered); i++ {
		for j := i + 1; j < len(ordered); j++ {
			if ordered[j].Count > ordered[i].Count {
				ordered[i], ordered[j] = ordered[j], ordered[i]
			}
		}
	}
	out := make([]string, 0, limit)
	for _, tag := range ordered {
		name := strings.TrimSpace(tag.Name)
		if name == "" {
			continue
		}
		out = append(out, name)
		if len(out) == limit {
			break
		}
	}
	return strings.Join(out, "; ")
}

func normalizeMBText(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
