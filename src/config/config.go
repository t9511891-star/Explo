package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var Version = "dev"

type Config struct {
	DownloadCfg  DownloadConfig
	DiscoveryCfg DiscoveryConfig
	ClientCfg    ClientConfig
	NotifyCfg    NotifyConfig
	ServerCfg    ServerConfig
	Flags        Flags
	ReplacePlaylist bool
	System       string `env:"EXPLO_SYSTEM"`
	Debug        bool   `env:"DEBUG" env-default:"false"`
	LogLevel     string `env:"LOG_LEVEL" env-default:"INFO"`
}

type Flags struct {
	CfgPath      string
	CfgSet       bool
	Playlist     string
	PlaylistSet	 bool
	DownloadMode string
	ExcludeLocal bool
	PersistSet   bool
	ReplacePlaylist bool
	SearchMBID     string
	RefreshOnly    bool
	CleanDownloads bool
	DownloadOnly   bool
	DiscoveryOnly  bool
}

type ServerConfig struct {
	Enabled     bool   `env:"WEB_UI" env-default:"false"`
	Port        string `env:"WEB_ADDR" env-default:":7288"`
	Username    string `env:"UI_USERNAME"`
	Password    string `env:"UI_PASSWORD"`
	WebDataDir  string `env:"WEB_DATA_PATH" env-default:"/opt/explo/config/"`
	YTMusicAuthFile string
	WebEnvPath  string `env:"WEB_ENV_PATH" env-default:"/opt/explo/.env"`
	CacheSizeMB int64  `env:"WEB_CACHE_MB" env-default:"500"`
	BackupRetentionDays int `env:"BACKUP_RETENTION_DAYS" env-default:"30"`
	ControlDBDSN string `env:"CONTROL_DB_DSN"`
	ProvisionerDSN string `env:"DB_PROVISIONER_DSN"`
	StorageRoot string `env:"EXPLO_STORAGE_ROOT" env-default:"/opt/explo/data"`
	AllowedMusicRoots string `env:"EXPLO_ALLOWED_MUSIC_ROOTS"`
	TenantMasterKey string `env:"EXPLO_TENANT_MASTER_KEY"`
	TenantMode bool `env:"EXPLO_TENANT_MODE" env-default:"false"`
	ExploPath   string
}

type ClientConfig struct {
	ClientID        string `env:"CLIENT_ID" env-default:"explo"`
	LibraryName     string `env:"LIBRARY_NAME" env-default:"Explo"`
	URL             string `env:"SYSTEM_URL"`
	DownloadDir     string `env:"DOWNLOAD_DIR" env-default:"/data/"`
	MusicRoot       string `env:"EXPLO_MUSIC_ROOT"`
	TenantMode      bool   `env:"EXPLO_TENANT_MODE" env-default:"false"`
	PlaylistDir     string `env:"PLAYLIST_DIR"`
	PlaylistName    string
	PlaylistNFormat string `env:"PLAYLISTNAME_FORMAT" env-default:"week"`
	MatchScore      int    `env:"TRACK_MATCH_SCORE" env-default:"60"`
	PlaylistDescr   string
	PlaylistID      string
	PublicPlaylist  bool   `env:"PUBLIC_PLAYLIST" env-default:"false"`
	Sleep           int `env:"SLEEP" env-default:"2"`
	HTTPTimeout     int `env:"CLIENT_HTTP_TIMEOUT" env-default:"10"`
	Creds           Credentials
	AdminCreds      AdminCredentials
	Subsonic        SubsonicConfig
}

type Credentials struct {
	APIKey   string `env:"API_KEY"`
	User     string `env:"SYSTEM_USERNAME"`
	Password string `env:"SYSTEM_PASSWORD"`
	Headers  map[string]string
	Token    string
	Salt     string
}

type AdminCredentials struct {
	APIKey	 string `env:"ADMIN_API_KEY"`
	User     string `env:"ADMIN_SYSTEM_USERNAME"`
	Password string `env:"ADMIN_SYSTEM_PASSWORD"`
}

