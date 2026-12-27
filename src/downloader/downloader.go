package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	cfg "explo/src/config"
	"explo/src/models"
	"explo/src/util"

	ffmpeg "github.com/u2takey/ffmpeg-go"

	"golang.org/x/sync/errgroup"
	"golang.org/x/time/rate"
)

type DownloadClient struct {
	Cfg         *cfg.DownloadConfig
	Downloaders []Downloader
}

type Downloader interface {
	QueryTrack(*models.Track) error
	GetTrack(*models.Track) error
	Monitor
}

// get download services from config and append them to DownloadClient
func NewDownloader(cfg *cfg.DownloadConfig, httpClient *util.HttpClient, filterLocal bool) (*DownloadClient, error) {
	var downloader []Downloader
	for _, service := range cfg.Services {
		switch service {
		case "youtube":
			downloader = append(downloader, NewYoutube(cfg.Youtube, cfg.Discovery, cfg.DownloadDir, httpClient))
		case "slskd":
			slskdClient := NewSlskd(cfg.Slskd, cfg.DownloadDir)
			slskdClient.AddHeader()
			downloader = append(downloader, slskdClient)
		case "lidarr":
			lidarrClient := NewLidarr(cfg.Lidarr, cfg.DownloadDir)
			lidarrClient.AddHeader()
			if err := lidarrClient.getRootDirectory(); err != nil {
				return nil, err
			}
			downloader = append(downloader, lidarrClient)
		default:
			return nil, fmt.Errorf("downloader '%s' not supported", service)
		}
	}

	return &DownloadClient{
		Cfg:         cfg,
		Downloaders: downloader}, nil
}

func (c *DownloadClient) StartDownload(tracks *[]*models.Track) {
	// Keep already-present tracks in the run's track list. They must not be
	// downloaded again, but they still belong in the resulting playlist. The
	// download loop below already skips Present tracks.

	if c.needsDownloadDir() {
		if err := os.MkdirAll(c.Cfg.DownloadDir, 0755); err != nil {
			slog.Error(err.Error())
			return
		}
	}

	type retryCandidate struct { downloader Downloader; track *models.Track }
	var retry403 []retryCandidate
	var retryMu sync.Mutex

	for _, d := range c.Downloaders {
		var g errgroup.Group
		g.SetLimit(3)

		limiter := rate.NewLimiter(rate.Every(time.Second), c.Cfg.DownloadLimiter)

		for _, track := range *tracks {
			if track.Present {
				slog.Info("track download skipped", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID, "reason", "already in library")
				continue
			}

			track := track

			g.Go(func() error {
				ctx := context.Background()
				slog.Info("track download started", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID)

				if err := limiter.Wait(ctx); err != nil {
					slog.Warn("track download failed", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID, "stage", "rate_limit", "err", err)
					return err
				}

				if err := d.QueryTrack(track); err != nil {
					slog.Warn("track download failed", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID, "stage", "search", "err", err)
					return nil
				}

				if err := limiter.Wait(ctx); err != nil {
					slog.Warn("track download failed", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID, "stage", "rate_limit", "err", err)
					return err
				}

				if err := d.GetTrack(track); err != nil {
					if errors.Is(err, ErrTrackAlreadyExists) {
						track.Present = true
						slog.Info("track download skipped", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID, "reason", "already in library; managed file already exists")
						return nil
					}
					if _, isYouTube := d.(*Youtube); isYouTube && isHTTP403DownloadError(err) {
						retryMu.Lock()
						retry403 = append(retry403, retryCandidate{downloader: d, track: track})
						retryMu.Unlock()
						slog.Warn("track download received HTTP 403; queued for deferred retry", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID, "err", err)
						return nil
					}
					slog.Warn("track download failed", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID, "stage", "download", "err", err)
					return nil
				}

				slog.Info("track download completed", "title", track.Title, "artist", track.Artist, "video_id", track.YoutubeID)
				return nil
			})
		}

		if err := g.Wait(); err != nil {
			slog.Warn(err.Error())
			return
		}

		if m, ok := d.(Monitor); ok {
			if err := c.MonitorDownloads(*tracks, m); err != nil {
				slog.Warn(err.Error())
			}
		}
	}

	// Retry transient YouTube HTTP 403 failures only after every normal
	// downloader has had its first chance for every track. This keeps retries
	// from delaying successful first-attempt downloads and runs before playlist
	// creation, so a recovered track can still be included.
	for _, candidate := range retry403 {
		for attempt := 1; attempt <= 3; attempt++ {
			if candidate.track.Present { break }
			slog.Info("retrying transient HTTP 403 track download", "title", candidate.track.Title, "artist", candidate.track.Artist, "attempt", attempt, "max_attempts", 3)
			if err := candidate.downloader.GetTrack(candidate.track); err == nil {
				slog.Info("track download completed after HTTP 403 retry", "title", candidate.track.Title, "artist", candidate.track.Artist, "video_id", candidate.track.YoutubeID, "attempt", attempt)
				break
			} else if errors.Is(err, ErrTrackAlreadyExists) {
				candidate.track.Present = true
				slog.Info("track download skipped", "title", candidate.track.Title, "artist", candidate.track.Artist, "video_id", candidate.track.YoutubeID, "reason", "already in library after deferred retry")
				break
			} else {
				slog.Warn("HTTP 403 retry failed", "title", candidate.track.Title, "artist", candidate.track.Artist, "attempt", attempt, "err", err)
				if attempt < 3 { time.Sleep(time.Duration(attempt) * 2 * time.Second) }
			}
		}
		if !candidate.track.Present && !candidate.track.Downloaded {
			slog.Warn("track download failed", "title", candidate.track.Title, "artist", candidate.track.Artist, "video_id", candidate.track.YoutubeID, "stage", "retry", "reason", "HTTP 403 retry attempts exhausted")
		}
	}

	c.processDownloadedAudio(*tracks)
	// Do not filter the run's track list down to only local/downloaded files.
	// Playlist creation performs a fresh library lookup and includes every
	// account-visible match while naturally omitting tracks that are still absent.
}
func isHTTP403DownloadError(err error) bool {
	if err == nil { return false }
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "403") || strings.Contains(message, "forbidden")
}

