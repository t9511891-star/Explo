package backend

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"explo/src/web/backend/tenant"
)

// handleMetadataRepairArtwork serves the embedded cover for a track identified
// by its tenant-relative path. The integrity scanner intentionally does not
// depend on the catalogue database, so its entries cannot use catalogue IDs.
func (s *Server) handleMetadataRepairArtwork(w http.ResponseWriter, r *http.Request) {
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		http.Error(w, "tenant music library unavailable", http.StatusServiceUnavailable)
		return
	}
	relative := filepath.ToSlash(strings.TrimSpace(r.URL.Query().Get("path")))
	clean := filepath.Clean(filepath.FromSlash(relative))
	if relative == "" || filepath.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		http.Error(w, "invalid track path", http.StatusBadRequest)
		return
	}
	target, err := tenant.ResolveWithinRoot(env.MusicRoot, clean)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", target, "-map", "0:v:0", "-frames:v", "1", "-vf", "scale=w='min(1024,iw)':h=-2", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &bytes.Buffer{}
	if err := cmd.Run(); err == nil && output.Len() > 0 && output.Len() <= 10<<20 {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=60")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(output.Bytes())
		return
	}
	// Some libraries keep cover art as a sidecar rather than embedding it.
	for _, name := range []string{"cover.jpg", "cover.jpeg", "cover.png", "folder.jpg", "folder.jpeg", "folder.png", "front.jpg", "front.jpeg", "front.png", "album.jpg", "album.jpeg", "album.png"} {
		sidecar := filepath.ToSlash(filepath.Join(filepath.Dir(clean), name))
		path, resolveErr := tenant.ResolveWithinRoot(env.MusicRoot, sidecar)
		if resolveErr != nil {
			continue
		}
		sidecarInfo, statErr := os.Lstat(path)
		if statErr != nil || !sidecarInfo.Mode().IsRegular() || sidecarInfo.Mode()&os.ModeSymlink != 0 || sidecarInfo.Size() <= 0 || sidecarInfo.Size() > 10<<20 {
			continue
		}
		file, openErr := os.Open(path)
		if openErr != nil {
			continue
		}
		contentType := "image/jpeg"
		switch strings.ToLower(filepath.Ext(path)) {
		case ".png":
			contentType = "image/png"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "private, max-age=60")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, filepath.Base(path), sidecarInfo.ModTime(), file)
		_ = file.Close()
		return
	}
	http.NotFound(w, r)
	_ = fmt.Sprintf("%s", relative)
}