type SubsonicConfig struct {
	Version        string `env:"SUBSONIC_VERSION" env-default:"1.16.1"`
	ID             string `env:"CLIENT" env-default:"explo"`
}

type DownloadConfig struct {
	DownloadDir       string   `env:"DOWNLOAD_DIR" env-default:"/data/"`
	PathTemplate      string   `env:"PATH_TEMPLATE"` // Deprecated; accepted for compatibility and ignored.
	UseSubDir         bool     `env:"USE_SUBDIRECTORY" env-default:"true"` // Deprecated; playlist folders are no longer used.
	Youtube           Youtube
	YoutubeMusic      YoutubeMusic
	Slskd             Slskd
	Lidarr            Lidarr
	ExcludeLocal      bool
	DownloadLimiter   int      `env:"DOWNLOAD_LIMITER" env-default:"1"` // rate limit download operations
	AnalyzeBPM        bool     `env:"ANALYZE_BPM" env-default:"true"`
	ReplayGainEnabled bool     `env:"REPLAYGAIN_ENABLED" env-default:"true"`
	OverwriteMetadata bool     `env:"OVERWRITE_METADATA" env-default:"false"` // overwrite metadata when migrating downloads
	KeepPermissions   bool     `env:"KEEP_PERMISSIONS" env-default:"true"` // keep original file permissions when migrating download
	RenameTrack       bool     `env:"RENAME_TRACK" env-default:"false"`    // Rename track in {title}-{artist} format
	Discovery         string   `env:"LISTENBRAINZ_DISCOVERY" env-default:"playlist"`
	Services          []string `env:"DOWNLOAD_SERVICES" env-default:"youtube"`
}

type Filters struct {
	Extensions  []string `env:"EXTENSIONS" env-default:"flac,mp3"` // slskd
	MinBitDepth int      `env:"MIN_BIT_DEPTH" env-default:"8"`
	MinBitRate  int      `env:"MIN_BITRATE" env-default:"256"`
	FilterList  []string `env:"FILTER_LIST" env-default:"live,remix,instrumental,extended,clean,acapella"`
}

type Youtube struct {
	APIKey        string `env:"YOUTUBE_API_KEY"`
	AuthFile      string `env:"YTMUSIC_AUTH_FILE"`
	FfmpegPath    string `env:"FFMPEG_PATH"`
	YtdlpPath     string `env:"YTDLP_PATH"`
	FileExtension string `env:"TRACK_EXTENSION" env-default:"mp3"` // yt-dlp
	EmbedCoverArt bool   `env:"EMBED_COVER_ART" env-default:"true"`
	CookiesPath   string `env:"COOKIES_PATH" env-default:"./cookies.txt"`
	PathTemplate  string `env:"PATH_TEMPLATE"` // Deprecated; accepted for compatibility and ignored.
	Filters       Filters
	CoversDir     string
}

type YoutubeMusic struct {
	FfmpegPath string `env:"FFMPEG_PATH"`
	YtdlpPath  string `env:"YTDLP_PATH"`
	Filters    Filters
}

type Slskd struct {
	APIKey            string `env:"SLSKD_API_KEY"`
	URL               string `env:"SLSKD_URL"`
	Retry             int    `env:"SLSKD_RETRY" env-default:"5"`       // Number of times to check search status before skipping the track
	DownloadAttempts  int    `env:"SLSKD_DL_ATTEMPTS" env-default:"3"` // Max number of files to attempt downloading per track
	SlskdDir          string `env:"SLSKD_DIR" env-default:"/slskd/"`
	MigrateDL         bool   `env:"SLSKD_MIGRATE_DOWNLOADS" env-default:"false"` // Deprecated; completed downloads are always moved into managed storage.
	MigrateDLOld      bool   `env:"MIGRATE_DOWNLOADS" env-default:"false"` // Deprecated compatibility alias; ignored.
	PathTemplate      string `env:"PATH_TEMPLATE"` // Deprecated; accepted for compatibility and ignored.
	RenameTrack       bool   `env:"RENAME_TRACK" env-default:"false"`    // Rename track in {title}-{artist} format (will be deprecated)
	OverwriteMetadata bool   `env:"SLSKD_OVERWRITE_METADATA" env-default:"false"` // overwrite metadata when migrating downloads
	KeepPermissions   bool   `env:"SLSKD_KEEP_PERMISSIONS" env-default:"true"` // keep original file permissions when migrating download
	Timeout           int    `env:"SLSKD_TIMEOUT" env-default:"20"`
	Filters           Filters
	MonitorConfig     SlskdMon
}

