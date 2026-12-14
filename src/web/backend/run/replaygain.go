package run

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// HandleReplayGain starts RSGain's album-aware Easy Mode for the authenticated
// user's library. Existing ReplayGain tags are skipped; audio streams are not
// rewritten by RSGain.
func (mr *ManualRun) HandleReplayGain(w http.ResponseWriter, r *http.Request) {
	musicRoot := strings.TrimSpace(mr.cfg.MusicRoot)
	if musicRoot == "" {
		if value, ok := readEnvValue(mr.cfg.WebEnvPath, "DOWNLOAD_DIR"); ok {
			musicRoot = value
		}
	}
	if !filepath.IsAbs(musicRoot) {
		http.Error(w, "a configured absolute music-library path is required", http.StatusServiceUnavailable)
		return
	}
	absolute, err := filepath.Abs(filepath.Clean(musicRoot))
	if err != nil {
		http.Error(w, "could not resolve music-library path", http.StatusBadRequest)
		return
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil || resolved != absolute {
		http.Error(w, "music-library path must be a canonical directory, not a symlink", http.StatusBadRequest)
		return
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		http.Error(w, "music-library directory is unavailable", http.StatusBadRequest)
		return
	}
	// Do not let a recursive analyzer follow a library symlink into another
	// user's files or outside the allocated music directory.
	if err := filepath.WalkDir(absolute, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil { return walkErr }
		if entry.Type()&os.ModeSymlink != 0 { return os.ErrPermission }
		return nil
	}); err != nil {
		http.Error(w, "ReplayGain scan refused: the music library contains an unreadable or symlinked path", http.StatusForbidden)
		return
	}

	// RSGain Easy Mode assumes one album per directory. Explo's managed layout
	// uses artist/album folders, so album gain is valid and enabled by default.
	// -S avoids re-analysing files that already have ReplayGain track tags.
	// Two worker threads keep the default load modest on shared servers.
	args := []string{"easy", "-S", "-m", "2", absolute}
	if err := mr.startExternalCommand("rsgain", args, nil); err != nil {
		if err == errRunAlreadyStarted {
			http.Error(w, "another Explo run is already in progress", http.StatusConflict)
			return
		}
		http.Error(w, "could not start ReplayGain analysis: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status":"started", "tool":"rsgain", "mode":"easy", "skip_existing":true})
}
