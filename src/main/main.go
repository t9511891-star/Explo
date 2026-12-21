package main

import (
	"context"
	"errors"
	"net/http"
	"os/signal"
	"syscall"
	"time"
	"encoding/json"
	"explo/src/logging"
	"explo/src/models"
	"explo/src/web/backend"
	"explo/src/web/backend/playlist"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"strconv"

	musicclient "explo/src/client"
	"explo/src/config"
	"explo/src/discovery"
	"explo/src/downloader"
	"explo/src/util"
)

type Song struct {
	Title  string
	Artist string
	Album  string
}

// loadCustomTracks reads a custom playlist's track cache and returns them as
// models.Track slices, bypassing the LB discovery step entirely.
func loadCustomTracks(dataDir, playlistID string) ([]*models.Track, string, error) {
	type cachedTrack struct {
		Title      string `json:"title"`
		Artist     string `json:"artist"`
		Artists    []string `json:"artists,omitempty"`
		MainArtist string `json:"mainArtist"`
		Release    string `json:"release"`
		CoverURL   string `json:"coverUrl"`
		CoverPath          string `json:"coverPath"`
		TitleRomanized string `json:"titleRomanized,omitempty"`
		ArtistRomanized string `json:"artistRomanized,omitempty"`
		MusicBrainzTrackID string `json:"musicBrainzTrackId,omitempty"`
		YoutubeID          string `json:"youtubeId,omitempty"`
		DurationMS         int    `json:"durationMs,omitempty"`
		StrictMatch        bool   `json:"strictMatch,omitempty"`
		TitleSuffix string `json:"titleSuffix,omitempty"`
		FullTitleOverride string `json:"fullTitleOverride,omitempty"`
		FilenameOverride string `json:"filenameOverride,omitempty"`
		MetadataOverrides map[string]string `json:"metadataOverrides,omitempty"`
		TitleSuffixType string `json:"titleSuffixType,omitempty"`
		TitleSuffixApproved bool `json:"titleSuffixApproved,omitempty"`
		ArtistSuffix string `json:"artistSuffix,omitempty"`
		ArtistSuffixType string `json:"artistSuffixType,omitempty"`
		ArtistSuffixApproved bool `json:"artistSuffixApproved,omitempty"`
	}
	type cacheFile struct {
		Tracks []cachedTrack `json:"tracks"`
	}
	type customPlaylist struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	data, err := os.ReadFile(filepath.Join(dataDir, "cache", playlistID+".json"))
	if err != nil {
		return nil, "", fmt.Errorf("custom playlist %q not found in cache: %w", playlistID, err)
	}
	var c cacheFile
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, "", fmt.Errorf("failed to parse custom playlist cache: %w", err)
	}

	// Look up the human-readable name from metadata
	name := playlistID
	if meta, err := os.ReadFile(filepath.Join(dataDir, "custom-playlists.json")); err == nil {
		var all []customPlaylist
		if json.Unmarshal(meta, &all) == nil {
			for _, p := range all {
				if p.ID == playlistID {
					name = p.Name
					break
				}
			}
		}
	}

	tracks := make([]*models.Track, len(c.Tracks))
	for i, t := range c.Tracks {
		mainArtist := t.MainArtist
		if mainArtist == "" {
			mainArtist = t.Artist
		}
		displayTitle := t.Title
		displayArtist := t.Artist
		fullTitleOverride := strings.TrimSpace(t.FullTitleOverride)
		if fullTitleOverride == "" { fullTitleOverride = strings.TrimSpace(t.MetadataOverrides["title"]) }
		metadata := &models.Track{
			CleanTitle: t.Title, Title: t.Title, Artist: t.Artist, Artists: t.Artists, MainArtist: mainArtist,
			OriginalTitle: t.Title, OriginalArtist: t.Artist, TitleManualOverride: fullTitleOverride, FilenameManualOverride: strings.TrimSpace(t.FilenameOverride), MetadataOverrides: t.MetadataOverrides,
			TitleRomanized: t.TitleRomanized, ArtistRomanized: t.ArtistRomanized,
			Album: t.Release, CoverURL: t.CoverURL, CoverPath: t.CoverPath,
			MusicBrainzTrackID: t.MusicBrainzTrackID, YoutubeID: t.YoutubeID,
			Duration: t.DurationMS, StrictMatch: t.StrictMatch,
		}
		if fullTitleOverride != "" {
			// A full-title override is authoritative and is never combined with
			// the original title or an alternative-title suffix.
			displayTitle = fullTitleOverride
		} else if suffix := strings.TrimSpace(t.TitleSuffix); suffix != "" && t.TitleSuffixApproved {
			displayTitle = t.Title + " - " + suffix
			metadata.TitleDisplaySuffix = suffix
			metadata.OriginalTitle = t.Title
			switch strings.ToLower(t.TitleSuffixType) {
			case "romanized", "romanised": metadata.TitleRomanized = suffix
			case "translated": metadata.TitleTranslated = suffix
			default: metadata.TitleAlternative = suffix
			}
		}
		if suffix := strings.TrimSpace(t.ArtistSuffix); suffix != "" && t.ArtistSuffixApproved {
			displayArtist = t.Artist + " - " + suffix
			metadata.ArtistDisplaySuffix = suffix
			metadata.OriginalArtist = t.Artist
			switch strings.ToLower(t.ArtistSuffixType) {
			case "romanized", "romanised": metadata.ArtistRomanized = suffix
			case "translated": metadata.ArtistTranslated = suffix
			default: metadata.ArtistAlternative = suffix
			}
		}
		artistOverride := strings.TrimSpace(t.MetadataOverrides["artist"])
		if artistOverride == "" {
			artistOverride = strings.TrimSpace(t.MetadataOverrides["artist_credit"])
		}
		if artistOverride != "" {
			metadata.Artist = artistOverride
			metadata.MainArtist = artistOverride
			metadata.Artists = []string{artistOverride}
		} else {
			metadata.Artist = displayArtist
		}
		if value := strings.TrimSpace(t.MetadataOverrides["album"]); value != "" { metadata.Album = value }
		if value := strings.TrimSpace(t.MetadataOverrides["album_artist"]); value != "" { metadata.AlbumArtist = value }
		if value := strings.TrimSpace(t.MetadataOverrides["date"]); value != "" { metadata.OriginalDate = value }
		if value := strings.TrimSpace(t.MetadataOverrides["original_date"]); value != "" { metadata.OriginalDate = value }
		if value := strings.TrimSpace(t.MetadataOverrides["genre"]); value != "" { metadata.Genres = value }
		if value := strings.TrimSpace(t.MetadataOverrides["musicbrainz_track_id"]); value != "" { metadata.MusicBrainzTrackID = value }
		if value := strings.TrimSpace(t.MetadataOverrides["musicbrainz_album_id"]); value != "" { metadata.MusicBrainzAlbumID = value }
		if value := strings.TrimSpace(t.MetadataOverrides["musicbrainz_artist_id"]); value != "" { metadata.MusicBrainzArtistID = value }
		if value := strings.TrimSpace(t.MetadataOverrides["musicbrainz_album_artist_id"]); value != "" { metadata.MusicBrainzAlbumArtistID = value }
		if value := strings.TrimSpace(t.MetadataOverrides["musicbrainz_release_group_id"]); value != "" { metadata.MusicBrainzReleaseGroupID = value }
		if value := strings.TrimSpace(t.MetadataOverrides["musicbrainz_release_track_id"]); value != "" { metadata.MusicBrainzReleaseTrackID = value }
		if value := strings.TrimSpace(t.MetadataOverrides["musicbrainz_release_track_id"]); value != "" { metadata.MusicBrainzReleaseTrackID = value }
		if value := strings.TrimSpace(t.MetadataOverrides["media"]); value != "" { metadata.Media = value }
		if value := strings.TrimSpace(t.MetadataOverrides["release_type"]); value != "" { metadata.ReleaseType = value }
		if value := strings.TrimSpace(t.MetadataOverrides["release_status"]); value != "" { metadata.ReleaseStatus = value }
		if value := strings.TrimSpace(t.MetadataOverrides["artist_sort"]); value != "" { metadata.ArtistSort = value }
		if value := strings.TrimSpace(t.MetadataOverrides["release_country"]); value != "" { metadata.ReleaseCountry = value }
		if value := strings.TrimSpace(t.MetadataOverrides["isrc"]); value != "" { metadata.ISRCs = strings.FieldsFunc(value, func(r rune) bool { return r == ';' || r == ',' }) }
		if value := strings.TrimSpace(t.MetadataOverrides["track"]); value != "" { if n, err := strconv.Atoi(value); err == nil && n > 0 { metadata.TrackNumber = n } }
		if value := strings.TrimSpace(t.MetadataOverrides["track_total"]); value != "" { if n, err := strconv.Atoi(value); err == nil && n > 0 { metadata.TrackTotal = n } }
		if value := strings.TrimSpace(t.MetadataOverrides["disc"]); value != "" { if n, err := strconv.Atoi(value); err == nil && n > 0 { metadata.DiscNumber = n } }
		if value := strings.TrimSpace(t.MetadataOverrides["disc_total"]); value != "" { if n, err := strconv.Atoi(value); err == nil && n > 0 { metadata.DiscTotal = n } }
		metadata.Title = displayTitle
		tracks[i] = metadata
	}
	return tracks, name, nil
}

