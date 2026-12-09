package backend

import (
	"os"
	"net/http"
	"path/filepath"
	"log/slog"
	"encoding/json"
	"strings"

	"explo/src/web/backend/tenant"
)

// handleGetLog returns the contents of the rolling log file.
func (s *Server) handleGetLog(w http.ResponseWriter, r *http.Request) {
	controller, controllerErr := s.manualRunFor(r)
	if controllerErr != nil {
		http.Error(w, "tenant log unavailable", http.StatusServiceUnavailable)
		return
	}
	data, err := os.ReadFile(controller.LogPath())
	if err != nil && !os.IsNotExist(err) {
		http.Error(w, "failed to read log", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if _, err := w.Write(data); err != nil {
		slog.Error("failed writing http response", "msg", err.Error())
	}
}

// handleBrowse returns subdirectories of the requested path for filesystem autocomplete.
func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	path := filepath.Clean(r.URL.Query().Get("path"))
	if path == "" || path == "." {
		path = "/"
	}
	if !filepath.IsAbs(path) {
		http.Error(w, "path must be absolute", http.StatusBadRequest)
		return
	}

	if s.persistentAuth != nil {
		env, err := tenant.FromContext(r.Context())
		if err != nil {
			http.Error(w, "tenant context unavailable", http.StatusServiceUnavailable)
			return
		}
		root, err := filepath.Abs(env.MusicRoot)
		if err != nil {
			http.Error(w, "music root unavailable", http.StatusServiceUnavailable)
			return
		}
		// The browser's directory picker uses "/" as its initial location.
		// In tenant mode that means the user's library root, never the host root.
		if path == string(filepath.Separator) {
			path = root
		}
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil || resolvedRoot != root {
			http.Error(w, "music root is not a safe directory", http.StatusForbidden)
			return
		}
		candidate, err := filepath.Abs(filepath.Clean(path))
		if err != nil {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		relative, err := filepath.Rel(root, candidate)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			http.Error(w, "path is outside your music library", http.StatusForbidden)
			return
		}
		if relative != "." {
			candidate, err = tenant.ResolveWithinRoot(root, relative)
			if err != nil {
				http.Error(w, "path is outside your music library", http.StatusForbidden)
				return
			}
		}
		path = candidate
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode([]string{}); err != nil {
			slog.Error("failed to encode empty slice", "msg", err.Error())
		}
		return
	}

	dirs := make([]string, 0)
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, filepath.Join(path, e.Name()))
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(dirs); err != nil {
		slog.Warn("failed to encode directories to response", "err", err.Error())
	}
}