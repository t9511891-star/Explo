package backend

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"explo/src/web/backend/app"
	"explo/src/web/backend/catalog"
	"explo/src/web/backend/defs"
	"explo/src/web/backend/playlist"
	"explo/src/web/backend/run"
	"explo/src/web/backend/settings"
	"explo/src/web/backend/tenant"

	"github.com/go-co-op/gocron/v2"
)

// tenantConfig derives application paths exclusively from the authenticated
// tenant context. The browser never supplies a data root or config path.
func (s *Server) tenantConfig(r *http.Request) (app.Config, error) {
	if s.persistentAuth == nil {
		return app.Config{
			WebEnvPath: s.cfg.WebEnvPath,
			WebDataDir: s.cfg.WebDataDir,
			ExploPath:  s.cfg.ExploPath,
			ServerEnvPath: s.cfg.WebEnvPath,
		}, nil
	}
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		return app.Config{}, err
	}
	return app.Config{
		WebEnvPath: filepath.Join(env.DataRoot, "config", ".env"),
		WebDataDir: env.DataRoot,
		MusicRoot:  env.MusicRoot,
		ExploPath:  s.cfg.ExploPath,
		ServerEnvPath: s.cfg.WebEnvPath,
	}, nil
}

// catalogHandler binds music-library operations to the authenticated tenant.
func (s *Server) catalogHandler(handler func(*catalog.Manager, tenant.Environment) http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		env, err := tenant.FromContext(r.Context())
		if err != nil {
			http.Error(w, "tenant catalogue unavailable", http.StatusServiceUnavailable)
			return
		}
		if s.catalogManager == nil {
			http.Error(w, "music catalogue is unavailable", http.StatusServiceUnavailable)
			return
		}
		if !s.catalogManager.IsRunning(env.UserID) {
			if err := s.catalogManager.RecoverInterruptedReindex(env); err != nil {
				slog.Error("interrupted tenant catalogue reindex recovery failed", "user_id", env.UserID, "database", env.DatabaseName, "err", err)
				http.Error(w, "catalogue recovery is required before this operation can continue", http.StatusServiceUnavailable)
				return
			}
		}
		if r.Method != http.MethodGet && s.catalogManager.IsRunning(env.UserID) {
			http.Error(w, "music catalogue maintenance is in progress; retry after it completes", http.StatusConflict)
			return
		}
		handler(s.catalogManager, env)(w, r)
	}
}

// playlistHandler creates a request-bound playlist service. Its caches,
// artwork, metadata and settings therefore stay beneath the authenticated
// user's data root.
func (s *Server) playlistHandler(handler func(*playlist.Playlist) http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.persistentAuth == nil {
			handler(s.customPlaylist)(w, r)
			return
		}
		cfg, err := s.tenantConfig(r)
		if err != nil {
			http.Error(w, "tenant configuration unavailable", http.StatusServiceUnavailable)
			return
		}
		service := playlist.NewPlaylist(cfg, settings.NewSettings(cfg))
		handler(service)(w, r)
	}
}

// manualRunFor returns a distinct run controller for every tenant. A user's
// run state, cancellation handle, logs and SSE subscribers are never shared.
func (s *Server) manualRunFor(r *http.Request) (*run.ManualRun, error) {
	if s.persistentAuth == nil {
		return s.manualRun, nil
	}
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		return nil, err
	}
	return s.manualRunForTenant(env), nil
}

func (s *Server) manualRunForTenant(env tenant.Environment) *run.ManualRun {
	s.tenantRunMu.Lock()
	defer s.tenantRunMu.Unlock()
	if s.tenantRuns == nil {
		s.tenantRuns = make(map[string]*run.ManualRun)
	}
	if current := s.tenantRuns[env.UserID]; current != nil {
		return current
	}
	cfg := app.Config{
		WebEnvPath: filepath.Join(env.DataRoot, "config", ".env"),
		WebDataDir: env.DataRoot,
		MusicRoot:  env.MusicRoot,
		ExploPath:  s.cfg.ExploPath,
		ServerEnvPath: s.cfg.WebEnvPath,
	}
	controller := run.NewManualRun(cfg)
	s.tenantRuns[env.UserID] = controller
	return controller
}

func (s *Server) runHandler(handler func(*run.ManualRun) http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		controller, err := s.manualRunFor(r)
		if err != nil {
			http.Error(w, "tenant run environment unavailable", http.StatusServiceUnavailable)
			return
		}
		if s.persistentAuth != nil && r.Method == http.MethodPost &&
			(r.URL.Path == "/api/ui/run" || r.URL.Path == "/api/ui/run/selected" || r.URL.Path == "/api/ui/run/search") {
			// Serialize the final enabled-account check and process start with
			// administrator deactivation. If deactivation commits first, no new
			// process can start; if this request wins, stopTenant waits and then
			// cancels the process before returning.
			env, envErr := tenant.FromContext(r.Context())
			if envErr != nil {
				http.Error(w, "tenant run environment unavailable", http.StatusServiceUnavailable)
				return
			}
			s.tenantJobsMu.Lock()
			defer s.tenantJobsMu.Unlock()
			if s.shuttingDown {
				http.Error(w, "server is shutting down", http.StatusServiceUnavailable)
				return
			}
			var enabled bool
			if err := s.controlDB.QueryRowContext(r.Context(), "SELECT enabled FROM users WHERE id = ?", env.UserID).Scan(&enabled); err != nil || !enabled {
				http.Error(w, "account is disabled", http.StatusForbidden)
				return
			}
			controller = s.manualRunForTenant(env)
		}
		handler(controller)(w, r)
	}
}

