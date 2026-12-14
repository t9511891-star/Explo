package backend

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"explo/src/config"
	"explo/src/web"
	"explo/src/web/backend/app"
	"explo/src/web/backend/catalog"
	"explo/src/web/backend/run"
	"explo/src/web/backend/playlist"
	"explo/src/web/backend/jobs"
	"explo/src/web/backend/settings"
	"explo/src/web/backend/auth"
	"explo/src/web/backend/control"
	"explo/src/web/backend/setup"
	"explo/src/web/backend/tenant"
	mysql "github.com/go-sql-driver/mysql"
)

// ConfigResponse is returned by GET /api/config.
type ConfigResponse struct {
	Values  map[string]string `json:"values"`
	Sources map[string]string `json:"sources"` // "env" | "file"
}

type Server struct {
	cfg            config.ServerConfig
	mux            *http.ServeMux
	server         *http.Server
	authStore      *auth.AuthStore
	settings       *settings.Settings
	cronJobs       *jobs.Jobs
	manualRun      *run.ManualRun
	customPlaylist *playlist.Playlist
	catalogManager *catalog.Manager
	controlDB *sql.DB
	persistentAuth *auth.PersistentAuth
	startupErr error
	setupHandler *setup.HTTPHandler
	adminDB *sql.DB
	tenantRunMu sync.Mutex
	tenantRuns map[string]*run.ManualRun
	tenantJobsMu sync.Mutex
	tenantJobs map[string]bool
	stopJobsOnce sync.Once
	stopRunsOnce sync.Once
	shuttingDown bool
	cleanupOnce sync.Once
}

func NewServer(cfg config.ServerConfig) *Server {
	sessionManager := auth.NewSessionManager(
		auth.NewInMemorySessionStore(),
		1*time.Hour,
		7*(24*time.Hour),
		"session",
	)

	authStore := auth.NewAuthStore(
		cfg.Username,
		cfg.Password,
		sessionManager,
	)
	webCfg := app.Config{
		WebEnvPath: cfg.WebEnvPath,
		WebDataDir: cfg.WebDataDir,
		ExploPath: cfg.ExploPath,
		TenantMode: cfg.TenantMode,
	}

	settings := settings.NewSettings(webCfg)

	cronJobs := jobs.NewJobs()
	manualRun := run.NewManualRun(webCfg)
	playlist := playlist.NewPlaylist(webCfg, settings)

	mux := http.NewServeMux()
	s := &Server{
		cfg: cfg,
		mux: mux,
		server: &http.Server{
			Addr:    cfg.Port,
			Handler: mux,
		},
		authStore:      authStore,
		settings:       settings,
		cronJobs:       cronJobs,
		manualRun:      manualRun,
		customPlaylist: playlist,
		catalogManager: catalog.NewManager(),
	}

	if cfg.ControlDBDSN != "" {
		db, err := control.Open(context.Background(), cfg.ControlDBDSN)
		if err != nil {
			s.startupErr = err
			s.server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "control-plane database unavailable", http.StatusServiceUnavailable)
			})
		} else {
			s.controlDB = db
			s.persistentAuth = &auth.PersistentAuth{
				Accounts: auth.SQLAccountStore{DB: db},
				Sessions: auth.SQLSessionRepository{DB: db},
				LoginRateLimiter: auth.NewFixedWindowRateLimiter(5, 15*time.Minute),
			}
			if cfg.ProvisionerDSN != "" && cfg.TenantMasterKey != "" && cfg.StorageRoot != "" {
				if adminDB, adminErr := control.OpenProvisioner(context.Background(), cfg.ProvisionerDSN); adminErr == nil {
					if masterKey, keyErr := base64.StdEncoding.DecodeString(cfg.TenantMasterKey); keyErr == nil && len(masterKey) == 32 {
						s.persistentAuth.TenantResolver = &tenant.Resolver{ControlDB: db, MasterKey: masterKey}
						if parsed, parseErr := mysql.ParseDSN(cfg.ProvisionerDSN); parseErr == nil {
							host, port, splitErr := net.SplitHostPort(parsed.Addr)
							if splitErr == nil {
								provisioner := &setup.MariaDBProvisioner{AdminDB:adminDB, ControlDB:db, MasterKey:masterKey, Host:host, Port:port, TLSConfig:parsed.TLSConfig}
								retentionDays := cfg.BackupRetentionDays
								if retentionDays < 1 { retentionDays = 30 }
								if retentionDays > 3650 { retentionDays = 3650 }
								backup := &setup.MariaDBBackupVerifier{ControlDB:db, AdminDB:adminDB, Provisioner:provisioner, AdminUsername:parsed.User, AdminPassword:parsed.Passwd, AdminHost:host, AdminPort:port, UseTLS: parsed.TLSConfig != "" && parsed.TLSConfig != "false", RetentionDays: retentionDays}
								allowedRoots := strings.Split(cfg.AllowedMusicRoots, ",")
								for i := range allowedRoots { allowedRoots[i] = strings.TrimSpace(allowedRoots[i]) }
								service := &setup.Service{Allocations:setup.SQLAllocationStore{DB:db}, Directories:setup.FilesystemDirectories{AllowedMusicRoots:allowedRoots}, Provisioner:provisioner, Backups:backup, StorageRoot:cfg.StorageRoot}
								s.setupHandler = &setup.HTTPHandler{Service: service, OnReady: func(ctx context.Context, userID string) error { return s.registerTenantJobsForUser(ctx, userID) }}
								s.adminDB = adminDB
							} else { _ = adminDB.Close() }
						} else { _ = adminDB.Close() }
					} else { _ = adminDB.Close() }
				}
			}
			s.server.Handler = s.persistentAuth.Middleware(mux)
		}
	} else {
		s.server.Handler = sessionManager.Handle(mux)
	}
	s.registerRoutes()
	return s
}

