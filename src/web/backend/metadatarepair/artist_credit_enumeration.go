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
func artistCreditNeedsReview(complete bool, candidateCount int) bool {
	return complete && candidateCount == 0
}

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
			// A MusicBrainz outage is not evidence that the file's artist credit
			// is wrong. Keep incomplete research visible as a transient state, but
			// do not repeatedly raise it as a metadata-integrity finding.
			"needs_review": artistCreditNeedsReview(complete, len(candidates)),
			"research_incomplete": !complete,
			"reason": reason,
		}
	}
	return map[string]any{"path": relativePath, "credits": out}, nil
}