// startScheduledTenantRun uses the same lifecycle lock as account
// deactivation, preventing a scheduled process from starting after the
// administrator has disabled its account.
func (s *Server) startScheduledTenantRun(userID string, controller *run.ManualRun, playlistID string, replacePlaylist bool) error {
	if s.persistentAuth == nil {
		return controller.StartScheduled(playlistID, replacePlaylist)
	}
	s.tenantJobsMu.Lock()
	defer s.tenantJobsMu.Unlock()
	if s.shuttingDown {
		return errors.New("server is shutting down")
	}
	var enabled bool
	if err := s.controlDB.QueryRowContext(context.Background(), "SELECT enabled FROM users WHERE id = ?", userID).Scan(&enabled); err != nil {
		return err
	}
	if !enabled {
		return errors.New("tenant account is disabled")
	}
	return controller.StartScheduled(playlistID, replacePlaylist)
}

// handleTenantCover serves artwork only from the current user's cover cache.
// It rejects path components, symlinks and non-regular files.
func (s *Server) handleTenantCover(w http.ResponseWriter, r *http.Request) {
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		http.Error(w, "tenant context unavailable", http.StatusServiceUnavailable)
		return
	}
	name := r.PathValue("name")
	if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		http.Error(w, "invalid cover name", http.StatusBadRequest)
		return
	}
	relative := filepath.Join("cache", "covers", name)
	path, err := tenant.ResolveWithinRoot(env.DataRoot, relative)
	if err != nil {
		http.Error(w, "cover not found", http.StatusNotFound)
		return
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, path)
}


// registerTenantJobsForUser adds scheduled maintenance for exactly one ready
// tenant. A single scheduler is shared, but every task closes over tenant-only
// paths and services. Repeated setup requests do not register duplicate jobs.
func (s *Server) registerTenantJobsForUser(ctx context.Context, userID string) error {
	if s.persistentAuth == nil || s.controlDB == nil || s.cronJobs == nil || s.cronJobs.Scheduler == nil || s.persistentAuth.TenantResolver == nil {
		return nil
	}
	s.tenantJobsMu.Lock()
	defer s.tenantJobsMu.Unlock()
	if s.shuttingDown {
		return nil
	}
	if s.tenantJobs == nil {
		s.tenantJobs = make(map[string]bool)
	}
	if s.tenantJobs[userID] {
		return nil
	}

	var username string
	if err := s.controlDB.QueryRowContext(ctx, "SELECT username FROM users WHERE id = ? AND enabled = 1 AND role = 'user'", userID).Scan(&username); err != nil {
		return err
	}
	env, state, err := s.persistentAuth.TenantResolver.Resolve(ctx, userID, username)
	if err != nil {
		return err
	}
	if state != "ready" {
		return nil
	}
	cfg := app.Config{
		WebEnvPath: filepath.Join(env.DataRoot, "config", ".env"),
		WebDataDir: env.DataRoot,
		MusicRoot:  env.MusicRoot,
		ExploPath:  s.cfg.ExploPath,
		ServerEnvPath: s.cfg.WebEnvPath,
	}
	if err := s.cronJobs.RegisterCoverCleanup("0 3 * * *", cfg.CoversDir(), s.cfg.CacheSizeMB<<20, tenantJobTag(userID)); err != nil {
		slog.Warn("tenant cover cleanup job was not registered", "user_id", userID, "err", err)
	}
	service := playlist.NewPlaylist(cfg, settings.NewSettings(cfg))
	service.JobTags = []string{tenantJobTag(userID)}
	service.IsActive = func() bool {
		checkCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var enabled bool
		if err := s.controlDB.QueryRowContext(checkCtx, "SELECT enabled FROM users WHERE id = ?", userID).Scan(&enabled); err != nil {
			return false
		}
		return enabled
	}
	controller := s.manualRunForTenant(env)

	// Standard playlist schedules come from this tenant's .env only. The
	// legacy Docker-wide cron is disabled in multi-user mode.
	envValues := map[string]string{}
	if data, readErr := os.ReadFile(cfg.WebEnvPath); readErr == nil {
		envValues = settings.NewSettings(cfg).ParseEnvText(string(data))
	} else if !os.IsNotExist(readErr) {
		slog.Warn("tenant playlist schedules could not be read", "user_id", userID, "err", readErr)
	}
	for playlistID, definition := range defs.PlaylistDefs {
		playlistID := playlistID
		schedule := strings.TrimSpace(envValues[definition.EnvPrefix+"_SCHEDULE"])
		if schedule == "" {
			continue
		}
		flags := envValues[definition.EnvPrefix+"_FLAGS"]
		if flags == "" {
			flags = definition.DefaultFlags
		}
		replacePlaylist := !strings.Contains(flags, "--replace-playlist=false")
		_, jobErr := s.cronJobs.Scheduler.NewJob(
			gocron.CronJob(schedule, false),
			gocron.NewTask(func() {
				if !service.IsActive() {
					return
				}
				if err := s.startScheduledTenantRun(userID, controller, playlistID, replacePlaylist); err != nil {
					slog.Warn("tenant scheduled playlist run could not start", "user_id", userID, "playlist", playlistID, "err", err)
				}
			}),
			gocron.WithTags(tenantJobTag(userID)),
		)
		if jobErr != nil {
			slog.Warn("tenant playlist schedule could not be registered", "user_id", userID, "playlist", playlistID, "err", jobErr)
		}
	}

	if err := service.RegisterCustomPlaylistRefresh(s.cronJobs, func(playlistID string, replacePlaylist bool) error {
		if !service.IsActive() {
			return nil
		}
		return s.startScheduledTenantRun(userID, controller, playlistID, replacePlaylist)
	}); err != nil {
		slog.Warn("tenant custom playlist refresh jobs were not fully registered", "user_id", userID, "err", err)
	}
	if s.setupHandler != nil && s.setupHandler.Service != nil && s.setupHandler.Service.Backups != nil {
		backups := s.setupHandler.Service.Backups
		_, err := s.cronJobs.Scheduler.NewJob(
			gocron.CronJob("0 2 * * *", false),
			gocron.NewTask(func() {
				if !service.IsActive() {
					return
				}
				backupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
				defer cancel()
				if err := backups.CreateAndVerifyInitialBackup(backupCtx, userID); err != nil {
					slog.Error("scheduled tenant database backup failed", "user_id", userID, "err", err)
				}
			}),
			gocron.WithTags(tenantJobTag(userID)),
		)
		if err != nil {
			slog.Warn("tenant database backup job could not be registered", "user_id", userID, "err", err)
		}
	}
	s.tenantJobs[userID] = true
	return nil
}