func initHttpClient() *util.HttpClient {
	return util.NewHttp(util.HttpClientConfig{
		Timeout: 10,
	})
}

// Inits debug, gets playlist name, if needed, handles deprecation
func setup(cfg *config.Config) {
	cfg.HandleDeprecation()
	logging.Init(cfg)
	cfg.GenPlaylistDetails()
}
func runSearchTest(cfg *config.Config, httpClient *util.HttpClient) {
	lb := discovery.NewListenBrainz(cfg.DiscoveryCfg, httpClient)
	track, err := lb.LookupRecording(cfg.Flags.SearchMBID)
	if err != nil {
		log.Fatalf("failed to resolve MBID %s from ListenBrainz: %s", cfg.Flags.SearchMBID, err)
	}
	slog.Info("resolved recording", "title", track.CleanTitle, "artist", track.MainArtist, "album", track.Album, "duration_ms", track.Duration)

	c, err := musicclient.NewClient(cfg)
	if err != nil {
		log.Fatalf("failed to init client: %s", err)
	}
	tracks := []*models.Track{track}
	if err := c.CheckTracks(tracks); err != nil {
		slog.Warn("CheckTracks error", "err", err)
	}

	if track.Present {
		slog.Info("FOUND in library", "system", cfg.System, "key", track.ID)
	} else {
		slog.Info("NOT FOUND in library", "system", cfg.System)
	}
}
func main() {
	var cfg config.Config
	if err := cfg.GetFlags(); err != nil {
		log.Fatal(err)
	}
	cfg.ReadEnv()
	cfg.MergeFlags()
	setup(&cfg)

	httpClient := initHttpClient()

	if cfg.Flags.SearchMBID != "" {
		runSearchTest(&cfg, httpClient)
		return
	}

	if cfg.Flags.RefreshOnly {
		if err := musicclient.TriggerRefresh(&cfg); err != nil {
			slog.Error("refresh-only failed", "err", err.Error())
			os.Exit(1)
		}
		slog.Info("library refresh triggered")
		return
	}

	slog.Info("Starting Explo...")

	// In multi-user web-server mode, every tenant owns a separate covers
	// directory. The web server must not create the legacy shared directory.
	if !cfg.ServerCfg.Enabled || cfg.Flags.PlaylistSet {
		if err := os.MkdirAll(cfg.DownloadCfg.Youtube.CoversDir, 0755); err != nil {
			slog.Error("failed making directory", "msg", err.Error())
		}
	}

	if cfg.ServerCfg.Enabled && !cfg.Flags.PlaylistSet {

		exploPath, err := os.Executable()
		if err != nil {
			log.Fatal("could not determine executable path: ", err)
		}

		cfg.ServerCfg.ExploPath = exploPath
		cfg.ServerCfg.YTMusicAuthFile = cfg.DiscoveryCfg.YtMusic.AuthFile
		srv := backend.NewServer(cfg.ServerCfg)
		signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		shutdownDone := make(chan struct{})
		go func() {
			defer close(shutdownDone)
			<-signalCtx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := srv.Shutdown(shutdownCtx); err != nil {
				slog.Error("graceful server shutdown failed", "err", err)
			}
		}()
		startErr := srv.Start()
		stopSignals()
		<-shutdownDone
		if startErr != nil && !errors.Is(startErr, http.ErrServerClosed) {
			log.Fatal(startErr)
		}
		return
	}

	slog.Info("Pulling playlist", "playlist", cfg.Flags.Playlist)

	var tracks []*models.Track
	var err error
	if strings.HasPrefix(cfg.Flags.Playlist, "custom-") {
		var playlistName string
		tracks, playlistName, err = loadCustomTracks(cfg.ServerCfg.WebDataDir, cfg.Flags.Playlist)
		if err == nil {
			cfg.ClientCfg.PlaylistName = playlistName

		}
	} else {
		disc := discovery.NewDiscoverer(cfg.DiscoveryCfg, httpClient)
		tracks, err = disc.Discover()
	}

	// Enrich YouTube Music tracks after either normal discovery or custom
	// playlist loading. Selected-track downloads use a temporary custom
	// playlist, so enriching only the discovery branch leaves their cached
	// provider metadata unchanged.
	if err == nil && cfg.DiscoveryCfg.Discovery == "ytmusic" {
		// YouTube Music search and recommendation results are user-selected
		// recordings. Exact normalized title + primary artist is sufficient to
		// reuse an existing library track; other fuzzy matches still require
		// stronger recording identity evidence.
		for _, track := range tracks {
			if track != nil {
				track.StrictMatch = true
			}
		}
		discovery.EnrichYTMusicMetadata(httpClient, tracks)
	}

	if err != nil {
		slog.Error(err.Error(), "notify", true)
		os.Exit(1)
	}
	allTracks := append([]*models.Track(nil), tracks...)
	if cfg.ServerCfg.WebDataDir != "" {
		playlist.WritePlaylistCache(cfg.ServerCfg.WebDataDir, cfg.Flags.Playlist, allTracks, nil)
		slog.Info("Saved playlist", "playlist", cfg.Flags.Playlist, "tracks", len(allTracks))
	}

	if cfg.Flags.DiscoveryOnly {
		slog.Info("discovery-only run completed; recommendations cached without library checks or downloads")
		return
	}

	client, err := musicclient.NewClient(&cfg)
	if err != nil {
		slog.Error(err.Error(), "notify", true)
		os.Exit(1)
	}
	downloader, err := downloader.NewDownloader(&cfg.DownloadCfg, httpClient, cfg.Flags.ExcludeLocal)
	if err != nil {
		slog.Error(err.Error(), "notify", true)
		os.Exit(1)
	}
	if cfg.ReplacePlaylist && cfg.System != "subsonic" {
		err := client.DeletePlaylist()
		if err != nil {
			slog.Warn(err.Error(), "notify", true)
		}
	}
	if cfg.Flags.CleanDownloads {
		slog.Warn("ignoring deprecated --clean-downloads flag; managed music is retained")
	}
	// Always check the connected library before downloading, including force mode.
	// Force may bypass other download preferences, but must never cause known library
	// tracks to be downloaded again. If the library check fails, stop rather than risk
	// creating duplicate files.
	if cfg.Flags.DownloadMode != "skip" {
		if err := client.CheckTracks(tracks); err != nil {
			slog.Error("could not verify existing library tracks; refusing to download to avoid duplicates", "err", err, "notify", true)
			os.Exit(1)
		}
	}

	if cfg.Flags.DownloadMode != "skip" {
		downloader.StartDownload(&tracks)
		if len(tracks) == 0 {
			slog.Error("couldn't download any tracks", "notify", true)
			os.Exit(1)
		}
	}

	if cfg.Flags.DownloadOnly {
		// Selected-track and manual-search downloads do not create a playlist,
		// but the connected music server still needs to index newly written files.
		if cfg.Flags.DownloadMode != "skip" {
			if err := client.API.RefreshLibrary(); err != nil {
				slog.Warn("download-only library refresh failed", "err", err, "notify", true)
			} else {
				slog.Info("download-only library refresh triggered")
			}
		}
		slog.Info("download-only run completed; skipping playlist creation")
		return
	}

	if err := client.CreatePlaylist(tracks); err != nil {
		slog.Warn(err.Error())
	} else {
		slog.Info("playlist created successfully", "system", cfg.System, "playlistName", cfg.ClientCfg.PlaylistName, "notify", true)
		uploadCustomPlaylistArtwork(&cfg, client)
	}
}

