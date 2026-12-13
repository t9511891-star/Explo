package settings

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"os/exec"
	"path/filepath"
	"strings"

	"explo/src/util"
	"explo/src/web"
	"explo/src/web/backend/defs"
	"explo/src/web/backend/tenant"
)

var tenantSecretConfigKeys = map[string]struct{}{
	"LISTENBRAINZ_USER_TOKEN": {}, "SYSTEM_PASSWORD": {}, "API_KEY": {},
	"ADMIN_SYSTEM_PASSWORD": {}, "ADMIN_API_KEY": {}, "YOUTUBE_API_KEY": {},
	"SLSKD_API_KEY": {}, "LIDARR_API_KEY": {}, "MATRIX_ACCESSTOKEN": {},
	"DISCORD_BOT_TOKEN": {}, "HTTP_RECEIVER": {},
}

var tenantReservedConfigKeys = map[string]struct{}{
	"WEB_UI": {}, "WEB_ADDR": {}, "WEB_DATA_PATH": {}, "WEB_ENV_PATH": {},
	"WEB_CACHE_MB": {}, "BACKUP_RETENTION_DAYS": {}, "UI_USERNAME": {}, "UI_PASSWORD": {},
	"CONTROL_DB_DSN": {}, "DB_PROVISIONER_DSN": {}, "EXPLO_STORAGE_ROOT": {},
	"EXPLO_ALLOWED_MUSIC_ROOTS": {}, "EXPLO_TENANT_MASTER_KEY": {}, "EXPLO_TENANT_MODE": {}, "EXPLO_MUSIC_ROOT": {},
	"YTMUSIC_AUTH_FILE": {}, "DOWNLOAD_DIR": {}, "PLAYLIST_DIR": {},
	"COOKIES_PATH": {}, "SLSKD_DIR": {}, "LIDARR_DIR": {},
	"YTDLP_PATH": {}, "FFMPEG_PATH": {},
}

func stripTenantReservedConfigKeys(data []byte) []byte {
	lines := strings.Split(string(data), "\n")
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		key, _, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			normalized := normalizedEnvKey(key)
			if _, reserved := tenantReservedConfigKeys[normalized]; reserved { continue }
			if _, secret := tenantSecretConfigKeys[normalized]; secret { continue }
			if normalized == "YTMUSIC_AUTH_FILE" { continue }
		}
		filtered = append(filtered, line)
	}
	return []byte(strings.Join(filtered, "\n"))
}

