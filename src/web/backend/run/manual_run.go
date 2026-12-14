package run

import (
	"fmt"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"context"
	"sync"
	"path/filepath"
	"sort"
	"strings"

	"explo/src/web/backend/tenant"

	"explo/src/web/backend/app"
)

// RunStatus is returned by GET /api/run/status.
type RunStatus struct {
	Running  bool `json:"running"`
	ExitCode *int `json:"exit_code,omitempty"`
}

type manualRunState struct {
	mu          sync.Mutex
	running     bool
	cancel      context.CancelFunc
	exitCode    *int
	logs        []string
	subscribers map[chan runEvent]struct{}
}

// runEvent is an SSE event sent to connected browser clients.
type runEvent struct {
	typ  string
	data string
}

type ManualRun struct {
	cfg app.Config
	state manualRunState
}

var errRunAlreadyStarted = errors.New("run already in progress")

func NewManualRun(cfg app.Config) *ManualRun {
	return &ManualRun{
		cfg: cfg,
		state: newManualRunState(),
	}
}

 
// StartScheduled runs one of the known playlist jobs using this tenant's
// private configuration and run controller.
func (mr *ManualRun) StartScheduled(playlist string, replacePlaylist bool) error {
	if !isValidSelectedPlaylistID(playlist) {
		return errors.New("invalid scheduled playlist")
	}
	return mr.startRun(buildArgs(playlist, "", mr.cfg.WebEnvPath, replacePlaylist))
}

func newManualRunState() manualRunState {
	return manualRunState{subscribers: make(map[chan runEvent]struct{})}
}

// Stop cancels the active run for this controller without affecting any
// other tenant's process or event stream.
func (mr *ManualRun) Stop() {
	mr.state.mu.Lock()
	cancel := mr.state.cancel
	mr.state.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func buildRunEnv(cfg app.Config) []string {
	var env []string
	if cfg.MusicRoot == "" {
		// Preserve legacy single-user behavior.
		env = make([]string, 0, len(os.Environ()))
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "WEB_UI=") {
				env = append(env, entry)
			}
		}
	} else {
		// In tenant mode do not inherit the web server's environment: it may
		// contain another user's credentials or global filesystem paths.
		env = make([]string, 0, 20)
		for _, key := range []string{"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY"} {
			if value, ok := os.LookupEnv(key); ok {
				env = append(env, key+"="+value)
			}
		}
		// Only the explicitly approved server-wide media administrator credentials
		// cross into tenant child processes. All other server secrets remain isolated.
		if system, _ := readEnvValue(cfg.WebEnvPath, "EXPLO_SYSTEM"); system == "subsonic" && cfg.ServerEnvPath != "" {
			for _, key := range []string{"ADMIN_SYSTEM_USERNAME", "ADMIN_SYSTEM_PASSWORD"} {
				if value, ok := readEnvValue(cfg.ServerEnvPath, key); ok {
					env = append(env, key+"="+value)
				}
			}
		}
		env = append(env,
			"WEB_DATA_PATH="+cfg.WebDataDir,
			"WEB_ENV_PATH="+cfg.WebEnvPath,
			"EXPLO_TENANT_MODE=true",
			"EXPLO_MUSIC_ROOT="+cfg.MusicRoot,
		)
		defaults := []struct {
			key   string
			path  string
			roots []string
		}{
			{"DOWNLOAD_DIR", cfg.MusicRoot, []string{cfg.MusicRoot}},
			{"PLAYLIST_DIR", cfg.MusicRoot, []string{cfg.MusicRoot}},
			{"YTMUSIC_AUTH_FILE", filepath.Join(cfg.WebDataDir, "config", "browser.json"), []string{cfg.WebDataDir}},
			{"COOKIES_PATH", filepath.Join(cfg.WebDataDir, "config", "cookies.txt"), []string{cfg.WebDataDir}},
			{"SLSKD_DIR", filepath.Join(cfg.WebDataDir, "tmp", "slskd"), []string{cfg.WebDataDir}},
			{"LIDARR_DIR", filepath.Join(cfg.WebDataDir, "tmp", "lidarr"), []string{cfg.WebDataDir}},
		}
		for _, item := range defaults {
			// Tenant download destinations are always rooted at the allocated
			// music directory. buildManagedTrackPath adds non-curated/ itself.
			if item.key == "DOWNLOAD_DIR" {
				env = append(env, item.key+"="+item.path)
				continue
			}
			value, exists := readEnvValue(cfg.WebEnvPath, item.key)
			valid := false
			if exists {
				for _, root := range item.roots {
					if tenantPathWithin(root, value) {
						valid = true
						break
					}
				}
			}
			if !valid {
				env = append(env, item.key+"="+item.path)
			}
		}
	}
	return env
}

func (mr *ManualRun) startRun(args []string) error {
	return mr.startRunWithEnv(args, nil)
}

func (mr *ManualRun) startRunWithEnv(args []string, overrides map[string]string) error {
	return mr.startExternalCommand(mr.cfg.ExploPath, args, overrides)
}

