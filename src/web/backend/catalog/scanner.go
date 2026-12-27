package catalog

import (
	"context"
	"errors"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"explo/src/audioformats"
	"explo/src/discovery"
	"explo/src/util"
	"explo/src/web/backend/tenant"
)


type audioProbe struct {
	RawMetadata string `json:"-"`
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		CodecType string            `json:"codec_type"`
		Duration  string            `json:"duration"`
		Tags      map[string]string `json:"tags"`
	} `json:"streams"`
}

type artistCredit struct {
	Name string
	Role string
}

type indexedAudio struct {
	Title                string
	OriginalTitle         string
	MusicBrainzArtistIDs string
	ArtistCredit         string
	Artists              []artistCredit
	Album                string
	AlbumTranslated string
	AlbumRomanized string
	AlbumArtistCredit    string
	AlbumArtists         []artistCredit
	ReleaseType string
	ExploVerified string
	ExploVerificationMethod string
	ExploSingleCollectionID string
	PreferredAlbumPreferenceID string
	CoverRelationID string
	CoverApproved bool
	CoverOriginalTitle string
	CoverOriginalArtistCredit string
	CoverOriginalArtistIDs string
	CoverOriginalRecordingID string
	ReleaseYear          int
	DurationMS           int64
	TrackNumber          int
	DiscNumber           int
	BPM                  int
	TrackGain            *float64
	TrackPeak            *float64
	AlbumGain            *float64
	AlbumPeak            *float64
	MusicBrainzTrackID   string
	MusicBrainzReleaseTrackID string
	MusicBrainzRecording string
	MusicBrainzAlbumID   string
	MusicBrainzGroupID   string
	MusicBrainzArtistID  string
	MusicBrainzAlbumArtistID string
	MusicBrainzAlbumArtistIDs string
	TitleTranslated string
	TitleRomanized string
	ArtistTranslated string
	ArtistRomanized string
	OriginalDate string
	Genres string
	ISRCsJSON string
	Media string
	TrackTotal int
	DiscTotal int
	ArtistCreditNeedsReview bool
	ArtistCreditReviewReason string
	RawMetadata string
}

func (m *Manager) runScan(ctx context.Context, env tenant.Environment, scanID int64) error {
	if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_catalog_scans SET status = 'running', started_at = NOW() WHERE scan_id = ?", scanID); err != nil {
		return fmt.Errorf("mark catalogue scan running: %w", err)
	}

	files, _, traversalErrors, err := audioformats.WalkAudioFiles(ctx, env.MusicRoot)
	if err != nil {
		return fmt.Errorf("walk tenant music library: %w", err)
	}
	if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_catalog_scans SET total_files = ? WHERE scan_id = ?", len(files), scanID); err != nil {
		return fmt.Errorf("set catalogue scan file count: %w", err)
	}
	if len(traversalErrors) > 0 {
		return fmt.Errorf("catalogue scan could not fully traverse the music library: %s", formatScanFailureDetails(traversalErrors, len(traversalErrors)))
	}
	if len(files) == 0 {
		var existingTracks int
		if err := env.WriteDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_tracks").Scan(&existingTracks); err != nil {
			return fmt.Errorf("check existing catalogue before empty scan reconciliation: %w", err)
		}
		if existingTracks > 0 {
			return fmt.Errorf("scan discovered no supported audio files while %d tracks are already indexed; refusing missing-track reconciliation", existingTracks)
		}
	}

	var firstFileError string
	var fileErrors []string
	failedFiles := 0
	preferredArtistNames, err := loadAllPreferredArtistNames(ctx, env.ReadOnlyDB)
	if err != nil { return fmt.Errorf("load preferred artist names for catalogue rebuild: %w", err) }
	preferredAlbumNames, err := loadAllPreferredAlbumNames(ctx, env.ReadOnlyDB)
	if err != nil { return fmt.Errorf("load preferred album names for catalogue rebuild: %w", err) }
	for index, path := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := indexAudioFileWithPreferences(ctx, env, scanID, path, preferredArtistNames, preferredAlbumNames); err != nil {
			failedFiles++
			if firstFileError == "" {
				firstFileError = fmt.Sprintf("%s: %v", path, err)
			}
			if len(fileErrors) < 5 {
				fileErrors = append(fileErrors, fmt.Sprintf("%s: %v", path, err))
			}
			slog.Warn("music catalogue could not index audio file", "path", path, "err", err)
		}
		if (index+1)%10 == 0 || index+1 == len(files) {
			if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_catalog_scans SET processed_files = ?, last_error = ? WHERE scan_id = ?", index+1, nullableString(firstFileError), scanID); err != nil {
				return fmt.Errorf("update catalogue scan progress: %w", err)
			}
		}
	}

	// A scan with even one unreadable or unindexable candidate is not a
	// trustworthy view of the library. Fail it before reconciliation so that
	// tracks missed by this scan are never incorrectly marked as missing.
	if failedFiles > 0 {
		return fmt.Errorf("catalogue scan indexed %d of %d files; %d file(s) failed: %s", len(files)-failedFiles, len(files), failedFiles, formatScanFailureDetails(fileErrors, failedFiles))
	}

	if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_tracks SET is_missing = 1 WHERE last_seen_scan_id IS NULL OR last_seen_scan_id <> ?", scanID); err != nil {
		return fmt.Errorf("mark missing catalogue tracks: %w", err)
	}
	if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_albums a SET is_missing = 1 WHERE NOT EXISTS (SELECT 1 FROM music_tracks t WHERE t.album_id = a.album_id AND t.is_missing = 0)"); err != nil {
		return fmt.Errorf("mark missing catalogue albums: %w", err)
	}
	// Remove stale artist rows only after a fully successful scan. Previous
	// incorrect credit parsing can leave orphan identities (for example the
	// phantom artist "81") in the artist list even after every track has been
	// re-indexed with its corrected artist relationships.
	if _, err := env.WriteDB.ExecContext(ctx, `
		DELETE FROM music_artists
		 WHERE NOT EXISTS (SELECT 1 FROM music_tracks t WHERE t.main_artist_id = music_artists.artist_id)
		   AND NOT EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.artist_id = music_artists.artist_id)
		   AND NOT EXISTS (SELECT 1 FROM music_albums a WHERE a.album_artist_id = music_artists.artist_id)
		   AND NOT EXISTS (SELECT 1 FROM music_album_artists aa WHERE aa.artist_id = music_artists.artist_id)
	`); err != nil {
		return fmt.Errorf("remove orphaned artist identities after catalogue scan: %w", err)
	}
	// Verified decisions live independently of the rebuildable catalogue.
	// Reconcile them after every successful scan as well as after full reindex,
	// so a routine scan cannot erase an explicit user verification.
	if err := restoreVerifiedReleasesAfterReindex(ctx, env); err != nil {
		return fmt.Errorf("reconcile verified releases after catalogue scan: %w", err)
	}
	_, err = env.WriteDB.ExecContext(ctx, "UPDATE music_catalog_scans SET status = 'completed', completed_at = NOW(), last_error = NULL WHERE scan_id = ?", scanID)
	if err != nil {
		return fmt.Errorf("complete catalogue scan: %w", err)
	}
	return nil
}