func (s *Server) Start() error {
	if s.startupErr != nil {
		return s.startupErr
	}
	if s.persistentAuth != nil {
		// Multi-user hosting is enabled only when the control plane, tenant
		// resolver, filesystem allocation and database provisioner are all
		// available. Never fall back to the legacy shared application state.
		if s.controlDB == nil || s.adminDB == nil || s.persistentAuth.TenantResolver == nil ||
			s.setupHandler == nil || s.setupHandler.Service == nil ||
			s.setupHandler.Service.Allocations == nil || s.setupHandler.Service.Directories == nil ||
			s.setupHandler.Service.Provisioner == nil || s.setupHandler.Service.Backups == nil ||
			!filepath.IsAbs(strings.TrimSpace(s.cfg.StorageRoot)) || len(s.setupHandler.Service.AllowedMusicRoots()) == 0 {
			return fmt.Errorf("multi-user mode is configured incompletely; verify CONTROL_DB_DSN, DB_PROVISIONER_DSN, EXPLO_TENANT_MASTER_KEY, EXPLO_STORAGE_ROOT and EXPLO_ALLOWED_MUSIC_ROOTS")
		}
	} else {
		s.manualRun.InitServerLog()
	}
	s.startJobs()
	if s.persistentAuth == nil {
		coversDir := filepath.Join(s.cfg.WebDataDir, "cache", "covers")
		if _, err := os.Stat(coversDir); os.IsNotExist(err) {
			s.customPlaylist.PrefetchCovers()
		}
	}
	if s.persistentAuth == nil && s.authStore.Disabled {
		slog.Warn("web UI authentication is DISABLED - UI_USERNAME and UI_PASSWORD are not set; anyone who can reach this address has full control over Explo")
	}
	slog.Info("Explo web UI started", "addr", s.server.Addr)
	go checkForUpdate()
	err := s.server.ListenAndServe()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(cleanupCtx)
	}
	return err
}

func (s *Server) stopTenantRuns() {
	if s == nil {
		return
	}
	s.stopRunsOnce.Do(func() {
		s.tenantRunMu.Lock()
		controllers := make([]*run.ManualRun, 0, len(s.tenantRuns))
		for _, controller := range s.tenantRuns {
			controllers = append(controllers, controller)
		}
		s.tenantRuns = nil
		s.tenantRunMu.Unlock()
		for _, controller := range controllers {
			controller.Stop()
		}
		if s.manualRun != nil {
			s.manualRun.Stop()
		}
	})
}

