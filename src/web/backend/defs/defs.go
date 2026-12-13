package defs

import (
	"regexp"
)

// place for confs/variables in use by the UI or backend

// Custom playlist regex validation
var CustomIDRe = regexp.MustCompile(`^custom-[a-z0-9]+$`)

// configFields is the single source of truth for the settings this web UI
// currently owns. VisibleWhen / RequiredWhen drive the settings UI; the wizard
// uses bespoke HTML but references the same logical rules.

/* var configFields = []FieldDef{
	// ── Discovery ──────────────────────────────────────────────────
	{
		Key: "LISTENBRAINZ_USER", Label: "ListenBrainz Username",
		Type: "text", Section: "discovery",
		Placeholder: "e.g. musiclover42", Required: true,
	},

	// ── Media System ───────────────────────────────────────────────
	{
		Key: "EXPLO_SYSTEM", Label: "Media System",
		Type: "select", Section: "system", Required: true,
		Options: []Option{
			{Value: "jellyfin", Label: "Jellyfin"},
			{Value: "emby", Label: "Emby"},
			{Value: "plex", Label: "Plex"},
			{Value: "subsonic", Label: "Subsonic"},
			{Value: "mpd", Label: "MPD"},
		},
	},
	{
		Key: "SYSTEM_URL", Label: "Server URL",
		Type: "url", Section: "system",
		Placeholder:  "e.g. http://192.168.1.100:8096",
		VisibleWhen:  &Condition{Field: "EXPLO_SYSTEM", In: netSystems},
		RequiredWhen: &Condition{Field: "EXPLO_SYSTEM", In: netSystems},
	},
	{
		Key: "API_KEY", Label: "API Key",
		Type: "text", Section: "system",
		VisibleWhen:  &Condition{Field: "EXPLO_SYSTEM", In: apiKeySystems},
		RequiredWhen: &Condition{Field: "EXPLO_SYSTEM", In: apiKeySystems},
	},
	{
		Key: "LIBRARY_NAME", Label: "Library Name",
		Type: "text", Section: "system",
		Placeholder: "e.g. Music",
		VisibleWhen: &Condition{Field: "EXPLO_SYSTEM", In: apiKeySystems},
	},
	{
		Key: "SYSTEM_USERNAME", Label: "Username",
		Type: "text", Section: "system",
		VisibleWhen:  &Condition{Field: "EXPLO_SYSTEM", Eq: "subsonic"},
		RequiredWhen: &Condition{Field: "EXPLO_SYSTEM", Eq: "subsonic"},
	},
	{
		Key: "SYSTEM_PASSWORD", Label: "Password",
		Type: "password", Section: "system",
		VisibleWhen:  &Condition{Field: "EXPLO_SYSTEM", Eq: "subsonic"},
		RequiredWhen: &Condition{Field: "EXPLO_SYSTEM", Eq: "subsonic"},
	},
	{
		Key: "PLAYLIST_DIR", Label: "Playlist Directory",
		Type: "text", Section: "system",
		Hint:         "Explo writes .m3u files here — MPD reads them as playlists.",
		VisibleWhen:  &Condition{Field: "EXPLO_SYSTEM", Eq: "mpd"},
		RequiredWhen: &Condition{Field: "EXPLO_SYSTEM", Eq: "mpd"},
	},
	{
		Key: "SLEEP", Label: "Library Scan Wait (minutes)",
		Type: "text", Section: "system",
		Placeholder: "2",
		Hint:        "How long to wait after triggering a library scan before creating playlists.",
		VisibleWhen: &Condition{Field: "EXPLO_SYSTEM", In: apiKeySystems},
	},
	{
		Key: "PUBLIC_PLAYLIST", Label: "Public Playlists",
		Type: "text", Section: "system",
		Hint:        "Set to true to make playlists visible to all users (Subsonic).",
		VisibleWhen: &Condition{Field: "EXPLO_SYSTEM", Eq: "subsonic"},
	},

	// ── Downloader ─────────────────────────────────────────────────
	{
		Key: "DOWNLOAD_DIR", Label: "Download directory",
		Type: "text", Section: "downloader",
		Placeholder: "e.g. /data/ or ./downloads/",
		Required:    true,
	},
	{
		Key: "YOUTUBE_API_KEY", Label: "YouTube API Key",
		Type: "text", Section: "downloader",
		Placeholder:  "AIza…",
		Hint:         "Required when using YouTube. Enable the YouTube Data API v3.",
		VisibleWhen:  &Condition{Field: "DOWNLOAD_SERVICES", Contains: "youtube"},
		RequiredWhen: &Condition{Field: "DOWNLOAD_SERVICES", Contains: "youtube"},
	},
	{
		Key: "SLSKD_URL", Label: "Slskd URL",
		Type: "url", Section: "downloader",
		Placeholder:  "e.g. http://192.168.1.100:5030",
		VisibleWhen:  &Condition{Field: "DOWNLOAD_SERVICES", Contains: "slskd"},
		RequiredWhen: &Condition{Field: "DOWNLOAD_SERVICES", Contains: "slskd"},
	},
	{
		Key: "SLSKD_API_KEY", Label: "Slskd API Key",
		Type: "text", Section: "downloader",
		VisibleWhen:  &Condition{Field: "DOWNLOAD_SERVICES", Contains: "slskd"},
		RequiredWhen: &Condition{Field: "DOWNLOAD_SERVICES", Contains: "slskd"},
	},
	{
		Key: "LIDARR_URL", Label: "Lidarr URL",
		Type: "url", Section: "downloader",
		Placeholder:  "e.g. http://192.168.1.100:8686",
		VisibleWhen:  &Condition{Field: "DOWNLOAD_SERVICES", Contains: "lidarr"},
		RequiredWhen: &Condition{Field: "DOWNLOAD_SERVICES", Contains: "lidarr"},
	},
	{
		Key: "LIDARR_API_KEY", Label: "Lidarr API Key",
		Type: "text", Section: "downloader",
		VisibleWhen:  &Condition{Field: "DOWNLOAD_SERVICES", Contains: "lidarr"},
		RequiredWhen: &Condition{Field: "DOWNLOAD_SERVICES", Contains: "lidarr"},
	},
} */