func (c *DownloadClient) processDownloadedAudio(tracks []*models.Track) {
	albumDirs := make(map[string]struct{})
	singleFiles := make([]string, 0)
	processedBPMDirs := make(map[string]struct{})
	replayGainEnabled := c.Cfg.ReplayGainEnabled
	replayGainAvailable := false
	if replayGainEnabled {
		_, err := exec.LookPath("rsgain")
		replayGainAvailable = err == nil
		if !replayGainAvailable {
			slog.Warn("ReplayGain is enabled but rsgain is unavailable; skipping loudness tagging")
		}
	}
	bpmAvailable := false
	if c.Cfg.AnalyzeBPM {
		_, err := exec.LookPath("aubiotrack")
		bpmAvailable = err == nil
		if !bpmAvailable {
			slog.Warn("BPM analysis is enabled but aubiotrack is unavailable; skipping tempo detection")
		}
	}

	for _, track := range tracks {
		if track == nil || !track.Downloaded {
			continue
		}
		track.Downloaded = false
		relativePath, err := buildManagedTrackPath(track)
		if err != nil {
			slog.Warn("audio analysis skipped because the managed track path is invalid", "title", track.Title, "err", err)
			continue
		}
		path, err := resolveManagedPath(c.Cfg.DownloadDir, relativePath)
		if err != nil {
			slog.Warn("audio analysis skipped because the managed track path could not be resolved", "title", track.Title, "err", err)
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			slog.Warn("audio analysis skipped because the downloaded file is unavailable", "title", track.Title, "path", path, "err", err)
			continue
		}

		if bpmAvailable {
			bpmPaths := []string{path}
			albumDir := filepath.Dir(path)
			if strings.TrimSpace(track.Album) != "" {
				if _, processed := processedBPMDirs[albumDir]; processed {
					if existing, readErr := util.ReadBPMTag(path); readErr == nil && existing > 0 {
						track.BPM = existing
					}
					bpmPaths = nil
				} else {
					processedBPMDirs[albumDir] = struct{}{}
					bpmPaths = audioFilesInDirectory(albumDir)
				}
			}
			for _, bpmPath := range bpmPaths {
				bpm := 0
				if bpmPath == path && track.BPM > 0 {
					bpm = track.BPM
				} else {
					existing, readErr := util.ReadBPMTag(bpmPath)
					if readErr != nil {
						slog.Debug("could not inspect existing BPM tag", "path", bpmPath, "err", readErr)
					} else if existing > 0 {
						bpm = existing
						if bpmPath == path {
							track.BPM = existing
						}
					}
				}
				if bpm == 0 {
					detected, detectErr := util.DetectBPM(bpmPath)
					if detectErr != nil {
						slog.Warn("BPM detection failed", "title", track.Title, "path", bpmPath, "err", detectErr)
						continue
					}
					bpm = detected
					if bpmPath == path {
						track.BPM = bpm
					}
				}
				if tag := util.BPMMetadataTag(bpmPath, bpm); tag != "" {
					if writeErr := overwriteMetadata([]string{tag}, bpmPath); writeErr != nil {
						slog.Warn("could not write BPM metadata", "path", bpmPath, "bpm", bpm, "err", writeErr)
					} else if bpm > 0 {
						slog.Info("detected and tagged track tempo", "path", bpmPath, "bpm", bpm)
					}
				}
			}
		}

		if replayGainAvailable {
			if strings.TrimSpace(track.Album) != "" {
				albumDirs[filepath.Dir(path)] = struct{}{}
			} else {
				singleFiles = append(singleFiles, path)
			}
		}
	}

	if !replayGainAvailable {
		return
	}
	for albumDir := range albumDirs {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		cmd := exec.CommandContext(ctx, "rsgain", "easy", "-q", albumDir)
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			slog.Warn("ReplayGain album analysis failed", "directory", albumDir, "err", err, "output", strings.TrimSpace(string(output)))
		} else {
			slog.Info("ReplayGain track and album tags written", "directory", albumDir)
		}
	}
	for _, path := range singleFiles {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		cmd := exec.CommandContext(ctx, "rsgain", "custom", "-s", "i", path)
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			slog.Warn("ReplayGain track analysis failed", "path", path, "err", err, "output", strings.TrimSpace(string(output)))
		} else {
			slog.Info("ReplayGain track tags written", "path", path)
		}
	}
}