type SlskdMon struct {
	OldMonDuration int `env:"MONITOR_DURATION" env-default:"15"` // replaced with SLSKD_STALL_DURATION
	Interval int `env:"SLSKD_MONITOR_INTERVAL" env-default:"1"` // in minutes
	StallDuration int `env:"SLSKD_STALL_DURATION" env-default:"15"` // in minutes
	MaxDuration int `env:"SLSKD_MONITOR_MAX_DURATION" env-default:"120"` // in minutes
}

type Lidarr struct {
	APIKey           string `env:"LIDARR_API_KEY"`
	URL              string `env:"LIDARR_URL"`
	Retry            int    `env:"LIDARR_RETRY" env-default:"8"`       // Number of times to check album/track search status before skipping the track
	LidarrDir        string `env:"LIDARR_DIR" env-default:"/lidarr/"`
	MigrateDL        bool   `env:"LIDARR_MIGRATE_DOWNLOADS" env-default:"false"` // Deprecated; completed downloads are always moved into managed storage.
	PathTemplate     string `env:"PATH_TEMPLATE"` // Deprecated; accepted for compatibility and ignored.
	Timeout          int    `env:"LIDARR_TIMEOUT" env-default:"20"`
	RootFolder       string `env:"LIDARR_ROOT_FOLDER" env-default:"Music"` // Root folder name to use in Lidarr
	KeepPermissions   bool   `env:"LIDARR_KEEP_PERMISSIONS" env-default:"true"` // keep original file permissions when migrating download
	Filters          Filters
	MonitorConfig    LidarrMon
}

type LidarrMon struct {
	Interval int `env:"LIDARR_MONITOR_INTERVAL" env-default:"1"` // in minutes
	StallDuration int `env:"LIDARR_STALL_DURATION" env-default:"20"` // in minutes
	MaxDuration int `env:"LIDARR_MONITOR_MAX_DURATION" env-default:"120"` // in minutes
}

type DiscoveryConfig struct {
	Discovery       string   `env:"DISCOVERY_SERVICE" env-default:"listenbrainz"`
	ArtistBlacklist []string `env:"ARTIST_BLACKLIST"`
	Listenbrainz    Listenbrainz
	YtMusic         YtMusicConfig
}
type YtMusicConfig struct {
	AuthType    string `env:"YTMUSIC_AUTH_TYPE" env-default:"browser"`
	AuthFile    string `env:"YTMUSIC_AUTH_FILE" env-default:"/opt/explo/config/browser.json"`
	HomeRows    int    `env:"YTMUSIC_HOME_ROWS" env-default:"5"`
	DutchFilter string `env:"YTMUSIC_DUTCH_FILTER" env-default:"off"`
}
type Listenbrainz struct {
	Discovery              string `env:"LISTENBRAINZ_DISCOVERY" env-default:"playlist"`
	User                   string `env:"LISTENBRAINZ_USER"`
	UserToken              string `env:"LISTENBRAINZ_USER_TOKEN"`
	ImportPlaylist         string
	SingleArtist           bool   `env:"SINGLE_ARTIST" env-default:"true"`
	CoverArtSize           string `env:"COVER_ART_SIZE" env-default:"1200"`
	FreshReleaseDays       int    `env:"FRESH_RELEASES_DAYS" env-default:"30"`
	FreshReleaseLimit      int    `env:"FRESH_RELEASES_MAX_RELEASES" env-default:"8"`
}

