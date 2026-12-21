package downloader

import (
	"context"
	"errors"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	cfg "explo/src/config"
	"explo/src/logging"
	"explo/src/models"
	"explo/src/util"

	ffmpeg "github.com/u2takey/ffmpeg-go"
	"github.com/wader/goutubedl"
)

type Videos struct {
	Items []Item `json:"items"`
}

type ID struct {
	VideoID string `json:"videoId"`
}

type Snippet struct {
	Title        string `json:"title"`
	ChannelTitle string `json:"channelTitle"`
}

type Item struct {
	ID      ID      `json:"id"`
	Snippet Snippet `json:"snippet"`
}

type YTMusicSearchResult struct {
	VideoID  string `json:"videoId"`
	Title    string `json:"title"`
}

type Youtube struct {
	DownloadDir string
	HttpClient  *util.HttpClient
	Cfg         cfg.Youtube
	gouTubeOpts goutubedl.Options
	Sleep 		int
}

func NewYoutube(cfg cfg.Youtube, discovery, downloadDir string, httpClient *util.HttpClient) *Youtube { // init downloader cfg for youtube
	// check for custom ytdlp options
	if cfg.YtdlpPath != "" {
		goutubedl.Path = cfg.YtdlpPath
	}

	var opts goutubedl.Options
	if _, err := os.Stat(cfg.CookiesPath); err == nil {
		opts.Cookies = cfg.CookiesPath
	}

	return &Youtube{
		DownloadDir: downloadDir,
		Cfg:         cfg,
		HttpClient:  httpClient,
		gouTubeOpts: opts}
}

func (c *Youtube) GetConf() (MonitorConfig, error) {
	return MonitorConfig{}, fmt.Errorf("[youtube] no monitoring required")
}

func (c *Youtube) QueryTrack(track *models.Track) error { // Queries youtube for the song
	if track.YoutubeID != "" {
		track.ID = track.YoutubeID
		slog.Debug("using YouTube Music recommendation", "videoID", track.YoutubeID, "track", track.Title)
		return nil
	}

	query := fmt.Sprintf("%s - %s", track.Title, track.Artist)
	if c.Cfg.APIKey == "" { // if no API key set, use Python YT Music module
		err := c.queryYTMusic(track, query)
		return err
	}

	escQuery := url.PathEscape(query)
	queryURL := fmt.Sprintf("https://youtube.googleapis.com/youtube/v3/search?part=snippet&q=%s&type=video&videoCategoryId=10&key=%s", escQuery, c.Cfg.APIKey)

	body, err := c.HttpClient.MakeRequest("GET", queryURL, nil, nil)
	if err != nil {
		return err
	}
	var videos Videos
	if err = util.ParseResp(body, &videos); err != nil {
		return fmt.Errorf("failed to unmarshal queryYT body: %w", err)
	}

	id := c.gatherVideo(c.Cfg, videos, *track)
	if id == "" {
		return fmt.Errorf("no YouTube video found for track: %s - %s", track.Title, track.Artist)
	}
	track.ID = id

	return nil
}

func (c *Youtube) queryYTMusic(track *models.Track, query string) error {

	slog.Debug(fmt.Sprintf("Querying YTMusic for track %s", query))

	authFile := ""
	if c.Cfg.AuthFile != "" {
		if info, err := os.Lstat(c.Cfg.AuthFile); err == nil && info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			authFile = c.Cfg.AuthFile
		}
	}
	cmd := exec.Command("python3", "search_ytmusic.py", query, "10", authFile)

	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("ytmusicapi subprocess failed: %w", err)
	}

	var results []YTMusicSearchResult
	if err := json.Unmarshal(out, &results); err != nil {
		return fmt.Errorf("failed to parse ytmusicapi JSON: %w", err)
	}

	if len(results) == 0 {
		return fmt.Errorf("no YouTube Music track found for: %s", query)
	}

	id, err := c.filterYTMusic(*track, results)
	if err != nil {
		return err
	}

	track.ID = id
	//log.Printf("Matched track %s => videoId %s", query, track.ID) keeping this until I improve logging (good trace)

	return nil
}

