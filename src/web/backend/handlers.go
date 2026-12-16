package backend

import (
	"os"
	"net/http"
	"path/filepath"
	"log/slog"
	"encoding/json"
	"io/fs"
	"sort"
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

// metadataRepairBrowseEntry is a tenant-relative item shown by the metadata repair picker.
type metadataRepairBrowseEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"`
}

func (s *Server) handleMetadataRepairBrowse(w http.ResponseWriter, r *http.Request) {
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		http.Error(w, "tenant music folder unavailable", http.StatusServiceUnavailable)
		return
	}
	if strings.TrimSpace(env.MusicRoot) == "" || !filepath.IsAbs(env.MusicRoot) {
		http.Error(w, "private music folder is not configured", http.StatusServiceUnavailable)
		return
	}
	relative := strings.TrimSpace(r.URL.Query().Get("path"))
	var directory string
	if relative == "" || relative == "." {
		directory, err = filepath.Abs(env.MusicRoot)
		if err == nil {
			var resolved string
			resolved, err = filepath.EvalSymlinks(directory)
			if err == nil && resolved != directory {
				err = os.ErrPermission
			}
		}
	} else {
		relative = filepath.Clean(filepath.FromSlash(relative))
		directory, err = tenant.ResolveWithinRoot(env.MusicRoot, relative)
	}
	if err != nil {
		http.Error(w, "invalid or inaccessible library folder", http.StatusBadRequest)
		return
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		http.Error(w, "selected library folder is unavailable", http.StatusNotFound)
		return
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		http.Error(w, "could not read selected library folder", http.StatusInternalServerError)
		return
	}
	items := make([]metadataRepairBrowseEntry, 0, len(entries))
	audioExtensions := map[string]bool{
		".mp3": true, ".flac": true, ".m4a": true, ".m4b": true,
		".mp4": true, ".aac": true, ".mp2": true, ".ogg": true, ".oga": true, ".opus": true,
		".wav": true, ".aiff": true, ".aif": true, ".ape": true,
		".wv": true, ".tta": true, ".mpc": true, ".wma": true, ".dsf": true, ".dff": true,
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		kind := ""
		if entry.IsDir() {
			kind = "directory"
		} else if entry.Type().IsRegular() && audioExtensions[strings.ToLower(filepath.Ext(entry.Name()))] {
			kind = "audio"
		}
		if kind == "" {
			continue
		}
		itemPath := entry.Name()
		if relative != "" && relative != "." {
			itemPath = filepath.ToSlash(filepath.Join(relative, entry.Name()))
		}
		items = append(items, metadataRepairBrowseEntry{Name: entry.Name(), Path: itemPath, Kind: kind})
	}
	// Keep folders above tracks to make album navigation predictable.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind == "directory"
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	var audioTracks []metadataRepairBrowseEntry
	if r.URL.Query().Get("recursive") == "true" {
		audioTracks = make([]metadataRepairBrowseEntry, 0)
		err = filepath.WalkDir(directory, func(filePath string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil { return walkErr }
			if filePath == directory { return nil }
			if entry.Type()&os.ModeSymlink != 0 {
				if entry.IsDir() { return filepath.SkipDir }
				return nil
			}
			if entry.IsDir() {
				if strings.HasPrefix(entry.Name(), ".") { return filepath.SkipDir }
				return nil
			}
			if !entry.Type().IsRegular() || !audioExtensions[strings.ToLower(filepath.Ext(entry.Name()))] { return nil }
			localPath, relErr := filepath.Rel(directory, filePath)
			if relErr != nil { return relErr }
			trackPath := filepath.ToSlash(localPath)
			if relative != "" && relative != "." { trackPath = filepath.ToSlash(filepath.Join(relative, localPath)) }
			audioTracks = append(audioTracks, metadataRepairBrowseEntry{Name: entry.Name(), Path: trackPath, Kind: "audio"})
			return nil
		})
		if err != nil {
			http.Error(w, "could not enumerate album tracks", http.StatusInternalServerError)
			return
		}
		sort.Slice(audioTracks, func(i, j int) bool { return strings.ToLower(audioTracks[i].Path) < strings.ToLower(audioTracks[j].Path) })
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"path": relative, "entries": items, "audio_tracks": audioTracks})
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