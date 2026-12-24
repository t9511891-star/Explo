package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func singleCollectionIDFromMetadataJSON(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var probe struct {
		Format struct {
			Tags map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct {
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal([]byte(raw), &probe); err != nil {
		return ""
	}
	read := func(tags map[string]string) string {
		for key, value := range tags {
			normalized := strings.ToLower(strings.TrimSpace(key))
			normalized = strings.ReplaceAll(normalized, "-", "_")
			normalized = strings.ReplaceAll(normalized, " ", "_")
			if normalized == "explo_single_collection_id" {
				return strings.TrimSpace(value)
			}
		}
		return ""
	}
	if value := read(probe.Format.Tags); value != "" {
		return value
	}
	for _, stream := range probe.Streams {
		if value := read(stream.Tags); value != "" {
			return value
		}
	}
	return ""
}

func singleCollectionIdentity(artistMusicBrainzID string, artistID int64) string {
	artistMusicBrainzID = strings.ToLower(strings.TrimSpace(artistMusicBrainzID))
	if releaseIDPattern.MatchString(artistMusicBrainzID) {
		return "mbid:" + artistMusicBrainzID
	}
	if artistID <= 0 {
		return ""
	}
	digest := sha256.Sum256([]byte("explo-single-collection-v1:" + strconv.FormatInt(artistID, 10)))
	return "explo-artist:" + hex.EncodeToString(digest[:16])
}

func verifiedSingleCollectionID(indexed indexedAudio) (string, bool, error) {
	if !strings.EqualFold(strings.TrimSpace(indexed.ReleaseType), "Single") ||
		strings.TrimSpace(indexed.ExploVerified) != "1" ||
		!strings.EqualFold(strings.TrimSpace(indexed.ExploVerificationMethod), "musicbrainz-release-review") ||
		!releaseIDPattern.MatchString(strings.TrimSpace(indexed.MusicBrainzAlbumID)) {
		return "", false, nil
	}
	collectionID := strings.TrimSpace(indexed.ExploSingleCollectionID)
	if collectionID == "" {
		return "", false, nil
	}
	valid := false
	if strings.HasPrefix(collectionID, "mbid:") {
		valid = releaseIDPattern.MatchString(strings.TrimPrefix(collectionID, "mbid:"))
	} else if strings.HasPrefix(collectionID, "explo-artist:") {
		suffix := strings.TrimPrefix(collectionID, "explo-artist:")
		valid = len(suffix) == 32
		for _, char := range suffix {
			if (char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') {
				continue
			}
			valid = false
			break
		}
	}
	if !valid {
		return "", true, fmt.Errorf("verified Single has an invalid EXPLO_SINGLE_COLLECTION_ID")
	}
	return collectionID, true, nil
}

func verifiedTrackAssociationMatches(review AlbumReleaseReview, requestedAlbumID int64, currentAlbumID sql.NullInt64, currentReleaseID string) bool {
	isSingleRelease := strings.EqualFold(strings.TrimSpace(strings.SplitN(review.ReleaseType, " (", 2)[0]), "Single")
	if isSingleRelease {
		albumAssociationMatches := currentAlbumID.Valid && currentAlbumID.Int64 == requestedAlbumID
		standalone := !currentAlbumID.Valid || currentAlbumID.Int64 == 0
		return (albumAssociationMatches || standalone) &&
			strings.EqualFold(strings.TrimSpace(currentReleaseID), strings.TrimSpace(review.ReleaseID))
	}
	return currentAlbumID.Valid && currentAlbumID.Int64 == requestedAlbumID
}

func persistSingleCollectionIdentities(ctx context.Context, tx *sql.Tx, review AlbumReleaseReview) error {
	if tx == nil {
		return fmt.Errorf("verification transaction is unavailable")
	}
	for _, track := range review.Tracks {
		if track.TrackID <= 0 || track.PrimaryArtistCatalogueID <= 0 || strings.TrimSpace(track.PrimaryArtist) == "" {
			return fmt.Errorf("track %d has no confirmed primary artist identity", track.TrackID)
		}
		var currentArtistID int64
		var currentArtistName, currentArtistMBID string
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(t.main_artist_id,0),COALESCE(a.name,''),COALESCE(a.musicbrainz_artist_id,'') FROM music_tracks t LEFT JOIN music_artists a ON a.artist_id=t.main_artist_id WHERE t.track_id=? AND t.is_missing=0 FOR UPDATE`, track.TrackID).Scan(&currentArtistID, &currentArtistName, &currentArtistMBID)
		if err != nil {
			return fmt.Errorf("recheck primary artist for track %d: %w", track.TrackID, err)
		}
		if currentArtistID != track.PrimaryArtistCatalogueID || !strings.EqualFold(strings.TrimSpace(currentArtistName), strings.TrimSpace(track.PrimaryArtist)) {
			return fmt.Errorf("the primary artist changed after release review; review the single again")
		}
		effectiveArtistMBID := currentArtistMBID
		if effectiveArtistMBID != "" && !strings.EqualFold(effectiveArtistMBID, track.PrimaryArtistMusicBrainzID) {
			return fmt.Errorf("the primary artist MusicBrainz identity changed after release review; review the single again")
		}
		if effectiveArtistMBID == "" && releaseIDPattern.MatchString(strings.TrimSpace(track.PrimaryArtistMusicBrainzID)) {
			effectiveArtistMBID = track.PrimaryArtistMusicBrainzID
		}
		expected := singleCollectionIdentity(effectiveArtistMBID, currentArtistID)
		var persistedBefore string
		persistedErr := tx.QueryRowContext(ctx, "SELECT collection_id FROM music_artist_single_collection_ids WHERE artist_id=? FOR UPDATE", currentArtistID).Scan(&persistedBefore)
		if persistedErr == nil {
			if persistedBefore != track.SingleCollectionID {
				return fmt.Errorf("the persisted Singles collection identity conflicts with the reviewed artist")
			}
			expected = persistedBefore
		} else if persistedErr != sql.ErrNoRows {
			return fmt.Errorf("load persisted Singles collection identity: %w", persistedErr)
		} else if review.Decision == "verified" && strings.TrimSpace(track.ExistingSingleCollectionID) != "" && track.SingleCollectionID == track.ExistingSingleCollectionID {
			existing := strings.TrimSpace(track.ExistingSingleCollectionID)
			if strings.HasPrefix(existing, "explo-artist:") || (strings.HasPrefix(existing, "mbid:") && strings.EqualFold(strings.TrimPrefix(existing, "mbid:"), effectiveArtistMBID)) {
				expected = existing
			}
		}
		if expected == "" || track.SingleCollectionID != expected {
			return fmt.Errorf("the Singles collection identity changed after release review; review the single again")
		}
		if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO music_artist_single_collection_ids (artist_id,collection_id) VALUES (?,?)`, currentArtistID, expected); err != nil {
			return fmt.Errorf("persist Singles collection identity: %w", err)
		}
		var persisted string
		if err := tx.QueryRowContext(ctx, "SELECT collection_id FROM music_artist_single_collection_ids WHERE artist_id=? FOR UPDATE", currentArtistID).Scan(&persisted); err != nil {
			return fmt.Errorf("verify persisted Singles collection identity: %w", err)
		}
		if persisted != expected {
			return fmt.Errorf("the persisted Singles collection identity conflicts with the reviewed artist")
		}
	}
	return nil
}