// Option is a value/label pair for select-type fields.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Condition expresses a dependency on another field's value.
// All non-zero properties are ANDed together.
type Condition struct {
	Field    string   `json:"field"`
	Eq       string   `json:"eq,omitempty"`       // field === value
	In       []string `json:"in,omitempty"`       // field is one of values
	Contains string   `json:"contains,omitempty"` // value appears in field's comma-separated list
}

// FieldDef describes a single configurable env var.
// Injected into the page as window.__FIELDS__ for the settings UI to consume.
type FieldDef struct {
	Key          string     `json:"key"`
	Label        string     `json:"label"`
	Type         string     `json:"type"`    // text | password | url | select
	Section      string     `json:"section"` // discovery | system | downloader
	Placeholder  string     `json:"placeholder,omitempty"`
	Hint         string     `json:"hint,omitempty"`
	Required     bool       `json:"required,omitempty"`
	Options      []Option   `json:"options,omitempty"`      // for type=select
	VisibleWhen  *Condition `json:"visibleWhen,omitempty"`  // hide field when condition is false
	RequiredWhen *Condition `json:"requiredWhen,omitempty"` // conditionally required
}

/* var netSystems = []string{"jellyfin", "emby", "plex", "subsonic"}
var apiKeySystems = []string{"jellyfin", "emby", "plex"} */

// playlistDef is the single source of truth for a supported playlist type.
// To add a new playlist: append one entry here and add the matching entry in
// PLAYLISTS in the frontend Settings.jsx.
type playlistDef struct {
	EnvPrefix       string // e.g. "WEEKLY_EXPLORATION"
	DefaultSchedule string // cron expression
	DefaultFlags    string // CLI flags for the run
}