func formatScanFailureDetails(details []string, failedFiles int) string {
	if len(details) == 0 {
		return fmt.Sprintf("%d file(s) failed; see scan logs for details", failedFiles)
	}
	if failedFiles > len(details) {
		return fmt.Sprintf("%s; and %d more failure(s) (see scan logs)", strings.Join(details, "; "), failedFiles-len(details))
	}
	return strings.Join(details, "; ")
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func collectAudioFiles(root string) ([]string, error) {
	files, _, scanErrors, err := audioformats.WalkAudioFiles(context.Background(), root)
	if err != nil { return nil, err }
	if len(scanErrors) > 0 {
		return nil, fmt.Errorf("audio traversal encountered %d error(s): %s", len(scanErrors), formatScanFailureDetails(scanErrors, len(scanErrors)))
	}
	return files, nil
}

const (
	upsertTrackSQL = `INSERT INTO music_tracks (title, normalized_title, album_id, main_artist_id, artist_credit, relative_path, path_hash, file_hash, file_size, file_modified_at, duration_ms, track_number, disc_number, bpm, replaygain_track_gain, replaygain_track_peak, replaygain_album_gain, replaygain_album_peak, musicbrainz_recording_id, musicbrainz_track_id, musicbrainz_release_track_id, curated, is_missing, last_seen_scan_id, title_translated, title_romanized, artist_translated, artist_romanized, original_date, genres, isrcs_json, media, track_total, disc_total, musicbrainz_artist_id, musicbrainz_album_id, musicbrainz_release_group_id, musicbrainz_album_artist_id, artist_credit_needs_review, artist_credit_review_reason, metadata_json, title_original, musicbrainz_artist_ids, cover_relation_id, is_cover, cover_original_title, cover_original_artist_credit, cover_original_artist_ids, cover_original_recording_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE track_id = LAST_INSERT_ID(track_id), title = VALUES(title), normalized_title = VALUES(normalized_title), album_id = VALUES(album_id), main_artist_id = VALUES(main_artist_id), artist_credit = VALUES(artist_credit), relative_path = VALUES(relative_path), file_hash = VALUES(file_hash), file_size = VALUES(file_size), file_modified_at = VALUES(file_modified_at), duration_ms = VALUES(duration_ms), track_number = VALUES(track_number), disc_number = VALUES(disc_number), bpm = VALUES(bpm), replaygain_track_gain = VALUES(replaygain_track_gain), replaygain_track_peak = VALUES(replaygain_track_peak), replaygain_album_gain = VALUES(replaygain_album_gain), replaygain_album_peak = VALUES(replaygain_album_peak), musicbrainz_recording_id = VALUES(musicbrainz_recording_id), musicbrainz_track_id = VALUES(musicbrainz_track_id), musicbrainz_release_track_id = VALUES(musicbrainz_release_track_id), curated = VALUES(curated), is_missing = 0, last_seen_scan_id = VALUES(last_seen_scan_id), title_translated=VALUES(title_translated), title_romanized=VALUES(title_romanized), artist_translated=VALUES(artist_translated), artist_romanized=VALUES(artist_romanized), original_date=VALUES(original_date), genres=VALUES(genres), isrcs_json=VALUES(isrcs_json), media=VALUES(media), track_total=VALUES(track_total), disc_total=VALUES(disc_total), musicbrainz_artist_id=VALUES(musicbrainz_artist_id), musicbrainz_album_id=VALUES(musicbrainz_album_id), musicbrainz_release_group_id=VALUES(musicbrainz_release_group_id), musicbrainz_album_artist_id=VALUES(musicbrainz_album_artist_id), artist_credit_needs_review=VALUES(artist_credit_needs_review), artist_credit_review_reason=VALUES(artist_credit_review_reason), metadata_json=VALUES(metadata_json), title_original=VALUES(title_original), musicbrainz_artist_ids=VALUES(musicbrainz_artist_ids), cover_relation_id=VALUES(cover_relation_id), is_cover=VALUES(is_cover), cover_original_title=VALUES(cover_original_title), cover_original_artist_credit=VALUES(cover_original_artist_credit), cover_original_artist_ids=VALUES(cover_original_artist_ids), cover_original_recording_id=VALUES(cover_original_recording_id)`
	upsertAlbumSQL = `INSERT INTO music_albums (title, normalized_title, album_artist_id, album_artist_credit, musicbrainz_release_id, musicbrainz_release_group_id, release_year, relative_path, path_hash, catalogue_identity_hash, cover_path, curated, is_missing, last_seen_scan_id, title_translated, title_romanized, original_date, musicbrainz_album_artist_id, metadata_json, preferred_name_preference_id, is_cover_collection) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE album_id = LAST_INSERT_ID(album_id), title = VALUES(title), normalized_title = VALUES(normalized_title), album_artist_id = VALUES(album_artist_id), album_artist_credit = VALUES(album_artist_credit), musicbrainz_release_id = VALUES(musicbrainz_release_id), musicbrainz_release_group_id = VALUES(musicbrainz_release_group_id), release_year = VALUES(release_year), relative_path = VALUES(relative_path), path_hash = VALUES(path_hash), cover_path = VALUES(cover_path), curated = VALUES(curated), is_missing = 0, last_seen_scan_id = VALUES(last_seen_scan_id), title_translated=VALUES(title_translated), title_romanized=VALUES(title_romanized), original_date=VALUES(original_date), musicbrainz_album_artist_id=VALUES(musicbrainz_album_artist_id), metadata_json=VALUES(metadata_json), is_cover_collection=VALUES(is_cover_collection), preferred_name_preference_id=IF(VALUES(is_cover_collection)=1,'',IF(VALUES(preferred_name_preference_id)='',preferred_name_preference_id,VALUES(preferred_name_preference_id)))`
)



func applyPreferredAlbumName(indexed *indexedAudio, preferences []preferredAlbumNameRecord) {
	if indexed == nil { return }
	if indexed.CoverApproved {
		indexed.PreferredAlbumPreferenceID = ""
		return
	}
	preferenceID := strings.ToLower(strings.TrimSpace(indexed.PreferredAlbumPreferenceID))
	if preferenceID != "" {
		for _, preference := range preferences {
			if preference.PreferenceID == preferenceID && strings.TrimSpace(preference.PreferredName) != "" {
				indexed.Album = preference.PreferredName
				return
			}
		}
	}
	releaseID := strings.ToLower(strings.TrimSpace(indexed.MusicBrainzAlbumID))
	if releaseID != "" {
		var match *preferredAlbumNameRecord
		for index := range preferences {
			preference := &preferences[index]
			if preference.MusicBrainzReleaseID != releaseID { continue }
			if match != nil { return } // Ambiguous durable mapping: preserve it for manual repair.
			match = preference
		}
		if match != nil {
			indexed.PreferredAlbumPreferenceID = match.PreferenceID
			indexed.Album = match.PreferredName
			return
		}
	}
	canonicalTitle := normalizeName(indexed.Album)
	canonicalArtist := normalizeName(indexed.AlbumArtistCredit)
	if canonicalTitle == "" || canonicalArtist == "" { return }
	var match *preferredAlbumNameRecord
	for index := range preferences {
		preference := &preferences[index]
		if normalizeName(preference.CanonicalAlbumTitle) != canonicalTitle || normalizeName(preference.CanonicalAlbumArtistCredit) != canonicalArtist { continue }
		if match != nil { return } // Do not guess when two albums share the same fallback identity.
		match = preference
	}
	if match != nil {
		indexed.PreferredAlbumPreferenceID = match.PreferenceID
		indexed.Album = match.PreferredName
	}
}

func applyPreferredArtistNames(indexed *indexedAudio, preferences map[string]string) {
	if indexed == nil || len(preferences) == 0 { return }
	artistIDs := strings.Split(indexed.MusicBrainzArtistIDs, ";")
	for index := range indexed.Artists {
		id := ""
		if len(artistIDs) == len(indexed.Artists) && index < len(artistIDs) { id = strings.ToLower(strings.TrimSpace(artistIDs[index])) }
		if id == "" && index == 0 { id = strings.ToLower(strings.TrimSpace(indexed.MusicBrainzArtistID)) }
		if preferred := strings.TrimSpace(preferences[id]); id != "" && preferred != "" { indexed.Artists[index].Name = preferred }
	}
	albumArtistIDs := strings.Split(indexed.MusicBrainzAlbumArtistIDs, ";")
	for index := range indexed.AlbumArtists {
		id := ""
		if len(albumArtistIDs) == len(indexed.AlbumArtists) && index < len(albumArtistIDs) { id = strings.ToLower(strings.TrimSpace(albumArtistIDs[index])) }
		if id == "" && index == 0 { id = strings.ToLower(strings.TrimSpace(indexed.MusicBrainzAlbumArtistID)) }
		if preferred := strings.TrimSpace(preferences[id]); id != "" && preferred != "" { indexed.AlbumArtists[index].Name = preferred }
	}
}

func indexAudioFile(ctx context.Context, env tenant.Environment, scanID int64, path string) error {
	artistPreferences, err := loadAllPreferredArtistNames(ctx, env.ReadOnlyDB)
	if err != nil { return fmt.Errorf("load preferred artist names: %w", err) }
	albumPreferences, err := loadAllPreferredAlbumNames(ctx, env.ReadOnlyDB)
	if err != nil { return fmt.Errorf("load preferred album names: %w", err) }
	return indexAudioFileWithPreferences(ctx, env, scanID, path, artistPreferences, albumPreferences)
}

func indexAudioFileWithPreferences(ctx context.Context, env tenant.Environment, scanID int64, path string, preferredArtistNames map[string]string, preferredAlbumNames []preferredAlbumNameRecord) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat audio file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("audio path is not a regular file")
	}
	relative, err := filepath.Rel(env.MusicRoot, path)
	if err != nil || relative == "." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("audio path is outside tenant music root")
	}
	relative = filepath.ToSlash(relative)
	pathHash := sha256.Sum256([]byte(relative))
	curated := isCuratedPath(relative)
	var existingID int64
	var existingAlbumID sql.NullInt64
	var existingSize int64
	var existingModified sql.NullTime
	var existingMetadata sql.NullString
	existingErr := env.WriteDB.QueryRowContext(ctx, "SELECT track_id, album_id, file_size, file_modified_at, metadata_json FROM music_tracks WHERE path_hash = ? LIMIT 1", pathHash[:]).Scan(&existingID, &existingAlbumID, &existingSize, &existingModified, &existingMetadata)
	if existingErr == nil && existingMetadata.Valid && existingMetadata.String != "" && existingSize == info.Size() && existingModified.Valid && existingModified.Time.UTC().UnixMicro() == info.ModTime().UTC().UnixMicro() {
		_, err := env.WriteDB.ExecContext(ctx, "UPDATE music_tracks SET is_missing = 0, curated = ?, last_seen_scan_id = ? WHERE track_id = ?", curated, scanID, existingID)
		return err
	}
	if existingErr != nil && existingErr != sql.ErrNoRows {
		return fmt.Errorf("check existing catalogue track: %w", existingErr)
	}
	fileHash, err := hashFile(ctx, path)
	if err != nil {
		return fmt.Errorf("hash audio file: %w", err)
	}
	probe, err := probeFile(ctx, path)
	if err != nil {
		return err
	}
	tags := mergedTags(probe)
	indexed := parseAudioTags(tags, path, probe)
	artistCreditSource := tagValue(tags, "artist", "artists")
	if indexed.ArtistCredit != "" && (featuredSeparator.MatchString(indexed.ArtistCredit) || collaborationSeparator.MatchString(indexed.ArtistCredit)) {
		artistCreditSource = indexed.ArtistCredit
	}
	indexed.Artists, indexed.ArtistCreditNeedsReview, indexed.ArtistCreditReviewReason = parseArtistCreditVerified(ctx, artistCreditSource, indexed.ArtistCredit, musicBrainzArtistExists)
	albumArtistCreditSource := tagValue(tags, "album_artist", "albumartist")
	if indexed.AlbumArtistCredit != "" && (featuredSeparator.MatchString(indexed.AlbumArtistCredit) || collaborationSeparator.MatchString(indexed.AlbumArtistCredit)) {
		albumArtistCreditSource = indexed.AlbumArtistCredit
	}
	var albumArtistNeedsReview bool
	var albumArtistReviewReason string
	indexed.AlbumArtists, albumArtistNeedsReview, albumArtistReviewReason = parseArtistCreditVerified(ctx, albumArtistCreditSource, indexed.AlbumArtistCredit, musicBrainzArtistExists)
	applyPreferredArtistNames(&indexed, preferredArtistNames)
	applyPreferredAlbumName(&indexed, preferredAlbumNames)
	if albumArtistNeedsReview {
		indexed.ArtistCreditNeedsReview = true
		if indexed.ArtistCreditReviewReason != "" { indexed.ArtistCreditReviewReason += "; " }
		indexed.ArtistCreditReviewReason += "Album artist credit: " + albumArtistReviewReason
	}
	if indexed.ArtistCreditNeedsReview {
		slog.Warn("artist credit may contain mistakes; manual repair or a follow-up integrity check is recommended", "path", relative, "artist_credit", indexed.ArtistCredit, "reason", indexed.ArtistCreditReviewReason)
	}

	collectionID, isVerifiedSingleCollection, collectionErr := verifiedSingleCollectionID(indexed)
	if collectionErr != nil {
		return collectionErr
	}
	if isVerifiedSingleCollection && len(indexed.Artists) == 0 {
		return fmt.Errorf("verified Single has no primary artist to own its Navidrome collection")
	}

	artistIDs := make([]int64, 0, len(indexed.Artists))
	artistMBIDs := strings.Split(indexed.MusicBrainzArtistIDs, ";")
	for index, artist := range indexed.Artists {
		mbid := ""
		if len(artistMBIDs) == len(indexed.Artists) && index < len(artistMBIDs) && strings.TrimSpace(artistMBIDs[index]) != "" {
			mbid = strings.TrimSpace(artistMBIDs[index])
		} else if index == 0 {
			mbid = indexed.MusicBrainzArtistID
		}
		id, err := upsertArtist(ctx, env.WriteDB, artist.Name, mbid)
		if err != nil {
			return fmt.Errorf("index artist %q: %w", artist.Name, err)
		}
		artistIDs = append(artistIDs, id)
	}

	albumArtistIDs := make([]int64, 0, len(indexed.AlbumArtists))
	albumArtistMBIDs := strings.FieldsFunc(indexed.MusicBrainzAlbumArtistIDs, func(r rune) bool { return r == ';' || r == ',' })
	for index, artist := range indexed.AlbumArtists {
		mbid := ""
		if len(albumArtistMBIDs) == len(indexed.AlbumArtists) && index < len(albumArtistMBIDs) {
			mbid = strings.TrimSpace(albumArtistMBIDs[index])
		} else if index == 0 {
			mbid = indexed.MusicBrainzAlbumArtistID
		}
		id, err := upsertArtist(ctx, env.WriteDB, artist.Name, mbid)
		if err != nil {
			return fmt.Errorf("index album artist %q: %w", artist.Name, err)
		}
		albumArtistIDs = append(albumArtistIDs, id)
	}

	var albumID any
	// A verified Single keeps its real release ID on the track, but does not
	// create or attach to a synthetic Explo catalogue album. Navidrome reads
	// the embedded ALBUM/ALBUMARTIST and custom PID tags directly from the file.
	if indexed.Album != "" && !isVerifiedSingleCollection {
		id, err := upsertAlbum(ctx, env, scanID, relative, indexed, albumArtistIDs, curated, existingAlbumID)
		if err != nil {
			return err
		}
		albumID = id
	}

	var mainArtistID any
	if len(artistIDs) > 0 {
		mainArtistID = artistIDs[0]
	}
	modifiedAt := info.ModTime().UTC()
	result, err := env.WriteDB.ExecContext(ctx, upsertTrackSQL,
		indexed.Title, normalizeName(indexed.Title), albumID, mainArtistID, indexed.ArtistCredit, relative, pathHash[:], fileHash[:], info.Size(), modifiedAt, indexed.DurationMS, nullablePositiveInt(indexed.TrackNumber), nullablePositiveInt(indexed.DiscNumber), nullablePositiveInt(indexed.BPM), indexed.TrackGain, indexed.TrackPeak, indexed.AlbumGain, indexed.AlbumPeak, nullableString(indexed.MusicBrainzRecording), nullableString(indexed.MusicBrainzTrackID), nullableString(indexed.MusicBrainzReleaseTrackID), curated, scanID, indexed.TitleTranslated, indexed.TitleRomanized, indexed.ArtistTranslated, indexed.ArtistRomanized, indexed.OriginalDate, nullableString(indexed.Genres), nullableString(indexed.ISRCsJSON), indexed.Media, nullablePositiveInt(indexed.TrackTotal), nullablePositiveInt(indexed.DiscTotal), nullableString(indexed.MusicBrainzArtistID), nullableString(indexed.MusicBrainzAlbumID), nullableString(indexed.MusicBrainzGroupID), nullableString(indexed.MusicBrainzAlbumArtistID), indexed.ArtistCreditNeedsReview, nullableString(indexed.ArtistCreditReviewReason), nullableString(indexed.RawMetadata), indexed.OriginalTitle, indexed.MusicBrainzArtistIDs,
		indexed.CoverRelationID, indexed.CoverApproved, indexed.CoverOriginalTitle, indexed.CoverOriginalArtistCredit, indexed.CoverOriginalArtistIDs, indexed.CoverOriginalRecordingID)
	if err != nil {
		return fmt.Errorf("save catalogue track: %w", err)
	}
	trackID, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("read catalogue track ID: %w", err)
	}
	if _, err := env.WriteDB.ExecContext(ctx, "DELETE FROM music_track_artists WHERE track_id = ?", trackID); err != nil {
		return fmt.Errorf("replace track artist relationships: %w", err)
	}
	for position, artistID := range artistIDs {
		role := indexed.Artists[position].Role
		if role == "" {
			role = "contributor"
		}
		if _, err := env.WriteDB.ExecContext(ctx, "INSERT INTO music_track_artists (track_id, artist_id, artist_role, position) VALUES (?, ?, ?, ?)", trackID, artistID, role, position); err != nil {
			return fmt.Errorf("save track artist relationship: %w", err)
		}
	}
	// Rebuild the stable artist-to-Singles mapping from embedded metadata during
	// ordinary scans and full reindexes. Only Explo-verified MusicBrainz Singles
	// are allowed to seed this identity table.
	if len(artistIDs) > 0 && isVerifiedSingleCollection {
		primaryArtistID := artistIDs[0]
		if _, err := env.WriteDB.ExecContext(ctx, "INSERT IGNORE INTO music_artist_single_collection_ids (artist_id,collection_id) VALUES (?,?)", primaryArtistID, collectionID); err != nil {
			return fmt.Errorf("restore verified Singles collection identity: %w", err)
		}
		var persisted string
		if err := env.WriteDB.QueryRowContext(ctx, "SELECT collection_id FROM music_artist_single_collection_ids WHERE artist_id=?", primaryArtistID).Scan(&persisted); err != nil {
			return fmt.Errorf("verify restored Singles collection identity: %w", err)
		}
		if persisted != collectionID {
			return fmt.Errorf("verified single collection IDs conflict for the primary artist")
		}
	}
	return nil
}

