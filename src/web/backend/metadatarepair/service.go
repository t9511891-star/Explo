package metadatarepair

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"explo/src/discovery"
	"explo/src/models"
	"explo/src/util"
	"explo/src/web/backend/tenant"
)

var (
	ErrNotFound = errors.New("metadata repair proposal not found")
	ErrConflict = errors.New("track changed after the proposal was created")
	ErrState    = errors.New("metadata repair proposal is not in the required state")
)

type Service struct {
	MusicRoot string
	DataRoot  string
	YTMusicAuthFile string
	FFmpeg    string
	FFprobe   string
}

type Change struct {
	Field   string `json:"field"`
	Current string `json:"current"`
	Proposed string `json:"proposed"`
}

type Proposal struct {
	ID          string            `json:"id"`
	Path        string            `json:"path"`
	Current     map[string]string `json:"current"`
	Proposed    map[string]string `json:"proposed"`
	Changes     []Change          `json:"changes"`
	Status      string            `json:"status"`
	CreatedAt   string            `json:"created_at"`
	OriginalSHA string            `json:"_original_sha256"`
	AppliedSHA  string            `json:"_applied_sha256"`
	OriginalMode uint32           `json:"_original_mode"`
	BackupPath  string            `json:"_backup_path,omitempty"`
	ArtworkPath string            `json:"_artwork_path,omitempty"`
	ArtworkSHA  string            `json:"_artwork_sha256,omitempty"`
	ArtworkMode string            `json:"_artwork_mode,omitempty"`
	ArtworkTargetPath string      `json:"_artwork_target_path,omitempty"`
	ArtworkAlbumPath string      `json:"_artwork_album_path,omitempty"`
	ArtworkArtistPath string      `json:"_artwork_artist_path,omitempty"`
	ArtworkOriginalSHA string     `json:"_artwork_original_sha256,omitempty"`
	ArtworkAppliedSHA string      `json:"_artwork_applied_sha256,omitempty"`
	ArtworkHadOriginal bool       `json:"_artwork_had_original,omitempty"`
	ArtworkOriginalMode uint32    `json:"_artwork_original_mode,omitempty"`
	OriginalPath string `json:"_original_path,omitempty"`
}

type probeResult struct {
	Format struct {
		Tags map[string]string `json:"tags"`
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		Tags map[string]string `json:"tags"`
	} `json:"streams"`
}

var operationLocks sync.Map

func (s Service) lockOperations() func() {
	value, _ := operationLocks.LoadOrStore(filepath.Clean(s.DataRoot), &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

var allowedFields = map[string]string{
	"title": "title", "original_title": "originaltitle", "title_romanized": "titleromanized", "title_translated": "titletranslated", "title_alternative": "titlealternative", "original_artist": "originalartist", "artist_romanized": "artistromanized", "artist_translated": "artisttranslated", "artist_alternative": "artistalternative", "language": "language", "artist": "artist", "artist_credit": "ARTIST_CREDIT", "album": "album",
	"album_artist": "album_artist", "album_artist_credit": "ALBUMARTIST_CREDIT", "release_country": "MusicBrainz Album Release Country", "isrc": "ISRC", "artist_sort": "artist-sort", "album_artist_sort": "albumartistsort",
	"date": "date", "original_date": "originaldate", "original_year": "originalyear",
	"genre": "genre", "track": "track", "track_total": "tracktotal",
	"disc": "disc", "disc_total": "disctotal", "media": "media",
	"release_type": "releasetype", "release_status": "releasestatus",
	"musicbrainz_track_id": "musicbrainz_track_id",
	"musicbrainz_album_id": "musicbrainz_album_id",
	"musicbrainz_artist_id": "musicbrainz_artist_id", "musicbrainz_artist_ids": "musicbrainz_artist_ids",
	"musicbrainz_album_artist_id": "musicbrainz_album_artist_id",
	"musicbrainz_album_artist_ids": "musicbrainz_album_artist_ids",
	"musicbrainz_release_group_id": "musicbrainz_release_group_id",
	"musicbrainz_release_track_id": "musicbrainz_release_track_id",
	"explo_verified": "EXPLO_VERIFIED",
	"explo_verification_version": "EXPLO_VERIFICATION_VERSION",
	"explo_verification_method": "EXPLO_VERIFICATION_METHOD",
	"explo_verified_at": "EXPLO_VERIFIED_AT",
	"explo_evidence_hash": "EXPLO_EVIDENCE_HASH",
	"explo_single_collection_id": "EXPLO_SINGLE_COLLECTION_ID",
	"explo_preferred_album_id": "EXPLO_PREFERRED_ALBUM_ID",
	"explo_cover_relation_id": "EXPLO_COVER_RELATION_ID",
	"explo_cover_approved": "EXPLO_COVER_APPROVED",
	"explo_is_cover": "EXPLO_IS_COVER",
	"explo_cover_title": "EXPLO_COVER_TITLE",
	"explo_cover_artist": "EXPLO_COVER_ARTIST",
	"explo_cover_original_release_id": "EXPLO_COVER_ORIGINAL_RELEASE_ID",
	"explo_cover_original_release_title": "EXPLO_COVER_ORIGINAL_RELEASE_TITLE",
	"explo_cover_original_release_artist": "EXPLO_COVER_ORIGINAL_RELEASE_ARTIST",
	"explo_cover_original_release_artist_ids": "EXPLO_COVER_ORIGINAL_RELEASE_ARTIST_IDS",
	"explo_cover_original_title": "EXPLO_COVER_ORIGINAL_TITLE",
	"explo_cover_original_artist": "EXPLO_COVER_ORIGINAL_ARTIST",
	"explo_cover_original_artist_ids": "EXPLO_COVER_ORIGINAL_ARTIST_IDS",
	"explo_cover_original_recording_id": "EXPLO_COVER_ORIGINAL_RECORDING_ID",
	"composer": "composer", "performer": "performer", "conductor": "conductor", "lyricist": "lyricist", "arranger": "arranger", "remixer": "remixer", "producer": "producer", "engineer": "engineer", "writer": "writer", "orchestra": "orchestra", "ensemble": "ensemble", "soloist": "soloist", "comment": "comment",
}

func metadataTag(field, extension string) string {
	ext := strings.ToLower(strings.TrimPrefix(extension, "."))
	overrides := map[string]string{}
	switch ext {
	case "mp3":
		overrides = map[string]string{
			"artist_credit":"ARTIST_CREDIT", "album_artist_credit":"ALBUM_ARTIST_CREDIT", "media":"TMED", "release_type":"MusicBrainz Album Type", "release_status":"MusicBrainz Album Status",
			"musicbrainz_track_id":"MusicBrainz Track Id", "musicbrainz_album_id":"MusicBrainz Album Id",
			"musicbrainz_artist_id":"MusicBrainz Artist Id", "musicbrainz_artist_ids":"MusicBrainz Artist Id", "musicbrainz_album_artist_id":"MusicBrainz Album Artist Id", "musicbrainz_album_artist_ids":"MusicBrainz Album Artist Id",
			"musicbrainz_release_group_id":"MusicBrainz Release Group Id", "musicbrainz_release_track_id":"MusicBrainz Release Track Id",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLEROMANIZED", "title_translated":"TITLETRANSLATED", "title_alternative":"TITLEALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTISTROMANIZED", "artist_translated":"ARTISTTRANSLATED", "artist_alternative":"ARTISTALTERNATIVE",
		}
	case "flac", "opus", "ogg":
		overrides = map[string]string{
			"album_artist":"albumartist", "album_artist_credit":"ALBUMARTIST_CREDIT", "artist_credit":"ARTIST_CREDIT", "artist_sort":"artistsort", "media":"Media",
			"release_type":"ReleaseType", "release_status":"ReleaseStatus",
			"musicbrainz_track_id":"MusicBrainz_TrackId", "musicbrainz_album_id":"MusicBrainz_AlbumId",
			"musicbrainz_artist_id":"MusicBrainz_ArtistId", "musicbrainz_artist_ids":"MusicBrainz_ArtistId", "musicbrainz_album_artist_id":"MusicBrainz_AlbumArtistId", "musicbrainz_album_artist_ids":"MusicBrainz_AlbumArtistId",
			"musicbrainz_release_group_id":"MusicBrainz_ReleaseGroupId", "musicbrainz_release_track_id":"MusicBrainz_ReleaseTrackId",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLE_ROMANIZED", "title_translated":"TITLE_TRANSLATED", "title_alternative":"TITLE_ALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTIST_ROMANIZED", "artist_translated":"ARTIST_TRANSLATED", "artist_alternative":"ARTIST_ALTERNATIVE",
		}
	case "ape", "wv", "mpc":
		overrides = map[string]string{
			"album_artist":"albumartist", "artist_sort":"artistsort", "media":"Media",
			"release_type":"MusicBrainz_AlbumType", "release_status":"MusicBrainz_AlbumStatus",
			"musicbrainz_track_id":"MusicBrainz_TrackId", "musicbrainz_album_id":"MusicBrainz_AlbumId",
			"musicbrainz_artist_id":"MusicBrainz_ArtistId", "musicbrainz_artist_ids":"MusicBrainz_ArtistId", "musicbrainz_album_artist_id":"MusicBrainz_AlbumArtistId", "musicbrainz_album_artist_ids":"MusicBrainz_AlbumArtistId",
			"musicbrainz_release_group_id":"MusicBrainz_ReleaseGroupId", "musicbrainz_release_track_id":"MusicBrainz_ReleaseTrackId",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLE_ROMANIZED", "title_translated":"TITLE_TRANSLATED", "title_alternative":"TITLE_ALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTIST_ROMANIZED", "artist_translated":"ARTIST_TRANSLATED", "artist_alternative":"ARTIST_ALTERNATIVE",
		}
	}
	if tag, ok := overrides[field]; ok { return tag }
	return allowedFields[field]
}

func requiresMetadataReadback(field string) bool {
	switch field {
	case "artist", "artist_credit", "album", "album_artist", "album_artist_credit",
		"date", "original_date", "release_type", "release_status",
		"musicbrainz_track_id", "musicbrainz_album_id", "musicbrainz_artist_id",
		"musicbrainz_artist_ids", "musicbrainz_album_artist_id", "musicbrainz_album_artist_ids",
		"musicbrainz_release_group_id", "musicbrainz_release_track_id",
		"explo_verified", "explo_verification_version", "explo_verification_method",
		"explo_verified_at", "explo_evidence_hash", "explo_single_collection_id",
		"explo_preferred_album_id", "explo_cover_relation_id", "explo_cover_approved", "explo_is_cover", "explo_cover_title", "explo_cover_artist", "explo_cover_original_release_id", "explo_cover_original_release_title", "explo_cover_original_release_artist", "explo_cover_original_release_artist_ids",
		"explo_cover_original_title", "explo_cover_original_artist",
		"explo_cover_original_artist_ids", "explo_cover_original_recording_id":
		return true
	default:
		return false
	}
}

func metadataTagAliases(field string) []string {
	switch field {
	case "original_title": return []string{"originaltitle", "original_title"}
	case "title_alternative": return []string{"titlealternative", "title_alternative"}
	case "original_artist": return []string{"originalartist", "original_artist"}
	case "artist_romanized": return []string{"artistromanized", "artist_romanized"}
	case "artist_translated": return []string{"artisttranslated", "artist_translated"}
	case "artist_alternative": return []string{"artistalternative", "artist_alternative"}
	case "title_romanized": return []string{"titleromanized", "title_romanized"}
	case "title_translated": return []string{"titletranslated", "title_translated"}
	case "album_artist": return []string{"album_artist", "albumartist"}
	case "artist_credit": return []string{"artist_credit", "artist credit"}
	case "album_artist_credit": return []string{"albumartist_credit", "album_artist_credit", "album artist credit"}
	case "release_country": return []string{"musicbrainz album release country", "releasecountry", "release_country"}
	case "isrc": return []string{"isrc", "tsrc"}
	case "artist_sort": return []string{"artist-sort", "artistsort"}
	case "album_artist_sort": return []string{"albumartistsort", "album_artist_sort", "album-artist-sort"}
	case "original_date": return []string{"originaldate", "original_date"}
	case "original_year": return []string{"originalyear", "original_year"}
	case "track_total": return []string{"tracktotal", "track_total"}
	case "disc_total": return []string{"disctotal", "disc_total"}
	case "media": return []string{"tmed", "media"}
	case "release_type": return []string{"musicbrainz album type", "releasetype", "musicbrainz_albumtype"}
	case "release_status": return []string{"musicbrainz album status", "releasestatus", "musicbrainz_albumstatus"}
	case "musicbrainz_track_id": return []string{"musicbrainz track id", "musicbrainz_trackid"}
	case "musicbrainz_album_id": return []string{"musicbrainz album id", "musicbrainz_albumid"}
	case "musicbrainz_artist_id", "musicbrainz_artist_ids": return []string{"musicbrainz artist id", "musicbrainz_artistid"}
	case "musicbrainz_album_artist_id", "musicbrainz_album_artist_ids": return []string{"musicbrainz album artist id", "musicbrainz_albumartistid"}
	case "musicbrainz_release_group_id": return []string{"musicbrainz release group id", "musicbrainz_releasegroupid"}
	case "musicbrainz_release_track_id": return []string{"musicbrainz release track id", "musicbrainz_releasetrackid"}
	case "explo_verified": return []string{"explo_verified"}
	case "explo_verification_version": return []string{"explo_verification_version"}
	case "explo_verification_method": return []string{"explo_verification_method"}
	case "explo_verified_at": return []string{"explo_verified_at"}
	case "explo_evidence_hash": return []string{"explo_evidence_hash"}
	case "explo_single_collection_id": return []string{"explo_single_collection_id", "explo single collection id"}
	case "explo_preferred_album_id": return []string{"explo_preferred_album_id"}
	case "explo_cover_relation_id": return []string{"explo_cover_relation_id"}
	case "explo_is_cover": return []string{"explo_is_cover"}
	case "explo_cover_title": return []string{"explo_cover_title"}
	case "explo_cover_artist": return []string{"explo_cover_artist"}
	case "explo_cover_original_release_id": return []string{"explo_cover_original_release_id"}
	case "explo_cover_original_release_title": return []string{"explo_cover_original_release_title"}
	case "explo_cover_original_release_artist": return []string{"explo_cover_original_release_artist"}
	case "explo_cover_original_release_artist_ids": return []string{"explo_cover_original_release_artist_ids"}
	case "explo_cover_approved": return []string{"explo_cover_approved"}
	case "explo_cover_original_title": return []string{"explo_cover_original_title"}
	case "explo_cover_original_artist": return []string{"explo_cover_original_artist"}
	case "explo_cover_original_artist_ids": return []string{"explo_cover_original_artist_ids"}
	case "explo_cover_original_recording_id": return []string{"explo_cover_original_recording_id"}
	default: return []string{allowedFields[field]}
	}
}

func (s Service) validateRoots() error {
	if !filepath.IsAbs(s.MusicRoot) || !filepath.IsAbs(s.DataRoot) {
		return errors.New("tenant music and data roots must be absolute paths")
	}
	for _, root := range []string{s.MusicRoot, s.DataRoot} {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return fmt.Errorf("resolve tenant root: %w", err)
		}
		absolute, err := filepath.Abs(root)
		if err != nil || resolved != absolute {
			return errors.New("tenant roots must be canonical directories")
		}
		info, err := os.Stat(absolute)
		if err != nil || !info.IsDir() {
			return errors.New("tenant root is not a directory")
		}
	}
	return nil
}

func (s Service) ensurePrivateDir(relative string) (string, error) {
	if err := s.validateRoots(); err != nil { return "", err }
	dir, err := tenant.ResolveWithinRoot(s.DataRoot, relative)
	if err != nil { return "", err }
	if err := os.MkdirAll(dir, 0700); err != nil { return "", err }
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil { return "", err }
	absolute, err := filepath.Abs(dir)
	if err != nil || resolved != absolute { return "", errors.New("repair storage directory must not contain symlinks") }
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return "", errors.New("repair storage path is not a private directory") }
	if err := os.Chmod(dir, 0700); err != nil { return "", err }
	return dir, nil
}

