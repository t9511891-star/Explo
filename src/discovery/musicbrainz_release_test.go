package discovery

import (
 "strings"
 "testing"
)

func TestMusicBrainzReleaseEndpointRequestsReleaseGroupClassification(t *testing.T) {
 endpoint := musicBrainzReleaseEndpoint("123e4567-e89b-12d3-a456-426614174000")
 if !strings.Contains(endpoint, "inc=artists+recordings+artist-credits+release-groups") {
  t.Fatalf("release lookup must request release-group data, got %q", endpoint)
 }
 if !strings.Contains(endpoint, "/release/123e4567-e89b-12d3-a456-426614174000?") {
  t.Fatalf("release lookup endpoint lost release UUID: %q", endpoint)
 }
}