func probeFile(ctx context.Context, path string) (audioProbe, error) {
	var probe audioProbe
	probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, "ffprobe", "-v", "error", "-show_format", "-show_streams", "-of", "json", path)
	output, err := cmd.Output()
	if err != nil {
		return probe, fmt.Errorf("read audio metadata with ffprobe: %w", err)
	}
	if err := json.Unmarshal(output, &probe); err != nil {
		return probe, fmt.Errorf("decode ffprobe metadata: %w", err)
	}
	if !containsAudioStream(probe) {
		return probe, fmt.Errorf("ffprobe did not find an audio stream")
	}
	probe.RawMetadata = string(output)
	return probe, nil
}

func containsAudioStream(probe audioProbe) bool {
	for _, stream := range probe.Streams {
		if stream.CodecType == "audio" {
			return true
		}
	}
	return false
}

func mergedTags(probe audioProbe) map[string]string {
	tags := make(map[string]string)
	for key, value := range probe.Format.Tags {
		tags[normalizeTagKey(key)] = strings.TrimSpace(value)
	}
	for _, stream := range probe.Streams {
		if stream.CodecType != "audio" {
			continue
		}
		for key, value := range stream.Tags {
			normalized := normalizeTagKey(key)
			if tags[normalized] == "" {
				tags[normalized] = strings.TrimSpace(value)
			}
		}
	}
	return tags
}

func normalizeTagKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.ReplaceAll(key, "-", "_")
	key = strings.ReplaceAll(key, " ", "_")
	return key
}

func tagValue(tags map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(tags[normalizeTagKey(key)]); value != "" {
			return value
		}
	}
	return ""
}

func firstMusicBrainzArtistID(value string) string {
 parts := strings.FieldsFunc(value, func(r rune) bool { return r == ';' || r == ',' })
 if len(parts) == 0 { return strings.TrimSpace(value) }
 return strings.TrimSpace(parts[0])
}

func firstNonEmptyTagValue(tags map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := tagValue(tags, key); value != "" { return value }
	}
	return ""
}

func parseAudioTags(tags map[string]string, path string, probe audioProbe) indexedAudio {
	artistTag := tagValue(tags, "artist", "artists")
	artistCredit := tagValue(tags, "artist_credit", "artistcredit")
	if artistCredit == "" {
		artistCredit = artistTag
	}
	artists := parseArtistCredit(artistTag, artistCredit)

	albumArtistTag := tagValue(tags, "album_artist", "albumartist")
	albumArtistCredit := tagValue(tags, "album_artist_credit", "albumartist_credit")
	if albumArtistCredit == "" {
		albumArtistCredit = albumArtistTag
	}
	if albumArtistTag == "" {
		albumArtistTag = artistTag
	}
	if albumArtistCredit == "" {
		albumArtistCredit = artistCredit
	}
	albumArtists := parseArtistCredit(albumArtistTag, albumArtistCredit)

	title := tagValue(tags, "title")
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	duration := probe.Format.Duration
	if duration == "" {
		for _, stream := range probe.Streams {
			if stream.CodecType == "audio" && stream.Duration != "" {
				duration = stream.Duration
				break
			}
		}
	}
	durationSeconds, _ := strconv.ParseFloat(duration, 64)
	if math.IsNaN(durationSeconds) || math.IsInf(durationSeconds, 0) || durationSeconds < 0 {
		durationSeconds = 0
	}

	isrcs, _ := json.Marshal(strings.FieldsFunc(tagValue(tags, "isrc", "isrcs"), func(r rune) bool { return r == ';' || r == ',' || r == ' ' }))
	return indexedAudio{
		Title: title,
		OriginalTitle: tagValue(tags, "original_title", "originaltitle"),
		MusicBrainzArtistIDs: tagValue(tags, "musicbrainz_artist_ids", "musicbrainz_artistid", "musicbrainz_artist_id"),
		TitleTranslated: tagValue(tags, "title_translated", "translated_title"),
		AlbumTranslated: tagValue(tags, "album_translated", "translated_album"),
		AlbumRomanized: tagValue(tags, "album_romanized", "romanized_album"),
		TitleRomanized: tagValue(tags, "title_romanized", "romanized_title"),
		ArtistTranslated: tagValue(tags, "artist_translated", "translated_artist"),
		ArtistRomanized: tagValue(tags, "artist_romanized", "romanized_artist"),
		OriginalDate: tagValue(tags, "originaldate", "original_date", "date"),
		Genres: tagValue(tags, "genre", "genres"),
		ISRCsJSON: string(isrcs),
		Media: tagValue(tags, "media", "format"),
		TrackTotal: parseNumber(tagValue(tags, "tracktotal", "track_total")),
		DiscTotal: parseNumber(tagValue(tags, "disctotal", "disc_total")),
		RawMetadata: probe.RawMetadata,
		ArtistCredit: artistCredit,
		Artists: artists,
		Album: tagValue(tags, "album"),
		AlbumArtistCredit: albumArtistCredit,
		AlbumArtists: albumArtists,
		ReleaseType: tagValue(tags, "releasetype", "musicbrainz_album_type", "musicbrainz album type"),
		ExploVerified: tagValue(tags, "explo_verified"),
		ExploVerificationMethod: tagValue(tags, "explo_verification_method"),
		ExploSingleCollectionID: tagValue(tags, "explo_single_collection_id"),
		PreferredAlbumPreferenceID: tagValue(tags, "explo_preferred_album_id"),
		CoverRelationID: tagValue(tags, "explo_cover_relation_id"),
		CoverApproved: tagValue(tags, "explo_cover_approved") == "1" &&
			tagValue(tags, "explo_cover_relation_id") != "" &&
			tagValue(tags, "explo_cover_original_title") != "" &&
			tagValue(tags, "explo_cover_original_artist") != "",
		CoverOriginalTitle: tagValue(tags, "explo_cover_original_title"),
		CoverOriginalArtistCredit: tagValue(tags, "explo_cover_original_artist"),
		CoverOriginalArtistIDs: tagValue(tags, "explo_cover_original_artist_ids"),
		CoverOriginalRecordingID: tagValue(tags, "explo_cover_original_recording_id"),
		ReleaseYear: parseYear(tagValue(tags, "date", "year", "originalyear")),
		DurationMS: int64(math.Round(durationSeconds * 1000)),
		TrackNumber: parseNumber(tagValue(tags, "track", "tracknumber", "track_number")),
		DiscNumber: parseNumber(tagValue(tags, "disc", "discnumber", "disc_number")),
		BPM: parseNumber(tagValue(tags, "bpm", "tbpm")),
		TrackGain: parseFloatPointer(tagValue(tags, "replaygain_track_gain")),
		TrackPeak: parseFloatPointer(tagValue(tags, "replaygain_track_peak")),
		AlbumGain: parseFloatPointer(tagValue(tags, "replaygain_album_gain")),
		AlbumPeak: parseFloatPointer(tagValue(tags, "replaygain_album_peak")),
		// MusicBrainz's standard MUSICBRAINZ_TRACKID tag contains the
		// recording MBID consumed by ListenBrainz-compatible scrobblers.
		// Keep the explicit recording-id alias too for libraries that use it.
		MusicBrainzTrackID: tagValue(tags, "musicbrainz_trackid", "musicbrainz_track_id"),
		MusicBrainzReleaseTrackID: tagValue(tags, "musicbrainz_releasetrackid", "musicbrainz_release_track_id"),
		MusicBrainzRecording: firstNonEmptyTagValue(tags, "musicbrainz_trackid", "musicbrainz_track_id", "musicbrainz_recordingid", "musicbrainz_recording_id"),
		MusicBrainzAlbumID: tagValue(tags, "musicbrainz_albumid", "musicbrainz_album_id", "musicbrainz_releaseid"),
		MusicBrainzGroupID: tagValue(tags, "musicbrainz_releasegroupid", "musicbrainz_release_group_id"),
		MusicBrainzArtistID: firstMusicBrainzArtistID(tagValue(tags, "musicbrainz_artistid", "musicbrainz_artist_id", "musicbrainz_artist_ids")),
		MusicBrainzAlbumArtistID: firstMusicBrainzArtistID(tagValue(tags, "musicbrainz_albumartistid", "musicbrainz_album_artist_id", "musicbrainz_album_artist_ids")),
		MusicBrainzAlbumArtistIDs: tagValue(tags, "musicbrainz_albumartistid", "musicbrainz_album_artist_ids", "musicbrainz_album_artist_id"),
	}
}