var PlaylistDefs = map[string]playlistDef{
	"weekly-exploration": {"WEEKLY_EXPLORATION", "15 00 * * 2", "--playlist weekly-exploration"},
	"weekly-jams":        {"WEEKLY_JAMS", "30 00 * * 1", "--playlist weekly-jams"},
	"daily-jams":         {"DAILY_JAMS", "15 01 * * *", "--playlist daily-jams"},
	"on-repeat":          {"ON_REPEAT", "0 12 1 * *", "--playlist on-repeat"},
	"fresh-releases":     {"FRESH_RELEASES", "30 08 * * 3", "--playlist fresh-releases"},
}

// allConfigKeys is the complete set of env keys the web UI reads and writes.
var AllConfigKeys = []string{
	"LISTENBRAINZ_USER", "LISTENBRAINZ_DISCOVERY", "DISCOVERY_SERVICE",
	"ARTIST_BLACKLIST", "SINGLE_ARTIST", "COVER_ART_SIZE", "FRESH_RELEASES_DAYS", "FRESH_RELEASES_MAX_RELEASES",
	"YTMUSIC_HOME_ROWS", "YTMUSIC_DUTCH_FILTER",
	"EMBED_COVER_ART", "DOWNLOAD_LIMITER", "TRACK_MATCH_SCORE",
	"MIN_BIT_DEPTH", "MIN_BITRATE", "SLSKD_RETRY", "SLSKD_DL_ATTEMPTS", "SLSKD_TIMEOUT",
	"SLSKD_MONITOR_INTERVAL", "SLSKD_STALL_DURATION", "SLSKD_MONITOR_MAX_DURATION",
	"LIDARR_RETRY", "LIDARR_TIMEOUT", "LIDARR_MONITOR_INTERVAL", "LIDARR_STALL_DURATION", "LIDARR_MONITOR_MAX_DURATION",
	"MATRIX_USERID", "MATRIX_ROOMID", "MATRIX_HOMESERVER_URL", "MATRIX_ACCESSTOKEN",
	"DISCORD_BOT_TOKEN", "DISCORD_CHANNEL_ID", "HTTP_RECEIVER",
	"SUBSONIC_VERSION", "CLIENT", "CLIENT_ID", "CLIENT_HTTP_TIMEOUT", "PLAYLISTNAME_FORMAT",
	"RENAME_TRACK", "SLSKD_OVERWRITE_METADATA", "SLSKD_KEEP_PERMISSIONS", "LIDARR_KEEP_PERMISSIONS",
	"WEEKLY_EXPLORATION_SCHEDULE", "WEEKLY_EXPLORATION_FLAGS",
	"WEEKLY_JAMS_SCHEDULE", "WEEKLY_JAMS_FLAGS",
	"DAILY_JAMS_SCHEDULE", "DAILY_JAMS_FLAGS",
	"ON_REPEAT_SCHEDULE", "ON_REPEAT_FLAGS",
	"FRESH_RELEASES_SCHEDULE", "FRESH_RELEASES_FLAGS",
	"FRESH_RELEASES_DAYS", "FRESH_RELEASES_MAX_RELEASES",
	"EXPLO_SYSTEM", "SYSTEM_URL", "API_KEY", "LIBRARY_NAME",
	"SYSTEM_USERNAME", "SYSTEM_PASSWORD", "PLAYLIST_DIR", "SLEEP", "PUBLIC_PLAYLIST",
	"DOWNLOAD_DIR", "ENRICH_TRACK_METADATA",
	"DOWNLOAD_SERVICES", "YOUTUBE_API_KEY", "TRACK_EXTENSION", "FILTER_LIST",
	"SUFFIX_REMOVAL", "SLSKD_URL", "SLSKD_API_KEY",
	"LIDARR_URL", "LIDARR_API_KEY", "LIDARR_ROOT_FOLDER",
	"WIZARD_COMPLETE", "EXTENSIONS", "LISTENBRAINZ_USER_TOKEN", "YTMUSIC_AUTH_FILE",
	"ADMIN_SYSTEM_USERNAME", "ADMIN_SYSTEM_PASSWORD", "ADMIN_API_KEY",
	"SYSTEM_AUTH_METHOD", "ADMIN_SYSTEM_AUTH_METHOD",
}