func tenantJobTag(userID string) string {
	return "tenant-" + userID
}

// refreshTenantJobsForUser replaces the jobs built from this user's latest
// configuration. Tags ensure no other tenant's scheduled work is affected.
func (s *Server) refreshTenantJobsForUser(ctx context.Context, userID string) error {
	if s.persistentAuth == nil || s.cronJobs == nil || s.cronJobs.Scheduler == nil {
		return nil
	}
	s.tenantJobsMu.Lock()
	if s.shuttingDown {
		s.tenantJobsMu.Unlock()
		return nil
	}
	s.cronJobs.Scheduler.RemoveByTags(tenantJobTag(userID))
	delete(s.tenantJobs, userID)
	s.tenantJobsMu.Unlock()
	return s.registerTenantJobsForUser(ctx, userID)
}

// registerReadyTenantJobs restores per-tenant scheduled maintenance after a
// server restart. Only enabled users with a completed allocation are loaded.
func (s *Server) registerReadyTenantJobs(ctx context.Context) error {
	if s.controlDB == nil {
		return nil
	}
	rows, err := s.controlDB.QueryContext(ctx, `
		SELECT t.user_id
		FROM tenant_allocations t
		INNER JOIN users u ON u.id = t.user_id
		WHERE t.provisioning_state = 'ready' AND u.enabled = 1 AND u.role = 'user'
		ORDER BY t.user_id
	`)
	if err != nil {
		return err
	}
	var userIDs []string
	for rows.Next() {
		var userID string
		if err := rows.Scan(&userID); err != nil {
			_ = rows.Close()
			return err
		}
		userIDs = append(userIDs, userID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for _, userID := range userIDs {
		if err := s.registerTenantJobsForUser(ctx, userID); err != nil {
			slog.Warn("tenant scheduled jobs could not be restored", "user_id", userID, "err", err)
		}
	}
	return nil
}


// stopTenant stops any active manual run when an administrator deactivates
// the account. Tenant files and databases are deliberately retained.
func (s *Server) stopTenant(userID string) {
	if s.catalogManager != nil {
		s.catalogManager.Stop(userID)
	}
	s.tenantJobsMu.Lock()
	if !s.shuttingDown && s.cronJobs != nil && s.cronJobs.Scheduler != nil {
		s.cronJobs.Scheduler.RemoveByTags(tenantJobTag(userID))
	}
	delete(s.tenantJobs, userID)
	s.tenantJobsMu.Unlock()

	s.tenantRunMu.Lock()
	controller := s.tenantRuns[userID]
	s.tenantRunMu.Unlock()
	if controller != nil {
		controller.Stop()
	}
	if s.persistentAuth != nil {
		if resolver, ok := s.persistentAuth.TenantResolver.(interface{ CloseTenant(string) error }); ok {
			if err := resolver.CloseTenant(userID); err != nil {
				slog.Warn("tenant database connections could not be closed after deactivation", "user_id", userID, "err", err)
			}
		}
	}
}