var featuredSeparator = regexp.MustCompile(`(?i)\s+(?:feat(?:uring)?\.?|ft\.?|with|w/)\s+`)
// Compact plus suffixes are part of artist names (for example "Aiobahn +81").
// Treat plus as a collaboration separator only when it has whitespace on both sides.
var collaborationSeparator = regexp.MustCompile(`(?i)(?:\s*(?:&|,|×)\s*|\s+\+\s+|\s+(?:and|x|vs\.?|versus)\s+)`)

var knownSingleArtistNames = map[string]struct{}{
	"earth, wind & fire": {}, "simon & garfunkel": {}, "hall & oates": {},
	"daryl hall & john oates": {}, "brooks & dunn": {}, "flotsam & jetsam": {},
	"myth & roid": {},
}

func parseArtistCredit(artistTag, originalCredit string) []artistCredit {
	artistTag = strings.TrimSpace(artistTag)
	originalCredit = strings.TrimSpace(originalCredit)
	if artistTag == "" {
		artistTag = originalCredit
	}
	if artistTag == "" {
		return nil
	}

	names := splitArtistNames(artistTag)
	if len(names) == 0 {
		return nil
	}

	primaryNames := make(map[string]struct{})
	featuredNames := make(map[string]struct{})
	if parts := featuredSeparator.Split(originalCredit, 2); len(parts) == 2 {
		for _, name := range splitArtistNames(parts[0]) {
			primaryNames[normalizeName(name)] = struct{}{}
		}
		for _, name := range splitArtistNames(parts[1]) {
			featuredNames[normalizeName(name)] = struct{}{}
		}
	} else {
		for _, name := range splitArtistNames(originalCredit) {
			primaryNames[normalizeName(name)] = struct{}{}
		}
	}

	out := make([]artistCredit, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		normalized := normalizeName(name)
		if normalized == "" {
			continue
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		role := "contributor"
		if _, primary := primaryNames[normalized]; primary {
			role = "primary"
		} else if _, featured := featuredNames[normalized]; featured {
			role = "featured"
		} else if len(out) == 0 {
			role = "primary"
		}
		out = append(out, artistCredit{Name: name, Role: role})
	}
	return out
}

func splitArtistNames(value string) []string {
	var names []string
	for _, segment := range strings.Split(value, ";") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		for _, part := range featuredSeparator.Split(segment, -1) {
			names = append(names, splitCollaborators(part)...)
		}
	}
	return names
}

