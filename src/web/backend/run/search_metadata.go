package run

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"explo/src/discovery"
	"explo/src/util"
)

func (mr *ManualRun) HandleSearchMetadataPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var input struct {
		Title string `json:"title"`
		Artist string `json:"artist"`
		Album string `json:"album"`
		DurationMS int `json:"durationMs"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid metadata preview request", http.StatusBadRequest)
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Artist = strings.TrimSpace(input.Artist)
	input.Album = strings.TrimSpace(input.Album)
	if len([]rune(input.Title)) > 300 || len([]rune(input.Artist)) > 300 || len([]rune(input.Album)) > 300 ||
		input.DurationMS < 0 || input.DurationMS > 24*60*60*1000 {
		http.Error(w, "metadata preview fields exceed supported limits", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	result, err := discovery.LookupMusicBrainzPreview(ctx, util.NewHttp(util.HttpClientConfig{Timeout:20}), input.Title, input.Artist, input.Album, input.DurationMS)
	if err != nil {
		http.Error(w, "MusicBrainz metadata lookup failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

// HandleSearchArtworkUpload accepts only bounded image files and stores them
// inside the authenticated user's private cache. The returned path is later
// checked again before it is attached to a download queue.
func (mr *ManualRun) HandleSearchArtworkUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	if err := r.ParseMultipartForm(12 << 20); err != nil {
		http.Error(w, "upload must be an image no larger than 10 MiB", http.StatusBadRequest)
		return
	}
	file, header, err := r.FormFile("artwork")
	if err != nil {
		http.Error(w, "select an image to upload", http.StatusBadRequest)
		return
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, (10<<20)+1))
	if err != nil || len(data) == 0 || len(data) > 10<<20 {
		http.Error(w, "image must be non-empty and no larger than 10 MiB", http.StatusBadRequest)
		return
	}
	contentType := http.DetectContentType(data)
	ext := ""
	switch contentType {
	case "image/jpeg": ext = ".jpg"
	case "image/png": ext = ".png"
	case "image/webp": ext = ".webp"
	default: http.Error(w, "only JPEG, PNG and WebP artwork is supported", http.StatusBadRequest); return
	}
	_ = header
	root, err := filepath.Abs(filepath.Clean(mr.cfg.WebDataDir))
	if err != nil {
		http.Error(w, "private data directory is unavailable", http.StatusServiceUnavailable)
		return
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil || resolvedRoot != root {
		http.Error(w, "private data directory must be canonical", http.StatusForbidden)
		return
	}
	// Create/check each path component separately so a pre-existing symlink
	// cannot redirect tenant artwork outside the user's private data root.
	for _, relative := range []string{"cache", filepath.Join("cache", "covers")} {
		dirPath := filepath.Join(root, relative)
		if err := os.Mkdir(dirPath, 0700); err != nil && !os.IsExist(err) {
			http.Error(w, "could not prepare private artwork storage", http.StatusInternalServerError)
			return
		}
		info, statErr := os.Lstat(dirPath)
		resolved, resolveErr := filepath.EvalSymlinks(dirPath)
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || resolveErr != nil || resolved != dirPath {
			http.Error(w, "private artwork storage must not contain symlinks", http.StatusForbidden)
			return
		}
		if err := os.Chmod(dirPath, 0700); err != nil {
			http.Error(w, "could not secure private artwork storage", http.StatusInternalServerError)
			return
		}
	}
	dir := filepath.Join(root, "cache", "covers")
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		http.Error(w, "could not allocate artwork name", http.StatusInternalServerError)
		return
	}
	name := "search-" + hex.EncodeToString(id[:]) + ext
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		http.Error(w, "could not save artwork", http.StatusInternalServerError)
		return
	}
	// Probe the actual image dimensions. This also rejects files with a
	// plausible header but invalid image data before they reach the downloader.
	if strings.TrimSpace(mime.TypeByExtension(ext)) == "" {
		_ = os.Remove(path)
		http.Error(w, "unsupported image type", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	probe := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "json", path)
	output, probeErr := probe.Output()
	var dimensions struct { Streams []struct { Width int `json:"width"`; Height int `json:"height"` } `json:"streams"` }
	if probeErr != nil || json.Unmarshal(output, &dimensions) != nil || len(dimensions.Streams) == 0 ||
		dimensions.Streams[0].Width < 1 || dimensions.Streams[0].Height < 1 ||
		dimensions.Streams[0].Width > 12000 || dimensions.Streams[0].Height > 12000 || int64(dimensions.Streams[0].Width)*int64(dimensions.Streams[0].Height) > 50000000 {
		_ = os.Remove(path)
		http.Error(w, "uploaded file is not a supported image or has invalid dimensions", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"coverPath": path, "contentType": contentType, "width": dimensions.Streams[0].Width, "height": dimensions.Streams[0].Height})
}

func validateUploadedCoverPath(dataRoot, candidate string) error {
	if candidate == "" { return nil }
	root, err := filepath.Abs(filepath.Clean(dataRoot))
	if err != nil { return err }
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil || resolvedRoot != root { return fmt.Errorf("private data directory must be canonical") }
	dir := filepath.Join(root, "cache", "covers")
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil || resolvedDir != dir { return fmt.Errorf("custom artwork storage must not contain symlinks") }
	path, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil { return err }
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return fmt.Errorf("custom artwork must be uploaded through the artwork control")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() == 0 {
		return fmt.Errorf("custom artwork file is not available")
	}
	return nil
}