type NotifyConfig struct {
	Matrix  MatrixNotif
	Discord DiscordNotif
	Http    HttpNotif
}

type MatrixNotif struct {
	UserID      string `env:"MATRIX_USERID"`
	RoomID      string `env:"MATRIX_ROOMID"`
	HomeServer  string `env:"MATRIX_HOMESERVER_URL"`
	AccessToken string `env:"MATRIX_ACCESSTOKEN"`
}

type DiscordNotif struct {
	BotToken   string   `env:"DISCORD_BOT_TOKEN"`
	ChannelIDs []string `env:"DISCORD_CHANNEL_ID"`
}

type HttpNotif struct {
	ReceiverURLs []string `env:"HTTP_RECEIVER"`
}

func (cfg *Config) ReadEnv() {
	// fallback in case the user adds path/.env as a directory
	if info, err := os.Stat(cfg.Flags.CfgPath); err == nil && info.IsDir() {
		cfg.Flags.CfgPath = filepath.Join(cfg.Flags.CfgPath, ".env")
		slog.Warn("config path is a directory, using .env inside it", "path", cfg.Flags.CfgPath)
	}

	// Try to read from .env file first
	err := cleanenv.ReadConfig(cfg.Flags.CfgPath, cfg)
	if err != nil {
		// If the error is because the file doesn't exist, fallback to env vars
		if errors.Is(err, os.ErrNotExist) {
			slog.Warn("no config file found, creating empty one", "path", cfg.Flags.CfgPath)
			if f, err := os.Create(cfg.Flags.CfgPath); err != nil {
				slog.Warn("could not create config file", "path", cfg.Flags.CfgPath, "context", err.Error())
			} else if err := f.Close(); err != nil {
				slog.Warn("could not close config file", "path", cfg.Flags.CfgPath, "context", err.Error())
			}
			if err := cleanenv.ReadConfig(cfg.Flags.CfgPath, cfg); err != nil {
				slog.Error("failed to load config file", "path", cfg.Flags.CfgPath, "context", err.Error())
				os.Exit(1)
			}
		} else {
			slog.Error("failed to load config file", "path", cfg.Flags.CfgPath, "context", err.Error())
			os.Exit(1)
		}
	}

	cfg.CommonFixes()
}

func (cfg *Config) CommonFixes() {
	cfg.DownloadCfg.Youtube.FileExtension = strings.TrimPrefix(cfg.DownloadCfg.Youtube.FileExtension, ".")
	if cfg.ServerCfg.TenantMode {
		cfg.DownloadCfg.Youtube.CoversDir = filepath.Join(cfg.ServerCfg.WebDataDir, "cache", "covers")
	} else {
		// Preserve the historical single-user directory layout.
		cfg.DownloadCfg.Youtube.CoversDir = filepath.Join(filepath.Dir(cfg.ServerCfg.WebDataDir), "cache", "covers")
	}
	cfg.ClientCfg.URL = fixBaseURL(cfg.ClientCfg.URL)
	cfg.DownloadCfg.Slskd.URL = fixBaseURL(cfg.DownloadCfg.Slskd.URL)
	cfg.DownloadCfg.Lidarr.URL = fixBaseURL(cfg.DownloadCfg.Lidarr.URL)
	cfg.NormalizeDir()
}

func (cfg *Config) NormalizeDir() {
	if cfg.System == "mpd" {
		cfg.ClientCfg.PlaylistDir = fixDir(cfg.ClientCfg.PlaylistDir)
	}
	cfg.DownloadCfg.Slskd.SlskdDir = fixDir(cfg.DownloadCfg.Slskd.SlskdDir)
	cfg.DownloadCfg.Lidarr.LidarrDir = fixDir(cfg.DownloadCfg.Lidarr.LidarrDir)
	cfg.DownloadCfg.DownloadDir = fixDir(cfg.DownloadCfg.DownloadDir)
}

func fixDir(dir string) string {
	if !strings.HasSuffix(dir, "/") && dir != "" {
		return dir + "/"
	}
	return dir
}

