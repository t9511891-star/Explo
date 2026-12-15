package run

import (
	"net/http"
	"errors"
	"encoding/json"
	"log/slog"
	"fmt"
	"os"
	"path/filepath"
	"time"
)


 // HandleRunSelected downloads only the selected ranks from an existing cached playlist.
 // It uses a temporary custom-playlist cache and the normal download pipeline, but
 // explicitly skips creating or replacing a music-server playlist.
func (mr *ManualRun) HandleRunSelected(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Playlist string `json:"playlist"`
		Ranks    []int  `json:"ranks"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !isValidSelectedPlaylistID(body.Playlist) {
		http.Error(w, "invalid playlist", http.StatusBadRequest)
		return
	}
	wanted := make(map[int]bool, len(body.Ranks))
	for _, rank := range body.Ranks {
		if rank < 1 {
			http.Error(w, "track ranks must be positive", http.StatusBadRequest)
			return
		}
		wanted[rank] = true
	}
	if len(wanted) == 0 {
		http.Error(w, "select at least one track", http.StatusBadRequest)
		return
	}

	cacheDir := filepath.Join(mr.cfg.WebDataDir, "cache")
	sourcePath := filepath.Join(cacheDir, body.Playlist+".json")
	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		http.Error(w, "playlist cache not found", http.StatusNotFound)
		return
	}
	var source struct {
		Tracks []json.RawMessage `json:"tracks"`
	}
	if err := json.Unmarshal(raw, &source); err != nil {
		http.Error(w, "playlist cache is invalid", http.StatusInternalServerError)
		return
	}
	selected := make([]json.RawMessage, 0, len(wanted))
	for _, track := range source.Tracks {
		var item struct {
			Rank int `json:"rank"`
		}
		if err := json.Unmarshal(track, &item); err != nil {
			continue
		}
		if wanted[item.Rank] {
			selected = append(selected, track)
			delete(wanted, item.Rank)
		}
	}
	if len(wanted) > 0 {
		http.Error(w, "one or more selected tracks are no longer in this playlist; refresh the list and try again", http.StatusConflict)
		return
	}
	if len(selected) == 0 {
		http.Error(w, "no selected tracks were found", http.StatusBadRequest)
		return
	}

	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		http.Error(w, "could not prepare selected tracks", http.StatusInternalServerError)
		return
	}
	var temporaryID string
	var temporaryPath string
	for {
		temporaryID = fmt.Sprintf("custom-%x", uint32(time.Now().UnixNano()))
		temporaryPath = filepath.Join(cacheDir, temporaryID+".json")
		if _, err := os.Stat(temporaryPath); os.IsNotExist(err) {
			break
		}
	}
	selectedCache, err := json.Marshal(struct {
		Tracks []json.RawMessage `json:"tracks"`
	}{Tracks: selected})
	if err != nil {
		http.Error(w, "could not prepare selected tracks", http.StatusInternalServerError)
		return
	}
	if err := os.WriteFile(temporaryPath, selectedCache, 0600); err != nil {
		http.Error(w, "could not save selected tracks for download", http.StatusInternalServerError)
		return
	}

	args := buildArgs(temporaryID, "normal", mr.cfg.WebEnvPath, false)
	args = append(args, "--download-only")
	if err := mr.startRun(args); err != nil {
		_ = os.Remove(temporaryPath)
		if errors.Is(err, errRunAlreadyStarted) {
			http.Error(w, "a run is already in progress", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Keep the temporary cache available until the child process has loaded it
	// and completed. A bounded wait also cleans up if the run state is interrupted.
	go func() {
		deadline := time.Now().Add(2 * time.Hour)
		for time.Now().Before(deadline) {
			if !mr.currentRunStatus().Running {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if err := os.Remove(temporaryPath); err != nil && !os.IsNotExist(err) {
			slog.Warn("selected-track run: failed to remove temporary cache", "err", err)
		}
	}()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"selected": len(selected), "status": "started"})
}

func isValidSelectedPlaylistID(id string) bool {
	if valid := map[string]bool{
		"weekly-exploration": true, "weekly-jams": true, "daily-jams": true,
		"on-repeat": true, "fresh-releases": true,
	}[id]; valid {
		return true
	}
	// Custom IDs are hexadecimal suffixes only; never allow path separators.
	if len(id) < len("custom-")+1 || id[:len("custom-")] != "custom-" {
		return false
	}
	for _, r := range id[len("custom-"):] {
		isDigit := r >= '0' && r <= '9'
		isLowerHex := r >= 'a' && r <= 'f'
		if !isDigit && !isLowerHex {
			return false
		}
	}
	return true
}

// handleRun starts an explo run in the background. Clients follow output via /api/ui/run/events.
func (mr *ManualRun) HandleRun(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		http.Error(w, "bad form data", http.StatusBadRequest)
		return
	}

	replacePlaylist := r.FormValue("replace_playlist") != "false"
	args := buildArgs(r.FormValue("playlist"), r.FormValue("download_mode"), mr.cfg.WebEnvPath, replacePlaylist)
	if r.FormValue("discovery_only") == "true" {
		args = append(args, "--discovery-only")
	}

	if err := mr.startRun(args); err != nil {
		if errors.Is(err, errRunAlreadyStarted) {
			http.Error(w, "a run is already in progress", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	if err := json.NewEncoder(w).Encode(mr.currentRunStatus()); err != nil {
		slog.Warn("failed to encode current run status", "msg", err.Error())
	}
}

func (mr *ManualRun) HandleStopRun(w http.ResponseWriter, r *http.Request) {
	mr.state.mu.Lock()
	cancel := mr.state.cancel
	running := mr.state.running
	mr.state.mu.Unlock()

	if !running || cancel == nil {
		http.Error(w, "no run is currently in progress", http.StatusConflict)
		return
	}

	cancel()
	w.WriteHeader(http.StatusAccepted)
}

func (mr *ManualRun) HandleRunStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(mr.currentRunStatus()); err != nil {
		slog.Warn("failed encoding current run status to response")
	}
}

// handleRunEvents streams the current in-memory run log, then follows new lines
// until the active run exits. Safe to reconnect after a browser refresh.
func (mr *ManualRun) HandleRunEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sendEvent := func(typ, data string) {
		if typ != "" {
			if _, err := fmt.Fprintf(w, "event: %s\n", typ); err != nil {
				slog.Warn("failed handling run event", "err", err.Error())
			}
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			slog.Warn("failed handling run event", "err", err.Error())
		}
		flusher.Flush()
	}

	ch := make(chan runEvent, 256)
	mr.state.mu.Lock()
	lines := append([]string(nil), mr.state.logs...)
	running := mr.state.running
	var exitCode *int
	if mr.state.exitCode != nil {
		code := *mr.state.exitCode
		exitCode = &code
	}
	if running {
		mr.state.subscribers[ch] = struct{}{}
	}
	mr.state.mu.Unlock()

	for _, line := range lines {
		sendEvent("", line)
	}
	if !running {
		if exitCode != nil {
			sendEvent("done", fmt.Sprintf("%d", *exitCode))
		}
		return
	}

	defer mr.unsubscribeRun(ch)
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			sendEvent(ev.typ, ev.data)
			if ev.typ == "done" {
				return
			}
		}
	}
}