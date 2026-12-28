package backend

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"time"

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
	scanStarted := time.Now()
	slog.Info("library integrity scan request started")
	report, err := (libraryintegrity.Scanner{MusicRoot: env.MusicRoot}).Scan(ctx)
	if err != nil {
		slog.Error("library integrity scan request failed", "elapsed", time.Since(scanStarted), "err", err, "context_error", ctx.Err())
		if ctx.Err() != nil {
			http.Error(w, "library scan was cancelled or exceeded its time limit", http.StatusRequestTimeout)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	if env.ReadOnlyDB != nil {
		if r.URL.Query().Get("includeVerified") != "true" {
			verifiedRows, verifyErr := env.ReadOnlyDB.QueryContext(ctx, `
				SELECT t.relative_path
				FROM music_tracks t
				WHERE t.is_missing=0 AND (
					EXISTS (SELECT 1 FROM music_album_release_verifications v WHERE v.album_id=t.album_id AND v.decision='verified')
					OR EXISTS (SELECT 1 FROM music_verified_album_releases d WHERE d.decision='verified' AND (
						(d.source_album_id=0 AND d.source_track_id=t.track_id) OR
						(d.source_album_id=t.album_id AND d.source_track_id=0)
					))
				)
			`)
			if verifyErr != nil {
				http.Error(w, "could not identify verified releases for metadata filtering", http.StatusInternalServerError)
				return
			}
			verifiedPaths := make(map[string]struct{})
			for verifiedRows.Next() {
				var path string
				if err := verifiedRows.Scan(&path); err != nil {
					_ = verifiedRows.Close()
					http.Error(w, "could not read verified release paths", http.StatusInternalServerError)
					return
				}
				verifiedPaths[path] = struct{}{}
			}
			if err := verifiedRows.Err(); err != nil {
				_ = verifiedRows.Close()
				http.Error(w, "could not finish reading verified release paths", http.StatusInternalServerError)
				return
			}
			if err := verifiedRows.Close(); err != nil {
				http.Error(w, "could not close verified release path query", http.StatusInternalServerError)
				return
			}
			filtered := report.MissingMetadata[:0]
			for _, item := range report.MissingMetadata {
				if _, verified := verifiedPaths[item.Path]; verified {
					fields := item.MissingFields[:0]
					for _, field := range item.MissingFields {
						if field != "artist" { fields = append(fields, field) }
					}
					item.MissingFields = fields
					if len(item.MissingFields) == 0 { continue }
				}
				filtered = append(filtered, item)
			}
			report.MissingMetadata = filtered
		}
		rows, err := env.ReadOnlyDB.QueryContext(ctx, `
			SELECT t.track_id, t.relative_path, t.title, t.artist_credit,
			       COALESCE(a.title,''), COALESCE(a.album_artist_credit,''),
			       COALESCE(t.artist_credit_review_reason,'')
			FROM music_tracks t
			LEFT JOIN music_albums a ON a.album_id=t.album_id
			WHERE t.is_missing=0 AND t.artist_credit_needs_review=1
			  AND (?=1 OR (NOT EXISTS (SELECT 1 FROM music_album_release_verifications v WHERE v.album_id=t.album_id AND v.decision='verified') AND NOT EXISTS (SELECT 1 FROM music_verified_album_releases d WHERE d.decision='verified' AND ((d.source_album_id=0 AND d.source_track_id=t.track_id) OR (d.source_album_id=t.album_id AND d.source_track_id=0)))))
			ORDER BY t.relative_path
		`, r.URL.Query().Get("includeVerified") == "true")
		if err != nil {
			http.Error(w, "could not load artist-credit review findings", http.StatusInternalServerError)
			return
		}
		defer func() { _ = rows.Close() }()
		artistRows := 0
		artistQueryStarted := time.Now()
		for rows.Next() {
			var item libraryintegrity.Track
			var reason string
			if err := rows.Scan(&item.ID, &item.Path, &item.Title, &item.Artist, &item.Album, &item.AlbumArtist, &reason); err != nil {
				http.Error(w, "could not read artist-credit review findings", http.StatusInternalServerError)
				return
			}
			item.ArtistCreditReviewReason = strings.TrimSpace(reason)
			report.ArtistCreditIssues = append(report.ArtistCreditIssues, item)
			artistRows++
		}
		if err := rows.Err(); err != nil {
			http.Error(w, "could not finish loading artist-credit review findings", http.StatusInternalServerError)
			return
		}
		sort.Slice(report.ArtistCreditIssues, func(i, j int) bool { return report.ArtistCreditIssues[i].Path < report.ArtistCreditIssues[j].Path })
		slog.Info("library integrity artist-credit query completed", "rows", artistRows, "elapsed", time.Since(artistQueryStarted))
	
	}
	slog.Info("library integrity scan report ready", "elapsed", time.Since(scanStarted), "files_scanned", report.FilesScanned, "scan_errors", len(report.ScanErrors), "missing_metadata", len(report.MissingMetadata), "missing_artwork", len(report.MissingArtwork), "artist_credit_issues", len(report.ArtistCreditIssues), "romanisation_needed", len(report.RomanisationNeeded), "duplicate_groups", len(report.Duplicates))
	w.Header().Set("Content-Type", "application/json")
	counter := &integrityCountingWriter{writer: w}
	encodeStarted := time.Now()
	if err := json.NewEncoder(counter).Encode(report); err != nil {
		slog.Error("library integrity scan report write failed", "bytes_written", counter.bytes, "elapsed", time.Since(encodeStarted), "err", err)
		return
	}
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	slog.Info("library integrity scan response completed", "response_bytes", counter.bytes, "encode_elapsed", time.Since(encodeStarted), "total_elapsed", time.Since(scanStarted), "heap_alloc_bytes", memory.HeapAlloc, "heap_sys_bytes", memory.HeapSys)
}

type integrityCountingWriter struct {
	writer io.Writer
	bytes int64
}

func (w *integrityCountingWriter) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	w.bytes += int64(n)
	return n, err
}
