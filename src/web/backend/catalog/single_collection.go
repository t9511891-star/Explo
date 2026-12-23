package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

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
		if expected == "" || track.SingleCollectionID != expected {
			return fmt.Errorf("the Singles collection identity changed after release review; review the single again")
		}
		if strings.HasPrefix(expected, "explo-artist:") {
			if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO music_artist_single_collection_ids (artist_id,collection_id) VALUES (?,?)`, currentArtistID, expected); err != nil {
				return fmt.Errorf("persist fallback Singles collection identity: %w", err)
			}
			var persisted string
			if err := tx.QueryRowContext(ctx, "SELECT collection_id FROM music_artist_single_collection_ids WHERE artist_id=? FOR UPDATE", currentArtistID).Scan(&persisted); err != nil {
				return fmt.Errorf("verify persisted Singles collection identity: %w", err)
			}
			if persisted != expected {
				return fmt.Errorf("the persisted Singles collection identity conflicts with the reviewed artist")
			}
		}
	}
	return nil
}
