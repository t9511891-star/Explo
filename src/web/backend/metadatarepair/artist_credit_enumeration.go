package metadatarepair

import (
	"context"
	"strings"

	"explo/src/discovery"
	"explo/src/util"
)

// ResearchArtistCreditAlternatives independently enumerates verified
// interpretations of the track and album-artist credits. It is read-only;
// incomplete MusicBrainz research never returns a partial candidate list.
func (s Service) ResearchArtistCreditAlternatives(ctx context.Context, relativePath string) (map[string]any, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return nil, err }
	current, err := s.readTags(ctx, target)
	if err != nil { return nil, err }
	client := util.NewHttp(util.HttpClientConfig{Timeout: 45})
	credits := map[string]string{
		"artist": strings.TrimSpace(current["artist"]),
		"album_artist": strings.TrimSpace(current["album_artist"]),
	}
	out := make(map[string]any, len(credits))
	for field, credit := range credits {
		if credit == "" { continue }
		candidates, complete, reason := discovery.EnumerateMusicBrainzArtistCredit(ctx, client, credit)
		out[field] = map[string]any{
			"original": credit,
			"candidates": candidates,
			"complete": complete,
			"needs_review": !complete || len(candidates) == 0,
			"reason": reason,
		}
	}
	return map[string]any{"path": relativePath, "credits": out}, nil
}
