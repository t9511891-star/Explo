package catalog

import (
	"context"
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

	"explo/src/web/backend/tenant"
)

var audioExtensions = map[string]struct{}{
	".mp3": {}, ".flac": {}, ".opus": {}, ".ogg": {}, ".oga": {},
	".m4a": {}, ".aac": {}, ".wav": {}, ".ape": {}, ".wv": {},
	".mpc": {}, ".wma": {}, ".aiff": {},
}

type audioProbe struct {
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
	ArtistCredit         string
	Artists              []artistCredit
	Album                string
	AlbumArtistCredit    string
	AlbumArtists         []artistCredit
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
	MusicBrainzRecording string
	MusicBrainzAlbumID   string
	MusicBrainzGroupID   string
	MusicBrainzArtistID  string
	MusicBrainzAlbumArtistID string
}

func (m *Manager) runScan(ctx context.Context, env tenant.Environment, scanID int64) error {
	if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_catalog_scans SET status = 'running', started_at = NOW() WHERE scan_id = ?", scanID); err != nil {
		return fmt.Errorf("mark catalogue scan running: %w", err)
	}

	files, err := collectAudioFiles(env.MusicRoot)
	if err != nil {
		return fmt.Errorf("walk tenant music library: %w", err)
	}
	if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_catalog_scans SET total_files = ? WHERE scan_id = ?", len(files), scanID); err != nil {
		return fmt.Errorf("set catalogue scan file count: %w", err)
	}

	var firstFileError string
	for index, path := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := indexAudioFile(ctx, env, scanID, path); err != nil {
			if firstFileError == "" {
				firstFileError = fmt.Sprintf("%s: %v", path, err)
			}
			slog.Warn("music catalogue could not index audio file", "path", path, "err", err)
		}
		if (index+1)%10 == 0 || index+1 == len(files) {
			if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_catalog_scans SET processed_files = ?, last_error = ? WHERE scan_id = ?", index+1, nullableString(firstFileError), scanID); err != nil {
				return fmt.Errorf("update catalogue scan progress: %w", err)
			}
		}
	}

	if firstFileError == "" {
		if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_tracks SET is_missing = 1 WHERE last_seen_scan_id IS NULL OR last_seen_scan_id <> ?", scanID); err != nil {
			return fmt.Errorf("mark missing catalogue tracks: %w", err)
		}
		if _, err := env.WriteDB.ExecContext(ctx, "UPDATE music_albums a SET is_missing = 1 WHERE NOT EXISTS (SELECT 1 FROM music_tracks t WHERE t.album_id = a.album_id AND t.is_missing = 0)"); err != nil {
			return fmt.Errorf("mark missing catalogue albums: %w", err)
		}
	}
	_, err = env.WriteDB.ExecContext(ctx, "UPDATE music_catalog_scans SET status = 'completed', completed_at = NOW(), last_error = ? WHERE scan_id = ?", nullableString(firstFileError), scanID)
	if err != nil {
		return fmt.Errorf("complete catalogue scan: %w", err)
	}
	return nil
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func collectAudioFiles(root string) ([]string, error) {
	files := make([]string, 0)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && (strings.HasPrefix(entry.Name(), ".") || strings.EqualFold(entry.Name(), "cache") || strings.EqualFold(entry.Name(), "config") || strings.EqualFold(entry.Name(), "logs")) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if _, ok := audioExtensions[strings.ToLower(filepath.Ext(entry.Name()))]; !ok {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

func indexAudioFile(ctx context.Context, env tenant.Environment, scanID int64, path string) error {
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
	var existingSize int64
	var existingModified sql.NullTime
	existingErr := env.WriteDB.QueryRowContext(ctx, "SELECT track_id, file_size, file_modified_at FROM music_tracks WHERE path_hash = ? LIMIT 1", pathHash[:]).Scan(&existingID, &existingSize, &existingModified)
	if existingErr == nil && existingSize == info.Size() && existingModified.Valid && existingModified.Time.UTC().UnixMicro() == info.ModTime().UTC().UnixMicro() {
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

	artistIDs := make([]int64, 0, len(indexed.Artists))
	for index, artist := range indexed.Artists {
		mbid := ""
		if index == 0 {
			mbid = indexed.MusicBrainzArtistID
		}
		id, err := upsertArtist(ctx, env.WriteDB, artist.Name, mbid)
		if err != nil {
			return fmt.Errorf("index artist %q: %w", artist.Name, err)
		}
		artistIDs = append(artistIDs, id)
	}

	albumArtistIDs := make([]int64, 0, len(indexed.AlbumArtists))
	for index, artist := range indexed.AlbumArtists {
		mbid := ""
		if index == 0 {
			mbid = indexed.MusicBrainzAlbumArtistID
		}
		id, err := upsertArtist(ctx, env.WriteDB, artist.Name, mbid)
		if err != nil {
			return fmt.Errorf("index album artist %q: %w", artist.Name, err)
		}
		albumArtistIDs = append(albumArtistIDs, id)
	}

	var albumID any
	if indexed.Album != "" {
		id, err := upsertAlbum(ctx, env, scanID, relative, indexed, albumArtistIDs, curated)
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
	result, err := env.WriteDB.ExecContext(ctx, "INSERT INTO music_tracks (title, normalized_title, album_id, main_artist_id, artist_credit, relative_path, path_hash, file_hash, file_size, file_modified_at, duration_ms, track_number, disc_number, bpm, replaygain_track_gain, replaygain_track_peak, replaygain_album_gain, replaygain_album_peak, musicbrainz_recording_id, musicbrainz_track_id, curated, is_missing, last_seen_scan_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?) ON DUPLICATE KEY UPDATE track_id = LAST_INSERT_ID(track_id), title = VALUES(title), normalized_title = VALUES(normalized_title), album_id = VALUES(album_id), main_artist_id = VALUES(main_artist_id), artist_credit = VALUES(artist_credit), relative_path = VALUES(relative_path), file_hash = VALUES(file_hash), file_size = VALUES(file_size), file_modified_at = VALUES(file_modified_at), duration_ms = VALUES(duration_ms), track_number = VALUES(track_number), disc_number = VALUES(disc_number), bpm = VALUES(bpm), replaygain_track_gain = VALUES(replaygain_track_gain), replaygain_track_peak = VALUES(replaygain_track_peak), replaygain_album_gain = VALUES(replaygain_album_gain), replaygain_album_peak = VALUES(replaygain_album_peak), musicbrainz_recording_id = VALUES(musicbrainz_recording_id), musicbrainz_track_id = VALUES(musicbrainz_track_id), curated = VALUES(curated), is_missing = 0, last_seen_scan_id = VALUES(last_seen_scan_id)",
		indexed.Title, normalizeName(indexed.Title), albumID, mainArtistID, indexed.ArtistCredit, relative, pathHash[:], fileHash[:], info.Size(), modifiedAt, indexed.DurationMS, nullablePositiveInt(indexed.TrackNumber), nullablePositiveInt(indexed.DiscNumber), nullablePositiveInt(indexed.BPM), indexed.TrackGain, indexed.TrackPeak, indexed.AlbumGain, indexed.AlbumPeak, nullableString(indexed.MusicBrainzRecording), nullableString(indexed.MusicBrainzTrackID), curated, scanID)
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
	return probe, nil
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

	return indexedAudio{
		Title: title,
		ArtistCredit: artistCredit,
		Artists: artists,
		Album: tagValue(tags, "album"),
		AlbumArtistCredit: albumArtistCredit,
		AlbumArtists: albumArtists,
		ReleaseYear: parseYear(tagValue(tags, "date", "year", "originalyear")),
		DurationMS: int64(math.Round(durationSeconds * 1000)),
		TrackNumber: parseNumber(tagValue(tags, "track", "tracknumber", "track_number")),
		DiscNumber: parseNumber(tagValue(tags, "disc", "discnumber", "disc_number")),
		BPM: parseNumber(tagValue(tags, "bpm", "tbpm")),
		TrackGain: parseFloatPointer(tagValue(tags, "replaygain_track_gain")),
		TrackPeak: parseFloatPointer(tagValue(tags, "replaygain_track_peak")),
		AlbumGain: parseFloatPointer(tagValue(tags, "replaygain_album_gain")),
		AlbumPeak: parseFloatPointer(tagValue(tags, "replaygain_album_peak")),
		MusicBrainzTrackID: tagValue(tags, "musicbrainz_trackid", "musicbrainz_track_id"),
		MusicBrainzRecording: tagValue(tags, "musicbrainz_recordingid", "musicbrainz_recording_id"),
		MusicBrainzAlbumID: tagValue(tags, "musicbrainz_albumid", "musicbrainz_album_id", "musicbrainz_releaseid"),
		MusicBrainzGroupID: tagValue(tags, "musicbrainz_releasegroupid", "musicbrainz_release_group_id"),
		MusicBrainzArtistID: tagValue(tags, "musicbrainz_artistid", "musicbrainz_artist_id"),
		MusicBrainzAlbumArtistID: tagValue(tags, "musicbrainz_albumartistid", "musicbrainz_album_artist_id"),
	}
}

var featuredSeparator = regexp.MustCompile(`(?i)\s+(?:feat(?:uring)?\.?|ft\.?|with|w/)\s+`)
var collaborationSeparator = regexp.MustCompile(`(?i)\s+(?:&|and|x|×|vs\.?|versus)\s+`)

var knownSingleArtistNames = map[string]struct{}{
	"earth, wind & fire": {},
	"simon & garfunkel": {},
	"hall & oates": {},
	"daryl hall & john oates": {},
	"brooks & dunn": {},
	"flotsam & jetsam": {},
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

	var names []string
	if strings.Contains(artistTag, ";") {
		for _, name := range strings.Split(artistTag, ";") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
	} else if parts := featuredSeparator.Split(artistTag, 2); len(parts) == 2 {
		names = append(names, splitCollaborators(parts[0])...)
		names = append(names, splitCollaborators(parts[1])...)
	} else {
		names = splitCollaborators(artistTag)
	}
	if len(names) == 0 {
		return nil
	}

	primaryNames := make(map[string]struct{})
	featuredNames := make(map[string]struct{})
	if parts := featuredSeparator.Split(originalCredit, 2); len(parts) == 2 {
		for _, name := range splitCollaborators(parts[0]) {
			primaryNames[normalizeName(name)] = struct{}{}
		}
		for _, name := range splitCollaborators(parts[1]) {
			featuredNames[normalizeName(name)] = struct{}{}
		}
	} else {
		for _, name := range splitCollaborators(originalCredit) {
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

func upsertArtist(ctx context.Context, db *sql.DB, name, musicBrainzID string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("artist name is empty")
	}
	normalized := normalizeName(name)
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
	} else {
		var id int64
		err := db.QueryRowContext(ctx, "SELECT artist_id FROM music_artists WHERE normalized_name = ? ORDER BY artist_id LIMIT 1", normalized).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}
	result, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name, musicbrainz_artist_id) VALUES (?, ?, ?)", name, normalized, nullableString(musicBrainzID))
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func upsertAlbum(ctx context.Context, env tenant.Environment, scanID int64, relative string, indexed indexedAudio, artistIDs []int64, curated bool) (int64, error) {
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
	result, err := env.WriteDB.ExecContext(ctx, "INSERT INTO music_albums (title, normalized_title, album_artist_id, album_artist_credit, musicbrainz_release_id, musicbrainz_release_group_id, release_year, relative_path, path_hash, cover_path, curated, is_missing, last_seen_scan_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?) ON DUPLICATE KEY UPDATE album_id = LAST_INSERT_ID(album_id), title = VALUES(title), normalized_title = VALUES(normalized_title), album_artist_id = VALUES(album_artist_id), album_artist_credit = VALUES(album_artist_credit), musicbrainz_release_id = VALUES(musicbrainz_release_id), musicbrainz_release_group_id = VALUES(musicbrainz_release_group_id), release_year = VALUES(release_year), relative_path = VALUES(relative_path), cover_path = VALUES(cover_path), curated = VALUES(curated), is_missing = 0, last_seen_scan_id = VALUES(last_seen_scan_id)",
		indexed.Album, normalizeName(indexed.Album), albumArtistID, indexed.AlbumArtistCredit, nullableString(indexed.MusicBrainzAlbumID), nullableString(indexed.MusicBrainzGroupID), nullablePositiveInt(indexed.ReleaseYear), relativeDir, pathHash[:], coverPath, curated, scanID)
	if err != nil {
		return 0, fmt.Errorf("save catalogue album: %w", err)
	}
	albumID, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read catalogue album ID: %w", err)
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
			return 0, fmt.Errorf("save album artist relationship: %w", err)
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

func hashFile(ctx context.Context, path string) ([32]byte, error) {
	var result [32]byte
	file, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer file.Close()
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
