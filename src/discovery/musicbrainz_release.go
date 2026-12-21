package discovery

import (
 "context"
 "fmt"
 "net/url"
 "regexp"
 "strings"
 "explo/src/util"
)

var musicBrainzReleaseUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// FetchMusicBrainzRelease retrieves one release using the same process-wide
// MusicBrainz pacing and retry policy as all other discovery lookups.
func FetchMusicBrainzRelease(ctx context.Context, client *util.HttpClient, releaseID string) ([]byte, error) {
 releaseID = strings.TrimSpace(releaseID)
 if !musicBrainzReleaseUUID.MatchString(releaseID) {
  return nil, fmt.Errorf("a valid MusicBrainz release UUID is required")
 }
 endpoint := "https://musicbrainz.org/ws/2/release/" + url.PathEscape(releaseID) + "?inc=artists+recordings+artist-credits&fmt=json"
 return makeMusicBrainzRequest(ctx, client, endpoint)
}