func (s Service) backupDir() string   { return filepath.Join(s.DataRoot, "metadata-repairs", "backups") }

func validMusicBrainzID(value string) bool {
	if len(value) != 36 { return false }
	if value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' { return false }
	for i, r := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 { continue }
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') { return false }
	}
	return true
}

func (s Service) CreateProposal(ctx context.Context, relativePath string, proposed map[string]string) (Proposal, error) {
	return s.CreateProposalWithExpectedHash(ctx, relativePath, proposed, "")
}

// CreateProposalWithExpectedHash rejects a proposal if the file no longer matches
// the exact catalogue snapshot used to establish a MusicBrainz track mapping.
func (s Service) CreateProposalWithExpectedHash(ctx context.Context, relativePath string, proposed map[string]string, expectedSHA256 string) (Proposal, error) {
	if err := s.validateRoots(); err != nil { return Proposal{}, err }
	if len(proposed) == 0 { return Proposal{}, errors.New("at least one metadata field is required") }
	if len(proposed) > len(allowedFields) { return Proposal{}, errors.New("too many metadata fields") }

	cleaned := make(map[string]string, len(proposed))
	for field, value := range proposed {
		field = strings.ToLower(strings.TrimSpace(field))
		if _, ok := allowedFields[field]; !ok { return Proposal{}, fmt.Errorf("unsupported metadata field: %s", field) }
		value = strings.TrimSpace(value)
		if strings.ContainsRune(value, 0) || len(value) > 4096 { return Proposal{}, fmt.Errorf("invalid value for metadata field %s", field) }
		if value != "" && (field == "explo_preferred_album_id" || field == "explo_cover_relation_id") && !validMusicBrainzID(value) {
			return Proposal{}, fmt.Errorf("invalid value for metadata field %s: expected a UUID", field)
		}
		if field == "explo_cover_approved" && value != "" && value != "0" && value != "1" {
			return Proposal{}, errors.New("explo_cover_approved must be 0 or 1")
		}
		if field == "explo_is_cover" && value != "" && value != "0" && value != "1" {
			return Proposal{}, errors.New("explo_is_cover must be 0 or 1")
		}
		if value != "" && field == "explo_cover_original_release_id" && !validMusicBrainzID(value) {
			return Proposal{}, fmt.Errorf("invalid value for metadata field %s: expected a MusicBrainz release UUID", field)
		}
		if value != "" && field == "explo_cover_original_recording_id" && !validMusicBrainzID(value) {
			return Proposal{}, fmt.Errorf("invalid value for metadata field %s: expected a MusicBrainz recording UUID", field)
		}
		if value != "" && (field == "musicbrainz_track_id" || field == "musicbrainz_release_track_id" || field == "musicbrainz_album_id" || field == "musicbrainz_release_group_id" || field == "musicbrainz_artist_id") && !validMusicBrainzID(value) {
			return Proposal{}, fmt.Errorf("invalid value for metadata field %s: expected a MusicBrainz UUID", field)
		}
		if value != "" && (field == "musicbrainz_artist_ids" || field == "musicbrainz_album_artist_id" || field == "musicbrainz_album_artist_ids" || field == "explo_cover_original_artist_ids" || field == "explo_cover_original_release_artist_ids") {
			ids := strings.FieldsFunc(value, func(r rune) bool { return r == ';' || r == ',' })
			if field == "musicbrainz_album_artist_id" && len(ids) != 1 { return Proposal{}, errors.New("musicbrainz_album_artist_id must contain exactly one MusicBrainz artist UUID; use musicbrainz_album_artist_ids for an ordered album artist credit") }
			if len(ids) == 0 || len(ids) > 100 { return Proposal{}, fmt.Errorf("invalid value for metadata field %s: expected 1 to 100 artist UUIDs", field) }
			for _, id := range ids { if !validMusicBrainzID(strings.TrimSpace(id)) { return Proposal{}, fmt.Errorf("invalid value for metadata field %s: every artist must have a MusicBrainz UUID", field) } }
		}
		cleaned[field] = value
	}
	if cleaned["explo_is_cover"] == "1" {
		if strings.TrimSpace(cleaned["explo_cover_title"]) == "" || strings.TrimSpace(cleaned["explo_cover_artist"]) == "" {
			return Proposal{}, errors.New("cover marking requires both a cover title and cover artist")
		}
		if cleaned["title"] != cleaned["explo_cover_title"] || cleaned["artist"] != cleaned["explo_cover_artist"] {
			return Proposal{}, errors.New("cover TITLE and ARTIST tags must match the persisted cover title and cover artist")
		}
	}
	target, err := tenant.ResolveWithinRoot(s.MusicRoot, relativePath)
	if err != nil { return Proposal{}, fmt.Errorf("invalid track path: %w", err) }
	info, err := os.Lstat(target)
	if err != nil { return Proposal{}, fmt.Errorf("inspect track: %w", err) }
	if !info.Mode().IsRegular() { return Proposal{}, errors.New("track must be a regular file, not a symlink or special file") }
	hash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if expectedSHA256 != "" && (len(expectedSHA256) != 64 || !strings.EqualFold(expectedSHA256, hash)) { return Proposal{}, ErrConflict }
	current, err := s.readTags(ctx, target)
	if err != nil { return Proposal{}, err }
	afterProbeHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if afterProbeHash != hash { return Proposal{}, ErrConflict }

	// Ordinary Release Classification may refresh original-work identifiers and
	// release metadata, but it must never replace a persisted cover's displayed
	// identity. The dedicated cover editor opts in by explicitly setting the
	// cover marker in the same proposal.
	coverMarked := current["explo_is_cover"] == "1" || current["explo_cover_approved"] == "1"
	coverEdit := cleaned["explo_is_cover"] == "1"
	if coverMarked && !coverEdit {
		for _, field := range []string{"title", "artist", "artist_credit", "album", "album_artist", "album_artist_credit", "musicbrainz_artist_id", "musicbrainz_artist_ids", "musicbrainz_album_artist_id", "musicbrainz_album_artist_ids"} {
			delete(cleaned, field)
		}
		if len(cleaned) == 0 { return Proposal{}, errors.New("release verification cannot alter a marked cover's identity; no safe metadata changes remain") }
	}

	id, err := newID()
	if err != nil { return Proposal{}, err }
	changes := make([]Change, 0, len(cleaned))
	for field, value := range cleaned {
		old := current[field]
		if old != value { changes = append(changes, Change{Field: field, Current: old, Proposed: value}) }
	}
	if len(changes) == 0 { return Proposal{}, errors.New("the proposed metadata does not change the existing tags") }
	sort.Slice(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })

	proposal := Proposal{
		ID: id, Path: filepath.Clean(relativePath), Current: current, Proposed: cleaned,
		Changes: changes, Status: "pending", CreatedAt: nowUTC(),
		OriginalSHA: hash, OriginalMode: uint32(info.Mode().Perm()),
	}
	if _, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals")); err != nil { return Proposal{}, err }
	if err := s.saveProposal(proposal); err != nil { return Proposal{}, err }
	return proposal, nil
}

