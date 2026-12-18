package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"explo/src/audioformats"
	"explo/src/web/backend/libraryintegrity"
	"explo/src/web/backend/tenant"
)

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


// handleLibraryIntegrityRemoveEmptyArtists removes only the exact artist
// folders reviewed in the integrity report. It rechecks both curation sides
// immediately before removal to avoid deleting an artist folder that gained
// music after the scan.
func (s *Server) handleLibraryIntegrityRemoveEmptyArtists(w http.ResponseWriter, r *http.Request) {
	env, err := tenant.FromContext(r.Context())
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var request struct { Paths []string `json:"paths"` }
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || len(request.Paths) == 0 || len(request.Paths) > 1000 {
		http.Error(w, "invalid empty-folder removal confirmation", http.StatusBadRequest); return
	}
	seen := map[string]bool{}
	for _, rel := range request.Paths {
		rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(rel))))
		parts := strings.Split(rel, "/")
		if len(parts) != 2 || (parts[0] != "curated" && parts[0] != "non-curated") || parts[1] == "" || parts[1] == "." || parts[1] == ".." || seen[rel] {
			http.Error(w, "invalid artist folder path in confirmation", http.StatusBadRequest); return
		}
		seen[rel] = true
		dir, err := tenant.ResolveWithinRoot(env.MusicRoot, rel)
		if err != nil { http.Error(w, "artist folder path is unsafe", http.StatusForbidden); return }
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			http.Error(w, "an artist folder no longer exists or is unsafe; run the integrity scan again", http.StatusConflict); return
		}
		files, _, walkErrors, walkErr := audioformats.WalkAudioFiles(r.Context(), dir)
		if walkErr != nil || len(walkErrors) > 0 || len(files) > 0 {
			http.Error(w, "an artist folder now contains audio or could not be verified; nothing was removed", http.StatusConflict); return
		}
		other := "curated"
		if parts[0] == "curated" { other = "non-curated" }
		otherRel := filepath.ToSlash(filepath.Join(other, parts[1]))
		otherDir, resolveErr := tenant.ResolveWithinRoot(env.MusicRoot, otherRel)
		if resolveErr == nil {
			if otherInfo, statErr := os.Lstat(otherDir); statErr == nil {
				if !otherInfo.IsDir() || otherInfo.Mode()&os.ModeSymlink != 0 {
					http.Error(w, "the matching artist folder on the other curation side is unsafe; nothing was removed", http.StatusConflict); return
				}
				otherFiles, _, otherErrors, otherWalkErr := audioformats.WalkAudioFiles(r.Context(), otherDir)
				if otherWalkErr != nil || len(otherErrors) > 0 {
					http.Error(w, "the matching artist folder on the other curation side could not be verified; nothing was removed", http.StatusConflict); return
				}
				if len(otherFiles) > 0 {
					http.Error(w, "the artist has music on the other curation side; its folder must be kept", http.StatusConflict); return
				}
			} else if !os.IsNotExist(statErr) {
				http.Error(w, "could not inspect the matching artist folder; nothing was removed", http.StatusInternalServerError); return
			}
		} else if !os.IsNotExist(resolveErr) {
			http.Error(w, "the matching artist folder path is unsafe; nothing was removed", http.StatusForbidden); return
		}
	}
	removed := make([]string, 0, len(request.Paths))
	for _, rel := range request.Paths {
		dir, resolveErr := tenant.ResolveWithinRoot(env.MusicRoot, rel)
		if resolveErr != nil { http.Error(w, "artist folder path is unsafe", http.StatusForbidden); return }
		info, statErr := os.Lstat(dir)
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			http.Error(w, "an artist folder changed after review; run the integrity scan again", http.StatusConflict); return
		}
		files, _, walkErrors, walkErr := audioformats.WalkAudioFiles(r.Context(), dir)
		if walkErr != nil || len(walkErrors) > 0 || len(files) > 0 {
			http.Error(w, "an artist folder gained audio or could not be verified; nothing further was removed", http.StatusConflict); return
		}
		if err := os.RemoveAll(dir); err != nil {
			http.Error(w, "could not remove empty artist folder "+rel, http.StatusInternalServerError); return
		}
		removed = append(removed, rel)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"removed": removed, "count": len(removed)})
}