func audioFilesInDirectory(directory string) []string {
	entries, err := os.ReadDir(directory)
	if err != nil {
		slog.Warn("could not list album files for audio analysis", "directory", directory, "err", err)
		return nil
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		path := filepath.Join(directory, entry.Name())
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".mp3", ".flac", ".opus", ".ogg", ".m4a", ".aac", ".wav", ".ape", ".wv", ".mpc":
			paths = append(paths, path)
		}
	}
	return paths
}

func (c *DownloadClient) needsDownloadDir() bool {
	for _, svc := range c.Cfg.Services {
		if svc == "youtube" || svc == "youtube-music" {
			return true
		}
	}
	if c.Cfg.Lidarr.MigrateDL {
		return c.Cfg.Lidarr.MigrateDL
	}
	return c.Cfg.Slskd.MigrateDL
}


func buildDownloadFilename(track *models.Track, extension string) (string, error) {
	if track == nil {
		return "", fmt.Errorf("cannot build filename for a nil track")
	}
	stem := getFilename(track.Title, track.Artist)
	if override := strings.TrimSpace(track.FilenameManualOverride); override != "" {
		if len([]rune(override)) > 180 || override == "." || override == ".." || strings.Contains(override, "..") ||
			strings.ContainsAny(override, "/\\\\\x00\r\n") || filepath.Base(override) != override || filepath.Ext(override) != "" {
			return "", fmt.Errorf("manual filename must be a safe basename without an extension")
		}
		stem = util.FilenameSafe(override)
	}
	ext := strings.TrimPrefix(strings.TrimSpace(extension), ".")
	if stem == "" || stem == "." || stem == ".." || ext == "" || strings.ContainsAny(ext, "/\\\\\x00\r\n") {
		return "", fmt.Errorf("invalid managed audio filename")
	}
	return stem + "." + ext, nil
}

func getFilename(title, artist string) string {
	const maxBytes = 240

	// Remove illegal characters for file naming
	t := util.FilenameSafe(title)
	a := util.FilenameSafe(artist)

	// truncate long filename
	runes := []rune(fmt.Sprintf("%s-%s", t, a))
	for len(runes) > 0 && len(string(runes)) > maxBytes {
		runes = runes[:len(runes)-1]
	}

	return string(runes)
}