// CreateArtworkProposal prepares a review-first track artwork replacement.
func (s Service) CreateArtworkProposal(ctx context.Context, relativePath, artworkPath string) (Proposal, error) {
	return s.createArtworkProposal(ctx, relativePath, "", artworkPath, false, false)
}

// CreateAlbumArtworkProposal writes the album cover into the selected album
// directory, independently of embedded artwork on each track.
func (s Service) CreateAlbumArtworkProposal(ctx context.Context, relativeTrackPath, albumRelativePath, artworkPath string) (Proposal, error) {
	return s.createArtworkProposal(ctx, relativeTrackPath, albumRelativePath, artworkPath, true, false)
}

func (s Service) CreateArtistArtworkProposal(ctx context.Context, relativeTrackPath, artistRelativePath, artworkPath string) (Proposal, error) {
	return s.createArtworkProposal(ctx, relativeTrackPath, artistRelativePath, artworkPath, true, true)
}

func (s Service) createArtworkProposal(ctx context.Context, relativePath, folderRelativePath, artworkPath string, forceFolder, artistFolder bool) (Proposal, error) {
	if err := s.validateRoots(); err != nil { return Proposal{}, err }
	target, err := s.safeTarget(relativePath)
	if err != nil { return Proposal{}, err }
	cover, err := s.safeArtwork(artworkPath)
	if err != nil { return Proposal{}, err }
	coverHash, err := fileSHA256(cover)
	if err != nil { return Proposal{}, err }
	info, err := os.Lstat(target)
	if err != nil { return Proposal{}, err }
	originalHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	current, err := s.readTags(ctx, target)
	if err != nil { return Proposal{}, err }
	if afterReadHash, hashErr := fileSHA256(target); hashErr != nil || afterReadHash != originalHash { return Proposal{}, ErrConflict }
	id, err := newID()
	if err != nil { return Proposal{}, err }
	artworkMode := "embedded"
	artworkTarget := ""
	artworkOriginalHash := ""
	artworkHadOriginal := false
	artworkOriginalMode := uint32(0)
	changeDescription := "embedded cover image"
	artworkAlbumPath := ""
	artworkArtistPath := ""
	if forceFolder {
		folderDir, dirErr := s.safeAlbumDirectory(folderRelativePath)
		if dirErr != nil { return Proposal{}, dirErr }
		if artistFolder {
			artworkMode = "artist-folder"
			changeDescription = "artist folder image (artist.jpg), separate from album and track artwork"
			artworkTarget, err = s.artistArtworkTargetForDirectory(folderDir)
			artworkArtistPath = filepath.ToSlash(filepath.Clean(filepath.FromSlash(folderRelativePath)))
		} else {
			artworkMode = "album-folder"
			changeDescription = "album folder cover image, separate from individual track artwork"
			artworkTarget, err = s.folderArtworkTargetForDirectory(folderDir)
			artworkAlbumPath = filepath.ToSlash(filepath.Clean(filepath.FromSlash(folderRelativePath)))
		}
		if err != nil { return Proposal{}, err }
		if coverInfo, statErr := os.Lstat(artworkTarget); statErr == nil {
			if !coverInfo.Mode().IsRegular() || coverInfo.Mode()&os.ModeSymlink != 0 { return Proposal{}, errors.New("existing folder artwork is not a regular file") }
			artworkHadOriginal = true
			artworkOriginalMode = uint32(coverInfo.Mode().Perm())
			artworkOriginalHash, err = fileSHA256(artworkTarget)
			if err != nil { return Proposal{}, err }
		} else if !os.IsNotExist(statErr) { return Proposal{}, statErr }
	} else if !supportsEmbeddedArtwork(filepath.Ext(target)) {
		artworkMode = "folder"
		changeDescription = "folder cover image shared by tracks in this directory"
		artworkTarget, err = s.folderArtworkTarget(target)
		if err != nil { return Proposal{}, err }
		if coverInfo, statErr := os.Lstat(artworkTarget); statErr == nil {
			if !coverInfo.Mode().IsRegular() || coverInfo.Mode()&os.ModeSymlink != 0 { return Proposal{}, errors.New("existing folder artwork is not a regular file") }
			artworkHadOriginal = true
			artworkOriginalMode = uint32(coverInfo.Mode().Perm())
			artworkOriginalHash, err = fileSHA256(artworkTarget)
			if err != nil { return Proposal{}, err }
		} else if !os.IsNotExist(statErr) { return Proposal{}, statErr }
	}
	proposal := Proposal{
		ID:id, Path:filepath.Clean(relativePath), Current:current, Proposed:map[string]string{},
		Changes:[]Change{{Field:"artwork", Current:"existing artwork", Proposed:changeDescription}},
		Status:"pending", CreatedAt:nowUTC(), OriginalSHA:originalHash,
		OriginalMode:uint32(info.Mode().Perm()), ArtworkPath:cover, ArtworkSHA:coverHash,
		ArtworkMode:artworkMode, ArtworkTargetPath:artworkTarget, ArtworkAlbumPath:artworkAlbumPath, ArtworkArtistPath:artworkArtistPath, ArtworkOriginalSHA:artworkOriginalHash,
		ArtworkHadOriginal:artworkHadOriginal, ArtworkOriginalMode:artworkOriginalMode,
	}
	if _, err := s.ensurePrivateDir(filepath.Join("metadata-repairs","proposals")); err != nil { return Proposal{}, err }
	if err := s.saveProposal(proposal); err != nil { return Proposal{}, err }
	return proposal,nil
}

// CreateArtworkURLProposal downloads artwork only from the Cover Art Archive
// and its archive.org image host, validates it, and creates the same rollback-safe
// proposal used for user-uploaded covers.
func (s Service) CreateArtworkURLProposal(ctx context.Context, relativePath, artworkURL string) (Proposal, error) {
	return s.createArtworkURLProposal(ctx, relativePath, "", artworkURL, false, false)
}

func (s Service) CreateAlbumArtworkURLProposal(ctx context.Context, relativeTrackPath, albumRelativePath, artworkURL string) (Proposal, error) {
	return s.createArtworkURLProposal(ctx, relativeTrackPath, albumRelativePath, artworkURL, true, false)
}

func (s Service) createArtworkURLProposal(ctx context.Context, relativePath, folderRelativePath, artworkURL string, forceFolder, artistFolder bool) (result Proposal, retErr error) {
	if _, err := s.safeTarget(relativePath); err != nil { return Proposal{}, err }
	parsed, err := url.Parse(strings.TrimSpace(artworkURL))
	if err != nil || parsed.Scheme != "https" || !allowedArtworkHost(parsed.Hostname()) || parsed.User != nil || parsed.Port() != "" {
		return Proposal{}, errors.New("artwork URL must be a secure Cover Art Archive image URL")
	}
	client := &http.Client{Timeout:20*time.Second, CheckRedirect:func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || !allowedArtworkHost(req.URL.Hostname()) || req.URL.User != nil || req.URL.Port() != "" {
			return errors.New("artwork redirect is not allowed")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx,http.MethodGet,parsed.String(),nil)
	if err != nil { return Proposal{}, err }
	req.Header.Set("User-Agent","Explo metadata artwork repair")
	response, err := client.Do(req)
	if err != nil { return Proposal{}, fmt.Errorf("download Cover Art Archive image: %w",err) }
	defer func() { if closeErr := response.Body.Close(); closeErr != nil { retErr = errors.Join(retErr, fmt.Errorf("close Cover Art Archive response: %w", closeErr)) } }()
	if response.StatusCode != http.StatusOK { return Proposal{}, fmt.Errorf("cover art archive returned HTTP %d",response.StatusCode) }
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	ext := ""
	switch contentType { case "image/jpeg": ext=".jpg"; case "image/png": ext=".png"; case "image/webp": ext=".webp"; default: return Proposal{}, errors.New("cover art archive returned an unsupported image type") }
	data, err := io.ReadAll(io.LimitReader(response.Body,(10<<20)+1))
	if err != nil || len(data)==0 || len(data)>10<<20 { return Proposal{}, errors.New("cover art archive image is empty or exceeds 10 MiB") }
	dir, err := s.ensurePrivateDir(filepath.Join("cache","covers"))
	if err != nil { return Proposal{}, err }
	id, err := newID()
	if err != nil { return Proposal{}, err }
	path := filepath.Join(dir,"repair-"+id+ext)
	file, err := os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
	if err != nil { return Proposal{}, err }
	_, writeErr := file.Write(data)
	if writeErr == nil { writeErr = file.Sync() }
	closeErr := file.Close()
	if writeErr != nil { _=os.Remove(path); return Proposal{}, writeErr }
	if closeErr != nil { _=os.Remove(path); return Proposal{}, closeErr }
	var proposal Proposal
	if forceFolder {
		if artistFolder {
			proposal, err = s.CreateArtistArtworkProposal(ctx, relativePath, folderRelativePath, path)
		} else {
			proposal, err = s.CreateAlbumArtworkProposal(ctx, relativePath, folderRelativePath, path)
		}
	} else {
		proposal, err = s.CreateArtworkProposal(ctx, relativePath, path)
	}
	if err != nil { _=os.Remove(path); return Proposal{}, err }
	return proposal,nil
}

func allowedArtworkHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	approved := host == "coverartarchive.org" || strings.HasSuffix(host,".coverartarchive.org") || strings.HasSuffix(host,".archive.org") ||
		host == "googleusercontent.com" || strings.HasSuffix(host,".googleusercontent.com") ||
		host == "ggpht.com" || strings.HasSuffix(host,".ggpht.com") ||
		host == "ytimg.com" || strings.HasSuffix(host,".ytimg.com")
	if !approved { return false }
	ips, err := net.LookupIP(host)
	if err != nil || len(ips)==0 { return false }
	for _, ip := range ips { if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() { return false } }
	return true
}

