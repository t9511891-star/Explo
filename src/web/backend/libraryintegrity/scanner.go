package libraryintegrity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

type Scanner struct {
	MusicRoot string
	FFprobe   string
}

type Track struct {
	Path          string   `json:"path"`
	Title         string   `json:"title,omitempty"`
	Artist        string   `json:"artist,omitempty"`
	Album         string   `json:"album,omitempty"`
	Duration      float64  `json:"duration,omitempty"`
	Size          int64    `json:"size"`
	SHA256        string   `json:"sha256"`
	HasArtwork    bool     `json:"has_artwork"`
	MissingFields []string `json:"missing_fields,omitempty"`
}

type DuplicateGroup struct {
	Kind       string   `json:"kind"`
	Confidence float64  `json:"confidence"`
	Basis      string   `json:"basis"`
	Tracks     []Track  `json:"tracks"`
}

type Report struct {
	ScannedAt       string           `json:"scanned_at"`
	FilesScanned    int              `json:"files_scanned"`
	FilesSkipped    int              `json:"files_skipped"`
	ScanErrors      []string         `json:"scan_errors,omitempty"`
	MissingMetadata []Track          `json:"missing_metadata"`
	MissingArtwork  []Track          `json:"missing_artwork"`
	Duplicates      []DuplicateGroup `json:"duplicates"`
}

type probeDocument struct {
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		CodecType  string `json:"codec_type"`
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
}

func (s Scanner) Scan(ctx context.Context) (Report, error) {
	root, err := s.validateRoot()
	if err != nil { return Report{}, err }
	report := Report{ScannedAt: time.Now().UTC().Format(time.RFC3339), MissingMetadata: []Track{}, MissingArtwork: []Track{}, Duplicates: []DuplicateGroup{}}
	hashGroups := map[string][]Track{}
	nearGroups := map[string][]Track{}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			report.ScanErrors = append(report.ScanErrors, filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))+": "+walkErr.Error())
			return nil
		}
		if err := ctx.Err(); err != nil { return err }
		if path == root { return nil }
		if entry.Type()&os.ModeSymlink != 0 {
			report.FilesSkipped++
			if entry.IsDir() { return filepath.SkipDir }
			return nil
		}
		if entry.IsDir() { return nil }
		if !entry.Type().IsRegular() || !isAudio(path) {
			report.FilesSkipped++
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil { return relErr }
		item, scanErr := s.inspect(ctx, root, path, filepath.ToSlash(relative))
		if scanErr != nil {
			report.ScanErrors = append(report.ScanErrors, filepath.ToSlash(relative)+": "+scanErr.Error())
			return nil
		}
		report.FilesScanned++
		if len(item.MissingFields) > 0 { report.MissingMetadata = append(report.MissingMetadata, item) }
		if !item.HasArtwork { report.MissingArtwork = append(report.MissingArtwork, item) }
		hashGroups[item.SHA256] = append(hashGroups[item.SHA256], item)
		key := nearDuplicateBaseKey(item)
		if key != "" { nearGroups[key] = append(nearGroups[key], item) }
		return nil
	})
	if err != nil { return Report{}, err }
	for _, tracks := range hashGroups {
		if len(tracks) > 1 {
			report.Duplicates = append(report.Duplicates, DuplicateGroup{Kind:"exact", Confidence:1, Basis:"sha256", Tracks:tracks})
		}
	}
	for _, tracks := range nearGroups {
		for _, cluster := range durationClusters(tracks, 3.0) {
			filtered := make([]Track, 0, len(cluster))
			seenHashes := map[string]bool{}
			for _, track := range cluster {
				if !seenHashes[track.SHA256] { seenHashes[track.SHA256] = true; filtered = append(filtered, track) }
			}
			if len(filtered) > 1 {
				report.Duplicates = append(report.Duplicates, DuplicateGroup{Kind:"possible", Confidence:0.82, Basis:"normalized title and artist with duration within 3 seconds; audio fingerprint verification is not yet available", Tracks:filtered})
			}
		}
	}
	sort.Slice(report.MissingMetadata, func(i,j int) bool { return report.MissingMetadata[i].Path < report.MissingMetadata[j].Path })
	sort.Slice(report.MissingArtwork, func(i,j int) bool { return report.MissingArtwork[i].Path < report.MissingArtwork[j].Path })
	sort.Slice(report.Duplicates, func(i,j int) bool {
		if report.Duplicates[i].Kind != report.Duplicates[j].Kind { return report.Duplicates[i].Kind < report.Duplicates[j].Kind }
		return report.Duplicates[i].Tracks[0].Path < report.Duplicates[j].Tracks[0].Path
	})
	return report, nil
}