func (mr *ManualRun) startExternalCommand(program string, args []string, overrides map[string]string) error {
	if strings.TrimSpace(program) == "" {
		return errors.New("external command is not configured")
	}
	if mr.cfg.MusicRoot != "" {
		if !tenantPathWithin(mr.cfg.MusicRoot, mr.cfg.MusicRoot) {
			return errors.New("tenant music root is no longer a safe canonical directory")
		}
		if !tenantPathWithin(mr.cfg.WebDataDir, mr.cfg.WebDataDir) {
			return errors.New("tenant data root is no longer a safe canonical directory")
		}
		if !tenantPathWithin(mr.cfg.WebDataDir, mr.cfg.WebEnvPath) {
			return errors.New("tenant configuration file is outside the private data root")
		}
		relative, err := filepath.Rel(mr.cfg.MusicRoot, mr.cfg.WebDataDir)
		if err != nil || relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))) {
			return errors.New("tenant music and data roots must not overlap")
		}
		relative, err = filepath.Rel(mr.cfg.WebDataDir, mr.cfg.MusicRoot)
		if err != nil || relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))) {
			return errors.New("tenant music and data roots must not overlap")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = mergeEnvironment(buildRunEnv(mr.cfg), overrides)

	pr, pw, err := os.Pipe()
	if err != nil {
		cancel()
		return fmt.Errorf("failed to create pipe: %w", err)
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	lf, err := mr.openRunLog()
	if err != nil {
		slog.Warn("failed to open run log", "err", err.Error())
	}

	mr.state.mu.Lock()
	if mr.state.running {
		mr.state.mu.Unlock()
		cancel()
		if err := pr.Close(); err != nil {
			slog.Warn("failed to close file reader", "err", err.Error())
		}

		if err := pw.Close(); err != nil {
			slog.Warn("failed to close file writer", "err", err.Error())
		}
		if lf != nil {
			if err := pw.Close(); err != nil {
				slog.Warn("failed to close file writer", "err", err.Error())
			}
		}
		return errRunAlreadyStarted
	}
	mr.state.running = true
	mr.state.cancel = cancel
	mr.state.exitCode = nil
	mr.state.logs = nil
	mr.state.mu.Unlock()

	if err := cmd.Start(); err != nil {
		mr.finishRun(1)
		cancel()
		if err := pr.Close(); err != nil {
			slog.Warn("failed to close file reader", "err", err.Error())
		}

		if err := pw.Close(); err != nil {
			slog.Warn("failed to close file writer", "err", err.Error())
		}
		if lf != nil {
			if err := lf.Close(); err != nil {
				slog.Warn("failed to close run log", "err", err.Error())
			}
		}
		return fmt.Errorf("failed to start %s: %w", filepath.Base(program), err)
	}

	// Close write end in parent so reader gets EOF when child exits.
	if err := pw.Close(); err != nil {
		slog.Warn("failed to close file writer", "err", err.Error())
	}

	go mr.collectRunOutput(cmd, pr, lf)
	return nil
}


func mergeEnvironment(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return base
	}
	filtered := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, replace := overrides[key]; replace {
				continue
			}
		}
		filtered = append(filtered, entry)
	}
	keys := make([]string, 0, len(overrides))
	for key := range overrides {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		filtered = append(filtered, key+"="+overrides[key])
	}
	return filtered
}

func (mr *ManualRun) currentRunStatus() RunStatus {
	mr.state.mu.Lock()
	defer mr.state.mu.Unlock()

	var exitCode *int
	if mr.state.exitCode != nil {
		code := *mr.state.exitCode
		exitCode = &code
	}
	return RunStatus{Running: mr.state.running, ExitCode: exitCode}
}

func (mr *ManualRun) finishRun(code int) {
	done := runEvent{typ: "done", data: fmt.Sprintf("%d", code)}

	mr.state.mu.Lock()
	mr.state.running = false
	mr.state.cancel = nil
	mr.state.exitCode = &code
	subscribers := make([]chan runEvent, 0, len(mr.state.subscribers))
	for ch := range mr.state.subscribers {
		subscribers = append(subscribers, ch)
		delete(mr.state.subscribers, ch)
	}
	mr.state.mu.Unlock()

	for _, ch := range subscribers {
		select {
		case ch <- done:
		default:
		}
		close(ch)
	}
}

// helper to build flag arguments
func buildArgs(playlist, downloadMode, WebEnvPath string, replacePlaylist bool) []string {
	args := []string{"--config", WebEnvPath}
	if playlist != "" {
		args = append(args, "--playlist", playlist)
	}
	if downloadMode != "" {
		args = append(args, "--download-mode", downloadMode)
	}
	if !replacePlaylist {
		args = append(args, "--replace-playlist=false")
	}
	return args
}

func readEnvValue(path, key string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(name) == key {
			value = strings.Trim(strings.TrimSpace(value), "\"'")
			return value, value != ""
		}
	}
	return "", false
}

func tenantPathWithin(root, candidate string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(candidate) {
		return false
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	resolvedRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil || resolvedRoot != rootAbs {
		return false
	}
	candidateAbs, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(rootAbs, candidateAbs)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false
	}
	if relative == "." {
		return true
	}
	_, err = tenant.ResolveWithinRoot(rootAbs, relative)
	return err == nil
}