// SuggestArtwork performs a read-only MusicBrainz/Cover Art Archive lookup for
// an existing library file; it never runs the enrichment/tag-writing pipeline.
func (s Service) SuggestArtwork(ctx context.Context, relativePath string) (discovery.MusicBrainzPreview, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return discovery.MusicBrainzPreview{}, err }
	current, err := s.readTags(ctx,target)
	if err != nil { return discovery.MusicBrainzPreview{}, err }
	duration := 0
	probe := exec.CommandContext(ctx,s.ffprobePath(),"-v","error","-show_entries","format=duration","-of","default=noprint_wrappers=1:nokey=1",target)
	if output, probeErr := probe.Output(); probeErr == nil {
		if seconds, parseErr := strconv.ParseFloat(strings.TrimSpace(string(output)),64); parseErr == nil && seconds > 0 { duration = int(seconds*1000) }
	}
	return discovery.LookupMusicBrainzPreview(ctx,util.NewHttp(util.HttpClientConfig{Timeout:20}),current["title"],current["artist"],current["album"],duration)
}

type YTMusicArtworkSuggestion struct {
	Found bool `json:"found"`
	CoverURL string `json:"coverUrl,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

type ytMusicArtworkResult struct {
	Title string `json:"title"`
	Artist string `json:"artist"`
	Album string `json:"album"`
	CoverURL string `json:"coverUrl"`
}

func (s Service) SuggestYTMusicArtwork(ctx context.Context, relativePath string) (YTMusicArtworkSuggestion, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return YTMusicArtworkSuggestion{}, err }
	current, err := s.readTags(ctx, target)
	if err != nil { return YTMusicArtworkSuggestion{}, err }
	title, artist := strings.TrimSpace(current["title"]), strings.TrimSpace(current["artist"])
	if title == "" || artist == "" { return YTMusicArtworkSuggestion{}, errors.New("track needs a title and artist before YouTube Music artwork can be searched") }
	authFile := strings.TrimSpace(s.YTMusicAuthFile)
	if authFile == "" { return YTMusicArtworkSuggestion{}, errors.New("YouTube Music browser authentication path is not configured") }
	authInfo, err := os.Lstat(authFile)
	if err != nil { return YTMusicArtworkSuggestion{}, errors.New("YouTube Music browser authentication is not configured for this account") }
	if !authInfo.Mode().IsRegular() || authInfo.Mode()&os.ModeSymlink != 0 { return YTMusicArtworkSuggestion{}, errors.New("YouTube Music browser authentication file is not a regular file") }
	query := strings.TrimSpace(title + " " + artist + " " + current["album"])
	lookupCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(lookupCtx, "python3", "search_ytmusic.py", query, "10", authFile)
	output, err := cmd.Output()
	if err != nil { return YTMusicArtworkSuggestion{}, fmt.Errorf("YouTube Music artwork search failed: %w", err) }
	var results []ytMusicArtworkResult
	if err := json.Unmarshal(output, &results); err != nil { return YTMusicArtworkSuggestion{}, fmt.Errorf("parse YouTube Music artwork search results: %w", err) }
	best, bestScore := ytMusicArtworkResult{}, 0
	for _, result := range results {
		if strings.TrimSpace(result.CoverURL) == "" { continue }
		if parsed, parseErr := url.Parse(result.CoverURL); parseErr != nil || parsed.Scheme != "https" || !allowedArtworkHost(parsed.Hostname()) || parsed.User != nil || parsed.Port() != "" { continue }
		titleScore := artworkTextMatchScore(title, result.Title)
		artistScore := artworkTextMatchScore(artist, result.Artist)
		if titleScore == 0 || artistScore == 0 { continue }
		score := titleScore*2 + artistScore
		if album := strings.TrimSpace(current["album"]); album != "" && result.Album != "" { score += artworkTextMatchScore(album, result.Album) }
		if score > bestScore { best, bestScore = result, score }
	}
	if bestScore < 3 { return YTMusicArtworkSuggestion{Found:false}, nil }
	return YTMusicArtworkSuggestion{Found:true, CoverURL:best.CoverURL, Metadata:map[string]string{"title":best.Title,"artist":best.Artist,"album":best.Album}}, nil
}

func artworkTextMatchScore(wanted, candidate string) int {
	normalize := func(value string) string {
		value = strings.ToLower(strings.TrimSpace(value))
		return strings.Join(strings.Fields(value), " ")
	}
	wanted, candidate = normalize(wanted), normalize(candidate)
	if wanted == "" || candidate == "" { return 0 }
	if wanted == candidate { return 3 }
	if strings.Contains(candidate, wanted) || strings.Contains(wanted, candidate) { return 1 }
	return 0
}

func supportsEmbeddedArtwork(extension string) bool {
	switch strings.ToLower(extension) {
	case ".mp3", ".flac", ".m4a", ".m4b":
		return true
	default:
		return false
	}
}

func (s Service) safeAlbumDirectory(relative string) (string, error) {
	if err := s.validateRoots(); err != nil { return "", err }
	root, err := filepath.Abs(s.MusicRoot)
	if err != nil { return "", err }
	dir := root
	if strings.TrimSpace(relative) != "" && relative != "." {
		dir, err = tenant.ResolveWithinRoot(root, filepath.FromSlash(relative))
		if err != nil { return "", errors.New("album directory is outside the tenant music root") }
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("album artwork directory must be an existing regular directory")
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return "", errors.New("album artwork directory must be canonical and must not be a symlink")
	}
	return dir, nil
}

func (s Service) folderArtworkTarget(trackTarget string) (string, error) {
	return s.folderArtworkTargetForDirectory(filepath.Dir(trackTarget))
}

func (s Service) folderArtworkTargetForDirectory(dir string) (string, error) {
	root, err := filepath.Abs(s.MusicRoot)
	if err != nil { return "", err }
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("folder artwork directory is outside the tenant music root")
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return "", errors.New("folder artwork directory must be canonical and must not be a symlink")
	}
	entries, err := os.ReadDir(dir)
	if err != nil { return "", err }
	names := []string{"cover.jpg","cover.jpeg","cover.png","folder.jpg","folder.jpeg","folder.png","front.jpg","front.jpeg","front.png","album.jpg","album.jpeg","album.png"}
	for _, wanted := range names {
		for _, entry := range entries {
			if !strings.EqualFold(entry.Name(), wanted) { continue }
			candidate := filepath.Join(dir, entry.Name())
			info, statErr := os.Lstat(candidate)
			if statErr != nil { return "", statErr }
			if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { continue }
			return candidate, nil
		}
	}
	return filepath.Join(dir, "cover.jpg"), nil
}

func (s Service) safeFolderArtworkTarget(relativeTrackPath, candidate string) (string, error) {
	track, err := s.safeTarget(relativeTrackPath)
	if err != nil { return "", err }
	return s.safeFolderArtworkTargetInDirectory(filepath.Dir(track), candidate)
}

func (s Service) safeFolderArtworkTargetInDirectory(dir, candidate string) (string, error) {
	root, err := filepath.Abs(s.MusicRoot)
	if err != nil { return "", err }
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("folder artwork directory is outside the tenant music root")
	}
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil || resolvedDir != dir { return "", errors.New("folder artwork directory must be canonical and must not be a symlink") }
	path, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil || filepath.Dir(path) != dir { return "", errors.New("folder artwork target must remain inside its selected directory") }
	allowed := map[string]bool{
		"cover.jpg":true,"cover.jpeg":true,"cover.png":true,"folder.jpg":true,"folder.jpeg":true,"folder.png":true,
		"front.jpg":true,"front.jpeg":true,"front.png":true,"album.jpg":true,"album.jpeg":true,"album.png":true,"artist.jpg":true,"artist.jpeg":true,"artist.png":true,"artist.webp":true,
	}
	if !allowed[strings.ToLower(filepath.Base(path))] { return "", errors.New("folder artwork target has an unsupported filename") }
	info, statErr := os.Lstat(path)
	if statErr == nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) { return "", errors.New("folder artwork target is not a regular file") }
	if statErr != nil && !os.IsNotExist(statErr) { return "", statErr }
	return path, nil
}

func (s Service) artistArtworkTargetForDirectory(dir string) (string, error) {
	root, err := filepath.Abs(s.MusicRoot)
	if err != nil { return "", err }
	relative, err := filepath.Rel(root, dir)
	if err != nil { return "", err }
	if _, err := s.safeAlbumDirectory(relative); err != nil { return "", err }
	entries, err := os.ReadDir(dir)
	if err != nil { return "", err }
	for _, name := range []string{"artist.jpg", "artist.jpeg", "artist.png", "artist.webp"} {
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), name) {
				candidate := filepath.Join(dir, entry.Name())
				info, statErr := os.Lstat(candidate)
				if statErr != nil { return "", statErr }
				if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return "", errors.New("existing artist artwork is not a regular file") }
				return candidate, nil
			}
		}
	}
	return filepath.Join(dir, "artist.jpg"), nil
}

func (s Service) safeFolderArtworkProposalTarget(p Proposal) (string, error) {
	if p.ArtworkMode == "album-folder" || p.ArtworkMode == "artist-folder" {
		relative := p.ArtworkAlbumPath
		if p.ArtworkMode == "artist-folder" { relative = p.ArtworkArtistPath }
		dir, err := s.safeAlbumDirectory(relative)
		if err != nil { return "", err }
		return s.safeFolderArtworkTargetInDirectory(dir, p.ArtworkTargetPath)
	}
	return s.safeFolderArtworkTarget(p.Path, p.ArtworkTargetPath)
}

func (s Service) safeArtwork(candidate string) (string,error) {
	if !filepath.IsAbs(candidate) { return "", errors.New("artwork path must be an absolute private-cache path") }
	root, err := filepath.Abs(s.DataRoot)
	if err != nil { return "", err }
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil || resolvedRoot != root { return "", errors.New("tenant data root must be canonical") }
	dir := filepath.Join(root,"cache","covers")
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil || resolvedDir != dir { return "", errors.New("private artwork directory must not contain symlinks") }
	path, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil { return "", err }
	rel, err := filepath.Rel(dir,path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel,".."+string(filepath.Separator)) { return "", errors.New("artwork must be uploaded to the tenant's private cover cache") }
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() == 0 || info.Size() > 10<<20 { return "", errors.New("uploaded artwork is unavailable, oversized or unsafe") }
	probeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	probe := exec.CommandContext(probeCtx,s.ffprobePath(),"-v","error","-select_streams","v:0","-show_entries","stream=width,height","-of","json",path)
	output, err := probe.Output()
	if err != nil { return "", errors.New("uploaded artwork is not a readable image") }
	var dimensions struct { Streams []struct { Width int `json:"width"`; Height int `json:"height"` } `json:"streams"` }
	if err := json.Unmarshal(output,&dimensions); err != nil || len(dimensions.Streams)==0 || dimensions.Streams[0].Width<1 || dimensions.Streams[0].Height<1 || dimensions.Streams[0].Width>12000 || dimensions.Streams[0].Height>12000 || int64(dimensions.Streams[0].Width)*int64(dimensions.Streams[0].Height)>50000000 { return "", errors.New("uploaded artwork has invalid image dimensions") }
	return path,nil
}

// SuggestProposal binds provider enrichment to the exact file version that was
// inspected. A file changed during enrichment never receives a stale proposal.
func (s Service) SuggestProposal(ctx context.Context, relativePath string) (Proposal, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return Proposal{}, err }
	beforeHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	suggested, err := s.SuggestMetadata(ctx, relativePath)
	if err != nil { return Proposal{}, err }
	afterHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if afterHash != beforeHash { return Proposal{}, ErrConflict }
	proposal, err := s.CreateProposal(ctx, relativePath, suggested)
	if err != nil { return Proposal{}, err }
	if proposal.OriginalSHA != afterHash {
		if dir, dirErr := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals")); dirErr == nil {
			_ = os.Remove(filepath.Join(dir, proposal.ID+".json"))
		}
		return Proposal{}, ErrConflict
	}
	return proposal, nil
}

// InspectArtistCredits returns the artist-related fields currently embedded in
// one tenant-owned audio file. It is read-only and exposes every supported
// artist accreditation separately for manual review.
func (s Service) InspectArtistCredits(ctx context.Context, relativePath string) (map[string]string, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return nil, err }
	return s.readTags(ctx, target)
}

// ResearchArtistCredits checks primary and album-artist credits independently.
// A MusicBrainz outage is returned as a review message, never as an invalid
// credit or a partially accepted segmentation.
func (s Service) ResearchArtistCredits(ctx context.Context, relativePath string) (map[string]any, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return nil, err }
	current, err := s.readTags(ctx, target)
	if err != nil { return nil, err }
	result := map[string]any{"path": relativePath, "credits": map[string]any{}}
	credits := map[string]string{"artist": current["artist"], "album_artist": current["album_artist"]}
	out := result["credits"].(map[string]any)
	client := util.NewHttp(util.HttpClientConfig{Timeout: 15})
	for field, credit := range credits {
		if strings.TrimSpace(credit) == "" { continue }
		names, needsReview, reason := discovery.ResearchMusicBrainzArtistCredit(ctx, client, credit)
		out[field] = map[string]any{"original": credit, "artists": names, "needs_review": needsReview, "reason": reason}
	}
	return result, nil
}

// SuggestMetadata runs the existing MusicBrainz enrichment pipeline against an
// already-owned track and returns candidate tags. It never writes to the file.
func (s Service) SuggestMetadata(ctx context.Context, relativePath string) (map[string]string, error) {
	if err := s.validateRoots(); err != nil { return nil, err }
	target, err := tenant.ResolveWithinRoot(s.MusicRoot, relativePath)
	if err != nil { return nil, fmt.Errorf("invalid track path: %w", err) }
	info, err := os.Lstat(target)
	if err != nil { return nil, err }
	if !info.Mode().IsRegular() { return nil, errors.New("track must be a regular file, not a symlink or special file") }
	current, err := s.readTags(ctx, target)
	if err != nil { return nil, err }
	track := &models.Track{
		Title: current["title"], CleanTitle: current["title"],
		Artist: current["artist"], MainArtist: current["artist"],
		Album: current["album"], AlbumArtist: current["album_artist"],
		ArtistSort: current["artist_sort"], OriginalDate: current["date"],
		Genres: current["genre"],
		TrackNumber: parseLeadingInt(current["track"]), TrackTotal: parseTrailingInt(current["track"]),
		DiscNumber: parseLeadingInt(current["disc"]), DiscTotal: parseTrailingInt(current["disc"]),
		
		
		
		
		
		ReleaseType: current["release_type"], ReleaseStatus: current["release_status"],
		Media: current["media"],
	}
	if year := strings.TrimSpace(current["original_year"]); year != "" {
		track.OriginalYear, _ = strconv.Atoi(year)
	} else if len(track.OriginalDate) >= 4 {
		track.OriginalYear, _ = strconv.Atoi(track.OriginalDate[:4])
	}
	probe := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", target)
	if duration, probeErr := probe.Output(); probeErr == nil {
		if seconds, parseErr := strconv.ParseFloat(strings.TrimSpace(string(duration)), 64); parseErr == nil && seconds > 0 {
			track.Duration = int(seconds * 1000)
		}
	}
	if strings.TrimSpace(track.Title) == "" || strings.TrimSpace(track.Artist) == "" {
		return nil, errors.New("track needs a title and artist before metadata enrichment")
	}
	discovery.EnrichYTMusicMetadata(util.NewHttp(util.HttpClientConfig{Timeout: 10}), []*models.Track{track})
	suggested := map[string]string{
		"title": track.Title, "title_translated": track.TitleTranslated, "artist": track.Artist, "artist_translated": track.ArtistTranslated, "album": track.Album,
		"album_artist": track.AlbumArtist, "artist_sort": track.ArtistSort,
		"date": track.OriginalDate, "genre": track.Genres,
		"track": strconv.Itoa(track.TrackNumber), "track_total": strconv.Itoa(track.TrackTotal),
		"disc": strconv.Itoa(track.DiscNumber), "disc_total": strconv.Itoa(track.DiscTotal),
		"original_year": strconv.Itoa(track.OriginalYear), "media": track.Media,
		"release_type": track.ReleaseType, "release_status": track.ReleaseStatus,
		"musicbrainz_track_id": track.MusicBrainzTrackID,
		"musicbrainz_album_id": track.MusicBrainzAlbumID,
		"musicbrainz_artist_id": track.MusicBrainzArtistID,
		"musicbrainz_album_artist_id": track.MusicBrainzAlbumArtistID,
		"musicbrainz_release_group_id": track.MusicBrainzReleaseGroupID,
		"musicbrainz_release_track_id": track.MusicBrainzReleaseTrackID,
	}
	// Keep Japanese/Chinese source titles intact when MusicBrainz offers a
	// Latin-script form. Store the latter as an optional romanised title instead.
	if hasCJK(current["title"]) && !hasCJK(track.Title) && strings.TrimSpace(track.Title) != "" {
		suggested["title"] = current["title"]
		if strings.TrimSpace(current["original_title"]) == "" { suggested["original_title"] = current["title"] }
		suggested["title_romanized"] = track.Title
	}
	if hasCJK(current["artist"]) && !hasCJK(track.Artist) && strings.TrimSpace(track.Artist) != "" {
		suggested["artist"] = current["artist"]
		if strings.TrimSpace(current["original_artist"]) == "" { suggested["original_artist"] = current["artist"] }
		suggested["artist_romanized"] = track.Artist
	}
	for key, value := range suggested { if strings.TrimSpace(value) == "" || value == "0" { delete(suggested, key) } }
	if len(suggested) == 0 { return nil, errors.New("metadata provider did not return a usable match") }
	return suggested, nil
}

func (s Service) GetProposal(id string) (Proposal, error) {
	if !validID(id) { return Proposal{}, ErrNotFound }
	return s.loadProposal(id)
}

func (s Service) Apply(ctx context.Context, id string) (Proposal, error) {
	unlock := s.lockOperations()
	defer unlock()
	return s.applyLocked(ctx, id)
}

// ApplyBatch applies only the explicitly supplied pending proposals. It holds
// the tenant repair lock for the complete batch, preflights every source before
// changing any file, and restores already-applied members in reverse order if
// a later member fails. Folder moves are intentionally outside this operation;
// Folder Integrity owns all filesystem organisation.
type metadataBatchJournal struct {
	ID string `json:"id"`
	ProposalIDs []string `json:"proposal_ids"`
	Status string `json:"status"`
	UpdatedAt string `json:"updated_at"`
}

func (s Service) saveBatchJournal(j metadataBatchJournal) (retErr error) {
	dir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "batches"))
	if err != nil { return err }
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil { return err }
	file, err := os.CreateTemp(dir, ".batch-*.tmp")
	if err != nil { return err }
	name := file.Name()
	defer func() { if removeErr := os.Remove(name); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) { retErr = errors.Join(retErr, removeErr) } }()
	if err := file.Chmod(0600); err != nil { _ = file.Close(); return err }
	if _, err := file.Write(data); err != nil { _ = file.Close(); return err }
	if err := file.Sync(); err != nil { _ = file.Close(); return err }
	if err := file.Close(); err != nil { return err }
	if err := os.Rename(name, filepath.Join(dir, j.ID+".json")); err != nil { return err }
	return syncDirectory(dir)
}

// recoverBatchesLocked rolls back any batch interrupted before its durable
// completed marker. The manifest contains the complete proposal ID set before
// the first file is touched, so a crash between a file replacement and a
// journal update is still recoverable by inspecting each proposal's state.
func (s Service) recoverBatchesLocked() error {
	dir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "batches"))
	if err != nil { return err }
	entries, err := os.ReadDir(dir)
	if err != nil { return err }
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") { continue }
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil { return err }
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return errors.New("batch recovery manifest is not a regular file") }
		data, err := os.ReadFile(path)
		if err != nil { return err }
		var journal metadataBatchJournal
		if err := json.Unmarshal(data, &journal); err != nil { return fmt.Errorf("read metadata batch recovery manifest %s: %w", entry.Name(), err) }
		if !validID(journal.ID) || journal.ID+".json" != entry.Name() || len(journal.ProposalIDs) == 0 || len(journal.ProposalIDs) > 500 {
			return errors.New("metadata batch recovery manifest failed validation")
		}
		if journal.Status == "completed" || journal.Status == "rolled_back" { continue }
		if journal.Status != "applying" { return errors.New("metadata batch recovery manifest has an unknown state") }
		var rollbackErrors []error
		for i := len(journal.ProposalIDs)-1; i >= 0; i-- {
			p, loadErr := s.loadProposal(journal.ProposalIDs[i])
			if errors.Is(loadErr, ErrNotFound) { rollbackErrors = append(rollbackErrors, loadErr); continue }
			if loadErr != nil { rollbackErrors = append(rollbackErrors, loadErr); continue }
			if p.Status == "applied" {
				if _, restoreErr := s.restoreLocked(p.ID); restoreErr != nil { rollbackErrors = append(rollbackErrors, fmt.Errorf("restore interrupted proposal %s: %w", p.ID, restoreErr)) }
			} else if p.Status != "pending" && p.Status != "restored" {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("proposal %s has unexpected state %q during batch recovery", p.ID, p.Status))
			}
		}
		if len(rollbackErrors) > 0 { return fmt.Errorf("interrupted metadata batch %s needs recovery: %w", journal.ID, errors.Join(rollbackErrors...)) }
		journal.Status = "rolled_back"
		journal.UpdatedAt = nowUTC()
		if err := s.saveBatchJournal(journal); err != nil { return fmt.Errorf("persist metadata batch recovery result: %w", err) }
	}
	return nil
}

func (s Service) ApplyBatch(ctx context.Context, ids []string) ([]Proposal, error) {
	if len(ids) == 0 || len(ids) > 500 {
		return nil, errors.New("batch must contain between 1 and 500 explicit proposal IDs")
	}
	unlock := s.lockOperations()
	defer unlock()
	if err := s.recoverBatchesLocked(); err != nil { return nil, err }

	seen := make(map[string]struct{}, len(ids))
	seenPaths := make(map[string]struct{}, len(ids))
	proposals := make([]Proposal, 0, len(ids))
	for _, id := range ids {
		if !validID(id) { return nil, errors.New("batch contains an invalid proposal ID") }
		if _, exists := seen[id]; exists { return nil, errors.New("batch contains a duplicate proposal ID") }
		seen[id] = struct{}{}
		p, err := s.loadProposal(id)
		if err != nil { return nil, err }
		if p.Status != "pending" { return nil, ErrState }
		cleanPath := filepath.Clean(p.Path)
		if _, exists := seenPaths[cleanPath]; exists { return nil, errors.New("batch contains multiple proposals for the same track") }
		seenPaths[cleanPath] = struct{}{}
		if p.ArtworkMode != "" || p.ArtworkPath != "" { return nil, errors.New("artwork proposals cannot be included in metadata batches") }
		target, err := s.safeTarget(p.Path)
		if err != nil { return nil, err }
		hash, err := fileSHA256(target)
		if err != nil { return nil, err }
		if hash != p.OriginalSHA { return nil, ErrConflict }
		proposals = append(proposals, p)
	}
	batchID, err := newID()
	if err != nil { return nil, err }
	journal := metadataBatchJournal{ID: batchID, ProposalIDs: append([]string(nil), ids...), Status: "applying", UpdatedAt: nowUTC()}
	if err := s.saveBatchJournal(journal); err != nil { return nil, fmt.Errorf("persist metadata batch recovery manifest: %w", err) }
	applied := make([]Proposal, 0, len(proposals))
	for _, p := range proposals {
		if err := ctx.Err(); err != nil {
			rollbackErr := s.rollbackBatchLocked(applied, err)
			if !strings.Contains(rollbackErr.Error(), "rollback incomplete") { journal.Status = "rolled_back"; journal.UpdatedAt = nowUTC(); _ = s.saveBatchJournal(journal) }
			return nil, rollbackErr
		}
		result, err := s.applyLocked(ctx, p.ID)
		if err != nil {
			rollbackErr := s.rollbackBatchLocked(applied, err)
			if !strings.Contains(rollbackErr.Error(), "rollback incomplete") { journal.Status = "rolled_back"; journal.UpdatedAt = nowUTC(); _ = s.saveBatchJournal(journal) }
			return nil, rollbackErr
		}
		applied = append(applied, result)
	}
	journal.Status = "completed"
	journal.UpdatedAt = nowUTC()
	if err := s.saveBatchJournal(journal); err != nil {
		rollbackErr := s.rollbackBatchLocked(applied, err)
		if !strings.Contains(rollbackErr.Error(), "rollback incomplete") { journal.Status = "rolled_back"; journal.UpdatedAt = nowUTC(); _ = s.saveBatchJournal(journal) }
		return nil, rollbackErr
	}
	return applied, nil
}

func (s Service) rollbackBatchLocked(applied []Proposal, cause error) error {
	var rollbackErrors []error
	for i := len(applied)-1; i >= 0; i-- {
		if _, err := s.restoreLocked(applied[i].ID); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("rollback proposal %s: %w", applied[i].ID, err))
		}
	}
	if len(rollbackErrors) > 0 {
		return fmt.Errorf("metadata batch failed: %w; rollback incomplete: %w", cause, errors.Join(rollbackErrors...))
	}
	return fmt.Errorf("metadata batch failed; all previously applied tracks were restored: %w", cause)
}

func (s Service) applyLocked(ctx context.Context, id string) (result Proposal, retErr error) {
	p, err := s.loadProposal(id)
	if err != nil { return Proposal{}, err }
	if p.Status != "pending" { return Proposal{}, ErrState }
	target, err := s.safeTarget(p.Path)
	if err != nil { return Proposal{}, err }
	currentHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	if p.ArtworkMode == "folder" || p.ArtworkMode == "album-folder" || p.ArtworkMode == "artist-folder" { return s.applyFolderArtwork(ctx,p,target) }

	backupDir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "backups"))
	if err != nil { return Proposal{}, err }
	ext := filepath.Ext(target)
	backup := filepath.Join(backupDir, p.ID+ext)
	if err := copyExclusive(target, backup, 0600); err != nil { return Proposal{}, fmt.Errorf("create original-file backup: %w", err) }
	backupHash, err := fileSHA256(backup)
	if err != nil || backupHash != p.OriginalSHA {
		_ = os.Remove(backup)
		if err != nil { return Proposal{}, fmt.Errorf("verify original-file backup: %w", err) }
		return Proposal{}, ErrConflict
	}
	originalAudioPackets, err := s.audioPacketHashes(ctx, target)
	if err != nil { _ = os.Remove(backup); return Proposal{}, fmt.Errorf("verify original audio stream: %w", err) }
	keepBackup := false
	defer func() { if !keepBackup { _ = os.Remove(backup) } }()
	p.BackupPath = backup

	temp := filepath.Join(filepath.Dir(target), "."+strings.TrimSuffix(filepath.Base(target), ext)+".repair-"+p.ID+ext)
	if _, err := os.Lstat(temp); err == nil { return Proposal{}, errors.New("repair temporary output already exists") } else if !os.IsNotExist(err) { return Proposal{}, err }
	defer func() { if removeErr := os.Remove(temp); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) { retErr = errors.Join(retErr, fmt.Errorf("remove temporary repaired file: %w", removeErr)) } }()
	args := []string{"-nostdin", "-v", "error", "-i", target}
	if p.ArtworkPath != "" {
		cover, coverErr := s.safeArtwork(p.ArtworkPath)
		if coverErr != nil { return Proposal{}, coverErr }
		coverHash, hashErr := fileSHA256(cover)
		if hashErr != nil || coverHash != p.ArtworkSHA { return Proposal{}, errors.New("uploaded artwork changed after the proposal was created") }
		args = append(args, "-i", cover, "-map", "0", "-map", "-0:v", "-map", "1:v:0", "-disposition:v:0", "attached_pic")
	} else {
		args = append(args, "-map", "0")
	}
	args = append(args, "-c", "copy", "-map_metadata", "0")
	if p.ArtworkPath != "" { args = append(args, "-c:v", "mjpeg", "-q:v", "2") }
	for field, value := range p.Proposed {
		args = append(args, "-metadata", metadataTag(field, filepath.Ext(target))+"="+value)
	}
	args = append(args, "-y", temp)
	cmd := exec.CommandContext(ctx, s.ffmpegPath(), args...)
	if output, runErr := cmd.CombinedOutput(); runErr != nil {
		return Proposal{}, fmt.Errorf("metadata remux failed (original retained): %w: %s", runErr, strings.TrimSpace(string(output)))
	}
	outInfo, err := os.Lstat(temp)
	if err != nil || !outInfo.Mode().IsRegular() || outInfo.Size() == 0 {
		return Proposal{}, errors.New("metadata remux did not produce a valid output file")
	}
	remuxedAudioPackets, packetErr := s.audioPacketHashes(ctx, temp)
	if packetErr != nil { return Proposal{}, fmt.Errorf("verify remuxed audio stream (original retained): %w", packetErr) }
	if !equalPacketHashes(originalAudioPackets, remuxedAudioPackets) {
		return Proposal{}, errors.New("audio packet integrity check failed; original file retained")
	}
	// Verify every requested field through ffprobe before replacing the original.
	// This catches format-specific tag loss or unsupported custom verification tags.
	writtenTags, probeErr := s.readTags(ctx, temp)
	if probeErr != nil { return Proposal{}, fmt.Errorf("verify remuxed metadata (original retained): %w", probeErr) }
	for field, expected := range p.Proposed {
		if !requiresMetadataReadback(field) { continue }
		if actual := writtenTags[field]; actual != expected {
			return Proposal{}, fmt.Errorf("metadata read-back verification failed for %s (original retained)", field)
		}
	}
	out, err := os.OpenFile(temp, os.O_RDWR, 0)
	if err != nil { return Proposal{}, err }
	syncErr := out.Sync()
	closeErr := out.Close()
	if syncErr != nil { return Proposal{}, syncErr }
	if closeErr != nil { return Proposal{}, closeErr }
	if err := os.Chmod(temp, os.FileMode(p.OriginalMode)); err != nil { return Proposal{}, err }

	// Detect external edits while FFmpeg was reading the source.
	currentHash, err = fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	if p.ArtworkPath != "" {
		cover, coverErr := s.safeArtwork(p.ArtworkPath)
		if coverErr != nil { return Proposal{}, coverErr }
		coverHash, hashErr := fileSHA256(cover)
		if hashErr != nil || coverHash != p.ArtworkSHA { return Proposal{}, ErrConflict }
	}
	appliedHash, err := fileSHA256(temp)
	if err != nil { return Proposal{}, err }
	if err := os.Rename(temp, target); err != nil { return Proposal{}, fmt.Errorf("replace track atomically: %w", err) }
	p.AppliedSHA = appliedHash
	p.Status = "applied"
	if err := s.saveProposal(p); err != nil {
		// If the manifest cannot be persisted, put the original back rather than
		// leave a changed file with no durable rollback record.
		if restoreErr := copyAtomic(backup, target, os.FileMode(p.OriginalMode)); restoreErr != nil {
			keepBackup = true
			return Proposal{}, fmt.Errorf("save repair state: %v; emergency restore failed: %w", err, restoreErr)
		}
		return Proposal{}, fmt.Errorf("save repair state; original restored: %w", err)
	}
	keepBackup = true
	return p, nil
}

func (s Service) applyFolderArtwork(ctx context.Context, p Proposal, trackTarget string) (result Proposal, retErr error) {
	target, err := s.safeFolderArtworkProposalTarget(p)
	if err != nil { return Proposal{}, err }
	if p.ArtworkHadOriginal {
		currentCoverHash, hashErr := fileSHA256(target)
		if hashErr != nil || currentCoverHash != p.ArtworkOriginalSHA { return Proposal{}, ErrConflict }
	} else if _, statErr := os.Lstat(target); statErr == nil {
		return Proposal{}, ErrConflict
	} else if !os.IsNotExist(statErr) { return Proposal{}, statErr }
	cover, err := s.safeArtwork(p.ArtworkPath)
	if err != nil { return Proposal{}, err }
	coverHash, err := fileSHA256(cover)
	if err != nil || coverHash != p.ArtworkSHA { return Proposal{}, errors.New("uploaded artwork changed after the proposal was created") }
	backupPath := ""
	keepBackup := false
	if p.ArtworkHadOriginal {
		backupDir, dirErr := s.ensurePrivateDir(filepath.Join("metadata-repairs","backups"))
		if dirErr != nil { return Proposal{}, dirErr }
		backupPath = filepath.Join(backupDir,p.ID+".cover"+filepath.Ext(target))
		if err := copyExclusive(target,backupPath,0600); err != nil { return Proposal{}, fmt.Errorf("create original artwork backup: %w",err) }
		backupHash, hashErr := fileSHA256(backupPath)
		if hashErr != nil || backupHash != p.ArtworkOriginalSHA { _=os.Remove(backupPath); return Proposal{}, errors.New("original artwork backup failed integrity verification") }
		p.BackupPath = backupPath
	}
	defer func() { if !keepBackup && backupPath!="" { _=os.Remove(backupPath) } }()
	ext := strings.ToLower(filepath.Ext(target))
	tempExt := ".jpg"
	codecArgs := []string{"-c:v","mjpeg","-q:v","2"}
	if ext == ".png" { tempExt = ".png"; codecArgs = []string{"-c:v","png"} }
	temp := filepath.Join(filepath.Dir(target),"."+strings.TrimSuffix(filepath.Base(target),filepath.Ext(target))+".repair-"+p.ID+tempExt)
	if _, err := os.Lstat(temp); err == nil { return Proposal{}, errors.New("artwork temporary output already exists") } else if !os.IsNotExist(err) { return Proposal{}, err }
	defer func() { if removeErr := os.Remove(temp); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) { retErr = errors.Join(retErr, fmt.Errorf("remove temporary artwork file: %w", removeErr)) } }()
	args := []string{"-nostdin","-v","error","-i",cover,"-frames:v","1"}
	args = append(args,codecArgs...)
	args = append(args,"-y",temp)
	cmd := exec.CommandContext(ctx,s.ffmpegPath(),args...)
	if output, runErr := cmd.CombinedOutput(); runErr != nil { return Proposal{}, fmt.Errorf("folder artwork conversion failed (original retained): %w: %s",runErr,strings.TrimSpace(string(output))) }
	outInfo, err := os.Lstat(temp)
	if err != nil || !outInfo.Mode().IsRegular() || outInfo.Size()==0 { return Proposal{}, errors.New("folder artwork conversion did not produce a valid image") }
	coverHashAfter, hashErr := fileSHA256(cover)
	if hashErr != nil || coverHashAfter != p.ArtworkSHA { return Proposal{}, ErrConflict }
	probeCtx,cancel := context.WithTimeout(ctx,5*time.Second)
	defer cancel()
	probe := exec.CommandContext(probeCtx,s.ffprobePath(),"-v","error","-select_streams","v:0","-show_entries","stream=width,height","-of","json",temp)
	output, err := probe.Output()
	var dimensions struct { Streams []struct { Width int `json:"width"`; Height int `json:"height"` } `json:"streams"` }
	if err != nil || json.Unmarshal(output,&dimensions)!=nil || len(dimensions.Streams)==0 || dimensions.Streams[0].Width<1 || dimensions.Streams[0].Height<1 || dimensions.Streams[0].Width>12000 || dimensions.Streams[0].Height>12000 || int64(dimensions.Streams[0].Width)*int64(dimensions.Streams[0].Height)>50000000 { return Proposal{}, errors.New("converted folder artwork failed image validation") }
	file, err := os.OpenFile(temp,os.O_RDWR,0)
	if err != nil { return Proposal{}, err }
	syncErr:=file.Sync(); closeErr:=file.Close()
	if syncErr!=nil { return Proposal{},syncErr }; if closeErr!=nil { return Proposal{},closeErr }
	mode:=os.FileMode(0644)
	if p.ArtworkHadOriginal { mode=os.FileMode(p.ArtworkOriginalMode) }
	if err:=os.Chmod(temp,mode); err!=nil { return Proposal{},err }
	trackHash, err := fileSHA256(trackTarget)
	if err != nil || trackHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	if p.ArtworkHadOriginal {
		currentCoverHash, hashErr := fileSHA256(target)
		if hashErr != nil || currentCoverHash != p.ArtworkOriginalSHA { return Proposal{}, ErrConflict }
	} else if _, statErr := os.Lstat(target); statErr == nil {
		return Proposal{}, ErrConflict
	} else if !os.IsNotExist(statErr) { return Proposal{},statErr }
	appliedHash, err := fileSHA256(temp)
	if err != nil { return Proposal{},err }
	if err := os.Rename(temp,target); err != nil { return Proposal{},fmt.Errorf("replace folder artwork atomically: %w",err) }
	p.ArtworkAppliedSHA=appliedHash
	p.AppliedSHA=p.OriginalSHA
	p.Status="applied"
	if err:=s.saveProposal(p); err!=nil {
		var restoreErr error
		if p.ArtworkHadOriginal {
			restoreErr=copyAtomic(backupPath,target,os.FileMode(p.ArtworkOriginalMode))
		} else {
			restoreErr=os.Remove(target)
			if os.IsNotExist(restoreErr) { restoreErr=nil }
		}
		if restoreErr!=nil { keepBackup=true; return Proposal{},fmt.Errorf("save artwork repair state: %v; emergency restore failed: %w",err,restoreErr) }
		return Proposal{},fmt.Errorf("save artwork repair state; original artwork restored: %w",err)
	}
	keepBackup=true
	return p,nil
}

func safeRomanisedFilename(value string) string {
	value = strings.TrimSpace(value)
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == ' ' || r == '.' {
			if r == ' ' { if !lastDash { b.WriteByte('-'); lastDash = true }; continue }
			b.WriteRune(r); lastDash = r == '-'
		}
	}
	name := strings.Trim(b.String(), " .-_")
	if len(name) > 180 {
		var bounded strings.Builder
		for _, r := range name {
			if bounded.Len()+len(string(r)) > 180 { break }
			bounded.WriteRune(r)
		}
		name = strings.Trim(bounded.String(), " .-_")
	}
	return name
}

func (s Service) renameAcceptedRomanisedTrack(p *Proposal, target string) error {
	// Cover curation uses the user-selected display title and cover artist for
	// the filename. Ordinary MusicBrainz release metadata must never rename a
	// marked cover to the original recording's title.
	coverEdit := p.Proposed["explo_is_cover"] == "1"
	currentIsCover := strings.EqualFold(strings.TrimSpace(p.Current["explo_is_cover"]), "1") || strings.EqualFold(strings.TrimSpace(p.Current["explo_cover_approved"]), "1")
	if currentIsCover && !coverEdit { return nil }
	romanised := strings.TrimSpace(p.Proposed["title_romanized"])
	coverTitle := ""
	if coverEdit { coverTitle = strings.TrimSpace(p.Proposed["explo_cover_title"]) }
	if coverEdit && coverTitle == "" { return errors.New("cover filename rename requires the selected cover title") }
	if !coverEdit && romanised == "" { return nil }
	filenameTitle := romanised
	artist := strings.TrimSpace(p.Proposed["artist"])
	if coverEdit {
		filenameTitle = coverTitle
		artist = strings.TrimSpace(p.Proposed["explo_cover_artist"])
	}
	if artist == "" { artist = strings.TrimSpace(p.Current["artist"]) }
	stem := safeRomanisedFilename(filenameTitle)
	if artist != "" { if a := safeRomanisedFilename(artist); a != "" { stem += "-" + a } }
	if stem == "" { return errors.New("romanised title cannot produce a safe filename") }
	newName := stem + filepath.Ext(target)
	newTarget := filepath.Join(filepath.Dir(target), newName)
	if filepath.Clean(newTarget) == filepath.Clean(target) { return nil }
	if _, err := os.Lstat(newTarget); err == nil { return fmt.Errorf("cannot rename track: destination %q already exists", newName) } else if !os.IsNotExist(err) { return err }
	// Hard-link then unlink is a no-overwrite rename on the same filesystem.
	// If unlink fails, remove the new link so the original remains authoritative.
	if err := os.Link(target, newTarget); err != nil { return fmt.Errorf("cannot safely create renamed track: %w", err) }
	if err := os.Remove(target); err != nil { _ = os.Remove(newTarget); return fmt.Errorf("cannot complete track rename; original retained: %w", err) }
	root, err := filepath.Abs(s.MusicRoot); if err != nil { _ = os.Link(newTarget, target); _ = os.Remove(newTarget); return err }
	rel, err := filepath.Rel(root, newTarget); if err != nil { _ = os.Link(newTarget, target); _ = os.Remove(newTarget); return err }
	p.OriginalPath = p.Path
	p.Path = filepath.ToSlash(rel)
	return nil
}

func (s Service) Accept(id string) (Proposal, error) {
	unlock := s.lockOperations()
	defer unlock()
	p, err := s.loadProposal(id)
	if err != nil { return Proposal{}, err }
	if p.Status != "applied" { return Proposal{}, ErrState }
	target, err := s.safeTarget(p.Path)
	if err != nil { return Proposal{}, err }
	if p.ArtworkMode == "folder" || p.ArtworkMode == "album-folder" || p.ArtworkMode == "artist-folder" { return s.acceptFolderArtwork(p,target) }
	currentHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.AppliedSHA { return Proposal{}, ErrConflict }
	backupDir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "backups"))
	if err != nil { return Proposal{}, err }
	backup := filepath.Join(backupDir, p.ID+filepath.Ext(target))
	// Persist acceptance before renaming so a crash cannot leave an untracked
	// path change. A rename collision leaves the accepted tags intact and the
	// original filename untouched; the user can correct the collision manually.
	p.Status = "accepted"
	if err := s.renameAcceptedRomanisedTrack(&p, target); err != nil { return Proposal{}, err }
	if err := s.saveProposal(p); err != nil {
		if p.OriginalPath != "" {
			newTarget := filepath.Join(filepath.Dir(target), filepath.Base(p.Path))
			_ = os.Link(newTarget, target)
			_ = os.Remove(newTarget)
		}
		return Proposal{}, err
	}
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) { return p, fmt.Errorf("repair accepted but backup cleanup failed: %w", err) }
	return p, nil
}

func (s Service) Restore(id string) (Proposal, error) {
	unlock := s.lockOperations()
	defer unlock()
	return s.restoreLocked(id)
}

func (s Service) restoreLocked(id string) (Proposal, error) {
	p, err := s.loadProposal(id)
	if err != nil { return Proposal{}, err }
	if p.Status == "restored" { return p, nil }
	if p.Status != "applied" { return Proposal{}, ErrState }
	target, err := s.safeTarget(p.Path)
	if err != nil { return Proposal{}, err }
	if p.ArtworkMode == "folder" || p.ArtworkMode == "album-folder" || p.ArtworkMode == "artist-folder" { return s.restoreFolderArtwork(p,target) }
	backupDir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "backups"))
	if err != nil { return Proposal{}, err }
	backup := filepath.Join(backupDir, p.ID+filepath.Ext(target))
	currentHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.AppliedSHA {
		if currentHash == p.OriginalSHA {
			p.Status = "restored"
			if err := s.saveProposal(p); err != nil { return Proposal{}, err }
			return p, nil
		}
		return Proposal{}, ErrConflict
	}
	backupInfo, err := os.Lstat(backup)
	if err != nil { return Proposal{}, fmt.Errorf("original backup unavailable: %w", err) }
	if !backupInfo.Mode().IsRegular() || backupInfo.Mode()&os.ModeSymlink != 0 { return Proposal{}, errors.New("original backup is not a regular file") }
	backupHash, err := fileSHA256(backup)
	if err != nil { return Proposal{}, fmt.Errorf("original backup unavailable: %w", err) }
	if backupHash != p.OriginalSHA { return Proposal{}, errors.New("original backup failed integrity verification") }
	if err := copyAtomic(backup, target, os.FileMode(p.OriginalMode)); err != nil { return Proposal{}, err }
	p.Status = "restored"
	if err := s.saveProposal(p); err != nil { return Proposal{}, fmt.Errorf("original restored but proposal state could not be saved: %w", err) }
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) { return p, fmt.Errorf("original restored but backup cleanup failed: %w", err) }
	return p, nil
}

func (s Service) acceptFolderArtwork(p Proposal, trackTarget string) (Proposal,error) {
	trackHash, err := fileSHA256(trackTarget)
	if err != nil { return Proposal{},err }
	if trackHash != p.OriginalSHA { return Proposal{},ErrConflict }
	target, err := s.safeFolderArtworkProposalTarget(p)
	if err != nil { return Proposal{},err }
	coverHash, err := fileSHA256(target)
	if err != nil || coverHash != p.ArtworkAppliedSHA { return Proposal{},ErrConflict }
	p.Status="accepted"
	if err:=s.saveProposal(p); err!=nil { return Proposal{},err }
	if p.BackupPath!="" {
		if err:=os.Remove(p.BackupPath); err!=nil && !os.IsNotExist(err) { return p,fmt.Errorf("artwork accepted but backup cleanup failed: %w",err) }
	}
	return p,nil
}

func (s Service) restoreFolderArtwork(p Proposal, trackTarget string) (Proposal,error) {
	trackHash, err := fileSHA256(trackTarget)
	if err != nil { return Proposal{},err }
	if trackHash != p.OriginalSHA { return Proposal{},ErrConflict }
	target, err := s.safeFolderArtworkProposalTarget(p)
	if err != nil { return Proposal{},err }
	currentHash, hashErr := fileSHA256(target)
	targetMissing := os.IsNotExist(hashErr)
	if targetMissing && !p.ArtworkHadOriginal {
		p.Status="restored"
		if err:=s.saveProposal(p); err!=nil { return Proposal{},err }
		return p,nil
	}
	if hashErr != nil && !targetMissing { return Proposal{},hashErr }
	if p.ArtworkHadOriginal && currentHash == p.ArtworkOriginalSHA {
		p.Status="restored"
		if err:=s.saveProposal(p); err!=nil { return Proposal{},err }
		if p.BackupPath!="" { _=os.Remove(p.BackupPath) }
		return p,nil
	}
	if !targetMissing && currentHash != p.ArtworkAppliedSHA { return Proposal{},ErrConflict }
	if p.ArtworkHadOriginal {
		backupInfo, err := os.Lstat(p.BackupPath)
		if err != nil { return Proposal{},fmt.Errorf("original folder artwork backup unavailable: %w",err) }
		if !backupInfo.Mode().IsRegular() || backupInfo.Mode()&os.ModeSymlink != 0 { return Proposal{},errors.New("original folder artwork backup is not a regular file") }
		backupHash, err := fileSHA256(p.BackupPath)
		if err != nil || backupHash != p.ArtworkOriginalSHA { return Proposal{},errors.New("original folder artwork backup failed integrity verification") }
		if err:=copyAtomic(p.BackupPath,target,os.FileMode(p.ArtworkOriginalMode)); err!=nil { return Proposal{},err }
	} else {
		if err:=os.Remove(target); err!=nil && !os.IsNotExist(err) { return Proposal{},err }
	}
	p.Status="restored"
	if err:=s.saveProposal(p); err!=nil { return Proposal{},fmt.Errorf("folder artwork restored but proposal state could not be saved: %w",err) }
	if p.BackupPath!="" { if err:=os.Remove(p.BackupPath); err!=nil && !os.IsNotExist(err) { return p,fmt.Errorf("folder artwork restored but backup cleanup failed: %w",err) } }
	return p,nil
}

func (s Service) safeTarget(relative string) (string, error) {
	if err := s.validateRoots(); err != nil { return "", err }
	target, err := tenant.ResolveWithinRoot(s.MusicRoot, relative)
	if err != nil { return "", err }
	info, err := os.Lstat(target)
	if err != nil { return "", err }
	if !info.Mode().IsRegular() { return "", errors.New("track is no longer a regular file") }
	return target, nil
}

func (s Service) audioPacketHashes(ctx context.Context, path string) ([]string, error) {
	cmd := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-select_streams", "a",
		"-show_packets", "-show_data_hash", "sha256", "-show_entries", "packet=data_hash", "-of", "csv=p=0", path)
	output, err := cmd.Output()
	if err != nil { return nil, fmt.Errorf("hash audio packets with ffprobe: %w", err) }
	lines := strings.Split(string(output), "\n")
	hashes := make([]string, 0, len(lines))
	for _, line := range lines {
		value := strings.TrimSpace(line)
		if value != "" {
			value = strings.TrimSpace(strings.SplitN(value, ",", 2)[0])
			if strings.HasPrefix(value, "SHA256:") { hashes = append(hashes, value) }
		}
	}
	if len(hashes) == 0 { return nil, errors.New("ffprobe found no audio packet hashes") }
	return hashes, nil
}

func equalPacketHashes(left, right []string) bool {
	if len(left) == 0 || len(left) != len(right) { return false }
	for index := range left { if left[index] != right[index] { return false } }
	return true
}

func (s Service) readTags(ctx context.Context, target string) (map[string]string, error) {
	cmd := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-show_format", "-show_streams", "-show_entries", "format_tags:stream_tags", "-of", "json", target)
	output, err := cmd.Output()
	if err != nil { return nil, fmt.Errorf("read existing audio tags: %w", err) }
	var result probeResult
	if err := json.Unmarshal(output, &result); err != nil { return nil, fmt.Errorf("parse audio tags: %w", err) }
	tags := make(map[string]string, len(result.Format.Tags))
	for key, value := range result.Format.Tags { tags[strings.ToLower(key)] = value }
	// Ogg/Vorbis and Opus commonly expose metadata under stream.tags rather
	// than format.tags. Merge those tags without overriding container-level
	// values when both are present.
	for _, stream := range result.Streams {
		for key, value := range stream.Tags {
			normalized := strings.ToLower(key)
			if _, exists := tags[normalized]; !exists { tags[normalized] = value }
		}
	}
	current := make(map[string]string, len(allowedFields))
	for field := range allowedFields {
		for _, alias := range metadataTagAliases(field) {
			if value, ok := tags[strings.ToLower(alias)]; ok { current[field] = value; break }
		}
	}
	return current, nil
}

func hasCJK(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) { return true }
	}
	return false
}

func parseLeadingInt(value string) int {
	part, _, _ := strings.Cut(strings.TrimSpace(value), "/")
	number, _ := strconv.Atoi(part)
	return number
}

func parseTrailingInt(value string) int {
	_, total, ok := strings.Cut(strings.TrimSpace(value), "/")
	if !ok { return 0 }
	number, _ := strconv.Atoi(total)
	return number
}

func (s Service) ffmpegPath() string { if s.FFmpeg != "" { return s.FFmpeg }; return "ffmpeg" }
func (s Service) ffprobePath() string { if s.FFprobe != "" { return s.FFprobe }; return "ffprobe" }

func (s Service) loadProposal(id string) (Proposal, error) {
	if !validID(id) { return Proposal{}, ErrNotFound }
	dir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals"))
	if err != nil { return Proposal{}, err }
	proposalPath := filepath.Join(dir, id+".json")
	info, err := os.Lstat(proposalPath)
	if err != nil { if os.IsNotExist(err) { return Proposal{}, ErrNotFound }; return Proposal{}, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return Proposal{}, ErrNotFound }
	data, err := os.ReadFile(proposalPath)
	if err != nil { if os.IsNotExist(err) { return Proposal{}, ErrNotFound }; return Proposal{}, err }
	var p Proposal
	if err := json.Unmarshal(data, &p); err != nil { return Proposal{}, fmt.Errorf("proposal record is invalid: %w", err) }
	if p.ID != id { return Proposal{}, ErrNotFound }
	return p, nil
}

func (s Service) saveProposal(p Proposal) (retErr error) {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil { return err }
	dir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals"))
	if err != nil { return err }
	file, err := os.CreateTemp(dir, ".proposal-*.tmp")
	if err != nil { return err }
	name := file.Name()
	defer func() { if removeErr := os.Remove(name); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) { retErr = errors.Join(retErr, fmt.Errorf("remove temporary proposal file: %w", removeErr)) } }()
	if err := file.Chmod(0600); err != nil { _ = file.Close(); return err }
	if _, err := file.Write(data); err != nil { _ = file.Close(); return err }
	if err := file.Sync(); err != nil { _ = file.Close(); return err }
	if err := file.Close(); err != nil { return err }
	return os.Rename(name, filepath.Join(dir, p.ID+".json"))
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil { return err }
	syncErr := dir.Sync()
	closeErr := dir.Close()
	if syncErr != nil { return syncErr }
	return closeErr
}

func newID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", err }
	return hex.EncodeToString(raw[:]), nil
}
func validID(id string) bool {
	if len(id) != 32 { return false }
	_, err := hex.DecodeString(id)
	return err == nil
}
func nowUTC() string { return timeNow().UTC().Format("2006-01-02T15:04:05.000000000Z") }

// timeNow is kept behind a variable so tests can make proposal timestamps deterministic.
var timeNow = func() time.Time { return time.Now() }

func fileSHA256(path string) (result string, retErr error) {
	file, err := os.Open(path)
	if err != nil { return "", err }
	defer func() { if closeErr := file.Close(); closeErr != nil { retErr = errors.Join(retErr, fmt.Errorf("close file after hashing: %w", closeErr)) } }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil { return "", err }
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func copyExclusive(source, destination string, mode os.FileMode) error {
	in, err := os.Open(source)
	if err != nil { return err }
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		if closeErr := in.Close(); closeErr != nil { return errors.Join(err, fmt.Errorf("close source after destination open failed: %w", closeErr)) }
		return err
	}
	_, copyErr := io.Copy(out, in)
	inputCloseErr := in.Close()
	if copyErr == nil { copyErr = inputCloseErr } else if inputCloseErr != nil { copyErr = errors.Join(copyErr, inputCloseErr) }
	if copyErr == nil { copyErr = out.Sync() }
	closeErr := out.Close()
	if copyErr != nil {
		if removeErr := os.Remove(destination); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) { copyErr = errors.Join(copyErr, fmt.Errorf("remove incomplete destination: %w", removeErr)) }
		return copyErr
	}
	if closeErr != nil {
		if removeErr := os.Remove(destination); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) { closeErr = errors.Join(closeErr, fmt.Errorf("remove incomplete destination: %w", removeErr)) }
		return closeErr
	}
	return os.Chmod(destination, mode)
}

func copyAtomic(source, destination string, mode os.FileMode) (retErr error) {
	temp, err := os.CreateTemp(filepath.Dir(destination), ".restore-*.tmp")
	if err != nil { return err }
	tempName := temp.Name()
	defer func() { if removeErr := os.Remove(tempName); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) { retErr = errors.Join(retErr, fmt.Errorf("remove temporary restored file: %w", removeErr)) } }()
	in, err := os.Open(source)
	if err != nil { _ = temp.Close(); return err }
	_, copyErr := io.Copy(temp, in)
	inputCloseErr := in.Close()
	if copyErr == nil { copyErr = inputCloseErr } else if inputCloseErr != nil { copyErr = errors.Join(copyErr, inputCloseErr) }
	if copyErr == nil { copyErr = temp.Sync() }
	closeErr := temp.Close()
	if copyErr != nil { return copyErr }
	if closeErr != nil { return closeErr }
	if err := os.Chmod(tempName, mode); err != nil { return err }
	return os.Rename(tempName, destination)
}