func (c *Youtube) filterYTMusic(track models.Track, results []YTMusicSearchResult) (string, error) {
	for _, video := range results {
		if video.VideoID == "" {
			continue
		}
        if ContainsKeyword(track, video.Title, c.Cfg.Filters.FilterList) {
            continue
        }

        return video.VideoID, nil
    }

	return "", fmt.Errorf("no suitable YouTube Music result found")
}

var ErrTrackAlreadyExists = errors.New("managed track file already exists")

func (c *Youtube) GetTrack(track *models.Track) error {
	ctx := context.Background() // ctx for yt-dlp

	filename, filenameErr := buildDownloadFilename(track, c.Cfg.FileExtension)
	if filenameErr != nil {
		return filenameErr
	}
	track.File = filename
	if err := os.MkdirAll(c.DownloadDir, 0755); err != nil {
		return fmt.Errorf("could not create managed music root: %w", err)
	}
	relativePath, err := buildManagedTrackPath(track)
	if err != nil {
		return err
	}
	outputPath, err := resolveManagedPath(c.DownloadDir, relativePath)
	if err != nil {
		return err
	}
	if info, statErr := os.Stat(outputPath); statErr == nil {
		if info.Mode().IsRegular() && info.Size() > 0 {
			return ErrTrackAlreadyExists
		}
		return fmt.Errorf("managed destination exists but is not a complete regular file: %s", outputPath)
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("could not inspect managed destination %s: %w", outputPath, statErr)
	}

	stream, err := getVideo(ctx, *c, track.ID)
	if err != nil {
		return fmt.Errorf("failed to download track %s - %s (video %s): %w", track.Title, track.Artist, track.ID, err)
	}
	if stream == nil {
		return fmt.Errorf("failed to download track %s - %s: YouTube returned an empty stream", track.Title, track.Artist)
	}
	if !saveVideo(*c, track, stream) {
		return fmt.Errorf("failed to save downloaded track: %s - %s", track.Title, track.Artist)
	}
	track.Present = true
	track.Downloaded = true
	slog.Info("download finished", "service", "youtube", "track", track.File)
	return nil
}

func (c *Youtube) MonitorDownloads(track []*models.Track) error { // No need to monitor yt-dlp downloads, there is no queue for them
	slog.Info("no further monitoring required", "service", "youtube")
	return nil
}

// gets song under artist topic or personal channel
func getTopic(cfg cfg.Youtube, videos Videos, track models.Track) string {

	for _, v := range videos.Items {
		if (strings.Contains(v.Snippet.ChannelTitle, "- Topic") || v.Snippet.ChannelTitle == track.MainArtist) && !ContainsKeyword(track, v.Snippet.Title, cfg.Filters.FilterList) {
			return v.ID.VideoID
		}
	}
	return ""
}

// gets video stream using yt-dlp
func getVideo(ctx context.Context, c Youtube, videoID string) (*goutubedl.DownloadResult, error) {

	result, err := goutubedl.New(ctx, videoID, c.gouTubeOpts)
	if err != nil {
		return nil, fmt.Errorf("could not create URL for video download (ID: %s): %w", videoID, err)
	}

	downloadResult, err := result.Download(ctx, "bestaudio")
	if err != nil {
		return nil, fmt.Errorf("could not download video: %w", err)
	}

	return downloadResult, nil

}