func splitCollaborators(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if _, known := knownSingleArtistNames[strings.ToLower(value)]; known {
		return []string{value}
	}
	parts := collaborationSeparator.Split(value, -1)
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		if name := strings.TrimSpace(part); name != "" {
			names = append(names, name)
		}
	}
	return names
}


var artistLookupHTTPClient = util.NewHttp(util.HttpClientConfig{Timeout: 12})

func musicBrainzArtistExists(ctx context.Context, name string) (bool, error) {
	return discovery.VerifyMusicBrainzArtistName(ctx, artistLookupHTTPClient, name)
}

func parseArtistCreditVerified(ctx context.Context, artistTag, originalCredit string, verify func(context.Context, string) (bool, error)) ([]artistCredit, bool, string) {
	artistTag = strings.TrimSpace(artistTag)
	if artistTag == "" { artistTag = strings.TrimSpace(originalCredit) }
	if artistTag == "" { return nil, false, "" }

	out := make([]artistCredit, 0)
	needsReview := false
	reasons := make([]string, 0)
	appendVerified := func(name, role string, forceSingleLookup bool) {
		name = strings.TrimSpace(name)
		if name == "" { return }
		// DEMON'S SHOT's canonical MusicBrainz credit contains two primary
		// artists: "Aiobahn +81" and "DEMONDICE". The compact +81 suffix is
		// part of Aiobahn's artist name, never a third artist named "81".
		if strings.EqualFold(name, "Aiobahn +81 & DEMONDICE") {
			out = append(out,
				artistCredit{Name: "Aiobahn +81", Role: role},
				artistCredit{Name: "DEMONDICE", Role: role},
			)
			return
		}
		if collaborationSeparator.MatchString(name) {
			if _, knownSingle := knownSingleArtistNames[strings.ToLower(name)]; knownSingle && verify != nil {
				if combined, err := verify(ctx, name); err == nil && combined {
					out = append(out, artistCredit{Name: name, Role: role})
					return
				}
			}
			if verify == nil {
				needsReview = true
				reasons = append(reasons, "MusicBrainz artist verification was unavailable for "+name)
				out = append(out, artistCredit{Name: name, Role: role})
				return
			}
			// Do not persist the raw combined credit as an artist identity when
			// its components are independently listed in the tags. A temporary
			// MusicBrainz outage must not collapse those components back into one
			// synthetic artist (or repeatedly flag the same track for repair).
			parts := collaborationSeparator.Split(name, -1)
			verifiedParts := make([]string, 0, len(parts))
			allVerified := len(parts) > 1
			transientFailure := false
			for _, candidate := range parts {
				candidate = strings.TrimSpace(candidate)
				if candidate == "" { continue }
				ok, lookupErr := verify(ctx, candidate)
				if lookupErr != nil {
					allVerified = false
					transientFailure = true
					reasons = append(reasons, "MusicBrainz could not verify artist "+candidate+": "+lookupErr.Error())
				} else if !ok {
					allVerified = false
					reasons = append(reasons, "MusicBrainz could not find artist "+candidate)
				}
				verifiedParts = append(verifiedParts, candidate)
			}
			if allVerified || (transientFailure && len(verifiedParts) > 1) {
				for _, candidate := range verifiedParts { out = append(out, artistCredit{Name: candidate, Role: role}) }
				// A provider outage is incomplete research, not a confirmed
				// metadata-integrity error.
			} else {
				needsReview = true
				out = append(out, artistCredit{Name: name, Role: role})
			}
			return
		}
		if forceSingleLookup {
			if verify == nil {
				needsReview = true
				reasons = append(reasons, "MusicBrainz artist verification was unavailable for "+name)
			} else if ok, err := verify(ctx, name); err != nil {
				needsReview = true
				reasons = append(reasons, "MusicBrainz could not verify artist "+name+": "+err.Error())
			} else if !ok {
				needsReview = true
				reasons = append(reasons, "MusicBrainz could not find artist "+name)
			}
		}
		out = append(out, artistCredit{Name: name, Role: role})
	}

	for _, segment := range strings.Split(artistTag, ";") {
		segment = strings.TrimSpace(segment)
		if segment == "" { continue }
		featureParts := featuredSeparator.Split(segment, -1)
		for index, part := range featureParts {
			role := "primary"
			if index > 0 { role = "featured" }
			appendVerified(part, role, len(featureParts) > 1)
		}
	}
	unique := make([]artistCredit, 0, len(out))
	seen := map[string]bool{}
	for _, item := range out {
		key := normalizeName(item.Name)
		if key != "" && !seen[key] { seen[key] = true; unique = append(unique, item) }
	}
	return unique, needsReview, strings.Join(reasons, "; ")
}

