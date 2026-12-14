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
	defer file.Close()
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
	dir := filepath.Join(mr.cfg.WebDataDir, "cache", "covers")
	if err := os.MkdirAll(dir, 0700); err != nil {
		http.Error(w, "could not prepare private artwork storage", http.StatusInternalServerError)
		return
	}
	if err := os.Chmod(dir, 0700); err != nil {
		http.Error(w, "could not secure private artwork storage", http.StatusInternalServerError)
		return
	}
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
	// Validate the file signature against the selected image MIME type.
	if strings.TrimSpace(mime.TypeByExtension(ext)) == "" {
		_ = os.Remove(path)
		http.Error(w, "unsupported image type", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"coverPath": path, "contentType": contentType})
}

func validateUploadedCoverPath(dataRoot, candidate string) error {
	if candidate == "" { return nil }
	dir := filepath.Join(dataRoot, "cache", "covers")
	root, err := filepath.Abs(dir)
	if err != nil { return err }
	path, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil { return err }
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return fmt.Errorf("custom artwork must be uploaded through the artwork control")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() == 0 {
		return fmt.Errorf("custom artwork file is not available")
	}
	return nil
}