// handleGetConfig returns resolved config as JSON: { values, sources }.
// File keys are checked first because cleanenv sets them as OS env vars on startup,
// so checking os.LookupEnv first would misclassify all file keys as "env".
// Only keys present in the OS environment but absent from the file are marked "env".
func (s *Settings) HandleGetConfig(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile(s.envPath(r))
	var fileValues map[string]string
	if err == nil {
		fileValues = s.ParseEnvText(string(data))
	} else {
		fileValues = s.ParseEnvText(string(web.SampleEnv))
	}
	tenantMode := tenant.IsRequestScoped(r.Context())
	configuredSecrets := make(map[string]bool)
	for key := range tenantSecretConfigKeys {
		configuredSecrets[key] = fileValues[key] != ""
		if !tenantMode {
			if value, ok := os.LookupEnv(key); ok && value != "" {
				configuredSecrets[key] = true
			}
		}
		// Secret values are never returned by the settings API.
		delete(fileValues, key)
	}
	// Authentication file paths are private implementation details in every mode.
	delete(fileValues, "YTMUSIC_AUTH_FILE")
	if tenantMode {
		for key := range tenantReservedConfigKeys {
			delete(fileValues, key)
		}
	}

	configKeys := defs.AllConfigKeys
	values := make(map[string]string, len(configKeys))
	sources := make(map[string]string, len(configKeys))
	for _, key := range configKeys {
		if _, secret := tenantSecretConfigKeys[key]; secret {
			continue
		}
		if key == "YTMUSIC_AUTH_FILE" {
			continue
		}
		if v, ok := fileValues[key]; ok && v != "" {
			values[key] = v
			sources[key] = "file"
		} else if !tenant.IsRequestScoped(r.Context()) {
			if v, ok := os.LookupEnv(key); ok && v != "" {
				values[key] = v
				sources[key] = "env"
			}
		}
	}
	for key, configured := range configuredSecrets {
		if configured {
			values[key+"_CONFIGURED"] = "true"
		}
	}

	if tenantMode {
		values["TENANT_MODE"] = "true"
		if configuredSecrets["LISTENBRAINZ_USER_TOKEN"] { values["LISTENBRAINZ_TOKEN_CONFIGURED"] = "true" }
		for key, configured := range configuredSecrets {
			if configured { values[key+"_CONFIGURED"] = "true" }
		}
		if env, err := tenant.FromContext(r.Context()); err == nil {
			authPath, pathErr := tenant.ResolveWithinRoot(env.DataRoot, filepath.Join("config", "browser.json"))
			if pathErr == nil { if info, statErr := os.Stat(authPath); statErr == nil && info.Mode().IsRegular() { values["YTMUSIC_AUTH_CONFIGURED"] = "true" } }
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(ConfigResponse{Values: values, Sources: sources}); err != nil {
		slog.Error("failed encoding config to http", "msg", err.Error())
	}
}

// handleGetConfigRaw returns the raw .env file contents as plain text.
func (s *Settings) HandleGetConfigRaw(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile(s.envPath(r))
	if err != nil {
		data = web.SampleEnv
	}
	if tenant.IsRequestScoped(r.Context()) {
		data = stripTenantReservedConfigKeys(data)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if _, err := w.Write(data); err != nil {
		slog.Error("failed writing http response", "msg", err.Error())
	}
}


var settingsEditableConfigKeys = map[string]struct{}{
	"LISTENBRAINZ_USER": {}, "LISTENBRAINZ_USER_TOKEN": {}, "LISTENBRAINZ_DISCOVERY": {},
	"ARTIST_BLACKLIST": {}, "SINGLE_ARTIST": {}, "COVER_ART_SIZE": {},
	"FRESH_RELEASES_DAYS": {}, "FRESH_RELEASES_MAX_RELEASES": {},
	"EXPLO_SYSTEM": {}, "SYSTEM_URL": {}, "API_KEY": {}, "LIBRARY_NAME": {},
	"SYSTEM_USERNAME": {}, "SYSTEM_PASSWORD": {}, "SLEEP": {}, "PUBLIC_PLAYLIST": {},
	"ADMIN_SYSTEM_USERNAME": {}, "ADMIN_SYSTEM_PASSWORD": {}, "ADMIN_API_KEY": {},
	"SYSTEM_AUTH_METHOD": {}, "ADMIN_SYSTEM_AUTH_METHOD": {},
	"DOWNLOAD_SERVICES": {}, "YOUTUBE_API_KEY": {}, "TRACK_EXTENSION": {}, "FILTER_LIST": {},
	"EXTENSIONS": {}, "MIN_BIT_DEPTH": {}, "MIN_BITRATE": {}, "DOWNLOAD_LIMITER": {},
	"TRACK_MATCH_SCORE": {}, "EMBED_COVER_ART": {},
	"SLSKD_URL": {}, "SLSKD_API_KEY": {}, "SLSKD_RETRY": {}, "SLSKD_DL_ATTEMPTS": {},
	"SLSKD_TIMEOUT": {}, "SLSKD_MONITOR_INTERVAL": {}, "SLSKD_STALL_DURATION": {},
	"SLSKD_MONITOR_MAX_DURATION": {},
	"LIDARR_URL": {}, "LIDARR_API_KEY": {}, "LIDARR_ROOT_FOLDER": {}, "LIDARR_RETRY": {},
	"LIDARR_TIMEOUT": {}, "LIDARR_MONITOR_INTERVAL": {}, "LIDARR_STALL_DURATION": {},
	"LIDARR_MONITOR_MAX_DURATION": {},
	"MATRIX_USERID": {}, "MATRIX_ROOMID": {}, "MATRIX_HOMESERVER_URL": {}, "MATRIX_ACCESSTOKEN": {},
	"DISCORD_BOT_TOKEN": {}, "DISCORD_CHANNEL_ID": {}, "HTTP_RECEIVER": {},
	"SUBSONIC_VERSION": {}, "CLIENT": {}, "CLIENT_ID": {}, "PLAYLISTNAME_FORMAT": {},
	"YTMUSIC_HOME_ROWS": {}, "YTMUSIC_DUTCH_FILTER": {},
}

var settingsBooleanKeys = map[string]struct{}{
	"SINGLE_ARTIST": {}, "PUBLIC_PLAYLIST": {}, "EMBED_COVER_ART": {},
}

var settingsIntegerRanges = map[string][2]int{
	"FRESH_RELEASES_DAYS": {1, 3650}, "FRESH_RELEASES_MAX_RELEASES": {0, 10000},
	"SLEEP": {0, 120}, "YTMUSIC_HOME_ROWS": {1, 20},
	"DOWNLOAD_LIMITER": {1, 20}, "TRACK_MATCH_SCORE": {0, 100},
	"MIN_BIT_DEPTH": {0, 64}, "MIN_BITRATE": {0, 10000},
	"SLSKD_RETRY": {0, 100}, "SLSKD_DL_ATTEMPTS": {1, 20}, "SLSKD_TIMEOUT": {1, 600},
	"SLSKD_MONITOR_INTERVAL": {1, 1440}, "SLSKD_STALL_DURATION": {1, 10080}, "SLSKD_MONITOR_MAX_DURATION": {1, 10080},
	"LIDARR_RETRY": {0, 100}, "LIDARR_TIMEOUT": {1, 600},
	"LIDARR_MONITOR_INTERVAL": {1, 1440}, "LIDARR_STALL_DURATION": {1, 10080}, "LIDARR_MONITOR_MAX_DURATION": {1, 10080},
}

func validateSettingsValue(key, value string) error {
	if strings.ContainsAny(value, "\r\n") || len(value) > 4096 {
		return fmt.Errorf("%s contains invalid characters or is too long", key)
	}
	if _, ok := settingsBooleanKeys[key]; ok {
		if _, err := strconv.ParseBool(value); err != nil {
			return fmt.Errorf("%s must be true or false", key)
		}
	}
	if limits, ok := settingsIntegerRanges[key]; ok {
		n, err := strconv.Atoi(value)
		if err != nil || n < limits[0] || n > limits[1] {
			return fmt.Errorf("%s must be a number between %d and %d", key, limits[0], limits[1])
		}
	}
	switch key {
	case "EXPLO_SYSTEM":
		if value != "jellyfin" && value != "emby" && value != "plex" && value != "subsonic" && value != "mpd" {
			return fmt.Errorf("unsupported media system")
		}
	case "LISTENBRAINZ_DISCOVERY":
		if value != "playlist" && value != "api" { return fmt.Errorf("ListenBrainz discovery must be playlist or api") }
	case "SYSTEM_AUTH_METHOD", "ADMIN_SYSTEM_AUTH_METHOD":
		if value != "" && value != "apikey" && value != "password" { return fmt.Errorf("%s must be apikey or password", key) }
	case "PLAYLISTNAME_FORMAT":
		if value != "week" && value != "date" { return fmt.Errorf("playlist name format must be week or date") }
	case "TRACK_EXTENSION":
		ext := strings.TrimPrefix(strings.ToLower(value), ".")
		if ext == "" || len(ext) > 8 {
			return fmt.Errorf("track extension must be a short file extension")
		}
		for _, r := range ext { if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) { return fmt.Errorf("track extension contains unsupported characters") } }
	case "DOWNLOAD_SERVICES":
		seen := map[string]bool{}
		for _, service := range strings.Split(value, ",") {
			service = strings.TrimSpace(service)
			if service == "" { continue }
			if (service != "youtube" && service != "slskd" && service != "lidarr") || seen[service] {
				return fmt.Errorf("download services must be a comma-separated list of youtube, slskd and lidarr")
			}
			seen[service] = true
		}
	case "SYSTEM_URL", "SLSKD_URL", "LIDARR_URL", "MATRIX_HOMESERVER_URL":
		if value != "" {
			candidate := value
			if !strings.Contains(candidate, "://") { candidate = "http://" + candidate }
			parsed, err := url.ParseRequestURI(candidate)
			if err != nil || parsed.Host == "" { return fmt.Errorf("%s must be a valid server URL", key) }
		}
	case "COVER_ART_SIZE":
		if value != "250" && value != "500" && value != "1200" { return fmt.Errorf("cover art size must be 250, 500 or 1200") }
	case "YTMUSIC_DUTCH_FILTER":
		if value != "off" && value != "on" && value != "only" { return fmt.Errorf("unsupported YouTube Music filter mode") }
	}
	return nil
}

// HandleSaveConfigValues updates only explicitly supported personal settings.
// Secrets are write-only: blank values preserve them, and callers must request
// an explicit clear operation to remove a saved credential.
func (s *Settings) HandleSaveConfigValues(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var body struct {
		Values map[string]string `json:"values"`
		Clear  []string          `json:"clear"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid settings request", http.StatusBadRequest)
		return
	}
	updates := make(map[string]string, len(body.Values)+len(body.Clear))
	for key, value := range body.Values {
		if _, allowed := settingsEditableConfigKeys[key]; !allowed {
			http.Error(w, "setting is not editable: "+key, http.StatusForbidden)
			return
		}
		if _, secret := tenantSecretConfigKeys[key]; secret && strings.TrimSpace(value) == "" {
			continue
		}
		if err := validateSettingsValue(key, value); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		updates[key] = value
	}
	for _, key := range body.Clear {
		if _, allowed := tenantSecretConfigKeys[key]; !allowed {
			http.Error(w, "only saved credentials can be cleared", http.StatusForbidden)
			return
		}
		if _, editable := settingsEditableConfigKeys[key]; !editable {
			http.Error(w, "credential is not editable: "+key, http.StatusForbidden)
			return
		}
		updates[key] = ""
	}
	if len(updates) == 0 {
		http.Error(w, "no settings changes were provided", http.StatusBadRequest)
		return
	}
	if err := s.UpdateEnvKeysAt(s.envPath(r), updates, web.SampleEnv); err != nil {
		http.Error(w, "could not save settings", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleSaveConfig writes the posted plain-text body directly to the .env file.
func (s *Settings) HandleSaveConfig(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := validateEnvText(string(data)); err != nil {
		http.Error(w, "invalid .env content: "+err.Error(), http.StatusBadRequest)
		return
	}
	if tenant.IsRequestScoped(r.Context()) {
		values := s.ParseEnvText(string(data))
		for key := range values {
			if _, reserved := tenantReservedConfigKeys[key]; reserved {
				http.Error(w, key+" is controlled by the server administrator", http.StatusForbidden)
				return
			}
		}
		for _, key := range []string{"DOWNLOAD_DIR", "PLAYLIST_DIR"} {
			if value := values[key]; value != "" {
				if err := s.validateTenantPath(r, value); err != nil {
					http.Error(w, key+" must be inside your allocated music library", http.StatusBadRequest)
					return
				}
			}
		}
		// Hidden credentials are omitted from the raw-config response. If the
		// editor submits blank or missing values, retain the existing secrets.
		if existing, readErr := os.ReadFile(s.envPath(r)); readErr == nil {
			existingValues := s.ParseEnvText(string(existing))
			postedValues := s.ParseEnvText(string(data))
			for key := range tenantSecretConfigKeys {
				if postedValues[key] == "" && existingValues[key] != "" {
					data = []byte(replaceEnvValue(string(data), key, existingValues[key]))
				}
			}
			if existingValues["YTMUSIC_AUTH_FILE"] != "" {
				data = []byte(replaceEnvValue(string(data), "YTMUSIC_AUTH_FILE", existingValues["YTMUSIC_AUTH_FILE"]))
			}
			for _, key := range []string{"DOWNLOAD_DIR", "PLAYLIST_DIR", "COOKIES_PATH", "SLSKD_DIR", "LIDARR_DIR"} {
				if existingValues[key] != "" {
					data = []byte(replaceEnvValue(string(data), key, existingValues[key]))
				}
			}
		}
		for _, key := range []string{"YTMUSIC_AUTH_FILE", "COOKIES_PATH", "SLSKD_DIR", "LIDARR_DIR"} {
			if value := values[key]; value != "" {
				if err := s.validateTenantStoragePath(r, value); err != nil {
					http.Error(w, key+" must be inside your allocated tenant storage", http.StatusBadRequest)
					return
				}
			}
		}
	}
	if err := os.WriteFile(s.envPath(r), data, 0600); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// HandleResetConfig resets only the current tenant's configuration.
// A tenant reset must never restart or signal the shared server process.
func (s *Settings) HandleResetConfig(w http.ResponseWriter, r *http.Request) {
	path := s.envPath(r)
	if path == "" {
		http.Error(w, "tenant configuration is unavailable", http.StatusServiceUnavailable)
		return
	}
	data := web.SampleEnv
	if tenant.IsRequestScoped(r.Context()) {
		env, err := tenant.FromContext(r.Context())
		if err != nil {
			http.Error(w, "tenant context unavailable", http.StatusServiceUnavailable)
			return
		}
		resetData := string(stripTenantReservedConfigKeys(data))
		resetData = replaceEnvValue(resetData, "DOWNLOAD_DIR", env.MusicRoot)
		resetData = replaceEnvValue(resetData, "PLAYLIST_DIR", filepath.Join(env.MusicRoot, "curated"))
		resetData = replaceEnvValue(resetData, "YTMUSIC_AUTH_FILE", filepath.Join(env.DataRoot, "config", "browser.json"))
		resetData = replaceEnvValue(resetData, "COOKIES_PATH", filepath.Join(env.DataRoot, "config", "cookies.txt"))
		resetData = replaceEnvValue(resetData, "SLSKD_DIR", filepath.Join(env.DataRoot, "tmp", "slskd"))
		resetData = replaceEnvValue(resetData, "LIDARR_DIR", filepath.Join(env.DataRoot, "tmp", "lidarr"))
		resetData = replaceEnvValue(resetData, "COOKIES_PATH", filepath.Join(env.DataRoot, "config", "cookies.txt"))
		resetData = replaceEnvValue(resetData, "SLSKD_DIR", filepath.Join(env.DataRoot, "tmp", "slskd"))
		resetData = replaceEnvValue(resetData, "LIDARR_DIR", filepath.Join(env.DataRoot, "tmp", "lidarr"))
		data = []byte(resetData)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		http.Error(w, "could not reset tenant configuration", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleSaveSchedule updates a single playlist's schedule in the .env file.
func (s *Settings) HandleSaveSchedule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
		Day     int    `json:"day"` // 0=Sun…6=Sat, -1=every day
		Hour    int    `json:"hour"`
		Minute  int    `json:"minute"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	var envPrefix string
	var defaultFlags string

	if def, ok := defs.PlaylistDefs[body.ID]; ok {
		envPrefix = def.EnvPrefix
		defaultFlags = def.DefaultFlags
	} else if defs.CustomIDRe.MatchString(body.ID) {
		envPrefix = util.CustomEnvPrefix(body.Name)
		defaultFlags = "--playlist " + body.ID
	} else {
		http.Error(w, "unknown playlist name", http.StatusBadRequest)
		return
	}
	var currentFlags string
	if data, err := os.ReadFile(s.envPath(r)); err == nil {
		currentFlags = s.ParseEnvText(string(data))[envPrefix+"_FLAGS"]
	}
	mergeFlags := func(base string) string {
		injected := []string{"--replace-playlist=false"}
		var extras []string
		for _, f := range injected {
			if strings.Contains(currentFlags, f) {
				extras = append(extras, f)
			}
		}
		if len(extras) == 0 {
			return base
		}
		return base + " " + strings.Join(extras, " ")
	}

	updates := map[string]string{}
	if !body.Enabled {
		// Toggle off — truly disable, regardless of day value carried over from state
		updates[envPrefix+"_SCHEDULE"] = ""
		updates[envPrefix+"_FLAGS"] = ""
	} else if body.Day == -2 {
		// "Never" — keep playlist active for manual runs but remove auto-schedule
		updates[envPrefix+"_SCHEDULE"] = ""
		updates[envPrefix+"_FLAGS"] = mergeFlags(defaultFlags)
	} else {
		dom := "*"
		dow := "*"
		if body.Day == 100 {
			dom = "1"
		} else if body.Day >= 0 {
			dow = fmt.Sprintf("%d", body.Day)
		}
		updates[envPrefix+"_SCHEDULE"] = fmt.Sprintf("%d %d %s * %s", body.Minute, body.Hour, dom, dow)
		updates[envPrefix+"_FLAGS"] = mergeFlags(defaultFlags)
	}

	if err := s.UpdateEnvKeysAt(s.envPath(r), updates, web.SampleEnv); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// HandleSaveDiscoveryService saves the selected discovery provider.
func (s *Settings) HandleSaveDiscoveryService(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Service string `json:"service"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if body.Service != "listenbrainz" && body.Service != "ytmusic" {
		http.Error(w, "discovery service must be listenbrainz or ytmusic", http.StatusBadRequest)
		return
	}
	if err := s.UpdateEnvKeysAt(s.envPath(r), map[string]string{"DISCOVERY_SERVICE": body.Service}, web.SampleEnv); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}


// HandleSaveReplacePlaylist injects or removes --replace-playlist=false from a playlist's FLAGS env var.
func (s *Settings) HandleSaveReplacePlaylist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Replace bool   `json:"replace"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	var envPrefix string
	var defaultFlags string
	if def, ok := defs.PlaylistDefs[body.ID]; ok {
		envPrefix = def.EnvPrefix
		defaultFlags = def.DefaultFlags
	} else if defs.CustomIDRe.MatchString(body.ID) {
		envPrefix = util.CustomEnvPrefix(body.Name)
		defaultFlags = "--playlist " + body.ID
	} else {
		http.Error(w, "unknown playlist name", http.StatusBadRequest)
		return
	}

	flagsKey := envPrefix + "_FLAGS"
	const replaceFlag = "--replace-playlist=false"

	data, err := os.ReadFile(s.envPath(r))
	if err != nil && !os.IsNotExist(err) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	current := s.ParseEnvText(string(data))
	currentFlags := current[flagsKey]
	if currentFlags == "" {
		currentFlags = defaultFlags
	}

	hasFlag := strings.Contains(currentFlags, replaceFlag)
	newFlags := currentFlags
	if !body.Replace && !hasFlag {
		newFlags = strings.TrimSpace(currentFlags + " " + replaceFlag)
	} else if body.Replace && hasFlag {
		newFlags = strings.TrimSpace(strings.ReplaceAll(currentFlags, replaceFlag, ""))
		for strings.Contains(newFlags, "  ") {
			newFlags = strings.ReplaceAll(newFlags, "  ", " ")
		}
	}

	if err := s.UpdateEnvKeysAt(s.envPath(r), map[string]string{flagsKey: newFlags}, web.SampleEnv); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleWizardStep1 saves discovery settings (username + enabled playlists with default schedules).
func (s *Settings) HandleWizardStep1(w http.ResponseWriter, r *http.Request) {
	var body struct {
		User          string   `json:"user"`
		UserToken     string   `json:"userToken"`
		Playlists     []string `json:"playlists"`
		DiscoveryMode string   `json:"discovery_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	body.User = strings.TrimSpace(body.User)
	if body.User != "" && body.DiscoveryMode != "playlist" && body.DiscoveryMode != "api" {
		http.Error(w, "discovery mode must be playlist or api", http.StatusBadRequest)
		return
	}

	enabled := make(map[string]bool, len(body.Playlists))
	if body.User != "" && body.DiscoveryMode == "playlist" {
		for _, p := range body.Playlists {
			if _, ok := defs.PlaylistDefs[p]; ok { enabled[p] = true }
		}
	}

	updates := map[string]string{
		"LISTENBRAINZ_USER": body.User,
		"LISTENBRAINZ_DISCOVERY": body.DiscoveryMode,
	}
	if body.User != "" {
		current := map[string]string{}
		if data, err := os.ReadFile(s.envPath(r)); err == nil { current = s.ParseEnvText(string(data)) }
		if strings.TrimSpace(body.UserToken) != "" {
			updates["LISTENBRAINZ_USER_TOKEN"] = strings.TrimSpace(body.UserToken)
		} else if current["LISTENBRAINZ_USER_TOKEN"] == "" {
			http.Error(w, "enter a ListenBrainz token or use the Setup guide to obtain one", http.StatusBadRequest)
			return
		}
	}
	for name, def := range defs.PlaylistDefs {
		if enabled[name] {
			updates[def.EnvPrefix+"_SCHEDULE"] = def.DefaultSchedule
			updates[def.EnvPrefix+"_FLAGS"] = def.DefaultFlags
		} else {
			updates[def.EnvPrefix+"_SCHEDULE"] = ""
			updates[def.EnvPrefix+"_FLAGS"] = ""
		}
	}

	if err := s.UpdateEnvKeysAt(s.envPath(r), updates, web.SampleEnv); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}


	w.WriteHeader(http.StatusOK)
}

// handleWizardStep2 saves media system configuration.
func (s *Settings) HandleWizardStep2(w http.ResponseWriter, r *http.Request) {
	var body struct {
		System              string `json:"system"`
		AuthMethod          string `json:"auth_method"`
		AdminAuthMethod     string `json:"admin_auth_method"`
		AdminCredentials    bool   `json:"admin_credentials"`
		URL                 string `json:"url"`
		APIKey              string `json:"api_key"`
		LibraryName         string `json:"library_name"`
		Username            string `json:"username"`
		Password            string `json:"password"`
		PlaylistDir         string `json:"playlist_dir"`
		Sleep               string `json:"sleep"`
		AdminAPIKey         string `json:"admin_api_key"`
		AdminSystemUsername string `json:"admin_system_username"`
		AdminSystemPassword string `json:"admin_system_password"`

		PublicPlaylist bool `json:"public_playlist"`
	}

	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	if body.System != "" {
		allowedSystems := map[string]bool{"jellyfin": true, "emby": true, "plex": true, "subsonic": true, "mpd": true}
		if !allowedSystems[body.System] {
			http.Error(w, "unsupported media system", http.StatusBadRequest)
			return
		}
		current := map[string]string{}
		if data, err := os.ReadFile(s.envPath(r)); err == nil { current = s.ParseEnvText(string(data)) }
		if body.System != "mpd" && strings.TrimSpace(body.URL) == "" {
			http.Error(w, "media server URL is required", http.StatusBadRequest)
			return
		}
		if (body.System == "emby" || body.System == "plex") && body.AuthMethod != "apikey" && body.AuthMethod != "password" {
			http.Error(w, "choose a supported media server authentication method", http.StatusBadRequest)
			return
		}
		if body.AdminCredentials && body.AdminAuthMethod != "apikey" && body.AdminAuthMethod != "password" {
			http.Error(w, "choose a supported administrator authentication method", http.StatusBadRequest)
			return
		}
		switch body.System {
		case "jellyfin":
			if strings.TrimSpace(body.Username) == "" || (strings.TrimSpace(body.APIKey) == "" && current["API_KEY"] == "") {
				http.Error(w, "Jellyfin requires a username and API key", http.StatusBadRequest); return
			}
		case "emby", "plex":
			if body.AuthMethod == "apikey" {
				if strings.TrimSpace(body.APIKey) == "" && current["API_KEY"] == "" { http.Error(w, "media server API key is required", http.StatusBadRequest); return }
			} else if strings.TrimSpace(body.Username) == "" || (strings.TrimSpace(body.Password) == "" && current["SYSTEM_PASSWORD"] == "") {
				http.Error(w, "media server username and password are required", http.StatusBadRequest); return
			}
		case "subsonic":
			if strings.TrimSpace(body.Username) == "" || (strings.TrimSpace(body.Password) == "" && current["SYSTEM_PASSWORD"] == "") {
				http.Error(w, "Navidrome / Subsonic username and password are required", http.StatusBadRequest); return
			}
		}
		if body.AdminCredentials {
			if body.AdminAuthMethod == "apikey" {
				if strings.TrimSpace(body.AdminAPIKey) == "" && current["ADMIN_API_KEY"] == "" { http.Error(w, "administrator API key is required", http.StatusBadRequest); return }
			} else if strings.TrimSpace(body.AdminSystemUsername) == "" || (strings.TrimSpace(body.AdminSystemPassword) == "" && current["ADMIN_SYSTEM_PASSWORD"] == "") {
				http.Error(w, "administrator username and password are required", http.StatusBadRequest); return
			}
		}
	}

	if tenant.IsRequestScoped(r.Context()) {
		if env, err := tenant.FromContext(r.Context()); err == nil {
			body.PlaylistDir = ""
			if body.System == "mpd" {
				body.PlaylistDir = filepath.Join(env.MusicRoot, "curated")
			}
		}
	}
	if tenant.IsRequestScoped(r.Context()) && body.PlaylistDir != "" {
		if err := s.validateTenantPath(r, body.PlaylistDir); err != nil {
			http.Error(w, "playlist directory must be inside your allocated music library", http.StatusBadRequest)
			return
		}
	}

	publicPlaylist := ""
	if body.PublicPlaylist {
		publicPlaylist = "true"
	}
	updates := map[string]string{
		"EXPLO_SYSTEM":          body.System,
		"SYSTEM_URL":            body.URL,
		"LIBRARY_NAME":          body.LibraryName,
		"SYSTEM_USERNAME":       body.Username,
		"PLAYLIST_DIR":          body.PlaylistDir,
		"SLEEP":                 body.Sleep,
		"PUBLIC_PLAYLIST":          publicPlaylist,
		"SYSTEM_AUTH_METHOD":       body.AuthMethod,
		"ADMIN_SYSTEM_AUTH_METHOD": body.AdminAuthMethod,
	}
	for key, value := range map[string]string{
		"API_KEY":        body.APIKey,
		"SYSTEM_PASSWORD": body.Password,
	} {
		if strings.TrimSpace(value) != "" {
			updates[key] = value
		}
	}
	if body.AdminCredentials {
		updates["ADMIN_SYSTEM_USERNAME"] = body.AdminSystemUsername
		for key, value := range map[string]string{
			"ADMIN_SYSTEM_PASSWORD": body.AdminSystemPassword,
			"ADMIN_API_KEY":         body.AdminAPIKey,
		} {
			if strings.TrimSpace(value) != "" {
				updates[key] = value
			}
		}
	} else {
		// Unchecking optional administrator credentials must actually disable
		// them rather than leaving previously saved secrets active.
		updates["ADMIN_SYSTEM_USERNAME"] = ""
		updates["ADMIN_SYSTEM_PASSWORD"] = ""
		updates["ADMIN_API_KEY"] = ""
	}

	if err := s.UpdateEnvKeysAt(s.envPath(r), updates, web.SampleEnv); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleWizardStep3 saves downloader configuration.
func (s *Settings) HandleWizardStep3(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DownloadDir      string   `json:"download_dir"`
		DownloadServices []string `json:"download_services"`
		YoutubeAPIKey    string   `json:"youtube_api_key"`
		TrackExtension   string   `json:"track_extension"` // yt-dlp
		FilterList       string   `json:"filter_list"`
		SlskdURL         string   `json:"slskd_url"`
		SlskdAPIKey      string   `json:"slskd_api_key"`
		LidarrURL        string   `json:"lidarr_url"`
		LidarrAPIKey     string   `json:"lidarr_api_key"`
		LidarrRootFolder string   `json:"lidarr_root_folder"`
		Extensions       string   `json:"extensions"` // slskd
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	
	if tenant.IsRequestScoped(r.Context()) {
		env, err := tenant.FromContext(r.Context())
		if err != nil {
			http.Error(w, "tenant context unavailable", http.StatusServiceUnavailable)
			return
		}
		// The downloader adds non-curated/Artist/Album to this root itself.
		// Persisting the category directory here would duplicate non-curated/.
		body.DownloadDir = env.MusicRoot
		if err := s.validateTenantPath(r, body.DownloadDir); err != nil {
			http.Error(w, "download directory must be inside your allocated music library", http.StatusBadRequest)
			return
		}
	}
	allowedServices := map[string]bool{"youtube": true, "slskd": true, "lidarr": true}
	seenServices := make(map[string]bool, len(body.DownloadServices))
	for _, service := range body.DownloadServices {
		if !allowedServices[service] || seenServices[service] {
			http.Error(w, "unsupported or duplicate download service", http.StatusBadRequest)
			return
		}
		seenServices[service] = true
	}
	if tenant.IsRequestScoped(r.Context()) && len(body.DownloadServices) > 0 {
		current := map[string]string{}
		if data, err := os.ReadFile(s.envPath(r)); err == nil { current = s.ParseEnvText(string(data)) }
		services := make(map[string]bool, len(body.DownloadServices))
		for _, service := range body.DownloadServices { services[service] = true }
		if services["youtube"] && strings.TrimSpace(body.YoutubeAPIKey) == "" && current["YOUTUBE_API_KEY"] == "" {
			env, _ := tenant.FromContext(r.Context())
			authPath, pathErr := tenant.ResolveWithinRoot(env.DataRoot, filepath.Join("config", "browser.json"))
			info, statErr := os.Lstat(authPath)
			if pathErr != nil || statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
				http.Error(w, "YouTube needs either a YouTube Data API key or a saved YouTube Music browser connection", http.StatusBadRequest)
				return
			}
		}
		if services["slskd"] && (strings.TrimSpace(body.SlskdURL) == "" || (strings.TrimSpace(body.SlskdAPIKey) == "" && current["SLSKD_API_KEY"] == "")) {
			http.Error(w, "Slskd requires its URL and API key", http.StatusBadRequest); return
		}
		if services["lidarr"] && (strings.TrimSpace(body.LidarrURL) == "" || (strings.TrimSpace(body.LidarrAPIKey) == "" && current["LIDARR_API_KEY"] == "")) {
			http.Error(w, "Lidarr requires its URL and API key", http.StatusBadRequest); return
		}
	}
	joined := strings.Join(body.DownloadServices, ",")

	updates := map[string]string{
		"DOWNLOAD_DIR":             body.DownloadDir,
		"DOWNLOAD_SERVICES":        joined,
		"TRACK_EXTENSION":          body.TrackExtension, // yt-dlp
		"FILTER_LIST":              body.FilterList,
		"SLSKD_URL":                body.SlskdURL,
		"LIDARR_URL":               body.LidarrURL,
		"LIDARR_ROOT_FOLDER":       body.LidarrRootFolder,
		"EXTENSIONS":               body.Extensions, // slskd
		"WIZARD_COMPLETE":          "true",
	}
	for key, value := range map[string]string{
		"YOUTUBE_API_KEY": body.YoutubeAPIKey,
		"SLSKD_API_KEY": body.SlskdAPIKey,
		"LIDARR_API_KEY": body.LidarrAPIKey,
	} {
		if strings.TrimSpace(value) != "" { updates[key] = value }
	}

	if err := s.UpdateEnvKeysAt(s.envPath(r), updates, web.SampleEnv); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleSetupStatus returns {"wizard_complete": bool} for first time setups. Public — no auth required.
func (s *Settings) HandleSetupStatus(w http.ResponseWriter, r *http.Request) {
	wizardComplete := false
	if data, err := os.ReadFile(s.envPath(r)); err == nil {
		wizardComplete = s.ParseEnvText(string(data))["WIZARD_COMPLETE"] == "true"
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]bool{"wizard_complete": wizardComplete}); err != nil {
		slog.Error("failed encoding setup status", "err", err.Error())
	}
}



// validateTenantPath confines user-configured filesystem paths to the
// authenticated tenant's music root and rejects symlink escapes.
func (s *Settings) validateTenantPath(r *http.Request, requested string) error {
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		return err
	}
	if !filepath.IsAbs(requested) {
		return fmt.Errorf("path must be absolute")
	}
	root, err := filepath.Abs(env.MusicRoot)
	if err != nil {
		return err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil || resolvedRoot != root {
		return fmt.Errorf("music root is not a canonical directory")
	}
	candidate, err := filepath.Abs(filepath.Clean(requested))
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(root, candidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escapes tenant music root")
	}
	if relative == "." {
		return nil
	}
	_, err = tenant.ResolveWithinRoot(root, relative)
	return err
}


func replaceEnvValue(source, key, value string) string {
	lines := strings.Split(source, "\n")
	found := false
	for i, line := range lines {
		name, _, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && normalizedEnvKey(name) == key {
			lines[i] = key + "=" + formatEnvValue(value)
			found = true
		}
	}
	if !found {
		lines = append(lines, key+"="+formatEnvValue(value))
	}
	return strings.Join(lines, "\n")
}


// validateTenantStoragePath confines personal credentials and staging paths to
// either the tenant's private data tree or its allocated music directory.
func (s *Settings) validateTenantStoragePath(r *http.Request, requested string) error {
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		return err
	}
	if !filepath.IsAbs(requested) {
		return fmt.Errorf("path must be absolute")
	}
	for _, rootPath := range []string{env.DataRoot, env.MusicRoot} {
		root, err := filepath.Abs(rootPath)
		if err != nil {
			continue
		}
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil || resolvedRoot != root {
			continue
		}
		candidate, err := filepath.Abs(filepath.Clean(requested))
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, candidate)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			continue
		}
		if relative == "." {
			return nil
		}
		if _, err := tenant.ResolveWithinRoot(root, relative); err == nil {
			return nil
		}
	}
	return fmt.Errorf("path is outside tenant storage roots")
}


// HandleSaveYouTubeMusicAuth accepts browser request headers and converts them
// server-side into a tenant-private ytmusicapi browser.json file. Raw headers
// are never written to logs, returned to the client, or passed as process args.
func (s *Settings) HandleSaveYouTubeMusicAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		http.Error(w, "tenant context unavailable", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Headers string `json:"headers"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body); err != nil {
		http.Error(w, "invalid request; paste the copied request headers and try again", http.StatusBadRequest)
		return
	}
	headers := strings.TrimSpace(body.Headers)
	lowerHeaders := strings.ToLower(headers)
	if headers == "" || !strings.Contains(lowerHeaders, "authorization:") || !strings.Contains(lowerHeaders, "cookie:") {
		http.Error(w, "the copied headers must include both authorization and cookie", http.StatusBadRequest)
		return
	}

	authPath, err := tenant.ResolveWithinRoot(env.DataRoot, filepath.Join("config", "browser.json"))
	if err != nil {
		http.Error(w, "private authentication storage is unavailable", http.StatusServiceUnavailable)
		return
	}
	configDir := filepath.Dir(authPath)
	if err := os.MkdirAll(configDir, 0700); err != nil {
		http.Error(w, "could not prepare private authentication storage", http.StatusInternalServerError)
		return
	}
	if err := os.Chmod(configDir, 0700); err != nil {
		http.Error(w, "could not secure private authentication storage", http.StatusInternalServerError)
		return
	}
	info, err := os.Lstat(configDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		http.Error(w, "private authentication storage is unsafe", http.StatusServiceUnavailable)
		return
	}

	tempFile, err := os.CreateTemp(configDir, ".browser-auth-*.json")
	if err != nil {
		http.Error(w, "could not prepare private authentication storage", http.StatusInternalServerError)
		return
	}
	tempPath := tempFile.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := tempFile.Chmod(0600); err != nil {
		_ = tempFile.Close()
		http.Error(w, "could not secure temporary authentication storage", http.StatusInternalServerError)
		return
	}
	if err := tempFile.Close(); err != nil {
		http.Error(w, "could not prepare private authentication storage", http.StatusInternalServerError)
		return
	}

	const setupScript = "import sys; from ytmusicapi import setup; setup(filepath=sys.argv[1], headers_raw=sys.stdin.read())"
	cmd := exec.CommandContext(r.Context(), "python3", "-c", setupScript, tempPath)
	var helperEnv []string
	for _, key := range []string{"PATH", "HOME", "USER", "LANG", "LC_ALL", "SSL_CERT_FILE", "SSL_CERT_DIR", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY"} {
		if value, ok := os.LookupEnv(key); ok { helperEnv = append(helperEnv, key+"="+value) }
	}
	cmd.Env = helperEnv
	cmd.Stdin = strings.NewReader(headers)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		http.Error(w, "YouTube Music could not validate these headers. Re-copy the POST /browse request headers and try again.", http.StatusUnprocessableEntity)
		return
	}
	authInfo, err := os.Lstat(tempPath)
	if err != nil || !authInfo.Mode().IsRegular() || authInfo.Mode()&os.ModeSymlink != 0 || authInfo.Size() == 0 {
		http.Error(w, "YouTube Music authentication setup did not create a valid private file", http.StatusUnprocessableEntity)
		return
	}
	if err := os.Chmod(tempPath, 0600); err != nil {
		http.Error(w, "could not secure the YouTube Music authentication file", http.StatusInternalServerError)
		return
	}
	if err := os.Rename(tempPath, authPath); err != nil {
		http.Error(w, "could not save the private YouTube Music authentication file", http.StatusInternalServerError)
		return
	}
	if err := s.UpdateEnvKeysAt(s.envPath(r), map[string]string{"YTMUSIC_AUTH_FILE": authPath}, web.SampleEnv); err != nil {
		http.Error(w, "authentication was created but could not be linked to this account; contact the administrator", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"configured": true})
}