// ignore titles that have a specific keyword (defined in .env)
func ContainsKeyword(track models.Track, contentTitle string, filterList []string) bool {
	title := strings.ToLower(track.Title)
	artist := strings.ToLower(track.Artist)
	content := strings.ToLower(contentTitle)

	for _, keyword := range filterList {
		keyword = strings.ToLower(keyword)
		if strings.Contains(title, keyword) || strings.Contains(artist, keyword) {
			continue
		}
		if strings.Contains(content, keyword) {
			return true
		}
	}
	return false
}

func containsLower(str string, substr string) bool {

	return strings.Contains(
		strings.ToLower(str),
		strings.ToLower(substr),
	)
}

func sanitize(s string) string {
	s = strings.TrimSpace(s)

    replacer := strings.NewReplacer(
        "/", "-",
        "\\", "-",
        ":", "-",
        "*", "",
        "?", "",
        "\"", "",
        "<", "",
        ">", "",
        "|", "",
    )

    s = replacer.Replace(s)

    switch s {
    case ".", "..", ". .", "":
        return "_"
    }

    return s
}


func overwriteMetadata(metadata []string, srcFile string) error {
	opts := ffmpeg.KwArgs{
			"c": "copy",
			"metadata": metadata,
			"loglevel": "error",
		}
		streams := []*ffmpeg.Stream{
    		ffmpeg.Input(srcFile),
		}

		tmpFile := tempAudioFile(srcFile)

		if err := util.WriteMetadata(streams, "", tmpFile, opts); err != nil {
			return fmt.Errorf("failed to overwrite metadata: %w", err)
		} else {
			if err := os.Rename(tmpFile, srcFile); err != nil {
				return fmt.Errorf("failed to rename tmp file: %w", err)
			}
		}
		return nil
}

func tempAudioFile(path string) string {
    ext := filepath.Ext(path)
    return strings.TrimSuffix(path, ext) + ".tmp" + ext
}


// buildManagedTrackPath returns the fixed non-curated storage path for a new track.
// Artist collaborations use MainArtist when available; tracks without album metadata
// are stored directly in the artist folder.
// resolveManagedPath resolves a managed relative path beneath the download root.
 // Existing parent symlinks are resolved and rejected if they escape the tenant's
 // allocated music directory.
 func resolveManagedPath(root, relative string) (string, error) {
 	if root == "" || relative == "" || filepath.IsAbs(relative) {
 		return "", fmt.Errorf("managed path must be relative to a music root")
 	}
 	clean := filepath.Clean(relative)
 	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
 		return "", fmt.Errorf("managed path escapes music root")
 	}
 	rootAbs, err := filepath.Abs(root)
 	if err != nil {
 		return "", err
 	}
 	resolvedRoot, err := filepath.EvalSymlinks(rootAbs)
 	if err != nil {
 		return "", fmt.Errorf("resolve music root: %w", err)
 	}
 	resolvedRoot, err = filepath.Abs(resolvedRoot)
 	if err != nil {
 		return "", err
 	}
 	target := filepath.Join(resolvedRoot, clean)
 	probe := target
 	for {
 		resolved, resolveErr := filepath.EvalSymlinks(probe)
 		if resolveErr == nil {
 			resolved, err = filepath.Abs(resolved)
 			if err != nil {
 				return "", err
 			}
 			rel, relErr := filepath.Rel(resolvedRoot, resolved)
 			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
 				return "", fmt.Errorf("managed path escapes music root through symlink")
 			}
 			break
 		}
 		if !os.IsNotExist(resolveErr) {
 			return "", fmt.Errorf("resolve managed music path: %w", resolveErr)
 		}
 		parent := filepath.Dir(probe)
 		if parent == probe {
 			return "", fmt.Errorf("managed path has no existing parent beneath music root")
 		}
 		probe = parent
 	}
 	return target, nil
 }

