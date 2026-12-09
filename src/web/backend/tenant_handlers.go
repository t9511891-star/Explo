package backend

import (
	"net/http"
	"os"
	"path/filepath"

	"explo/src/web/backend/app"
	"explo/src/web/backend/playlist"
	"explo/src/web/backend/run"
	"explo/src/web/backend/settings"
	"explo/src/web/backend/tenant"
)

// tenantConfig derives application paths exclusively from the authenticated
// tenant context. The browser never supplies a data root or config path.
func (s *Server) tenantConfig(r *http.Request) (app.Config, error) {
	if s.persistentAuth == nil {
		return app.Config{
			WebEnvPath: s.cfg.WebEnvPath,
			WebDataDir: s.cfg.WebDataDir,
			ExploPath:  s.cfg.ExploPath,
		}, nil
	}
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		return app.Config{}, err
	}
	return app.Config{
		WebEnvPath: filepath.Join(env.DataRoot, "config", ".env"),
		WebDataDir: env.DataRoot,
		ExploPath:  s.cfg.ExploPath,
	}, nil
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
	s.tenantRunMu.Lock()
	defer s.tenantRunMu.Unlock()
	if s.tenantRuns == nil {
		s.tenantRuns = make(map[string]*run.ManualRun)
	}
	if current := s.tenantRuns[env.UserID]; current != nil {
		return current, nil
	}
	cfg := app.Config{
		WebEnvPath: filepath.Join(env.DataRoot, "config", ".env"),
		WebDataDir: env.DataRoot,
		ExploPath:  s.cfg.ExploPath,
	}
	controller := run.NewManualRun(cfg)
	s.tenantRuns[env.UserID] = controller
	return controller, nil
}

func (s *Server) runHandler(handler func(*run.ManualRun) http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		controller, err := s.manualRunFor(r)
		if err != nil {
			http.Error(w, "tenant run environment unavailable", http.StatusServiceUnavailable)
			return
		}
		handler(controller)(w, r)
	}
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