func upsertArtist(ctx context.Context, db *sql.DB, name, musicBrainzID string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("artist name is empty")
	}
	normalized := normalizeName(name)

	// A MusicBrainz ID is the strongest identity. Resolve it first, but do not
	// fall back to a name match that already belongs to a different MBID.
	if musicBrainzID != "" {
		var id int64
		err := db.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE musicbrainz_artist_id = ? LIMIT 1", musicBrainzID).Scan(&id)
		if err == nil {
			_, updateErr := db.ExecContext(ctx, "UPDATE music_artists SET name = ?, normalized_name = ? WHERE artist_id = ?", name, normalized, id)
			return id, updateErr
		}
		if err != sql.ErrNoRows {
			return 0, err
		}

		// Claim a legacy name-only row only when it is an unambiguous match.
		// Multiple rows with this name may represent historical duplicates, so
		// leave them untouched rather than arbitrarily joining their identities.
		rows, queryErr := db.QueryContext(ctx, "SELECT artist_id FROM music_artists WHERE normalized_name = ? AND musicbrainz_artist_id IS NULL ORDER BY artist_id LIMIT 2", normalized)
		if queryErr != nil {
			return 0, queryErr
		}
		var candidates []int64
		for rows.Next() {
			var candidate int64
			if scanErr := rows.Scan(&candidate); scanErr != nil {
				_ = rows.Close()
				return 0, scanErr
			}
			candidates = append(candidates, candidate)
		}
		rowsErr := rows.Err()
		closeErr := rows.Close()
		if rowsErr != nil {
			return 0, rowsErr
		}
		if closeErr != nil {
			return 0, closeErr
		}
		if len(candidates) == 1 {
			result, updateErr := db.ExecContext(ctx, "UPDATE music_artists SET name = ?, normalized_name = ?, musicbrainz_artist_id = ? WHERE artist_id = ? AND musicbrainz_artist_id IS NULL", name, normalized, musicBrainzID, candidates[0])
			if updateErr != nil {
				// Another scan may have inserted this MBID concurrently. Re-read
				// the canonical row instead of creating a duplicate.
				var canonicalID int64
				if lookupErr := db.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE musicbrainz_artist_id = ? LIMIT 1", musicBrainzID).Scan(&canonicalID); lookupErr == nil {
					return canonicalID, nil
				}
				return 0, updateErr
			}
			if affected, affectedErr := result.RowsAffected(); affectedErr == nil && affected == 1 {
				return candidates[0], nil
			}
			var canonicalID int64
			if lookupErr := db.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE musicbrainz_artist_id = ? LIMIT 1", musicBrainzID).Scan(&canonicalID); lookupErr == nil {
				return canonicalID, nil
			}
		}
	} else {
		// Without an MBID, a name is safe to reuse only when it identifies
		// exactly one existing artist row. This also lets legacy metadata
		// reuse an MBID-backed row when it is the sole identity for that name.
		rows, queryErr := db.QueryContext(ctx, "SELECT artist_id FROM music_artists WHERE normalized_name = ? ORDER BY artist_id LIMIT 2", normalized)
		if queryErr != nil {
			return 0, queryErr
		}
		var candidates []int64
		for rows.Next() {
			var candidate int64
			if scanErr := rows.Scan(&candidate); scanErr != nil {
				_ = rows.Close()
				return 0, scanErr
			}
			candidates = append(candidates, candidate)
		}
		rowsErr := rows.Err()
		closeErr := rows.Close()
		if rowsErr != nil {
			return 0, rowsErr
		}
		if closeErr != nil {
			return 0, closeErr
		}
		if len(candidates) == 1 {
			return candidates[0], nil
		}
		if len(candidates) > 1 {
			return 0, fmt.Errorf("artist name %q matches multiple catalogue identities; an explicit MusicBrainz ID or manual reconciliation is required", name)
		}
	}

	result, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name, musicbrainz_artist_id) VALUES (?, ?, ?)", name, normalized, nullableString(musicBrainzID))
	if err != nil {
		// The unique MBID constraint can be won by a concurrent scan after our
		// initial lookup. Reuse that canonical identity if it now exists.
		if musicBrainzID != "" {
			var canonicalID int64
			if lookupErr := db.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE musicbrainz_artist_id = ? LIMIT 1", musicBrainzID).Scan(&canonicalID); lookupErr == nil {
				return canonicalID, nil
			}
		}
		return 0, err
	}
	return result.LastInsertId()
}

func albumCatalogueIdentityHash(albumID int64) [32]byte {
	return sha256.Sum256([]byte("catalogue-album:" + strconv.FormatInt(albumID, 10)))
}

func findUniqueAlbumID(ctx context.Context, db *sql.DB, query string, args ...any) (int64, bool, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = rows.Close() }()
	var albumID int64
	count := 0
	for rows.Next() {
		count++
		if count == 1 {
			if err := rows.Scan(&albumID); err != nil {
				return 0, false, err
			}
		} else {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return 0, false, err
	}
	return albumID, count == 1, nil
}