// Shutdown stops tenant schedulers and child processes, gracefully drains HTTP
// requests, then releases the control-plane and tenant database connections.
func (s *Server) Shutdown(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if s.catalogManager != nil {
		s.catalogManager.StopAll()
	}
	s.tenantJobsMu.Lock()
	s.shuttingDown = true
	s.tenantJobsMu.Unlock()
	s.stopJobsOnce.Do(func() {
		if s.cronJobs != nil && s.cronJobs.Scheduler != nil {
			if err := s.cronJobs.Scheduler.ShutdownWithContext(ctx); err != nil {
				slog.Warn("scheduler shutdown failed", "err", err)
			}
		}
	})
	if s.server != nil {
		// Stop active child processes as soon as the HTTP server begins
		// shutting down so their SSE streams can close instead of delaying
		// graceful shutdown until the deadline.
		s.server.RegisterOnShutdown(s.stopTenantRuns)
		if err := s.server.Shutdown(ctx); err != nil {
			return err
		}
	}
	s.stopTenantRuns()
	s.cleanupOnce.Do(func() {
		if s.persistentAuth != nil {
			if resolver, ok := s.persistentAuth.TenantResolver.(interface{ Close() error }); ok {
				if err := resolver.Close(); err != nil {
					slog.Warn("tenant database connections did not close cleanly", "err", err)
				}
			}
		}
		if s.adminDB != nil {
			if err := s.adminDB.Close(); err != nil {
				slog.Warn("provisioner database connection did not close cleanly", "err", err)
			}
		}
		if s.controlDB != nil {
			if err := s.controlDB.Close(); err != nil {
				slog.Warn("control-plane database connection did not close cleanly", "err", err)
			}
		}
	})
	return nil
}

func checkForUpdate() {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get("https://api.github.com/repos/LumePart/Explo/releases/latest")
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return
	}
	l := parseVer(release.TagName)
	c := parseVer(config.Version)
	newer := false
	for i := range 3 {
		if l[i] > c[i] {
			newer = true
			break
		}
		if l[i] < c[i] {
			break
		}
	}
	if newer {
		slog.Info("new version available!", "latest", release.TagName, "current", config.Version)
	}
}

func parseVer(v string) [3]int {
	v = strings.TrimPrefix(v, "v")
	parts := strings.SplitN(v, ".", 3)
	var out [3]int
	for i, p := range parts {
		if i >= 3 {
			break
		}
		_, _ = fmt.Sscanf(p, "%d", &out[i])
	}
	return out
}

// Jobs to register on startup
func (s *Server) startJobs() {
	if s.persistentAuth != nil {
		if err := s.registerReadyTenantJobs(context.Background()); err != nil {
			slog.Warn("failed to restore tenant scheduled jobs", "err", err)
		}
		s.cronJobs.Start()
		return
	}

	coversDir := filepath.Join(s.cfg.WebDataDir, "cache", "covers")
	if err := s.cronJobs.RegisterCoverCleanup(
		"0 3 * * *", coversDir, s.cfg.CacheSizeMB<<20); err != nil {
		slog.Warn("failed to register cover cleanup job", "err", err.Error())
	}

	if err := s.customPlaylist.RegisterCustomPlaylistRefresh(s.cronJobs); err != nil {
		slog.Warn("failed to register custom playlist refresh job", "err", err.Error())
	}

	s.cronJobs.Start()
}

// spaFS returns the filesystem to serve the frontend from.
// When WEB_DEV=true, serves directly from src/web/dist on disk so that
// running "npm run build" reflects changes without recompiling the binary.
func spaFS() (fs.FS, []byte) {
	if os.Getenv("WEB_DEV") == "true" {
		diskFS := os.DirFS("src/web/dist")
		index, _ := fs.ReadFile(diskFS, "index.html")
		return diskFS, index
	}
	embedded, _ := fs.Sub(web.DistFiles, "dist")
	index, _ := fs.ReadFile(embedded, "index.html")
	return embedded, index
}