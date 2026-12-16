package catalog

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"explo/src/web/backend/tenant"
)

// HandleArtwork serves artwork from the authenticated tenant's own music root.
// Track artwork prefers the embedded media-file image; album and artist art
// remain separate sidecar images, matching Navidrome's resolution model.
func (m *Manager) HandleArtwork(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid music catalogue item", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	var relative, coverPath string
	switch kind {
	case "track":
		err = env.ReadOnlyDB.QueryRowContext(ctx, `SELECT t.relative_path, COALESCE(a.cover_path, '') FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id WHERE t.track_id=? AND t.is_missing=0`, id).Scan(&relative, &coverPath)
	case "album":
		err = env.ReadOnlyDB.QueryRowContext(ctx, `SELECT relative_path, COALESCE(cover_path, '') FROM music_albums WHERE album_id=? AND is_missing=0`, id).Scan(&relative, &coverPath)
	case "artist":
		if err := m.serveArtistArtwork(w, r, ctx, env, id); err != nil { http.NotFound(w, r) }
		return
	default:
		http.Error(w, "invalid artwork type", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if kind == "track" {
		if target, resolveErr := tenant.ResolveWithinRoot(env.MusicRoot, relative); resolveErr == nil {
			if data, extractErr := extractEmbeddedArtwork(ctx, target); extractErr == nil && len(data) > 0 {
				w.Header().Set("Content-Type", "image/jpeg")
				w.Header().Set("Cache-Control", "private, max-age=60")
				_, _ = w.Write(data)
				return
			}
		}
	}
	if coverPath != "" && serveArtworkPath(w, r, env.MusicRoot, coverPath) { return }
	if kind == "album" {
		rows, queryErr := env.ReadOnlyDB.QueryContext(ctx, `SELECT relative_path FROM music_tracks WHERE album_id=? AND is_missing=0 ORDER BY COALESCE(disc_number,1), COALESCE(track_number,65535) LIMIT 1`, id)
		if queryErr == nil {
			if rows.Next() {
				var trackPath string
				if rows.Scan(&trackPath) == nil {
					if target, resolveErr := tenant.ResolveWithinRoot(env.MusicRoot, trackPath); resolveErr == nil {
						if data, extractErr := extractEmbeddedArtwork(ctx, target); extractErr == nil && len(data) > 0 {
							_ = rows.Close()
							w.Header().Set("Content-Type", "image/jpeg")
							w.Header().Set("Cache-Control", "private, max-age=60")
							_, _ = w.Write(data)
							return
						}
					}
				}
			}
			_ = rows.Close()
		}
	}
	http.NotFound(w, r)
}

func (m *Manager) serveArtistArtwork(w http.ResponseWriter, r *http.Request, ctx context.Context, env tenant.Environment, artistID int64) error {
	rows, err := env.ReadOnlyDB.QueryContext(ctx, `
		SELECT DISTINCT a.relative_path
		FROM music_albums a
		LEFT JOIN music_album_artists aa ON aa.album_id=a.album_id
		WHERE a.is_missing=0 AND (aa.artist_id=? OR a.album_artist_id=? OR EXISTS (
			SELECT 1 FROM music_tracks t JOIN music_track_artists ta ON ta.track_id=t.track_id
			WHERE t.album_id=a.album_id AND t.is_missing=0 AND ta.artist_id=?
		))
		ORDER BY a.relative_path LIMIT 100`, artistID, artistID, artistID)
	if err != nil { return err }
	defer func() { _ = rows.Close() }()
	albumPaths := make([]string, 0)
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil { return err }
		albumPaths = append(albumPaths, path)
	}
	if err := rows.Err(); err != nil { return err }
	if len(albumPaths) == 0 { return fmt.Errorf("artist has no indexed albums") }
	candidates := make([]string, 0, len(albumPaths)*2)
	seen := map[string]bool{}
	for _, album := range albumPaths {
		albumDir := filepath.ToSlash(filepath.Clean(filepath.FromSlash(album)))
		artistDir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(albumDir)))
		for _, dir := range []string{artistDir, albumDir} {
			if !seen[dir] { seen[dir] = true; candidates = append(candidates, dir) }
		}
	}
	for _, dir := range candidates {
		for _, name := range []string{"artist.jpg", "artist.jpeg", "artist.png", "artist.webp"} {
			relative := filepath.ToSlash(filepath.Join(filepath.FromSlash(dir), name))
			if serveArtworkPath(w, r, env.MusicRoot, relative) { return nil }
		}
	}
	return fmt.Errorf("artist artwork not found")
}

func serveArtworkPath(w http.ResponseWriter, r *http.Request, root, relative string) bool {
	path, err := tenant.ResolveWithinRoot(root, filepath.FromSlash(relative))
	if err != nil { return false }
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > 10<<20 { return false }
	file, err := os.Open(path)
	if err != nil { return false }
	defer func() { _ = file.Close() }()
	contentType := "image/jpeg"
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png": contentType = "image/png"
	case ".webp": contentType = "image/webp"
	case ".gif": contentType = "image/gif"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=60")
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), file)
	return true
}

func extractEmbeddedArtwork(ctx context.Context, trackPath string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", trackPath, "-map", "0:v:0", "-frames:v", "1", "-vf", "scale=w='min(1024,iw)':h=-2", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &bytes.Buffer{}
	if err := cmd.Run(); err != nil { return nil, err }
	if output.Len() == 0 || output.Len() > 10<<20 { return nil, fmt.Errorf("embedded artwork is empty or too large") }
	return output.Bytes(), nil
}