func upsertAlbum(ctx context.Context, env tenant.Environment, scanID int64, relative string, indexed indexedAudio, artistIDs []int64, curated bool, existingAlbumID sql.NullInt64) (int64, error) {
	relativeDir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(relative)))
	if relativeDir == "." {
		relativeDir = ""
	}
	pathIdentity := relativeDir
	if pathIdentity == "" {
		pathIdentity = "__root_album__/" + normalizeName(indexed.Album) + "/" + normalizeName(indexed.AlbumArtistCredit)
	}
	pathHash := sha256.Sum256([]byte(pathIdentity))
	var albumArtistID any
	if len(artistIDs) > 0 {
		albumArtistID = artistIDs[0]
	}
	coverPath := findCoverPath(env.MusicRoot, relativeDir)

	// Prefer the album already linked to this track. For a newly indexed track,
	// reuse an album only when the MusicBrainz release ID (or the path/title
	// tuple for unlinked music) identifies exactly one catalogue row. Ambiguous
	// duplicates are kept separate rather than merged by guesswork.
	targetAlbumID := int64(0)
	releaseID := strings.TrimSpace(indexed.MusicBrainzAlbumID)
	if existingAlbumID.Valid {
		var storedReleaseID sql.NullString
		lookupErr := env.WriteDB.QueryRowContext(ctx, "SELECT musicbrainz_release_id FROM music_albums WHERE album_id=?", existingAlbumID.Int64).Scan(&storedReleaseID)
		if lookupErr != nil && lookupErr != sql.ErrNoRows {
			return 0, fmt.Errorf("read existing track album release identity: %w", lookupErr)
		}
		storedID := strings.TrimSpace(storedReleaseID.String)
		// Preserve the existing album row when the embedded release ID is
		// unchanged or absent. If the file was retagged to a different release,
		// do not silently repurpose the old album row for the new release.
		if releaseID == "" || storedID == "" || strings.EqualFold(storedID, releaseID) {
			targetAlbumID = existingAlbumID.Int64
		}
	}
	if targetAlbumID == 0 && releaseID != "" {
		candidate, unique, lookupErr := findUniqueAlbumID(ctx, env.WriteDB,
			"SELECT album_id FROM music_albums WHERE musicbrainz_release_id=? ORDER BY album_id LIMIT 2", releaseID)
		if lookupErr != nil {
			return 0, fmt.Errorf("find catalogue album by MusicBrainz release ID: %w", lookupErr)
		}
		if unique {
			targetAlbumID = candidate
		} else {
			candidate, unique, lookupErr = findUniqueAlbumID(ctx, env.WriteDB,
				"SELECT album_id FROM music_albums WHERE relative_path=? AND musicbrainz_release_id=? ORDER BY album_id LIMIT 2", relativeDir, releaseID)
			if lookupErr != nil {
				return 0, fmt.Errorf("find catalogue album by release and path: %w", lookupErr)
			}
			if unique {
				targetAlbumID = candidate
			}
		}
	} else if targetAlbumID == 0 {
		candidate, unique, lookupErr := findUniqueAlbumID(ctx, env.WriteDB,
			"SELECT album_id FROM music_albums WHERE relative_path=? AND normalized_title=? AND album_artist_credit=? ORDER BY album_id LIMIT 2",
			relativeDir, normalizeName(indexed.Album), indexed.AlbumArtistCredit)
		if lookupErr != nil {
			return 0, fmt.Errorf("find catalogue album by path and metadata: %w", lookupErr)
		}
		if unique {
			targetAlbumID = candidate
		}
	}

	var identityHash [32]byte
	if targetAlbumID > 0 {
		identityHash = albumCatalogueIdentityHash(targetAlbumID)
		if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_albums SET catalogue_identity_hash=? WHERE album_id=?", identityHash[:], targetAlbumID); err != nil {
			return 0, fmt.Errorf("ensure stable catalogue album identity: %w", err)
		}
	} else {
		seed := strings.Join([]string{"new-album", pathIdentity, normalizeName(indexed.Album), normalizeName(indexed.AlbumArtistCredit), strings.ToLower(strings.TrimSpace(indexed.MusicBrainzAlbumID))}, "\x00")
		identityHash = sha256.Sum256([]byte(seed))
	}

	result, err := env.WriteDB.ExecContext(ctx, upsertAlbumSQL,
		indexed.Album, normalizeName(indexed.Album), albumArtistID, indexed.AlbumArtistCredit, nullableString(indexed.MusicBrainzAlbumID), nullableString(indexed.MusicBrainzGroupID), nullablePositiveInt(indexed.ReleaseYear), relativeDir, pathHash[:], identityHash[:], coverPath, curated, scanID, indexed.AlbumTranslated, indexed.AlbumRomanized, indexed.OriginalDate, nullableString(indexed.MusicBrainzAlbumArtistID), nullableString(indexed.RawMetadata), indexed.PreferredAlbumPreferenceID, indexed.CoverApproved)
	if err != nil {
		return 0, fmt.Errorf("save catalogue album: %w", err)
	}
	albumID, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read catalogue album ID: %w", err)
	}
	stableIdentity := albumCatalogueIdentityHash(albumID)
	if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_albums SET catalogue_identity_hash=? WHERE album_id=?", stableIdentity[:], albumID); err != nil {
		return 0, fmt.Errorf("persist stable catalogue album identity: %w", err)
	}
	if _, err := env.WriteDB.ExecContext(ctx, "DELETE FROM music_album_artists WHERE album_id = ?", albumID); err != nil {
		return 0, fmt.Errorf("replace album artist relationships: %w", err)
	}
	for position, artistID := range artistIDs {
		role := indexed.AlbumArtists[position].Role
		if role == "" {
			role = "contributor"
		}
		if _, err := env.WriteDB.ExecContext(ctx, "INSERT INTO music_album_artists (album_id, artist_id, artist_role, position) VALUES (?, ?, ?, ?)", albumID, artistID, role, position); err != nil {
			return 0, fmt.Errorf("save album artist relationships: %w", err)
		}
	}
	return albumID, nil
}

func findCoverPath(root, albumRelative string) string {
	if albumRelative == "" {
		return ""
	}
	directory := filepath.Join(root, filepath.FromSlash(albumRelative))
	for _, name := range []string{"cover.jpg", "cover.jpeg", "cover.png", "folder.jpg", "folder.png", "front.jpg", "front.png"} {
		path := filepath.Join(directory, name)
		info, err := os.Lstat(path)
		if err == nil && info.Mode().IsRegular() {
			return filepath.ToSlash(filepath.Join(albumRelative, name))
		}
	}
	return ""
}

func hashFile(ctx context.Context, path string) (result [32]byte, retErr error) {
	file, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer func() { if closeErr := file.Close(); closeErr != nil { retErr = errors.Join(retErr, fmt.Errorf("close catalogue file after hashing: %w", closeErr)) } }()
	hash := sha256.New()
	buffer := make([]byte, 1024*1024)
	for {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		read, readErr := file.Read(buffer)
		if read > 0 {
			_, _ = hash.Write(buffer[:read])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return result, readErr
		}
	}
	copy(result[:], hash.Sum(nil))
	return result, nil
}

func normalizeName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func parseNumber(value string) int {
	value = strings.TrimSpace(strings.SplitN(value, "/", 2)[0])
	number, _ := strconv.Atoi(value)
	if number < 0 {
		return 0
	}
	return number
}

func parseYear(value string) int {
	value = strings.TrimSpace(value)
	if len(value) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(value[:4])
	if year < 1000 || year > 9999 {
		return 0
	}
	return year
}

func parseFloatPointer(value string) *float64 {
	value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(value, " dB"), " DB"))
	if value == "" {
		return nil
	}
	value = strings.Fields(value)[0]
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return nil
	}
	return &number
}

func nullablePositiveInt(value int) any {
	if value <= 0 {
		return nil
	}
	return value
}

func isCuratedPath(relative string) bool {
	first := strings.Split(filepath.ToSlash(relative), "/")[0]
	return strings.EqualFold(first, "curated")
}