func (s Scanner) validateRoot() (string, error) {
	if !filepath.IsAbs(s.MusicRoot) { return "", errors.New("tenant music root must be an absolute path") }
	absolute, err := filepath.Abs(s.MusicRoot)
	if err != nil { return "", err }
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil { return "", fmt.Errorf("resolve tenant music root: %w", err) }
	if resolved != absolute { return "", errors.New("tenant music root must be canonical and must not be a symlink") }
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() { return "", errors.New("tenant music root is not a directory") }
	return absolute, nil
}

func (s Scanner) inspect(ctx context.Context, root, path, relative string) (Track, error) {
	info, err := os.Lstat(path)
	if err != nil { return Track{}, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return Track{}, errors.New("not a regular audio file") }
	hash, err := hashFile(path)
	if err != nil { return Track{}, err }
	cmd := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-show_entries", "format=duration:format_tags:stream=codec_type:stream_disposition=attached_pic", "-of", "json", path)
	output, err := cmd.Output()
	if err != nil { return Track{}, fmt.Errorf("read audio metadata: %w", err) }
	var probe probeDocument
	if err := json.Unmarshal(output, &probe); err != nil { return Track{}, fmt.Errorf("parse audio metadata: %w", err) }
	tags := map[string]string{}
	for key, value := range probe.Format.Tags { tags[strings.ToLower(key)] = strings.TrimSpace(value) }
	item := Track{Path:relative, Title:firstTag(tags,"title"), Artist:firstTag(tags,"artist","album_artist","albumartist"), Album:firstTag(tags,"album"), Size:info.Size(), SHA256:hash}
	if duration, parseErr := fmt.Sscanf(probe.Format.Duration, "%f", &item.Duration); parseErr != nil || duration != 1 { item.Duration = 0 }
	for field, value := range map[string]string{"title":item.Title,"artist":item.Artist,"album":item.Album} {
		if value == "" { item.MissingFields = append(item.MissingFields, field) }
	}
	for _, stream := range probe.Streams {
		if stream.CodecType == "video" && stream.Disposition.AttachedPic == 1 { item.HasArtwork = true; break }
	}
	if !item.HasArtwork { item.HasArtwork = hasFolderArtwork(root, filepath.Dir(path)) }
	return item, nil
}

func (s Scanner) ffprobePath() string { if strings.TrimSpace(s.FFprobe) != "" { return s.FFprobe }; return "ffprobe" }

func isAudio(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3",".flac",".m4a",".mp4",".aac",".ogg",".opus",".wav",".aiff",".aif",".ape",".wv",".mpc": return true
	default: return false
	}
}

func firstTag(tags map[string]string, keys ...string) string {
	for _, key := range keys { if value := strings.TrimSpace(tags[key]); value != "" { return value } }
	return ""
}

func hasFolderArtwork(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) { return false }
	entries, err := os.ReadDir(dir)
	if err != nil { return false }
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 { continue }
		name := strings.ToLower(entry.Name())
		ext := strings.ToLower(filepath.Ext(name))
		if (name == "cover"+ext || name == "folder"+ext || name == "front"+ext || name == "album"+ext) && (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp") {
			return true
		}
	}
	return false
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil { return "", err }
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil { return "", err }
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func normalize(value string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) { b.WriteRune(r); space = false } else if !space && b.Len() > 0 { b.WriteByte(' '); space = true }
	}
	return strings.TrimSpace(b.String())
}

func nearDuplicateBaseKey(track Track) string {
	title, artist := normalize(track.Title), normalize(track.Artist)
	if title == "" || artist == "" || track.Duration <= 0 { return "" }
	return title+"|"+artist
}

func durationClusters(tracks []Track, tolerance float64) [][]Track {
	sort.Slice(tracks, func(i,j int) bool { return tracks[i].Duration < tracks[j].Duration })
	used := make([]bool, len(tracks))
	var groups [][]Track
	for i := range tracks {
		if used[i] { continue }
		cluster := []Track{tracks[i]}
		used[i] = true
		for j := i+1; j < len(tracks) && tracks[j].Duration-tracks[i].Duration <= tolerance; j++ {
			if !used[j] { cluster = append(cluster, tracks[j]); used[j] = true }
		}
		if len(cluster) > 1 { groups = append(groups, cluster) }
	}
	return groups
}
