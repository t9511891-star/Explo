package backend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"explo/src/audioformats"
	"explo/src/web/backend/libraryintegrity"
	"explo/src/web/backend/tenant"
)


type emptyArtistCleanupRequest struct {
	ArtistPaths []string `json:"artist_paths"`
}

type emptyArtistCleanupResponse struct {
	Removed []string `json:"removed"`
}

func isKnownArtworkSidecar(name string) bool {
	name = strings.ToLower(name)
	for _, base := range []string{"cover", "folder", "front", "album", "artist"} {
		for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
			if name == base+ext { return true }
		}
	}
	return false
}

// handleLibraryIntegrityCleanupEmptyArtists only removes a previously reported
// artist tree after a fresh full traversal proves it still contains no audio.
// Unknown files and symlinks block cleanup rather than being silently deleted.
func (s *Server) handleLibraryIntegrityCleanupEmptyArtists(w http.ResponseWriter, r *http.Request) {
	env, err := tenant.FromContext(r.Context())
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input emptyArtistCleanupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&input); err != nil || len(input.ArtistPaths) == 0 || len(input.ArtistPaths) > 100 {
		http.Error(w, "provide between 1 and 100 artist paths from the integrity report", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	audioFiles, _, traversalErrors, walkErr := audioformats.WalkAudioFiles(ctx, env.MusicRoot)
	if walkErr != nil { http.Error(w, "could not revalidate the music library: "+walkErr.Error(), http.StatusConflict); return }
	if len(traversalErrors) > 0 { http.Error(w, "library traversal was incomplete; empty artist cleanup was cancelled", http.StatusConflict); return }
	root, err := filepath.Abs(env.MusicRoot)
	if err != nil { http.Error(w, "music root unavailable", http.StatusInternalServerError); return }
	removed := make([]string, 0, len(input.ArtistPaths))
	seen := map[string]bool{}
	for _, raw := range input.ArtistPaths {
		rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(raw)))
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 2 || (parts[0] != "curated" && parts[0] != "non-curated") || parts[1] == "" || parts[1] == "." || parts[1] == ".." {
			http.Error(w, "invalid artist path in cleanup request", http.StatusBadRequest); return
		}
		rel = filepath.Join(parts...)
		if seen[rel] { continue }; seen[rel] = true
		dir, resolveErr := tenant.ResolveWithinRoot(root, rel)
		if resolveErr != nil { http.Error(w, "artist path is outside the music root", http.StatusBadRequest); return }
		info, statErr := os.Lstat(dir)
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { http.Error(w, "artist directory is no longer available as a regular directory", http.StatusConflict); return }
		prefix := filepath.ToSlash(rel) + "/"
		for _, audio := range audioFiles {
			audioRel, relErr := filepath.Rel(root, audio)
			if relErr != nil { http.Error(w, "could not verify audio paths", http.StatusInternalServerError); return }
			if strings.HasPrefix(filepath.ToSlash(audioRel), prefix) {
				http.Error(w, "artist now contains audio; cleanup was cancelled: "+filepath.ToSlash(audioRel), http.StatusConflict); return
			}
		}
		dirs := make([]string, 0)
		files := make([]string, 0)
		walkErr := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil { return walkErr }
			if path == dir { dirs = append(dirs, path); return nil }
			if entry.Type()&os.ModeSymlink != 0 { return errors.New("symlink found in artist tree") }
			if entry.IsDir() { dirs = append(dirs, path); return nil }
			if !entry.Type().IsRegular() || !isKnownArtworkSidecar(entry.Name()) {
				return errors.New("unexpected file found in artist tree: " + filepath.Base(path))
			}
			files = append(files, path)
			return nil
		})
		if walkErr != nil { http.Error(w, "artist tree changed or contains files that require manual review: "+walkErr.Error(), http.StatusConflict); return }
		for _, file := range files {
			if err := os.Remove(file); err != nil { http.Error(w, "could not remove artist artwork: "+err.Error(), http.StatusInternalServerError); return }
		}
		sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
		for _, folder := range dirs {
			if err := os.Remove(folder); err != nil { http.Error(w, "could not remove empty artist folder: "+err.Error(), http.StatusConflict); return }
		}
		removed = append(removed, filepath.ToSlash(rel))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(emptyArtistCleanupResponse{Removed: removed})
}

func (s *Server) handleLibraryIntegrityScan(w http.ResponseWriter, r *http.Request) {
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	report, err := (libraryintegrity.Scanner{MusicRoot:env.MusicRoot}).Scan(ctx)
	if err != nil {
		if ctx.Err() != nil {
			http.Error(w, "library scan was cancelled or exceeded its time limit", http.StatusRequestTimeout)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(report)
}