// uploadCustomPlaylistArtwork pushes a custom playlist's cached artwork to the music app
// after first successful creation. No-op for non-custom playlists, playlists without
// artwork, or clients that don't support artwork upload (Subsonic, MPD).
func uploadCustomPlaylistArtwork(cfg *config.Config, c *musicclient.Client) {
	if !strings.HasPrefix(cfg.Flags.Playlist, "custom-") {
		return
	}
	cp := playlist.GetCustomPlaylist(cfg.ServerCfg.WebDataDir, cfg.Flags.Playlist)
	if cp == nil || cp.ArtworkURL == "" || cp.ArtworkUploaded {
		return
	}
	uploader, ok := c.API.(musicclient.ArtworkUploader)
	if !ok {
		return
	}
	path := playlist.CustomPlaylistArtworkPath(cfg.ServerCfg.WebDataDir, cp.ID)
	if _, err := os.Stat(path); err != nil {
		slog.Warn("custom-playlists: artwork not cached locally, skipping upload", "id", cp.ID, "path", path)
		return
	}
	if err := uploader.SetPlaylistArtwork(path); err != nil {
		slog.Warn("custom-playlists: failed to upload playlist artwork", "id", cp.ID, "err", err.Error())
		return
	}
	if err := playlist.MarkCustomPlaylistArtworkUploaded(cfg.ServerCfg.WebDataDir, cp.ID); err != nil {
		slog.Warn("custom-playlists: artwork upload succeeded but flag not persisted", "id", cp.ID, "err", err.Error())
		return
	}
	slog.Info("custom-playlists: playlist artwork uploaded", "id", cp.ID, "system", cfg.System)
}