func saveVideo(c Youtube, track *models.Track, stream *goutubedl.DownloadResult) bool {

	defer func() {
		if err := stream.Close(); err != nil {
			slog.Warn("closing stream failed", "context", err)
		}
	}()

	relativePath, err := buildManagedTrackPath(track)
	if err != nil {
		slog.Error("could not build managed music path", "err", err)
		return false
	}
	outputPath, err := resolveManagedPath(c.DownloadDir, relativePath)
	if err != nil {
		slog.Error("managed output path is not safe", "err", err)
		return false
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		slog.Error("failed to create output directory", "err", err)
		return false
	}

	outputPath, err = resolveManagedPath(c.DownloadDir, relativePath)
	if err != nil {
		slog.Error("managed output path became unsafe", "err", err)
		return false
	}

	// Keep the temporary download beside its final managed destination.
	input := outputPath + ".tmp"
	file, err := os.Create(input)
	if err != nil {
		slog.Error("failed to create song file", "err", err)
		return false
	}

	defer func() {
		if err := file.Close(); err != nil {
			slog.Warn("file close failed", "context", err)
		}
	}()

	defer func() {
    	if err := os.Remove(input); err != nil {
			slog.Debug(
				fmt.Sprintf("failed to remove %s", input),
				logging.RuntimeAttr(err.Error()),
			)
    	}
}()

	if _, err = io.Copy(file, stream); err != nil {
		slog.Error("failed to copy stream to file", "err", err)
		return false
	}

	metadata := util.BuildffmpegMetadata(*track)

	// Reserve the destination atomically. This prevents a second Explo instance,
	// or a stale library index, from overwriting an existing audio file.
	cleanupReservation, err := reserveOutputFile(outputPath)
	if err != nil {
		if os.IsExist(err) {
			slog.Warn("skipping download because destination already exists", "path", outputPath)
		} else {
			slog.Error("failed to reserve output path", "path", outputPath, "err", err)
		}
		return false
	}
	outputSaved := false
	defer func() { cleanupReservation(outputSaved) }()

	var opts ffmpeg.KwArgs
	var streams []*ffmpeg.Stream
	streams = append(streams, ffmpeg.Input(input))
	opts = ffmpeg.KwArgs{
		"map":      "0:a",
		"metadata": metadata,
		"loglevel": "error",
	}

	if c.Cfg.EmbedCoverArt && (track.CoverURL != "" || track.CoverPath != "") {
		if track.CoverPath == "" && track.CoverURL != "" {
			_, track.CoverPath = util.DownloadCover(track.CoverURL, c.Cfg.CoversDir)
		}
		if info, err := os.Stat(track.CoverPath); err == nil && info.Size() > 0 {
			streams = append(streams, ffmpeg.Input(track.CoverPath))
			opts = ffmpeg.KwArgs{
				"c:v":             "mjpeg",
				"disposition:v:0": "attached_pic",
				"metadata:s:v":    []string{"title=Album cover", "comment=Cover (front)"},
				"metadata":        metadata,
				"loglevel":        "error",
			}
		} else {
			slog.Warn("album artwork unavailable; saving track without embedded cover", "track", track.Title, "cover_url", track.CoverURL)
		}
	} else if c.Cfg.EmbedCoverArt {
		slog.Warn("no album artwork URL available; saving track without embedded cover", "track", track.Title)
	}

	if err := util.WriteMetadata(streams, c.Cfg.FfmpegPath, outputPath, opts); err != nil {
		slog.Error("failed saving file", "err", err)
		return false
	}

	outputSaved = true
	return true
}

// filter out video ID
func (c *Youtube) gatherVideo(cfg cfg.Youtube, videos Videos, track models.Track) string {

	// Try to get the video from the official or topic channel
	if id := getTopic(cfg, videos, track); id != "" {
		return id

	}
	// If official video isn't found, try the first suitable channel
	for _, video := range videos.Items {
		if !ContainsKeyword(track, video.Snippet.Title, c.Cfg.Filters.FilterList) {
			return video.ID.VideoID
		}
	}

	return ""
}

// reserveOutputFile creates the destination with O_EXCL so concurrent runs cannot
// overwrite a file. The returned cleanup removes the reservation only if writing
// the new track fails.
func reserveOutputFile(path string) (func(bool), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return func(keep bool) {
		if !keep {
			_ = os.Remove(path)
		}
	}, nil
}

func fetchAndSaveVideo(ctx context.Context, cfg Youtube, track *models.Track) bool {
	stream, err := getVideo(ctx, cfg, track.ID)
	if err != nil {
		slog.Error("failed getting stream for video", "trackID", track.ID, "err", err)
		return false
	}

	if stream != nil {
		return saveVideo(cfg, track, stream)
	}

	slog.Error("stream was empty for video", "trackID", track.ID)
	return false
}

func (c *Youtube) GetDownloadStatus(tracks []*models.Track) (map[string]FileStatus, error) {
	return nil, fmt.Errorf("no monitoring required")
}

func (c *Youtube) Cleanup(track models.Track, ID string) error {
	return nil
}

func (c *Youtube) MoveDownload(srcDir, destDir, trackPath string, track *models.Track) error {

	return nil
}