func buildManagedTrackPath(track *models.Track) (string, error) {
	if track == nil {
		return "", fmt.Errorf("cannot build storage path for a nil track")
	}

	artist := strings.TrimSpace(track.MainArtist)
	if artist == "" {
		artist = strings.TrimSpace(track.Artist)
	}
	if artist == "" {
		artist = "Unknown Artist"
	}

	filename := strings.TrimSpace(filepath.Base(track.File))
	if filename == "" || filename == "." || filename == string(filepath.Separator) {
		return "", fmt.Errorf("track has no valid filename: %s - %s", track.Title, artist)
	}
	filename = sanitize(filename)
	if filename == "" || filename == "_" {
		return "", fmt.Errorf("track has no valid filename: %s - %s", track.Title, artist)
	}

	parts := []string{"non-curated", sanitize(artist)}
	if album := strings.TrimSpace(track.Album); album != "" {
		parts = append(parts, sanitize(album))
	}
	parts = append(parts, filename)

	relativePath := filepath.Clean(filepath.Join(parts...))
	if !filepath.IsLocal(relativePath) {
		return "", fmt.Errorf("generated track path is not local: %s", relativePath)
	}
	track.File = filename
	return relativePath, nil
}

func moveTrack(srcFile, destDir string, track *models.Track, _ string, keepPerms bool) error {
	relativePath, err := buildManagedTrackPath(track)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return fmt.Errorf("failed to create managed music root: %w", err)
	}
	dstFile, err := resolveManagedPath(destDir, relativePath)
	if err != nil {
		return err
	}
	srcAbs, err := filepath.Abs(srcFile)
	if err != nil { return fmt.Errorf("could not resolve source path: %w", err) }
	dstAbs, err := filepath.Abs(dstFile)
	if err != nil { return fmt.Errorf("could not resolve destination path: %w", err) }
	if srcAbs == dstAbs {
		track.File = filepath.Base(dstFile)
		return nil
	}
	if _, err := os.Lstat(dstFile); err == nil {
		return fmt.Errorf("refusing to overwrite existing managed track: %s", dstFile)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("could not inspect managed track destination: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dstFile), 0755); err != nil {
		return fmt.Errorf("failed to create managed track directory: %w", err)
	}
	dstFile, err = resolveManagedPath(destDir, relativePath)
	if err != nil {
		return err
	}
	if err := moveFile(srcFile, dstFile, keepPerms); err != nil {
		return err
	}
	track.Downloaded = true

	srcDir := filepath.Dir(srcFile)
	isEmpty, err := isDirEmpty(srcDir)
	if err != nil {
		return fmt.Errorf("couldn't check if directory is empty: %s", err.Error())
	} else if isEmpty {
		if err = os.Remove(srcDir); err != nil {
			return fmt.Errorf("failed to remove empty directory: %s", err.Error())
		}
	}
	return nil
}

func moveFile(srcFile, dstFile string, keepPermissions bool) error {
	in, err := os.Open(srcFile)
	if err != nil {
		return fmt.Errorf("couldn't open source file: %w", err)
	}
	defer func() {
		if err := in.Close(); err != nil { slog.Warn("failed to close source file", "err", err) }
	}()

	if err := os.MkdirAll(filepath.Dir(dstFile), 0755); err != nil {
		return fmt.Errorf("couldn't create directory for file: %w", err)
	}
	out, err := os.OpenFile(dstFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("couldn't create destination file without overwriting: %w", err)
	}
	removePartial := func() {
		_ = out.Close()
		_ = os.Remove(dstFile)
	}
	if _, err := io.Copy(out, in); err != nil {
		removePartial()
		return fmt.Errorf("copy failed: %w", err)
	}
	if err := out.Sync(); err != nil {
		removePartial()
		return fmt.Errorf("sync failed: %w", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dstFile)
		return fmt.Errorf("failed to close destination file: %w", err)
	}
	if keepPermissions {
		info, err := os.Stat(srcFile)
		if err != nil { _ = os.Remove(dstFile); return fmt.Errorf("stat error: %w", err) }
		if err := os.Chmod(dstFile, info.Mode()); err != nil { _ = os.Remove(dstFile); return fmt.Errorf("chmod failed: %w", err) }
	}
	return os.Remove(srcFile)
}

func isDirEmpty(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() {
		if err = f.Close(); err != nil {
			slog.Error(fmt.Sprintf("failed to close directory path: %s", err.Error()))
		}
	}()

	// If we get something other than an err, it's not empty
	_, err = f.Readdir(1)
	if err == io.EOF {
		return true, nil // no entries
	}
	return false, err
}