func fixBaseURL(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return ""
	}
	if !strings.Contains(u, "://") {
		u = "http://" + u
	}
	return strings.TrimRight(u, "/")
}


// deprecation logs and remappings
func (cfg *Config) HandleDeprecation() {
	if cfg.Flags.PersistSet {
		slog.Warn("--persist has been deprecated since v1.1.3, please use --replace-playlist")
	}
	if cfg.DiscoveryCfg.Discovery == "listenbrainz" && cfg.DiscoveryCfg.Listenbrainz.UserToken == "" {
		slog.Warn("Provide a ListenBrainz user token via Wizard or env (LISTENBRAINZ_USER_TOKEN)")
	}

	if cfg.DownloadCfg.Slskd.MonitorConfig.OldMonDuration != 15 {
		cfg.DownloadCfg.Slskd.MonitorConfig.StallDuration = cfg.DownloadCfg.Slskd.MonitorConfig.OldMonDuration
		slog.Warn("MONITOR_DURATION is deprecated as of v1.2; using SLSKD_STALL_DURATION instead. Consider renaming the variable in your env file")
	}

	if cfg.DownloadCfg.OverwriteMetadata {
		cfg.DownloadCfg.Slskd.OverwriteMetadata = cfg.DownloadCfg.OverwriteMetadata
		slog.Warn("OVERWRITE_METADATA is deprecated as of v1.2; using SLSKD_OVERWRITE_METADATA instead. Consider renaming the variable in your env file")
	}

	if !cfg.DownloadCfg.KeepPermissions {
		cfg.DownloadCfg.Slskd.KeepPermissions = cfg.DownloadCfg.KeepPermissions
		slog.Warn("KEEP_PERMISSIONS is deprecated as of v1.2; using SLSKD_KEEP_PERMISSIONS instead. Consider renaming the variable in your env file")
	}

	if cfg.DownloadCfg.RenameTrack {
		slog.Warn("RENAME_TRACK is deprecated; managed file names are generated from track metadata")
	}
}

// Generate playlist name and description
func (cfg *Config) GenPlaylistDetails() {

	cfg.ClientCfg.PlaylistName = getPlaylistName(cfg.Flags.Playlist, cfg.ClientCfg.PlaylistNFormat, cfg.ReplacePlaylist)

	source := "ListenBrainz"
	if cfg.DiscoveryCfg.Discovery == "ytmusic" {
		source = "YouTube Music"
	}
	desc := fmt.Sprintf("Created by Explo using %s recommendations.", source)
	if cfg.DiscoveryCfg.Discovery == "listenbrainz" && cfg.DiscoveryCfg.Listenbrainz.User != "" {
		desc = fmt.Sprintf("Created for %s by Explo, using %s recommendations.", cfg.DiscoveryCfg.Listenbrainz.User, source)
	}

	if strings.HasPrefix(cfg.Flags.Playlist, "custom-") {
		desc = "Imported by Explo"
		if cfg.DiscoveryCfg.Listenbrainz.User != "" {
			desc = fmt.Sprintf("Imported by Explo for %s", cfg.DiscoveryCfg.Listenbrainz.User)
		}
	}

	cfg.ClientCfg.PlaylistDescr = desc

}

func getPlaylistName(playlistType, format string, replace bool) string {

	toTitle := cases.Title(language.Und)
	base := toTitle.String(playlistType)

	// When replacing or for custom playlists, always use base name
	if replace || strings.HasPrefix(playlistType, "custom-") {
		return base
	}

	now := time.Now()
	// Explicit date-based naming
	if format == "date" {
		return fmt.Sprintf(
			"%s-%s",
			base,
			now.Format("2006-01-02"),
		)
	}

	// Persistent, non-date naming
	if playlistType == "daily-jams" {
		return fmt.Sprintf(
			"%s-%d-Day%d",
			base,
			now.Year(),
			now.YearDay(),
		)
	}

	year, week := now.ISOWeek()
	return fmt.Sprintf(
		"%s-%d-Week%d",
		base,
		year,
		week,
	)
}
